package deploy

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
)

func (m *Module) pipelineReleaseRoot(pipelineID string) string {
	return filepath.Join(m.cfg.DataDir(), defaultDeployRoot, pipelineID)
}

func (m *Module) startDeploy(p Pipeline, trigger, username, ip string) (string, string, error) {
	relID := store.ID()
	meta := task.Meta{
		Module:     "deploy",
		Action:     "deploy:" + trigger,
		Target:     p.Name,
		ResourceID: p.ID,
		Username:   username,
		IP:         ip,
		LockKey:    "deploy:" + p.ID,
	}
	taskID, err := m.tasks.Submit(meta, func(ctx context.Context, log *task.Log) (any, error) {
		return nil, m.runDeploy(ctx, p, relID, trigger, log)
	})
	if err != nil {
		return "", "", err
	}
	return taskID, relID, nil
}

func (m *Module) startRollback(p Pipeline, source Release, username, ip string) (string, string, error) {
	relID := store.ID()
	meta := task.Meta{
		Module:     "deploy",
		Action:     "deploy:rollback",
		Target:     p.Name,
		ResourceID: p.ID,
		Username:   username,
		IP:         ip,
		LockKey:    "deploy:" + p.ID,
	}
	taskID, err := m.tasks.Submit(meta, func(ctx context.Context, log *task.Log) (any, error) {
		return nil, m.runRollback(ctx, p, source, relID, log)
	})
	if err != nil {
		return "", "", err
	}
	return taskID, relID, nil
}

func (m *Module) runDeploy(ctx context.Context, p Pipeline, relID, trigger string, log *task.Log) error {
	start := time.Now()
	rel := Release{
		ID:         relID,
		PipelineID: p.ID,
		TaskID:     log.TaskID(),
		Trigger:    trigger,
		Branch:     p.Branch,
		Status:     "running",
		CreatedAt:  start.UTC(),
	}
	_ = m.db.WithContext(ctx).Create(&rel).Error

	finish := func(deployErr error) error {
		now := time.Now().UTC()
		rel.DurationMs = time.Since(start).Milliseconds()
		if deployErr != nil {
			rel.Status = "failed"
			rel.ErrorMsg = deployErr.Error()
			_ = m.db.WithContext(context.Background()).Save(&rel).Error
			_ = m.db.WithContext(context.Background()).Model(&Pipeline{}).Where("id = ?", p.ID).Updates(map[string]any{
				"last_status":    "failed",
				"last_deploy_at": now,
			}).Error
			m.notifyFailure(p, deployErr)
			return deployErr
		}
		rel.Status = "success"
		_ = m.db.WithContext(context.Background()).Save(&rel).Error
		_ = m.db.WithContext(context.Background()).Model(&Pipeline{}).Where("id = ?", p.ID).Updates(map[string]any{
			"current_release_id": rel.ID,
			"last_status":        "success",
			"last_deploy_at":     now,
		}).Error
		m.pruneReleases(p)
		return nil
	}

	secret := ""
	if p.AuthType != "none" && p.SecretEnc != "" {
		plain, err := store.Decrypt(m.cfg.Current().AESKey, p.SecretEnc)
		if err != nil {
			return finish(fmt.Errorf("failed to decrypt git secret: %w", err))
		}
		secret = plain
		log.Secrets(secret)
	}

	workRoot := filepath.Join(m.pipelineReleaseRoot(p.ID), "work-"+relID)
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		return finish(err)
	}
	defer os.RemoveAll(workRoot)

	gitBin, err := executor.LookPath("git")
	if err != nil {
		return finish(fmt.Errorf("git not installed: %w", err))
	}

	cloneURL := p.RepoURL
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if p.AuthType == "token" && secret != "" {
		if u, parseErr := url.Parse(cloneURL); parseErr == nil && (u.Scheme == "https" || u.Scheme == "http") {
			u.User = url.UserPassword("oauth2", secret)
			cloneURL = u.String()
		}
	} else if p.AuthType == "ssh_key" && secret != "" {
		keyFile, keyErr := os.CreateTemp("", "ezpanel-deploy-key-*")
		if keyErr != nil {
			return finish(keyErr)
		}
		keyPath := keyFile.Name()
		defer os.Remove(keyPath)
		_ = keyFile.Chmod(0o600)
		_, _ = keyFile.WriteString(strings.TrimSpace(secret) + "\n")
		_ = keyFile.Close()
		env = append(env, fmt.Sprintf("GIT_SSH_COMMAND=ssh -i %s -o StrictHostKeyChecking=accept-new -o BatchMode=yes", keyPath))
	}

	log.Line(fmt.Sprintf("[deploy] Cloning %s (branch %s)...", p.RepoURL, p.Branch))
	cloneArgs := []string{"-c", "http.followRedirects=false", "clone", "--depth=1", "--branch", p.Branch, "--single-branch", cloneURL, workRoot}
	if err := runStreaming(ctx, "", env, log, gitBin, cloneArgs...); err != nil {
		return finish(fmt.Errorf("git clone failed: %w", err))
	}

	if shaOut, err := exec.CommandContext(ctx, gitBin, "-C", workRoot, "rev-parse", "--short=8", "HEAD").Output(); err == nil {
		rel.CommitSHA = strings.TrimSpace(string(shaOut))
	}
	if msgOut, err := exec.CommandContext(ctx, gitBin, "-C", workRoot, "log", "-1", "--pretty=%s").Output(); err == nil {
		rel.CommitMessage = strings.TrimSpace(string(msgOut))
	}
	log.Line(fmt.Sprintf("[deploy] Checked out %s: %s", rel.CommitSHA, rel.CommitMessage))

	if p.TargetType == "website" && p.BuildCommand != "" {
		log.Line("[deploy] Running build command...")
		if err := runStreaming(ctx, workRoot, env, log, "/bin/sh", "-c", p.BuildCommand); err != nil {
			return finish(fmt.Errorf("build command failed: %w", err))
		}
	}

	srcDir := workRoot
	if p.OutputDir != "" {
		srcDir = filepath.Join(workRoot, p.OutputDir)
		if info, err := os.Stat(srcDir); err != nil || !info.IsDir() {
			return finish(fmt.Errorf("output directory %q not found after build", p.OutputDir))
		}
	}

	snapshotDir := filepath.Join(m.pipelineReleaseRoot(p.ID), time.Now().UTC().Format("20060102-150405")+"-"+relID[:8])
	log.Line("[deploy] Saving release snapshot...")
	if err := syncDirectory(srcDir, snapshotDir); err != nil {
		return finish(fmt.Errorf("save snapshot failed: %w", err))
	}
	rel.SnapshotDir = snapshotDir

	log.Line(fmt.Sprintf("[deploy] Syncing files to %s...", p.TargetPath))
	if err := syncDirectory(snapshotDir, p.TargetPath); err != nil {
		return finish(fmt.Errorf("sync target directory failed: %w", err))
	}

	if p.TargetType == "compose" {
		cmdStr := p.BuildCommand
		if cmdStr == "" {
			cmdStr = "docker compose pull && docker compose up -d --build"
		}
		log.Line("[deploy] Applying Docker Compose deployment...")
		if err := runStreaming(ctx, p.TargetPath, os.Environ(), log, "/bin/sh", "-c", cmdStr); err != nil {
			return finish(fmt.Errorf("docker compose deploy failed: %w", err))
		}
	}

	log.Line("[deploy] Deployment succeeded.")
	return finish(nil)
}

func (m *Module) runRollback(ctx context.Context, p Pipeline, source Release, relID string, log *task.Log) error {
	start := time.Now()
	rel := Release{
		ID:            relID,
		PipelineID:    p.ID,
		TaskID:        log.TaskID(),
		Trigger:       "rollback",
		Branch:        source.Branch,
		CommitSHA:     source.CommitSHA,
		CommitMessage: "Rollback to " + source.CommitSHA + ": " + source.CommitMessage,
		SnapshotDir:   source.SnapshotDir,
		Status:        "running",
		CreatedAt:     start.UTC(),
	}
	_ = m.db.WithContext(ctx).Create(&rel).Error

	log.Line(fmt.Sprintf("[rollback] Restoring snapshot %s (%s) to %s...", source.ID, source.CommitSHA, p.TargetPath))
	err := syncDirectory(source.SnapshotDir, p.TargetPath)
	if err == nil && p.TargetType == "compose" {
		log.Line("[rollback] Running docker compose up -d...")
		err = runStreaming(ctx, p.TargetPath, os.Environ(), log, "/bin/sh", "-c", "docker compose up -d")
	}

	now := time.Now().UTC()
	rel.DurationMs = time.Since(start).Milliseconds()
	if err != nil {
		rel.Status = "failed"
		rel.ErrorMsg = err.Error()
		_ = m.db.WithContext(context.Background()).Save(&rel).Error
		_ = m.db.WithContext(context.Background()).Model(&Pipeline{}).Where("id = ?", p.ID).Updates(map[string]any{
			"last_status":    "failed",
			"last_deploy_at": now,
		}).Error
		return err
	}
	rel.Status = "success"
	_ = m.db.WithContext(context.Background()).Save(&rel).Error
	_ = m.db.WithContext(context.Background()).Model(&Pipeline{}).Where("id = ?", p.ID).Updates(map[string]any{
		"current_release_id": source.ID,
		"last_status":        "success",
		"last_deploy_at":     now,
	}).Error
	log.Line("[rollback] Rollback succeeded.")
	return nil
}

func (m *Module) pruneReleases(p Pipeline) {
	keep := p.KeepReleases
	if keep <= 0 {
		keep = defaultKeepCount
	}
	var rows []Release
	if err := m.db.Where("pipeline_id = ? AND status = 'success' AND snapshot_dir <> ''", p.ID).
		Order("created_at DESC").Find(&rows).Error; err != nil {
		return
	}
	keptDirs := map[string]bool{}
	var kept int
	for _, r := range rows {
		if r.ID == p.CurrentReleaseID || kept < keep {
			keptDirs[r.SnapshotDir] = true
			kept++
			continue
		}
		if !keptDirs[r.SnapshotDir] {
			_ = os.RemoveAll(r.SnapshotDir)
			_ = m.db.Model(&Release{}).Where("id = ?", r.ID).Update("snapshot_dir", "").Error
		}
	}
}

func (m *Module) notifyFailure(p Pipeline, deployErr error) {
	if !p.AlertOnFailure || m.alertSender == nil {
		return
	}
	var channels []string
	if p.AlertChannelIDs != "" {
		_ = json.Unmarshal([]byte(p.AlertChannelIDs), &channels)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	title := fmt.Sprintf("自动发布失败：%s", p.Name)
	body := fmt.Sprintf("项目 %s（%s / 分支 %s）发布失败：%v", p.Name, p.TargetName, p.Branch, deployErr)
	_ = m.alertSender(ctx, "deploy-failed:"+p.ID, channels, title, body)
}

func runStreaming(ctx context.Context, dir string, env []string, log *task.Log, name string, args ...string) error {
	runCtx, cancel := context.WithTimeout(ctx, defaultBuildSecs*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		log.Line(scanner.Text())
	}
	return cmd.Wait()
}

// syncDirectory 将 src 目录同步到 dst（排除 .git，清理 dst 中多余的旧文件），纯 Go 实现零外部依赖。
func syncDirectory(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	keep := map[string]bool{}
	err := filepath.Walk(src, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return err
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		keep[rel] = true
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			// 阻止符号链接逃逸到目标目录之外（防御恶意仓库读取宿主机文件）。
			if filepath.IsAbs(link) {
				return fmt.Errorf("absolute symlink not allowed: %s -> %s", rel, link)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), link))
			cleanDst := filepath.Clean(dst)
			if resolved != cleanDst && !strings.HasPrefix(resolved, cleanDst+string(filepath.Separator)) {
				return fmt.Errorf("symlink escapes target directory: %s -> %s", rel, link)
			}
			_ = os.RemoveAll(target)
			return os.Symlink(link, target)
		}
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		return copyFile(path, target, info.Mode().Perm())
	})
	if err != nil {
		return err
	}
	// 递归清理目标目录中不再存在的旧文件/子目录（保留根目录下 .well-known 和 .user.ini）。
	var stale []string
	_ = filepath.Walk(dst, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		rel, err := filepath.Rel(dst, path)
		if err != nil || rel == "." {
			return nil
		}
		if rel == ".well-known" || rel == ".user.ini" {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !keep[rel] {
			stale = append(stale, path)
			if info.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	for _, p := range stale {
		_ = os.RemoveAll(p)
	}
	return nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
