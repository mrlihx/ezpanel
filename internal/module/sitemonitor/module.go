package sitemonitor

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Module struct {
	auth     *auth.Service
	db       *gorm.DB
	monDB    *gorm.DB
	readDB   *gorm.DB
	cfg      config.Config
	syncWAF  func(ctx context.Context, forceReload bool) error
	realtime *realtimeStore
}

func New(db *gorm.DB, cfg config.Config, syncWAF func(ctx context.Context, forceReload bool) error) (*Module, error) {
	if err := db.AutoMigrate(&siteMonitorConfigRow{}, &siteMonitorSiteRow{}, &siteMonitorSpiderRow{}, &siteMonitorCustomURIRow{}); err != nil {
		return nil, err
	}
	monPath := filepath.Join(cfg.DataDir(), "sitemonitor.db")
	monDB, err := openMonitorDB(monPath)
	if err != nil {
		return nil, err
	}
	readDB, err := openMonitorReadDB(monPath)
	if err != nil {
		if sqlDB, dbErr := monDB.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
		return nil, err
	}
	return &Module{
		db:       db,
		monDB:    monDB,
		readDB:   readDB,
		cfg:      cfg,
		syncWAF:  syncWAF,
		realtime: newRealtimeStore(),
	}, nil
}

func (m *Module) queryDB() *gorm.DB {
	if m.readDB != nil {
		return m.readDB
	}
	return m.monDB
}

func (m *Module) SetAuth(service *auth.Service) { m.auth = service }

func (m *Module) Close() {
	if m.readDB != nil {
		if sqlDB, err := m.readDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	if m.monDB != nil {
		if sqlDB, err := m.monDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
}

func (m *Module) Name() string { return "site-monitor" }

func (m *Module) monitorLogPath() string {
	return filepath.Join(filepath.Dir(m.cfg.Layout().WAFEventLog()), "site_monitor.jsonl")
}

func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/site-monitor")
	r.GET("/ws/realtime", m.wsRealtime)
	r.GET("/site-options", m.listSiteOptions)
	r.GET("/overview", m.overview)
	r.GET("/summary-all", m.summaryAll)
	r.GET("/sites", m.listSites)
	r.PUT("/sites/:id", m.updateSite)
	r.POST("/repair", m.repairCollection)
	r.GET("/region", m.regionStats)
	r.GET("/visitors", m.listVisitors)
	r.GET("/spiders/overview", m.spiderOverview)
	r.GET("/spiders/logs", m.spiderLogs)
	r.GET("/spiders/urls", m.spiderURLs)
	r.GET("/spiders/config", m.listSpiderConfig)
	r.POST("/spiders/config", m.createSpiderConfig)
	r.PUT("/spiders/config/:id", m.updateSpiderConfig)
	r.DELETE("/spiders/config/:id", m.deleteSpiderConfig)
	r.GET("/clients", m.clientStats)
	r.GET("/uri-source", m.uriSourceStats)
	r.GET("/uri-source/custom", m.listCustomURIs)
	r.POST("/uri-source/custom", m.createCustomURI)
	r.PUT("/uri-source/custom/:id", m.updateCustomURI)
	r.DELETE("/uri-source/custom/:id", m.deleteCustomURI)
	r.GET("/status-codes", m.statusCodeStats)
	r.GET("/logs/error", m.errorLogs)
	r.GET("/logs/access", m.accessLogs)
	r.GET("/logs/slow", m.slowLogs)
	r.DELETE("/logs/:kind", m.clearLogs)
	r.GET("/settings", m.getSettings)
	r.PUT("/settings", m.saveSettings)

	v2 := g.Group("/api/v2/site-monitor")
	v2.GET("/sites", m.listSites)
	v2.GET("/visitors", m.listVisitors)
	v2.GET("/spiders/logs", m.spiderLogs)
	v2.GET("/spiders/urls", m.spiderURLs)
	v2.GET("/logs/error", m.errorLogs)
	v2.GET("/logs/access", m.accessLogs)
	v2.GET("/logs/slow", m.slowLogs)
}

func (m *Module) loadSettings(ctx context.Context) (GlobalSettings, error) {
	cfg := DefaultGlobalSettings()
	var row siteMonitorConfigRow
	err := m.db.WithContext(ctx).First(&row, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if row.Data != "" && row.Data != "{}" {
		_ = json.Unmarshal([]byte(row.Data), &cfg)
	}
	if cfg.ExcludeRules.ExcludeURIs == nil {
		cfg.ExcludeRules.ExcludeURIs = []string{}
	}
	if cfg.ExcludeRules.ExcludeMethods == nil {
		cfg.ExcludeRules.ExcludeMethods = []string{}
	}
	if cfg.ExcludeRules.ExcludeStatusCodes == nil {
		cfg.ExcludeRules.ExcludeStatusCodes = []int{}
	}
	if cfg.ExcludeRules.ExcludeExtensions == nil {
		cfg.ExcludeRules.ExcludeExtensions = []string{}
	}
	if cfg.ExcludeRules.ExcludeUAs == nil {
		cfg.ExcludeRules.ExcludeUAs = []string{}
	}
	if cfg.ExcludeRules.ExcludeHosts == nil {
		cfg.ExcludeRules.ExcludeHosts = []string{}
	}
	if cfg.ExcludeRules.ExcludeIPs == nil {
		cfg.ExcludeRules.ExcludeIPs = []string{}
	}
	return cfg, nil
}

func (m *Module) saveSettingsToDB(ctx context.Context, cfg GlobalSettings) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return m.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&siteMonitorConfigRow{
		ID:        1,
		Data:      string(raw),
		UpdatedAt: time.Now().Unix(),
	}).Error
}

func (m *Module) loadSiteConfigMap(ctx context.Context) map[string]SiteMonitorConfig {
	var rows []siteMonitorSiteRow
	_ = m.db.WithContext(ctx).Find(&rows).Error
	res := make(map[string]SiteMonitorConfig, len(rows))
	for _, r := range rows {
		res[r.SiteID] = SiteMonitorConfig{
			SiteID:          r.SiteID,
			Enabled:         r.Enabled,
			SlowThresholdMs: r.SlowThresholdMs,
		}
	}
	return res
}

func (m *Module) loadHostToSiteMap(ctx context.Context) map[string]string {
	var sites []store.Website
	_ = m.db.WithContext(ctx).Find(&sites).Error
	res := make(map[string]string)
	for _, s := range sites {
		for _, d := range strings.Fields(strings.ReplaceAll(s.Domains, ",", " ")) {
			d = strings.ToLower(strings.TrimSpace(d))
			if d != "" {
				res[d] = s.ID
			}
		}
	}
	return res
}

func (m *Module) loadSpiderRules(ctx context.Context) []SpiderRule {
	var rows []siteMonitorSpiderRow
	_ = m.db.WithContext(ctx).Find(&rows).Error
	res := make([]SpiderRule, 0, len(rows))
	for _, r := range rows {
		res = append(res, SpiderRule{
			ID:      r.ID,
			Name:    r.Name,
			Pattern: r.Pattern,
			Enabled: r.Enabled,
		})
	}
	return res
}
