package node

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/module/file"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

const (
	transferChunkSize      = 4 * 1024 * 1024 // 4 MiB chunks
	maxTransferTargetNodes = 50
)

type fileTransferReq struct {
	SourceNodeID   string   `json:"sourceNodeId"`
	SourcePaths    []string `json:"sourcePaths"`
	TargetNodeIDs  []string `json:"targetNodeIds"`
	TargetDir      string   `json:"targetDir"`
	ConflictPolicy string   `json:"conflictPolicy"` // "overwrite" | "skip"
	AutoExtract    bool     `json:"autoExtract"`
}

type transferSource struct {
	path     string
	resolved string
	name     string
	dir      bool
}

func (m *Module) fileTransfer(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	if m.tasks == nil || m.files == nil {
		response.Fail(c, response.Internal, "task manager unavailable")
		return
	}
	var in fileTransferReq
	if !response.Bind(c, &in) {
		return
	}
	sourceNode := strings.TrimSpace(in.SourceNodeID)
	if sourceNode == "" {
		sourceNode = localNodeID
	}
	targetDir := strings.TrimSpace(in.TargetDir)
	if !path.IsAbs(targetDir) || strings.ContainsRune(targetDir, 0) {
		response.FailEvent(c, response.Invalid, "api.transfer_target_dir_must_be_abs")
		return
	}
	if len(in.SourcePaths) == 0 {
		response.FailEvent(c, response.Invalid, "api.transfer_select_source")
		return
	}
	if len(in.TargetNodeIDs) == 0 || len(in.TargetNodeIDs) > maxTransferTargetNodes {
		response.FailEvent(c, response.Invalid, "api.transfer_select_target_nodes_range")
		return
	}
	cleanedSources := make([]string, 0, len(in.SourcePaths))
	for _, p := range in.SourcePaths {
		p = strings.TrimSpace(p)
		if !path.IsAbs(p) || strings.ContainsRune(p, 0) {
			response.FailEvent(c, response.Invalid, "api.transfer_invalid_source_path", p)
			return
		}
		cleanedSources = append(cleanedSources, path.Clean(p))
	}
	seenTargets := map[string]bool{}
	cleanedTargets := make([]string, 0, len(in.TargetNodeIDs))
	for _, id := range in.TargetNodeIDs {
		id = strings.TrimSpace(id)
		if id == "" || seenTargets[id] {
			continue
		}
		seenTargets[id] = true
		cleanedTargets = append(cleanedTargets, id)
	}
	if len(cleanedTargets) == 0 {
		response.FailEvent(c, response.Invalid, "api.transfer_select_at_least_one_target")
		return
	}
	if in.ConflictPolicy != "overwrite" && in.ConflictPolicy != "skip" {
		response.FailEvent(c, response.Invalid, "api.transfer_invalid_conflict_policy")
		return
	}
	overwrite := in.ConflictPolicy == "overwrite"

	session := auth.Current(c)
	authHdr := captureLocalAuth(c)
	targetNames := m.resolveNodeDisplayNames(append([]string{sourceNode}, cleanedTargets...))

	if err := m.requireNodeCapabilities(c.Request.Context(), cleanedTargets, nodeCapabilityFileTransfer, "文件互传", authHdr); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}

	var remoteSources []transferSource
	if sourceNode != localNodeID {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
		sources, err := m.planTransferSources(ctx, sourceNode, cleanedSources, in.AutoExtract, authHdr)
		if err == nil && slices.ContainsFunc(sources, func(source transferSource) bool { return source.dir }) {
			err = m.requireNodeCapabilities(ctx, []string{sourceNode}, nodeCapabilityFileTransfer, "目录互传", authHdr)
		}
		cancel()
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		remoteSources = sources
	}

	taskID, err := m.tasks.Submit(task.Meta{
		Module:   "node",
		Action:   "file_transfer",
		Target:   fmt.Sprintf("%s (%d 项) -> %d 个节点 (%s)", targetNames[sourceNode], len(cleanedSources), len(cleanedTargets), targetDir),
		Username: session.User.Username,
		IP:       c.ClientIP(),
	}, func(ctx context.Context, log *task.Log) (any, error) {
		log.Line(fmt.Sprintf("开始跨节点文件传输：源节点 [%s]，共 %d 个项目 -> %d 个目标节点，目标目录：%s",
			targetNames[sourceNode], len(cleanedSources), len(cleanedTargets), targetDir))
		sources := remoteSources
		if sourceNode == localNodeID {
			var err error
			sources, err = m.planTransferSources(ctx, sourceNode, cleanedSources, in.AutoExtract, authHdr)
			if err != nil {
				return nil, err
			}
		}
		tmpDir, err := m.files.NewTransferStaging()
		if err != nil {
			return nil, err
		}
		stopLease := keepTransferStaging(ctx, tmpDir, func(context.Context) error {
			return m.files.RenewTransferStaging(tmpDir)
		})
		defer func() {
			stopLease()
			if err := os.RemoveAll(tmpDir); err != nil {
				slog.Warn("node transfer staging cleanup", "path", tmpDir, "error", err)
			}
		}()

		batch := task.BatchResult{}
		var batchMu sync.Mutex

		for idx, source := range sources {
			if ctx.Err() != nil {
				return batch, ctx.Err()
			}
			extract := source.dir && in.AutoExtract
			dest := path.Join(targetDir, source.name)
			log.Line(fmt.Sprintf("[%d/%d] 准备源文件: %s", idx+1, len(sources), source.path))
			targets := make([]string, 0, len(cleanedTargets))
			for _, targetID := range cleanedTargets {
				if targetID == sourceNode && path.Clean(source.path) == dest {
					label := targetNames[targetID] + " -> " + dest
					log.Line("  - 跳过同节点同路径: " + label)
					batch.SkippedCount++
					batch.Results = append(batch.Results, task.ItemResult{Target: label, Msg: "同节点同路径，已跳过", Skipped: true})
				} else {
					targets = append(targets, targetID)
				}
			}
			if len(targets) == 0 {
				continue
			}

			stageFile, uploadName, stageErr := m.stageSourceForTransfer(ctx, sourceNode, source, tmpDir, authHdr, log)
			if stageErr != nil {
				log.Line(fmt.Sprintf("  ✗ 读取源路径 %s 失败: %v", source.path, stageErr))
				batch.FailedCount += len(targets)
				for _, tid := range targets {
					batch.Results = append(batch.Results, task.ItemResult{Target: targetNames[tid] + ":" + dest, Code: response.System, Msg: stageErr.Error()})
				}
				continue
			}

			var wg sync.WaitGroup
			sem := make(chan struct{}, 3)
			for _, targetID := range targets {
				wg.Go(func() {
					sem <- struct{}{}
					defer func() { <-sem }()

					label := targetNames[targetID] + " -> " + dest
					err := m.deliverStagedFile(ctx, targetID, stageFile, uploadName, targetDir, extract, overwrite, authHdr)
					batchMu.Lock()
					defer batchMu.Unlock()
					item := task.ItemResult{Target: label}
					var apiErr *nodeAPIError
					switch {
					case errors.Is(err, file.ErrTransferSkipped) ||
						(!overwrite && !extract && errors.As(err, &apiErr) && apiErr.code == response.UploadTargetExists):
						item.Msg, item.Skipped = "目标已存在，按策略跳过", true
						log.Line("  - " + item.Msg + ": " + label)
						batch.SkippedCount++
					case err != nil:
						item.Code, item.Msg = response.System, err.Error()
						log.Line(fmt.Sprintf("  ✗ 传输失败 [%s]: %v", label, err))
						batch.FailedCount++
					default:
						item.Msg = "ok"
						log.Line("  ✓ 传输完成: " + label)
						batch.SuccessCount++
					}
					batch.Results = append(batch.Results, item)
				})
			}
			wg.Wait()
			if filepath.Dir(stageFile) == tmpDir {
				_ = os.Remove(stageFile)
			}
		}

		log.Line(fmt.Sprintf("文件互传任务结束：成功 %d，跳过 %d，失败 %d", batch.SuccessCount, batch.SkippedCount, batch.FailedCount))
		if batch.FailedCount > 0 {
			return batch, fmt.Errorf("传输失败（成功 %d / 跳过 %d / 失败 %d）", batch.SuccessCount, batch.SkippedCount, batch.FailedCount)
		}
		return batch, nil
	})
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"taskId": taskID})
}

func (m *Module) resolveNodeDisplayNames(ids []string) map[string]string {
	names := map[string]string{localNodeID: "本机"}
	if local := m.suggestedNodeName(); local != "" {
		names[localNodeID] = local
	}
	if m.db == nil {
		return names
	}
	var rows []Node
	if err := m.db.Where("id IN ?", ids).Find(&rows).Error; err == nil {
		for _, r := range rows {
			names[r.ID] = r.Name
		}
	}
	for _, id := range ids {
		if _, ok := names[id]; !ok {
			names[id] = id
		}
	}
	return names
}

func (m *Module) planTransferSources(ctx context.Context, sourceNode string, paths []string, autoExtract bool, authHdr localAuthSnapshot) ([]transferSource, error) {
	sources := make([]transferSource, 0, len(paths))
	seen := make(map[string]string, len(paths))
	for _, src := range paths {
		base := path.Base(src)
		if base == "/" {
			return nil, errors.New("不支持传输整个根目录")
		}
		item := transferSource{path: src, name: base}
		if sourceNode == localNodeID {
			resolved, info, err := m.files.TransferSource(src)
			if err != nil {
				return nil, fmt.Errorf("读取源路径 %s: %w", src, err)
			}
			item.resolved, item.dir = resolved, info.IsDir()
		} else {
			var props struct {
				Entry struct {
					IsDir     bool `json:"isDir"`
					LinkIsDir bool `json:"linkIsDir"`
				} `json:"entry"`
			}
			if err := m.callNodeJSON(ctx, sourceNode, "GET", "/api/files/properties?path="+url.QueryEscape(src), nil, authHdr, 15*time.Second, &props); err != nil {
				return nil, fmt.Errorf("查询源路径 %s: %w", src, err)
			}
			item.dir = props.Entry.IsDir || props.Entry.LinkIsDir
		}
		if item.dir && !autoExtract {
			item.name += ".tar.gz"
		}
		if other, exists := seen[item.name]; exists {
			return nil, fmt.Errorf("源路径 %s 与 %s 将写入同一目标名称 %s", other, src, item.name)
		}
		seen[item.name] = src
		sources = append(sources, item)
	}
	return sources, nil
}

func (m *Module) stageSourceForTransfer(ctx context.Context, sourceNode string, source transferSource, tmpDir string, authHdr localAuthSnapshot, log *task.Log) (string, string, error) {
	base := path.Base(source.path)
	uploadName := base
	if source.dir {
		uploadName += ".tar.gz"
	}
	stage := filepath.Join(tmpDir, fmt.Sprintf("%d-%s", time.Now().UnixNano(), uploadName))
	if sourceNode == localNodeID {
		if !source.dir {
			return source.resolved, uploadName, nil
		}
		log.Line(fmt.Sprintf("  正在打包本地目录 %s ...", source.path))
		return stage, uploadName, m.files.PackTransfer(ctx, source.resolved, base, stage)
	}
	downloadPath := source.path
	if source.dir {
		dir, release, err := m.remoteTransferStaging(ctx, sourceNode, authHdr)
		if err != nil {
			return "", "", err
		}
		pending := true
		defer func() { release(pending) }()
		downloadPath = path.Join(dir, "source.tar.gz")
		log.Line(fmt.Sprintf("  正在远程打包目录 %s ...", source.path))
		var compressTask struct {
			TaskID string `json:"taskId"`
		}
		if err := m.callNodeJSON(ctx, sourceNode, "POST", "/api/files/compress", map[string]any{
			"paths": []string{source.path}, "dest": downloadPath, "format": "tar.gz", "transfer": true,
		}, authHdr, 30*time.Second, &compressTask); err != nil {
			return "", "", fmt.Errorf("远程打包目录失败: %w", err)
		}
		if compressTask.TaskID != "" {
			if err := m.waitRemoteNodeTask(ctx, sourceNode, compressTask.TaskID, authHdr, 10*time.Minute); err != nil {
				return "", "", fmt.Errorf("远程打包目录失败: %w", err)
			}
		}
		pending = false
	}
	return stage, uploadName, m.downloadFromRemoteNode(ctx, sourceNode, downloadPath, stage)
}

func (m *Module) downloadFromRemoteNode(ctx context.Context, nodeID, remotePath, destLocalPath string) error {
	target, token, err := m.loadRemoteNode(nodeID)
	if err != nil {
		return err
	}
	client, err := m.remoteHTTPClient(target, 30*time.Minute)
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(strings.TrimSpace(target.Endpoint), "/") + "/api/files/download?path=" + url.QueryEscape(remotePath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Panel-Node-Proxy", "1")
	req.Header.Set("X-Panel-Request", "1")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("远程下载失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	out, err := os.Create(destLocalPath)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, resp.Body)
	return errors.Join(copyErr, out.Close())
}

func (m *Module) deliverStagedFile(ctx context.Context, targetID, stagedFile, uploadName, targetDir string, extractArchive, overwrite bool, authHdr localAuthSnapshot) error {
	info, err := os.Stat(stagedFile)
	if err != nil {
		return err
	}
	if targetID == localNodeID {
		if err := m.files.PrepareTransferDir(targetDir); err != nil {
			return err
		}
		dest := targetDir
		if !extractArchive {
			dest = filepath.Join(targetDir, uploadName)
		}
		return m.files.DeliverTransfer(ctx, stagedFile, dest, extractArchive, overwrite)
	}
	if err := m.callNodeJSON(ctx, targetID, "POST", "/api/files/transfer/destination",
		map[string]string{"dir": targetDir}, authHdr, 15*time.Second, nil); err != nil {
		return err
	}
	uploadDir := targetDir
	extractionPending := false
	if extractArchive {
		var release func(bool)
		uploadDir, release, err = m.remoteTransferStaging(ctx, targetID, authHdr)
		if err != nil {
			return err
		}
		defer func() { release(extractionPending) }()
		uploadName = "source.tar.gz"
	}
	destRemote := path.Join(uploadDir, uploadName)

	// Upload file to remote node.
	if info.Size() == 0 {
		var result struct {
			Skipped bool `json:"skipped"`
		}
		if err := m.callNodeJSON(ctx, targetID, "POST", "/api/files/transfer/empty-file", map[string]any{
			"path":      destRemote,
			"overwrite": overwrite,
		}, authHdr, 15*time.Second, &result); err != nil {
			return err
		}
		if result.Skipped {
			return file.ErrTransferSkipped
		}
	} else {
		if err := m.uploadToRemoteNodeChunked(ctx, targetID, stagedFile, info.Size(), uploadDir, uploadName, overwrite && !extractArchive, authHdr); err != nil {
			return err
		}
	}

	if extractArchive {
		extractionPending = true
		var extractTask struct {
			TaskID string `json:"taskId"`
		}
		if err := m.callNodeJSON(ctx, targetID, "POST", "/api/files/extract", map[string]any{
			"path":         destRemote,
			"dest":         targetDir,
			"overwrite":    overwrite,
			"skipExisting": !overwrite,
			"transfer":     true,
		}, authHdr, 30*time.Second, &extractTask); err != nil {
			return fmt.Errorf("远程解压失败: %w", err)
		}
		if extractTask.TaskID != "" {
			if err := m.waitRemoteNodeTask(ctx, targetID, extractTask.TaskID, authHdr, 10*time.Minute); err != nil {
				if errors.Is(err, file.ErrTransferSkipped) {
					extractionPending = false
					return err
				}
				return fmt.Errorf("远程解压失败: %w", err)
			}
		}
		extractionPending = false
	}
	return nil
}

func (m *Module) waitRemoteNodeTask(ctx context.Context, nodeID, taskID string, authHdr localAuthSnapshot, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return err
		}
		var t struct {
			Status   string                                   `json:"status"`
			ErrorMsg string                                   `json:"errorMsg"`
			Result   struct{ SuccessCount, SkippedCount int } `json:"result"`
		}
		if err := m.callNodeJSON(ctx, nodeID, "GET", "/api/tasks/"+url.PathEscape(taskID), nil, authHdr, 10*time.Second, &t); err != nil {
			return err
		}
		switch t.Status {
		case "success":
			if t.Result.SkippedCount > 0 && t.Result.SuccessCount == 0 {
				return file.ErrTransferSkipped
			}
			return nil
		case "failed", "interrupted":
			msg := strings.TrimSpace(t.ErrorMsg)
			if msg == "" {
				msg = "远程任务执行失败"
			}
			return errors.New(msg)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
	}
	return errors.New("等待远程任务超时")
}

func (m *Module) uploadToRemoteNodeChunked(ctx context.Context, targetID, localFile string, size int64, targetDir, uploadName string, overwrite bool, authHdr localAuthSnapshot) error {
	fpSum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d", uploadName, size, time.Now().UnixNano())))
	var initResp struct {
		ID        string `json:"id"`
		Offset    int64  `json:"offset"`
		ChunkSize int64  `json:"chunkSize"`
	}
	if err := m.callNodeJSON(ctx, targetID, "POST", "/api/files/uploads", map[string]any{
		"dir":          targetDir,
		"path":         uploadName,
		"size":         size,
		"fingerprint":  hex.EncodeToString(fpSum[:]),
		"overwrite":    overwrite,
		"skipExisting": !overwrite,
	}, authHdr, 30*time.Second, &initResp); err != nil {
		return fmt.Errorf("初始化分片上传失败: %w", err)
	}
	chunkSize := initResp.ChunkSize
	if chunkSize <= 0 || chunkSize > transferChunkSize {
		chunkSize = transferChunkSize
	}

	target, token, err := m.loadRemoteNode(targetID)
	if err != nil {
		return err
	}
	client, err := m.remoteHTTPClient(target, 10*time.Minute)
	if err != nil {
		return err
	}
	f, err := os.Open(localFile)
	if err != nil {
		return err
	}
	defer f.Close()

	buf := make([]byte, chunkSize)
	offset := initResp.Offset
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return err
		}
	}
	baseURL := strings.TrimRight(strings.TrimSpace(target.Endpoint), "/")
	for offset < size {
		n, readErr := io.ReadFull(f, buf)
		if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return readErr
		}
		if n == 0 {
			break
		}
		endpoint := baseURL + "/api/files/uploads/" + url.PathEscape(initResp.ID) + "?offset=" + strconv.FormatInt(offset, 10)
		req, err := http.NewRequestWithContext(ctx, http.MethodPatch, endpoint, bytes.NewReader(buf[:n]))
		if err != nil {
			return err
		}
		req.ContentLength = int64(n)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Panel-Node-Proxy", "1")
		req.Header.Set("X-Panel-Request", "1")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			return fmt.Errorf("分片上传失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
		var env apiEnvelope
		if err := json.Unmarshal(respBody, &env); err == nil && env.Code != 0 {
			msg := strings.TrimSpace(env.Msg)
			if msg == "" {
				msg = strings.TrimSpace(env.Message)
			}
			if msg == "" {
				msg = fmt.Sprintf("分片上传错误 (code %d)", env.Code)
			}
			return errors.New(msg)
		}
		offset += int64(n)
	}

	return m.callNodeJSON(ctx, targetID, "POST", "/api/files/uploads/"+url.PathEscape(initResp.ID)+"/finish", nil, authHdr, 60*time.Second, nil)
}

func (m *Module) remoteTransferStaging(ctx context.Context, nodeID string, authHdr localAuthSnapshot) (string, func(bool), error) {
	var result struct {
		Dir string `json:"dir"`
	}
	if err := m.callNodeJSON(ctx, nodeID, "POST", "/api/files/transfer/staging", nil, authHdr, 15*time.Second, &result); err != nil {
		return "", nil, err
	}
	if !path.IsAbs(result.Dir) {
		return "", nil, errors.New("远端未返回传输目录")
	}
	endpoint := "/api/files/transfer/staging/" + url.PathEscape(path.Base(result.Dir))
	stopLease := keepTransferStaging(ctx, result.Dir, func(ctx context.Context) error {
		return m.callNodeJSON(ctx, nodeID, "PATCH", endpoint, nil, authHdr, 15*time.Second, nil)
	})
	return result.Dir, func(pending bool) {
		stopLease()
		// 远程任务超时或断线时可能仍在读写，交给远端定时清理。
		if pending {
			return
		}
		if err := m.callNodeJSON(context.Background(), nodeID, "DELETE", endpoint, nil, authHdr, 15*time.Second, nil); err != nil {
			slog.Warn("remote node transfer staging cleanup", "node", nodeID, "path", result.Dir, "error", err)
		}
	}, nil
}

func keepTransferStaging(parent context.Context, path string, renew func(context.Context) error) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := renew(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("node transfer staging renewal", "path", path, "error", err)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
