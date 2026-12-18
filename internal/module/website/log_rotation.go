package website

import (
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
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
	stamp := now.Format("20060102-150405")
	stagedList := make([]stagedSiteLog, 0)
	for _, site := range sites {
		logDir := filepath.Join(siteLogRoot, siteLogDirectory(site))
		for _, base := range []string{"access.log", "error.log"} {
			full := filepath.Join(logDir, base)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() || info.Size() == 0 {
				continue
			}
			if !dailyDue && info.Size() < siteLogMaxBytes {
				continue
			}
			staged := full + ".rotating." + stamp
			if err := os.Rename(full, staged); err != nil {
				continue
			}
			stagedList = append(stagedList, stagedSiteLog{
				src:    staged,
				dst:    full + "." + stamp + ".gz",
				dir:    logDir,
				prefix: base + ".",
			})
		}
	}
	if len(stagedList) == 0 {
		return nil
	}
	reloadCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := m.reload(reloadCtx); err != nil {
		slog.Warn("runtime.site_log_rotate_reload_failed", "error", err)
		return err
	}
	go func(items []stagedSiteLog) {
		for _, item := range items {
			if err := gzipFile(item.src, item.dst); err != nil {
				slog.Warn("runtime.site_log_gzip_failed", "path", item.src, "error", err)
				continue
			}
			_ = os.Remove(item.src)
			pruneSiteLogArchives(item.dir, item.prefix)
		}
	}(stagedList)
	return nil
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
