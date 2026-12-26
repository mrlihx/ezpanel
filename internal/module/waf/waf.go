package waf

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/security"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AlertSender interface {
	SendSystemNotice(ctx context.Context, ruleID string, channelIDs []string, title, message string) error
}

type Module struct {
	db              *gorm.DB
	wafDB           *gorm.DB
	cfg             config.Config
	packages        *pkgmgr.Manager
	firewall        *security.Module
	alertSender     AlertSender
	syncMu          sync.Mutex
	configMu        sync.Mutex
	geoRevision     uint64
	geoIndexVersion string
	alertMu         sync.Mutex
	lastAlertAt     map[string]int64
	challengeSecret string
}

func (m *Module) SetAlertSender(sender AlertSender) {
	m.alertSender = sender
}

func New(db *gorm.DB, cfg config.Config, packages *pkgmgr.Manager, firewall *security.Module) (*Module, error) {
	if db != nil {
		if err := migrateInheritedCDN(db); err != nil {
			return nil, err
		}
	}
	wafDB, err := openWAFDB(filepath.Join(cfg.DataDir(), "waf.db"))
	if err != nil {
		return nil, err
	}
	return &Module{
		db:              db,
		wafDB:           wafDB,
		cfg:             cfg,
		packages:        packages,
		firewall:        firewall,
		challengeSecret: randomHex(16),
	}, nil
}

func (m *Module) Close() {
	if m.wafDB != nil {
		if sqlDB, err := m.wafDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
}

func (m *Module) Name() string { return "waf" }

func (m *Module) Routes(g *gin.RouterGroup) {
	cdn := g.Group("/api/websites/:id/logs/cdn", m.withCDNSite)
	cdn.GET("", m.getSiteCDN)
	cdn.PUT("", m.saveSiteCDN)
	cdn.DELETE("", m.resetSiteCDN)
	r := g.Group("/api/waf")
	r.GET("/overview", m.overview)
	r.GET("/config", m.getConfig)
	r.PUT("/config", m.saveConfig)
	r.GET("/trusted-proxies", m.getCDNOrigins)
	r.PUT("/trusted-proxies", m.saveCDNOrigins)
	r.POST("/config/reset", m.resetConfig)
	r.GET("/config/export", m.exportConfig)
	r.POST("/config/import", m.importConfig)
	r.POST("/simulate", m.simulateAttack)
	r.POST("/digest/test", m.testDigest)
	r.POST("/geoip/sync", m.syncGeoIP)
	r.GET("/alert-channels", m.listAlertChannels)
	r.GET("/lists/:kind", m.getList)
	r.PUT("/lists/:kind", m.saveList)
	r.POST("/lists/:kind/import", m.importList)
	r.DELETE("/lists/:kind", m.clearList)
	r.DELETE("/lists/:kind/item", m.deleteListItem)
	r.POST("/engine/sync", m.syncEngineHandler)
	r.GET("/rules", m.listRules)
	r.PUT("/rules/builtin/:id", m.updateBuiltinRule)
	r.POST("/rules/custom", m.createCustomRule)
	r.PUT("/rules/custom/:id", m.updateCustomRule)
	r.DELETE("/rules/custom/:id", m.deleteCustomRule)
	r.GET("/sites", m.listSites)
	r.GET("/sites/options", m.listSiteOptions)
	r.GET("/sites/:id", m.getSitePolicy)
	r.PUT("/sites/:id", m.updateSitePolicy)
	r.PUT("/sites/:id/status", m.saveSiteProtectionStatus)
	r.GET("/sites/:id/config", m.getSiteConfig)
	r.PUT("/sites/:id/config", m.saveSiteConfig)
	protectionCDN := r.Group("/sites/:id/cdn", m.withCDNSite)
	protectionCDN.PUT("", m.saveProtectionCDN)
	r.GET("/bans", m.listBans)
	r.POST("/bans", m.createBan)
	r.DELETE("/bans/:id", m.deleteBan)
	r.POST("/bans/:id/firewall", m.syncBanToFirewall)
	r.GET("/events", m.listEvents)
	r.DELETE("/events", m.clearEvents)
	r.POST("/events/:id/allow", m.allowFromEvent)
	r.GET("/exemptions", m.listExemptions)
	r.DELETE("/exemptions/:id", m.deleteExemption)
}

func (m *Module) PluginStatus(ctx context.Context) (bool, error) {
	cfg, err := m.loadGlobalConfig(ctx)
	if err != nil || !cfg.Enabled {
		return false, err
	}
	engine := m.engineStatus(ctx)
	return engine.EngineMounted && engine.OpenRestyRunning, nil
}

func unmarshalGlobalConfig(raw string) (GlobalConfig, error) {
	cfg := DefaultGlobalConfig()
	if raw != "" && raw != "{}" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return cfg, err
		}
	}
	cfg.AllowIPs = nonNilSlice(cfg.AllowIPs)
	cfg.DenyIPs = nonNilSlice(cfg.DenyIPs)
	cfg.AllowUAs = nonNilSlice(cfg.AllowUAs)
	cfg.DenyUAs = nonNilSlice(cfg.DenyUAs)
	cfg.AllowPaths = nonNilSlice(cfg.AllowPaths)
	cfg.DenyPaths = nonNilSlice(cfg.DenyPaths)
	cfg.DisabledRuleGroups = nonNilSlice(cfg.DisabledRuleGroups)
	cfg.RealIP.Headers = nonNilSlice(cfg.RealIP.Headers)
	cfg.RealIP.TrustedProxies = nonNilSlice(cfg.RealIP.TrustedProxies)
	cfg.AttackAlert.ChannelIDs = nonNilSlice(cfg.AttackAlert.ChannelIDs)
	if cfg.AttackAlert.DigestFrequency == "" {
		cfg.AttackAlert.DigestFrequency = "daily"
	}
	cfg.AttackAlert.DigestChannelIDs = nonNilSlice(cfg.AttackAlert.DigestChannelIDs)
	cfg.StaticProtect.Extensions = nonNilSlice(cfg.StaticProtect.Extensions)
	cfg.StaticProtect.AllowedReferers = nonNilSlice(cfg.StaticProtect.AllowedReferers)
	if cfg.SingleURLCC.Rules == nil {
		cfg.SingleURLCC.Rules = []SingleURLCCRule{}
	}
	if cfg.URLEnhanced.Rules == nil {
		cfg.URLEnhanced.Rules = []URLEnhancedRule{}
	}
	cfg.URLEnhanced.Paths = nonNilSlice(cfg.URLEnhanced.Paths)
	cfg.ChallengeWhitelist.IPs = nonNilSlice(cfg.ChallengeWhitelist.IPs)
	cfg.ChallengeWhitelist.Paths = nonNilSlice(cfg.ChallengeWhitelist.Paths)
	cfg.NonBrowser.ExcludePaths = nonNilSlice(cfg.NonBrowser.ExcludePaths)
	cfg.HTTPFilter.AllowedMethods = nonNilSlice(cfg.HTTPFilter.AllowedMethods)
	cfg.GeoBlockForeign.ExcludePaths = nonNilSlice(cfg.GeoBlockForeign.ExcludePaths)
	cfg.GeoBlockDomestic.ExcludePaths = nonNilSlice(cfg.GeoBlockDomestic.ExcludePaths)
	cfg.URLTypeBlock.Extensions = nonNilSlice(cfg.URLTypeBlock.Extensions)
	cfg.URLTypeBlock.BlockedContentTypes = nonNilSlice(cfg.URLTypeBlock.BlockedContentTypes)
	cfg.APIProtect.Paths = nonNilSlice(cfg.APIProtect.Paths)
	cfg.SpiderPool.AllowedBots = nonNilSlice(cfg.SpiderPool.AllowedBots)
	cfg.SpiderPool.BlockedBots = nonNilSlice(cfg.SpiderPool.BlockedBots)
	cfg.VulnDefense.UploadBlockedExts = nonNilSlice(cfg.VulnDefense.UploadBlockedExts)
	cfg.VulnDefense.ScannerExtraUAs = nonNilSlice(cfg.VulnDefense.ScannerExtraUAs)
	if cfg.SensitiveReplace.Rules == nil {
		cfg.SensitiveReplace.Rules = []SensitiveReplaceRule{}
	}
	cfg.URLKeywords.Keywords = nonNilSlice(cfg.URLKeywords.Keywords)
	cfg.ForbiddenWords.Keywords = nonNilSlice(cfg.ForbiddenWords.Keywords)
	return cfg, nil
}

func (m *Module) loadGlobalConfig(ctx context.Context) (GlobalConfig, error) {
	var row wafConfigRow
	err := m.db.WithContext(ctx).First(&row, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return unmarshalGlobalConfig("")
	}
	if err != nil {
		return DefaultGlobalConfig(), err
	}
	return unmarshalGlobalConfig(row.Data)
}

func (m *Module) mergedBuiltinRules(ctx context.Context) ([]BuiltinRule, error) {
	rules := defaultBuiltinRules()
	var overrides []BuiltinOverride
	if err := m.db.WithContext(ctx).Find(&overrides).Error; err != nil {
		return nil, err
	}
	om := make(map[string]BuiltinOverride, len(overrides))
	for _, o := range overrides {
		om[o.RuleID] = o
	}
	for i := range rules {
		if o, ok := om[rules[i].ID]; ok {
			rules[i].Enabled = o.Enabled
			if o.Action == "block" || o.Action == "observe" {
				rules[i].Action = o.Action
			}
		}
	}
	return rules, nil
}

func (m *Module) overview(c *gin.Context) {
	ctx := c.Request.Context()
	span := c.DefaultQuery("range", "24h")
	hours := 24
	switch span {
	case "7d":
		hours = 24 * 7
	case "30d":
		hours = 24 * 30
	}
	now := time.Now()
	nowUnix := now.Unix()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	sevenDaysStart := nowUnix - 7*86400
	trendStart := ((nowUnix / 3600) - int64(hours-1)) * 3600

	var todayBlocked, todayObserved, weekBlocked, activeBans int64
	for _, q := range []struct {
		query *gorm.DB
		dest  *int64
	}{
		{m.wafDB.WithContext(ctx).Model(&Event{}).Where("occurred_at >= ? AND action != 'observe'", todayStart), &todayBlocked},
		{m.wafDB.WithContext(ctx).Model(&Event{}).Where("occurred_at >= ? AND action = 'observe'", todayStart), &todayObserved},
		{m.wafDB.WithContext(ctx).Model(&Event{}).Where("occurred_at >= ? AND action != 'observe'", sevenDaysStart), &weekBlocked},
		{m.wafDB.WithContext(ctx).Model(&Ban{}).Where("(status = '' OR status = 'active') AND (expires_at = 0 OR expires_at > ?)", nowUnix), &activeBans},
	} {
		if err := q.query.Count(q.dest).Error; err != nil {
			response.FailEvent(c, response.System, "api.failed_to_query_protection_statistics")
			return
		}
	}

	// 站点防护统计
	cfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_protection_configuration_failed")
		return
	}
	var websites []store.Website
	if err := m.db.WithContext(ctx).Select("id, name, enabled").Find(&websites).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_list_of_sites")
		return
	}
	var policies []SitePolicy
	if err := m.db.WithContext(ctx).Find(&policies).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_site_protection_strategy")
		return
	}
	pm := make(map[string]SitePolicy, len(policies))
	for _, p := range policies {
		pm[p.SiteID] = p
	}
	siteNames := make(map[string]string, len(websites))
	protectedSites := 0
	for _, w := range websites {
		siteNames[w.ID] = w.Name
		if !w.Enabled {
			continue
		}
		p, ok := pm[w.ID]
		if !ok {
			p = defaultSitePolicy(w.ID, cfg)
		}
		if p.protectionEnabled(cfg) {
			protectedSites++
		}
	}

	// 趋势曲线
	type trendPoint struct {
		TS       int64 `json:"ts"`
		Blocked  int64 `json:"blocked"`
		Observed int64 `json:"observed"`
	}
	var statRows []HourlyStat
	if err := m.wafDB.WithContext(ctx).Where("hour_ts >= ?", trendStart).Find(&statRows).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_query_trend_statistics")
		return
	}
	trendMap := map[int64]*trendPoint{}
	groupMap := map[string]int64{}
	siteHitMap := map[string]int64{}
	for _, s := range statRows {
		pt, ok := trendMap[s.HourTS]
		if !ok {
			pt = &trendPoint{TS: s.HourTS}
			trendMap[s.HourTS] = pt
		}
		pt.Blocked += s.BlockedCount
		pt.Observed += s.ObservedCount
		groupMap[s.RuleGroup] += s.BlockedCount + s.ObservedCount
		if s.SiteID != "" {
			siteHitMap[s.SiteID] += s.BlockedCount + s.ObservedCount
		}
	}
	trend := make([]trendPoint, 0, hours)
	for i := 0; i < hours; i++ {
		ts := trendStart + int64(i)*3600
		if pt, ok := trendMap[ts]; ok {
			trend = append(trend, *pt)
		} else {
			trend = append(trend, trendPoint{TS: ts})
		}
	}

	// 攻击类型分布
	type groupItem struct {
		Group string `json:"group"`
		Label string `json:"label"`
		Count int64  `json:"count"`
	}
	groups := make([]groupItem, 0, len(groupMap))
	locale := localize.FromRequest(c.Request)
	for g, cnt := range groupMap {
		if cnt > 0 {
			groups = append(groups, groupItem{Group: g, Label: locale.Label("waf.group."+g, g), Count: cnt})
		}
	}
	slices.SortFunc(groups, func(a, b groupItem) int {
		if a.Count == b.Count {
			return strings.Compare(a.Group, b.Group)
		}
		if b.Count > a.Count {
			return 1
		}
		return -1
	})

	// 受攻击站点 Top5
	type siteTop struct {
		SiteID string `json:"siteId"`
		Name   string `json:"name"`
		Count  int64  `json:"count"`
	}
	topSites := make([]siteTop, 0, len(siteHitMap))
	for sid, cnt := range siteHitMap {
		name := siteNames[sid]
		if name == "" {
			name = sid
		}
		topSites = append(topSites, siteTop{SiteID: sid, Name: name, Count: cnt})
	}
	slices.SortFunc(topSites, func(a, b siteTop) int {
		if b.Count > a.Count {
			return 1
		}
		if b.Count < a.Count {
			return -1
		}
		return strings.Compare(a.Name, b.Name)
	})
	if len(topSites) > 5 {
		topSites = topSites[:5]
	}

	// 高频攻击 IP Top10
	type ipTop struct {
		IP       string `json:"ip"`
		Location string `json:"location"`
		Count    int64  `json:"count"`
	}
	var topIPs []ipTop
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Select("client_ip AS ip, MAX(location) AS location, COUNT(*) AS count").
		Where("occurred_at >= ?", trendStart).
		Group("client_ip").
		Order("count DESC").
		Limit(10).
		Scan(&topIPs).Error
	if topIPs == nil {
		topIPs = []ipTop{}
	}
	if locale == localize.English {
		for i := range topIPs {
			if location := geoip.LocationFor(topIPs[i].IP, locale); location != "" {
				topIPs[i].Location = location
			}
		}
	}

	// 攻击来源地区 Top10
	type locationTop struct {
		Location string `json:"location"`
		Count    int64  `json:"count"`
	}
	var topLocations []locationTop
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Select("COALESCE(NULLIF(location, ''), '-') AS location, COUNT(*) AS count").
		Where("occurred_at >= ?", trendStart).
		Group("COALESCE(NULLIF(location, ''), '-')").
		Order("count DESC").
		Limit(10).
		Scan(&topLocations).Error
	if topLocations == nil {
		topLocations = []locationTop{}
	}

	realtime := m.readRealtimeMetrics(nowUnix)
	response.OK(c, gin.H{
		"enabled":         cfg.Enabled,
		"mode":            cfg.Mode,
		"engine":          m.engineStatus(ctx),
		"todayBlocked":    todayBlocked,
		"todayObserved":   todayObserved,
		"todayRequests":   realtime.TodayRequests,
		"weekBlocked":     weekBlocked,
		"activeBans":      activeBans,
		"totalSites":      len(websites),
		"protectedSites":  protectedSites,
		"trend":           trend,
		"ruleGroups":      groups,
		"topSites":        topSites,
		"topIPs":          topIPs,
		"topLocations":    topLocations,
		"realtimeQPS":     realtime.RealtimeQPS,
		"realtimeTraffic": realtime.RealtimeTraffic,
		"statusSummary":   realtime.StatusSummary,
	})
}

type realtimeQPSPoint struct {
	TS  int64   `json:"ts"`
	QPS float64 `json:"qps"`
}

type realtimeTrafficPoint struct {
	TS             int64 `json:"ts"`
	InBytesPerSec  int64 `json:"inBytesPerSec"`
	OutBytesPerSec int64 `json:"outBytesPerSec"`
}

type statusSummary struct {
	S2xx int64 `json:"s2xx"`
	S4xx int64 `json:"s4xx"`
	S444 int64 `json:"s444"`
	S5xx int64 `json:"s5xx"`
}

type wafRealtimeMetrics struct {
	UpdatedAt       int64                  `json:"updatedAt"`
	TodayRequests   int64                  `json:"todayRequests"`
	RealtimeQPS     []realtimeQPSPoint     `json:"realtimeQPS"`
	RealtimeTraffic []realtimeTrafficPoint `json:"realtimeTraffic"`
	StatusSummary   statusSummary          `json:"statusSummary"`
}

func (m *Module) readRealtimeMetrics(nowUnix int64) wafRealtimeMetrics {
	metricsPath := filepath.Join(m.wafLogDir(), "metrics.json")
	var out wafRealtimeMetrics
	if b, err := os.ReadFile(metricsPath); err == nil {
		if json.Unmarshal(b, &out) == nil && nowUnix-out.UpdatedAt <= 30 && len(out.RealtimeQPS) > 0 {
			return out
		}
	}
	curBucket := (nowUnix / 10) * 10
	startBucket := curBucket - 590
	out.RealtimeQPS = make([]realtimeQPSPoint, 0, 60)
	out.RealtimeTraffic = make([]realtimeTrafficPoint, 0, 60)
	for ts := startBucket; ts <= curBucket; ts += 10 {
		out.RealtimeQPS = append(out.RealtimeQPS, realtimeQPSPoint{TS: ts, QPS: 0})
		out.RealtimeTraffic = append(out.RealtimeTraffic, realtimeTrafficPoint{TS: ts})
	}
	return out
}

func (m *Module) getConfig(c *gin.Context) {
	cfg, err := m.loadGlobalConfig(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_waf_global_configuration_failed")
		return
	}
	response.OK(c, gin.H{"config": cfg, "engine": m.engineStatus(c.Request.Context())})
}

func (m *Module) saveConfig(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	oldCfg, _ := m.loadGlobalConfig(c.Request.Context())
	var in GlobalConfig
	if !response.Bind(c, &in) {
		return
	}
	if err := validateGlobalConfig(&in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if in.ListRemarks == nil && oldCfg.ListRemarks != nil {
		in.ListRemarks = oldCfg.ListRemarks
	}
	data, err := json.Marshal(in)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	row := wafConfigRow{ID: 1, Data: string(data), UpdatedAt: time.Now().UTC()}
	if err := m.db.WithContext(c.Request.Context()).Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
		response.FailEvent(c, response.System, "api.saving_waf_configuration_failed")
		return
	}
	m.syncDenyIPsFirewall(c.Request.Context(), oldCfg.DenyIPs, in.DenyIPs)
	if err := m.SyncEngine(c.Request.Context(), false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"config": in, "engine": m.engineStatus(c.Request.Context())})
}

func (m *Module) syncEngineHandler(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	if err := m.SyncEngine(c.Request.Context(), true); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, m.engineStatus(c.Request.Context()))
}

func (m *Module) listRules(c *gin.Context) {
	ctx := c.Request.Context()
	builtins, err := m.mergedBuiltinRules(ctx)
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_inline_rules")
		return
	}
	var customs []CustomRule
	if err := m.db.WithContext(ctx).Order("priority ASC, created_at ASC").Find(&customs).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_user_defined_rules")
		return
	}
	if customs == nil {
		customs = []CustomRule{}
	}
	locale := localize.FromRequest(c.Request)
	for i := range builtins {
		builtins[i].GroupLabel = locale.Label("waf.group."+builtins[i].Group, builtins[i].GroupLabel)
		builtins[i].Name = locale.Label("waf.rule."+builtins[i].ID+".name", builtins[i].Name)
		builtins[i].Description = locale.Label("waf.rule."+builtins[i].ID+".description", builtins[i].Description)
	}
	type ruleHitCount struct {
		RuleID string
		Count  int64
	}
	var hits []ruleHitCount
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Select("rule_id, COUNT(*) AS count").
		Where("rule_group = 'custom'").
		Group("rule_id").
		Scan(&hits).Error
	hitMap := make(map[string]int64, len(hits))
	for _, h := range hits {
		hitMap[h.RuleID] = h.Count
	}
	for i := range customs {
		customs[i].HitCount = hitMap[customs[i].ID]
		if customs[i].SiteID != "" {
			parts := strings.Split(customs[i].SiteID, ",")
			ids := make([]string, 0, len(parts))
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p != "" {
					ids = append(ids, p)
				}
			}
			customs[i].SiteIDs = ids
		} else {
			customs[i].SiteIDs = []string{}
		}
	}
	response.OK(c, gin.H{"builtin": builtins, "custom": customs})
}

func (m *Module) updateBuiltinRule(c *gin.Context) {
	id := c.Param("id")
	found := false
	for _, r := range builtinCatalog {
		if r.ID == id {
			found = true
			break
		}
	}
	if !found {
		response.FailEvent(c, response.NotFound, "api.internal_rules_do_not_exist")
		return
	}
	var in struct {
		Enabled bool   `json:"enabled"`
		Action  string `json:"action"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Action != "block" && in.Action != "observe" {
		response.FailEvent(c, response.Invalid, "api.action_only_supports_block_or_observ")
		return
	}
	row := BuiltinOverride{RuleID: id, Enabled: in.Enabled, Action: in.Action, UpdatedAt: time.Now().UTC()}
	if err := m.db.WithContext(c.Request.Context()).Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_update_the_built_in_rule")
		return
	}
	if err := m.SyncEngine(c.Request.Context(), false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, row)
}

func normalizeCustomRuleSites(in *CustomRule) {
	if len(in.SiteIDs) > 0 {
		seen := map[string]bool{}
		clean := make([]string, 0, len(in.SiteIDs))
		for _, id := range in.SiteIDs {
			id = strings.TrimSpace(id)
			if id != "" && !seen[id] {
				seen[id] = true
				clean = append(clean, id)
			}
		}
		in.SiteIDs = clean
		in.SiteID = strings.Join(clean, ",")
	} else {
		in.SiteID = strings.TrimSpace(in.SiteID)
		if in.SiteID != "" {
			in.SiteIDs = strings.Split(in.SiteID, ",")
		} else {
			in.SiteIDs = []string{}
		}
	}
}

func (m *Module) createCustomRule(c *gin.Context) {
	var in CustomRule
	if !response.Bind(c, &in) {
		return
	}
	normalizeCustomRuleSites(&in)
	if err := validateCustomRule(&in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	now := time.Now().UTC()
	in.ID = store.ID()
	in.CreatedAt = now
	in.UpdatedAt = now
	if err := m.db.WithContext(c.Request.Context()).Create(&in).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_create_custom_rule")
		return
	}
	if err := m.SyncEngine(c.Request.Context(), false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, in)
}

func (m *Module) updateCustomRule(c *gin.Context) {
	id := c.Param("id")
	var existing CustomRule
	if err := m.db.WithContext(c.Request.Context()).First(&existing, "id = ?", id).Error; err != nil {
		response.FailEvent(c, response.NotFound, "api.custom_rule_does_not_exist")
		return
	}
	var in CustomRule
	if !response.Bind(c, &in) {
		return
	}
	normalizeCustomRuleSites(&in)
	if err := validateCustomRule(&in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	in.ID = existing.ID
	in.CreatedAt = existing.CreatedAt
	in.UpdatedAt = time.Now().UTC()
	if err := m.db.WithContext(c.Request.Context()).Save(&in).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_update_custom_rule")
		return
	}
	if err := m.SyncEngine(c.Request.Context(), false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, in)
}

func (m *Module) deleteCustomRule(c *gin.Context) {
	id := c.Param("id")
	res := m.db.WithContext(c.Request.Context()).Delete(&CustomRule{}, "id = ?", id)
	if res.Error != nil {
		response.FailEvent(c, response.System, "api.failed_to_delete_custom_rule")
		return
	}
	if res.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "api.custom_rule_does_not_exist")
		return
	}
	if err := m.SyncEngine(c.Request.Context(), false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"id": id})
}

func (m *Module) persistGlobalConfig(ctx context.Context, cfg *GlobalConfig) error {
	if err := validateGlobalConfig(cfg); err != nil {
		return err
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	row := wafConfigRow{ID: 1, Data: string(data), UpdatedAt: time.Now().UTC()}
	if err := m.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
		return err
	}
	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		return err
	}
	return nil
}

func (m *Module) resetConfig(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	cfg := DefaultGlobalConfig()
	old, err := m.loadGlobalConfig(c.Request.Context())
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if err := m.persistGlobalConfig(c.Request.Context(), &cfg); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	m.syncDenyIPsFirewall(c.Request.Context(), old.DenyIPs, cfg.DenyIPs)
	response.OK(c, gin.H{"config": cfg, "engine": m.engineStatus(c.Request.Context())})
}

func (m *Module) exportConfig(c *gin.Context) {
	cfg, err := m.loadGlobalConfig(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_waf_configuration_failed")
		return
	}
	response.OK(c, cfg)
}

func (m *Module) importConfig(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	var in GlobalConfig
	if !response.Bind(c, &in) {
		return
	}
	if err := validateGlobalConfig(&in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	old, err := m.loadGlobalConfig(c.Request.Context())
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if err := m.persistGlobalConfig(c.Request.Context(), &in); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	m.syncDenyIPsFirewall(c.Request.Context(), old.DenyIPs, in.DenyIPs)
	response.OK(c, gin.H{"config": in, "engine": m.engineStatus(c.Request.Context())})
}

func (m *Module) listAlertChannels(c *gin.Context) {
	type chRow struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Enabled bool   `json:"enabled"`
	}
	var rows []chRow
	if err := m.db.WithContext(c.Request.Context()).Table("alert_channels").Select("id, name, kind, enabled").Order("name, id").Find(&rows).Error; err != nil {
		rows = []chRow{}
	}
	response.OK(c, gin.H{"list": rows})
}

func listSlot(cfg *GlobalConfig, kind string) (*[]string, bool) {
	switch kind {
	case "allow_ip":
		return &cfg.AllowIPs, true
	case "deny_ip":
		return &cfg.DenyIPs, true
	case "allow_ua":
		return &cfg.AllowUAs, true
	case "deny_ua":
		return &cfg.DenyUAs, true
	case "allow_url":
		return &cfg.AllowPaths, true
	case "deny_url":
		return &cfg.DenyPaths, true
	default:
		return nil, false
	}
}

func (m *Module) syncDenyIPsFirewall(ctx context.Context, oldList, newList []string) {
	if m.firewall == nil {
		return
	}
	if err := m.firewall.SyncWAFDenyIPs(ctx, newList); err != nil {
		slog.Warn("runtime.waf_ip_blacklist_sync_system_firewall_failed", "error", err)
	}
	// 顺带清理历史遗留在 firewall.json 中的 Origin=waf 规则
	newSet := make(map[string]struct{}, len(newList))
	for _, item := range newList {
		if s := strings.TrimSpace(item); s != "" {
			newSet[s] = struct{}{}
		}
	}
	for _, item := range oldList {
		s := strings.TrimSpace(item)
		if s == "" {
			continue
		}
		if _, kept := newSet[s]; !kept {
			_ = m.firewall.UnblockIPFromWAF(ctx, s)
		}
	}
}

func (m *Module) getList(c *gin.Context) {
	cfg, err := m.loadGlobalConfig(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_list")
		return
	}
	kind := c.Param("kind")
	slot, ok := listSlot(&cfg, kind)
	if !ok {
		response.FailEvent(c, response.Invalid, "api.invalid_list_type")
		return
	}
	remarks := map[string]string{}
	if cfg.ListRemarks != nil && cfg.ListRemarks[kind] != nil {
		remarks = cfg.ListRemarks[kind]
	}
	list, count := nonNilSlice(*slot), len(*slot)
	total := count
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, 100, 20)
		if !ok {
			return
		}
		if keyword := strings.ToLower(strings.TrimSpace(c.Query("keyword"))); keyword != "" {
			filtered := []string{}
			for _, entry := range list {
				if strings.Contains(strings.ToLower(entry), keyword) || strings.Contains(strings.ToLower(remarks[entry]), keyword) {
					filtered = append(filtered, entry)
				}
			}
			list = filtered
		}
		total = len(list)
		list = response.PageSlice(list, page, size)
		visibleRemarks := map[string]string{}
		for _, entry := range list {
			if remark := remarks[entry]; remark != "" {
				visibleRemarks[entry] = remark
			}
		}
		remarks = visibleRemarks
	}
	response.OK(c, gin.H{"list": list, "remarks": remarks, "total": total, "count": count})
}

func (m *Module) saveList(c *gin.Context) {
	if c.Param("kind") == "deny_ip" && !auth.RequireAdminSession(c) {
		return
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	var in struct {
		List    []string          `json:"list"`
		Remarks map[string]string `json:"remarks"`
	}
	if !response.Bind(c, &in) {
		return
	}
	cfg, err := m.loadGlobalConfig(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_configuration_failed")
		return
	}
	kind := c.Param("kind")
	slot, ok := listSlot(&cfg, kind)
	if !ok {
		response.FailEvent(c, response.Invalid, "api.invalid_list_type")
		return
	}
	oldList := append([]string(nil), (*slot)...)
	*slot = nonNilSlice(in.List)
	if cfg.ListRemarks == nil {
		cfg.ListRemarks = map[string]map[string]string{}
	}
	if in.Remarks != nil {
		cleaned := make(map[string]string, len(*slot))
		for _, item := range *slot {
			if r := strings.TrimSpace(in.Remarks[item]); r != "" {
				cleaned[item] = r
			}
		}
		cfg.ListRemarks[kind] = cleaned
	} else if cur := cfg.ListRemarks[kind]; cur != nil {
		cleaned := make(map[string]string, len(*slot))
		for _, item := range *slot {
			if r := strings.TrimSpace(cur[item]); r != "" {
				cleaned[item] = r
			}
		}
		cfg.ListRemarks[kind] = cleaned
	}
	if err := m.persistGlobalConfig(c.Request.Context(), &cfg); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if kind == "deny_ip" {
		m.syncDenyIPsFirewall(c.Request.Context(), oldList, *slot)
	}
	remarks := cfg.ListRemarks[kind]
	if remarks == nil {
		remarks = map[string]string{}
	}
	response.OK(c, gin.H{"list": *slot, "remarks": remarks})
}

func (m *Module) importList(c *gin.Context) {
	if c.Param("kind") == "deny_ip" && !auth.RequireAdminSession(c) {
		return
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	var in struct {
		List    []string          `json:"list"`
		Mode    string            `json:"mode"` // append | replace
		Remarks map[string]string `json:"remarks"`
	}
	if !response.Bind(c, &in) {
		return
	}
	cfg, err := m.loadGlobalConfig(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_configuration_failed")
		return
	}
	kind := c.Param("kind")
	slot, ok := listSlot(&cfg, kind)
	if !ok {
		response.FailEvent(c, response.Invalid, "api.invalid_list_type")
		return
	}
	oldList := append([]string(nil), (*slot)...)
	if in.Mode == "replace" {
		*slot = nonNilSlice(in.List)
	} else {
		*slot = append(*slot, in.List...)
	}
	if cfg.ListRemarks == nil {
		cfg.ListRemarks = map[string]map[string]string{}
	}
	if in.Mode == "replace" {
		cfg.ListRemarks[kind] = map[string]string{}
	} else if cfg.ListRemarks[kind] == nil {
		cfg.ListRemarks[kind] = map[string]string{}
	}
	for k, v := range in.Remarks {
		if r := strings.TrimSpace(v); r != "" {
			key := strings.TrimSpace(k)
			switch kind {
			case "allow_ip", "deny_ip":
				if norm, err := normalizeIPOrCIDRList([]string{key}, 1); err == nil && len(norm) == 1 {
					key = norm[0]
				}
			case "allow_url", "deny_url":
				if norm, err := normalizePathList([]string{key}, 1, kind == "allow_url"); err == nil && len(norm) == 1 {
					key = norm[0]
				}
			}
			cfg.ListRemarks[kind][key] = r
		}
	}
	if err := m.persistGlobalConfig(c.Request.Context(), &cfg); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if kind == "deny_ip" {
		m.syncDenyIPsFirewall(c.Request.Context(), oldList, *slot)
	}
	if c.Query("summary") == "1" {
		response.OK(c, gin.H{"count": len(*slot)})
	} else {
		response.OK(c, gin.H{"list": *slot, "remarks": cfg.ListRemarks[kind]})
	}
}

func (m *Module) deleteListItem(c *gin.Context) {
	if c.Param("kind") == "deny_ip" && !auth.RequireAdminSession(c) {
		return
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	var input struct {
		Value string `json:"value"`
	}
	if !response.Bind(c, &input) {
		return
	}
	ctx := c.Request.Context()
	cfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_list")
		return
	}
	kind := c.Param("kind")
	slot, ok := listSlot(&cfg, kind)
	if !ok {
		response.FailEvent(c, response.Invalid, "api.invalid_list_type")
		return
	}
	if !slices.Contains(*slot, input.Value) {
		response.FailEvent(c, response.NotFound, "api.list_entry_does_not_exist")
		return
	}
	oldList := slices.Clone(*slot)
	*slot = slices.DeleteFunc(*slot, func(value string) bool { return value == input.Value })
	delete(cfg.ListRemarks[kind], input.Value)
	if err := m.persistGlobalConfig(ctx, &cfg); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if kind == "deny_ip" {
		m.syncDenyIPsFirewall(ctx, oldList, *slot)
	}
	response.OK(c, gin.H{"count": len(*slot)})
}

func (m *Module) clearList(c *gin.Context) {
	if c.Param("kind") == "deny_ip" && !auth.RequireAdminSession(c) {
		return
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	cfg, err := m.loadGlobalConfig(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_configuration_failed")
		return
	}
	kind := c.Param("kind")
	slot, ok := listSlot(&cfg, kind)
	if !ok {
		response.FailEvent(c, response.Invalid, "api.invalid_list_type")
		return
	}
	oldList := append([]string(nil), (*slot)...)
	*slot = []string{}
	if cfg.ListRemarks != nil {
		delete(cfg.ListRemarks, kind)
	}
	if err := m.persistGlobalConfig(c.Request.Context(), &cfg); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if kind == "deny_ip" {
		m.syncDenyIPsFirewall(c.Request.Context(), oldList, nil)
	}
	response.OK(c, gin.H{"list": []string{}, "remarks": map[string]string{}})
}

type simCaseResult struct {
	Name      string `json:"name"`
	Category  string `json:"category"`
	Payload   string `json:"payload"`
	Hit       bool   `json:"hit"`
	Action    string `json:"action"`
	RuleID    string `json:"ruleId"`
	RuleName  string `json:"ruleName"`
	Effective bool   `json:"effective"`
}

func (m *Module) syncGeoIP(c *gin.Context) {
	ctx := c.Request.Context()
	if err := geoip.SyncNow(ctx, filepath.Join(m.cfg.DataDir(), "geoip")); err != nil {
		response.FailEvent(c, response.System, "api.synchronising_ip_library_failed", err.Error())
		return
	}
	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"synced": true})
}

func (m *Module) simulateAttack(c *gin.Context) {
	ctx := c.Request.Context()
	locale := localize.FromRequest(c.Request)
	if c.Request.ContentLength > 0 {
		var simReq SimulateRequest
		if err := c.ShouldBindJSON(&simReq); err == nil && simReq.hasInput() {
			res, err := m.evaluateSimulationRequest(ctx, simReq)
			if err != nil {
				response.FailEvent(c, response.System, "api.simulation_evaluation_failed", err.Error())
				return
			}
			if res.RuleGroup != "custom" {
				res.RuleName = locale.Label("waf.rule."+res.RuleID+".name", res.RuleName)
			}
			res.Detail = locale.Record(res.Detail)
			response.OK(c, res)
			return
		}
	}
	cfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_configuration_failed")
		return
	}

	type testSample struct {
		Name     string
		Category string
		Payload  string
		Req      SimulateRequest
	}
	samples := []testSample{
		{
			Name: "SQL 注入探测", Category: "sqli", Payload: "/product?id=1 UNION SELECT username,password FROM users",
			Req: SimulateRequest{Method: "GET", URI: "/product", Query: "id=1 UNION SELECT username,password FROM users"},
		},
		{
			Name: "XSS 跨站脚本探测", Category: "xss", Payload: "/search?q=<script>alert(1)</script>",
			Req: SimulateRequest{Method: "GET", URI: "/search", Query: "q=<script>alert(1)</script>"},
		},
		{
			Name: "命令执行探测", Category: "rce", Payload: "/ping?host=127.0.0.1;cat /etc/passwd",
			Req: SimulateRequest{Method: "GET", URI: "/ping", Query: "host=127.0.0.1;cat /etc/passwd"},
		},
		{
			Name: "敏感文件探测", Category: "sensitive", Payload: "/.git/config",
			Req: SimulateRequest{Method: "GET", URI: "/.git/config"},
		},
		{
			Name: "恶意扫描器探测", Category: "scanner", Payload: "sqlmap/1.7 (https://sqlmap.org)",
			Req: SimulateRequest{Method: "GET", URI: "/", UserAgent: "sqlmap/1.7 (https://sqlmap.org)"},
		},
		{
			Name: "目录穿越探测", Category: "traversal", Payload: "/download?file=../../etc/passwd",
			Req: SimulateRequest{Method: "GET", URI: "/download", Query: "file=../../etc/passwd"},
		},
	}

	results := make([]simCaseResult, 0, len(samples))
	for _, s := range samples {
		res := simCaseResult{
			Name:     locale.Label("waf.sample."+s.Category, s.Name),
			Category: s.Category,
			Payload:  s.Payload,
			Action:   "allow",
		}
		if simRes, err := m.evaluateSimulationRequest(ctx, s.Req); err == nil && simRes.Matched {
			res.Hit = true
			res.RuleID = simRes.RuleID
			res.RuleName = simRes.RuleName
			if simRes.RuleGroup != "custom" {
				res.RuleName = locale.Label("waf.rule."+res.RuleID+".name", res.RuleName)
			}
			res.Action = simRes.Action
			res.Effective = simRes.Action == "block" || simRes.Action == "close"
		}
		results = append(results, res)
	}

	response.OK(c, gin.H{
		"wafEnabled": cfg.Enabled,
		"mode":       cfg.Mode,
		"results":    results,
	})
}

func (m *Module) listSiteOptions(c *gin.Context) {
	type option struct {
		SiteID string `json:"siteId"`
		Name   string `json:"name"`
	}
	rows := []option{}
	if m.db.WithContext(c.Request.Context()).Model(&store.Website{}).
		Select("id AS site_id, name").Order("name, id").Scan(&rows).Error != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_list_of_sites")
		return
	}
	response.OK(c, gin.H{"list": rows})
}

func (m *Module) listSites(c *gin.Context) {
	ctx := c.Request.Context()
	global, err := m.loadGlobalConfig(ctx)
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_global_protection_configuration_failed")
		return
	}
	var websites []store.Website
	query := m.db.WithContext(ctx).Model(&store.Website{})
	var total int64
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, 100, 20)
		if !ok {
			return
		}
		if query.Count(&total).Error != nil {
			response.FailEvent(c, response.System, "api.failed_to_read_list_of_sites")
			return
		}
		query = query.Offset((page - 1) * size).Limit(size)
	}
	if err := query.Select("id, name, domains, enabled, project_type").Order("name, id").Find(&websites).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_list_of_sites")
		return
	}
	ids := make([]string, 0, len(websites))
	for _, website := range websites {
		ids = append(ids, website.ID)
	}
	var policies []SitePolicy
	if err := m.db.WithContext(ctx).Where("site_id IN ?", ids).Find(&policies).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_site_protection_strategy")
		return
	}
	pm := make(map[string]SitePolicy, len(policies))
	for _, p := range policies {
		pm[p.SiteID] = p
	}
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	type siteCount struct {
		SiteID string
		Count  int64
	}
	var todayCounts []siteCount
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Select("site_id, COUNT(*) AS count").
		Where("site_id IN ? AND occurred_at >= ? AND action != 'observe'", ids, todayStart).
		Group("site_id").
		Scan(&todayCounts).Error
	cm := make(map[string]int64, len(todayCounts))
	for _, sc := range todayCounts {
		cm[sc.SiteID] = sc.Count
	}

	var totalCounts []siteCount
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Select("site_id, COUNT(*) AS count").
		Where("site_id IN ? AND action != 'observe'", ids).
		Group("site_id").
		Scan(&totalCounts).Error
	tcm := make(map[string]int64, len(totalCounts))
	for _, sc := range totalCounts {
		tcm[sc.SiteID] = sc.Count
	}

	type siteRow struct {
		SiteID        string     `json:"siteId"`
		Name          string     `json:"name"`
		ProjectType   string     `json:"projectType"`
		Domains       []string   `json:"domains"`
		SiteEnabled   bool       `json:"siteEnabled"`
		EffectiveMode string     `json:"effectiveMode"`
		TodayBlocked  int64      `json:"todayBlocked"`
		TotalBlocked  int64      `json:"totalBlocked"`
		Policy        SitePolicy `json:"policy"`
	}
	out := make([]siteRow, 0, len(websites))
	for _, w := range websites {
		p, ok := pm[w.ID]
		if !ok {
			p = defaultSitePolicy(w.ID, global)
		} else {
			if p.InheritGlobal {
				p.InheritMode = true
				if !global.Enabled {
					p.Mode = "off"
				} else {
					p.Mode = global.Mode
				}
				p.CCEnabled = global.CCEnabled
				p.CCWindowSeconds = global.CCWindowSeconds
				p.CCMaxRequests = global.CCMaxRequests
				p.CCAction = global.CCAction
				p.GeoBlockForeign = global.GeoBlockForeign.Enabled
				p.GeoBlockDomestic = global.GeoBlockDomestic.Enabled
				p.CrawlerProtect = global.SpiderPool.Enabled
			}
			p.AllowIPs = nonNilSlice(p.AllowIPs)
			p.DenyIPs = nonNilSlice(p.DenyIPs)
			p.AllowPaths = nonNilSlice(p.AllowPaths)
			p.DenyPaths = nonNilSlice(p.DenyPaths)
			p.DisabledGroups = nonNilSlice(p.DisabledGroups)
		}
		out = append(out, siteRow{
			SiteID:        w.ID,
			Name:          w.Name,
			ProjectType:   w.ProjectType,
			Domains:       extractSiteDisplayDomains(w.Domains),
			SiteEnabled:   w.Enabled,
			EffectiveMode: p.effectiveMode(global),
			TodayBlocked:  cm[w.ID],
			TotalBlocked:  tcm[w.ID],
			Policy:        p,
		})
	}
	response.OK(c, gin.H{"list": out, "total": max(total, int64(len(out)))})
}

func defaultSitePolicy(id string, global GlobalConfig) SitePolicy {
	mode := global.Mode
	if !global.Enabled {
		mode = "off"
	}
	return SitePolicy{
		SiteID: id, InheritGlobal: true, InheritMode: true, Mode: mode,
		CCEnabled: global.CCEnabled, CCWindowSeconds: global.CCWindowSeconds,
		CCMaxRequests: global.CCMaxRequests, CCAction: global.CCAction,
		GeoBlockForeign:  global.GeoBlockForeign.Enabled,
		GeoBlockDomestic: global.GeoBlockDomestic.Enabled,
		CrawlerProtect:   global.SpiderPool.Enabled,
		AllowIPs:         []string{}, DenyIPs: []string{}, AllowPaths: []string{},
		DenyPaths: []string{}, DisabledGroups: []string{},
	}
}

func (p SitePolicy) protectionEnabled(global GlobalConfig) bool {
	if p.ProtectionEnabled != nil {
		return *p.ProtectionEnabled
	}
	if p.InheritGlobal {
		return global.Enabled
	}
	return p.Mode == "block" || p.Mode == "observe"
}

func (p SitePolicy) protectionMode(global GlobalConfig) string {
	if p.InheritGlobal || p.InheritMode {
		return global.Mode
	}
	if p.Mode == "block" || p.Mode == "observe" {
		return p.Mode
	}
	// 旧版用 off 表示关闭，关闭前选用的模式仍保存在独立配置里。
	var saved struct{ Mode string }
	if p.ConfigJSON != "" && json.Unmarshal([]byte(p.ConfigJSON), &saved) == nil &&
		(saved.Mode == "block" || saved.Mode == "observe") {
		return saved.Mode
	}
	return global.Mode
}

func (p SitePolicy) effectiveMode(global GlobalConfig) string {
	if !p.protectionEnabled(global) {
		return "off"
	}
	return p.protectionMode(global)
}

func (m *Module) getSitePolicy(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")
	var site store.Website
	if err := m.db.WithContext(ctx).Select("id").First(&site, "id = ?", id).Error; err != nil {
		response.FailEvent(c, response.NotFound, "api.site_does_not_exist")
		return
	}
	var policy SitePolicy
	err := m.db.WithContext(ctx).First(&policy, "site_id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var global GlobalConfig
		if global, err = m.loadGlobalConfig(ctx); err == nil {
			policy = defaultSitePolicy(id, global)
		}
	}
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_site_protection_strategy")
		return
	}
	response.OK(c, policy)
}

func (m *Module) updateSitePolicy(c *gin.Context) {
	ctx := c.Request.Context()
	siteID := c.Param("id")
	var site store.Website
	if err := m.db.WithContext(ctx).First(&site, "id = ?", siteID).Error; err != nil {
		response.FailEvent(c, response.NotFound, "api.site_does_not_exist")
		return
	}
	var in SitePolicy
	if !response.Bind(c, &in) {
		return
	}
	in.SiteID = siteID
	if err := validateSitePolicy(&in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	var prev SitePolicy
	err := m.db.WithContext(ctx).Select("inherit_global", "config_json", "cdn_enabled", "protection_enabled").First(&prev, "site_id = ?", siteID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		response.FailEvent(c, response.System, "api.failed_to_read_site_protection_strategy")
		return
	}
	var fc GlobalConfig
	// 跟随全局的站点改为独立配置时，以当下的全局规则为准。
	if prev.InheritGlobal || prev.ConfigJSON == "" {
		fc, err = m.loadGlobalConfig(ctx)
		if err != nil {
			response.FailEvent(c, response.System, "api.reading_global_protection_configuration_failed")
			return
		}
	} else if parsed, perr := unmarshalGlobalConfig(prev.ConfigJSON); perr == nil {
		fc = parsed
	} else {
		fc, err = m.loadGlobalConfig(ctx)
		if err != nil {
			response.FailEvent(c, response.System, "api.reading_global_protection_configuration_failed")
			return
		}
	}
	if !in.InheritGlobal {
		fc.Enabled = in.Mode != "off"
		if in.Mode == "observe" || in.Mode == "block" {
			fc.Mode = in.Mode
		}
		fc.CCEnabled = in.CCEnabled
		if in.CCWindowSeconds > 0 {
			fc.CCWindowSeconds = in.CCWindowSeconds
		}
		if in.CCMaxRequests > 0 {
			fc.CCMaxRequests = in.CCMaxRequests
		}
		if in.CCAction != "" {
			fc.CCAction = in.CCAction
		}
		fc.GeoBlockForeign.Enabled = in.GeoBlockForeign
		fc.GeoBlockDomestic.Enabled = in.GeoBlockDomestic
		fc.SpiderPool.Enabled = in.CrawlerProtect
	}
	fc.RealIP = RealIPConfig{}
	in.CDNEnabled = prev.CDNEnabled
	in.ProtectionEnabled = prev.ProtectionEnabled
	if raw, err := json.Marshal(fc); err == nil {
		in.ConfigJSON = string(raw)
	}
	in.UpdatedAt = time.Now().UTC()
	c.Set("panel.auditModule", "website")
	c.Set("panel.auditAction", "audit.change_waf_policy")
	c.Set("panel.auditName", site.Name)
	c.Set("panel.auditResource", siteID)
	if err := m.db.WithContext(ctx).Omit("CDNEnabled", "CDNConfigJSON", "ProtectionEnabled").Clauses(clause.OnConflict{UpdateAll: true}).Create(&in).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_save_site_protection_policy")
		return
	}

	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, in)
}

func (m *Module) saveSiteProtectionStatus(c *gin.Context) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Enabled == nil {
		response.FailEvent(c, response.Invalid, "api.please_select_the_site_protection_status")
		return
	}
	ctx, id := c.Request.Context(), c.Param("id")
	var site store.Website
	if err := m.db.WithContext(ctx).Select("id", "name").First(&site, "id = ?", id).Error; err != nil {
		response.FailEvent(c, response.NotFound, "api.site_does_not_exist")
		return
	}
	p := defaultSitePolicy(id, DefaultGlobalConfig())
	p.ProtectionEnabled, p.UpdatedAt = in.Enabled, time.Now().UTC()
	c.Set("panel.auditModule", "website")
	c.Set("panel.auditAction", "audit.toggle_waf_protection")
	c.Set("panel.auditName", site.Name)
	c.Set("panel.auditResource", id)
	if err := m.db.WithContext(ctx).Clauses(clause.OnConflict{
		DoUpdates: clause.AssignmentColumns([]string{"protection_enabled", "updated_at"}),
	}).Create(&p).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_save_site_protection_status")
		return
	}
	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, in)
}

func (m *Module) listBans(c *gin.Context) {
	ctx := c.Request.Context()
	now := time.Now().Unix()
	includeExpired := c.Query("includeExpired") == "1"
	var list []Ban
	q := m.wafDB.WithContext(ctx).Model(&Ban{})
	if !includeExpired {
		q = q.Where("(status = '' OR status = 'active') AND (expires_at = 0 OR expires_at > ?)", now)
	}
	searchQ := strings.ToLower(strings.TrimSpace(c.Query("q")))
	if searchQ == "" {
		searchQ = strings.ToLower(strings.TrimSpace(c.Query("ip")))
	}
	if searchQ != "" {
		q = q.Where(`(instr(lower(ip), ?) > 0 OR instr(lower(reason), ?) > 0 OR instr(lower(location), ?) > 0 OR EXISTS (
			SELECT 1 FROM waf_events AS e WHERE e.id = (SELECT MAX(id) FROM waf_events WHERE client_ip = waf_bans.ip)
			AND (instr(lower(e.domain), ?) > 0 OR instr(lower(e.uri), ?) > 0)
		))`, searchQ, searchQ, searchQ, searchQ, searchQ)
	}
	var total int64
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, 100, 20)
		if !ok {
			return
		}
		if q.Count(&total).Error != nil {
			response.FailEvent(c, response.System, "api.failed_to_read_restricted_list")
			return
		}
		q = q.Offset((page - 1) * size).Limit(size)
	} else {
		q = q.Limit(500)
	}
	if err := q.Order("created_at DESC, id DESC").Find(&list).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_restricted_list")
		return
	}
	ipSet := make(map[string]struct{}, len(list))
	ips := make([]string, 0, len(list))
	locale := localize.FromRequest(c.Request)
	for _, b := range list {
		if _, ok := ipSet[b.IP]; !ok {
			ipSet[b.IP] = struct{}{}
			ips = append(ips, b.IP)
		}
	}
	latestEvByIP := make(map[string]Event, len(ips))
	if len(ips) > 0 {
		var evs []Event
		_ = m.wafDB.WithContext(ctx).
			Where("id IN (?)", m.wafDB.WithContext(ctx).Model(&Event{}).Select("MAX(id)").Where("client_ip IN ?", ips).Group("client_ip")).
			Find(&evs).Error
		for _, ev := range evs {
			latestEvByIP[ev.ClientIP] = ev
		}
	}
	type banItem struct {
		Ban
		Domain     string `json:"domain"`
		Scheme     string `json:"scheme,omitempty"`
		URI        string `json:"uri"`
		Method     string `json:"method"`
		UserAgent  string `json:"userAgent"`
		RuleGroup  string `json:"ruleGroup"`
		RuleName   string `json:"ruleName"`
		MatchBytes int    `json:"matchBytes,omitempty"`
		StatusCode int    `json:"statusCode"`
		EventID    int64  `json:"eventId"`
		Duration   int64  `json:"duration"`
		Active     bool   `json:"active"`
	}
	out := make([]banItem, 0, len(list))
	for _, b := range list {
		dur := b.Duration
		if dur == 0 && b.ExpiresAt > 0 && b.ExpiresAt > b.CreatedAt {
			dur = b.ExpiresAt - b.CreatedAt
		}
		effStatus := b.Status
		if effStatus == "" {
			effStatus = "active"
		}
		if effStatus == "active" && b.ExpiresAt > 0 && b.ExpiresAt <= now {
			effStatus = "expired"
		}
		b.Status = effStatus
		if locale == localize.English {
			if location := geoip.LocationFor(b.IP, locale); location != "" {
				b.Location = location
			}
			b.Reason = locale.Record(b.Reason)
		}
		item := banItem{
			Ban:      b,
			Duration: dur,
			Active:   effStatus == "active",
		}
		if ev, ok := latestEvByIP[b.IP]; ok {
			item.Domain = ev.Domain
			item.Scheme = ev.Scheme
			item.URI = ev.URI
			item.Method = ev.Method
			item.UserAgent = ev.UserAgent
			item.RuleGroup = ev.RuleGroup
			item.RuleName = ev.RuleName
			if ev.RuleGroup != "custom" {
				item.RuleName = locale.Label("waf.rule."+ev.RuleID+".name", item.RuleName)
			}
			item.MatchBytes = ev.MatchBytes
			item.StatusCode = ev.StatusCode
			item.EventID = ev.ID
		}
		out = append(out, item)
	}
	response.OK(c, gin.H{"list": out, "total": max(total, int64(len(out)))})
}

func (m *Module) createBan(c *gin.Context) {
	ctx := c.Request.Context()
	var in struct {
		IP           string `json:"ip"`
		SiteID       string `json:"siteId"`
		Reason       string `json:"reason"`
		Duration     int    `json:"duration"` // 秒，0 表示永久
		SyncFirewall bool   `json:"syncFirewall"`
	}
	if !response.Bind(c, &in) {
		return
	}
	rawTarget := strings.TrimSpace(in.IP)
	var normalized string
	var geoTarget string
	if strings.Contains(rawTarget, "/") {
		prefix, err := netip.ParsePrefix(rawTarget)
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.enter_a_valid_ip_or_cidr_session")
			return
		}
		prefix = prefix.Masked()
		normalized = prefix.String()
		geoTarget = prefix.Addr().Unmap().String()
	} else {
		addr, err := netip.ParseAddr(rawTarget)
		if err != nil || addr.Zone() != "" {
			response.FailEvent(c, response.Invalid, "api.enter_a_valid_ipv4_or_ipv6_address")
			return
		}
		normalized = addr.Unmap().String()
		geoTarget = normalized
	}
	if in.Duration < 0 || in.Duration > 86400*3650 {
		response.FailEvent(c, response.Invalid, "api.the_duration_of_the_ban_is_invalid")
		return
	}
	// 永久拉黑直接写入全局 IP 黑名单并联动系统防火墙，不进入 IP 临时拉黑记录。
	if in.Duration == 0 {
		m.configMu.Lock()
		defer m.configMu.Unlock()
		cfg, err := m.loadGlobalConfig(ctx)
		if err != nil {
			response.FailEvent(c, response.System, "api.reading_global_configuration_failed")
			return
		}
		exists := false
		for _, item := range cfg.DenyIPs {
			if strings.TrimSpace(item) == normalized {
				exists = true
				break
			}
		}
		reason := strings.TrimSpace(in.Reason)
		if reason == "" {
			reason = "管理员手动永久拉黑"
		}
		if cfg.ListRemarks == nil {
			cfg.ListRemarks = map[string]map[string]string{}
		}
		if cfg.ListRemarks["deny_ip"] == nil {
			cfg.ListRemarks["deny_ip"] = map[string]string{}
		}
		cfg.ListRemarks["deny_ip"][normalized] = reason
		if !exists {
			cfg.DenyIPs = append(cfg.DenyIPs, normalized)
		}
		if err := m.persistGlobalConfig(ctx, &cfg); err != nil {
			response.FailEvent(c, response.System, "api.failed_to_save_the_ip_blocklist", err.Error())
			return
		}
		if m.firewall != nil {
			if err := m.firewall.SyncWAFDenyIPs(ctx, cfg.DenyIPs); err != nil {
				slog.Warn("runtime.waf_firewall_for_permanent_blacksync_failed", "ip", normalized, "error", err)
			}
		}
		response.OK(c, gin.H{"ip": normalized, "permanent": true})
		return
	}

	now := time.Now().Unix()
	expiresAt := now + int64(in.Duration)
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "管理员手动封禁"
	}
	if in.SyncFirewall && m.firewall == nil {
		response.FailEvent(c, response.System, "api.system_firewall_module_not_available")
		return
	}
	ban := Ban{
		IP:        normalized,
		SiteID:    strings.TrimSpace(in.SiteID),
		Location:  geoip.Location(geoTarget),
		Reason:    reason,
		Source:    "manual",
		Status:    "active",
		Duration:  int64(in.Duration),
		NFTSynced: in.SyncFirewall,
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}
	if err := m.saveBan(ctx, &ban); err != nil {
		response.FailEvent(c, response.System, "api.save_ban_failed", err.Error())
		return
	}
	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, ban)
}

func (m *Module) deleteBan(c *gin.Context) {
	ctx := c.Request.Context()
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.the_ban_id_is_invalid")
		return
	}
	now := time.Now().Unix()
	if err := m.wafDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ban Ban
		if err := tx.First(&ban, id).Error; err != nil {
			return err
		}
		if err := tx.Model(&ban).Updates(map[string]any{
			"status":      "unbanned",
			"unbanned_at": now,
		}).Error; err != nil || !ban.NFTSynced {
			return err
		}
		return m.reconcileFirewallBan(ctx, tx, ban.IP)
	}); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.ban_record_does_not_exist")
		} else {
			response.FailEvent(c, response.System, "api.unlocking_failed", err.Error())
		}
		return
	}
	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"id": id})
}

var errBanExpired = localize.Error("error.the_ban_expired")

func (m *Module) syncBanToFirewall(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	ctx := c.Request.Context()
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.the_ban_id_is_invalid")
		return
	}
	if m.firewall == nil {
		response.FailEvent(c, response.System, "api.system_firewall_module_not_available")
		return
	}
	var ban Ban
	if err := m.wafDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&ban, id).Error; err != nil {
			return err
		}
		if ban.ExpiresAt != 0 && ban.ExpiresAt <= time.Now().Unix() {
			return errBanExpired
		}
		if err := tx.Model(&ban).Update("nft_synced", true).Error; err != nil {
			return err
		}
		return m.reconcileFirewallBan(ctx, tx, ban.IP)
	}); err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			response.FailEvent(c, response.NotFound, "api.ban_record_does_not_exist")
		case errors.Is(err, errBanExpired):
			response.FailError(c, response.Invalid, err)
		default:
			response.FailError(c, response.System, err)
		}
		return
	}
	ban.NFTSynced = true
	response.OK(c, ban)
}

func (m *Module) saveBan(ctx context.Context, ban *Ban) error {
	if ban.Status == "" {
		ban.Status = "active"
	}
	now := time.Now().Unix()
	return m.wafDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var previous Ban
		err := tx.Where("ip = ? AND site_id = ? AND (status = '' OR status = 'active') AND (expires_at = 0 OR expires_at > ?)", ban.IP, ban.SiteID, now).First(&previous).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if (ban.Source == "auto" || ban.Source == "cc") && previous.ID != 0 {
			return nil
		}
		ban.ID = previous.ID
		if err := tx.Save(ban).Error; err != nil || (!ban.NFTSynced && !previous.NFTSynced) {
			return err
		}
		return m.reconcileFirewallBan(ctx, tx, ban.IP)
	})
}

// 站点封禁独立记录，系统防火墙只维护同一 IP 的最长有效期。
func (m *Module) reconcileFirewallBan(ctx context.Context, tx *gorm.DB, ip string) error {
	if m.firewall == nil {
		return nil
	}
	var ban Ban
	err := tx.Where("ip = ? AND nft_synced = ? AND (status = '' OR status = 'active') AND (expires_at = 0 OR expires_at > ?)", ip, true, time.Now().Unix()).
		Order("CASE WHEN expires_at = 0 THEN 0 ELSE 1 END, expires_at DESC, id DESC").First(&ban).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return m.firewall.UnblockIPFromWAF(ctx, ip)
	}
	if err != nil {
		return err
	}
	var expiry *time.Time
	if ban.ExpiresAt != 0 {
		value := time.Unix(ban.ExpiresAt, 0).UTC()
		expiry = &value
	}
	return m.firewall.BlockIPFromWAF(ctx, ip, ban.Reason, expiry)
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func eventLogFilters(c *gin.Context) (string, []any) {
	var conds []string
	var args []any
	if siteID := strings.TrimSpace(c.Query("siteId")); siteID != "" {
		conds = append(conds, "site_id = ?")
		args = append(args, siteID)
	}
	if ip := strings.TrimSpace(c.Query("ip")); ip != "" {
		conds = append(conds, "(client_ip LIKE ? ESCAPE '\\' OR reported_ip LIKE ? ESCAPE '\\')")
		pattern := "%" + escapeLike(ip) + "%"
		args = append(args, pattern, pattern)
	}
	if group := strings.TrimSpace(c.Query("ruleGroup")); group != "" {
		conds = append(conds, "rule_group = ?")
		args = append(args, group)
	}
	if action := strings.TrimSpace(c.Query("action")); action != "" {
		conds = append(conds, "action = ?")
		args = append(args, action)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + escapeLike(kw) + "%"
		conds = append(conds, "(uri LIKE ? ESCAPE '\\' OR domain LIKE ? ESCAPE '\\' OR rule_name LIKE ? ESCAPE '\\')")
		args = append(args, like, like, like)
	}
	return strings.Join(conds, " AND "), args
}

func (m *Module) listEvents(c *gin.Context) {
	ctx := c.Request.Context()
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	rawSize := c.Query("page_size")
	if rawSize == "" {
		rawSize = c.DefaultQuery("pageSize", "20")
	}
	pageSize, _ := strconv.Atoi(rawSize)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	filters, args := eventLogFilters(c)
	whereSQL := ""
	if filters != "" {
		whereSQL = "WHERE " + filters
	}

	// 未匹配到站点的事件按域名区分。
	const groupBy = " GROUP BY site_id, CASE WHEN site_id = '' THEN domain ELSE '' END, client_ip, uri"
	var total int64
	countSQL := "SELECT COUNT(*) FROM (SELECT 1 FROM waf_events " + whereSQL + groupBy + ")"
	if err := m.wafDB.WithContext(ctx).Raw(countSQL, args...).Scan(&total).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_query_attack_log")
		return
	}

	type groupedID struct {
		MaxID    int64
		HitCount int64
	}
	var groups []groupedID
	groupSQL := "SELECT MAX(id) AS max_id, COUNT(*) AS hit_count FROM waf_events " + whereSQL + groupBy + " ORDER BY MAX(occurred_at) DESC, max_id DESC LIMIT ? OFFSET ?"
	groupArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	if err := m.wafDB.WithContext(ctx).Raw(groupSQL, groupArgs...).Scan(&groups).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_query_attack_log")
		return
	}

	list := make([]Event, 0, len(groups))
	locale := localize.FromRequest(c.Request)
	if len(groups) > 0 {
		ids := make([]int64, 0, len(groups))
		hitsByID := make(map[int64]int64, len(groups))
		for _, g := range groups {
			ids = append(ids, g.MaxID)
			hitsByID[g.MaxID] = g.HitCount
		}
		var rows []Event
		if err := m.wafDB.WithContext(ctx).Where("id IN ?", ids).Find(&rows).Error; err != nil {
			response.FailEvent(c, response.System, "api.failed_to_query_attack_log")
			return
		}
		rowByID := make(map[int64]Event, len(rows))
		for _, r := range rows {
			r.HitCount = hitsByID[r.ID]
			if locale == localize.English {
				if location := geoip.LocationFor(r.ClientIP, locale); location != "" {
					r.Location = location
				}
			}
			if r.RuleGroup != "custom" {
				r.RuleName = locale.Label("waf.rule."+r.RuleID+".name", r.RuleName)
			}
			rowByID[r.ID] = r
		}
		for _, id := range ids {
			if ev, ok := rowByID[id]; ok {
				list = append(list, ev)
			}
		}
	}
	response.OK(c, gin.H{"list": list, "total": total, "page": page, "pageSize": pageSize})
}

func (m *Module) getSiteConfig(c *gin.Context) {
	ctx := c.Request.Context()
	siteID := c.Param("id")
	global, err := m.loadGlobalConfig(ctx)
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_global_protection_configuration_failed")
		return
	}
	var p SitePolicy
	err = m.db.WithContext(ctx).First(&p, "site_id = ?", siteID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		response.FailEvent(c, response.System, "api.reading_site_protection_configuration_failed")
		return
	}
	inheritGlobal := true
	cfg := global
	if err == nil {
		inheritGlobal = p.InheritGlobal
		if !p.InheritGlobal {
			if p.ConfigJSON != "" {
				if parsed, perr := unmarshalGlobalConfig(p.ConfigJSON); perr == nil {
					cfg = parsed
				}
			}
			cfg.CCEnabled = p.CCEnabled
			if p.CCWindowSeconds > 0 {
				cfg.CCWindowSeconds = p.CCWindowSeconds
			}
			if p.CCMaxRequests > 0 {
				cfg.CCMaxRequests = p.CCMaxRequests
			}
			if p.CCAction != "" {
				cfg.CCAction = p.CCAction
			}
			cfg.GeoBlockForeign.Enabled = p.GeoBlockForeign
			cfg.GeoBlockDomestic.Enabled = p.GeoBlockDomestic
			cfg.SpiderPool.Enabled = p.CrawlerProtect
		}
		cfg.Enabled = p.protectionEnabled(global)
		cfg.Mode = p.protectionMode(global)
	}
	cfg.RealIP = RealIPConfig{Enabled: p.CDNEnabled, Headers: []string{}, TrustedProxies: []string{}}
	response.OK(c, gin.H{
		"inheritGlobal": inheritGlobal,
		"config":        cfg,
		"engine":        m.engineStatus(ctx),
	})
}

func (m *Module) saveSiteConfig(c *gin.Context) {
	ctx := c.Request.Context()
	siteID := c.Param("id")
	var site store.Website
	if err := m.db.WithContext(ctx).Select("id").First(&site, "id = ?", siteID).Error; err != nil {
		response.FailEvent(c, response.NotFound, "api.site_does_not_exist")
		return
	}
	var in struct {
		InheritGlobal bool         `json:"inheritGlobal"`
		ModeChanged   *bool        `json:"modeChanged"`
		Config        GlobalConfig `json:"config"`
	}
	if !response.Bind(c, &in) {
		return
	}
	in.Config.RealIP = RealIPConfig{}
	if err := validateGlobalConfig(&in.Config); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	var existing SitePolicy
	if err := m.db.WithContext(ctx).First(&existing, "site_id = ?", siteID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		existing = defaultSitePolicy(siteID, in.Config)
	} else if err != nil {
		response.FailEvent(c, response.System, "api.reading_site_protection_configuration_failed")
		return
	}
	raw, err := json.Marshal(in.Config)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.site_configuration_sequence_failed")
		return
	}
	existing.ConfigJSON = string(raw)
	if in.InheritGlobal {
		existing.InheritMode = true
		existing.ProtectionEnabled = nil
	} else {
		keepMode := in.ModeChanged != nil && !*in.ModeChanged
		existing.InheritMode = keepMode && (existing.InheritGlobal || existing.InheritMode)
		if !keepMode && existing.ProtectionEnabled != nil {
			existing.ProtectionEnabled = &in.Config.Enabled
		}
		if !in.Config.Enabled {
			existing.Mode = "off"
		} else if in.Config.Mode == "observe" {
			existing.Mode = "observe"
		} else {
			existing.Mode = "block"
		}
		existing.CCEnabled = in.Config.CCEnabled
		existing.CCWindowSeconds = in.Config.CCWindowSeconds
		existing.CCMaxRequests = in.Config.CCMaxRequests
		existing.CCAction = in.Config.CCAction
		existing.GeoBlockForeign = in.Config.GeoBlockForeign.Enabled
		existing.GeoBlockDomestic = in.Config.GeoBlockDomestic.Enabled
		existing.CrawlerProtect = in.Config.SpiderPool.Enabled
	}
	existing.InheritGlobal = in.InheritGlobal
	existing.UpdatedAt = time.Now().UTC()
	if err := m.db.WithContext(ctx).Omit("CDNEnabled", "CDNConfigJSON").Save(&existing).Error; err != nil {
		response.FailEvent(c, response.System, "api.saving_site_configuration_failed")
		return
	}
	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	in.Config.RealIP = RealIPConfig{Enabled: existing.CDNEnabled, Headers: []string{}, TrustedProxies: []string{}}
	response.OK(c, gin.H{
		"inheritGlobal": existing.InheritGlobal,
		"config":        in.Config,
		"engine":        m.engineStatus(ctx),
	})
}

func (m *Module) clearEvents(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	filters, args := eventLogFilters(c)
	if filters == "" {
		response.FailEvent(c, response.Invalid, "api.please_set_the_criteria_for_screening_the")
		return
	}
	result := m.wafDB.WithContext(c.Request.Context()).Where(filters, args...).Delete(&Event{})
	if result.Error != nil {
		response.FailEvent(c, response.System, "api.failed_to_clean_the_attack_log")
		return
	}
	response.OK(c, gin.H{"cleared": true, "deleted": result.RowsAffected})
}

func (m *Module) allowFromEvent(c *gin.Context) {
	ctx := c.Request.Context()
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.log_id_invalid_2")
		return
	}
	var ev Event
	if err := m.wafDB.WithContext(ctx).First(&ev, id).Error; err != nil {
		response.FailEvent(c, response.NotFound, "api.the_attack_log_does_not_exist")
		return
	}
	ex := Exemption{
		ID:        store.ID(),
		SiteID:    ev.SiteID,
		RuleID:    ev.RuleID,
		URI:       ev.URI,
		Remark:    "误报放行：" + ev.RuleName,
		CreatedAt: time.Now().UTC(),
	}
	if err := m.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&ex).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_add_misalign_release")
		return
	}
	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, ex)
}

func (m *Module) listExemptions(c *gin.Context) {
	var list []Exemption
	if err := m.db.WithContext(c.Request.Context()).Order("created_at DESC").Find(&list).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_false_positive_exclusions")
		return
	}
	if list == nil {
		list = []Exemption{}
	}
	response.OK(c, gin.H{"list": list})
}

func (m *Module) deleteExemption(c *gin.Context) {
	id := c.Param("id")
	res := m.db.WithContext(c.Request.Context()).Delete(&Exemption{}, "id = ?", id)
	if res.Error != nil {
		response.FailEvent(c, response.System, "api.failed_to_delete_the_waiver_for_misrepresentation")
		return
	}
	if res.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "api.there_s_no_record_of_immunity")
		return
	}
	if err := m.SyncEngine(c.Request.Context(), false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"id": id})
}
