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
		response.FailEvent(c, response.System, "api.reading_site_protection_cdn_settings_failed")
		return
	}
	p.CDNEnabled, p.UpdatedAt = in.Enabled, time.Now().UTC()
	c.Set("panel.auditAction", "audit.change_waf_site_cdn")
	if err := m.db.WithContext(ctx).Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns([]string{"cdn_enabled", "updated_at"})}).Create(&p).Error; err != nil {
		response.FailEvent(c, response.System, "api.saving_site_protection_cdn_settings_failed")
		return
	}
	m.syncSiteCDN(c)
}
