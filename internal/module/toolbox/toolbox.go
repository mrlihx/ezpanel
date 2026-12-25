package toolbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/docker"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	installDir     string
	startedAt      time.Time
	db             *gorm.DB
	tasks          *task.Manager
	auth           *auth.Service
	mu             sync.Mutex
	swapMu         sync.Mutex
	ipMu           sync.Mutex
	ipTry          *ipTrial
	dockerUsage    func(context.Context) (docker.CleanupUsage, error)
	monitorCompact func(context.Context) (int64, error)
	wafCleanup     func(ctx context.Context, retentionDays int) (int64, int64, error)
}

func (m *Module) SetDockerUsage(fn func(context.Context) (docker.CleanupUsage, error)) {
	m.dockerUsage = fn
}

func (m *Module) SetMonitorCompact(fn func(context.Context) (int64, error)) {
	m.monitorCompact = fn
}

func (m *Module) SetWAFCleanup(fn func(ctx context.Context, retentionDays int) (int64, int64, error)) {
	m.wafCleanup = fn
}

func New(db *gorm.DB, tasks *task.Manager, a *auth.Service, installDir string) *Module {
	return &Module{db: db, tasks: tasks, auth: a, installDir: installDir, startedAt: time.Now()}
}
func (m *Module) Name() string { return "toolbox" }
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/toolbox", func(c *gin.Context) {
		switch c.Request.Method {
		case "POST", "PUT", "PATCH", "DELETE":
			switch c.Request.URL.Path {
			case "/api/toolbox/dns/test", "/api/toolbox/mirrors/test", "/api/toolbox/cleanup/large-files":
			default:
				auth.RequireAdminSession(c)
			}
		}
	})
	r.GET("/:section", m.read)
	r.PUT("/:section", m.save)
	r.GET("/ip", m.readIP)
	r.GET("/disks", m.readDisks)
	r.PUT("/disks", m.changeMount)
	r.PUT("/ip", m.tryIP)
	r.POST("/ip/:action", m.finishIP)
	r.POST("/dns/test", m.testDNS)
	r.POST("/mirrors/test", m.testMirrors)
	r.POST("/time/sync", m.syncTime)
	r.POST("/audit/setup", m.setupAudit)
	r.GET("/cleanup/scan", m.scanCleanup)
	r.POST("/cleanup/run", m.runCleanup)
	r.POST("/cleanup/large-files", m.scanLargeFiles)
	r.GET("/cleanup/schedule", m.getCleanupSchedule)
	r.PUT("/cleanup/schedule", m.saveCleanupSchedule)
	r.GET("/systemd/services", m.listSystemdServices)
	r.POST("/systemd/services/:name/action", m.systemdServiceAction)
	r.GET("/systemd/services/:name/logs", m.systemdServiceLogs)
}
func fail(c *gin.Context, e error) { response.FailError(c, response.System, e) }
func command(ctx context.Context, name string, args ...string) (string, error) {
	bin, e := executor.LookPath(name)
	if e != nil {
		return "", localize.Error("error.not_provided_by_system_please_install_the", fmt.Sprintf("%s", name))
	}
	timeout := 30 * time.Second
	if name == "dd" || name == "swapoff" {
		timeout = 10 * time.Minute
	}
	r, e := executor.Run(ctx, timeout, bin, args...)
	if e != nil {
		return r.Stdout, localize.Error("error.operation_failed_2", fmt.Sprintf("%s", name), fmt.Sprintf("%s", strings.TrimSpace(r.Stderr)))
	}
	return r.Stdout, nil
}
func revision(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// 写入前保留文件备份，使用同目录临时文件，保留现有权限和所有者。
func writeConfig(path string, b []byte, mode os.FileMode) error {
	old, e := os.ReadFile(path)
	exists := e == nil
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	uid, gid := -1, -1
	if info, e := os.Stat(path); e == nil {
		mode = info.Mode().Perm()
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			uid, gid = int(stat.Uid), int(stat.Gid)
		}
	}
	if e = os.MkdirAll(filepath.Dir(path), 0755); e != nil {
		return e
	}
	if exists {
		if e = os.WriteFile(path+".panel-backup", old, 0600); e != nil {
			return e
		}
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".ezpanel-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(mode); e != nil {
		f.Close()
		return e
	}
	if uid >= 0 {
		if e = f.Chown(uid, gid); e != nil {
			f.Close()
			return e
		}
	}
	_, e = f.Write(b)
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func memory() map[string]int64 {
	out := map[string]int64{}
	b, _ := os.ReadFile("/proc/meminfo")
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 {
			n, _ := strconv.ParseInt(fields[1], 10, 64)
			out[strings.TrimSuffix(fields[0], ":")] = n * 1024
		}
	}
	return out
}
func (m *Module) read(c *gin.Context) {
	ctx := c.Request.Context()
	var data any
	var e error
	switch c.Param("section") {
	case "dns":
		b, err := os.ReadFile("/etc/resolv.conf")
		if err != nil {
			fail(c, err)
			return
		}
		servers := []string{}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 && f[0] == "nameserver" {
				servers = append(servers, f[1])
			}
		}
		managed, _ := os.ReadFile("/etc/systemd/resolved.conf.d/90-ezpanel.conf")
		for _, line := range strings.Split(string(managed), "\n") {
			if strings.HasPrefix(line, "DNS=") {
				servers = strings.Fields(strings.TrimPrefix(line, "DNS="))
			}
		}
		locale := localize.FromRequest(c.Request)
		providers := slices.Clone(dnsProviders)
		for i := range providers {
			provider := &providers[i]
			provider.Name = locale.Label("toolbox.provider.dns."+provider.ID, provider.Name)
		}
		data = gin.H{"servers": servers, "content": string(b), "providers": providers}
	case "swap":
		b, err := os.ReadFile("/proc/swaps")
		if err != nil {
			fail(c, err)
			return
		}
		ownMB := int64(0)
		if info, err := os.Stat(swapPath); err == nil {
			ownMB = info.Size() >> 20
		}
		mem := memory()
		data = gin.H{"total": mem["SwapTotal"], "used": mem["SwapTotal"] - mem["SwapFree"], "free": mem["SwapFree"], "ownMB": ownMB, "entries": string(b), "path": swapPath}
	case "time":
		var status timeStatus
		status, e = readTimeStatus(ctx)
		if e == nil {
			var zones string
			zones, e = command(ctx, "timedatectl", "list-timezones")
			data = gin.H{"now": time.Now().UTC().Format(time.RFC3339), "zone": status.Zone, "zones": strings.Fields(zones), "synchronized": status.Synchronized, "service": status.Service, "serviceActive": status.ServiceActive}
		}
	case "ramdisk":
		b, err := os.ReadFile("/proc/mounts")
		if err != nil {
			fail(c, err)
			return
		}
		mounted := false
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) > 2 && f[1] == ramPath && f[2] == "tmpfs" {
				mounted = true
			}
		}
		var stat syscall.Statfs_t
		var size uint64
		if mounted && syscall.Statfs(ramPath, &stat) == nil {
			size = stat.Blocks * uint64(stat.Bsize)
		}
		data = gin.H{"path": ramPath, "mounted": mounted, "sizeMB": size >> 20, "memory": memory()["MemTotal"]}
	case "hosts":
		b, err := os.ReadFile("/etc/hosts")
		e = err
		data = gin.H{"content": string(b), "revision": revision(b), "path": "/etc/hosts"}
	case "mirrors":
		data, e = m.readMirrors(localize.FromRequest(c.Request))
	case "commands":
		var row store.Setting
		err := m.db.Where("key = ?", "toolbox.commands").First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			data = gin.H{"list": []savedCommand{}}
		} else if err != nil {
			e = err
		} else {
			var rows []savedCommand
			e = json.Unmarshal([]byte(row.Value), &rows)
			data = gin.H{"list": rows}
		}
	case "audit":
		page, size, ok := response.Page(c, 100, 20)
		if !ok {
			return
		}
		rows, total, err := store.QueryOpLogs(m.db, store.OpLogFilter{
			Modules: []string{"terminal", "toolbox"},
			Page:    page,
			Size:    size,
		})
		if err != nil {
			response.FailEvent(c, response.System, "api.audit_log_unavailable")
			return
		}
		locale := localize.FromRequest(c.Request)
		for i := range rows {
			rows[i].Target = locale.AuditTarget(rows[i].Target)
			rows[i].ErrorMsg = locale.Record(rows[i].ErrorMsg)
		}
		installed := false
		if _, err := executor.LookPath("auditctl"); err == nil {
			installed = true
		}
		rules, _ := command(ctx, "auditctl", "-l")
		content := ""
		if installed {
			content, _ = command(ctx, "ausearch", "-k", "ezpanel-command", "-ts", "today", "-i")
		}
		data = gin.H{"list": rows, "total": total, "installed": installed, "enabled": strings.Contains(rules, "ezpanel-command"), "rules": rules, "content": content}
	default:
		response.FailEvent(c, response.NotFound, "api.tools_do_not_exist")
		return
	}
	if e != nil {
		fail(c, e)
		return
	}
	response.OK(c, data)
}

type savedCommand struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}
type settingInput struct {
	Servers  []string       `json:"servers"`
	SizeMB   int            `json:"sizeMB"`
	Zone     string         `json:"zone"`
	Content  string         `json:"content"`
	Revision string         `json:"revision"`
	List     []savedCommand `json:"list"`
	Kind     string         `json:"kind"`
	Provider string         `json:"provider"`
	Enabled  bool           `json:"enabled"`
}

func (m *Module) save(c *gin.Context) {
	var in settingInput
	if !response.Bind(c, &in) {
		return
	}
	section := c.Param("section")
	if section == "swap" {
		m.swapMu.Lock()
		defer m.swapMu.Unlock()
	} else {
		m.mu.Lock()
		defer m.mu.Unlock()
	}
	ctx := c.Request.Context()
	var e error
	switch section {
	case "dns":
		if len(in.Servers) < 1 || len(in.Servers) > 2 {
			response.FailEvent(c, response.Invalid, "api.please_enter_the_master_dns_and_optional")
			return
		}
		for _, v := range in.Servers {
			if net.ParseIP(v) == nil {
				response.FailEvent(c, response.Invalid, "api.dns_must_be_a_valid_ip_address")
				return
			}
		}
		e = m.saveDNS(ctx, in.Servers)
	case "swap":
		if in.SizeMB < 0 || in.SizeMB > 16384 {
			response.FailEvent(c, response.Invalid, "api.swap_size_must_be_0_to_16384")
			return
		}
		e = m.saveSwap(ctx, in.SizeMB)
	case "time":
		zones, err := command(ctx, "timedatectl", "list-timezones")
		if err != nil {
			e = err
			break
		}
		valid := false
		for _, zone := range strings.Fields(zones) {
			if zone == in.Zone {
				valid = true
				break
			}
		}
		if !valid {
			response.FailEvent(c, response.Invalid, "api.select_a_valid_system_time_zone")
			return
		}
		_, e = command(ctx, "timedatectl", "set-timezone", in.Zone)
	case "ramdisk":
		if in.SizeMB < 0 || int64(in.SizeMB) > (memory()["MemTotal"]/2)>>20 {
			response.FailEvent(c, response.Invalid, "api.the_memory_disk_capacity_cannot_exceed_half")
			return
		}
		e = m.saveRAM(ctx, in.SizeMB)
	case "hosts":
		if len(in.Content) > 1<<20 || strings.ContainsRune(in.Content, 0) {
			response.FailEvent(c, response.Invalid, "api.posts_content_is_too_long_or_empty")
			return
		}
		for _, line := range strings.Split(in.Content, "\n") {
			line, _, _ = strings.Cut(line, "#")
			f := strings.Fields(line)
			if len(f) == 0 {
				continue
			}
			if len(f) < 2 || net.ParseIP(f[0]) == nil {
				response.FailEvent(c, response.Invalid, "api.postes_must_be_ip_and_hostnames_for")
				return
			}
		}
		b, err := os.ReadFile("/etc/hosts")
		if err != nil {
			e = err
			break
		}
		if revision(b) != in.Revision {
			response.FailEvent(c, response.Conflict, "api.mosts_modified_reload")
			return
		}
		e = writeConfig("/etc/hosts", []byte(in.Content), 0644)
	case "mirrors":
		e = m.saveMirror(ctx, in.Kind, in.Provider)
	case "commands":
		if len(in.List) > 100 {
			response.FailEvent(c, response.Invalid, "api.save_up_to_100_commands")
			return
		}
		for _, row := range in.List {
			if strings.TrimSpace(row.Name) == "" || len(row.Name) > 64 || strings.TrimSpace(row.Command) == "" || len(row.Command) > 4096 || strings.ContainsRune(row.Command, 0) {
				response.FailEvent(c, response.Invalid, "api.invalid_command_name_or_content")
				return
			}
		}
		var b []byte
		b, e = json.Marshal(in.List)
		if e == nil {
			e = m.db.Save(&store.Setting{Key: "toolbox.commands", Value: string(b)}).Error
		}
	case "audit":
		e = m.saveAudit(ctx, in.Enabled)
	default:
		response.FailEvent(c, response.NotFound, "api.tools_do_not_exist")
		return
	}
	if e != nil {
		fail(c, e)
		return
	}
	response.OK(c, gin.H{"saved": true})
}
