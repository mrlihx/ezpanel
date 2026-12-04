package waf

import (
	"errors"
	"strings"
	"time"

	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func unrestrictedProxy(peer string) bool {
	return strings.HasSuffix(peer, "/0") || peer == "0.0.0.0-255.255.255.255"
}

func (m *Module) saveProtectionCDN(c *gin.Context) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	ctx, id := c.Request.Context(), c.Param("id")
	var p SitePolicy
	if err := m.db.WithContext(ctx).First(&p, "site_id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		p = defaultSitePolicy(id, DefaultGlobalConfig())
	} else if err != nil {
		response.Fail(c, response.System, "读取站点防护 CDN 设置失败")
		return
	}
	p.CDNEnabled, p.UpdatedAt = in.Enabled, time.Now().UTC()
	c.Set("panel.auditAction", "修改站点防护 CDN 设置")
	if err := m.db.WithContext(ctx).Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns([]string{"cdn_enabled", "updated_at"})}).Create(&p).Error; err != nil {
		response.Fail(c, response.System, "保存站点防护 CDN 设置失败")
		return
	}
	m.syncSiteCDN(c)
}
