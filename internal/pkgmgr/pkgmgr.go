package pkgmgr

import (
	"context"
	"errors"
	"ezpanel/internal/catalog"
	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrUnsupported = localize.Error("error.controlled_management_is_not_supported_by_the")
var ErrBusy = localize.Error("error.software_installation_uninstalling_or_service_operation_running")

type System struct {
	ID      string `json:"id"`
	Manager string `json:"manager"`
	Command string `json:"-"`
}
type State struct {
	DisplayName         string   `json:"displayName,omitempty"`
	RunningInstances    int      `json:"runningInstances,omitempty"`
	InstanceCount       int      `json:"instanceCount"`
	InstallDir          string   `json:"installDir,omitempty"`
	DataDir             string   `json:"dataDir,omitempty"`
	InitialPasswordPath string   `json:"initialPasswordPath,omitempty"`
	Updateable          bool     `json:"updateable"`
	UpdateVersion       string   `json:"updateVersion"`
	UpdateNotice        string   `json:"updateNotice"`
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Installed           bool     `json:"installed"`
	ComposeMissing      bool     `json:"composeMissing,omitempty"`
	Running             *bool    `json:"running"`
	Version             *string  `json:"version"`
	InstalledVersions   []string `json:"installedVersions,omitempty"`
	PkgManager          string   `json:"pkgManager"`
	PkgManagerLabel     string   `json:"pkgManagerLabel,omitempty"`
	PkgManagerCode      string   `json:"-"`
	Manageable          bool     `json:"manageable"`
	Category            string   `json:"category"`
	Description         string   `json:"description"`
	Installable         bool     `json:"installable"`
	Uninstallable       bool     `json:"uninstallable"`
	UsedBySites         []string `json:"usedBySites,omitempty"`
	Reason              string   `json:"reason"`
	Unit                string   `json:"-"`
	rsyncDetached       bool
	packages            []string
}
type application struct {
	id, name, category, description string
	binaries, units, apt, rpm       []string
}

var applications = []application{
	{id: "phpmyadmin", name: "phpMyAdmin", category: "tools", description: "通过面板内的浏览器界面管理 MySQL 数据库，使用已安装的兼容 PHP 环境"},
	{id: "frp", name: "Frp服务", category: "tools", description: "为内网 Web、TCP 和 UDP 服务提供公网访问，支持管理 frps 和 frpc"},
	{id: "openresty", name: "OpenResty", category: "web", description: "为网站提供 HTTP、HTTPS 和反向代理，统一接入 PHP 站点与应用项目"},
	{id: "python", name: "Python", category: "web", description: "运行 Django、Flask 等 Python Web 项目，支持独立虚拟环境与 WSGI 启动"},
	{id: "nodejs", name: "Node.js", category: "web", description: "运行 Node.js Web 项目，支持 package.json 脚本、入口文件与 npm、pnpm、Yarn"},
	{id: "go", name: "Go", category: "web", description: "运行 Go Web 服务，支持可执行文件、Go 源码和自定义启动命令"},
	{id: "java", name: "Java", category: "web", description: "使用 Eclipse Temurin JDK 运行 Spring Boot 等 Java Web 服务，支持 JAR 和自定义命令"},
	{id: "tomcat", name: "Tomcat", category: "web", description: "部署 Servlet、JSP 和 Spring MVC 的 WAR 应用，运行环境自带 Java，可在 Java 项目中直接选用"},
	{id: "bun", name: "Bun", category: "web", description: "高性能一体化 JavaScript / TypeScript 运行时与包管理器，兼容 Node.js 生态"},
	{id: "dotnet", name: ".NET", category: "web", description: "微软跨平台 .NET 运行时，支持运行 ASP.NET Core 与 C# Web 服务"},
	{"ftp", "Pure-FTPd", "tools", "为 FTP 客户端提供文件上传和下载，支持在面板管理 FTP 账号", []string{"pure-ftpd"}, []string{"pure-ftpd.service"}, []string{"pure-ftpd"}, []string{"pure-ftpd"}},
	{"fail2ban", "Fail2ban", "tools", "根据登录与服务日志自动封禁重复失败的访问，适合保护 SSH 等服务", []string{"fail2ban-client"}, []string{"fail2ban.service"}, []string{"fail2ban"}, []string{"fail2ban-server", "fail2ban"}},
	{"supervisor", "Supervisor", "tools", "管理宿主机的后台进程、启动命令、重启策略和运行日志", []string{"supervisord"}, []string{"supervisor.service", "supervisord.service"}, []string{"supervisor"}, []string{"supervisor"}},
	{"clamav", "ClamAV", "tools", "使用本机病毒库扫描网站文件，支持在面板配置定时扫描", []string{"clamd"}, []string{"clamav-daemon.service", "clamd@scan.service"}, []string{"clamav-daemon", "clamav", "clamav-freshclam", "clamdscan"}, []string{"clamd", "clamav", "clamav-update"}},
	{"rsync", "Rsync", "tools", "在服务器之间增量同步文件，支持管理发送任务、接收模块和访问权限", []string{"rsync"}, []string{"rsync.service", "rsyncd.service"}, []string{"rsync"}, []string{"rsync-daemon", "rsync"}},
	{id: "syncthing", name: "Syncthing", category: "tools", description: "跨服务器实时加密文件双向同步，支持多设备配对、共享目录管理、忽略规则与冲突文件清理"},
	{id: "cloudflared", name: "Cloudflared", category: "tools", description: "Cloudflare Tunnel 宿主机客户端，无需公网 IP 即可安全穿透本机与内网服务"},
	{id: "tailscale", name: "Tailscale", category: "tools", description: "基于 WireGuard 的零配置内网组网工具，支持官方网络与自建 Headscale 控制面"},
	{"mongodb", "MongoDB", "database", "存储 JSON 风格的文档数据，支持多实例，默认仅本机访问", []string{"mongod"}, []string{"mongod.service"}, []string{"mongodb-org-server"}, []string{"mongodb-org-server"}},
	{"postgresql", "PostgreSQL", "database", "适合事务与复杂查询的关系型数据库，支持多实例，默认仅本机访问", []string{"postgres"}, []string{"postgresql.service"}, []string{"postgresql"}, []string{"postgresql-server"}},
	{"memcached", "Memcached", "database", "为应用提供临时键值缓存，默认仅本机 TCP 访问", []string{"memcached"}, []string{"memcached.service"}, []string{"memcached"}, []string{"memcached"}},
	{"nginx", "Nginx", "web", "HTTP 与反向代理服务器", []string{"nginx"}, []string{"nginx.service"}, []string{"nginx", "nginx-core", "nginx-full", "nginx-light", "nginx-extras", "nginx-common", "libnginx-mod-http-geoip", "libnginx-mod-http-geoip2", "libnginx-mod-http-image-filter", "libnginx-mod-http-xslt-filter", "libnginx-mod-mail", "libnginx-mod-stream", "libnginx-mod-stream-geoip", "libnginx-mod-stream-geoip2", "libnginx-mod-http-perl", "libnginx-mod-http-auth-pam", "libnginx-mod-http-dav-ext", "libnginx-mod-http-echo", "libnginx-mod-http-fancyindex", "libnginx-mod-http-headers-more-filter", "libnginx-mod-http-lua", "libnginx-mod-http-ndk", "libnginx-mod-http-subs-filter", "libnginx-mod-http-upstream-fair", "libnginx-mod-nchan"}, []string{"nginx", "nginx-core", "nginx-filesystem"}},
	{"mysql", "MySQL", "database", "常用于网站、商城和业务系统的关系型数据库，支持多实例管理", []string{"mysqld"}, []string{"mysql.service", "mysqld.service"}, []string{"mysql-server", "mysql-server-8.0", "mysql-server-8.4", "mysql-server-core-8.0", "mysql-server-core-8.4", "mysql-community-server", "mysql-community-server-core"}, []string{"mysql-server", "community-mysql-server", "mysql-community-server"}},
	{"mariadb", "MariaDB", "database", "MariaDB 数据库服务器；与 MySQL 互斥", []string{"mariadbd", "mysqld"}, []string{"mariadb.service", "mysql.service", "mysqld.service"}, []string{"mariadb-server", "mariadb-server-core", "mariadb-server-10.11", "mariadb-server-core-10.11", "mariadb-server-10.6", "mariadb-server-core-10.6", "mariadb-server-10.5", "mariadb-server-core-10.5", "mariadb-plugin-provider-bzip2", "mariadb-plugin-provider-lz4", "mariadb-plugin-provider-lzma", "mariadb-plugin-provider-lzo", "mariadb-plugin-provider-snappy"}, []string{"mariadb-server", "MariaDB-server"}},
	{"redis", "Redis", "database", "用于缓存、会话和队列的内存数据库，支持多实例和持久化配置", []string{"redis-server"}, []string{"redis-server.service", "redis.service"}, []string{"redis-server", "redis-tools"}, []string{"redis"}},
	{"mysql-client", "MySQL 客户端", "tools", "系统仓库提供的 MySQL 协议客户端，具体提供者取决于发行版", []string{"mysql", "mariadb"}, nil, []string{"default-mysql-client", "mysql-client", "mysql-client-8.0", "mysql-client-8.4", "mysql-client-core-8.0", "mysql-client-core-8.4", "mysql-community-client", "mysql-community-client-core", "mariadb-client", "mariadb-client-core", "mariadb-client-10.11", "mariadb-client-core-10.11", "mariadb-client-10.6", "mariadb-client-core-10.6", "mariadb-client-10.5", "mariadb-client-core-10.5"}, []string{"mariadb", "mysql", "community-mysql", "mysql-community-client", "MariaDB-client"}},
	{"docker", "Docker", "web", "运行容器与 Compose 项目，为面板的容器应用和运行环境提供基础", []string{"dockerd"}, []string{"docker.service"}, []string{"docker.io"}, []string{"moby-engine", "docker"}},
}

func app(id string) (application, bool) {
	for _, a := range applications {
		if a.id == id {
			return a, true
		}
	}
	return application{}, false
}
func ValidID(id string) bool { _, ok := app(id); return ok }
func Name(id string) string  { a, _ := app(id); return a.name }

func ApplicationNames() map[string]string {
	names := make(map[string]string, len(applications))
	for _, app := range applications {
		names[app.id] = app.name
	}
	return names
}
func (a application) packagesFor(sys System) []string {
	if sys.Manager == "apt-get" {
		return a.apt
	}
	return a.rpm
}
func contains(values []string, value string) bool {
	return slices.Contains(values, value)
}

type Manager struct {
	cfg                      config.Config
	appCatalog               *catalog.Store
	sourcesMu                sync.Mutex
	sourceCache              map[string]versionCache
	refreshMu                sync.Mutex
	refreshLocks             map[string]*sync.Mutex
	ReadFile                 func(string) ([]byte, error)
	LookPath                 func(string) (string, error)
	Run                      func(context.Context, time.Duration, []string, string, ...string) (executor.Result, error)
	Stream                   func(context.Context, time.Duration, []string, func(string), string, ...string) (executor.Result, error)
	mu                       sync.Mutex
	installing               map[string]bool
	packageLock              chan struct{}
	lastAptUpdate            time.Time
	detectMu                 sync.Mutex
	detectCached             bool
	detectSys                System
	services                 map[string]bool
	syncDBPort               func(context.Context, string, string, int, bool, string, bool) error
	removeDBReplicationPeers func(context.Context, string, string) error
	onMySQLStarted           func(context.Context, string)
	systemdDir               string
}

func (m *Manager) systemdUnitDir() string {
	if m.systemdDir != "" {
		return m.systemdDir
	}
	return "/etc/systemd/system"
}

func New() *Manager {
	return &Manager{ReadFile: os.ReadFile, LookPath: executor.LookPath, Run: executor.RunEnv, Stream: executor.Stream, services: map[string]bool{}, installing: map[string]bool{}, sourceCache: map[string]versionCache{}, refreshLocks: map[string]*sync.Mutex{}, packageLock: make(chan struct{}, 1)}
}

func (m *Manager) acquirePackageLock(ctx context.Context) (func(), error) {
	select {
	case m.packageLock <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-m.packageLock
			return nil, err
		}
		return func() { <-m.packageLock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *Manager) Configure(c config.Config)        { m.cfg = c }
func (m *Manager) SetCatalog(source *catalog.Store) { m.appCatalog = source }
func (m *Manager) SetDatabasePortSync(sync func(context.Context, string, string, int, bool, string, bool) error) {
	m.syncDBPort = sync
}
func (m *Manager) SetDatabaseReplicationPeerRemoval(remove func(context.Context, string, string) error) {
	m.removeDBReplicationPeers = remove
}
func (m *Manager) SetMySQLPostStartHook(fn func(context.Context, string)) {
	m.onMySQLStarted = fn
}
func (m *Manager) Detect() (System, error) {
	m.detectMu.Lock()
	if m.detectCached {
		sys := m.detectSys
		m.detectMu.Unlock()
		return sys, nil
	}
	m.detectMu.Unlock()
	b, e := m.ReadFile("/etc/os-release")
	if e != nil {
		return System{}, ErrUnsupported
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			values[k] = strings.Trim(v, "\"'")
		}
	}
	id := values["ID"]
	var candidates []string
	switch id {
	case "debian", "ubuntu":
		candidates = []string{"apt-get"}
	case "rhel", "centos", "rocky", "almalinux", "fedora", "ol", "amzn":
		candidates = []string{"dnf", "yum"}
	default:
		return System{}, ErrUnsupported
	}
	pid, e := m.ReadFile("/proc/1/comm")
	if e != nil || strings.TrimSpace(string(pid)) != "systemd" {
		return System{}, ErrUnsupported
	}
	for _, name := range candidates {
		if path, e := m.LookPath(name); e == nil {
			sys := System{ID: id, Manager: name, Command: path}
			m.detectMu.Lock()
			m.detectSys = sys
			m.detectCached = true
			m.detectMu.Unlock()
			return sys, nil
		}
	}
	return System{}, ErrUnsupported
}

var versionPattern = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)+(?:[-+][a-zA-Z0-9.]+)?`)

func (m *Manager) Status(ctx context.Context, id string) (State, error) {
	if id == "frp" {
		return m.frpStatus(ctx)
	}
	if id == "syncthing" {
		return m.syncthingStatus(ctx)
	}
	if id == "cloudflared" {
		return m.cloudflaredStatus(ctx)
	}
	if id == "tailscale" {
		return m.tailscaleStatus(ctx)
	}
	if UsesDocker(id) {
		return m.dockerStatus(ctx, id)
	}
	a, ok := app(id)
	if !ok {
		return State{}, ErrUnsupported
	}
	if state, owned, err := m.sourceStatus(ctx, id); owned {
		return state, err
	}
	state := State{ID: id, Name: a.name, Category: a.category, Description: a.description}
	if id == "phpmyadmin" {
		return state, nil
	}
	sys, e := m.Detect()
	if e != nil {
		state.Reason = localize.StoreError(e)
		return state, e
	}
	state.PkgManager = sys.Manager
	aliases := a.packagesFor(sys)
	hostTool := isHostTool(id)
	// 同一应用的拆分包一次查询，避免商店轮询逐别名启动命令。
	var r executor.Result
	if sys.Manager == "apt-get" {
		format := "${binary:Package}\t${db:Status-Status}"
		if hostTool {
			format += "\t${Version}"
		}
		args := append([]string{"-W", "-f=" + format + "\n"}, aliases...)
		r, e = m.Run(ctx, 30*time.Second, nil, "/usr/bin/dpkg-query", args...)
	} else {
		args := append([]string{"-q", "--qf", "%{NAME} installed %{VERSION}-%{RELEASE}\n"}, aliases...)
		r, e = m.Run(ctx, 30*time.Second, nil, "/usr/bin/rpm", args...)
	}
	// 不存在的候选包可令整次查询退出1，已安装部分仍在标准输出。
	if r.Truncated || (e != nil && r.ExitCode != 1) {
		err := localize.Error("software.reason.failed_to_read_system_package_state")
		state.Reason = localize.StoreError(err)
		return state, err
	}
	if ctx.Err() != nil {
		return state, ctx.Err()
	}
	for _, line := range strings.Split(r.Stdout, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[1] != "installed" {
			continue
		}
		name, _, _ := strings.Cut(fields[0], ":")
		if contains(aliases, name) {
			state.packages = append(state.packages, name)
			if hostTool && name == aliases[0] && len(fields) == 3 {
				state.Version = &fields[2]
			}
		}
	}
	for _, pkg := range state.packages {
		if hostTool && pkg != aliases[0] {
			continue
		}
		if pkg != "nginx-common" && pkg != "nginx-filesystem" && pkg != "redis-tools" && !strings.HasPrefix(pkg, "libnginx-mod-") && !strings.HasPrefix(pkg, "mariadb-plugin-provider-") {
			state.Installed = true
		}
	}
	unmanaged := false
	for _, binary := range a.binaries {
		path, err := m.LookPath(binary)
		if err != nil {
			continue
		}
		arg := "--version"
		if id == "nginx" {
			arg = "-v"
		}
		if id == "memcached" {
			arg = "-h"
		}
		if !hostTool {
			r, err := m.Run(ctx, 30*time.Second, nil, path, arg)
			if err != nil {
				state.Reason = localize.Encode(localize.New("software.reason.could_not_read_the_program_version_could"))
				unmanaged = true
				state.Installed = true
				continue
			}
			output := r.Stdout + " " + r.Stderr
			// mysqld 可能是 MariaDB 的兼容入口，必须按版本提供者区分。
			maria := strings.Contains(strings.ToLower(output), "mariadb")
			if (id == "mysql" && maria) || (id == "mariadb" && !maria) {
				continue
			}
			if v := versionPattern.FindString(output); v != "" {
				state.Version = &v
			}
		}
		ownerPath := path
		if real, err := filepath.EvalSymlinks(path); err == nil {
			ownerPath = real
		}
		var owner executor.Result
		if sys.Manager == "apt-get" {
			owner, err = m.Run(ctx, 30*time.Second, nil, "/usr/bin/dpkg-query", "-S", ownerPath)
		} else {
			owner, err = m.Run(ctx, 30*time.Second, nil, "/usr/bin/rpm", "-qf", "--qf", "%{NAME}\n", ownerPath)
		}
		owned := false
		if err == nil {
			for _, line := range strings.Split(owner.Stdout, "\n") {
				name := strings.TrimSpace(line)
				if sys.Manager == "apt-get" {
					name, _, _ = strings.Cut(name, ":")
				}
				if contains(aliases, name) && contains(state.packages, name) {
					owned = true
				}
			}
		}
		if !owned {
			unmanaged = true
			state.Reason = localize.Encode(localize.New("software.reason.non_storage_take_over_program_detected_does"))
		}
		if !hostTool || !owned {
			state.Installed = true
		}
	}
	if state.Installed && !unmanaged {
		for _, unit := range a.units {
			r, err := m.Run(ctx, 30*time.Second, nil, "/usr/bin/systemctl", "show", unit, "--property=LoadState", "--value")
			if err == nil && strings.TrimSpace(r.Stdout) == "loaded" {
				state.Unit = unit
				break
			}
		}
		if state.Unit != "" {
			r, _ := m.Run(ctx, 30*time.Second, nil, "/usr/bin/systemctl", "is-active", state.Unit)
			running := strings.TrimSpace(r.Stdout) == "active"
			state.Running = &running
		}
	}
	state.Uninstallable = state.Installed && len(state.packages) > 0 && !unmanaged
	state.Manageable = state.Uninstallable && (len(a.units) == 0 || state.Unit != "")
	if hostTool && state.Manageable && state.Version != nil && sys.Manager == "apt-get" {
		state.Updateable = true
		m.sourcesMu.Lock()
		cache := m.sourceCache[id+":system"]
		m.sourcesMu.Unlock()
		if len(cache.List) != 0 && m.newerDebPackage(ctx, cache.List[0].Version, *state.Version) {
			state.UpdateVersion = cache.List[0].Version
		}
	}
	if state.Installed && !unmanaged && len(a.units) > 0 && state.Unit == "" && state.Reason == "" {
		state.Reason = localize.Encode(localize.New("software.reason.undetected_administrative_services_re_installable_after_unloaded"))
	}
	if state.Installed && !state.Uninstallable && state.Reason == "" {
		state.Reason = localize.Encode(localize.New("software.reason.software_is_not_part_of_a_manageable"))
	}
	if id == "rsync" && state.Manageable && state.Running != nil && !*state.Running {
		if _, err := os.Stat(m.rsyncDetachedPath()); err == nil {
			state.Installed, state.Manageable, state.Uninstallable, state.Updateable = false, false, false, false
			state.Running = nil
			state.rsyncDetached = true
			state.Reason = localize.Encode(localize.New("software.reason.the_system_rsync_package_has_been_retained"))
		}
	}
	return state, nil
}

// candidate 仅查询当前系统已配置仓库，不添加源或切换数据库提供者。
func (m *Manager) candidate(ctx context.Context, sys System, a application) (string, error) {
	packages := a.packagesFor(sys)
	// 二进制拆分包仅用于识别/卸载，安装只使用发行版入口包。
	var candidates []string
	switch a.id {
	case "nginx":
		candidates = []string{"nginx"}
	case "mysql":
		candidates = []string{"mysql-server", "community-mysql-server"}
	case "mariadb":
		candidates = []string{"mariadb-server"}
	case "redis":
		candidates = packages[:1]
	case "mysql-client":
		if sys.Manager == "apt-get" {
			candidates = []string{"default-mysql-client", "mysql-client", "mariadb-client"}
		} else {
			candidates = []string{"mariadb", "mysql", "community-mysql"}
		}
	case "docker":
		candidates = packages
	}
	for _, pkg := range candidates {
		if sys.Manager == "apt-get" {
			path, e := m.LookPath("apt-cache")
			if e != nil {
				return "", e
			}
			r, e := m.Run(ctx, 30*time.Second, nil, path, "policy", pkg)
			if e != nil {
				return "", localize.Wrap("error.failed_to_read_candidate_packages_from_the", 0, e)
			}
			for _, line := range strings.Split(r.Stdout, "\n") {
				value, ok := strings.CutPrefix(strings.TrimSpace(line), "Candidate:")
				if ok && strings.TrimSpace(value) != "" && strings.TrimSpace(value) != "(none)" {
					return pkg, nil
				}
			}
		} else {
			r, e := m.Run(ctx, 30*time.Second, nil, sys.Command, "-q", "list", "--available", pkg)
			if e == nil && strings.Contains(r.Stdout, pkg+".") {
				return pkg, nil
			}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", localize.Error("error.no_installation_packages_available_in_the_current")
}
func (m *Manager) Catalog(ctx context.Context) []State {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	targets := make([]application, 0, len(applications))
	for _, a := range applications {
		if a.id == "mysql-client" || a.id == "mariadb" || a.id == "nginx" {
			continue
		}
		targets = append(targets, a)
	}
	_, detectErr := m.Detect()
	rows := make([]State, len(targets))
	var wg sync.WaitGroup
	for i, a := range targets {
		wg.Add(1)
		go func(idx int, app application) {
			defer wg.Done()
			state, e := m.Status(ctx, app.id)
			if e != nil {
				state.Reason = localize.StoreError(e)
			}
			if e == nil && detectErr == nil && !state.Installed && !UsesDocker(app.id) {
				state.Installable = true
			}
			if e == nil && app.id == "docker" && state.Installed && state.Uninstallable {
				if docker, err := m.LookPath("docker"); err == nil {
					_, available := m.dockerComposeStatus(ctx, docker)
					state.ComposeMissing = !available
				}
			}
			rows[idx] = state
		}(i, a)
	}
	wg.Wait()
	return rows
}

func resourceKey(id string) string {
	if id == "mysql" || id == "mariadb" {
		return "database-server"
	}
	return id
}
func (m *Manager) lock(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := resourceKey(id)
	if m.installing[key] || m.services[key] {
		return ErrBusy
	}
	m.installing[key] = true
	return nil
}
func (m *Manager) unlock(id string) {
	m.mu.Lock()
	delete(m.installing, resourceKey(id))
	m.mu.Unlock()
}

type packageDependencyError string

func (e packageDependencyError) Error() string {
	return fmt.Sprintf("操作会连带移除其他软件包 %s，已拒绝", string(e))
}

// checkPlan 拒绝跨应用删除。RPM 的 --assumeno 正常也会非零退出，因此以完整事务摘要确认计划已解析。
func (m *Manager) checkPlan(ctx context.Context, sys System, action string, packages, allowed []string, log func(string)) error {
	var args []string
	if sys.Manager == "apt-get" {
		args = []string{"--simulate", action}
		args = append(args, packages...)
	} else {
		args = []string{"--assumeno", "--setopt=clean_requirements_on_remove=False", "--setopt=obsoletes=False", action}
		args = append(args, packages...)
	}
	r, e := m.Run(ctx, 2*time.Minute, nil, sys.Command, args...)
	output := r.Stdout + "\n" + r.Stderr
	if log != nil {
		for _, line := range strings.Split(output, "\n") {
			if strings.TrimSpace(line) != "" {
				log(line)
			}
		}
	}
	if r.Truncated {
		return localize.Error("error.package_manager_planned_output_incomplete_operation_rejected")
	}
	if sys.Manager == "apt-get" {
		if e != nil {
			return localize.Wrap("error.package_manager_precheck_failed", 0, e)
		}
		removals := 0
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Fields(line)
			if len(fields) > 1 && (fields[0] == "Remv" || fields[0] == "Purg") {
				name, _, _ := strings.Cut(fields[1], ":")
				if !contains(allowed, name) {
					return packageDependencyError(name)
				}
				removals++
			}
		}
		if (action == "remove" || action == "purge") && removals == 0 {
			return localize.Error("error.unrecognized_uninstalled_schedule_denied_operation")
		}
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !strings.Contains(output, "Transaction Summary") || (!strings.Contains(output, "Operation aborted") && !strings.Contains(output, "Exiting on user command")) {
		return localize.Error("error.could_not_confirm_rpm_pre_check_operation")
	}
	summaryPattern := regexp.MustCompile(`(?m)^\s*(?:Remove|Removing|Erase)\s+(\d+)\s+Package`)
	expectedRemovals := 0
	for _, match := range summaryPattern.FindAllStringSubmatch(output, -1) {
		n, _ := strconv.Atoi(match[1])
		expectedRemovals += n
	}
	removing, removals := false, 0
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "Transaction Summary" {
			break
		}
		if strings.HasSuffix(trimmed, ":") {
			removing = strings.HasPrefix(trimmed, "Removing") || strings.HasPrefix(trimmed, "Erasing") || strings.HasPrefix(trimmed, "Replacing") || strings.HasPrefix(trimmed, "Obsoleting")
			continue
		}
		if !removing || trimmed == "" || strings.HasPrefix(trimmed, "=") || strings.HasPrefix(trimmed, "-") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			return localize.Error("error.could_not_parse_rpm_delete_schedule_operation")
		}
		if !contains(allowed, fields[0]) {
			return packageDependencyError(fields[0])
		}
		removals++
	}
	if removals != expectedRemovals {
		return localize.Error("error.rpm_delete_schedule_inconsistent_with_transaction_summary")
	}
	if action == "remove" && removals == 0 {
		return localize.Error("error.unrecognized_uninstalled_schedule_denied_operation")
	}
	return nil
}

func (m *Manager) Install(ctx context.Context, id string, onLine func(string)) (State, error) {
	if id == "frp" {
		return m.installFRP(ctx, "", []string{"frps"}, false, onLine)
	}
	if id == "syncthing" {
		return m.installSyncthing(ctx, "", false, onLine)
	}
	if id == "cloudflared" {
		return m.installCloudflared(ctx, "", onLine)
	}
	if id == "tailscale" {
		return m.installTailscale(ctx, "", false, onLine)
	}
	if UsesDocker(id) {
		return m.installDocker(ctx, id, "", onLine)
	}
	if id == "phpmyadmin" {
		return State{}, localize.Error("error.please_select_the_phpmyadmin_official_version_to")
	}
	return m.installPackage(ctx, id, "", onLine)
}

func (m *Manager) installPackage(ctx context.Context, id, version string, onLine func(string)) (State, error) {
	a, ok := app(id)
	if !ok {
		return State{}, ErrUnsupported
	}
	if e := m.lock(id); e != nil {
		return State{}, e
	}
	defer m.unlock(id)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if onLine == nil {
		onLine = func(string) {}
	}
	state, e := m.Status(ctx, id)
	if e != nil {
		return state, e
	}
	if id == "rsync" && (state.rsyncDetached || state.Manageable && state.Running != nil && !*state.Running) {
		if e = m.prepareRsync(); e != nil {
			return state, e
		}
		if e = m.ensureGuard(ctx, state.Unit); e != nil {
			return state, e
		}
		if e = m.enableRsync(ctx, state.Unit); e != nil {
			return state, e
		}
		return m.Status(ctx, id)
	}
	if state.Installed {
		if !state.Uninstallable {
			return state, ErrUnsupported
		}
		if id == "docker" {
			docker, err := m.LookPath("docker")
			if err != nil {
				return state, err
			}
			return state, m.ensureDockerCompose(ctx, docker, onLine)
		}
		if id == "clamav" && state.Manageable && (state.Running == nil || !*state.Running) {
			if e = m.prepareClamAV(ctx, state, onLine); e != nil {
				return state, e
			}
			_, e = m.Run(ctx, 5*time.Minute, nil, "/usr/bin/systemctl", "enable", "--now", state.Unit)
			if e != nil {
				return state, e
			}
			state, e = m.Status(ctx, id)
			if e == nil && (state.Running == nil || !*state.Running) {
				e = localize.Error("error.the_clamav_virus_library_has_been_updated")
			}
			return state, e
		}
		return state, nil
	}
	if id == "mariadb" {
		conflict, err := m.Status(ctx, "mysql")
		if err != nil {
			return state, err
		}
		if conflict.Installed {
			return state, localize.Error("error.mysql_and_mariadb_repulsive_cannot_be_installed", fmt.Sprintf("%s", conflict.Name))
		}
	}
	release, e := m.acquirePackageLock(ctx)
	if e != nil {
		return state, e
	}
	defer release()
	sys, e := m.Detect()
	if e != nil {
		return state, e
	}
	if onLine == nil {
		onLine = func(string) {}
	}
	env := executor.DefaultEnv()
	if sys.Manager == "apt-get" {
		env = append(env, "DEBIAN_FRONTEND=noninteractive")
		if _, e = m.Stream(ctx, 15*time.Minute, env, onLine, sys.Command, "update"); e != nil {
			return state, localize.Wrap("error.software_source_index_update_failed_installation_not", 0, e)
		}
	}
	var packages []string
	if isHostTool(id) {
		aliases := a.packagesFor(sys)
		candidate, err := m.hostToolVersion(ctx, sys, aliases[0])
		if err != nil {
			return state, err
		}
		if version != "" && version != candidate {
			return state, localize.Error("error.the_system_software_source_s_candidate_version")
		}
		if sys.Manager == "apt-get" {
			packages = []string{aliases[0] + "=" + candidate}
		} else {
			packages = []string{aliases[0] + "-" + candidate}
		}
		if id == "clamav" {
			packages = append(packages, aliases[1:]...)
		}
	} else {
		pkg, err := m.candidate(ctx, sys, a)
		if err != nil {
			return state, err
		}
		packages = []string{pkg}
	}
	if e = m.checkPlan(ctx, sys, "install", packages, nil, onLine); e != nil {
		return state, e
	}
	args := []string{"-y", "--setopt=obsoletes=False", "install"}
	if sys.Manager == "apt-get" {
		args = []string{"-y", "--no-remove", "--no-upgrade", "-o", "Dpkg::Options::=--force-confold", "install"}
	}
	var before []string
	var recordErr error
	if id != "docker" {
		before, recordErr = m.installedPackageNames(ctx, sys)
	}
	_, operationErr := m.Stream(ctx, 15*time.Minute, env, onLine, sys.Command, append(args, packages...)...)
	if id != "docker" && recordErr == nil {
		recordErr = m.recordInstalledPackages(ctx, sys, before)
	}
	if recordErr != nil {
		localize.Emit(ctx, onLine, localize.New("task.the_new_system_package_could_not_be", recordErr.Error()))
	}
	actual, probeErr := m.Status(ctx, id)
	if probeErr == nil {
		state = actual
	}
	if operationErr != nil {
		return state, localize.Wrap("error.package_installation_failed_saving_system_lock_files", 0, operationErr)
	}
	if probeErr != nil {
		return state, probeErr
	}
	if !state.Installed || !state.Uninstallable {
		return state, localize.Error("error.no_controlled_packages_detected_after_installation_check")
	}
	if id == "docker" {
		docker, err := m.LookPath("docker")
		if err == nil {
			err = m.ensureDockerCompose(ctx, docker, onLine)
		}
		if err != nil {
			return state, localize.Wrap("error.docker_engine_installed_complement_compore_failed", 0, err)
		}
	}
	if len(a.units) > 0 {
		if !state.Manageable {
			return state, localize.Error("error.no_controlled_services_detected_after_installation")
		}
		if e = m.ensureGuard(ctx, state.Unit); e != nil {
			return state, e
		}
		timeout := 30 * time.Second
		if id == "clamav" {
			if e = m.prepareClamAV(ctx, state, onLine); e != nil {
				return state, e
			}
			timeout = 5 * time.Minute
		}
		if id == "ftp" && state.PkgManager == "apt-get" {
			const dontResolve = "/etc/pure-ftpd/conf/DontResolve"
			if _, err := os.Stat(dontResolve); os.IsNotExist(err) {
				if err = writeInitial(dontResolve, "yes\n", 0644); err != nil {
					return state, err
				}
				if _, err = m.Run(ctx, timeout, nil, "/usr/bin/systemctl", "restart", state.Unit); err != nil {
					return state, err
				}
			}
		}
		if id == "supervisor" {
			path := hostToolConfigs[id][""][0]
			if state.PkgManager != "apt-get" {
				path = hostToolConfigs[id][""][1]
			}
			if _, e = m.supervisorCall(ctx, path, "initialize", nil); e != nil {
				return state, e
			}
			if _, e = m.Run(ctx, timeout, nil, "/usr/bin/systemctl", "restart", state.Unit); e != nil {
				return state, e
			}
		}
		if id == "rsync" {
			if e = m.prepareRsync(); e != nil {
				return state, e
			}
			if e = m.enableRsync(ctx, state.Unit); e != nil {
				return state, e
			}
			return m.Status(ctx, id)
		}
		_, activationErr := m.Run(ctx, timeout, nil, "/usr/bin/systemctl", "enable", "--now", state.Unit)
		state, e = m.Status(ctx, id)
		if activationErr != nil {
			return state, activationErr
		}
		if e != nil {
			return state, e
		}
		if state.Running == nil || !*state.Running {
			return state, localize.Error("error.install_completed_but_service_not_running_check")
		}
	}
	return state, nil
}

func (m *Manager) Uninstall(ctx context.Context, id string, onLine func(string)) (State, error) {
	if id == "frp" {
		return m.removeFRP(ctx)
	}
	if id == "syncthing" {
		return m.removeSyncthing(ctx)
	}
	if id == "cloudflared" {
		return m.removeCloudflared(ctx)
	}
	if id == "tailscale" {
		return m.removeTailscale(ctx)
	}
	if UsesDocker(id) {
		return m.uninstallDocker(ctx, id)
	}
	a, ok := app(id)
	if !ok {
		return State{}, ErrUnsupported
	}
	if e := m.lock(id); e != nil {
		return State{}, e
	}
	defer m.unlock(id)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if onLine == nil {
		onLine = func(string) {}
	}
	state, e := m.Status(ctx, id)
	if e != nil {
		return state, e
	}
	if !state.Installed || !state.Uninstallable {
		return state, ErrUnsupported
	}
	if _, err := m.sourceRecord(id); err == nil {
		if onLine == nil {
			onLine = func(string) {}
		}
		return m.uninstallSource(ctx, id, onLine)
	}
	release, e := m.acquirePackageLock(ctx)
	if e != nil {
		return state, e
	}
	defer release()
	sys, e := m.Detect()
	if e != nil {
		return state, e
	}
	if onLine == nil {
		onLine = func(string) {}
	}
	packages, allowed := state.packages, a.packagesFor(sys)
	if id == "rsync" && sys.Manager != "apt-get" {
		packages = []string{"rsync-daemon"}
		allowed = packages
	}
	if e = m.checkPlan(ctx, sys, "remove", packages, allowed, onLine); e != nil {
		var dependency packageDependencyError
		if id == "rsync" && state.Manageable && errors.As(e, &dependency) {
			return m.detachRsync(ctx, state, string(dependency), onLine)
		}
		return state, e
	}
	configs, e := m.preserveConfigs(ctx, sys, packages)
	if e != nil {
		return state, e
	}
	if state.Unit != "" {
		if _, e = m.Run(ctx, 30*time.Second, nil, "/usr/bin/systemctl", "stop", state.Unit); e != nil {
			return state, localize.Wrap("error.stopped_service_failed_did_not_continue", 0, e)
		}
	}
	localize.Emit(ctx, onLine, localize.New("task.remove_only_system_warehouse_packages_for_this"))
	args := []string{"-y", "--setopt=clean_requirements_on_remove=False", "--setopt=obsoletes=False", "remove"}
	env := executor.DefaultEnv()
	if sys.Manager == "apt-get" {
		args = []string{"-y", "remove"}
		env = append(env, "DEBIAN_FRONTEND=noninteractive")
	}
	args = append(args, packages...)
	_, operationErr := m.Stream(ctx, 15*time.Minute, env, onLine, sys.Command, args...)
	configErr := restoreConfigs(configs)
	actual, probeErr := m.Status(ctx, id)
	if probeErr == nil {
		state = actual
	}
	if configErr != nil {
		return state, configErr
	}
	if operationErr != nil {
		return state, localize.Wrap("error.failed_to_unload_the_package_see_the", 0, operationErr)
	}
	if probeErr != nil {
		return state, probeErr
	}
	if state.Installed || slices.ContainsFunc(state.packages, func(pkg string) bool { return contains(packages, pkg) }) {
		return state, localize.Error("error.the_software_or_controlled_package_was_detected")
	}
	return state, nil
}

func (m *Manager) Service(ctx context.Context, id, action string) (State, error) {
	if action == "reload" && !IsPHP(id) && !contains([]string{"openresty", "nginx", "fail2ban", "supervisor", "docker"}, id) {
		return State{}, ErrUnsupported
	}
	if UsesDocker(id) {
		if !contains([]string{"start", "stop", "restart", "reload"}, action) || IsRuntimeEnvironment(id) {
			return State{}, ErrUnsupported
		}
		return m.dockerService(ctx, id, action)
	}
	if id == "syncthing" {
		return m.syncthingService(ctx, action)
	}
	if id == "cloudflared" {
		return m.cloudflaredService(ctx, action)
	}
	if id == "tailscale" {
		return m.tailscaleService(ctx, action)
	}
	a, ok := app(id)
	if !ok || len(a.units) == 0 {
		return State{}, ErrUnsupported
	}
	if !contains([]string{"start", "stop", "restart", "reload"}, action) {
		return State{}, ErrUnsupported
	}
	m.mu.Lock()
	if m.installing[resourceKey(id)] || m.services[resourceKey(id)] {
		m.mu.Unlock()
		return State{}, ErrBusy
	}
	m.services[resourceKey(id)] = true
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(m.services, resourceKey(id)); m.mu.Unlock() }()
	state, e := m.Status(ctx, id)
	if e != nil {
		return state, e
	}
	if !state.Installed || !state.Manageable {
		return state, ErrUnsupported
	}
	if action == "reload" && (state.Running == nil || !*state.Running) {
		return state, localize.Error("error.please_start_the_service_and_reload_the")
	}
	if action != "stop" && m.upgradeBusy(ctx, id) {
		return state, localize.Error("error.the_segregation_upgrade_process_is_still_operational")
	}
	if action == "start" || action == "restart" {
		if id == "rsync" {
			if e = m.prepareRsync(); e != nil {
				return state, e
			}
		}
		if e = m.ensureGuard(ctx, state.Unit); e != nil {
			return state, e
		}
	}
	if action == "reload" && id == "nginx" {
		bin, err := m.LookPath("nginx")
		if err != nil {
			return state, err
		}
		result, err := m.Run(ctx, 30*time.Second, nil, bin, "-t")
		if err != nil {
			return state, localize.Error("error.nginx_configuration_check_failed", fmt.Sprintf("%s", strings.TrimSpace(result.Stderr+result.Stdout)))
		}
	}
	if action == "reload" && id == "fail2ban" {
		if _, e = m.fail2banClient(ctx, "-t"); e != nil {
			return state, e
		}
		_, e = m.fail2banClient(ctx, "reload")
		return state, e
	}
	if action == "reload" && id == "supervisor" {
		bin, err := m.LookPath("supervisorctl")
		if err != nil {
			return state, err
		}
		path := hostToolConfigs[id][""][0]
		if state.PkgManager != "apt-get" {
			path = hostToolConfigs[id][""][1]
		}
		result, err := m.Run(ctx, 60*time.Second, nil, bin, "-c", path, "update")
		if err != nil {
			return state, localize.Error("error.could_not_reload_supervisor", fmt.Sprintf("%s", strings.TrimSpace(result.Stderr+" "+result.Stdout)))
		}
		return state, nil
	}
	timeout := 30 * time.Second
	if id == "clamav" && action != "stop" {
		if e = m.prepareClamAV(ctx, state, nil); e != nil {
			return state, e
		}
		timeout = 5 * time.Minute
	}
	args := []string{action, state.Unit}
	if action == "stop" {
		// 同时关闭关联的激活单元，避免 socket 等在服务停止后再次拉起它。
		triggers, err := m.Run(ctx, timeout, nil, systemctlPath, "show", state.Unit, "--property=TriggeredBy", "--value")
		if err != nil {
			return state, localize.Wrap("error.failed_to_read_the_service_activation_unit", 0, err)
		}
		args = append([]string{"disable", "--now", state.Unit}, strings.Fields(triggers.Stdout)...)
	}
	result, e := m.Run(ctx, timeout, nil, systemctlPath, args...)
	if e != nil {
		return state, localize.Error("error.service_operation_failed", fmt.Sprintf("%s", strings.TrimSpace(result.Stderr+" "+result.Stdout)))
	}
	actual, e := m.Status(ctx, id)
	if e != nil {
		return actual, e
	}
	expected := action != "stop"
	if actual.Running == nil || *actual.Running != expected {
		return actual, localize.Error("error.the_service_order_has_been_executed_but")
	}
	if action == "start" {
		if err := m.enableSystemdStartup(ctx, timeout, state.Unit); err != nil {
			return actual, err
		}
	}
	if action != "stop" {
		if record, err := m.sourceRecord(id); err == nil && record.UpdateFailed {
			if err = m.waitService(ctx, record.Unit, record.Prefix, 30*time.Second); err != nil {
				return actual, err
			}
			record.UpdateFailed = false
			if id == "mysql" || id == "mariadb" || id == "mongodb" {
				if err = os.WriteFile(m.versionFile(id), []byte(record.Version), 0600); err != nil {
					return actual, err
				}
			}
			if err = m.writeRecord(record); err != nil {
				return actual, err
			}
			_ = m.cleanPrevious(&record)
		}
	}
	return actual, nil
}

// ApplicationChange与该应用的安装、服务控制共用互斥。
func (m *Manager) ApplicationChange(id string, fn func() error) error {
	if !ValidID(id) {
		return ErrUnsupported
	}
	if err := m.lock(id); err != nil {
		return err
	}
	defer m.unlock(id)
	return fn()
}
