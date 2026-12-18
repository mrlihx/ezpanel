package task

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/eventstream"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrBusy = localize.Error("error.target_s_busy")

const (
	TomcatStart   = "tomcat-start"
	TomcatRestart = "tomcat-restart"
)

var changeModules = [...]string{"software", "cron", "website", "docker"}

type moduleTaskState struct {
	Revision string `json:"revision"`
	Running  int    `json:"running"`
}

type Meta struct {
	Module, Action, Target, ResourceID, CronJobID, Username, IP, LockKey string
	MaxHistory                                                           int
	TargetEvent                                                          localize.Event
}
type ItemResult struct {
	Target string `json:"target"`
	Code   int    `json:"code"`
	Msg    string `json:"msg"`
}
type BatchResult struct {
	Results      []ItemResult `json:"results"`
	SuccessCount int          `json:"successCount"`
	FailedCount  int          `json:"failedCount"`
}
type Manager struct {
	ctx          context.Context
	cancel       context.CancelFunc
	db           *gorm.DB
	cfg          config.Config
	mu           sync.Mutex
	locks        map[string]bool
	taskCancels  map[string]context.CancelFunc
	closed       bool
	wg           sync.WaitGroup
	secrets      []string
	eventMu      sync.Mutex
	historyMu    sync.Mutex
	listeners    map[string]map[chan struct{}]struct{}
	moduleStates map[string]moduleTaskState
	completed    func(store.Task)
}
type Log struct {
	mu        sync.Mutex
	file      *os.File
	size, max int64
	truncated bool
	rowID     string
	cronID    string
	err       error
	exitCode  *int
	manager   *Manager
	secrets   []string
}

func New(ctx context.Context, db *gorm.DB, cfg config.Config) (*Manager, error) {
	dir := filepath.Join(cfg.DataDir(), "task-logs")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	ctx, cancel := context.WithCancel(ctx)
	m := &Manager{ctx: ctx, cancel: cancel, db: db, cfg: cfg, locks: map[string]bool{}, taskCancels: map[string]context.CancelFunc{}, secrets: []string{cfg.JWTSecret, cfg.AESKey, cfg.Entry, cfg.InstallDir}}
	m.moduleStates = make(map[string]moduleTaskState, len(changeModules))
	initialRevision := store.ID()
	for _, module := range changeModules {
		m.moduleStates[module] = moduleTaskState{Revision: initialRevision}
	}
	var running []store.Task
	if e := db.Where("status = ?", "running").Find(&running).Error; e != nil {
		cancel()
		return nil, e
	}
	for _, r := range running {
		now := time.Now().UTC()
		if sharedLog(r) && r.LogSize == nil {
			if file, err := os.Open(r.LogPath); err == nil {
				base, baseErr := logBase(file)
				end, sizeErr := file.Seek(0, io.SeekEnd)
				file.Close()
				if baseErr == nil && sizeErr == nil {
					size := max(0, base+end-int64(logHeaderSize)-r.LogStart)
					r.LogSize = &size
				}
			}
		}
		r.Status = "interrupted"
		r.FinishedAt = &now
		r.ErrorCode = response.System
		r.ErrorMsg = localize.Encode(localize.New("task.interrupted_by_restart"))
		if e := db.Transaction(func(tx *gorm.DB) error {
			if e := tx.Save(&r).Error; e != nil {
				return e
			}
			if r.CronJobID != nil {
				if e := tx.Model(&store.CronJob{}).Where("id = ?", *r.CronJobID).Updates(map[string]any{"last_status": "interrupted"}).Error; e != nil {
					return e
				}
				return nil
			}
			return store.QueueTaskAudit(tx, store.OpLog{Module: r.Module, Action: r.Action, Target: r.Target, ResourceID: r.ResourceID, TaskID: &r.ID, Phase: "completed", ErrorCode: r.ErrorCode, ErrorMsg: r.ErrorMsg, CreatedAt: now})
		}); e != nil {
			cancel()
			return nil, e
		}
	}
	if err := store.FlushTaskAudits(db); err != nil {
		slog.Error("runtime.failed_to_publish_task_audit", "error", err)
	}
	return m, nil
}

func (m *Manager) redact(s string, extra ...string) string {
	currentEntry := m.cfg.Current().Entry
	for _, values := range [][]string{m.secrets, {currentEntry}, extra} {
		for _, v := range values {
			if v != "" {
				s = strings.ReplaceAll(s, v, "[REDACTED]")
			}
		}
	}
	return strings.ToValidUTF8(s, "�")
}
func (l *Log) Secrets(values ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.secrets = append(l.secrets, values...)
}
func (l *Log) EnvSecrets(env []string) {
	var values []string
	for _, s := range env {
		k, v, ok := strings.Cut(s, "=")
		k = strings.ToUpper(k)
		if ok && (k == "MYSQL_PWD" || strings.Contains(k, "PASSWORD") || strings.Contains(k, "TOKEN") || strings.Contains(k, "SECRET") || strings.Contains(k, "KEY")) {
			values = append(values, v)
		}
	}
	l.Secrets(values...)
}
func (l *Log) ExitCode(code int) { l.mu.Lock(); defer l.mu.Unlock(); l.exitCode = &code }
func (l *Log) TaskID() string    { return l.rowID }
func (l *Log) Line(s string) {
	l.write(localize.Event{}, s)
}

func (l *Log) Error(err error) {
	if event, ok := localize.ErrorEvent(err); ok {
		l.Event(event.MapArgs(func(value string) string { return response.Summary(value) }))
		return
	}
	l.Line(response.Summary(err.Error()))
}

func (l *Log) Event(event localize.Event) {
	l.write(event, "")
}

func (l *Log) write(event localize.Event, raw string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.truncated || l.err != nil {
		return
	}
	clean := func(value string) string {
		value = l.manager.redact(value, l.secrets...)
		return strings.ReplaceAll(strings.ReplaceAll(value, "\r", ""), "\n", " ")
	}
	var s string
	if event.Code != "" {
		s = localize.Encode(event.MapArgs(clean))
	} else {
		s = localize.EncodeRaw(clean(raw))
	}
	s += "\n"
	if l.size+int64(len(s)) > l.max {
		l.truncated = true
		l.err = l.manager.db.Model(&store.Task{}).Where("id = ?", l.rowID).Update("log_truncated", true).Error
		l.manager.notify("status:" + l.rowID)
		l.manager.notify("task:" + l.rowID)
		l.manager.NotifyCron(l.cronID)
		return
	}
	n, e := io.WriteString(l.file, s)
	l.size += int64(n)
	if e != nil {
		l.err = e
	}
	l.manager.notify("task:" + l.rowID)
	l.manager.NotifyCron(l.cronID)
}

func (m *Manager) SetCompletionHook(hook func(store.Task)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.completed = hook
}

func (m *Manager) Submit(meta Meta, fn func(context.Context, *Log) (any, error)) (string, error) {
	m.mu.Lock()
	if m.closed || m.ctx.Err() != nil {
		m.mu.Unlock()
		return "", localize.Error("error.task_manager_closed")
	}
	if meta.LockKey != "" && m.locks[meta.LockKey] {
		m.mu.Unlock()
		return "", ErrBusy
	}
	if meta.LockKey != "" {
		m.locks[meta.LockKey] = true
	}
	m.wg.Add(1)
	m.mu.Unlock()
	release := func() { m.mu.Lock(); delete(m.locks, meta.LockKey); m.mu.Unlock(); m.wg.Done() }
	id := store.ID()
	path := filepath.Join(m.cfg.DataDir(), "task-logs", id+".log")
	var f *os.File
	var start int64
	var e error
	if meta.CronJobID != "" {
		path = m.CronLogPath(meta.CronJobID)
		f, start, e = openCronLog(path)
	} else {
		f, e = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	}
	if e != nil {
		release()
		return "", e
	}
	var target string
	if meta.TargetEvent.Code != "" {
		target = localize.Encode(meta.TargetEvent.MapArgs(func(value string) string {
			return response.Summary(m.redact(value))
		}))
	} else {
		target = meta.Target
		if u, e := url.Parse(target); e == nil && u.IsAbs() && u.Host != "" {
			u.User = nil
			u.RawQuery = ""
			u.Fragment = ""
			target = u.String()
		}
		target = localize.EncodeRaw(response.Summary(m.redact(target)))
	}
	row := store.Task{ID: id, Module: meta.Module, Action: meta.Action, Target: target, ResourceID: meta.ResourceID, Status: "running", LogPath: path, StartedAt: time.Now().UTC()}
	if meta.CronJobID != "" {
		row.CronJobID = &meta.CronJobID
		row.LogStart = start
	}
	var username *string
	if meta.Username != "" {
		username = &meta.Username
	}
	skipAutoCronAudit := row.CronJobID != nil && username == nil
	audit := func(phase string, success bool) store.OpLog {
		return store.OpLog{Username: username, IP: meta.IP, Module: row.Module, Action: row.Action, Target: row.Target, ResourceID: row.ResourceID, TaskID: &id, Phase: phase, Success: success, ErrorCode: row.ErrorCode, ErrorMsg: row.ErrorMsg, CreatedAt: time.Now().UTC()}
	}
	e = m.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&row).Error; e != nil {
			return e
		}
		if row.CronJobID != nil {
			if e := tx.Model(&store.CronJob{}).Where("id = ?", *row.CronJobID).Updates(map[string]any{"last_status": "running", "last_run_at": row.StartedAt}).Error; e != nil {
				return e
			}
		}
		if skipAutoCronAudit {
			return nil
		}
		return store.QueueTaskAudit(tx, audit("submitted", true))
	})
	if e != nil {
		f.Close()
		if !sharedLog(row) {
			_ = os.Remove(path)
		}
		release()
		return "", e
	}
	if err := store.FlushTaskAudits(m.db); err != nil {
		slog.Error("runtime.failed_to_publish_task_audit", "taskId", id, "error", err)
	}
	ctx := m.ctx
	var cancel context.CancelFunc
	if supportsCancellation(meta.Module, meta.Action) {
		ctx, cancel = context.WithCancel(ctx)
		m.mu.Lock()
		m.taskCancels[id] = cancel
		m.mu.Unlock()
	}
	m.NotifyCron(meta.CronJobID)
	m.notifyModule(meta.Module, 1)
	go func() {
		defer release()
		log := &Log{file: f, max: m.cfg.Current().TaskLogMaxBytes, manager: m, rowID: id, cronID: meta.CronJobID}
		var result any
		var runErr error
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("runtime.backstage_mission_in_progress_panic", "taskId", id, "panic", r, "stack", string(debug.Stack()))
					log.Event(localize.New("task.mission_performance_is_irregular", r))
					runErr = localize.Error("error.the_performance_of_the_mission_is_abnormally", r)
				}
			}()
			result, runErr = fn(localize.WithSink(ctx, log.Event), log)
		}()
		var userCancelled bool
		if cancel != nil {
			m.mu.Lock()
			delete(m.taskCancels, id)
			userCancelled = ctx.Err() != nil && m.ctx.Err() == nil
			m.mu.Unlock()
			cancel()
		}
		if userCancelled {
			log.Event(localize.New("task.task_canceled"))
		}
		log.mu.Lock()
		closeErr := f.Close()
		if runErr == nil {
			runErr = log.err
		}
		if runErr == nil {
			runErr = closeErr
		}
		if sharedLog(row) {
			row.LogSize = &log.size
		}
		row.LogTruncated = log.truncated
		row.ExitCode = log.exitCode
		extras := append([]string{}, log.secrets...)
		log.mu.Unlock()
		row.Status = "success"
		if runErr != nil {
			row.Status = "failed"
			row.ErrorCode = response.System
			row.ErrorMsg = localize.Encode(localize.New("task.job_failed_check_the_task_log"))
		}

		if result != nil {
			b, e := json.Marshal(result)
			if e != nil {
				row.Status = "failed"
				row.ErrorCode = response.Internal
				row.ErrorMsg = localize.Encode(localize.New("task.task_result_encoding_failed"))
			} else {
				var batch struct {
					FailedCount int `json:"failedCount"`
				}
				json.Unmarshal(b, &batch)
				if batch.FailedCount > 0 {
					row.Status = "failed"
					row.ErrorCode = response.System
					row.ErrorMsg = localize.Encode(localize.New("task.batch_operation_failed"))
				}
				var value any
				dec := json.NewDecoder(strings.NewReader(string(b)))
				dec.UseNumber()
				if e := dec.Decode(&value); e != nil {
					row.Status = "failed"
					row.ErrorCode = response.Internal
					row.ErrorMsg = localize.Encode(localize.New("task.task_result_encoding_failed"))
				} else {
					resultSecrets := append(append([]string{}, m.secrets...), extras...)
					resultSecrets = append(resultSecrets, m.cfg.Current().Entry)
					// result仅承载业务元数据；完整凭据值脱敏，避免短密码破坏不透明ID。
					var clean func(any) any
					clean = func(v any) any {
						switch x := v.(type) {
						case string:
							for _, secret := range resultSecrets {
								if secret != "" && x == secret {
									return "[REDACTED]"
								}
							}
							return x
						case []any:
							for i := range x {
								x[i] = clean(x[i])
							}
						case map[string]any:
							for k, v := range x {
								x[k] = clean(v)
							}
						}
						return v
					}
					encoded, _ := json.Marshal(clean(value))
					s := string(encoded)
					row.Result = &s
				}
			}
		}
		if userCancelled || m.ctx.Err() != nil {
			row.Status = "interrupted"
			row.ErrorCode = response.System
			row.ErrorMsg = localize.Encode(localize.New("task.mission_s_interrupted_target_may_have_partially"))
			if userCancelled {
				row.ErrorMsg = localize.Encode(localize.New("task.mission_cancelled_target_may_have_partially_changed"))
			}
		}
		now := time.Now().UTC()
		row.FinishedAt = &now
		cronArchived := false
		if row.CronJobID != nil {
			cronArchived = m.archiveCronRun(row, meta.MaxHistory) == nil
		}
		e := m.db.Transaction(func(tx *gorm.DB) error {
			if row.CronJobID != nil {
				if e := tx.Model(&store.CronJob{}).Where("id = ?", *row.CronJobID).Update("last_status", row.Status).Error; e != nil {
					return e
				}
				if cronArchived {
					if delErr := tx.Delete(&store.Task{}, "id = ?", row.ID).Error; delErr != nil {
						return delErr
					}
				} else if e := tx.Save(&row).Error; e != nil {
					return e
				}
			} else if e := tx.Save(&row).Error; e != nil {
				return e
			}
			if skipAutoCronAudit {
				return nil
			}
			return store.QueueTaskAudit(tx, audit("completed", row.Status == "success"))
		})
		if e == nil && row.CronJobID == nil {
			m.pruneNonCronTasks()
		}
		if e != nil {
			slog.Error("runtime.end_of_task_saving_failed", "taskId", id)
		} else {
			if err := store.FlushTaskAudits(m.db); err != nil {
				slog.Error("runtime.failed_to_publish_task_audit", "taskId", id, "error", err)
			}
			m.mu.Lock()
			hook := m.completed
			m.mu.Unlock()
			if hook != nil {
				hook(row)
			}
		}
		m.notify("task:" + id)
		m.notify("status:" + id)
		m.NotifyCron(meta.CronJobID)
		m.notifyModule(meta.Module, -1)
	}()
	return id, nil
}
func (m *Manager) Close() { m.mu.Lock(); m.closed = true; m.mu.Unlock(); m.cancel(); m.wg.Wait() }
func (m *Manager) ReadLogs(row store.Task, offset, limit int) ([]string, int, error) {
	return m.readLogs(row, offset, limit, localize.Chinese)
}

func (m *Manager) readLogs(row store.Task, offset, limit int, locale localize.Locale) ([]string, int, error) {
	f, source, e := logSection(row)
	if e != nil {
		return nil, 0, e
	}
	defer f.Close()
	r := bufio.NewReader(source)
	logs := []string{}
	line := 0
	for {
		b, e := r.ReadString('\n')
		if len(b) > 0 && strings.HasSuffix(b, "\n") {
			if line >= offset && len(logs) < limit {
				logs = append(logs, locale.Record(strings.TrimSuffix(b, "\n")))
			}
			line++
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, 0, e
		}
		if len(logs) == limit {
			break
		}
	}
	return logs, line, nil
}
func (m *Manager) Routes(g *gin.RouterGroup, service *auth.Service) {
	g.GET("/api/tasks", func(c *gin.Context) {
		messageBox := c.Query("scope") == "message-box"
		defaultSize := 20
		if messageBox && c.Query("status") == "finished" {
			defaultSize = 10
		}
		page, size, ok := response.Page(c, 100, defaultSize)
		if !ok {
			return
		}
		query := m.db.WithContext(c.Request.Context()).Model(&store.Task{})
		session := auth.Current(c)
		if !session.IsAdminSession() {
			query = query.Where(m.accessibleTaskOrigins(session))
		}
		if messageBox {
			query = query.Where("((module = ? AND action <> ?) OR (module = ? AND action IN ?))",
				"software", "rsync-send", "website", []string{TomcatStart, TomcatRestart})
		}
		for _, field := range []struct{ param, column string }{{"module", "module"}, {"status", "status"}, {"resourceId", "resource_id"}} {
			if s := c.Query(field.param); s != "" {
				if field.param == "status" && s == "finished" {
					query = query.Where("status <> ?", "running")
				} else {
					query = query.Where(field.column+" = ?", s)
				}
			}
		}
		var total int64
		var rows []store.Task
		if e := query.Count(&total).Error; e != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		if e := query.Omit("result").Order("started_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; e != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		items := make([]map[string]any, 0, len(rows))
		locale := localize.FromRequest(c.Request)
		for _, row := range rows {
			v := Summary(row, locale)
			items = append(items, v)
		}
		response.OK(c, gin.H{"list": items, "total": total})
	})
	g.GET("/api/tasks/:taskId", func(c *gin.Context) { m.Detail(c, "") })
	g.GET("/api/tasks/:taskId/stream", func(c *gin.Context) { m.stream(c, service) })
	g.GET("/api/tasks/changes", func(c *gin.Context) {
		module := c.Query("module")
		if !slices.Contains(changeModules[:], module) {
			response.FailEvent(c, response.Invalid, "api.invalid_task_module")
			return
		}
		if !auth.RequireModule(c, module) || (module == "docker" && !auth.RequireAdminSession(c)) {
			return
		}
		changes, close := m.subscribe("module:" + module)
		defer close()
		eventstream.ServeModule(c, service, module, m.Done(), changes, func(s eventstream.Stream) bool {
			return s.Send("changed", "", nil)
		})
	})
	g.GET("/api/tasks/changes/revisions", func(c *gin.Context) {
		session := auth.Current(c)
		states := make(map[string]moduleTaskState, len(changeModules))
		m.eventMu.Lock()
		for module, state := range m.moduleStates {
			if session.CanAccessModule(module) && (module != "docker" || session.IsAdminSession()) {
				states[module] = state
			}
		}
		m.eventMu.Unlock()
		c.Header("Cache-Control", "no-store")
		if c.Query("includeRunning") == "1" {
			response.OK(c, states)
			return
		}
		revisions := make(map[string]string, len(states))
		for module, state := range states {
			revisions[module] = state.Revision
		}
		response.OK(c, revisions)
	})
	g.POST("/api/tasks/:taskId/cancel", func(c *gin.Context) {
		row, ok := m.taskForRequest(c)
		if !ok {
			return
		}
		c.Set("panel.auditResource", row.ResourceID)
	}, service.AuditTask(), func(c *gin.Context) {
		m.mu.Lock()
		cancel := m.taskCancels[c.Param("taskId")]
		if cancel != nil {
			cancel()
		}
		m.mu.Unlock()
		if cancel == nil {
			response.FailEvent(c, response.Conflict, "api.mandate_terminated_or_cancelled_without_support")
			return
		}
		response.OK(c, gin.H{"cancelled": true})
	})
}

// 旧版从备份管理提交的网站备份仍保留原来的展示分类。
func taskOrigin(row store.Task) string {
	if row.Module == "website" && row.Action == "backup" {
		return "backup"
	}
	if strings.HasPrefix(row.Module, "plugin:") {
		return "plugins"
	}
	return row.Module
}

func (m *Manager) accessibleTaskOrigins(session auth.Session) *gorm.DB {
	allowed := m.db.Where("1 = 0")
	var modules []string
	for _, module := range []string{"software", "apps", "toolbox", "tools", "site-monitor", "sitemonitor", "database", "cron", "docker", "certificate", "alerts", "plugins", "backup"} {
		if session.CanAccessModule(module) && (session.IsAdminSession() || module != "docker" && module != "cron") {
			modules = append(modules, module)
		}
	}
	if len(modules) > 0 {
		allowed = allowed.Or("module IN ?", modules)
	}
	if session.CanUseFileManager() {
		allowed = allowed.Or("module = ?", "file")
	}
	if !session.IsAdminSession() && session.CanAccessModule("cron") {
		allowed = allowed.Or("(module = ? AND COALESCE(action, '') NOT IN ?)", "cron", auth.AdminCronTypes())
	}
	if session.CanAccessModule("backup") {
		allowed = allowed.Or("(module = ? AND action = ?)", "website", "backup")
	}
	if session.CanAccessModule("website") {
		allowed = allowed.Or("(module = ? AND COALESCE(action, '') <> ?)", "website", "backup")
	}
	if session.CanAccessModule("plugins") {
		allowed = allowed.Or("module LIKE ?", "plugin:%")
	}
	return allowed
}

func (m *Manager) taskForRequest(c *gin.Context) (store.Task, bool) {
	var row store.Task
	taskID := c.Param("taskId")
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", taskID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if archived, ok := m.findArchivedTaskByID(taskID); ok {
				row = archived
			} else {
				response.FailEvent(c, response.NotFound, "api.task_not_found")
				return row, false
			}
		} else {
			response.Fail(c, response.Internal, "")
			return row, false
		}
	}
	if row.Module == "file" && !auth.RequireFileSession(c) {
		return row, false
	}
	if (row.Module == "docker" || row.Module == "cron" && auth.CronRequiresAdmin(row.Action)) && !auth.RequireAdminSession(c) {
		return row, false
	}
	if !auth.RequireModule(c, taskOrigin(row)) {
		return row, false
	}
	return row, true
}

// Detail 供模块别名复用同一份任务及日志，不复制任务记录。
func (m *Manager) Detail(c *gin.Context, module string) {
	offset, limit := 0, 200
	for _, p := range []struct {
		key      string
		dst      *int
		min, max int
	}{{"offset", &offset, 0, int(^uint(0) >> 1)}, {"limit", &limit, 1, 1000}} {
		if s, ok := c.GetQuery(p.key); ok {
			v, e := strconv.Atoi(s)
			if e != nil || v < p.min || v > p.max {
				response.FailEvent(c, response.Invalid, "api.invalid_log_tab_parameter")
				return
			}
			*p.dst = v
		}
	}
	row, ok := m.taskForRequest(c)
	if !ok {
		return
	}
	if module != "" && row.Module != module {
		response.FailEvent(c, response.NotFound, "api.task_not_found")
		return
	}
	locale := localize.FromRequest(c.Request)
	logs, next, e := m.readLogs(row, offset, limit, locale)
	if e != nil {
		response.FailEvent(c, response.System, "api.could_not_read_task_logs")
		return
	}
	v := view(row, locale)
	if module == "software" {
		v["softwareId"] = row.ResourceID
	}
	v["logs"] = logs
	v["nextOffset"] = next
	response.OK(c, v)
}

func view(r store.Task, locale localize.Locale) map[string]any {
	v := Summary(r, locale)
	var result json.RawMessage
	if r.Result != nil {
		raw := json.RawMessage(*r.Result)
		if json.Valid(raw) {
			result = raw
		}
	}
	v["result"] = result
	if len(result) > 0 {
		var fields map[string]any
		decoder := json.NewDecoder(strings.NewReader(string(result)))
		decoder.UseNumber()
		if err := decoder.Decode(&fields); err == nil {
			for _, key := range []string{"message", "msg", "notice", "warning", "reason"} {
				if message, ok := fields[key].(string); ok {
					fields[key] = locale.Record(message)
				}
			}
			if items, ok := fields["results"].([]any); ok {
				for _, entry := range items {
					if item, ok := entry.(map[string]any); ok {
						if message, ok := item["msg"].(string); ok {
							item["msg"] = locale.Record(message)
						}
					}
				}
			}
			v["result"] = fields
		}
	}
	return v
}

// Acquire 用于同步资源变更，与 Submit 的 LockKey 共用同一把锁。
func (m *Manager) Acquire(key string) (func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.ctx.Err() != nil {
		return nil, localize.Error("error.task_manager_closed")
	}
	if m.locks[key] {
		return nil, ErrBusy
	}
	m.locks[key] = true
	return func() { m.mu.Lock(); delete(m.locks, key); m.mu.Unlock() }, nil
}

func supportsCancellation(module, action string) bool {
	if module == "software" {
		switch action {
		case "install", "scan", "signatures", "rsync-send":
			return true
		}
	}
	return module == "docker" && strings.HasPrefix(action, "compose-")
}

// Summary 与全局任务列表使用相同字段，不包含日志和结果。
func Summary(r store.Task, locale localize.Locale) map[string]any {
	var durationMs *int64
	if r.FinishedAt != nil {
		value := max(0, r.FinishedAt.Sub(r.StartedAt).Milliseconds())
		durationMs = &value
	}
	return map[string]any{"durationMs": durationMs, "taskId": r.ID, "module": r.Module, "action": r.Action, "target": locale.Record(r.Target), "resourceId": r.ResourceID, "cronJobId": r.CronJobID, "status": r.Status, "exitCode": r.ExitCode, "startedAt": r.StartedAt, "finishedAt": r.FinishedAt, "errorCode": r.ErrorCode, "errorMsg": locale.Record(r.ErrorMsg), "logTruncated": r.LogTruncated,
		"cancellable": r.Status == "running" && supportsCancellation(r.Module, r.Action)}
}

// ID 返回当前任务ID，供备份文件关联原始任务。
func (l *Log) ID() string { return l.rowID }
