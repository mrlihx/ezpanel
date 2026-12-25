package website

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	certificates "ezpanel/internal/module/certificate"
	"ezpanel/internal/module/security"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var errStorage = localize.Error("error.website_data_failure_to_read_or_save")

type siteToggleValidationError struct{ error }

type Module struct {
	trafficMu    sync.Mutex
	traffic      map[string]*siteTraffic
	db           *gorm.DB
	cfg          config.Config
	tasks        *task.Manager
	packages     *pkgmgr.Manager
	auth         *auth.Service
	firewall     *security.Module
	policy       *pathsafe.Policy
	blockedPorts func() []int
	mu           sync.Mutex
}

func (m *Module) SetBlockedPorts(fn func() []int) {
	m.mu.Lock()
	m.blockedPorts = fn
	m.mu.Unlock()
}

func New(db *gorm.DB, cfg config.Config, tasks *task.Manager, packages *pkgmgr.Manager, a *auth.Service, firewall *security.Module) (*Module, error) {
	p, e := pathsafe.New(cfg.InstallDir)
	if e != nil {
		return nil, e
	}
	m := &Module{traffic: map[string]*siteTraffic{}, db: db, cfg: cfg, tasks: tasks, packages: packages, auth: a, policy: p, firewall: firewall}
	return m, nil
}
func (m *Module) Name() string { return "website" }
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/websites", auditWebsiteRoute)
	r.GET("/env", m.environment)
	r.GET("/tomcat-runtimes", m.tomcatRuntimes)
	r.GET("/certificate-deployments", m.certificateDeployments)
	r.GET("/columns", m.columns)
	r.PUT("/columns", m.columns)
	r.GET("/:id/runtime-logs", m.runtimeLogs)
	r.GET("/:id/runtime-load", m.projectLoad)
	r.GET("/:id/runtime-service", m.projectService)
	r.GET("/:id/java-artifacts", m.javaArtifacts)
	r.POST("/:id/runtime-restart", m.restartProject)
	r.GET("/:id/runtime-registry", m.runtimeRegistry)
	r.PUT("/:id/runtime-registry", m.saveRuntimeRegistry)
	r.GET("/:id/python-packages", m.pythonPackages)
	r.PUT("/:id/python-packages", m.savePythonRequirements)
	r.POST("/:id/python-packages", m.changePythonPackage)
	r.GET("/:id/node-packages", m.nodePackages)
	r.POST("/:id/node-packages", m.changeNodePackage)
	r.GET("/php-versions", func(c *gin.Context) { response.OK(c, gin.H{"list": m.packages.PHPVersions(c.Request.Context())}) })
	r.GET("/advanced", m.getAdvanced)
	r.PUT("/advanced/pages/:kind", m.saveDefaultPage)
	r.PUT("/advanced/default-site", m.saveDefaultSite)
	r.PUT("/advanced/tls", m.saveTLSProtocols)
	r.GET("", m.list)
	r.POST("", m.create)
	r.POST("/nginx/reload", m.reloadHandler)
	r.GET("/:id", m.detail)
	r.PUT("/:id", m.update)
	r.PUT("/:id/remark", m.saveRemark)
	r.DELETE("/:id", m.delete)
	r.POST("/:id/enable", m.toggle)
	r.POST("/:id/disable", m.toggle)
	r.POST("/:id/ssl", m.ssl)
	r.POST("/:id/ssl/check", m.checkSSL)
	r.POST("/:id/ssl/bindings", m.saveSSLBinding)
	r.GET("/:id/ssl/bindings/:bindingId", m.sslBindingCertificate)
	r.DELETE("/:id/ssl/bindings/:bindingId", m.deleteSSLBinding)
	r.DELETE("/:id/ssl", m.ssl)
	r.GET("/:id/config", m.configuration)
	r.PUT("/:id/config", m.saveConfiguration)
	r.GET("/:id/ssl", m.sslCertificate)
	r.POST("/:id/fix-permissions", m.fixPermissions)
	r.PUT("/:id/rewrite", m.saveRewrite)
	r.PUT("/:id/redirect", m.saveRedirect)
	r.GET("/:id/logs", m.logs)
	r.GET("/:id/logs/stream", m.streamLogs)
	r.DELETE("/:id/logs", m.clearLog)
	r.GET("/:id/logs/download", m.downloadLog)
	r.POST("/:id/clone", m.cloneSite)
	r.GET("/:id/snapshots", m.listSnapshots)
	r.POST("/:id/snapshots", m.createSnapshot)
	r.POST("/:id/snapshots/:snapId/restore", m.restoreSnapshot)
	r.GET("/:id/diagnose", m.diagnoseSite)
	r.GET("/:id/extras", m.getExtras)
	r.PUT("/:id/extras", m.saveExtras)
	r.PUT("/:id/traffic-limit", m.saveTrafficLimit)
	r.PUT("/:id/hotlink", m.saveHotlink)
	r.GET("/:id/subdirs", m.listSiteSubdirs)
	r.PUT("/:id/run-directory", m.saveRunDirectory)
	r.PUT("/:id/maintenance", m.toggleMaintenance)
}
func failure(c *gin.Context, e error) {
	event, _ := localize.ErrorEvent(e)
	switch {
	case errors.Is(e, pkgmgr.ErrUnsupported):
		response.FailEvent(c, response.Forbidden, "api.openresty_is_either_not_installed_or_unmanageable")
	case errors.Is(e, pkgmgr.ErrBusy), errors.Is(e, task.ErrBusy):
		response.FailEvent(c, response.Conflict, "api.site_backup_installation_or_configuration_operation_is")
	case errors.Is(e, errManualConfigConflict), event.Code == "error.project_host_port_in_use":
		response.FailError(c, response.Conflict, e)
	case errors.Is(e, gorm.ErrRecordNotFound):
		response.FailEvent(c, response.NotFound, "api.site_does_not_exist")
	case errors.Is(e, errStorage):
		response.Fail(c, response.Internal, "")
	default:
		response.FailError(c, response.System, e)
	}
}
func (m *Module) environment(c *gin.Context) {
	state, e := m.packages.Status(c.Request.Context(), "openresty")
	if e != nil {
		failure(c, e)
		return
	}
	var active store.Task
	e = m.db.Where("module = ? AND resource_id = ? AND status = ?", "software", "openresty", "running").Order("started_at DESC").First(&active).Error
	if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
		failure(c, errStorage)
		return
	}
	var id *string
	if active.ID != "" {
		id = &active.ID
	}
	response.OK(c, gin.H{"application": state, "installed": state.Installed, "version": state.Version, "running": state.Running, "manageable": state.Manageable, "activeTaskId": id})
}
func (m *Module) view(row store.Website, running bool, locale localize.Locale, preloadedRoots ...[]store.Website) gin.H {
	var allRoots []store.Website
	if len(preloadedRoots) > 0 {
		allRoots = preloadedRoots[0]
	}
	allowed, reason := m.canDeleteWithRoots(row, allRoots)
	var expires *time.Time
	bindings := m.effectiveSSLBindings(row)
	bindingViews, uncoveredDomains := resolveBindingCoverage(row, bindings)
	for _, b := range bindingViews {
		if !b.ExpireAt.IsZero() && (expires == nil || b.ExpireAt.Before(*expires)) {
			t := b.ExpireAt
			expires = &t
		}
	}
	command := row.RuntimeCommand
	if row.RuntimeLaunch == "uwsgi" || row.RuntimeLaunch == "gunicorn" || row.RuntimeLaunch == "script" || row.RuntimeLaunch == "file" || row.RuntimeLaunch == "tomcat" {
		command = ""
	}
	return gin.H{"runtimeEnvironment": row.RuntimeEnvironment, "runtimeVersion": row.RuntimeVersion, "runtimeLaunch": row.RuntimeLaunch, "runtimeEntry": row.RuntimeEntry, "runtimeCommand": command, "runtimePort": row.RuntimePort, "runtimeHostPort": row.RuntimeHostPort, "runtimeExposePort": row.RuntimeExposePort, "runtimeWorkers": row.RuntimeWorkers, "runtimeThreads": row.RuntimeThreads, "runtimeTimeout": row.RuntimeTimeout, "runtimeFile": row.RuntimeFile, "runtimeAutoStart": row.RuntimeAutoStart, "runtimePackageManager": row.RuntimePackageManager, "runtimeScript": row.RuntimeScript, "runtimeConfigured": row.RuntimeCommand != "", "projectType": row.ProjectType, "rewriteRule": row.RewriteRule, "legacyPhpFallback": row.LegacyPHPFallback, "redirectEnabled": row.RedirectEnabled, "redirectTarget": row.RedirectTarget, "redirectCode": row.RedirectCode, "redirectKeepUri": row.RedirectKeepURI, "id": row.ID, "name": row.Name, "domains": websiteDomains(row), "phpVersion": row.PHPVersion, "type": row.Type, "root": row.Root, "proxyRoutes": append([]store.ProxyRoute{}, row.ProxyRoutes...), "remark": row.Remark, "enabled": row.Enabled, "effectiveRunning": row.Enabled && running, "sslEnabled": row.SSLEnabled, "forceHttps": row.ForceHTTPS, "sslExpireAt": expires, "sslBindings": bindingViews, "uncoveredDomains": uncoveredDomains, "canDeleteFiles": allowed, "deleteFilesDisabledReason": locale.Label(reason, ""), "createdAt": row.CreatedAt, "updatedAt": row.UpdatedAt}
}
func (m *Module) running(ctx context.Context) bool {
	state, e := m.packages.Status(ctx, "openresty")
	return e == nil && state.Running != nil && *state.Running
}
func (m *Module) list(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	query := m.db.Model(&store.Website{})
	if project := c.Query("projectType"); project != "" {
		if project != "php" && project != "proxy" && !pkgmgr.IsProjectRuntime(project) {
			response.FailEvent(c, response.Invalid, "api.invalid_item_classification")
			return
		}
		query = query.Where("project_type = ?", project)
	}
	if keyword := c.Query("keyword"); keyword != "" {
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(keyword)
		query = query.Where("name LIKE ? ESCAPE '\\' OR domains LIKE ? ESCAPE '\\'", "%"+escaped+"%", "%"+escaped+"%")
	}
	var total int64
	var rows []store.Website
	if query.Count(&total).Error != nil || query.Order("created_at DESC, id DESC").Offset((page-1)*size).Limit(size).Find(&rows).Error != nil {
		failure(c, errStorage)
		return
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	var counts []struct {
		WebsiteID string
		Count     int64
	}
	if len(ids) > 0 && m.db.Model(&store.SiteBackup{}).Select("website_id, COUNT(*) AS count").Where("website_id IN ?", ids).Group("website_id").Scan(&counts).Error != nil {
		failure(c, errStorage)
		return
	}
	backups := map[string]int64{}
	for _, count := range counts {
		backups[count.WebsiteID] = count.Count
	}
	running := m.running(c.Request.Context())
	var projectStates map[string]pkgmgr.ProjectContainerState
	for _, row := range rows {
		if row.RuntimeVersion != "" {
			projectStates = m.packages.ProjectContainerStates(c.Request.Context())
			break
		}
	}
	var allRoots []store.Website
	if err := m.db.Select("id, root").Where("root <> ?", "").Find(&allRoots).Error; err != nil {
		allRoots = nil
	}
	maintenanceMap := map[string]bool{}
	if len(ids) > 0 {
		keys := make([]string, len(ids))
		for i, id := range ids {
			keys[i] = websiteExtrasSettingPrefix + id
		}
		var extrasRows []store.Setting
		if m.db.Where("key IN ?", keys).Find(&extrasRows).Error == nil {
			for _, s := range extrasRows {
				var ex WebsiteExtras
				if json.Unmarshal([]byte(s.Value), &ex) == nil && ex.MaintenanceEnabled {
					maintenanceMap[strings.TrimPrefix(s.Key, websiteExtrasSettingPrefix)] = true
				}
			}
		}
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		projectRunning := projectStates[row.ID].Running
		item := m.view(row, running && (row.RuntimeVersion == "" || projectRunning), localize.FromRequest(c.Request), allRoots)
		if row.RuntimeVersion != "" {
			item["runtimeRunning"] = projectRunning
		}
		item["maintenanceEnabled"] = maintenanceMap[row.ID]
		item["backupCount"] = backups[row.ID]
		bytes, reason := m.dailyTraffic(row.ID, siteLogDirectory(row))
		item["dailyTraffic"] = bytes
		item["trafficNotice"] = localize.FromRequest(c.Request).Label(reason, "")
		items = append(items, item)
	}
	response.OK(c, gin.H{"list": items, "total": total})
}
func (m *Module) row(c *gin.Context) (store.Website, bool) {
	var row store.Website
	if e := m.db.First(&row, "id = ?", c.Param("id")).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			failure(c, e)
		} else {
			failure(c, errStorage)
		}
		return row, false
	}
	c.Set("panel.auditResource", row.ID)
	c.Set("panel.auditName", row.Name)
	return row, true
}
func (m *Module) detail(c *gin.Context) {
	row, ok := m.row(c)
	if ok {
		out := m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request))
		if ex, err := m.loadWebsiteExtras(row.ID); err == nil {
			out["maintenanceEnabled"] = ex.MaintenanceEnabled
		}
		out["logDirectory"] = filepath.Join(siteLogRoot, siteLogDirectory(row))
		if row.RuntimeVersion != "" {
			c.Header("Cache-Control", "no-store")
			out["runtimeEnv"] = m.runtimeEnv(row)
			out["runtimeMappedHostPort"] = mappedProjectPort(row)
			service, _ := m.packages.ProjectService(c.Request.Context(), row.ID)
			out["effectiveRunning"] = out["effectiveRunning"] == true && service.Running
			if service.ID != "" {
				out["runtimeAccessPath"] = service.ContextPath
			} else if row.RuntimeLaunch == "tomcat" {
				out["runtimeAccessPath"] = row.RuntimeEntry
			}
			if row.ProjectType == "python" && (row.RuntimeLaunch == "uwsgi" || row.RuntimeLaunch == "gunicorn") {
				out["runtimeConfig"] = wsgiConfig(row.RuntimeLaunch, row.RuntimeEntry, row.RuntimePort, row.RuntimeWorkers, row.RuntimeThreads, row.RuntimeTimeout)
			}
		}
		response.OK(c, out)
	}
}

// 只清理本次创建的默认页和空目录；原有内容无论成功失败都保留。
func prepareRoot(row *store.Website, siteRoot, oldRoot string, defaultIndex ...string) (func(), error) {
	cleanup := func() {}
	if row.Root == "" {
		return cleanup, nil
	}
	if row.Type == "static" {
		if row.Root == "/www" || strings.HasPrefix(row.Root, "/www/") {
			if err := pkgmgr.EnsureWWWRoot(); err != nil {
				return cleanup, err
			}
		}
		if err := pkgmgr.EnsureWebDirectory(siteRoot); err != nil {
			return cleanup, err
		}
	}
	if row.Root == oldRoot {
		return cleanup, nil
	}
	created := []string{}
	var existingRoot fs.FileInfo
	current := row.Root
	for {
		info, e := os.Lstat(current)
		if e == nil {
			if current == row.Root {
				existingRoot = info
			}
			break
		}
		if !os.IsNotExist(e) {
			return cleanup, localize.Error("error.site_directory_cannot_be_accessed")
		}
		created = append(created, current)
		current = filepath.Dir(current)
	}
	row.RootCreatedByPanel = len(created) > 0
	cleanup = func() {
		for _, p := range created {
			_ = os.Remove(p)
		}
	}
	for i := len(created) - 1; i >= 0; i-- {
		if e := os.Mkdir(created[i], 0755); e != nil {
			cleanup()
			return func() {}, localize.Error("error.failed_to_create_site_directory")
		}
		if e := os.Chmod(created[i], 0755); e != nil {
			cleanup()
			return func() {}, localize.Error("error.failed_to_set_permissions_to_new_directory")
		}
		if row.Type == "static" {
			_ = os.Chown(created[i], 33, 33)
		}
	}
	if row.Type != "static" {
		return cleanup, nil
	}
	if existingRoot != nil && oldRoot == "" && os.Geteuid() == 0 {
		owner := existingRoot.Sys().(*syscall.Stat_t)
		if owner.Uid != 33 || owner.Gid != 33 {
			if e := os.Lchown(row.Root, 33, 33); e != nil {
				return cleanup, localize.Wrap("api.failed_to_repair_directory_permissions", 0, e)
			}
			// 建站失败时恢复已有根目录的属主。
			cleanup = func() { _ = os.Lchown(row.Root, int(owner.Uid), int(owner.Gid)) }
		}
	}
	index := filepath.Join(row.Root, "index.html")
	f, e := os.OpenFile(index, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
	if os.IsExist(e) {
		return cleanup, nil
	}
	if e != nil {
		cleanup()
		return func() {}, localize.Error("error.default_page_creation_failed_please_checkpoint_directory")
	}
	content := defaultPageHTML("index", localize.Chinese)
	if len(defaultIndex) > 0 && defaultIndex[0] != "" {
		content = defaultIndex[0]
	}
	_, e = f.WriteString(content)
	if e == nil {
		e = f.Chmod(0755)
		_ = f.Chown(33, 33)
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	oldCleanup := cleanup
	cleanup = func() { _ = os.Remove(index); oldCleanup() }
	if e != nil {
		cleanup()
		return func() {}, localize.Error("error.default_page_writing_failed")
	}
	return cleanup, nil
}
func (m *Module) createSiteRecord(row *store.Website) error {
	return m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		// 新站点的日志默认关闭 CDN 取址，防护仍按 WAF 策略运行。
		return tx.Exec("INSERT INTO website_cdn (site_id, enabled, header, trusted_proxies) VALUES (?, 0, '', '[]')", row.ID).Error
	})
}

func (m *Module) create(c *gin.Context) {
	var in input
	if !response.Bind(c, &in) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	row, e := m.validate(in, store.Website{ID: store.ID(), Enabled: true})
	if e == nil {
		e = m.enforceNonAdminSiteRoot(c, row.Root)
	}
	if e != nil {
		response.FailError(c, response.Invalid, e)
		return
	}
	if row.RuntimeEnvironment != "" {
		row.Enabled = false
	}
	cleanup, e := prepareRoot(&row, m.cfg.Current().SiteRoot, "", m.readDefaultPage("index", localize.FromRequest(c.Request)))
	if e != nil {
		failure(c, e)
		return
	}
	c.Set("panel.auditResource", row.ID)
	c.Set("panel.auditName", row.Name)
	details := []localize.Event{localize.New("audit.website.project_type", row.ProjectType), localize.New("audit.website.domains", auditValue(strings.Join(websiteDomains(row), ", ")))}
	if row.Root != "" {
		details = append(details, localize.New("audit.website.project_directory", row.Root))
	}
	if row.PHPVersion != "" {
		details = append(details, localize.New("audit.website.php_version", row.PHPVersion))
	}
	auditSite(c, "", details...)
	e = m.changeProject(c.Request.Context(), &row, store.Website{}, false, func() error { return m.createSiteRecord(&row) })
	if e != nil {
		cleanup()
		failure(c, e)
		return
	}
	result := m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request))
	ports := []int{}
	for _, server := range siteServers(row) {
		ports = append(ports, server.Port)
	}
	result["firewallPorts"] = ports
	response.OK(c, result)
}
func (m *Module) update(c *gin.Context) {
	var in input
	if !response.Bind(c, &in) {
		return
	}
	release, e := m.tasks.Acquire("website:" + c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	defer release()
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.row(c)
	if !ok {
		return
	}
	row, e := m.validate(in, old)
	if e == nil {
		e = m.enforceNonAdminSiteRoot(c, row.Root)
	}
	if e != nil {
		response.FailError(c, response.Invalid, e)
		return
	}
	action, details := siteChanges(old, row)
	auditSite(c, action, details...)
	if row.SSLEnabled {
		pruneRemovedDomainsFromBindings(&row)
	}
	if row.Root != old.Root {
		row.RootCreatedByPanel = false
	}
	cleanup, e := prepareRoot(&row, m.cfg.Current().SiteRoot, old.Root, m.readDefaultPage("index", localize.FromRequest(c.Request)))
	if e != nil {
		failure(c, e)
		return
	}
	commit := func() error { return m.db.Save(&row).Error }
	if row.RuntimeEnvironment != "" {
		if row.RuntimeEnvironment != old.RuntimeEnvironment || row.RuntimeLaunch != old.RuntimeLaunch || row.RuntimeVersion == "" {
			if row.RuntimeLaunch == "tomcat" {
				release, err := m.tasks.Acquire("software-install:tomcat")
				if err != nil {
					cleanup()
					failure(c, err)
					return
				}
				defer release()
			}
			environment, err := m.configuredProjectRuntime(row)
			if err != nil {
				cleanup()
				failure(c, err)
				return
			}
			row.RuntimeVersion = environment.Version
		}
		row.RuntimePending = old.ProxyTarget != "" && (old.RuntimePending || m.runtimeChanged(row, old))
		applyPort := row.RuntimePort != old.RuntimePort || row.RuntimeHostPort != old.RuntimeHostPort || row.RuntimeExposePort != old.RuntimeExposePort ||
			(in.ApplyRuntimePort && (projectPortNeedsRemap(old) || row.RuntimeExposePort || !row.Enabled))
		if applyPort {
			row.RuntimePending = row.RuntimePending || projectPortNeedsRemap(old)
			if row.Enabled {
				e = m.prepareProjectImage(c.Request.Context(), &row, nil)
			}
			if e == nil {
				e = m.changeProject(c.Request.Context(), &row, old, false, commit)
			}
		} else if m.render(row) == m.render(old) {
			e = commit()
		} else {
			e = m.change(c.Request.Context(), row, false, nil, nil, commit)
		}
	} else {
		e = m.changeProject(c.Request.Context(), &row, old, false, commit)
	}
	if e != nil {
		cleanup()
		failure(c, e)
		return
	}
	action, details = siteChanges(old, row)
	auditSite(c, action, details...)
	if row.Name != old.Name {
		m.trafficMu.Lock()
		delete(m.traffic, row.ID)
		m.trafficMu.Unlock()
	}
	response.OK(c, m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request)))
}
func (m *Module) toggle(c *gin.Context) {
	enabled := strings.HasSuffix(c.FullPath(), "/enable")
	if enabled {
		row, ok := m.row(c)
		if !ok {
			return
		}
		if row.RuntimeLaunch == "tomcat" && row.RuntimeCommand != "" {
			m.submitTomcatAction(c, row, task.TomcatStart)
			return
		}
	}
	release, e := m.tasks.Acquire("website:" + c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	defer release()
	row, e := m.SetSiteEnabled(c.Request.Context(), c.Param("id"), enabled, nil)
	if e != nil {
		if invalid, ok := e.(siteToggleValidationError); ok {
			response.FailError(c, response.Invalid, invalid)
		} else {
			failure(c, e)
		}
		return
	}
	response.OK(c, m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request)))
}

// SetSiteEnabled 由面板和插件共用。调用方先取得网站任务锁。
func (m *Module) SetSiteEnabled(ctx context.Context, id string, enabled bool, log func(string)) (store.Website, error) {
	var row store.Website
	if err := m.db.WithContext(ctx).First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return row, err
		}
		return row, errStorage
	}
	if enabled {
		if row.RuntimeEnvironment != "" && row.RuntimeCommand == "" {
			return row, siteToggleValidationError{localize.Error("error.save_startup_configuration_in_running_settings_first")}
		}
		if err := m.prepareProjectImage(ctx, &row, log); err != nil {
			return row, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old := row
	row.Enabled = enabled
	if err := m.validateSites(row); err != nil {
		return row, siteToggleValidationError{err}
	}
	return row, m.changeProject(ctx, &row, old, false, func() error { return m.saveProjectState(&row) })
}
func (m *Module) ssl(c *gin.Context) {
	var in struct {
		CertificateID       string `json:"certificateId"`
		Cert                string `json:"cert"`
		Key                 string `json:"key"`
		ForceHTTPS          bool   `json:"forceHttps"`
		AllowDomainMismatch bool   `json:"allowDomainMismatch"`
	}
	enabled := c.Request.Method == "POST"
	if enabled && !response.Bind(c, &in) {
		return
	}
	release, e := m.tasks.Acquire("website:" + c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	defer release()
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}
	old := row
	var cert, key *string
	var auditCertificate localize.Event
	if enabled {
		action := "audit.website.enable_ssl"
		if old.SSLEnabled {
			action = "audit.website.update_ssl"
		}
		auditSite(c, action, localize.New("audit.website.force_https", auditSwitch(in.ForceHTTPS)))
		if in.CertificateID != "" {
			in.Cert, in.Key, e = certificates.ReadPEM(m.db, m.cfg, in.CertificateID)
			if e != nil {
				failure(c, e)
				return
			}
		}
		if row.SSLEnabled {
			certPath, keyPath := m.certPaths(row.ID)
			if strings.TrimSpace(in.Cert) == "" {
				data, err := os.ReadFile(certPath)
				if err != nil {
					failure(c, err)
					return
				}
				in.Cert = string(data)
			}
			if strings.TrimSpace(in.Key) == "" {
				data, err := os.ReadFile(keyPath)
				if err != nil {
					failure(c, err)
					return
				}
				in.Key = string(data)
			}
		}
		leaf, err := certificate(in.Cert, in.Key, nil)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		auditCertificate = localize.New("audit.website.certificate_expires", leaf.NotAfter.UTC().Format(time.RFC3339))
		missing := uncoveredDomains(leaf, websiteDomains(row))
		confirmed := in.AllowDomainMismatch
		if len(missing) > 0 && !confirmed && row.SSLAllowMismatch {
			// 当前证书页只修改强制HTTPS时不带证书ID，同一证书保留先前确认。
			path, _ := m.certPaths(row.ID)
			current, err := os.ReadFile(path)
			if err != nil {
				failure(c, err)
				return
			}
			confirmed = strings.TrimSpace(in.Cert) == strings.TrimSpace(string(current))
		}
		if len(missing) > 0 && !confirmed {
			response.FailEvent(c, response.Invalid, "api.the_certificate_does_not_cover_every_domain")
			return
		}
		row.SSLAllowMismatch = len(missing) > 0
		if in.CertificateID == "" {
			stored, e := certificates.Store(m.db, m.cfg, in.Cert, in.Key, "import", "", "", "")
			if e != nil {
				failure(c, e)
				return
			}
			in.CertificateID = stored.ID
		}
		cert, key = &in.Cert, &in.Key
		row.CertificateID = in.CertificateID
		row.SSLBindings = []store.SSLBinding{{
			ID:            "legacy",
			CertificateID: in.CertificateID,
			Domains:       uniqueSiteHosts(row),
			SANs:          extractCertSANs(leaf),
			ForceHTTPS:    in.ForceHTTPS,
			AllowMismatch: len(missing) > 0,
			ExpireAt:      leaf.NotAfter,
		}}
	}
	if !enabled {
		row.CertificateID = ""
		row.SSLAllowMismatch = false
		row.SSLBindings = nil
	}
	row.SSLEnabled, row.ForceHTTPS = enabled, enabled && in.ForceHTTPS
	details := []localize.Event{
		localize.New("audit.website.domains", auditValue(strings.Join(websiteDomains(row), ", "))),
		localize.New("audit.website.force_https_change", auditSwitch(old.ForceHTTPS), auditSwitch(row.ForceHTTPS)),
	}
	if enabled {
		details = append(details, localize.New("audit.website.certificate", row.CertificateID), auditCertificate)
		if old.CertificateID != "" && old.CertificateID != row.CertificateID {
			details = append(details, localize.New("audit.website.previous_certificate", old.CertificateID))
		}
		if row.SSLAllowMismatch {
			details = append(details, localize.New("audit.website.accept_certificate_mismatch"))
		}
	}
	auditSite(c, "", details...)
	if e = m.validateSites(row); e != nil {
		response.FailError(c, response.Invalid, e)
		return
	}
	if e = m.change(c.Request.Context(), row, false, cert, key, func() error { return m.db.Save(&row).Error }); e != nil {
		failure(c, e)
		return
	}
	response.OK(c, m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request)))
}
func (m *Module) reloadHandler(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.packages.ApplicationChange("openresty", func() error {
		state, e := m.packages.Status(c.Request.Context(), "openresty")
		if e != nil {
			return e
		}
		if !state.Manageable {
			return pkgmgr.ErrUnsupported
		}
		if e = m.openRestyTest(c.Request.Context()); e != nil {
			return e
		}
		if state.Running == nil || !*state.Running {
			return localize.Error("error.openretty_stopped_configuration_check_passed_please_start")
		}
		return m.reload(c.Request.Context())
	})
	if e != nil {
		failure(c, e)
		return
	}
	response.OK(c, gin.H{"running": true})
}
func (m *Module) delete(c *gin.Context) {
	deleteFiles := false
	if value, exists := c.GetQuery("deleteFiles"); exists {
		var e error
		deleteFiles, e = strconv.ParseBool(value)
		if e != nil {
			response.FailEvent(c, response.Invalid, "api.deletefiles_must_have_a_boolean_value")
			return
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}
	if c.Query("confirmName") != row.Name {
		response.FailEvent(c, response.Invalid, "api.confirm_that_the_name_does_not_correspond")
		return
	}
	if deleteFiles {
		auditSite(c, "audit.website.delete_with_directory", localize.New("audit.website.permanent_directory_delete", row.Root))
		allowed, reason := m.canDelete(row)
		if !allowed {
			response.FailEvent(c, response.Forbidden, reason)
			return
		}
		session := auth.Current(c)
		id, e := m.tasks.Submit(task.Meta{Module: "website", Action: "audit.website.delete_with_directory", TargetEvent: localize.New("task.target.delete_website_files", row.Name, row.Root), ResourceID: row.ID, LockKey: "website:" + row.ID, Username: session.User.Username, IP: m.auth.ClientIP(c)}, func(parent context.Context, log *task.Log) (any, error) {
			ctx, cancel := context.WithTimeout(parent, time.Hour)
			defer cancel()
			m.mu.Lock()
			var current store.Website
			if e := m.db.First(&current, "id = ?", row.ID).Error; e != nil {
				m.mu.Unlock()
				return nil, localize.Error("error.site_does_not_exist_or_is_not")
			}
			if current.Name != row.Name || current.Root != row.Root {
				m.mu.Unlock()
				return nil, localize.Error("error.site_name_or_directory_changed_please_reconfirm")
			}
			if allowed, reason := m.canDelete(current); !allowed {
				m.mu.Unlock()
				return nil, localize.Error(reason)
			}
			if e := m.changeProject(ctx, &current, current, true, func() error { return m.deleteRecord(current) }); e != nil {
				m.mu.Unlock()
				log.Error(e)
				return nil, e
			}
			m.mu.Unlock()
			log.Event(localize.New("task.site_configuration_removed_cleaning_up_authorized_directories"))
			// WalkDir 不跟随符号链接，取消后保留真实残留，站点删除不伪回滚。
			paths := []string{}
			e := filepath.WalkDir(current.Root, func(path string, entry fs.DirEntry, e error) error {
				if e != nil {
					return e
				}
				if e = ctx.Err(); e != nil {
					return e
				}
				paths = append(paths, path)
				return nil
			})
			if e == nil {
				for i := len(paths) - 1; i >= 0; i-- {
					if e = ctx.Err(); e != nil {
						break
					}
					if e = os.Remove(paths[i]); e != nil {
						break
					}
				}
			}
			result := gin.H{"siteDeleted": true, "directoryDeleted": e == nil}
			if e != nil {
				result["remainingPath"] = current.Root
				log.Event(localize.New("task.site_deleted_directory_cleanup_failed_residual_path", current.Root))
				return result, localize.Error("error.site_deleted_directory_cleanup_failed_check_the")
			}
			return result, nil
		})
		if e != nil {
			if errors.Is(e, task.ErrBusy) {
				failure(c, e)
			} else {
				failure(c, errStorage)
			}
			return
		}
		c.Set("panel.taskSubmitted", true)
		response.OK(c, gin.H{"taskId": id})
		return
	}
	auditSite(c, "", localize.New("audit.website.keep_directory"))
	release, e := m.tasks.Acquire("website:" + row.ID)
	if e != nil {
		failure(c, e)
		return
	}
	defer release()
	if e = m.changeProject(c.Request.Context(), &row, row, true, func() error { return m.deleteRecord(row) }); e != nil {
		failure(c, e)
		return
	}
	response.OK(c, gin.H{"siteDeleted": true, "directoryDeleted": false})
}

func (m *Module) deleteRecord(row store.Website) error {
	if err := m.db.Transaction(func(tx *gorm.DB) error {
		if e := store.DisableTargetJobs(tx, "backup_site", row.ID, "", "cron.target.site_deleted"); e != nil {
			return e
		}
		if e := store.DisableTargetJobs(tx, "restart_project", row.ID, "", "cron.target.project_deleted"); e != nil {
			return e
		}
		if e := tx.Delete(&store.Setting{Key: websiteExtrasSettingPrefix + row.ID}).Error; e != nil {
			return e
		}
		if e := tx.Exec("DELETE FROM website_cdn WHERE site_id = ?", row.ID).Error; e != nil {
			return e
		}
		if e := tx.Exec("DELETE FROM waf_site_policies WHERE site_id = ?", row.ID).Error; e != nil {
			return e
		}
		return tx.Delete(&row).Error
	}); err != nil {
		return err
	}
	_ = os.RemoveAll(m.siteSnapshotsDir(row.ID))
	m.trafficMu.Lock()
	delete(m.traffic, row.ID)
	m.trafficMu.Unlock()
	return nil
}

// 行内备注独立写入，不触发OpenResty重载或覆盖其他站点配置。
func (m *Module) saveRemark(c *gin.Context) {
	var in struct {
		Remark string `json:"remark"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !utf8.ValidString(in.Remark) || utf8.RuneCountInString(in.Remark) > 512 || strings.ContainsRune(in.Remark, 0) {
		response.FailEvent(c, response.Invalid, "api.up_to_512_words_not_to_include")
		return
	}
	row, ok := m.row(c)
	if !ok {
		return
	}
	if err := m.db.Model(&store.Website{}).Where("id = ?", row.ID).Update("remark", in.Remark).Error; err != nil {
		failure(c, errStorage)
		return
	}
	auditSite(c, "", localize.New("audit.website.note_change", auditValue(row.Remark), auditValue(in.Remark)))
	response.OK(c, gin.H{"remark": in.Remark})
}

func (m *Module) fixPermissions(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	if row.Root == "" {
		response.FailEvent(c, response.Invalid, "api.the_site_does_not_configure_the_site")
		return
	}
	realRoot, err := m.policy.Check(row.Root, true)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.site_directory_protected_or_invalid")
		return
	}
	uid, gid, ownerLabel := 0, 0, "root"
	if row.Type == "static" {
		uid, gid, ownerLabel = 33, 33, "www-data"
	}
	err = filepath.WalkDir(realRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if err := os.Chmod(path, 0755); err != nil {
			return err
		}
		_ = os.Chown(path, uid, gid)
		return nil
	})
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_repair_directory_permissions", response.Summary(err.Error()))
		return
	}
	response.OK(c, gin.H{"owner": ownerLabel, "mode": "755"})
}
