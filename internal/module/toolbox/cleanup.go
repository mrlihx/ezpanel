package toolbox

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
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

func (m *Module) sitePHPLogDirs(layout config.Layout) []string {
	candidates := []string{
		layout.OpenRestyLogDir(),
		layout.AppLogDir("php"),
		"/www/wwwlogs",
		"/var/log/nginx",
	}
	if matches, err := filepath.Glob("/var/log/php*"); err == nil {
		candidates = append(candidates, matches...)
	}
	return existingDirs(candidates)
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

type dockerDFStats struct {
	available        bool
	imagesReclaim    int64
	buildCacheSize   int64
	stoppedCount     int
	stoppedSize      int64
	danglingVolCount int
	danglingVolSize  int64
}

func probeDockerCleanup(ctx context.Context) dockerDFStats {
	var stats dockerDFStats
	bin, err := executor.LookPath("docker")
	if err != nil {
		return stats
	}
	r, err := executor.Run(ctx, 10*time.Second, bin, "system", "df", "--format", "{{json .}}")
	if err != nil {
		return stats
	}
	stats.available = true
	sc := bufio.NewScanner(strings.NewReader(r.Stdout))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var row struct {
			Type        string `json:"Type"`
			Reclaimable string `json:"Reclaimable"`
		}
		if json.Unmarshal([]byte(line), &row) != nil {
			continue
		}
		reclaimPart := strings.Fields(row.Reclaimable)
		var bytesVal int64
		if len(reclaimPart) > 0 {
			bytesVal = parseHumanSize(reclaimPart[0])
		}
		switch row.Type {
		case "Images":
			stats.imagesReclaim = bytesVal
		case "Build Cache":
			stats.buildCacheSize = bytesVal
		case "Local Volumes":
			stats.danglingVolSize = bytesVal
		}
	}
	if r2, err := executor.Run(ctx, 8*time.Second, bin, "ps", "-a", "-f", "status=exited", "-f", "status=dead", "--format", "{{.ID}}\t{{.Size}}"); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(r2.Stdout), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			stats.stoppedCount++
			parts := strings.SplitN(line, "\t", 2)
			if len(parts) == 2 {
				firstToken := strings.Fields(parts[1])
				if len(firstToken) > 0 {
					stats.stoppedSize += parseHumanSize(firstToken[0])
				}
			}
		}
	}
	if r3, err := executor.Run(ctx, 8*time.Second, bin, "volume", "ls", "-f", "dangling=true", "-q"); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(r3.Stdout), "\n") {
			if strings.TrimSpace(line) != "" {
				stats.danglingVolCount++
			}
		}
		if stats.danglingVolCount == 0 {
			stats.danglingVolSize = 0
		}
	}
	return stats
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
	dockerStats := probeDockerCleanup(ctx)

	items := make([]CleanupItem, 0, 11)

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
	items = append(items, CleanupItem{
		ID:             "pkg_cache",
		Group:          "safe",
		Title:          "系统包管理器缓存",
		Description:    "清理 apt / dnf / yum / apk 下载的安装包缓存，不影响已安装软件",
		Risk:           "safe",
		DefaultChecked: true,
		SizeBytes:      pkgSize,
		ItemCount:      pkgCount,
		Paths:          pkgDirs,
		Available:      len(pkgDirs) > 0 || hasApt == nil || hasDnf == nil || hasYum == nil,
	})

	// 2. journal_logs (safe)
	jSize, jAvail, jPaths := probeJournalSize(ctx)
	items = append(items, CleanupItem{
		ID:             "journal_logs",
		Group:          "safe",
		Title:          "系统日志 (systemd journal)",
		Description:    fmt.Sprintf("压缩并清理超过 %d 天或超出 200 MB 的系统 journal 日志", retentionDays),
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
	for _, d := range trashTmpDirs {
		sz, cnt := statDirFiles(d, nil)
		trashSize += sz
		trashCount += cnt
	}
	items = append(items, CleanupItem{
		ID:             "panel_trash_tmp",
		Group:          "safe",
		Title:          "面板回收站与临时文件",
		Description:    "清空面板文件回收站及运行过程中产生的临时缓存文件",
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
		ID:             "panel_plugin_logs",
		Group:          "safe",
		Title:          "面板与插件运行日志",
		Description:    "清空插件运行日志及 FTP / Rsync 传输日志（活跃日志采用截断，不中断写入）",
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
		ID:             "dev_caches",
		Group:          "safe",
		Title:          "开发者工具缓存",
		Description:    "清理 npm / pip / go-build / yarn / pnpm / composer 等本地构建缓存",
		Risk:           "safe",
		DefaultChecked: true,
		SizeBytes:      devSize,
		ItemCount:      devCount,
		Paths:          devDirs,
		Available:      len(devDirs) > 0,
	})

	// 6. docker_dangling (large / attention)
	items = append(items, CleanupItem{
		ID:             "docker_dangling",
		Group:          "large",
		Title:          "Docker 悬空镜像与构建缓存",
		Description:    "清理未被引用的悬空镜像（dangling images）与 Docker BuildKit 构建缓存",
		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      dockerStats.imagesReclaim + dockerStats.buildCacheSize,
		ItemCount:      0,
		Paths:          []string{"docker image prune -f", "docker builder prune -f"},
		Available:      dockerStats.available,
	})

	// 7. docker_containers (large / attention)
	items = append(items, CleanupItem{
		ID:             "docker_containers",
		Group:          "large",
		Title:          "Docker 已停止容器",
		Description:    "移除已退出（exited / dead）的容器及其可写层，不影响运行中的容器",
		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      dockerStats.stoppedSize,
		ItemCount:      dockerStats.stoppedCount,
		Paths:          []string{"docker container prune -f"},
		Available:      dockerStats.available,
	})

	// 8. site_php_logs (large / attention)
	siteLogDirs := m.sitePHPLogDirs(layout)
	var siteLogSize int64
	var siteLogCount int
	for _, d := range siteLogDirs {
		sz, cnt := statDirFiles(d, func(p string, info os.FileInfo) bool {
			return isActiveLogFile(info.Name()) || isRotatedLogFile(info.Name())
		})
		siteLogSize += sz
		siteLogCount += cnt
	}
	items = append(items, CleanupItem{
		ID:             "site_php_logs",
		Group:          "large",
		Title:          "网站与 PHP 运行日志",
		Description:    "截断活跃的 OpenResty / Nginx / PHP 日志并删除历史归档，不影响站点服务运行",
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
			return isActiveLogFile(info.Name()) || isRotatedLogFile(info.Name())
		})
		wafSize += sz
		wafCount += cnt
	}
	if fi, err := os.Stat(wafDBPath); err == nil && !fi.IsDir() {
		wafPaths = append(wafPaths, wafDBPath)
		wafSize += fi.Size()
		wafCount++
	}
	items = append(items, CleanupItem{
		ID:             "waf_logs",
		Group:          "large",
		Title:          "WAF 攻击日志与历史记录",
		Description:    fmt.Sprintf("截断 WAF 原始事件日志 (events.jsonl) 并清理 waf.db 中 %d 天前的历史记录且压缩空间", retentionDays),
		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      wafSize,
		ItemCount:      wafCount,
		Paths:          wafPaths,
		Available:      len(wafPaths) > 0,
	})

	// 10. system_tmp (large / attention)
	tmpDirs := existingDirs([]string{"/tmp", "/var/tmp"})
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	var tmpSize int64
	var tmpCount int
	for _, d := range tmpDirs {
		sz, cnt := statDirFiles(d, func(p string, info os.FileInfo) bool {
			base := filepath.Base(p)
			if strings.HasPrefix(base, "systemd-private-") {
				return false
			}
			return info.ModTime().Before(cutoff)
		})
		tmpSize += sz
		tmpCount += cnt
	}
	items = append(items, CleanupItem{
		ID:             "system_tmp",
		Group:          "large",
		Title:          "系统临时目录过期文件",
		Description:    fmt.Sprintf("清理 /tmp 与 /var/tmp 中超过 %d 天未修改的普通文件", retentionDays),
		Risk:           "attention",
		DefaultChecked: false,
		SizeBytes:      tmpSize,
		ItemCount:      tmpCount,
		Paths:          tmpDirs,
		Available:      len(tmpDirs) > 0,
	})

	// 11. docker_volumes (large / high)
	items = append(items, CleanupItem{
		ID:             "docker_volumes",
		Group:          "large",
		Title:          "Docker 未使用数据卷",
		Description:    "清理未被任何容器挂载的本地数据卷（dangling volumes）",
		Risk:           "high",
		DefaultChecked: false,
		SizeBytes:      dockerStats.danglingVolSize,
		ItemCount:      dockerStats.danglingVolCount,
		Paths:          []string{"docker volume prune -f"},
		Available:      dockerStats.available,
		Warning:        "可能包含尚未挂载但仍有用的数据库或业务持久化数据，清理后无法恢复，请务必确认后再勾选。",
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
			logLine("执行 apt-get clean ...")
			if _, err := executor.Stream(ctx, 2*time.Minute, executor.DefaultEnv(), logLine, bin, "clean"); err != nil {
				return 0, err
			}
		}
		if bin, err := executor.LookPath("dnf"); err == nil {
			logLine("执行 dnf clean packages ...")
			_, _ = executor.Stream(ctx, 2*time.Minute, executor.DefaultEnv(), logLine, bin, "clean", "packages")
		} else if bin, err := executor.LookPath("yum"); err == nil {
			logLine("执行 yum clean packages ...")
			_, _ = executor.Stream(ctx, 2*time.Minute, executor.DefaultEnv(), logLine, bin, "clean", "packages")
		}
		after := int64(0)
		for _, d := range dirs {
			sz, _ := statDirFiles(d, nil)
			after += sz
		}
		freed := max(int64(0), before-after)
		logLine(fmt.Sprintf("系统包管理器缓存清理完成，释放约 %s", formatBytesShort(freed)))
		return freed, nil

	case "journal_logs":
		before, _, _ := probeJournalSize(ctx)
		bin, err := executor.LookPath("journalctl")
		if err != nil {
			logLine("未检测到 journalctl，跳过系统日志清理")
			return 0, nil
		}
		logLine(fmt.Sprintf("执行 journalctl --vacuum-time=%dd --vacuum-size=200M ...", retentionDays))
		_, err = executor.Stream(ctx, 2*time.Minute, executor.DefaultEnv(), logLine, bin, fmt.Sprintf("--vacuum-time=%dd", retentionDays), "--vacuum-size=200M")
		if err != nil {
			return 0, err
		}
		after, _, _ := probeJournalSize(ctx)
		freed := max(int64(0), before-after)
		logLine(fmt.Sprintf("systemd journal 日志清理完成，释放约 %s", formatBytesShort(freed)))
		return freed, nil

	case "panel_trash_tmp":
		var freed int64
		var count int
		for _, d := range existingDirs([]string{layout.TrashDir(), layout.TempDir()}) {
			f, c := cleanDirContents(d, nil, true)
			freed += f
			count += c
		}
		if m.db != nil {
			_ = m.db.WithContext(ctx).Exec("DELETE FROM trash_items").Error
		}
		logLine(fmt.Sprintf("面板回收站与临时文件清理完成：删除 %d 个文件，释放 %s", count, formatBytesShort(freed)))
		return freed, nil

	case "panel_plugin_logs":
		var freed int64
		var count int
		for _, d := range m.panelPluginLogDirs(layout) {
			f, c := cleanLogDirectory(d)
			freed += f
			count += c
		}
		logLine(fmt.Sprintf("面板与插件日志清理完成：处理 %d 个文件，释放 %s", count, formatBytesShort(freed)))
		return freed, nil

	case "dev_caches":
		var freed int64
		var count int
		for _, d := range m.devCacheDirs() {
			f, c := cleanDirContents(d, nil, true)
			freed += f
			count += c
		}
		logLine(fmt.Sprintf("开发者工具缓存清理完成：删除 %d 个文件，释放 %s", count, formatBytesShort(freed)))
		return freed, nil

	case "docker_dangling":
		bin, err := executor.LookPath("docker")
		if err != nil {
			logLine("未检测到 Docker，跳过悬空镜像清理")
			return 0, nil
		}
		before := probeDockerCleanup(ctx)
		logLine("执行 docker image prune -f ...")
		if _, err := executor.Stream(ctx, 5*time.Minute, executor.DefaultEnv(), logLine, bin, "image", "prune", "-f"); err != nil {
			return 0, err
		}
		logLine("执行 docker builder prune -f ...")
		if _, err := executor.Stream(ctx, 5*time.Minute, executor.DefaultEnv(), logLine, bin, "builder", "prune", "-f"); err != nil {
			return 0, err
		}
		after := probeDockerCleanup(ctx)
		freed := max(int64(0), (before.imagesReclaim+before.buildCacheSize)-(after.imagesReclaim+after.buildCacheSize))
		logLine(fmt.Sprintf("Docker 悬空镜像与构建缓存清理完成，释放约 %s", formatBytesShort(freed)))
		return freed, nil

	case "docker_containers":
		bin, err := executor.LookPath("docker")
		if err != nil {
			logLine("未检测到 Docker，跳过已停止容器清理")
			return 0, nil
		}
		before := probeDockerCleanup(ctx)
		logLine("执行 docker container prune -f ...")
		if _, err := executor.Stream(ctx, 3*time.Minute, executor.DefaultEnv(), logLine, bin, "container", "prune", "-f"); err != nil {
			return 0, err
		}
		after := probeDockerCleanup(ctx)
		freed := max(int64(0), before.stoppedSize-after.stoppedSize)
		logLine(fmt.Sprintf("Docker 已停止容器清理完成，释放约 %s", formatBytesShort(freed)))
		return freed, nil

	case "site_php_logs":
		var freed int64
		var count int
		for _, d := range m.sitePHPLogDirs(layout) {
			f, c := cleanLogDirectory(d)
			freed += f
			count += c
		}
		logLine(fmt.Sprintf("网站与 PHP 日志清理完成：处理 %d 个文件，释放 %s", count, formatBytesShort(freed)))
		return freed, nil

	case "waf_logs":
		var freed int64
		var count int
		if fi, err := os.Lstat(layout.WAFLogDir()); err == nil && fi.IsDir() {
			f, c := cleanLogDirectory(layout.WAFLogDir())
			freed += f
			count += c
		}
		var dbFreed, deletedRows int64
		var dbErr error
		if m.wafCleanup != nil {
			dbFreed, deletedRows, dbErr = m.wafCleanup(ctx, retentionDays)
		} else {
			wafDBPath := filepath.Join(layout.DataDir(), "waf.db")
			dbFreed, deletedRows, dbErr = cleanupWAFDatabase(wafDBPath, retentionDays)
		}
		if dbErr != nil {
			logLine(fmt.Sprintf("清理 waf.db 历史记录时出现警告：%v", dbErr))
		} else {
			freed += dbFreed
			if deletedRows > 0 || dbFreed > 0 {
				logLine(fmt.Sprintf("已清理 waf.db 中 %d 条超过 %d 天的历史记录并执行 VACUUM，释放 %s", deletedRows, retentionDays, formatBytesShort(dbFreed)))
			}
		}
		logLine(fmt.Sprintf("WAF 日志清理完成：处理 %d 个日志文件，共释放 %s", count, formatBytesShort(freed)))
		return freed, nil

	case "system_tmp":
		cutoff := time.Now().AddDate(0, 0, -retentionDays)
		var freed int64
		var count int
		for _, d := range existingDirs([]string{"/tmp", "/var/tmp"}) {
			f, c := cleanDirContents(d, func(p string, info os.FileInfo) bool {
				base := filepath.Base(p)
				if strings.HasPrefix(base, "systemd-private-") {
					return false
				}
				return info.ModTime().Before(cutoff)
			}, false)
			freed += f
			count += c
		}
		logLine(fmt.Sprintf("系统临时目录清理完成：删除 %d 个过期文件，释放 %s", count, formatBytesShort(freed)))
		return freed, nil

	case "docker_volumes":
		bin, err := executor.LookPath("docker")
		if err != nil {
			logLine("未检测到 Docker，跳过未使用数据卷清理")
			return 0, nil
		}
		before := probeDockerCleanup(ctx)
		logLine("执行 docker volume prune -f ...")
		if _, err := executor.Stream(ctx, 5*time.Minute, executor.DefaultEnv(), logLine, bin, "volume", "prune", "-f"); err != nil {
			return 0, err
		}
		after := probeDockerCleanup(ctx)
		freed := max(int64(0), before.danglingVolSize-after.danglingVolSize)
		logLine(fmt.Sprintf("Docker 未使用数据卷清理完成，释放约 %s", formatBytesShort(freed)))
		return freed, nil

	default:
		return 0, fmt.Errorf("未知的清理项：%s", id)
	}
}

func cleanupWAFDatabase(dbPath string, retentionDays int) (int64, int64, error) {
	beforeInfo, err := os.Stat(dbPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	beforeSize := beforeInfo.Size()
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", dbPath)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return 0, 0, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return 0, 0, err
	}
	defer sqlDB.Close()

	cutoff := time.Now().AddDate(0, 0, -retentionDays).Unix()
	res := db.Exec("DELETE FROM waf_events WHERE occurred_at < ?", cutoff)
	if res.Error != nil {
		return 0, 0, res.Error
	}
	deleted := res.RowsAffected
	_ = db.Exec("DELETE FROM waf_hourly_stats WHERE hour_ts < ?", cutoff)
	_ = db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	_ = db.Exec("VACUUM")

	afterSize := beforeSize
	if afterInfo, err := os.Stat(dbPath); err == nil {
		afterSize = afterInfo.Size()
	}
	return max(int64(0), beforeSize-afterSize), deleted, nil
}

func (m *Module) scanCleanup(c *gin.Context) {
	retention := 7
	if raw := strings.TrimSpace(c.Query("retentionDays")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 365 {
			retention = v
		}
	}
	result := m.scanCleanupItems(c.Request.Context(), retention)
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
		response.Fail(c, response.Invalid, "请至少选择一项需要清理的内容")
		return
	}
	ids := make([]string, 0, len(in.ItemIDs))
	for _, id := range in.ItemIDs {
		if !isKnownCleanupItem(id) {
			response.Fail(c, response.Invalid, fmt.Sprintf("无效的清理项：%s", id))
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
		log.Line(fmt.Sprintf("开始执行垃圾清理，共 %d 项（保留策略：%d 天）", len(ids), retention))
		for _, id := range ids {
			freed, err := m.executeCleanupItem(ctx, id, retention, log.Line)
			if err != nil {
				log.Line(fmt.Sprintf("[%s] 清理失败：%v", id, err))
				failed = append(failed, id)
				continue
			}
			totalFreed += freed
		}
		log.Line(fmt.Sprintf("全部清理项执行完毕，累计释放空间约 %s", formatBytesShort(totalFreed)))
		if len(failed) > 0 {
			return gin.H{"freedBytes": totalFreed, "failed": failed}, fmt.Errorf("部分清理项失败：%s", strings.Join(failed, ", "))
		}
		return gin.H{"freedBytes": totalFreed}, nil
	})
	if err != nil {
		if errors.Is(err, task.ErrBusy) {
			response.Fail(c, response.Conflict, "已有垃圾清理任务正在运行，请等待完成后再试")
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
		return nil, false, errors.New("扫描路径必须为绝对路径")
	}
	fi, err := os.Lstat(cleanRoot)
	if err != nil {
		return nil, false, fmt.Errorf("无法访问目录：%w", err)
	}
	if !fi.IsDir() {
		return nil, false, errors.New("扫描路径必须是目录")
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
		response.Fail(c, response.Invalid, err.Error())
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
		response.Fail(c, response.Invalid, "定时周期参数无效")
		return
	}
	if in.Hour < 0 || in.Hour > 23 || in.Minute < 0 || in.Minute > 59 {
		response.Fail(c, response.Invalid, "执行时间无效")
		return
	}
	if in.RetentionDays < 1 || in.RetentionDays > 365 {
		response.Fail(c, response.Invalid, "保留天数需在 1 到 365 之间")
		return
	}
	for _, id := range in.ItemIDs {
		if !isSafeCleanupItem(id) {
			response.Fail(c, response.Invalid, fmt.Sprintf("定时自动清理仅允许勾选安全清理项，不支持：%s", id))
			return
		}
	}
	if in.Enabled && len(in.ItemIDs) == 0 {
		response.Fail(c, response.Invalid, "开启定时清理时请至少选择一项安全清理项")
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
				log.Line(fmt.Sprintf("触发定时安全清理，共 %d 项（保留策略：%d 天）", len(ids), retention))
				for _, id := range ids {
					freed, err := m.executeCleanupItem(runCtx, id, retention, log.Line)
					if err != nil {
						log.Line(fmt.Sprintf("[%s] 定时清理失败：%v", id, err))
						continue
					}
					totalFreed += freed
				}
				latest := m.loadCleanupSchedule()
				latest.LastRunAt = time.Now().Format(time.RFC3339)
				latest.LastFreedBytes = totalFreed
				_ = m.storeCleanupSchedule(latest)
				log.Line(fmt.Sprintf("定时安全清理完成，共释放空间约 %s", formatBytesShort(totalFreed)))
				return gin.H{"freedBytes": totalFreed}, nil
			})
			if err != nil && !errors.Is(err, task.ErrBusy) {
				slog.Warn("提交定时垃圾清理任务失败", "error", err)
			}
		}
	}
}
