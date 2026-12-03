package waf

import (
	"encoding/json"
	"errors"
	"slices"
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

func protectionCDN(p SitePolicy) RealIPConfig {
	var cfg RealIPConfig
	if p.CDNConfigJSON != "" {
		_ = json.Unmarshal([]byte(p.CDNConfigJSON), &cfg)
	} else if p.ConfigJSON != "" {
		var legacy struct{ RealIP RealIPConfig }
		if json.Unmarshal([]byte(p.ConfigJSON), &legacy) == nil {
			cfg = legacy.RealIP
		}
	}
	if len(cfg.Headers) == 0 {
		cfg.Headers = DefaultGlobalConfig().RealIP.Headers
	}
	cfg.Enabled = p.CDNEnabled
	cfg.TrustAllProxies = false
	cfg.TrustedProxies = nonNilSlice(slices.DeleteFunc(cfg.TrustedProxies, unrestrictedProxy))
	return cfg
}

func (m *Module) saveProtectionCDN(c *gin.Context) {
	var in struct {
		Enabled        bool     `json:"enabled"`
		Headers        []string `json:"headers"`
		TrustedProxies []string `json:"trustedProxies"`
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
	columns := []string{"cdn_enabled", "updated_at"}
	if p.CDNConfigJSON == "" || in.Headers != nil || in.TrustedProxies != nil {
		cfg := protectionCDN(p)
		if in.Headers != nil {
			cfg.Headers = in.Headers
		}
		if in.TrustedProxies != nil {
			cfg.TrustedProxies = in.TrustedProxies
		}
		if err := normalizeRealIP(&cfg); err != nil {
			response.Fail(c, response.Invalid, err.Error())
			return
		}
		if slices.ContainsFunc(cfg.TrustedProxies, unrestrictedProxy) {
			response.Fail(c, response.Invalid, "可信回源网段不能包含全部 IP")
			return
		}
		raw, _ := json.Marshal(cfg)
		p.CDNConfigJSON = string(raw)
		columns = append(columns, "cdn_config_json")
	}
	p.CDNEnabled, p.UpdatedAt = in.Enabled, time.Now().UTC()
	c.Set("panel.auditAction", "修改站点防护 CDN 设置")
	if err := m.db.WithContext(ctx).Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns(columns)}).Create(&p).Error; err != nil {
		response.Fail(c, response.System, "保存站点防护 CDN 设置失败")
		return
	}
	m.syncSiteCDN(c)
}
