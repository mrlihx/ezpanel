package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/docker"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const cleanupScheduleSettingKey = "toolbox.cleanup.schedule"

type CleanupDiskInfo struct {
	Path        string  `json:"path"`
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Available   uint64  `json:"available"`
	UsedPercent float64 `json:"usedPercent"`
}

type CleanupItem struct {
	ID             string   `json:"id"`
	Group          string   `json:"group"` // "safe" | "large"
	Title          string   `json:"title"`
	Description    string   `json:"description"`
	Risk           string   `json:"risk"` // "safe" | "attention" | "high"
	DefaultChecked bool     `json:"defaultChecked"`
	SizeBytes      int64    `json:"sizeBytes"`
	ItemCount      int      `json:"itemCount"`
	Paths          []string `json:"paths"`
	Available      bool     `json:"available"`
	Warning        string   `json:"warning,omitempty"`
}

type CleanupSchedule struct {
	Enabled        bool     `json:"enabled"`
	Weekday        int      `json:"weekday"` // -1: daily, 0..6: Sun..Sat, 101: 1st of month
	Hour           int      `json:"hour"`
	Minute         int      `json:"minute"`
	RetentionDays  int      `json:"retentionDays"`
	ItemIDs        []string `json:"itemIds"`
	LastRunAt      string   `json:"lastRunAt,omitempty"`
	LastFreedBytes int64    `json:"lastFreedBytes,omitempty"`
}

type CleanupScanResult struct {
	Disk             CleanupDiskInfo `json:"disk"`
	TotalReclaimable int64           `json:"totalReclaimable"`
	SafeReclaimable  int64           `json:"safeReclaimable"`
	Items            []CleanupItem   `json:"items"`
	Schedule         CleanupSchedule `json:"schedule"`
	ScannedAt        string          `json:"scannedAt"`
}

type LargeFileItem struct {
	Path      string `json:"path"`
	Dir       string `json:"dir"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   string `json:"modTime"`
}

var safeCleanupItemIDs = []string{
	"pkg_cache",
	"journal_logs",
	"panel_trash_tmp",
	"panel_plugin_logs",
	"dev_caches",
}

var allCleanupItemIDs = []string{
	"pkg_cache",
	"journal_logs",
	"panel_trash_tmp",
	"panel_plugin_logs",
	"dev_caches",
	"docker_dangling",
	"docker_containers",
	"site_php_logs",
	"waf_logs",
	"system_tmp",
	"docker_volumes",
	"panel_snapshots",
	"site_monitor_db",
}

func isSafeCleanupItem(id string) bool {
	return slices.Contains(safeCleanupItemIDs, id)
}

func isKnownCleanupItem(id string) bool {
	return slices.Contains(allCleanupItemIDs, id)
}

var protectedCleanupPaths = []string{
	"/",
	"/etc",
	"/boot",
	"/usr",
	"/bin",
	"/sbin",
	"/lib",
	"/lib64",
	"/proc",
	"/sys",
	"/dev",
	"/run",
	"/var/lib/mysql",
	"/var/lib/postgresql",
	"/var/lib/docker/volumes",
}

func isProtectedCleanupPath(p string) bool {
	clean := filepath.Clean(strings.TrimSpace(p))
	if clean == "" || clean == "." {
		return true
	}
	for _, bad := range protectedCleanupPaths {
		if clean == bad {
			return true
		}
		if bad != "/" && strings.HasPrefix(clean, bad+string(os.PathSeparator)) {
			switch bad {
			case "/run", "/var/lib/mysql", "/var/lib/postgresql", "/var/lib/docker/volumes",
				"/etc", "/boot", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/proc", "/sys", "/dev":
				return true
			}
		}
	}
	return false
}

func defaultCleanupSchedule() CleanupSchedule {
	return CleanupSchedule{
		Enabled:       false,
		Weekday:       0, // Sunday
		Hour:          3,
		Minute:        0,
		RetentionDays: 7,
		ItemIDs:       append([]string(nil), safeCleanupItemIDs...),
	}
}

func (m *Module) loadCleanupSchedule() CleanupSchedule {
	sched := defaultCleanupSchedule()
	if m.db == nil {
		return sched
	}
	var row store.Setting
	if err := m.db.Where("key = ?", cleanupScheduleSettingKey).First(&row).Error; err != nil {
		return sched
	}
	if err := json.Unmarshal([]byte(row.Value), &sched); err != nil {
		return defaultCleanupSchedule()
	}
	if sched.RetentionDays < 1 || sched.RetentionDays > 365 {
		sched.RetentionDays = 7
	}
	if sched.Hour < 0 || sched.Hour > 23 {
		sched.Hour = 3
	}
	if sched.Minute < 0 || sched.Minute > 59 {
		sched.Minute = 0
	}
	validIDs := make([]string, 0, len(sched.ItemIDs))
	for _, id := range sched.ItemIDs {
		if isSafeCleanupItem(id) && !slices.Contains(validIDs, id) {
			validIDs = append(validIDs, id)
		}
	}
	sched.ItemIDs = validIDs
	return sched
}

func (m *Module) storeCleanupSchedule(sched CleanupSchedule) error {
	if m.db == nil {
		return nil
	}
	b, err := json.Marshal(sched)
	if err != nil {
		return err
	}
	return m.db.Save(&store.Setting{Key: cleanupScheduleSettingKey, Value: string(b)}).Error
}

func readDiskUsage(path string) CleanupDiskInfo {
	info := CleanupDiskInfo{Path: path}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return info
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	avail := st.Bavail * bsize
	free := st.Bfree * bsize
	var used uint64
	if total >= free {
		used = total - free
	}
	info.Total = total
	info.Used = used
	info.Available = avail
	if total > 0 {
		info.UsedPercent = float64(used) * 100 / float64(total)
	}
	return info
}

func statDirFiles(root string, match func(path string, info os.FileInfo) bool) (int64, int) {
	var total int64
	var count int
	fi, err := os.Lstat(root)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return 0, 0
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), "systemd-private-") {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if match != nil && !match(p, info) {
			return nil
		}
		total += info.Size()
		count++
		return nil
	})
	return total, count
}

func isRotatedLogFile(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".gz") ||
		strings.HasSuffix(lower, ".bz2") ||
		strings.HasSuffix(lower, ".xz") ||
		strings.HasSuffix(lower, ".zst") ||
		strings.HasSuffix(lower, ".old") ||
		strings.HasSuffix(lower, ".bak") {
		return true
	}
	// Match .log.1, .log.2025-01-01, events.jsonl.1, etc.
	if idx := strings.LastIndex(lower, "."); idx > 0 && idx < len(lower)-1 {
		ext := lower[idx+1:]
		if _, err := strconv.Atoi(ext); err == nil {
			return true
		}
		if len(ext) == 8 || len(ext) == 10 {
			allDate := true
			for _, r := range ext {
				if (r < '0' || r > '9') && r != '-' && r != '_' {
					allDate = false
					break
				}
			}
			if allDate {
				return true
			}
		}
	}
	return false
}

func isActiveLogFile(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".log") || strings.HasSuffix(lower, ".jsonl")
}

// cleanDirContents safely removes files and subdirectories inside dir without removing dir itself.
func cleanDirContents(dir string, match func(path string, info os.FileInfo) bool, removeEmptyDirs bool) (int64, int) {
	cleanDir := filepath.Clean(dir)
	if isProtectedCleanupPath(cleanDir) {
		return 0, 0
	}
	fi, err := os.Lstat(cleanDir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return 0, 0
	}
	var freed int64
	var count int
	var subdirs []string
	_ = filepath.WalkDir(cleanDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == cleanDir {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), "systemd-private-") {
				return filepath.SkipDir
			}
			subdirs = append(subdirs, p)
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if match != nil && !match(p, info) {
			return nil
		}
		sz := info.Size()
		if err := os.Remove(p); err == nil {
			freed += sz
			count++
		}
		return nil
	})
	if removeEmptyDirs {
		// Remove deepest directories first
		sort.Slice(subdirs, func(i, j int) bool { return len(subdirs[i]) > len(subdirs[j]) })
		for _, sub := range subdirs {
			_ = os.Remove(sub) // only succeeds if empty
		}
	}
	return freed, count
}

// cleanLogDirectory truncates active .log/.jsonl files and removes rotated log archives.
func cleanLogDirectory(dir string) (int64, int) {
	return cleanLogPath(dir, nil)
}

func cleanLogPath(dir string, skip func(string) bool) (int64, int) {
	cleanDir := filepath.Clean(dir)
	if isProtectedCleanupPath(cleanDir) {
		return 0, 0
	}
	fi, err := os.Lstat(cleanDir)
	if err != nil || (!fi.IsDir() && !fi.Mode().IsRegular()) {
		return 0, 0
	}
	var freed int64
	var count int
	_ = filepath.WalkDir(cleanDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil
		}
		name := d.Name()
		if skip != nil && skip(name) {
			return nil
		}
		sz := info.Size()
		if isRotatedLogFile(name) {
			if err := os.Remove(p); err == nil {
				freed += sz
				count++
			}
			return nil
		}
		if isActiveLogFile(name) {
			if err := os.Truncate(p, 0); err == nil {
				freed += sz
				count++
			}
		}
		return nil
	})
	return freed, count
}

// 原始事件文件由采集器独占轮转，磁盘清理只处理其他日志与数据库历史。
func collectorLog(name string) bool {
	return name == "events.jsonl" || strings.HasPrefix(name, "events.jsonl.") ||
		name == "site_monitor.jsonl" || strings.HasPrefix(name, "site_monitor.jsonl.")
}

func existingDirs(candidates []string) []string {
	out := make([]string, 0, len(candidates))
	seen := map[string]bool{}
	for _, p := range candidates {
		clean := filepath.Clean(p)
		if seen[clean] {
			continue
		}
		if fi, err := os.Lstat(clean); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func (m *Module) devCacheDirs() []string {
	candidates := []string{
		"/root/.npm",
		"/root/.cache/pip",
		"/root/.cache/go-build",
		"/root/.cache/yarn",
		"/root/.cache/pnpm",
		"/root/.cache/composer",
		"/root/.cache/uv",
	}
	if entries, err := os.ReadDir("/home"); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			base := filepath.Join("/home", e.Name())
			candidates = append(candidates,
				filepath.Join(base, ".npm"),
				filepath.Join(base, ".cache", "pip"),
				filepath.Join(base, ".cache", "go-build"),
				filepath.Join(base, ".cache", "yarn"),
				filepath.Join(base, ".cache", "pnpm"),
				filepath.Join(base, ".cache", "composer"),
				filepath.Join(base, ".cache", "uv"),
			)
		}
	}
	return existingDirs(candidates)
}

func (m *Module) pkgCacheDirs() []string {
	return existingDirs([]string{
		"/var/cache/apt/archives",
		"/var/cache/dnf",
		"/var/cache/yum",
		"/var/cache/apk",
	})
}

func (m *Module) sitePHPLogPaths(layout config.Layout) []string {
	dirs := existingDirs([]string{
		layout.OpenRestyLogDir(),
		layout.AppLogDir("php"),
		"/www/wwwlogs",
		"/var/log/nginx",
	})
	matches, _ := filepath.Glob("/var/log/php*")
	for _, path := range matches {
		if info, err := os.Lstat(path); err == nil && (info.IsDir() ||
			info.Mode().IsRegular() && strings.Contains(strings.ToLower(info.Name()), ".log") &&
				(isActiveLogFile(info.Name()) || isRotatedLogFile(info.Name()))) &&
			!slices.Contains(dirs, path) {
			dirs = append(dirs, path)
		}
	}
	return dirs
}

func (m *Module) panelPluginLogDirs(layout config.Layout) []string {
	return existingDirs([]string{
		filepath.Join(layout.DataDir(), "plugin-logs"),
		layout.PureFTPdLogDir(),
		layout.RsyncLogDir(),
	})
}

var humanSizeRe = regexp.MustCompile(`(?i)([\d.]+)\s*([kmgtp]?i?b?)`)

func parseHumanSize(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "0B" || s == "0" {
		return 0
	}
	m := humanSizeRe.FindStringSubmatch(s)
	if len(m) < 2 {
		return 0
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	unit := strings.ToUpper(strings.TrimSpace(m[2]))
	switch unit {
	case "", "B":
		return int64(v)
	case "K", "KB", "KIB":
		return int64(v * 1024)
	case "M", "MB", "MIB":
		return int64(v * 1024 * 1024)
	case "G", "GB", "GIB":
		return int64(v * 1024 * 1024 * 1024)
	case "T", "TB", "TIB":
		return int64(v * 1024 * 1024 * 1024 * 1024)
	default:
		return int64(v)
	}
}

func runDockerPrune(ctx context.Context, bin string, logLine func(string), args ...string) (int64, error) {
	var freed int64
	_, err := executor.Stream(ctx, 5*time.Minute, executor.DefaultEnv(), func(line string) {
		logLine(line)
		size, found := strings.CutPrefix(line, "Total reclaimed space:")
		if !found && args[0] == "builder" {
			size, found = strings.CutPrefix(line, "Total:")
		}
		if found {
			freed = parseHumanSize(strings.TrimSpace(size))
		}
	}, bin, args...)
	return freed, err
}

func probeJournalSize(ctx context.Context) (int64, bool, []string) {
	paths := existingDirs([]string{"/var/log/journal", "/run/log/journal"})
	bin, err := executor.LookPath("journalctl")
	if err != nil {
		if len(paths) == 0 {
			return 0, false, nil
		}
		var total int64
		for _, p := range paths {
			sz, _ := statDirFiles(p, nil)
			total += sz
		}
		return total, true, paths
	}
	r, err := executor.Run(ctx, 5*time.Second, bin, "--disk-usage")
	if err == nil {
		// Example: "Archived and active journals take up 340.0M in the file system."
		if idx := strings.Index(strings.ToLower(r.Stdout), "take up "); idx >= 0 {
			rest := r.Stdout[idx+len("take up "):]
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return parseHumanSize(fields[0]), true, paths
			}
		}
	}
	var total int64
	for _, p := range paths {
		sz, _ := statDirFiles(p, nil)
		total += sz
	}
	return total, true, paths
}

func (m *Module) scanCleanupItems(ctx context.Context, retentionDays int) CleanupScanResult {
	if retentionDays < 1 || retentionDays > 365 {
		retentionDays = 7
	}
	layout := config.NewLayout(m.installDir)
	var dockerStats docker.CleanupUsage
	var dockerAvailable bool
	if m.dockerUsage != nil {
		usage, err := m.dockerUsage(ctx)
		dockerStats, dockerAvailable = usage, err == nil
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	items := make([]CleanupItem, 0, len(allCleanupItemIDs))

	// 1. pkg_cache (safe)
	pkgDirs := m.pkgCacheDirs()
	var pkgSize int64
	var pkgCount int
	for _, d := range pkgDirs {
		sz, cnt := statDirFiles(d, func(p string, info os.FileInfo) bool {
			name := filepath.Base(p)
			return name != "lock" && !strings.HasPrefix(name, "partial")
		})
		pkgSize += sz
		pkgCount += cnt
	}
	_, hasApt := executor.LookPath("apt-get")
	_, hasDnf := executor.LookPath("dnf")
	_, hasYum := executor.LookPath("yum")
	_, hasAPK := executor.LookPath("apk")
	items = append(items, CleanupItem{
		ID:    "pkg_cache",
		Group: "safe",

		Risk:           "safe",
		DefaultChecked: true,
		SizeBytes:      pkgSize,
		ItemCount:      pkgCount,
		Paths:          pkgDirs,
		Available:      len(pkgDirs) > 0 || hasApt == nil || hasDnf == nil || hasYum == nil || hasAPK == nil,
	})

	// 2. journal_logs (safe)
	jSize, jAvail, jPaths := probeJournalSize(ctx)
	items = append(items, CleanupItem{
		ID:    "journal_logs",
		Group: "safe",

		Risk:           "safe",
		DefaultChecked: true,
		SizeBytes:      jSize,
		ItemCount:      len(jPaths),
		Paths:          jPaths,
		Available:      jAvail,
	})

	// 3. panel_trash_tmp (safe)
	trashTmpDirs := existingDirs([]string{layout.TrashDir(), layout.TempDir()})
	var trashSize int64
	var trashCount int
	for _, path := range m.expiredPanelTemp(layout, cutoff) {
		size, count := cleanupPathSize(path)
		trashSize += size
		trashCount += count
	}
	rows, err := m.expiredTrash(ctx, cutoff)
	if err != nil {
		slog.Warn("runtime.disk_cleanup_trash_scan_failed", "error", err)
	}
	for _, row := range rows {
		trashSize += row.Size
		trashCount++
	}
	items = append(items, CleanupItem{
		ID:    "panel_trash_tmp",
		Group: "safe",

		Risk:           "safe",
		DefaultChecked: true,
		SizeBytes:      trashSize,
		ItemCount:      trashCount,
		Paths:          trashTmpDirs,
		Available:      true,
	})

	// 4. panel_plugin_logs (safe)
	panelLogDirs := m.panelPluginLogDirs(layout)
	var panelLogSize int64
	var panelLogCount int
	for _, d := range panelLogDirs {
		sz, cnt := statDirFiles(d, func(p string, info os.FileInfo) bool {
			return isActiveLogFile(info.Name()) || isRotatedLogFile(info.Name())
		})
		panelLogSize += sz
		panelLogCount += cnt
	}
	items = append(items, CleanupItem{
		ID:    "panel_plugin_logs",
		Group: "safe",

		Risk:           "safe",
		DefaultChecked: true,
		SizeBytes:      panelLogSize,
		ItemCount:      panelLogCount,
		Paths:          panelLogDirs,
		Available:      len(panelLogDirs) > 0,
	})

	// 5. dev_caches (safe)
	devDirs := m.devCacheDirs()
	var devSize int64
	var devCount int
	for _, d := range devDirs {
		sz, cnt := statDirFiles(d, nil)
		devSize += sz
		devCount += cnt
	}
	items = append(items, CleanupItem{
		ID:    "dev_caches",
		Group: "safe",

		Risk:           "safe",
		DefaultChecked: true,
		SizeBytes:      devSize,
		ItemCount:      devCount,
		Paths:          devDirs,
		Available:      len(devDirs) > 0,
	})

	// 6. docker_dangling (large / attention)
	items = append(items, CleanupItem{
		ID:    "docker_dangling",
		Group: "large",

		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      dockerStats.ImageBytes + dockerStats.CacheBytes,
		ItemCount:      dockerStats.ImageCount + dockerStats.CacheCount,
		Paths:          []string{"docker image prune -f", "docker builder prune -f"},
		Available:      dockerAvailable,
	})

	// 7. docker_containers (large / attention)
	items = append(items, CleanupItem{
		ID:    "docker_containers",
		Group: "large",

		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      dockerStats.ContainerBytes,
		ItemCount:      dockerStats.ContainerCount,
		Paths:          []string{"docker container prune -f"},
		Available:      dockerAvailable,
	})

	// 8. site_php_logs (large / attention)
	siteLogDirs := m.sitePHPLogPaths(layout)
	var siteLogSize int64
	var siteLogCount int
	for _, d := range siteLogDirs {
		sz, cnt := statDirFiles(d, func(p string, info os.FileInfo) bool {
			return isActiveLogFile(info.Name()) || isRotatedLogFile(info.Name())
		})
		if info, err := os.Lstat(d); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			sz, cnt = info.Size(), 1
		}
		siteLogSize += sz
		siteLogCount += cnt
	}
	items = append(items, CleanupItem{
		ID:    "site_php_logs",
		Group: "large",

		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      siteLogSize,
		ItemCount:      siteLogCount,
		Paths:          siteLogDirs,
		Available:      len(siteLogDirs) > 0,
	})

	// 9. waf_logs (large / attention)
	wafDir := layout.WAFLogDir()
	wafDBPath := filepath.Join(layout.DataDir(), "waf.db")
	wafPaths := existingDirs([]string{wafDir})
	var wafSize int64
	var wafCount int
	for _, d := range wafPaths {
		sz, cnt := statDirFiles(d, func(p string, info os.FileInfo) bool {
			return !collectorLog(info.Name()) && (isActiveLogFile(info.Name()) || isRotatedLogFile(info.Name()))
		})
		wafSize += sz
		wafCount += cnt
	}
	if fi, err := os.Stat(wafDBPath); err == nil && !fi.IsDir() {
		wafPaths = append(wafPaths, wafDBPath)
		wafSize += sqliteCleanupEstimate(ctx, wafDBPath)
		wafCount++
	}
	items = append(items, CleanupItem{
		ID:    "waf_logs",
		Group: "large",

		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      wafSize,
		ItemCount:      wafCount,
		Paths:          wafPaths,
		Available:      len(wafPaths) > 0,
	})

	// 10. system_tmp (large / attention)
	tmpDirs := existingDirs([]string{"/tmp", "/var/tmp"})
	var tmpSize int64
	var tmpCount int
	for _, d := range tmpDirs {
		sz, cnt := statDirFiles(d, func(p string, info os.FileInfo) bool {
			return info.ModTime().Before(cutoff)
		})
		tmpSize += sz
		tmpCount += cnt
	}
	items = append(items, CleanupItem{
		ID:    "system_tmp",
		Group: "large",

		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      tmpSize,
		ItemCount:      tmpCount,
		Paths:          tmpDirs,
		Available:      len(tmpDirs) > 0,
	})

	// 11. docker_volumes (large / high)
	items = append(items, CleanupItem{
		ID:    "docker_volumes",
		Group: "large",

		Risk:           "high",
		DefaultChecked: false,
		SizeBytes:      dockerStats.VolumeBytes,
		ItemCount:      dockerStats.VolumeCount,
		Paths:          []string{"docker volume prune -f --filter label=" + docker.AnonymousVolumeLabel},
		Available:      dockerAvailable,
	})

	snapshots := expiredPanelSnapshots(m.installDir)
	var snapshotSize int64
	for _, path := range snapshots {
		size, _ := statDirFiles(path, nil)
		snapshotSize += size
	}
	items = append(items, CleanupItem{
		ID: "panel_snapshots", Group: "large", Risk: "attention", SizeBytes: snapshotSize,
		ItemCount: len(snapshots), Paths: snapshots, Available: len(snapshots) > 0,
	})

	monitorDBPath := filepath.Join(layout.DataDir(), "sitemonitor.db")
	monitorFiles := []string{monitorDBPath}
	_, monitorErr := os.Stat(monitorDBPath)
	items = append(items, CleanupItem{
		ID: "site_monitor_db", Group: "large", Risk: "attention",
		SizeBytes: sqliteCleanupEstimate(ctx, monitorDBPath), ItemCount: 1,
		Paths: monitorFiles, Available: m.monitorCompact != nil && monitorErr == nil,
	})

	var totalReclaim, safeReclaim int64
	for _, it := range items {
		totalReclaim += it.SizeBytes
		if it.Group == "safe" {
			safeReclaim += it.SizeBytes
		}
	}

	return CleanupScanResult{
		Disk:             readDiskUsage("/"),
		TotalReclaimable: totalReclaim,
		SafeReclaimable:  safeReclaim,
		Items:            items,
		Schedule:         m.loadCleanupSchedule(),
		ScannedAt:        time.Now().Format(time.RFC3339),
	}
}

func formatBytesShort(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.2f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func (m *Module) executeCleanupItem(ctx context.Context, id string, retentionDays int, logLine func(string)) (int64, error) {
	if retentionDays < 1 || retentionDays > 365 {
		retentionDays = 7
	}
	layout := config.NewLayout(m.installDir)
	switch id {
	case "pkg_cache":
		before := int64(0)
		dirs := m.pkgCacheDirs()
		for _, d := range dirs {
			sz, _ := statDirFiles(d, nil)
			before += sz
		}
		if bin, err := executor.LookPath("apt-get"); err == nil {
			localize.Emit(ctx, logLine, localize.New("task.running_apt_get_clean"))
			if _, err := executor.Stream(ctx, 2*time.Minute, executor.DefaultEnv(), logLine, bin, "clean"); err != nil {
				return 0, err
			}
		}
		for _, command := range []struct {
			name  string
			event string
			args  []string
		}{
			{"dnf", "task.running_dnf_clean_packages", []string{"clean", "packages"}},
			{"yum", "task.running_yum_clean_packages", []string{"clean", "packages"}},
			{"apk", "task.running_apk_cache_clean", []string{"cache", "clean"}},
		} {
			bin, err := executor.LookPath(command.name)
			if err != nil {
				continue
			}
			if command.name == "yum" {
				if _, err := executor.LookPath("dnf"); err == nil {
					continue
				}
			}
			localize.Emit(ctx, logLine, localize.New(command.event))
			if _, err := executor.Stream(ctx, 2*time.Minute, executor.DefaultEnv(), logLine, bin, command.args...); err != nil {
				return 0, err
			}
		}

		after := int64(0)
		for _, d := range dirs {
			sz, _ := statDirFiles(d, nil)
			after += sz
		}
		freed := max(int64(0), before-after)
		localize.Emit(ctx, logLine, localize.New("task.package_cache_cleared_about_freed", fmt.Sprintf("%s", formatBytesShort(freed))))
		return freed, nil

	case "journal_logs":
		before, _, _ := probeJournalSize(ctx)
		bin, err := executor.LookPath("journalctl")
		if err != nil {
			localize.Emit(ctx, logLine, localize.New("task.no_journaltl_detected_skip_system_log_cleanup"))
			return 0, nil
		}
		localize.Emit(ctx, logLine, localize.New("task.running_journalctl_vacuum_time_d_vacuum_size", fmt.Sprintf("%d", retentionDays)))
		_, err = executor.Stream(ctx, 2*time.Minute, executor.DefaultEnv(), logLine, bin, fmt.Sprintf("--vacuum-time=%dd", retentionDays), "--vacuum-size=200M")
		if err != nil {
			return 0, err
		}
		after, _, _ := probeJournalSize(ctx)
		freed := max(int64(0), before-after)
		localize.Emit(ctx, logLine, localize.New("task.system_journal_cleanup_complete_about_freed", fmt.Sprintf("%s", formatBytesShort(freed))))
		return freed, nil

	case "panel_trash_tmp":
		cutoff := time.Now().AddDate(0, 0, -retentionDays)
		freed, count, err := m.cleanExpiredTrash(ctx, layout, cutoff)
		for _, path := range m.expiredPanelTemp(layout, cutoff) {
			if ctx.Err() != nil {
				return freed, errors.Join(err, ctx.Err())
			}
			size, files := cleanupPathSize(path)
			if removeErr := os.RemoveAll(path); removeErr != nil {
				err = errors.Join(err, removeErr)
				continue
			}
			freed += size
			count += files
		}
		localize.Emit(ctx, logLine, localize.New("task.trash_and_temporary_files_cleaned_up_files", count, formatBytesShort(freed)))
		return freed, err

	case "panel_plugin_logs":
		var freed int64
		var count int
		for _, d := range m.panelPluginLogDirs(layout) {
			f, c := cleanLogDirectory(d)
			freed += f
			count += c
		}
		localize.Emit(ctx, logLine, localize.New("task.panel_and_plugin_logs_cleaned_up_files", fmt.Sprintf("%d", count), fmt.Sprintf("%s", formatBytesShort(freed))))
		return freed, nil

	case "dev_caches":
		var freed int64
		var count int
		for _, d := range m.devCacheDirs() {
			f, c := cleanDirContents(d, nil, true)
			freed += f
			count += c
		}
		localize.Emit(ctx, logLine, localize.New("task.developer_caches_cleaned_up_files_removed_freed", fmt.Sprintf("%d", count), fmt.Sprintf("%s", formatBytesShort(freed))))
		return freed, nil

	case "docker_dangling", "docker_containers", "docker_volumes":
		bin, err := executor.LookPath("docker")
		if err != nil {
			return 0, err
		}
		commands := [][]string{{"image", "prune", "-f"}, {"builder", "prune", "-f"}}
		switch id {
		case "docker_containers":
			commands = [][]string{{"container", "prune", "-f"}}
		case "docker_volumes":
			commands = [][]string{{"volume", "prune", "-f", "--filter", "label=" + docker.AnonymousVolumeLabel}}
		}
		var freed int64
		for _, args := range commands {
			size, err := runDockerPrune(ctx, bin, logLine, args...)
			freed += size
			if err != nil {
				return freed, err
			}
		}
		localize.Emit(ctx, logLine, localize.New("task.docker_cleanup_reclaimed", formatBytesShort(freed)))
		return freed, nil

	case "site_php_logs":
		var freed int64
		var count int
		for _, d := range m.sitePHPLogPaths(layout) {
			f, c := cleanLogDirectory(d)
			freed += f
			count += c
		}
		localize.Emit(ctx, logLine, localize.New("task.website_and_php_logs_cleaned_up_files", fmt.Sprintf("%d", count), fmt.Sprintf("%s", formatBytesShort(freed))))
		return freed, nil

	case "waf_logs":
		var freed int64
		var count int
		if fi, err := os.Lstat(layout.WAFLogDir()); err == nil && fi.IsDir() {
			f, c := cleanLogPath(layout.WAFLogDir(), collectorLog)
			freed += f
			count += c
		}
		if m.wafCleanup != nil {
			dbFreed, deletedRows, err := m.wafCleanup(ctx, retentionDays)
			freed += dbFreed
			if err != nil {
				return freed, err
			}
			if deletedRows > 0 || dbFreed > 0 {
				localize.Emit(ctx, logLine, localize.New("task.cleared_waf_db_more_than_the_bar", deletedRows, retentionDays, formatBytesShort(dbFreed)))
			}
		}
		localize.Emit(ctx, logLine, localize.New("task.waf_log_cleanup_completed_processing_log_file", count, formatBytesShort(freed)))
		return freed, nil

	case "system_tmp":
		cutoff := time.Now().AddDate(0, 0, -retentionDays)
		var freed int64
		var count int
		for _, d := range existingDirs([]string{"/tmp", "/var/tmp"}) {
			f, c := cleanDirContents(d, func(p string, info os.FileInfo) bool {
				return info.ModTime().Before(cutoff)
			}, false)
			freed += f
			count += c
		}
		localize.Emit(ctx, logLine, localize.New("task.system_temporary_directory_cleanup_complete_delete_expired", fmt.Sprintf("%d", count), fmt.Sprintf("%s", formatBytesShort(freed))))
		return freed, nil

	case "panel_snapshots":
		var freed int64
		for _, path := range expiredPanelSnapshots(m.installDir) {
			if err := ctx.Err(); err != nil {
				return freed, err
			}
			size, _ := statDirFiles(path, nil)
			if err := os.RemoveAll(path); err != nil {
				return freed, err
			}
			freed += size
		}
		return freed, nil

	case "site_monitor_db":
		if m.monitorCompact == nil {
			return 0, nil
		}
		return m.monitorCompact(ctx)

	default:
		return 0, localize.Error("error.unknown_cleanup_item", fmt.Sprintf("%s", id))
	}
}

func sqliteCleanupEstimate(ctx context.Context, path string) int64 {
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return 0
	}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(1000)"}).String()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return 0
	}
	sqlDB, err := db.DB()
	if err != nil {
		return 0
	}
	defer sqlDB.Close()
	bytes, _ := store.SQLiteFreeBytes(db.WithContext(ctx))
	return bytes
}

func (m *Module) scanCleanup(c *gin.Context) {
	retention := 7
	if raw := strings.TrimSpace(c.Query("retentionDays")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 365 {
			retention = v
		}
	}
	result := m.scanCleanupItems(c.Request.Context(), retention)
	locale := localize.FromRequest(c.Request)
	for i := range result.Items {
		item := &result.Items[i]
		item.Title = locale.Render(localize.New("cleanup." + item.ID + ".title"))
		item.Description = locale.Render(localize.New("cleanup."+item.ID+".description", retention))
		item.Warning = locale.Label("cleanup."+item.ID+".warning", "")
	}
	response.OK(c, result)
}

func (m *Module) runCleanup(c *gin.Context) {
	var in struct {
		ItemIDs       []string `json:"itemIds"`
		RetentionDays int      `json:"retentionDays"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.ItemIDs) == 0 {
		response.FailEvent(c, response.Invalid, "api.please_select_at_least_one_of_the")
		return
	}
	ids := make([]string, 0, len(in.ItemIDs))
	for _, id := range in.ItemIDs {
		if !isKnownCleanupItem(id) {
			response.FailEvent(c, response.Invalid, "api.invalid_cleanup_entry", fmt.Sprintf("%s", id))
			return
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	retention := in.RetentionDays
	if retention < 1 || retention > 365 {
		retention = 7
	}
	session := auth.Current(c)
	taskID, err := m.tasks.Submit(task.Meta{
		Module:     "toolbox",
		Action:     "cleanup",
		Target:     strings.Join(ids, ","),
		ResourceID: "system-cleanup",
		LockKey:    "toolbox-cleanup",
		Username:   session.User.Username,
		IP:         m.auth.ClientIP(c),
	}, func(ctx context.Context, log *task.Log) (any, error) {
		var totalFreed int64
		var failed []string
		log.Event(localize.New("task.starting_disk_cleanup_for_items_retention_days", fmt.Sprintf("%d", len(ids)), fmt.Sprintf("%d", retention)))
		for _, id := range ids {
			freed, err := m.executeCleanupItem(ctx, id, retention, log.Line)
			totalFreed += freed
			if err != nil {
				log.Event(localize.New("task.cleanup_failed", fmt.Sprintf("%s", id), err))
				failed = append(failed, id)
				continue
			}
		}
		log.Event(localize.New("task.cleanup_finished_about_freed", fmt.Sprintf("%s", formatBytesShort(totalFreed))))
		if len(failed) > 0 {
			return gin.H{"freedBytes": totalFreed, "failed": failed}, localize.Error("error.partial_cleanup_item_failed", fmt.Sprintf("%s", strings.Join(failed, ", ")))
		}
		return gin.H{"freedBytes": totalFreed}, nil
	})
	if err != nil {
		if errors.Is(err, task.ErrBusy) {
			response.FailEvent(c, response.Conflict, "api.a_garbage_removal_task_is_already_running")
			return
		}
		fail(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": taskID})
}

func scanLargeFilesOnDisk(ctx context.Context, root string, minBytes int64, limit int) ([]LargeFileItem, bool, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(root))
	if cleanRoot == "" {
		cleanRoot = "/"
	}
	if !filepath.IsAbs(cleanRoot) {
		return nil, false, localize.Error("error.scan_path_must_be_absolute")
	}
	fi, err := os.Lstat(cleanRoot)
	if err != nil {
		return nil, false, localize.Wrap("error.cannot_access_directory", 0, err)
	}
	if !fi.IsDir() {
		return nil, false, localize.Error("error.scan_path_must_be_a_directory")
	}

	skipRoots := map[string]bool{
		"/proc": true,
		"/sys":  true,
		"/dev":  true,
		"/run":  true,
	}

	deadlineCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	list := make([]LargeFileItem, 0, limit+1)
	truncated := false

	_ = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, err error) error {
		select {
		case <-deadlineCtx.Done():
			truncated = true
			return fs.SkipAll
		default:
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != cleanRoot && skipRoots[p] {
				return filepath.SkipDir
			}
			if d.Type()&os.ModeSymlink != 0 {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if info.Size() < minBytes {
			return nil
		}
		item := LargeFileItem{
			Path:      p,
			Dir:       filepath.Dir(p),
			Name:      d.Name(),
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().Format(time.RFC3339),
		}
		list = append(list, item)
		if len(list) > limit*4 {
			sort.Slice(list, func(i, j int) bool { return list[i].SizeBytes > list[j].SizeBytes })
			list = list[:limit]
		}
		return nil
	})

	sort.Slice(list, func(i, j int) bool { return list[i].SizeBytes > list[j].SizeBytes })
	if len(list) > limit {
		list = list[:limit]
	}
	return list, truncated, nil
}

func (m *Module) scanLargeFiles(c *gin.Context) {
	var in struct {
		Root      string `json:"root"`
		MinSizeMB int64  `json:"minSizeMB"`
		Limit     int    `json:"limit"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if strings.TrimSpace(in.Root) == "" {
		in.Root = "/"
	}
	if in.MinSizeMB < 1 {
		in.MinSizeMB = 100
	}
	if in.MinSizeMB > 102400 {
		in.MinSizeMB = 102400
	}
	if in.Limit < 1 {
		in.Limit = 50
	}
	if in.Limit > 200 {
		in.Limit = 200
	}
	list, truncated, err := scanLargeFilesOnDisk(c.Request.Context(), in.Root, in.MinSizeMB*1024*1024, in.Limit)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{
		"list":      list,
		"truncated": truncated,
		"root":      filepath.Clean(in.Root),
		"minSizeMB": in.MinSizeMB,
	})
}

func (m *Module) getCleanupSchedule(c *gin.Context) {
	response.OK(c, m.loadCleanupSchedule())
}

func (m *Module) saveCleanupSchedule(c *gin.Context) {
	var in CleanupSchedule
	if !response.Bind(c, &in) {
		return
	}
	if in.Weekday != -1 && in.Weekday != 101 && (in.Weekday < 0 || in.Weekday > 6) {
		response.FailEvent(c, response.Invalid, "api.invalid_time_cycle_parameter")
		return
	}
	if in.Hour < 0 || in.Hour > 23 || in.Minute < 0 || in.Minute > 59 {
		response.FailEvent(c, response.Invalid, "api.invalid_execution_time")
		return
	}
	if in.RetentionDays < 1 || in.RetentionDays > 365 {
		response.FailEvent(c, response.Invalid, "api.the_number_of_days_to_be_retained")
		return
	}
	for _, id := range in.ItemIDs {
		if !isSafeCleanupItem(id) {
			response.FailEvent(c, response.Invalid, "api.timed_automatic_clean_up_only_allows_the", fmt.Sprintf("%s", id))
			return
		}
	}
	if in.Enabled && len(in.ItemIDs) == 0 {
		response.FailEvent(c, response.Invalid, "api.select_at_least_one_of_the_safe")
		return
	}
	prev := m.loadCleanupSchedule()
	in.LastRunAt = prev.LastRunAt
	in.LastFreedBytes = prev.LastFreedBytes
	if err := m.storeCleanupSchedule(in); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, in)
}

func scheduleMatchesTime(sched CleanupSchedule, now time.Time) bool {
	if !sched.Enabled || len(sched.ItemIDs) == 0 {
		return false
	}
	if now.Hour() != sched.Hour || now.Minute() != sched.Minute {
		return false
	}
	switch sched.Weekday {
	case -1:
		return true
	case 101:
		return now.Day() == 1
	default:
		return int(now.Weekday()) == sched.Weekday
	}
}

// RunCleanupScheduler checks every 15 seconds whether an automated safe cleanup should run.
func (m *Module) RunCleanupScheduler(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var lastSlot string
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			slot := now.Format("2006-01-02 15:04")
			if slot == lastSlot {
				continue
			}
			sched := m.loadCleanupSchedule()
			if !scheduleMatchesTime(sched, now) {
				continue
			}
			lastSlot = slot
			ids := make([]string, 0, len(sched.ItemIDs))
			for _, id := range sched.ItemIDs {
				if isSafeCleanupItem(id) {
					ids = append(ids, id)
				}
			}
			if len(ids) == 0 {
				continue
			}
			retention := sched.RetentionDays
			if retention < 1 || retention > 365 {
				retention = 7
			}
			_, err := m.tasks.Submit(task.Meta{
				Module:     "toolbox",
				Action:     "cleanup-scheduled",
				Target:     strings.Join(ids, ","),
				ResourceID: "system-cleanup",
				LockKey:    "toolbox-cleanup",
				Username:   "system",
				IP:         "127.0.0.1",
			}, func(runCtx context.Context, log *task.Log) (any, error) {
				var totalFreed int64
				log.Event(localize.New("task.starting_scheduled_cleanup_for_items_retention_days", fmt.Sprintf("%d", len(ids)), fmt.Sprintf("%d", retention)))
				for _, id := range ids {
					freed, err := m.executeCleanupItem(runCtx, id, retention, log.Line)
					totalFreed += freed
					if err != nil {
						log.Event(localize.New("task.scheduled_cleanup_failed", fmt.Sprintf("%s", id), err))
						continue
					}
				}
				latest := m.loadCleanupSchedule()
				latest.LastRunAt = time.Now().Format(time.RFC3339)
				latest.LastFreedBytes = totalFreed
				_ = m.storeCleanupSchedule(latest)
				log.Event(localize.New("task.scheduled_cleanup_finished_about_freed", fmt.Sprintf("%s", formatBytesShort(totalFreed))))
				return gin.H{"freedBytes": totalFreed}, nil
			})
			if err != nil && !errors.Is(err, task.ErrBusy) {
				slog.Warn("runtime.failed_to_submit_the_scheduled_cleanup_task", "error", err)
			}
		}
	}
}
