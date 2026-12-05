package file

import (
	"strconv"
	"strings"

	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
)

func setAudit(c *gin.Context, action, code string, args ...any) {
	c.Set("panel.auditAction", action)
	c.Set("panel.auditEvent", localize.New(code, args...))
}

func summarizePaths(paths []string) any {
	const limit = 3
	if len(paths) <= limit {
		return strings.Join(paths, ", ")
	}
	return localize.New("audit.file.path_summary", strings.Join(paths[:limit], ", "), len(paths))
}

func (m *Module) listOpLogs(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	if c.Query("page_size") == "" {
		if rawSize := strings.TrimSpace(c.Query("size")); rawSize != "" {
			n, err := strconv.Atoi(rawSize)
			if err != nil || n < 1 || n > 100 {
				response.FailEvent(c, response.Invalid, "api.page_break_parameter_invalid")
				return
			}
			size = n
		}
	}
	if m.db == nil {
		response.OK(c, gin.H{"list": []store.OpLog{}, "total": 0})
		return
	}
	rows, total, err := store.QueryOpLogs(m.db, store.OpLogFilter{
		Module:  "file",
		Keyword: strings.TrimSpace(c.Query("keyword")),
		Page:    page,
		Size:    size,
	})
	locale := localize.FromRequest(c.Request)
	var warning string
	if err != nil {
		warning = locale.Render(localize.New("api.audit_log_unavailable"))
	}
	for i := range rows {
		rows[i].Location = geoip.LocationFor(rows[i].IP, locale)
		rows[i].Target = locale.AuditTarget(rows[i].Target)
		rows[i].ErrorMsg = locale.Record(rows[i].ErrorMsg)
	}
	response.OK(c, gin.H{"list": rows, "total": total, "warning": warning})
}
