package waf

import (
	"context"
	"errors"
	"strings"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type siteCDN struct {
	SiteID         string   `json:"siteId,omitempty" gorm:"primaryKey"`
	Enabled        bool     `json:"enabled"`
	Header         string   `json:"header"`
	TrustedProxies []string `json:"trustedProxies" gorm:"serializer:json"`
}

type siteCDNOptions struct {
	Enabled bool   `json:"enabled"`
	Header  string `json:"header"`
}

func (siteCDN) TableName() string { return "website_cdn" }

func (cfg *siteCDN) validate() error {
	cfg.Header = strings.TrimSpace(cfg.Header)
	if (cfg.Enabled || cfg.Header != "") && (len(cfg.Header) > 64 || !validHeaderName.MatchString(cfg.Header)) {
		return errors.New("请选择或输入有效的来源请求头")
	}
	trusted, err := normalizeIPOrCIDRList(cfg.TrustedProxies, 256)
	if err != nil {
		return err
	}
	if cfg.Enabled {
		for _, peer := range trusted {
			if strings.HasSuffix(peer, "/0") || peer == "0.0.0.0-255.255.255.255" {
				return errors.New("可信回源网段不能包含全部 IP")
			}
		}
	}
	cfg.TrustedProxies = trusted
	return nil
}

func (m *Module) withCDNSite(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		c.Abort()
		return
	}
	var site store.Website
	if err := m.db.WithContext(c.Request.Context()).Select("id", "name").First(&site, "id = ?", c.Param("id")).Error; err != nil {
		c.Abort()
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "站点不存在")
		} else {
			response.Fail(c, response.System, "读取站点失败")
		}
		return
	}
	c.Set("panel.auditModule", "website")
	c.Set("panel.auditName", site.Name)
	c.Set("panel.auditResource", site.ID)
}

func (m *Module) getSiteCDN(c *gin.Context) {
	ctx, id := c.Request.Context(), c.Param("id")
	var cfg siteCDN
	err := m.db.WithContext(ctx).First(&cfg, "site_id = ?", id).Error
	if err == nil {
		response.OK(c, gin.H{"config": siteCDNOptions{Enabled: cfg.Enabled, Header: cfg.Header}, "inherited": false})
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		response.Fail(c, response.System, "读取站点 CDN 设置失败")
		return
	}
	response.OK(c, gin.H{"config": siteCDNOptions{}, "inherited": true})
}

func (m *Module) saveSiteCDN(c *gin.Context) {
	var options struct {
		Enabled bool    `json:"enabled"`
		Header  *string `json:"header"`
	}
	if !response.Bind(c, &options) {
		return
	}
	c.Set("panel.auditAction", "修改网站 CDN 设置")
	db, id := m.db.WithContext(c.Request.Context()), c.Param("id")
	if options.Header == nil {
		// 列表开关只修改启用状态，保留项目已经选好的请求头。
		q := db.Model(&siteCDN{}).Where("site_id = ?", id)
		if options.Enabled {
			q = q.Where("header <> ''")
		}
		result := q.Update("enabled", options.Enabled)
		if result.Error != nil {
			response.Fail(c, response.System, "保存站点 CDN 设置失败")
			return
		}
		if result.RowsAffected == 0 && options.Enabled {
			response.Fail(c, response.Invalid, "请先设置 CDN 来源请求头")
			return
		}
	} else {
		cfg := siteCDN{SiteID: id, Enabled: options.Enabled, Header: *options.Header, TrustedProxies: []string{}}
		if err := cfg.validate(); err != nil {
			response.Fail(c, response.Invalid, err.Error())
			return
		}
		if err := db.Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns([]string{"enabled", "header"})}).Create(&cfg).Error; err != nil {
			response.Fail(c, response.System, "保存站点 CDN 设置失败")
			return
		}
	}
	m.syncSiteCDN(c)
}

func (m *Module) resetSiteCDN(c *gin.Context) {
	c.Set("panel.auditAction", "恢复网站默认 CDN 设置")
	if err := m.db.WithContext(c.Request.Context()).Delete(&siteCDN{}, "site_id = ?", c.Param("id")).Error; err != nil {
		response.Fail(c, response.System, "恢复默认 CDN 设置失败")
		return
	}
	m.syncSiteCDN(c)
}

func (m *Module) syncSiteCDN(c *gin.Context) {
	if err := m.SyncEngine(c.Request.Context(), false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.Fail(c, response.System, "已保存设置，但同步 OpenResty 失败："+err.Error())
		return
	}
	response.OK(c, nil)
}

func (m *Module) siteCDNConfigs(ctx context.Context) (map[string]siteCDN, error) {
	var rows []siteCDN
	if err := m.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	configs := make(map[string]siteCDN, len(rows))
	for _, row := range rows {
		configs[row.SiteID] = row
	}
	return configs, nil
}
