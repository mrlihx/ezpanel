package website

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/store"
)

const (
	siteLogMaxBytes      = 100 << 20 // 100 MiB 单文件大小触发切割
	siteLogKeepDays      = 14        // 归档保留天数
	siteLogKeepArchives  = 10        // 每个日志文件最多保留压缩包份数
	siteLogCheckInterval = 15 * time.Minute
)

// RunSiteLogRotation 自动切割并 gzip 压缩网站访问/错误日志（每日 00:05 按天切 + 超过 100MB 按大小兜底切）。
func (m *Module) RunSiteLogRotation(ctx context.Context) {
	if m == nil || m.db == nil {
		return
	}
	var lastDailyDate string
	ticker := time.NewTicker(siteLogCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now := time.Now()
		today := now.Format("2006-01-02")
		dailyDue := lastDailyDate != today && (now.Hour() > 0 || now.Minute() >= 5)
		if err := m.rotateManagedSiteLogs(ctx, now, dailyDue); err == nil && dailyDue {
			lastDailyDate = today
		}
	}
}

type stagedSiteLog struct {
	src    string
	dst    string
	dir    string
	prefix string
}

func (m *Module) rotateManagedSiteLogs(ctx context.Context, now time.Time, dailyDue bool) error {
	var sites []store.Website
	if err := m.db.WithContext(ctx).Select("id", "name", "domains", "log_directory").Find(&sites).Error; err != nil {
		return err
	}
	if len(sites) == 0 {
		return nil
	}
	stamp := now.Format("20060102-150405.000000000")
	var stagedList []stagedSiteLog
	var stageErr error
	dailyStamp := now.Format("20060102-")
	dirs := make(map[string]bool)
	for _, site := range sites {
		logDir := filepath.Join(siteLogRoot, siteLogDirectory(site))
		if dirs[logDir] {
			continue
		}
		dirs[logDir] = true
		for _, base := range []string{"access.log", "error.log"} {
			full := filepath.Join(logDir, base)
			files, err := filepath.Glob(full + ".rotating.*")
			if err != nil {
				stageErr = errors.Join(stageErr, err)
				continue
			}
			rotatedToday := slices.ContainsFunc(files, func(name string) bool {
				return strings.HasPrefix(name, full+".rotating."+dailyStamp)
			})
			if dailyDue && !rotatedToday {
				archives, err := filepath.Glob(full + "." + dailyStamp + "*.gz")
				if err != nil {
					stageErr = errors.Join(stageErr, err)
				}
				rotatedToday = len(archives) > 0
			}
			if info, err := os.Lstat(full); err == nil && info.Mode().IsRegular() && info.Size() > 0 &&
				(dailyDue && !rotatedToday || info.Size() >= siteLogMaxBytes) {
				staged := full + ".rotating." + stamp
				if err := os.Rename(full, staged); err != nil {
					stageErr = errors.Join(stageErr, err)
					slog.Warn("runtime.site_log_stage_failed", "path", full, "error", err)
				} else {
					files = append(files, staged)
				}
			}
			for _, staged := range files {
				suffix := strings.TrimPrefix(staged, full+".rotating.")
				if info, err := os.Lstat(staged); err == nil && info.Mode().IsRegular() {
					stagedList = append(stagedList, stagedSiteLog{src: staged, dst: full + "." + suffix + ".gz", dir: logDir, prefix: base + "."})
				}
			}
		}
	}
	if len(stagedList) == 0 {
		return stageErr
	}
	reopenCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := m.packages.OpenRestyCommand(reopenCtx, "-s", "reopen"); err != nil {
		slog.Warn("runtime.site_log_rotate_reopen_failed", "error", err)
		return errors.Join(stageErr, err)
	}
	// USR1 异步生效；仍有进程写入的归档留到下次检查。
	openFiles, err := openRestyLogFiles(reopenCtx)
	if err != nil {
		slog.Warn("runtime.site_log_rotate_inspect_failed", "error", err)
		return errors.Join(stageErr, err)
	}
	for _, item := range stagedList {
		info, err := os.Stat(item.src)
		if err != nil || slices.ContainsFunc(openFiles, func(f os.FileInfo) bool { return os.SameFile(f, info) }) {
			continue
		}
		if err := gzipFile(item.src, item.dst); err != nil {
			slog.Warn("runtime.site_log_gzip_failed", "path", item.src, "error", err)
			continue
		}
		if err := os.Remove(item.src); err != nil {
			slog.Warn("runtime.site_log_archive_remove_failed", "path", item.src, "error", err)
			continue
		}
		pruneSiteLogArchives(item.dir, item.prefix)
	}
	return stageErr
}

func openRestyLogFiles(ctx context.Context) ([]os.FileInfo, error) {
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var files []os.FileInfo
	for _, proc := range procs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := strconv.Atoi(proc.Name()); err != nil {
			continue
		}
		dir := filepath.Join("/proc", proc.Name())
		name, err := os.ReadFile(filepath.Join(dir, "comm"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		switch strings.TrimSpace(string(name)) {
		case "nginx", "openresty":
		default:
			continue
		}
		fdDir := filepath.Join(dir, "fd")
		entries, err := os.ReadDir(fdDir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, fd := range entries {
			info, err := os.Stat(filepath.Join(fdDir, fd.Name()))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if info.Mode().IsRegular() {
				files = append(files, info)
			}
		}
	}
	return files, nil
}

func gzipFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".site-log-*.gz")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	_ = tmp.Chmod(0640)

	gw := gzip.NewWriter(tmp)
	if _, err := io.Copy(gw, in); err != nil {
		_ = gw.Close()
		_ = tmp.Close()
		return err
	}
	if err := gw.Close(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}

func pruneSiteLogArchives(dir, prefix string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -siteLogKeepDays)
	type arch struct {
		path string
		mod  time.Time
	}
	var list []arch
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".gz") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(dir, name)
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(full)
			continue
		}
		list = append(list, arch{path: full, mod: info.ModTime()})
	}
	if len(list) <= siteLogKeepArchives {
		return
	}
	slices.SortFunc(list, func(a, b arch) int {
		if a.mod.After(b.mod) {
			return -1
		}
		if a.mod.Before(b.mod) {
			return 1
		}
		return strings.Compare(b.path, a.path)
	})
	for _, old := range list[siteLogKeepArchives:] {
		_ = os.Remove(old.path)
	}
}
