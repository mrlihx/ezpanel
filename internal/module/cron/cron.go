package cron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	backupmodule "ezpanel/internal/module/backup"
	"ezpanel/internal/module/database"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	robcron "github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

type AlertSender interface {
	SendAlert(ctx context.Context, channelIDs []string, title, message string) error
}

type Module struct {
	db                *gorm.DB
	cfg               config.Config
	tasks             *task.Manager
	databases         *database.Module
	backups           *backupmodule.Module
	auth              *auth.Service
	engine            *robcron.Cron
	location          *time.Location
	mu                sync.Mutex
	entries           map[string]robcron.EntryID
	running           map[string]bool
	blockedPorts      func() []int
	renewCertificates func(context.Context, int, *task.Log) (any, error)
	restartProject    func(context.Context, string, func(string)) error
	alertSender       AlertSender
	retryBackoff      func(attempt int) time.Duration
	policy            *pathsafe.Policy
}
type jobConfig struct {
	ScriptPath       string `json:"scriptPath,omitempty"`
	TargetID         string `json:"targetId,omitempty"`
	TargetName       string `json:"targetName,omitempty"`
	AllSites         bool   `json:"allSites,omitempty"`
	SkipDisabledSite bool   `json:"skipDisabledSite,omitempty"`
	AllDatabases     bool   `json:"allDatabases,omitempty"`
	urlSettings
	TimeoutSec      int      `json:"timeoutSec,omitempty"`
	RenewBeforeDays int      `json:"renewBeforeDays,omitempty"`
	DirectoryPath   string   `json:"directoryPath,omitempty"`
	BackupStorageID string   `json:"backupStorageId,omitempty"`
	BackupDirectory string   `json:"backupDirectory,omitempty"`
	KeepLocal       bool     `json:"keepLocal,omitempty"`
	ExcludeRules    string   `json:"excludeRules,omitempty"`
	RetryCount      int      `json:"retryCount,omitempty"`
	AlertOnFailure  bool     `json:"alertOnFailure,omitempty"`
	AlertChannelIDs []string `json:"alertChannelIds,omitempty"`
	RetentionMode   string   `json:"retentionMode,omitempty"`
	KeepDaily       int      `json:"keepDaily,omitempty"`
	KeepWeekly      int      `json:"keepWeekly,omitempty"`
	KeepMonthly     int      `json:"keepMonthly,omitempty"`
}
type input struct {
	Name             string `json:"name"`
	Type             string `json:"type"`
	Schedule         string `json:"schedule"`
	Script           string `json:"script"`
	TargetID         string `json:"targetId"`
	TargetName       string `json:"targetName"`
	AllSites         bool   `json:"allSites"`
	SkipDisabledSite bool   `json:"skipDisabledSite"`
	AllDatabases     bool   `json:"allDatabases"`
	urlSettings
	KeepCount       int      `json:"keepCount"`
	TimeoutSec      int      `json:"timeoutSec"`
	RenewBeforeDays int      `json:"renewBeforeDays"`
	DirectoryPath   string   `json:"directoryPath"`
	BackupStorageID string   `json:"backupStorageId"`
	BackupDirectory string   `json:"backupDirectory"`
	KeepLocal       bool     `json:"keepLocal"`
	ExcludeRules    string   `json:"excludeRules"`
	RetryCount      int      `json:"retryCount"`
	AlertOnFailure  bool     `json:"alertOnFailure"`
	AlertChannelIDs []string `json:"alertChannelIds"`
	RetentionMode   string   `json:"retentionMode"`
	KeepDaily       int      `json:"keepDaily"`
	KeepWeekly      int      `json:"keepWeekly"`
	KeepMonthly     int      `json:"keepMonthly"`
}

const invalidScheduleReason = "cron.schedule.invalid"

var (
	parser            = robcron.NewParser(robcron.Minute | robcron.Hour | robcron.Dom | robcron.Month | robcron.Dow)
	parserWithSeconds = robcron.NewParser(robcron.Second | robcron.Minute | robcron.Hour | robcron.Dom | robcron.Month | robcron.Dow)
)

func New(db *gorm.DB, cfg config.Config, tasks *task.Manager, databases *database.Module, a *auth.Service, backups ...*backupmodule.Module) (*Module, error) {
	loc, e := time.LoadLocation(cfg.Timezone)
	if e != nil {
		return nil, e
	}
	policy, e := pathsafe.New(cfg.InstallDir)
	if e != nil {
		return nil, e
	}
	m := &Module{policy: policy, db: db, cfg: cfg, tasks: tasks, databases: databases, auth: a, location: loc, engine: robcron.New(robcron.WithLocation(loc)), entries: map[string]robcron.EntryID{}, running: map[string]bool{}, blockedPorts: func() []int { return []int{cfg.Port} }}
	m.backups = backupmodule.New(db, cfg, tasks, a, nil)
	if len(backups) > 0 {
		m.backups = backups[0]
	}
	if e = os.MkdirAll(filepath.Join(cfg.DataDir(), "cron-scripts"), 0700); e != nil {
		return nil, e
	}
	var rows []store.CronJob
	if e = db.Where("enabled = ?", true).Find(&rows).Error; e != nil {
		return nil, e
	}
	for _, r := range rows {
		if _, _, e = m.previewForType(r.Type, r.Schedule); e != nil {
			slog.Warn("runtime.skip_invalid_scheduled_tasks", "id", r.ID, "name", r.Name, "error", e)
			if err := db.Model(&r).Updates(map[string]any{
				"enabled": false, "disabled_reason": invalidScheduleReason,
			}).Error; err != nil {
				slog.Error("runtime.tag_scheduled_task_failed", "id", r.ID, "error", err)
			}
			continue
		}
		if e = m.schedule(r); e != nil {
			return nil, e
		}
	}

	if _, e = m.engine.AddFunc("0 3 * * *", func() { m.cleanupRetention() }); e != nil {
		return nil, e
	}
	m.engine.Start()
	return m, nil
}
func (m *Module) Name() string { return "cron" }
func (m *Module) Close()       { ctx := m.engine.Stop(); <-ctx.Done() }

func (m *Module) ValidatePluginSchedule(expression string) error {
	_, _, err := m.preview(expression)
	return err
}

func (m *Module) AddPluginSchedule(expression string, run func()) (func(), error) {
	schedule, _, err := m.preview(expression)
	if err != nil {
		return nil, err
	}
	id := m.engine.Schedule(schedule, robcron.FuncJob(run))
	return func() { m.engine.Remove(id) }, nil
}

// SetBlockedPorts 供插件运行器提供当前Host API及插件监听端口；每次实际拨号重新取值。
func (m *Module) SetBlockedPorts(f func() []int) { m.mu.Lock(); m.blockedPorts = f; m.mu.Unlock() }

// SetCertificateRenewer 注入证书续签与部署流程，计划任务只负责调度。
func (m *Module) SetCertificateRenewer(f func(context.Context, int, *task.Log) (any, error)) {
	m.mu.Lock()
	m.renewCertificates = f
	m.mu.Unlock()
}
func (m *Module) SetProjectRestarter(f func(context.Context, string, func(string)) error) {
	m.mu.Lock()
	m.restartProject = f
	m.mu.Unlock()
}
func (m *Module) SetAlertSender(sender AlertSender) {
	m.mu.Lock()
	m.alertSender = sender
	m.mu.Unlock()
}
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/crons")
	r.GET("", m.list)
	r.POST("", m.save)
	r.POST("/preview", m.previewHandler)
	r.POST("/test-url", m.testURL)
	r.GET("/columns", m.columns)
	r.PUT("/columns", m.columns)
	r.GET("/:id", m.detail)
	r.PUT("/:id", m.save)
	r.DELETE("/:id", m.delete)
	r.POST("/:id/enable", m.toggle)
	r.POST("/:id/disable", m.toggle)
	r.POST("/:id/run", m.runHandler)
	history := r.Group("/:id", m.requireJobHistory)
	history.GET("/runs", m.runs)
	history.GET("/logs", m.logs)
	history.GET("/log-view", m.logView)
	history.GET("/log-view/stream", m.logView)
	history.DELETE("/logs", m.clearLogs)
}
func (m *Module) requireJobHistory(c *gin.Context) {
	if auth.Current(c).IsAdminSession() {
		return
	}
	id := c.Param("id")
	job, err := m.row(id)
	if err != nil {
		failure(c, err)
		return
	}
	if auth.CronRequiresAdmin(job.Type) {
		auth.RequireAdminSession(c)
		return
	}
	runs, err := m.tasks.ListCronRuns(id)
	if err != nil {
		failure(c, err)
		return
	}
	for _, r := range runs {
		if auth.CronRequiresAdmin(r.Action) {
			auth.RequireAdminSession(c)
			return
		}
	}
}

func (m *Module) preview(expression string) (robcron.Schedule, []time.Time, error) {
	return m.previewForType("", expression)
}

func (m *Module) previewForType(jobType, expression string) (robcron.Schedule, []time.Time, error) {
	fields := strings.Fields(expression)
	if strings.Contains(expression, "CRON_TZ") || strings.Contains(expression, "TZ=") || strings.Contains(expression, "@") {
		return nil, nil, localize.Error("error.only_five_cron_segments_are_supported")
	}
	var (
		s robcron.Schedule
		e error
	)
	switch len(fields) {
	case 5:
		s, e = parser.Parse(expression)
	case 6:
		if jobType != "" && jobType != "shell" {
			return nil, nil, localize.Error("error.only_five_cron_segments_are_supported")
		}
		s, e = parserWithSeconds.Parse(expression)
	default:
		return nil, nil, localize.Error("error.only_five_cron_segments_are_supported")
	}
	if e != nil {
		return nil, nil, localize.Error("error.cron_expression_invalid")
	}
	sampleCount := 3
	if len(fields) == 6 {
		sampleCount = 6
	}
	times := []time.Time{}
	next := time.Now().In(m.location)
	for range sampleCount {
		next = s.Next(next)
		if next.IsZero() {
			break
		}
		times = append(times, next.In(m.location))
	}
	if len(times) == 0 {
		return nil, nil, localize.Error("error.cron_expression_does_not_have_the_next")
	}
	if len(fields) == 6 {
		for i := 1; i < len(times); i++ {
			if times[i].Sub(times[i-1]) < 3*time.Second {
				return nil, nil, localize.Error("error.cron_second_interval_min")
			}
		}
	}
	if len(times) > 3 {
		times = times[:3]
	}
	return s, times, nil
}
func description(expression string, locale localize.Locale) string {
	p := strings.Fields(expression)
	if len(p) == 6 {
		if strings.HasPrefix(p[0], "*/") && p[1] == "*" && p[2] == "*" && p[3] == "*" && p[4] == "*" && p[5] == "*" {
			return locale.Render(localize.New("cron.schedule.every_seconds", strings.TrimPrefix(p[0], "*/")))
		}
		return locale.Render(localize.New("cron.schedule.custom", expression))
	}
	if len(p) != 5 {
		return expression
	}
	if p[2] == "*" && p[3] == "*" && p[4] == "*" {
		if p[0] == "*" && p[1] == "*" {
			return locale.Render(localize.New("cron.schedule.every_minute"))
		}
		if strings.HasPrefix(p[0], "*/") && p[1] == "*" {
			return locale.Render(localize.New("cron.schedule.minutes", strings.TrimPrefix(p[0], "*/")))
		}
		if p[1] == "*" {
			return locale.Render(localize.New("cron.schedule.hourly", p[0]))
		}
		if strings.HasPrefix(p[1], "*/") {
			return locale.Render(localize.New("cron.schedule.every_hours", strings.TrimPrefix(p[1], "*/"), p[0]))
		}
		return locale.Render(localize.New("cron.schedule.daily", p[1], p[0]))
	}
	if p[2] != "*" && p[4] != "*" {
		return locale.Render(localize.New("cron.schedule.custom_or", expression))
	}
	return locale.Render(localize.New("cron.schedule.custom", expression))
}
func (m *Module) previewHandler(c *gin.Context) {
	var p struct {
		Type     string `json:"type"`
		Schedule string `json:"schedule"`
	}
	if !response.Bind(c, &p) {
		return
	}
	_, times, e := m.previewForType(p.Type, p.Schedule)
	if e != nil {
		response.FailError(c, response.Invalid, e)
		return
	}
	response.OK(c, gin.H{"timezone": m.cfg.Timezone, "scheduleDesc": description(p.Schedule, localize.FromRequest(c.Request)), "nextRuns": times})
}
func (m *Module) schedule(r store.CronJob) error {
	if old, ok := m.entries[r.ID]; ok {
		m.engine.Remove(old)
		delete(m.entries, r.ID)
	}
	if !r.Enabled {
		return nil
	}
	sched, _, e := m.previewForType(r.Type, r.Schedule)
	if e != nil {
		return e
	}
	id := m.engine.Schedule(sched, robcron.FuncJob(func() { _, _ = m.submit(r.ID, "", "", true, true) }))
	m.entries[r.ID] = id
	return nil
}
func failure(c *gin.Context, e error) {
	switch {
	case errors.Is(e, task.ErrBusy):
		response.FailEvent(c, response.Conflict, "api.task_or_backup_target_running")
	case errors.Is(e, gorm.ErrRecordNotFound):
		response.FailEvent(c, response.NotFound, "api.the_planned_mission_does_not_exist")
	default:
		response.FailError(c, response.System, e)
	}
}
func (m *Module) row(id string) (store.CronJob, error) {
	var r store.CronJob
	e := m.db.First(&r, "id = ?", id).Error
	return r, e
}
func decode(r store.CronJob) jobConfig {
	var cfg jobConfig
	json.Unmarshal([]byte(r.Config), &cfg)
	if r.Type == "renew_certificate" && cfg.RenewBeforeDays == 0 {
		cfg.RenewBeforeDays = 15
	}
	return cfg
}
func cronTarget(r store.CronJob, cfg jobConfig) (string, localize.Event) {
	switch {
	case r.Type == "backup_directory":
		return cfg.DirectoryPath, localize.Event{}
	case r.Type == "renew_certificate":
		return "", localize.New("cron.target.managed_certificates")
	case cfg.AllSites:
		return "", localize.New("cron.target.all_static_sites")
	case cfg.AllDatabases:
		return "", localize.New("cron.target.all_databases")
	case cfg.URL != "":
		return safeURL(cfg.URL), localize.Event{}
	case cfg.TargetName != "":
		return cfg.TargetName, localize.Event{}
	case r.Name != "":
		return r.Name, localize.Event{}
	default:
		return cfg.TargetID, localize.Event{}
	}
}
func (m *Module) view(r store.CronJob, locale localize.Locale) gin.H {
	cfg := decode(r)
	target, event := cronTarget(r, cfg)
	if event.Code != "" {
		target = locale.Render(event)
	}
	backupPath := m.localBackupPath(r.Type, cfg)
	backupTarget := ""
	if backupSubdirs[r.Type] != "" {
		backupTarget = locale.Render(localize.New("cron.local_backup"))
		if cfg.BackupStorageID != "" && cfg.BackupStorageID != "local" {
			backupTarget = m.backups.StorageName(cfg.BackupStorageID)
			if cfg.KeepLocal {
				backupTarget = locale.Render(localize.New("cron.remote_and_local_backup", backupTarget))
			}
		}
	}
	retentionMode := cfg.RetentionMode
	if retentionMode == "" {
		retentionMode = "count"
	}
	reason := r.DisabledReason
	switch reason {
	case store.MigratedCronNeedsReview:
		reason = "cron.migrated_needs_review"
	case "静态网站已删除":
		reason = "cron.target.site_deleted"
	case "项目已删除":
		reason = "cron.target.project_deleted"
	case "数据库服务器已删除":
		reason = "cron.target.server_deleted"
	case "数据库已删除":
		reason = "cron.target.database_deleted"
	}
	return gin.H{"backupPath": backupPath, "backupTarget": backupTarget, "backupStorageId": cfg.BackupStorageID, "id": r.ID, "name": r.Name, "type": r.Type, "schedule": r.Schedule, "scheduleDesc": description(r.Schedule, locale), "timezone": m.cfg.Timezone, "target": target, "keepCount": r.KeepCount, "retryCount": cfg.RetryCount, "alertOnFailure": cfg.AlertOnFailure, "alertChannelIds": cfg.AlertChannelIDs, "skipDisabledSite": cfg.SkipDisabledSite, "retentionMode": retentionMode, "keepDaily": cfg.KeepDaily, "keepWeekly": cfg.KeepWeekly, "keepMonthly": cfg.KeepMonthly, "enabled": r.Enabled, "disabledReason": locale.Label(reason, reason), "scheduleInvalid": r.DisabledReason == invalidScheduleReason || r.DisabledReason == localize.Chinese.Label(invalidScheduleReason, ""), "lastRunAt": r.LastRunAt, "lastStatus": r.LastStatus, "createdAt": r.CreatedAt}
}
func (m *Module) list(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	q := m.db.Model(&store.CronJob{})
	if !auth.Current(c).IsAdminSession() {
		q = q.Where("type NOT IN ?", auth.AdminCronTypes())
	}
	if keyword := c.Query("keyword"); keyword != "" {
		q = q.Where("instr(name, ?) > 0", keyword)
	}
	if typ := c.Query("type"); typ != "" {
		q = q.Where("type = ?", typ)
	}
	switch c.Query("status") {
	case "enabled":
		q = q.Where("enabled = ?", true)
	case "disabled":
		q = q.Where("enabled = ?", false)
	case "failed":
		q = q.Where("last_status = ?", "failed")
	case "":
	default:
		response.FailEvent(c, response.Invalid, "api.job_status_invalid")
		return
	}
	var total int64
	var rows []store.CronJob
	if q.Count(&total).Error != nil || q.Order("created_at DESC,id DESC").Offset((page-1)*size).Limit(size).Find(&rows).Error != nil {
		failure(c, localize.Error("error.failed_to_read_the_scheduled_tasks"))
		return
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, m.view(r, localize.FromRequest(c.Request)))
	}
	response.OK(c, gin.H{"list": out, "total": total})
}
func (m *Module) detail(c *gin.Context) {
	r, e := m.row(c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	c.Set("panel.auditName", r.Name)
	if auth.CronRequiresAdmin(r.Type) && !auth.RequireAdminSession(c) {
		return
	}
	cfg := decode(r)
	v := m.view(r, localize.FromRequest(c.Request))
	v["targetId"] = cfg.TargetID
	v["targetName"] = cfg.TargetName
	v["allSites"] = cfg.AllSites
	v["skipDisabledSite"] = cfg.SkipDisabledSite
	v["allDatabases"] = cfg.AllDatabases
	v["url"] = cfg.URL
	v["urlMethod"] = cfg.Method
	v["userAgent"] = cfg.UserAgent
	v["urlParams"] = cfg.Params
	v["backupDirectory"] = cfg.BackupDirectory
	v["keepLocal"] = cfg.KeepLocal
	v["excludeRules"] = cfg.ExcludeRules
	v["timeoutSec"] = cfg.TimeoutSec
	v["renewBeforeDays"] = cfg.RenewBeforeDays
	v["directoryPath"] = cfg.DirectoryPath
	v["backupStorageId"] = cfg.BackupStorageID
	v["script"] = ""
	if cfg.ScriptPath != "" {
		b, e := os.ReadFile(cfg.ScriptPath)
		if e != nil {
			failure(c, localize.Error("error.task_script_not_readable"))
			return
		}
		v["script"] = string(b)
	}
	response.OK(c, v)
}
func (m *Module) validate(p *input) (jobConfig, error) {
	cfg := jobConfig{}
	if p.Name == "" || len([]rune(p.Name)) > 64 {
		return cfg, localize.Error("error.task_name_must_be_1_to_64")
	}
	if _, _, e := m.previewForType(p.Type, p.Schedule); e != nil {
		return cfg, e
	}
	switch p.Type {
	case "shell":
		if len(p.Script) > 64<<10 || !utf8.ValidString(p.Script) || strings.ContainsRune(p.Script, 0) {
			return cfg, localize.Error("error.script_shall_be_64kib_utf_8_text")
		}
		if err := m.checkShell(p.Script); err != nil {
			return cfg, err
		}
		if p.TimeoutSec == 0 {
			p.TimeoutSec = 3600
		}
		if p.TimeoutSec < 1 || p.TimeoutSec > 86400 {
			return cfg, localize.Error("error.scripts_must_be_1_to_86_400")
		}
		cfg.TimeoutSec = p.TimeoutSec
	case "backup_site":
		cfg.AllSites = p.AllSites
		cfg.SkipDisabledSite = p.SkipDisabledSite
		if p.AllSites {
			if p.TargetID != "" {
				return cfg, localize.Error("error.all_website_models_should_not_be_carried")
			}
			var n int64
			if m.db.Model(&store.Website{}).Where("root <> ?", "").Count(&n).Error != nil || n == 0 {
				return cfg, localize.Error("error.no_static_website_to_back_up")
			}
		} else {
			var site store.Website
			if m.db.First(&site, "id = ? AND root <> ?", p.TargetID, "").Error != nil {
				return cfg, localize.Error("error.static_website_does_not_exist")
			}
			cfg.TargetID = site.ID
			cfg.TargetName = site.Name
		}
	case "backup_db":
		var s store.DBServer
		if m.db.First(&s, "id = ?", p.TargetID).Error != nil {
			return cfg, localize.Error("error.database_server_does_not_exist")
		}
		cfg.TargetID = p.TargetID
		cfg.AllDatabases = p.AllDatabases
		if !cfg.AllDatabases {
			if !dbIdentifier.MatchString(p.TargetName) {
				return cfg, localize.Error("error.database_name_invalid")
			}
			switch strings.ToLower(p.TargetName) {
			case "mysql", "information_schema", "performance_schema", "sys":
				return cfg, localize.Error("error.the_system_database_is_not_intended_to")
			}
			cfg.TargetName = p.TargetName
		}
	case "restart_project":
		var site store.Website
		if m.db.First(&site, "id = ? AND runtime_environment <> '' AND runtime_command <> ''", p.TargetID).Error != nil {
			return cfg, localize.Error("error.the_project_does_not_exist_or_the")
		}
		cfg.TargetID, cfg.TargetName = site.ID, site.Name
	case "backup_directory":
		root, e := m.policy.Check(p.DirectoryPath, false)
		if e != nil {
			return cfg, localize.Error("error.backup_directory_is_not_readable_or_pointed")
		}
		if e = m.policy.CheckTree(root); e != nil {
			return cfg, localize.Error("error.backup_source_contains_a_protected_directory")
		}
		info, e := os.Stat(root)
		if e != nil || !info.IsDir() {
			return cfg, localize.Error("error.backup_source_must_be_a_directory")
		}
		cfg.DirectoryPath = root
	case "url":
		if err := p.urlSettings.validate(); err != nil {
			return cfg, err
		}
		cfg.urlSettings = p.urlSettings
	case "free_memory":
	case "renew_certificate":
		if p.RenewBeforeDays == 0 {
			p.RenewBeforeDays = 15
		}
		if p.RenewBeforeDays < 1 || p.RenewBeforeDays > 90 {
			return cfg, localize.Error("error.extensions_must_take_1_to_90_days")
		}
		cfg.RenewBeforeDays = p.RenewBeforeDays
	default:
		return cfg, localize.Error("error.invalid_task_type")
	}
	if backupSubdirs[p.Type] != "" {
		if p.BackupStorageID == "" {
			p.BackupStorageID = "local"
		}
		if e := m.backups.CheckStorage(p.BackupStorageID); e != nil {
			return cfg, e
		}
		cfg.BackupStorageID = p.BackupStorageID
		cfg.KeepLocal = cfg.BackupStorageID != "local" && p.KeepLocal
		if p.BackupDirectory != "" && (cfg.BackupStorageID == "local" || cfg.KeepLocal) {
			dir, err := m.backupDirectory(p.BackupDirectory)
			if err != nil {
				return cfg, err
			}
			cfg.BackupDirectory = dir
		}
		if p.Type == "backup_directory" && (cfg.BackupStorageID == "local" || cfg.KeepLocal) {
			dir := cfg.BackupDirectory
			if dir == "" {
				dir = m.cfg.Current().BackupRoot
			}
			dir = filepath.Join(dir, "directory", pathsafe.BackupName(filepath.Base(cfg.DirectoryPath)))
			if pathsafe.Contains(cfg.DirectoryPath, dir) {
				return cfg, localize.Error("error.backup_directory_is_in_the_source_directory")
			}
		}
		if p.Type != "backup_db" {
			if len(p.ExcludeRules) > 8192 {
				return cfg, localize.Error("error.discretion_rule_maximum_8_kib")
			}
			rules := []string{}
			for line := range strings.SplitSeq(p.ExcludeRules, "\n") {
				rule := strings.TrimSpace(line)
				if rule == "" {
					continue
				}
				rule = strings.TrimPrefix(rule, "./")
				if rule == "" || rule == "." || rule == ".." || strings.ContainsAny(rule, "\\\x00\r") || path.IsAbs(rule) || path.Clean(rule) != rule || strings.HasPrefix(rule, "../") {
					return cfg, localize.Error("error.the_exclusion_rule_must_be_a_relative")
				}
				if _, err := path.Match(rule, ""); err != nil {
					return cfg, localize.Error("error.exclusion_rules_contain_invalid_wildcards")
				}
				rules = append(rules, rule)
			}
			cfg.ExcludeRules = strings.Join(rules, "\n")
		}
		if p.KeepCount == 0 {
			p.KeepCount = 3
		}
		if p.KeepCount < 1 || p.KeepCount > 100 {
			return cfg, localize.Error("error.backup_numbers_must_be_1_to_100")
		}
		mode := strings.TrimSpace(p.RetentionMode)
		if mode == "" {
			mode = "count"
		}
		if mode != "count" && mode != "gfs" {
			return cfg, localize.Error("error.backup_retention_policy_invalid")
		}
		cfg.RetentionMode = mode
		if mode == "gfs" {
			daily, weekly, monthly := p.KeepDaily, p.KeepWeekly, p.KeepMonthly
			if daily == 0 && weekly == 0 && monthly == 0 {
				daily, weekly, monthly = 7, 4, 6
			}
			if daily < 0 || daily > 365 || weekly < 0 || weekly > 104 || monthly < 0 || monthly > 60 || (daily+weekly+monthly) == 0 {
				return cfg, localize.Error("error.invalid_gss_reservation_policy_parameter")
			}
			cfg.KeepDaily = daily
			cfg.KeepWeekly = weekly
			cfg.KeepMonthly = monthly
		}
	} else {
		p.KeepCount = 0
	}
	if p.RetryCount < 0 || p.RetryCount > 5 {
		return cfg, localize.Error("error.the_number_of_failed_retests_must_be")
	}
	cfg.RetryCount = p.RetryCount
	cfg.AlertOnFailure = p.AlertOnFailure
	if len(p.AlertChannelIDs) > 0 {
		seen := make(map[string]struct{}, len(p.AlertChannelIDs))
		for _, id := range p.AlertChannelIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			cfg.AlertChannelIDs = append(cfg.AlertChannelIDs, id)
		}
	}
	return cfg, nil
}

var backupSubdirs = map[string]string{"backup_site": "site", "backup_db": "database", "backup_directory": "directory"}

func (m *Module) localBackupPath(kind string, cfg jobConfig) string {
	subdir := backupSubdirs[kind]
	if subdir == "" || (cfg.BackupStorageID != "" && cfg.BackupStorageID != "local" && !cfg.KeepLocal) {
		return ""
	}
	root := cfg.BackupDirectory
	if root == "" {
		root = m.cfg.Current().BackupRoot
	}
	return filepath.Join(root, subdir)
}

func (m *Module) backupDirectory(raw string) (string, error) {
	dir, err := m.policy.Check(raw, true)
	if err != nil || m.policy.CheckTree(dir) != nil {
		return "", localize.Error("error.backup_save_path_is_not_available_or")
	}
	for _, root := range []string{m.cfg.InstallDir} {
		if pathsafe.Contains(root, dir) || pathsafe.Contains(dir, root) {
			return "", localize.Error("error.backup_save_path_cannot_overlap_with_program")
		}
	}
	if root := m.cfg.Current().SiteRoot; pathsafe.Contains(root, dir) || pathsafe.Contains(dir, root) {
		return "", localize.Error("error.backup_save_path_cannot_overlap_with_the")
	}
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return "", localize.Error("error.backup_saving_paths_must_be_directory")
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return dir, nil
}

func (m *Module) save(c *gin.Context) {
	var p input
	if !response.Bind(c, &p) {
		return
	}
	if name := strings.TrimSpace(p.Name); name != "" {
		c.Set("panel.auditName", name)
	}
	if auth.CronRequiresAdmin(p.Type) && !auth.RequireAdminSession(c) {
		return
	}
	cfg, e := m.validate(&p)
	if e != nil {
		response.FailError(c, response.Invalid, e)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r := store.CronJob{ID: store.ID(), Enabled: true}
	oldCfg := jobConfig{}
	var oldScript []byte
	if id := c.Param("id"); id != "" {
		r, e = m.row(id)
		if e != nil {
			failure(c, e)
			return
		}
		if auth.CronRequiresAdmin(r.Type) && !auth.RequireAdminSession(c) {
			return
		}
		if m.running[id] || m.hasRunning(id) {
			failure(c, task.ErrBusy)
			return
		}
		oldCfg = decode(r)
		if oldCfg.ScriptPath != "" {
			oldScript, e = os.ReadFile(oldCfg.ScriptPath)
			if e != nil {
				failure(c, localize.Error("error.old_script_reading_failed"))
				return
			}
		}
	}
	r.Name = p.Name
	r.Type = p.Type
	r.Schedule = strings.Join(strings.Fields(p.Schedule), " ")
	r.KeepCount = p.KeepCount
	r.DisabledReason = ""
	if p.Type == "shell" {
		cfg.ScriptPath = filepath.Join(m.cfg.DataDir(), "cron-scripts", r.ID+".sh")
		temp := cfg.ScriptPath + ".part"
		if e = os.WriteFile(temp, []byte(p.Script), 0700); e == nil {
			e = os.Rename(temp, cfg.ScriptPath)
		}
		if e != nil {
			os.Remove(temp)
			failure(c, localize.Error("error.task_script_save_failed"))
			return
		}
	}
	b, _ := json.Marshal(cfg)
	r.Config = string(b)
	if e = m.db.Save(&r).Error; e != nil {
		if cfg.ScriptPath != "" {
			if oldCfg.ScriptPath != "" {
				os.WriteFile(oldCfg.ScriptPath, oldScript, 0700)
			} else {
				os.Remove(cfg.ScriptPath)
			}
		}
		failure(c, localize.Error("error.job_configuration_save_failed"))
		return
	}
	if oldCfg.ScriptPath != "" && cfg.ScriptPath == "" {
		os.Remove(oldCfg.ScriptPath)
	}
	if e = m.schedule(r); e != nil {
		failure(c, e)
		return
	}
	response.OK(c, gin.H{"id": r.ID})
}
func (m *Module) toggle(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, e := m.row(c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	c.Set("panel.auditName", r.Name)
	if auth.CronRequiresAdmin(r.Type) && !auth.RequireAdminSession(c) {
		return
	}
	r.Enabled = strings.HasSuffix(c.FullPath(), "/enable")
	if r.Enabled {
		if r.DisabledReason == store.MigratedCronNeedsReview {
			response.FailEvent(c, response.Invalid, "cron.migrated_needs_review")
			return
		}
		cfg := decode(r)
		p := input{
			Name: r.Name, Type: r.Type, Schedule: r.Schedule, KeepCount: r.KeepCount,
			TargetID: cfg.TargetID, TargetName: cfg.TargetName, AllSites: cfg.AllSites, SkipDisabledSite: cfg.SkipDisabledSite,
			AllDatabases: cfg.AllDatabases, urlSettings: cfg.urlSettings,
			TimeoutSec: cfg.TimeoutSec, RenewBeforeDays: cfg.RenewBeforeDays,
			DirectoryPath: cfg.DirectoryPath, BackupStorageID: cfg.BackupStorageID,
			BackupDirectory: cfg.BackupDirectory, KeepLocal: cfg.KeepLocal, ExcludeRules: cfg.ExcludeRules,
			RetryCount: cfg.RetryCount, AlertOnFailure: cfg.AlertOnFailure, AlertChannelIDs: cfg.AlertChannelIDs,
			RetentionMode: cfg.RetentionMode, KeepDaily: cfg.KeepDaily, KeepWeekly: cfg.KeepWeekly, KeepMonthly: cfg.KeepMonthly,
		}
		if cfg.ScriptPath != "" {
			b, e := os.ReadFile(cfg.ScriptPath)
			if e != nil {
				failure(c, localize.Error("error.script_does_not_exist"))
				return
			}
			p.Script = string(b)
		}
		if _, e = m.validate(&p); e != nil {
			response.FailError(c, response.Invalid, e)
			return
		}
		r.DisabledReason = ""
	}
	if e = m.db.Save(&r).Error; e != nil {
		failure(c, e)
		return
	}
	if e = m.schedule(r); e != nil {
		failure(c, e)
		return
	}
	response.OK(c, nil)
}
func (m *Module) delete(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, e := m.row(c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	c.Set("panel.auditName", r.Name)
	if auth.CronRequiresAdmin(r.Type) && !auth.RequireAdminSession(c) {
		return
	}
	if m.running[r.ID] || m.hasRunning(r.ID) {
		failure(c, task.ErrBusy)
		return
	}
	cfg := decode(r)
	if e = m.removeRuns(r.ID); e != nil {
		failure(c, e)
		return
	}
	if e = m.db.Delete(&r).Error; e != nil {
		failure(c, e)
		return
	}
	m.tasks.NotifyCron(r.ID)
	if entry, ok := m.entries[r.ID]; ok {
		m.engine.Remove(entry)
		delete(m.entries, r.ID)
	}
	if cfg.ScriptPath != "" {
		os.Remove(cfg.ScriptPath)
	}
	response.OK(c, nil)
}
func (m *Module) runHandler(c *gin.Context) {
	session := auth.Current(c)
	id, e := m.submit(c.Param("id"), session.User.Username, m.auth.ClientIP(c), false, session.IsAdminSession())
	if errors.Is(e, errCronAdminRequired) {
		auth.RequireAdminSession(c)
		return
	}
	if e != nil {
		failure(c, e)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"runId": id})
}

var errCronAdminRequired = localize.Error("error.plan_tasks_require_administrator_privileges")

func (m *Module) submit(id, user, ip string, auto, admin bool) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, e := m.row(id)
	if e != nil {
		return "", e
	}
	if auth.CronRequiresAdmin(r.Type) && !admin {
		return "", errCronAdminRequired
	}
	if auto {
		user = "system"
	}
	if auto && !r.Enabled {
		return "", nil
	}
	if r.DisabledReason == store.MigratedCronNeedsReview {
		return "", localize.Error("cron.migrated_needs_review")
	}
	if m.running[id] {
		if auto {
			m.skipped(r, "cron.skip.previous_running")
		}
		return "", task.ErrBusy
	}
	cfg := decode(r)
	lock := "cron:" + id
	if r.Type == "backup_db" {
		lock = database.LockKey(cfg.TargetID)
	} else if r.Type == "restart_project" || (r.Type == "backup_site" && !cfg.AllSites) {
		lock = "website:" + cfg.TargetID
	} else if r.Type == "backup_directory" {
		lock = "directory:" + cfg.DirectoryPath
	}
	m.running[id] = true
	target, targetEvent := cronTarget(r, cfg)
	maxHistory := 200
	if len(strings.Fields(r.Schedule)) == 6 {
		maxHistory = 50
	}
	taskID, e := m.tasks.Submit(task.Meta{Module: "cron", Action: r.Type, Target: target, TargetEvent: targetEvent, ResourceID: r.ID, CronJobID: r.ID, MaxHistory: maxHistory, Username: user, IP: ip, LockKey: lock}, func(ctx context.Context, log *task.Log) (any, error) {
		defer func() { m.mu.Lock(); delete(m.running, id); m.mu.Unlock() }()
		started := time.Now()
		location, locErr := time.LoadLocation(m.cfg.Current().Timezone)
		if locErr != nil {
			location = time.UTC
		}
		log.Line("────────────────────────────────────────────────")
		log.Event(localize.New("task.commence_implementation", fmt.Sprintf("%s", started.In(location).Format(logTime)), fmt.Sprintf("%s", r.Name)))
		result, e := m.executeWithRetryAndAlert(ctx, r, cfg, log)
		finished := time.Now()
		status := localize.New("cron.run.succeeded")
		if e != nil {
			status = localize.New("cron.run.failed")
			log.Event(localize.New("task.reason_for_failure", e))
		}
		log.Event(localize.New("task.total_time_seconds", fmt.Sprintf("%s", finished.In(location).Format(logTime)), status, fmt.Sprintf("%.2f", finished.Sub(started).Seconds())))
		log.Line("────────────────────────────────────────────────")
		return result, e
	})
	if e != nil {
		delete(m.running, id)
		if auto && errors.Is(e, task.ErrBusy) {
			m.skipped(r, "cron.skip.target_busy")
		}
	}
	return taskID, e
}
func (m *Module) skipped(r store.CronJob, reason string) {
	slog.Info("runtime.skip_scheduled_tasks", "id", r.ID, "name", r.Name, "reason", reason)
}

func (m *Module) hasRunning(id string) bool {
	var count int64
	// 任务函数返回后仍需等待结束状态持久化，期间不允许删除关联记录。
	return m.db.Model(&store.Task{}).Where("cron_job_id = ? AND status = ?", id, "running").Count(&count).Error != nil || count > 0
}
