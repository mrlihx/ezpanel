package waf

import (
	"context"
	"errors"
	"ezpanel/internal/localize"
	"fmt"
	"log/slog"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/geoip"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var (
	simRegexMu    sync.RWMutex
	simRegexCache = make(map[string]*regexp.Regexp)
)

func compileSimRegex(pattern string) (*regexp.Regexp, error) {
	simRegexMu.RLock()
	re, ok := simRegexCache[pattern]
	simRegexMu.RUnlock()
	if ok {
		return re, nil
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	simRegexMu.Lock()
	if len(simRegexCache) >= 512 {
		clear(simRegexCache)
	}
	simRegexCache[pattern] = compiled
	simRegexMu.Unlock()
	return compiled, nil
}

const settingWAFDigestLastSent = "waf_digest_last_sent"

type SimulateRequest struct {
	SiteID    string `json:"siteId"`
	Method    string `json:"method"`
	URI       string `json:"uri"`
	Query     string `json:"query"`
	UserAgent string `json:"userAgent"`
	IP        string `json:"ip"`
	Body      string `json:"body"`
}

type SimulateResponse struct {
	Matched   bool   `json:"matched"`
	Action    string `json:"action"`
	RuleGroup string `json:"ruleGroup"`
	RuleID    string `json:"ruleId"`
	RuleName  string `json:"ruleName"`
	Detail    string `json:"detail"`
}

func (req SimulateRequest) hasInput() bool {
	return strings.TrimSpace(req.SiteID) != "" ||
		strings.TrimSpace(req.Method) != "" ||
		strings.TrimSpace(req.URI) != "" ||
		strings.TrimSpace(req.Query) != "" ||
		strings.TrimSpace(req.UserAgent) != "" ||
		strings.TrimSpace(req.IP) != "" ||
		strings.TrimSpace(req.Body) != ""
}

func matchIPRuleList(ipStr string, list []string) (string, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return "", false
	}
	addr = addr.Unmap()
	for _, entry := range list {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if prefix, err := netip.ParsePrefix(entry); err == nil && prefix.Contains(addr) {
				return entry, true
			}
		} else if strings.Contains(entry, "-") {
			parts := strings.SplitN(entry, "-", 2)
			a, errA := netip.ParseAddr(strings.TrimSpace(parts[0]))
			b, errB := netip.ParseAddr(strings.TrimSpace(parts[1]))
			if errA == nil && errB == nil && a.Unmap().Compare(addr) <= 0 && addr.Compare(b.Unmap()) <= 0 {
				return entry, true
			}
		} else if target, err := netip.ParseAddr(entry); err == nil && target.Unmap() == addr {
			return entry, true
		}
	}
	return "", false
}

func matchPathPrefixList(uri string, list []string) (string, bool) {
	for _, p := range list {
		p = strings.TrimSpace(p)
		if p != "" && strings.HasPrefix(uri, p) {
			return p, true
		}
	}
	return "", false
}

func matchUASubstringList(ua string, list []string) (string, bool) {
	uaLower := strings.ToLower(ua)
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item != "" && strings.Contains(uaLower, strings.ToLower(item)) {
			return item, true
		}
	}
	return "", false
}

func matchCustomOperator(operator, value, target string) bool {
	switch strings.ToLower(operator) {
	case "exact":
		return target == value
	case "prefix":
		return strings.HasPrefix(target, value)
	case "regex":
		re, err := regexp.Compile("(?i)" + value)
		return err == nil && re.MatchString(target)
	default: // contains
		return strings.Contains(strings.ToLower(target), strings.ToLower(value))
	}
}

func resolveAction(cfg GlobalConfig, specific string) string {
	if specific == "allow" {
		return "allow"
	}
	if cfg.Mode == "observe" {
		return "observe"
	}
	if specific != "" {
		return specific
	}
	return "block"
}

func (m *Module) evaluateSimulationRequest(ctx context.Context, req SimulateRequest) (SimulateResponse, error) {
	globalCfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		return SimulateResponse{}, err
	}
	cfg := globalCfg
	if strings.TrimSpace(req.SiteID) != "" {
		cfg = m.loadEffectiveSiteConfig(ctx, strings.TrimSpace(req.SiteID), globalCfg)
	}
	if !cfg.Enabled {
		return SimulateResponse{
			Matched: false,
			Action:  "allow",
			Detail:  localize.Encode(localize.New("waf.detail.waf_protection_is_disabled_the_request_would")),
		}, nil
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "GET"
	}
	uri := strings.TrimSpace(req.URI)
	if uri == "" {
		uri = "/"
	}
	query := strings.TrimPrefix(strings.TrimSpace(req.Query), "?")
	ua := strings.TrimSpace(req.UserAgent)
	ip := strings.TrimSpace(req.IP)
	body := req.Body
	fullTarget := uri
	if query != "" {
		fullTarget = uri + "?" + query
	}

	// 1. Allowlists
	if ip != "" {
		if hit, ok := matchIPRuleList(ip, cfg.AllowIPs); ok {
			return SimulateResponse{
				Matched: true, Action: "allow", RuleGroup: "allowlist",
				RuleID: "allow-ip",
				Detail: localize.Encode(localize.New("waf.detail.ip_0_the_white_list_rule_1", ip, hit)),
			}, nil
		}
	}
	if ua != "" {
		if hit, ok := matchUASubstringList(ua, cfg.AllowUAs); ok {
			return SimulateResponse{
				Matched: true, Action: "allow", RuleGroup: "allowlist",
				RuleID: "allow-ua",
				Detail: localize.Encode(localize.New("waf.detail.user_agent_hit_white_list_0", hit)),
			}, nil
		}
	}
	if hit, ok := matchPathPrefixList(uri, cfg.AllowPaths); ok {
		return SimulateResponse{
			Matched: true, Action: "allow", RuleGroup: "allowlist",
			RuleID: "allow-path",
			Detail: localize.Encode(localize.New("waf.detail.uri_0_white_list_prefix_1", uri, hit)),
		}, nil
	}

	// 2. Denylists
	if ip != "" {
		if hit, ok := matchIPRuleList(ip, cfg.DenyIPs); ok {
			return SimulateResponse{
				Matched: true, Action: resolveAction(cfg, "block"), RuleGroup: "denylist",
				RuleID: "deny-ip",
				Detail: localize.Encode(localize.New("waf.detail.ip_0_the_blacklist_rule_1", ip, hit)),
			}, nil
		}
	}
	if ua != "" {
		if hit, ok := matchUASubstringList(ua, cfg.DenyUAs); ok {
			return SimulateResponse{
				Matched: true, Action: resolveAction(cfg, "block"), RuleGroup: "denylist",
				RuleID: "deny-ua",
				Detail: localize.Encode(localize.New("waf.detail.user_agent_hit_the_blacklist_0", hit)),
			}, nil
		}
	}
	if hit, ok := matchPathPrefixList(uri, cfg.DenyPaths); ok {
		return SimulateResponse{
			Matched: true, Action: resolveAction(cfg, "block"), RuleGroup: "denylist",
			RuleID: "deny-path",
			Detail: localize.Encode(localize.New("waf.detail.uri_0_blacklist_prefix_1", uri, hit)),
		}, nil
	}

	// 3. Geo blocking
	if ip != "" && (cfg.GeoBlockForeign.Enabled || cfg.GeoBlockDomestic.Enabled) {
		region := geoip.RegionOf(ip)
		if cfg.GeoBlockForeign.Enabled {
			if _, excluded := matchPathPrefixList(uri, cfg.GeoBlockForeign.ExcludePaths); !excluded && region == geoip.RegionOverseas {
				return SimulateResponse{
					Matched: true, Action: resolveAction(cfg, cfg.GeoBlockForeign.Action), RuleGroup: "geo",
					RuleID: "geo-foreign",
					Detail: localize.Encode(localize.New("waf.detail.ip_0_admitted_as_non_chinese_mainland", ip)),
				}, nil
			}
		}
		if cfg.GeoBlockDomestic.Enabled {
			if _, excluded := matchPathPrefixList(uri, cfg.GeoBlockDomestic.ExcludePaths); !excluded && region == geoip.RegionMainland {
				return SimulateResponse{
					Matched: true, Action: resolveAction(cfg, cfg.GeoBlockDomestic.Action), RuleGroup: "geo",
					RuleID: "geo-domestic",
					Detail: localize.Encode(localize.New("waf.detail.ip_0_we_re_going_to_have", ip)),
				}, nil
			}
		}
	}

	// 4. Spider pool
	if cfg.SpiderPool.Enabled && ua != "" {
		if hit, ok := matchUASubstringList(ua, cfg.SpiderPool.BlockedBots); ok {
			return SimulateResponse{
				Matched: true, Action: resolveAction(cfg, cfg.SpiderPool.Action), RuleGroup: "spider",
				RuleID: "spider-block",
				Detail: localize.Encode(localize.New("waf.detail.user_agent_hit_reptile_blacklist_0", hit)),
			}, nil
		}
		if cfg.SpiderPool.AllowSearchBots {
			if hit, ok := matchUASubstringList(ua, cfg.SpiderPool.AllowedBots); ok {
				return SimulateResponse{
					Matched: true, Action: "allow", RuleGroup: "spider",
					RuleID: "spider-allow",
					Detail: localize.Encode(localize.New("waf.detail.user_agent_hit_a_reptile_0", hit)),
				}, nil
			}
		}
	}

	// 5. HTTP filter
	if cfg.HTTPFilter.Enabled {
		if len(cfg.HTTPFilter.AllowedMethods) > 0 && !slices.Contains(cfg.HTTPFilter.AllowedMethods, method) {
			return SimulateResponse{
				Matched: true, Action: resolveAction(cfg, cfg.HTTPFilter.Action), RuleGroup: "http_filter",
				RuleID: "http-method",
				Detail: localize.Encode(localize.New("waf.detail.methodology_0_not_allowed_lists_1_medium", method, cfg.HTTPFilter.AllowedMethods)),
			}, nil
		}
		if cfg.HTTPFilter.MaxURILength > 0 && len(fullTarget) > cfg.HTTPFilter.MaxURILength {
			return SimulateResponse{
				Matched: true, Action: resolveAction(cfg, cfg.HTTPFilter.Action), RuleGroup: "http_filter",
				RuleID: "http-uri-len",
				Detail: localize.Encode(localize.New("waf.detail.uri_length_0_overceeding_ceiling_1", len(fullTarget), cfg.HTTPFilter.MaxURILength)),
			}, nil
		}
		if cfg.HTTPFilter.MaxContentLength > 0 && len(body) > cfg.HTTPFilter.MaxContentLength {
			return SimulateResponse{
				Matched: true, Action: resolveAction(cfg, cfg.HTTPFilter.Action), RuleGroup: "http_filter",
				RuleID: "http-body-len",
				Detail: localize.Encode(localize.New("waf.detail.body_length_0_overceeding_ceiling_1", len(body), cfg.HTTPFilter.MaxContentLength)),
			}, nil
		}
	}

	// 6. Custom rules
	if cfg.VulnDefense.CustomRulesEnabled {
		var customRules []CustomRule
		_ = m.db.WithContext(ctx).Where("enabled = ?", true).Order("priority ASC, created_at ASC").Find(&customRules).Error
		for _, rule := range customRules {
			if rule.SiteID != "" && !slices.Contains(strings.Split(rule.SiteID, ","), req.SiteID) {
				continue
			}
			var fieldVal string
			switch rule.MatchField {
			case "uri":
				fieldVal = uri
			case "query", "args":
				fieldVal = query
			case "user_agent":
				fieldVal = ua
			case "method":
				fieldVal = method
			case "ip":
				fieldVal = ip
			case "body":
				fieldVal = body
			default:
				fieldVal = fullTarget
			}
			if matchCustomOperator(rule.MatchOperator, rule.MatchValue, fieldVal) {
				return SimulateResponse{
					Matched: true, Action: resolveAction(cfg, rule.Action), RuleGroup: "custom",
					RuleID: rule.ID, RuleName: rule.Name,
					Detail: localize.Encode(localize.New("waf.detail.fields_0_sets_the_custom_rule_in", rule.MatchField, rule.MatchOperator, rule.MatchValue)),
				}, nil
			}
		}
	}

	// 7. Builtin rules
	builtins, err := m.mergedBuiltinRules(ctx)
	if err == nil {
		groupAllowed := func(group string) bool {
			if slices.Contains(cfg.DisabledRuleGroups, group) {
				return false
			}
			switch group {
			case "sqli":
				return cfg.VulnDefense.SQLiEnabled
			case "xss":
				return cfg.VulnDefense.XSSEnabled
			case "rce":
				return cfg.VulnDefense.RCEEnabled
			case "sensitive", "traversal":
				return cfg.VulnDefense.SensitiveEnabled
			case "scanner":
				return cfg.VulnDefense.ScannerEnabled
			default:
				return true
			}
		}
		for _, r := range builtins {
			if !r.Enabled || !groupAllowed(r.Group) {
				continue
			}
			re, err := compileSimRegex("(?i)" + r.Pattern)
			if err != nil {
				continue
			}
			var inspect string
			switch r.Target {
			case "user_agent":
				inspect = ua
			case "uri":
				inspect = uri
			case "query":
				inspect = query
			case "body":
				inspect = body
			default:
				inspect = fullTarget + "\n" + ua + "\n" + body
			}
			if loc := re.FindString(inspect); loc != "" {
				return SimulateResponse{
					Matched: true, Action: resolveAction(cfg, r.Action), RuleGroup: r.Group,
					RuleID: r.ID, RuleName: r.Name,
					Detail: localize.Encode(localize.New("waf.detail.sets_the_following_rules_0", loc)),
				}, nil
			}
		}
	}

	// 8. Keyword rules (URLKeywords & ForbiddenWords)
	checkKeywords := func(kc KeywordBlockConfig, group, ruleID string) *SimulateResponse {
		if !kc.Enabled || len(kc.Keywords) == 0 {
			return nil
		}
		target := fullTarget
		if kc.CheckBody && body != "" {
			target += "\n" + body
		}
		targetLower := strings.ToLower(target)
		for _, kw := range kc.Keywords {
			kw = strings.TrimSpace(kw)
			if kw == "" {
				continue
			}
			matched := false
			if kc.IsRegex {
				if re, err := compileSimRegex("(?i)" + kw); err == nil {
					matched = re.MatchString(target)
				}
			} else {
				matched = strings.Contains(targetLower, strings.ToLower(kw))
			}
			if matched {
				return &SimulateResponse{
					Matched: true, Action: resolveAction(cfg, kc.Action), RuleGroup: group,
					RuleID: ruleID,
					Detail: localize.Encode(localize.New("waf.detail.sensitivity_keywords_0", kw)),
				}
			}
		}
		return nil
	}
	if hit := checkKeywords(cfg.URLKeywords, "keyword", "url-keywords"); hit != nil {
		return *hit, nil
	}
	if hit := checkKeywords(cfg.ForbiddenWords, "keyword", "forbidden-words"); hit != nil {
		return *hit, nil
	}

	return SimulateResponse{
		Matched: false,
		Action:  "allow",
		Detail:  localize.Encode(localize.New("waf.detail.no_blocking_rules_matched_the_request_would")),
	}, nil
}

func (m *Module) buildAttackDigest(ctx context.Context, freq string) (string, string, error) {
	locale := localize.InContext(ctx)
	if freq != "weekly" {
		freq = "daily"
	}
	now := time.Now()
	window := 24 * time.Hour
	label := locale.Render(localize.New("waf.notice.daily"))
	if freq == "weekly" {
		window = 7 * 24 * time.Hour
		label = locale.Render(localize.New("waf.notice.weekly"))
	}
	since := now.Add(-window).Unix()

	var totalBlocked int64
	if err := m.wafDB.WithContext(ctx).Model(&Event{}).
		Where("occurred_at >= ? AND action != 'observe'", since).
		Count(&totalBlocked).Error; err != nil {
		return "", "", err
	}

	periodLabel := locale.Render(localize.New("waf.notice.period." + freq))
	title := locale.Render(localize.New("waf.notice.digest_title", label, now.Format("2006-01-02")))
	var b strings.Builder
	b.WriteString(locale.Render(localize.New("waf.notice.digest_period", periodLabel, now.Add(-window).Format("2006-01-02 15:04"), now.Format("2006-01-02 15:04"))))

	if totalBlocked == 0 {
		b.WriteString(locale.Render(localize.New("waf.notice.totals", 0, 0, 0)))
		b.WriteString(locale.Render(localize.New("waf.notice.no_blocks")))
		return title, b.String(), nil
	}

	var totalUniqueIPs int64
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Where("occurred_at >= ? AND action != 'observe' AND client_ip != ''", since).
		Distinct("client_ip").Count(&totalUniqueIPs).Error

	var totalUniqueSites int64
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Where("occurred_at >= ? AND action != 'observe' AND domain != ''", since).
		Distinct("domain").Count(&totalUniqueSites).Error

	type siteRow struct {
		Domain string
		Count  int64
	}
	var topSites []siteRow
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Select("domain, COUNT(*) AS count").
		Where("occurred_at >= ? AND action != 'observe' AND domain != ''", since).
		Group("domain").Order("count DESC").Limit(10).Scan(&topSites).Error

	type ipRow struct {
		ClientIP string
		Count    int64
	}
	var topIPs []ipRow
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Select("client_ip, COUNT(*) AS count").
		Where("occurred_at >= ? AND action != 'observe' AND client_ip != ''", since).
		Group("client_ip").Order("count DESC").Limit(5).Scan(&topIPs).Error

	type groupRow struct {
		RuleGroup string
		Count     int64
	}
	var topGroups []groupRow
	_ = m.wafDB.WithContext(ctx).Model(&Event{}).
		Select("rule_group, COUNT(*) AS count").
		Where("occurred_at >= ? AND action != 'observe' AND rule_group != ''", since).
		Group("rule_group").Order("count DESC").Limit(5).Scan(&topGroups).Error

	type uriRow struct {
		URI   string
		Count int64
	}

	b.WriteString(locale.Render(localize.New("waf.notice.totals", totalBlocked, totalUniqueSites, totalUniqueIPs)))

	if len(topSites) > 0 {
		b.WriteString(locale.Render(localize.New("waf.notice.digest_sites")))
		for i, s := range topSites {
			var siteIPCount int64
			_ = m.wafDB.WithContext(ctx).Model(&Event{}).
				Where("occurred_at >= ? AND action != 'observe' AND domain = ? AND client_ip != ''", since, s.Domain).
				Distinct("client_ip").Count(&siteIPCount).Error

			var siteGroups []groupRow
			_ = m.wafDB.WithContext(ctx).Model(&Event{}).
				Select("rule_group, COUNT(*) AS count").
				Where("occurred_at >= ? AND action != 'observe' AND domain = ? AND rule_group != ''", since, s.Domain).
				Group("rule_group").Order("count DESC").Limit(3).Scan(&siteGroups).Error

			var siteIPs []ipRow
			_ = m.wafDB.WithContext(ctx).Model(&Event{}).
				Select("client_ip, COUNT(*) AS count").
				Where("occurred_at >= ? AND action != 'observe' AND domain = ? AND client_ip != ''", since, s.Domain).
				Group("client_ip").Order("count DESC").Limit(3).Scan(&siteIPs).Error

			var siteURIs []uriRow
			_ = m.wafDB.WithContext(ctx).Model(&Event{}).
				Select("uri, COUNT(*) AS count").
				Where("occurred_at >= ? AND action != 'observe' AND domain = ? AND uri != ''", since, s.Domain).
				Group("uri").Order("count DESC").Limit(2).Scan(&siteURIs).Error

			b.WriteString(locale.Render(localize.New("waf.notice.site_totals", i+1, s.Domain, s.Count, siteIPCount)))
			if len(siteGroups) > 0 {
				parts := make([]string, 0, len(siteGroups))
				for _, g := range siteGroups {
					parts = append(parts, fmt.Sprintf("%s(%d)", g.RuleGroup, g.Count))
				}
				b.WriteString(locale.Render(localize.New("waf.notice.site_types", strings.Join(parts, "、"))))
			}
			if len(siteIPs) > 0 {
				parts := make([]string, 0, len(siteIPs))
				for _, ip := range siteIPs {
					loc := strings.TrimSpace(geoip.LocationFor(ip.ClientIP, locale))
					if loc != "" {
						parts = append(parts, fmt.Sprintf("%s[%s](%d)", ip.ClientIP, loc, ip.Count))
					} else {
						parts = append(parts, fmt.Sprintf("%s(%d)", ip.ClientIP, ip.Count))
					}
				}
				b.WriteString(locale.Render(localize.New("waf.notice.site_sources", strings.Join(parts, "、"))))
			}
			if len(siteURIs) > 0 {
				parts := make([]string, 0, len(siteURIs))
				for _, u := range siteURIs {
					uri := u.URI
					if runes := []rune(uri); len(runes) > 60 {
						uri = string(runes[:60]) + "..."
					}
					parts = append(parts, fmt.Sprintf("%s(%d)", uri, u.Count))
				}
				b.WriteString(locale.Render(localize.New("waf.notice.site_paths", strings.Join(parts, "、"))))
			}
		}
	}

	if len(topGroups) > 0 {
		b.WriteString(locale.Render(localize.New("waf.notice.digest_types")))
		for i, g := range topGroups {
			b.WriteString(locale.Render(localize.New("waf.notice.count", i+1, g.RuleGroup, g.Count)))
		}
	}
	if len(topIPs) > 0 {
		b.WriteString(locale.Render(localize.New("waf.notice.digest_sources")))
		for i, ip := range topIPs {
			loc := strings.TrimSpace(geoip.LocationFor(ip.ClientIP, locale))
			if loc != "" {
				b.WriteString(locale.Render(localize.New("waf.notice.count_geo", i+1, ip.ClientIP, loc, ip.Count)))
			} else {
				b.WriteString(locale.Render(localize.New("waf.notice.count", i+1, ip.ClientIP, ip.Count)))
			}
		}
	}
	return title, b.String(), nil
}

// POST /api/waf/digest/test
func (m *Module) testDigest(c *gin.Context) {
	ctx := c.Request.Context()
	cfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_configuration_failed")
		return
	}
	freq := cfg.AttackAlert.DigestFrequency
	if freq != "weekly" {
		freq = "daily"
	}
	ctx = localize.WithLocale(ctx, localize.FromRequest(c.Request))
	title, body, err := m.buildAttackDigest(ctx, freq)
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_generate_the_attack_summary", err.Error())
		return
	}
	if m.alertSender == nil {
		response.FailEvent(c, response.System, "api.police_dispatch_service_not_initialized")
		return
	}
	channels := cfg.AttackAlert.DigestChannelIDs
	if len(channels) == 0 {
		channels = cfg.AttackAlert.ChannelIDs
	}
	if err := m.alertSender.SendSystemNotice(ctx, "waf-attack-digest", channels, title, body); err != nil {
		response.FailEvent(c, response.System, "api.failed_to_send_the_summary", err.Error())
		return
	}
	response.OK(c, gin.H{"sent": true, "title": title, "summary": body})
}

func (m *Module) maybeSendDigest(ctx context.Context) {
	if m.alertSender == nil {
		return
	}
	cfg, err := m.loadGlobalConfig(ctx)
	if err != nil || !cfg.AttackAlert.DigestEnabled {
		return
	}
	freq := cfg.AttackAlert.DigestFrequency
	if freq != "weekly" {
		freq = "daily"
	}
	now := time.Now()
	var periodKey string
	if freq == "weekly" {
		year, week := now.ISOWeek()
		periodKey = fmt.Sprintf("weekly-%04d-W%02d", year, week)
	} else {
		periodKey = fmt.Sprintf("daily-%s", now.Format("2006-01-02"))
	}

	var setting store.Setting
	err = m.db.WithContext(ctx).First(&setting, "key = ?", settingWAFDigestLastSent).Error
	if err == nil && setting.Value == periodKey {
		return
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}

	ctx = localize.WithLocale(ctx, store.SystemLocale(m.db))
	title, body, err := m.buildAttackDigest(ctx, freq)
	if err != nil {
		slog.Warn("runtime.failed_to_generate_waf_periodic_attack_summary", "error", err)
		return
	}
	channels := cfg.AttackAlert.DigestChannelIDs
	if len(channels) == 0 {
		channels = cfg.AttackAlert.ChannelIDs
	}
	if err := m.alertSender.SendSystemNotice(ctx, "waf-attack-digest", channels, title, body); err != nil {
		slog.Warn("runtime.failed_to_send_waf_periodic_attack_summary", "error", err)
		return
	}
	_ = m.db.WithContext(ctx).Save(&store.Setting{Key: settingWAFDigestLastSent, Value: periodKey}).Error
}

// CleanupHistory purges old WAF events and hourly stats using the module's own wafDB connection pool.
func (m *Module) CleanupHistory(ctx context.Context, retentionDays int) (int64, int64, error) {
	if m == nil || m.wafDB == nil {
		return 0, 0, nil
	}
	if retentionDays < 1 {
		retentionDays = 7
	}
	dbPath := filepath.Join(m.cfg.DataDir(), "waf.db")
	beforeSize := store.SQLiteDiskBytes(dbPath)
	cutoff := time.Now().AddDate(0, 0, -retentionDays).Unix()
	db := m.wafDB.WithContext(ctx)
	var deleted int64
	if err := db.Transaction(func(tx *gorm.DB) error {
		res := tx.Exec("DELETE FROM waf_events WHERE occurred_at < ?", cutoff)
		if res.Error != nil {
			return res.Error
		}
		deleted = res.RowsAffected
		return tx.Exec("DELETE FROM waf_hourly_stats WHERE hour_ts < ?", cutoff).Error
	}); err != nil {
		return 0, 0, err
	}
	_, err := store.CompactSQLite(ctx, db, dbPath)
	return max(0, beforeSize-store.SQLiteDiskBytes(dbPath)), deleted, err
}

// MCPReadOverview returns WAF summary stats via the module's existing wafDB connection pool.
func (m *Module) MCPReadOverview(ctx context.Context) (map[string]any, error) {
	if m == nil || m.wafDB == nil {
		return map[string]any{"available": false, "message": "waf.db not initialized"}, nil
	}
	since24h := time.Now().Add(-24 * time.Hour).Unix()
	var totalEvents, events24h, activeBans int64
	_ = m.wafDB.WithContext(ctx).Table("waf_events").Count(&totalEvents).Error
	_ = m.wafDB.WithContext(ctx).Table("waf_events").Where("occurred_at >= ?", since24h).Count(&events24h).Error
	_ = m.wafDB.WithContext(ctx).Table("waf_bans").Where("status = ? AND (expires_at = 0 OR expires_at > ?)", "active", time.Now().Unix()).Count(&activeBans).Error
	type groupCount struct {
		RuleGroup string `json:"ruleGroup" gorm:"column:rule_group"`
		Count     int64  `json:"count" gorm:"column:cnt"`
	}
	topGroups := make([]groupCount, 0)
	_ = m.wafDB.WithContext(ctx).
		Table("waf_events").
		Select("rule_group, COUNT(*) AS cnt").
		Where("occurred_at >= ?", since24h).
		Group("rule_group").
		Order("cnt DESC").
		Limit(10).
		Scan(&topGroups).Error
	return map[string]any{
		"available":     true,
		"totalEvents":   totalEvents,
		"eventsLast24h": events24h,
		"activeBans":    activeBans,
		"topRuleGroups": topGroups,
	}, nil
}

// MCPListEvents returns recent WAF events via the module's existing wafDB connection pool.
func (m *Module) MCPListEvents(ctx context.Context, limit int, domain, clientIP string) ([]map[string]any, error) {
	if m == nil || m.wafDB == nil {
		return []map[string]any{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	type wafEventRow struct {
		ID         int64  `json:"id" gorm:"column:id"`
		OccurredAt int64  `json:"occurredAt" gorm:"column:occurred_at"`
		Domain     string `json:"domain" gorm:"column:domain"`
		ClientIP   string `json:"clientIp" gorm:"column:client_ip"`
		Location   string `json:"location" gorm:"column:location"`
		Method     string `json:"method" gorm:"column:method"`
		URI        string `json:"uri" gorm:"column:uri"`
		RuleGroup  string `json:"ruleGroup" gorm:"column:rule_group"`
		RuleID     string `json:"ruleId" gorm:"column:rule_id"`
		RuleName   string `json:"ruleName" gorm:"column:rule_name"`
		Action     string `json:"action" gorm:"column:action"`
		StatusCode int    `json:"statusCode" gorm:"column:status_code"`
	}
	q := m.wafDB.WithContext(ctx).Table("waf_events")
	if d := strings.TrimSpace(domain); d != "" {
		q = q.Where("domain = ?", d)
	}
	if ip := strings.TrimSpace(clientIP); ip != "" {
		q = q.Where("client_ip = ?", ip)
	}
	rows := make([]wafEventRow, 0)
	if err := q.Order("occurred_at DESC, id DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{
			"id": r.ID, "occurredAt": r.OccurredAt, "domain": r.Domain, "clientIp": r.ClientIP,
			"location": r.Location, "method": r.Method, "uri": r.URI, "ruleGroup": r.RuleGroup,
			"ruleId": r.RuleID, "ruleName": r.RuleName, "action": r.Action, "statusCode": r.StatusCode,
		})
	}
	return out, nil
}
