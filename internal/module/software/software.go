package software

import (
	"context"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	db           *gorm.DB
	tasks        *task.Manager
	packages     *pkgmgr.Manager
	auth         *auth.Service
	webCheck     func() error
	rsyncMu      sync.Mutex
	rsyncChanged chan struct{}
	cfg          config.Config
}

func New(db *gorm.DB, cfg config.Config, tasks *task.Manager, packages *pkgmgr.Manager, a *auth.Service, webCheck func() error) *Module {
	return &Module{db: db, cfg: cfg, tasks: tasks, packages: packages, auth: a, webCheck: webCheck, rsyncChanged: make(chan struct{}, 1)}
}
func (m *Module) Name() string { return "software" }
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/software", func(c *gin.Context) {
		switch c.Request.Method {
		case "POST", "PUT", "PATCH", "DELETE":
			if c.Request.URL.Path != "/api/software/check-updates" {
				auth.RequireAdminSession(c)
			}
		}
	})
	r.GET("/status", m.status)
	r.GET("/catalog", m.catalog)
	r.GET("/:id/environments", m.runtimeEnvironments)
	r.GET("/:id/instances", m.databaseInstances)
	r.GET("/:id/instances/:instance", m.databaseInstance)
	r.GET("/:id/instances/:instance/settings", m.databaseInstanceSettings)
	r.PUT("/:id/instances/:instance/settings", m.databaseInstanceSettings)
	r.POST("/:id/instances/:instance/action", m.databaseInstanceAction)
	r.GET("/:id/instances/:instance/password", m.databaseInstancePassword)
	r.PUT("/:id/instances/:instance/port", m.saveDatabaseInstancePort)
	r.PUT("/:id/instances/:instance/remote-access", m.saveDatabaseInstanceRemoteAccess)
	r.GET("/:id/instances/:instance/options", m.databaseInstanceOptions)
	r.PUT("/:id/instances/:instance/options", m.databaseInstanceOptions)
	r.GET("/:id/instances/:instance/log", m.databaseInstanceLog)
	r.DELETE("/:id/instances/:instance/log", m.databaseInstanceLog)
	r.GET("/:id/sources", m.sources)
	r.GET("/:id/versions", m.versions)
	r.GET("/:id/settings", m.settings)
	r.PUT("/:id/settings", m.saveSettings)
	r.PATCH("/docker/settings", m.saveDockerRegistrySettings)
	r.GET("/:id/logs", m.logs)
	m.clamRoutes(r)
	m.ftpRoutes(r)
	m.supervisorRoutes(r)
	m.frpRoutes(r)
	m.syncthingRoutes(r)
	m.cloudflaredTailscaleRoutes(r)
	r.GET("/rsync/visual", m.rsyncVisual)
	r.GET("/rsync/receivers/:name/password", m.rsyncReceiverPassword)
	r.PUT("/rsync/visual", m.rsyncVisual)
	r.GET("/rsync/workspace", m.rsyncWorkspace)
	r.PUT("/rsync/workspace", m.rsyncWorkspace)
	r.POST("/rsync/send/:id/run", m.runRsyncSender)
	m.fail2banRoutes(r)
	r.GET("/:id/guard", m.applicationGuard)
	r.PUT("/:id/guard", m.saveApplicationGuard)
	r.POST("/install", m.install)
	r.POST("/update", m.update)
	m.nginxRoutes(r)
	m.phpRoutes(r)
	r.POST("/check-updates", m.checkUpdates)
	r.POST("/uninstall", m.uninstall)
	r.POST("/service", m.service)
	r.GET("/tasks/:taskId", func(c *gin.Context) { m.tasks.Detail(c, "software") })
}
func fail(c *gin.Context, e error) {
	switch {
	case errors.Is(e, pkgmgr.ErrUnsupported):
		response.FailEvent(c, response.Forbidden, "api.the_system_or_software_is_not_controlled")
	case errors.Is(e, pkgmgr.ErrBusy), errors.Is(e, task.ErrBusy):
		response.FailEvent(c, response.Conflict, "api.software_installation_or_resource_operation_is_running")
	default:
		response.FailEvent(c, response.System, "api.software_operation_failed_check_the_task_log")
	}
}
func (m *Module) status(c *gin.Context) {
	locale := localize.FromRequest(c.Request)
	rows := make([]pkgmgr.State, 0, 3)
	for _, id := range []string{"openresty", "mysql", "docker"} {
		state, e := m.packages.Status(c.Request.Context(), id)
		if e != nil {
			fail(c, e)
			return
		}
		rows = append(rows, softwarePresentation(state, locale))
	}
	var active store.Task
	e := m.db.Omit("result").Where("module = ? AND status = ?", "software", "running").Order("started_at DESC").First(&active).Error
	if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
		response.Fail(c, response.Internal, "")
		return
	}
	var summary any
	if active.ID != "" {
		summary = task.Summary(active, locale)
	}
	response.OK(c, gin.H{"list": rows, "activeTask": summary})
}
func (m *Module) catalog(c *gin.Context) {
	locale := localize.FromRequest(c.Request)
	var active []store.Task
	if e := m.db.Omit("result").Where("module = ? AND status = ?", "software", "running").Order("started_at DESC").Find(&active).Error; e != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	summaries := make([]map[string]any, 0, len(active))
	for _, row := range active {
		summaries = append(summaries, task.Summary(row, locale))
	}
	var latest any
	if len(summaries) > 0 {
		latest = summaries[0]
	}
	ctx := c.Request.Context()
	var projects []store.Website
	if err := m.db.WithContext(ctx).
		Select("id", "project_type", "runtime_launch").
		Where("project_type IN ? AND runtime_version <> '' AND proxy_target <> ''", pkgmgr.ProjectRuntimes()).
		Find(&projects).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	instanceCounts, runningCounts := map[string]int{}, map[string]int{}
	var projectStates map[string]pkgmgr.ProjectContainerState
	if len(projects) > 0 {
		projectStates = m.packages.ProjectContainerStates(ctx)
	}
	for _, row := range projects {
		id := row.ProjectType
		state, hasContainer := projectStates[row.ID]
		if state.Tomcat || (!hasContainer && row.RuntimeLaunch == "tomcat") {
			id = "tomcat"
		}
		instanceCounts[id]++
		if state.Running {
			runningCounts[id]++
		}
	}
	list := m.packages.Catalog(ctx)
	for i := range list {
		list[i] = softwarePresentation(list[i], locale)
	}
	var phpSites []store.Website
	if err := m.db.WithContext(ctx).
		Select("name", "php_version").
		Where("php_version <> ''").
		Order("name ASC").
		Find(&phpSites).Error; err == nil && len(phpSites) > 0 {
		sitesByPHP := make(map[string][]string)
		for _, site := range phpSites {
			key := "php-" + site.PHPVersion
			sitesByPHP[key] = append(sitesByPHP[key], site.Name)
		}
		for i := range list {
			if sites := sitesByPHP[list[i].ID]; len(sites) > 0 {
				list[i].UsedBySites = sites
			}
		}
	}
	response.OK(c, gin.H{
		"list": list, "activeTasks": summaries, "activeTask": latest,
		"projectInstanceCounts": instanceCounts, "projectRunningCounts": runningCounts,
	})
}

func softwarePresentation(state pkgmgr.State, locale localize.Locale) pkgmgr.State {
	if name := locale.Label("software."+state.ID+".name", state.Name); name != state.Name {
		state.DisplayName = name
	}
	if label := locale.Label(state.PkgManagerCode, state.PkgManager); label != state.PkgManager {
		state.PkgManagerLabel = label
	}
	state.Description = locale.Label("software."+state.ID+".description", state.Description)
	state.Reason = locale.Record(state.Reason)
	return state
}

func (m *Module) phpUsedBySites(ctx context.Context, appID string) ([]string, error) {
	var sites []store.Website
	if err := m.db.WithContext(ctx).
		Select("name").
		Where("php_version = ?", strings.TrimPrefix(appID, "php-")).
		Order("name ASC").
		Find(&sites).Error; err != nil {
		return nil, err
	}
	names := make([]string, 0, len(sites))
	for _, s := range sites {
		if s.Name != "" {
			names = append(names, s.Name)
		}
	}
	return names, nil
}

func formatPHPInUseError(appID string, sites []string) error {
	const maxShow = 3
	label := pkgmgr.Name(appID)
	if len(sites) <= maxShow {
		return localize.Error("software.php_in_use", label, strings.Join(sites, ", "))
	}
	return localize.Error("software.php_in_use_multiple", label, strings.Join(sites[:maxShow], ", "), len(sites))
}
func (m *Module) install(c *gin.Context) {
	m.change(c, "install")
}
func (m *Module) uninstall(c *gin.Context) {
	m.change(c, "uninstall")
}
func (m *Module) update(c *gin.Context) { m.change(c, "update") }
func (m *Module) change(c *gin.Context, action string) {
	uninstall := action == "uninstall"
	var in struct {
		ID              string `json:"id"`
		Version         string `json:"version"`
		ConfirmName     string `json:"confirmName"`
		Source          string `json:"source"`
		Mirror          string `json:"mirror"`
		ExtensionMirror string `json:"extensionMirror"`
		GitHubProxy     string `json:"githubProxy"`
		EnvironmentID   string `json:"environmentId"`
		NewInstance     bool   `json:"newInstance"`
		InstanceName    string `json:"instanceName"`
		InstanceID      string `json:"instanceId"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !pkgmgr.ValidID(in.ID) || in.ID == "nginx" {
		fail(c, pkgmgr.ErrUnsupported)
		return
	}
	if uninstall && in.ConfirmName != pkgmgr.Name(in.ID) {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_full_software_name_to")
		return
	}
	runtimeEnvironment := pkgmgr.IsRuntimeEnvironment(in.ID)
	if uninstall && runtimeEnvironment && in.EnvironmentID == "" {
		response.FailEvent(c, response.Invalid, "api.select_the_runtime_to_uninstall")
		return
	}
	if uninstall && pkgmgr.IsPHP(in.ID) {
		sites, err := m.phpUsedBySites(c.Request.Context(), in.ID)
		if err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		if len(sites) > 0 {
			response.FailError(c, response.Conflict, formatPHPInUseError(in.ID, sites))
			return
		}
	}
	if in.NewInstance {
		in.InstanceName = strings.TrimSpace(in.InstanceName)
		if action != "install" || !pkgmgr.IsDatabaseContainer(in.ID) || len(in.InstanceName) > 100 || strings.IndexFunc(in.InstanceName, unicode.IsControl) >= 0 {
			response.FailEvent(c, response.Invalid, "api.invalid_database_instance_name_or_operation")
			return
		}
	}
	if in.InstanceID != "" && (action != "update" || !pkgmgr.IsDatabaseContainer(in.ID)) {
		response.FailEvent(c, response.Invalid, "api.database_instance_operation_is_invalid")
		return
	}
	if in.ExtensionMirror != "" && action != "install" {
		response.FailEvent(c, response.Invalid, "api.invalid_php_extension_mirror")
		return
	}
	var choice pkgmgr.SourceSelection
	if !uninstall {
		var e error
		choice, e = m.packages.SelectSource(in.ID, pkgmgr.SourceSelection{
			Source: in.Source, Mirror: in.Mirror, ExtensionMirror: in.ExtensionMirror, GitHubProxy: in.GitHubProxy,
		})
		if e != nil {
			response.FailError(c, response.Invalid, e)
			return
		}
		if in.Version == "" && in.Source != "" {
			response.FailEvent(c, response.Invalid, "api.please_select_the_download_source_and_software")
			return
		}
	}
	if _, e := m.packages.Detect(); e != nil && !pkgmgr.UsesDocker(in.ID) {
		fail(c, e)
		return
	}
	session := auth.Current(c)
	lockID := in.ID
	if in.ID == "mysql" || in.ID == "mariadb" {
		lockID = "database-server"
	}
	appLabel := pkgmgr.Name(in.ID)
	if in.Version != "" {
		appLabel += " " + in.Version
	}
	targetCode := map[string]string{
		"install":   "task.software.install",
		"uninstall": "task.software.uninstall",
		"update":    "task.software.update",
	}[action]
	if action == "uninstall" {
		appLabel = pkgmgr.Name(in.ID)
	}
	target := localize.New("task.software.action", action, appLabel)
	if targetCode != "" {
		target = localize.New(targetCode, appLabel)
	}
	id, e := m.tasks.Submit(task.Meta{Module: "software", Action: action, TargetEvent: target, ResourceID: in.ID, LockKey: "software-install:" + lockID, Username: session.User.Username, IP: m.auth.ClientIP(c)}, func(ctx context.Context, log *task.Log) (any, error) {
		var state pkgmgr.State
		var e error
		if uninstall && runtimeEnvironment {
			query := runtimeProjects(m.db.WithContext(ctx), in.ID).Where("runtime_environment = ?", in.EnvironmentID)
			var count int64
			if e = query.Count(&count).Error; e != nil {
				return state, e
			}
			if count > 0 {
				log.Event(localize.New("task.a_site_is_still_using_this_runtime"))
				return state, localize.Error("error.a_site_is_still_using_this_runtime")
			}
			return nil, m.packages.RemoveRuntimeEnvironment(in.ID, in.EnvironmentID)
		}
		if action == "install" && runtimeEnvironment {
			item, err := m.packages.InstallRuntimeEnvironment(ctx, in.ID, in.Version, log.Line, choice)
			return gin.H{"environmentId": item.ID, "version": item.Version}, err
		}
		if in.NewInstance {
			return nil, m.packages.InstallDatabaseInstance(ctx, in.ID, in.InstanceName, in.Version, log.Line, choice)
		}
		if action == "uninstall" && pkgmgr.IsPHP(in.ID) {
			sites, err := m.phpUsedBySites(ctx, in.ID)
			if err != nil {
				return state, err
			}
			if len(sites) > 0 {
				return state, formatPHPInUseError(in.ID, sites)
			}
		}
		if uninstall {
			state, e = m.packages.Uninstall(ctx, in.ID, log.Line)
		} else if action == "update" && in.InstanceID != "" {
			e = m.packages.UpdateDatabaseInstance(ctx, in.ID, in.InstanceID, in.Version, log.Line, choice)
		} else if action == "update" {
			state, e = m.packages.UpdateRelease(ctx, in.ID, in.Version, log.Line, choice)
		} else {
			if in.Version != "" || choice.ExtensionMirror != "" {
				state, e = m.packages.InstallRelease(ctx, in.ID, in.Version, log.Line, choice)
			} else {
				state, e = m.packages.Install(ctx, in.ID, log.Line)
			}
		}
		if e != nil {
			log.Error(e)
			return state, e
		}
		if !uninstall && in.ID == "docker" {
			m.packages.EnsureDefaultDockerMirrors(ctx)
		}
		if !uninstall && in.ID == "openresty" {
			if e = m.webCheck(); e != nil {
				log.Error(e)
				return state, e
			}
		}
		if uninstall {
			log.Event(localize.New("task.uninstall_completed_and_re_test_software_status"))
		} else {
			log.Event(localize.New("task.software_operation_complete_status_re_detected"))
		}
		return state, nil
	})
	if e != nil {
		fail(c, e)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
func (m *Module) service(c *gin.Context) {
	var in struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	if !response.Bind(c, &in) {
		return
	}
	state, e := m.packages.Service(c.Request.Context(), in.ID, in.Action)
	if e != nil {
		if errors.Is(e, pkgmgr.ErrUnsupported) || errors.Is(e, pkgmgr.ErrBusy) {
			fail(c, e)
		} else {
			response.FailError(c, response.System, e)
		}
		return
	}
	if in.ID == "rsync" {
		select {
		case m.rsyncChanged <- struct{}{}:
		default:
		}
	}
	response.OK(c, gin.H{"running": state.Running})
}

func (m *Module) versions(c *gin.Context) {
	id := c.Param("id")
	if !pkgmgr.ValidID(id) {
		response.FailEvent(c, response.Invalid, "api.software_does_not_exist")
		return
	}
	choice, e := m.packages.SelectSource(id, pkgmgr.SourceSelection{Source: c.Query("source"), Mirror: c.Query("mirror")})
	if e != nil {
		response.FailError(c, response.Invalid, e)
		return
	}
	refresh := c.Query("refresh") == "true"
	if !refresh && pkgmgr.UsesDocker(id) && !pkgmgr.IsRuntimeEnvironment(id) {
		m.packages.RefreshContainerIfEmpty(c.Request.Context(), id)
	}
	rows, e := m.packages.Releases(c.Request.Context(), id, refresh, choice)
	if e != nil {
		response.FailError(c, response.System, e)
		return
	}
	if !pkgmgr.UsesDocker(id) {
		state, err := m.packages.Status(c.Request.Context(), id)
		if err == nil && state.Installed && state.Version != nil && !slices.ContainsFunc(rows, func(row pkgmgr.Release) bool { return row.Version == *state.Version }) {
			rows = append(append([]pkgmgr.Release(nil), rows...), pkgmgr.Release{Version: *state.Version, Source: localize.Encode(localize.New("release.source.currently_installed")), Method: "compile"})
		}
	}
	meta := m.packages.VersionInfo(id, choice)
	locale := localize.FromRequest(c.Request)
	rows = slices.Clone(rows)
	for i := range rows {
		rows[i].Source = locale.Record(rows[i].Source)
		rows[i].UnavailableReason = locale.Record(rows[i].UnavailableReason)
	}
	response.OK(c, gin.H{"list": rows, "syncedAt": meta.SyncedAt, "notice": locale.Record(meta.Notice)})
}
func (m *Module) sources(c *gin.Context) {
	id := c.Param("id")
	if !pkgmgr.ValidID(id) {
		response.FailEvent(c, response.Invalid, "api.software_does_not_exist")
		return
	}
	sources := pkgmgr.SourceOptions(id)
	locale := localize.FromRequest(c.Request)
	for i := range sources {
		sources[i].Label = locale.Render(localize.New(sources[i].Label))
	}
	out := gin.H{"list": sources, "current": m.packages.InstalledSource(id)}
	if pkgmgr.UsesDocker(id) {
		out["container"] = true
		out["mirrors"] = m.packages.DockerMirrors()
	}
	if pkgmgr.SupportsGitHubProxy(id) {
		out["githubProxy"] = true
		out["githubMirrors"] = pkgmgr.DefaultGitHubMirrors()
	}
	if pkgmgr.IsPHP(id) {
		mirrors := pkgmgr.PHPExtensionMirrors()
		for i := range mirrors {
			address := mirrors[i].Value
			if address == "default" {
				address = "https://deb.debian.org"
			}
			mirrors[i].Label = locale.Render(localize.New(mirrors[i].Label)) + " [" + address + "]"
		}
		out["extensionMirrors"] = mirrors
	}
	response.OK(c, out)
}
func (m *Module) settings(c *gin.Context) {
	data, e := m.packages.Settings(c.Request.Context(), c.Param("id"), c.Query("kind"))
	if e != nil {
		response.FailError(c, response.System, e)
		return
	}
	response.OK(c, data)
}
func (m *Module) saveSettings(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		Content  string `json:"content"`
		Revision string `json:"revision"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Content) > 1<<20 || len(in.Revision) != 64 {
		response.FailEvent(c, response.Invalid, "api.invalid_configuration_or_amendment_number")
		return
	}
	if e := m.packages.SaveSettings(c.Request.Context(), c.Param("id"), in.Content, in.Revision, c.Query("kind")); e != nil {
		response.FailError(c, response.System, e)
		return
	}
	response.OK(c, gin.H{"saved": true})
}

func (m *Module) logs(c *gin.Context) {
	text, e := m.packages.Logs(c.Request.Context(), c.Param("id"))
	if e != nil {
		response.FailError(c, response.System, e)
		return
	}
	response.OK(c, text)
}

func (m *Module) checkUpdates(c *gin.Context) {
	states := m.packages.Catalog(c.Request.Context())
	type result struct {
		ID     string `json:"id"`
		Notice string `json:"notice"`
	}
	category := strings.TrimSpace(c.Query("category"))
	eligible := []pkgmgr.State{}
	for _, state := range states {
		if !state.Updateable {
			continue
		}
		if category != "" && state.Category != category {
			continue
		}
		eligible = append(eligible, state)
	}
	rows := make([]result, len(eligible))
	locale := localize.FromRequest(c.Request)
	for i, state := range eligible {
		if c.Request.Context().Err() != nil {
			break
		}
		_, e := m.packages.Releases(c.Request.Context(), state.ID, true)
		rows[i].ID = state.ID
		if e != nil {
			rows[i].Notice = response.Summary(locale.RenderError(e))
		} else {
			rows[i].Notice = locale.Record(m.packages.VersionInfo(state.ID).Notice)
		}
		if i+1 < len(eligible) {
			select {
			case <-c.Request.Context().Done():
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	response.OK(c, gin.H{"list": rows})
}
