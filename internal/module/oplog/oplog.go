package oplog

import (
	"encoding/csv"
	"errors"
	"ezpanel/internal/config"
	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/logview"
	"ezpanel/internal/pkgmgr"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	db       *gorm.DB
	auth     *auth.Service
	cfg      config.Config
	packages *pkgmgr.Manager
	runtime  *logview.Runtime
}

func New(db *gorm.DB, a *auth.Service, cfg config.Config, packages *pkgmgr.Manager, runtime *logview.Runtime) *Module {
	return &Module{db: db, auth: a, cfg: cfg, packages: packages, runtime: runtime}
}
func (m *Module) Name() string { return "oplog" }
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/oplogs")
	r.GET("", m.list)
	r.GET("/export", m.export)
	r.GET("/stats", m.stats)
	r.GET("/:id", m.detail)
	m.logRoutes(g)
	r.POST("/clear", m.clear)
}
func (m *Module) list(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	f, ok := m.filter(c)
	if !ok {
		return
	}
	f.Page = page
	f.Size = size
	rows, total, err := store.QueryOpLogs(m.db, f)
	locale := localize.FromRequest(c.Request)
	var warning string
	if err != nil {
		warning = locale.Render(localize.New("api.audit_log_unavailable"))
	}
	for i := range rows {
		rows[i].Location = geoip.LocationFor(rows[i].IP, locale)
		rows[i].ActionLabel = locale.Label(rows[i].Action, "")
		rows[i].ErrorMsg = locale.Record(rows[i].ErrorMsg)
		rows[i].Target = locale.AuditTarget(rows[i].Target)
	}
	response.OK(c, gin.H{"list": rows, "total": total, "warning": warning})
}
func (m *Module) detail(c *gin.Context) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 64)
	if e != nil || id == 0 {
		response.FailEvent(c, response.Invalid, "api.log_id_invalid")
		return
	}
	r, e := store.GetOpLog(m.db, id)
	if e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.log_does_not_exist")
		} else {
			response.FailEvent(c, response.System, "api.audit_log_unavailable")
		}
		return
	}
	locale := localize.FromRequest(c.Request)
	r.Location = geoip.LocationFor(r.IP, locale)
	r.ActionLabel = locale.Label(r.Action, "")
	r.ErrorMsg = locale.Record(r.ErrorMsg)
	r.Target = locale.AuditTarget(r.Target)
	response.OK(c, r)
}
func (m *Module) clear(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var p struct {
		BeforeDays *int `json:"beforeDays"`
	}
	if !response.Bind(c, &p) {
		return
	}
	if p.BeforeDays == nil || *p.BeforeDays < 0 || *p.BeforeDays > 36500 {
		response.FailEvent(c, response.Invalid, "api.before_days_must_be_0_to_36500")
		return
	}
	f, ok := m.filter(c)
	if !ok {
		return
	}
	var before *time.Time
	if *p.BeforeDays > 0 {
		cutoff := time.Now().UTC().AddDate(0, 0, -*p.BeforeDays)
		before = &cutoff
	}
	deleted, e := store.ClearOpLogs(m.db, f, before)
	if e != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	user := auth.Current(c).User.Username
	_ = m.db.Create(&store.OpLog{Username: &user, IP: m.auth.ClientIP(c), Module: "oplog", Action: "clear", Target: localize.Encode(localize.New("audit.kept_days_and_removed_records", *p.BeforeDays, deleted)), Phase: "completed", Success: true, CreatedAt: time.Now().UTC()}).Error
	c.Set("panel.auditRecorded", true)
	response.OK(c, gin.H{"deletedCount": deleted})
}

func (m *Module) filter(c *gin.Context) (store.OpLogFilter, bool) {
	f := store.OpLogFilter{
		Module:  c.Query("module"),
		Keyword: c.Query("keyword"),
	}
	if value, exists := c.GetQuery("success"); exists {
		if value != "true" && value != "false" {
			response.FailEvent(c, response.Invalid, "api.success_shall_be_true_or_false")
			return f, false
		}
		b := value == "true"
		f.Success = &b
	}
	var start, end time.Time
	for _, field := range []struct {
		name string
		dst  *time.Time
	}{{"startTime", &start}, {"endTime", &end}} {
		if raw := c.Query(field.name); raw != "" {
			parsed, e := time.Parse(time.RFC3339, raw)
			if e != nil {
				response.FailEvent(c, response.Invalid, "api.the_time_must_be_rfc_3339")
				return f, false
			}
			*field.dst = parsed.UTC()
		}
	}
	if !start.IsZero() && !end.IsZero() && start.After(end) {
		response.FailEvent(c, response.Invalid, "api.the_beginning_must_not_be_later_than")
		return f, false
	}
	f.Start = start
	f.End = end

	switch c.Query("kind") {
	case "login", "operation", "":
		f.Kind = c.Query("kind")
	default:
		response.FailEvent(c, response.Invalid, "api.invalid_log_type")
		return f, false
	}
	if resource := c.Query("resourceId"); resource != "" {
		f.ResourceID = resource
		var taskIDs []string
		_ = m.db.Model(&store.Task{}).Where("module = ? AND resource_id = ?", "website", resource).Pluck("id", &taskIDs).Error
		if len(taskIDs) > 0 {
			f.ResourceTaskIDs = make(map[string]bool, len(taskIDs))
			for _, id := range taskIDs {
				f.ResourceTaskIDs[id] = true
			}
		}
	}
	return f, true
}
func (m *Module) stats(c *gin.Context) {
	f, ok := m.filter(c)
	if !ok {
		return
	}
	stats, err := store.OpLogIPStats(m.db, f)
	if err != nil {
		response.FailEvent(c, response.System, "api.audit_log_unavailable")
		return
	}
	response.OK(c, stats)
}
func (m *Module) export(c *gin.Context) {
	f, ok := m.filter(c)
	if !ok {
		return
	}
	rows, err := store.ExportOpLogs(m.db, f)
	if err != nil {
		response.FailEvent(c, response.System, "api.audit_log_unavailable")
		return
	}
	c.Header("Content-Disposition", `attachment; filename="panel-logs.csv"`)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Status(http.StatusOK)
	_, _ = c.Writer.Write([]byte("\xef\xbb\xbf"))
	writer := csv.NewWriter(c.Writer)
	locale := localize.FromRequest(c.Request)
	headings := []string{"audit.csv.user", "audit.csv.ip", "audit.csv.type", "audit.csv.action", "audit.csv.details", "audit.csv.user_agent", "audit.csv.status", "audit.csv.time"}
	for i, code := range headings {
		headings[i] = locale.Render(localize.New(code))
	}
	_ = writer.Write(headings)
	for r := range rows {
		if c.Request.Context().Err() != nil {
			return
		}
		user := ""
		if r.Username != nil {
			user = *r.Username
		}
		status := "audit.failed"
		if r.Success {
			status = "audit.success"
		}
		if r.Phase == "submitted" {
			status = "audit.task_submitted"
		}
		cells := []string{user, r.IP, r.Module, locale.Label(r.Action, r.Action), locale.AuditTarget(r.Target), r.UserAgent, locale.Render(localize.New(status)), r.CreatedAt.Format(time.RFC3339)}
		for i, v := range cells {
			trimmed := strings.TrimSpace(v)
			if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
				cells[i] = "'" + v
			}
		}
		if err := writer.Write(cells); err != nil {
			c.Error(err)
			return
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		c.Error(err)
	}
}
