package file

import (
	"ezpanel/internal/geoip"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func setAudit(c *gin.Context, action, detail string) {
	if action != "" {
		c.Set("panel.auditAction", action)
	}
	if detail != "" {
		c.Set("panel.auditDetail", detail)
	}
}

func summarizePaths(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	const limit = 3
	if len(paths) <= limit {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s 等 %d 项", strings.Join(paths[:limit], ", "), len(paths))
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
				response.Fail(c, response.Invalid, "分页参数无效")
				return
			}
			size = n
		}
	}
	if m.db == nil {
		response.OK(c, gin.H{"list": []store.OpLog{}, "total": 0})
		return
	}
	rows, total := store.QueryOpLogs(m.db, store.OpLogFilter{
		Module:  "file",
		Keyword: strings.TrimSpace(c.Query("keyword")),
		Page:    page,
		Size:    size,
	})
	for i := range rows {
		rows[i].Location = geoip.Location(rows[i].IP)
	}
	response.OK(c, gin.H{"list": rows, "total": total})
}
