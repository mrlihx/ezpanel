package waf

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/logview"
	"ezpanel/internal/store"
	"golang.org/x/sys/unix"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type rawEvent struct {
	TS           int64  `json:"ts"`
	SiteID       string `json:"siteId"`
	Domain       string `json:"domain"`
	Scheme       string `json:"scheme"`
	IP           string `json:"ip"`
	ReportedIP   string `json:"reportedIP"`
	UnverifiedIP bool   `json:"unverifiedIP"`
	Method       string `json:"method"`
	URI          string `json:"uri"`
	UA           string `json:"ua"`
	RuleGroup    string `json:"ruleGroup"`
	RuleID       string `json:"ruleId"`
	RuleName     string `json:"ruleName"`
	Action       string `json:"action"`
	MatchBytes   int    `json:"matchBytes"`
	Status       int    `json:"status"`
}

// Run 启动后台增量日志采集与过期封禁/日志清理协程。
func (m *Module) Run(ctx context.Context) {
	m.restoreFirewallBans(ctx)
	// 启动时尝试同步一次引擎配置（开发模式下若无 /www 权限则静默跳过）
	if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
		slog.Warn("runtime.waf_synchronisation_configuration_failed", "error", err)
	}
	go m.runCDNOriginRefresh(ctx)

	tailTicker := time.NewTicker(3 * time.Second)
	cleanTicker := time.NewTicker(10 * time.Minute)
	rotateTicker := time.NewTicker(time.Minute)
	digestTicker := time.NewTicker(30 * time.Minute)
	defer tailTicker.Stop()
	defer cleanTicker.Stop()
	defer rotateTicker.Stop()
	defer digestTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-geoip.RegionChanges():
			if err := m.SyncEngine(ctx, false); err != nil && ctx.Err() == nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
				slog.Warn("runtime.waf_geo_index_synchronization_failed", "error", err)
			}
		case <-tailTicker.C:
			if err := m.collectOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("runtime.waf_log_collection_failed", "error", err)
			}
		case <-rotateTicker.C:
			if err := m.rotateEventLog(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("runtime.rotation_waf_log_failed", "error", err)
			}
		case <-cleanTicker.C:
			m.cleanup(ctx)
		case <-digestTicker.C:
			m.maybeSendDigest(ctx)
		}
	}
}

func (m *Module) rotateEventLog(ctx context.Context) error {
	return logview.RotateCollectorLog(m.wafEventLog(), 64<<20, func() error { return m.SyncEngine(ctx, true) })
}

func (m *Module) collectOnce(ctx context.Context) error {
	eventLog := m.wafEventLog()
	rotated, err := filepath.Glob(eventLog + ".[0-9]*")
	if err != nil {
		return err
	}
	var collectErr error
	for _, path := range rotated {
		if err := m.collectFile(ctx, path); err != nil {
			collectErr = errors.Join(collectErr, localize.Wrap("error.collection", 1, fmt.Sprintf("%s", filepath.Base(path)), err))
		}
	}
	return errors.Join(collectErr, m.collectFile(ctx, eventLog))
}

func (m *Module) collectFile(ctx context.Context, path string) error {
	eventLog := m.wafEventLog()
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	inode := info.Sys().(*syscall.Stat_t).Ino

	var state logOffset
	db := m.wafDB.WithContext(ctx)
	err = db.First(&state, "file_path = ?", path).Error
	if errors.Is(err, gorm.ErrRecordNotFound) && path != eventLog {
		// 刚轮转时，旧文件最后一次确认的偏移仍记在原路径上。
		err = db.First(&state, "file_path = ? AND inode = ?", eventLog, inode).Error
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	offset := state.Offset
	if state.Inode != inode || info.Size() < offset {
		offset = 0
	}
	if info.Size() == offset && (path == eventLog || state.FilePath == path) {
		if path != eventLog && time.Since(info.ModTime()) > 24*time.Hour {
			if _, err := os.Stat(eventLog + ".reload"); !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err := os.Remove(path); err != nil {
				return err
			}
			return db.Delete(&logOffset{FilePath: path}).Error
		}
		return nil
	}

	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return err
	}

	reader := bufio.NewReaderSize(file, 64<<10)
	var batch []Event
	newOffset := offset
	const (
		maxBatch     = 500
		maxLinesTick = 2000
		maxLineBytes = 64 << 10
	)
	for lines := 0; len(batch) < maxBatch && lines < maxLinesTick; lines++ {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			// 仅处理完整行，避免半行截断丢失
			if line[len(line)-1] != '\n' && readErr == io.EOF {
				break
			}
			newOffset += int64(len(line))
			if len(line) <= maxLineBytes {
				var raw rawEvent
				if json.Unmarshal(line, &raw) == nil && raw.IP != "" {
					ts := raw.TS
					if ts <= 0 {
						ts = time.Now().Unix()
					}
					batch = append(batch, Event{
						OccurredAt:   ts,
						SiteID:       raw.SiteID,
						Domain:       raw.Domain,
						Scheme:       raw.Scheme,
						ClientIP:     raw.IP,
						ReportedIP:   raw.ReportedIP,
						UnverifiedIP: raw.UnverifiedIP,
						Location:     geoip.Location(raw.IP),
						Method:       raw.Method,
						URI:          raw.URI,
						UserAgent:    raw.UA,
						RuleGroup:    raw.RuleGroup,
						RuleID:       raw.RuleID,
						RuleName:     raw.RuleName,
						Action:       raw.Action,
						MatchBytes:   raw.MatchBytes,
						StatusCode:   raw.Status,
					})
				}
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return readErr
		}
	}

	if len(batch) == 0 && newOffset == offset && (path == eventLog || state.FilePath == path) {
		return nil
	}

	blockedSiteIPs := map[siteIPKey]struct{}{}
	verifiedBlocked := map[siteIPKey]struct{}{}
	ccBlocked := map[siteIPKey]Event{}
	dirScanBlocked := map[siteIPKey]Event{}
	err = m.wafDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(batch) > 0 {
			if err := tx.CreateInBatches(batch, 100).Error; err != nil {
				return err
			}
			type statKey struct {
				hour  int64
				site  string
				group string
			}
			agg := map[statKey][2]int64{}
			for _, ev := range batch {
				k := statKey{hour: (ev.OccurredAt / 3600) * 3600, site: ev.SiteID, group: ev.RuleGroup}
				cur := agg[k]
				if ev.Action == "observe" {
					cur[1]++
				} else {
					cur[0]++
					sk := siteIPKey{siteID: ev.SiteID, ip: ev.ClientIP}
					if ev.RuleID == "cc-limit" && !ev.UnverifiedIP {
						if prev, ok := ccBlocked[sk]; !ok || ev.OccurredAt >= prev.OccurredAt {
							ccBlocked[sk] = ev
						}
					}
					if ev.RuleID == "dir-scan-404" && !ev.UnverifiedIP {
						if prev, ok := dirScanBlocked[sk]; !ok || ev.OccurredAt >= prev.OccurredAt {
							dirScanBlocked[sk] = ev
						}
					}
					if ev.RuleGroup != "ban" {
						blockedSiteIPs[sk] = struct{}{}
						if !ev.UnverifiedIP {
							verifiedBlocked[sk] = struct{}{}
						}
					}
				}
				agg[k] = cur
			}
			for k, counts := range agg {
				err := tx.Exec(
					`INSERT INTO waf_hourly_stats (hour_ts, site_id, rule_group, blocked_count, observed_count)
					 VALUES (?, ?, ?, ?, ?)
					 ON CONFLICT(hour_ts, site_id, rule_group) DO UPDATE SET
					 blocked_count = blocked_count + excluded.blocked_count,
					 observed_count = observed_count + excluded.observed_count`,
					k.hour, k.site, k.group, counts[0], counts[1],
				).Error
				if err != nil {
					return err
				}
			}
		}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&logOffset{
			FilePath: path,
			Inode:    inode,
			Offset:   newOffset,
		}).Error
	})
	if err != nil {
		return err
	}

	if len(ccBlocked) > 0 {
		m.syncCCBans(ctx, ccBlocked)
	}
	if len(dirScanBlocked) > 0 {
		m.syncDirScanBans(ctx, dirScanBlocked)
	}
	if len(blockedSiteIPs) > 0 {
		if len(verifiedBlocked) > 0 {
			m.evaluateAutoBan(ctx, verifiedBlocked)
		}
		m.evaluateAttackAlert(ctx, blockedSiteIPs)
	}
	return nil
}

type siteIPKey struct {
	siteID string
	ip     string
}

func isLoopbackIP(ip string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return false
	}
	return addr.Unmap().IsLoopback()
}

func (m *Module) loadEffectiveSiteConfig(ctx context.Context, siteID string, global GlobalConfig) GlobalConfig {
	if siteID == "" {
		return global
	}
	var p SitePolicy
	if err := m.db.WithContext(ctx).First(&p, "site_id = ?", siteID).Error; err != nil {
		return global
	}
	cfg := global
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
	return cfg
}

func (m *Module) maxUnbannedAt(ctx context.Context, ip, siteID string) int64 {
	var maxTS int64
	q := m.wafDB.WithContext(ctx).Model(&Ban{}).Where("ip = ? AND status = 'unbanned'", ip)
	if siteID != "" {
		q = q.Where("site_id = '' OR site_id = ?", siteID)
	}
	_ = q.Select("COALESCE(MAX(unbanned_at), 0)").Scan(&maxTS).Error
	return maxTS
}

func (m *Module) syncCCBans(ctx context.Context, ccEvents map[siteIPKey]Event) {
	globalCfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		return
	}
	now := time.Now().Unix()
	changed := false
	for sk, ev := range ccEvents {
		ip := sk.ip
		siteID := sk.siteID
		if isLoopbackIP(ip) {
			continue
		}
		if maxUnban := m.maxUnbannedAt(ctx, ip, siteID); maxUnban > 0 && ev.OccurredAt <= maxUnban {
			continue
		}
		var existing Ban
		if err := m.wafDB.WithContext(ctx).
			Where("ip = ? AND site_id = ? AND (status = '' OR status = 'active') AND (expires_at = 0 OR expires_at > ?)", ip, siteID, now).
			First(&existing).Error; err == nil {
			continue
		}
		siteCfg := m.loadEffectiveSiteConfig(ctx, siteID, globalCfg)
		blockSec := int64(siteCfg.CCBlockSeconds)
		if blockSec <= 0 {
			blockSec = 7200
		}
		expiresAt := ev.OccurredAt + blockSec
		if expiresAt <= now {
			continue
		}
		ban := Ban{
			IP:        ip,
			SiteID:    siteID,
			Location:  geoip.Location(ip),
			Reason:    "CC 频率限制触发封锁",
			Source:    "cc",
			Status:    "active",
			Duration:  blockSec,
			ExpiresAt: expiresAt,
			CreatedAt: ev.OccurredAt,
		}
		if err := m.saveBan(ctx, &ban); err != nil {
			slog.Warn("runtime.sync_cc_ban_record_failed", "ip", ip, "siteId", siteID, "error", err)
			continue
		}
		changed = true
	}
	if changed {
		if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
			slog.Warn("runtime.cc_ban_sync_engine_failed", "error", err)
		}
	}
}

func (m *Module) syncDirScanBans(ctx context.Context, scanEvents map[siteIPKey]Event) {
	globalCfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		return
	}
	now := time.Now().Unix()
	changed := false
	for sk, ev := range scanEvents {
		ip := sk.ip
		siteID := sk.siteID
		if isLoopbackIP(ip) {
			continue
		}
		if maxUnban := m.maxUnbannedAt(ctx, ip, siteID); maxUnban > 0 && ev.OccurredAt <= maxUnban {
			continue
		}
		var existing Ban
		if err := m.wafDB.WithContext(ctx).
			Where("ip = ? AND site_id = ? AND (status = '' OR status = 'active') AND (expires_at = 0 OR expires_at > ?)", ip, siteID, now).
			First(&existing).Error; err == nil {
			continue
		}
		siteCfg := m.loadEffectiveSiteConfig(ctx, siteID, globalCfg)
		blockSec := int64(siteCfg.VulnDefense.DirScanBanDuration)
		if blockSec <= 0 {
			continue
		}
		expiresAt := ev.OccurredAt + blockSec
		if expiresAt <= now {
			continue
		}
		ban := Ban{
			IP:        ip,
			SiteID:    siteID,
			Location:  geoip.Location(ip),
			Reason:    "目录扫描行为触发封锁",
			Source:    "dirscan",
			Status:    "active",
			Duration:  blockSec,
			ExpiresAt: expiresAt,
			CreatedAt: ev.OccurredAt,
		}
		if err := m.saveBan(ctx, &ban); err != nil {
			slog.Warn("runtime.sync_dirscan_ban_record_failed", "ip", ip, "siteId", siteID, "error", err)
			continue
		}
		changed = true
	}
	if changed {
		if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
			slog.Warn("runtime.dirscan_ban_sync_engine_failed", "error", err)
		}
	}
}

func (m *Module) evaluateAttackAlert(ctx context.Context, targets map[siteIPKey]struct{}) {
	if m.alertSender == nil {
		return
	}
	globalCfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		return
	}
	siteIDs := make(map[string]struct{}, len(targets))
	for key := range targets {
		siteIDs[key.siteID] = struct{}{}
	}
	now := time.Now().Unix()
	for siteID := range siteIDs {
		siteCfg := m.loadEffectiveSiteConfig(ctx, siteID, globalCfg)
		alertCfg := siteCfg.AttackAlert
		if !alertCfg.Enabled || alertCfg.Threshold <= 0 || alertCfg.WindowSeconds <= 0 {
			continue
		}
		m.alertMu.Lock()
		last := int64(0)
		if m.lastAlertAt != nil {
			last = m.lastAlertAt[siteID]
		}
		if last > 0 && now-last < int64(alertCfg.CooldownSeconds) {
			m.alertMu.Unlock()
			continue
		}
		m.alertMu.Unlock()

		since := now - int64(alertCfg.WindowSeconds)
		var count int64
		q := m.wafDB.WithContext(ctx).Model(&Event{}).
			Where("site_id = ? AND occurred_at >= ? AND action != 'observe'", siteID, since)
		if err := q.Count(&count).Error; err != nil || count < int64(alertCfg.Threshold) {
			continue
		}

		m.alertMu.Lock()
		if m.lastAlertAt == nil {
			m.lastAlertAt = make(map[string]int64)
		}
		if prev := m.lastAlertAt[siteID]; prev > 0 && now-prev < int64(alertCfg.CooldownSeconds) {
			m.alertMu.Unlock()
			continue
		}
		m.lastAlertAt[siteID] = now
		m.alertMu.Unlock()

		siteLabel := "未匹配站点"
		if siteID != "" {
			siteLabel = siteID
			var site store.Website
			if err := m.db.WithContext(ctx).Select("name", "domains").Where("id = ?", siteID).First(&site).Error; err == nil {
				if domains := extractSiteDisplayDomains(site.Domains); len(domains) > 0 {
					siteLabel = domains[0]
				} else if strings.TrimSpace(site.Name) != "" {
					siteLabel = strings.TrimSpace(site.Name)
				}
			}
		}
		var uniqueIPs int64
		_ = m.wafDB.WithContext(ctx).Model(&Event{}).
			Where("site_id = ? AND occurred_at >= ? AND action != 'observe' AND client_ip != ''", siteID, since).
			Distinct("client_ip").Count(&uniqueIPs).Error

		type ipStat struct {
			ClientIP string
			Count    int64
		}
		var topIPs []ipStat
		_ = m.wafDB.WithContext(ctx).Model(&Event{}).
			Select("client_ip, COUNT(*) AS count").
			Where("site_id = ? AND occurred_at >= ? AND action != 'observe' AND client_ip != ''", siteID, since).
			Group("client_ip").Order("count DESC").Limit(3).Scan(&topIPs).Error

		type groupStat struct {
			RuleGroup string
			Count     int64
		}
		var topGroups []groupStat
		_ = m.wafDB.WithContext(ctx).Model(&Event{}).
			Select("rule_group, COUNT(*) AS count").
			Where("site_id = ? AND occurred_at >= ? AND action != 'observe' AND rule_group != ''", siteID, since).
			Group("rule_group").Order("count DESC").Limit(3).Scan(&topGroups).Error

		type uriStat struct {
			URI   string
			Count int64
		}
		var topURIs []uriStat
		_ = m.wafDB.WithContext(ctx).Model(&Event{}).
			Select("uri, COUNT(*) AS count").
			Where("site_id = ? AND occurred_at >= ? AND action != 'observe' AND uri != ''", siteID, since).
			Group("uri").Order("count DESC").Limit(3).Scan(&topURIs).Error

		locale := store.SystemLocale(m.db)
		noticeCtx := localize.WithLocale(ctx, locale)
		title := locale.Render(localize.New("waf.notice.alert_title", siteLabel, alertCfg.WindowSeconds, count))
		var b strings.Builder
		b.WriteString(locale.Render(localize.New("waf.notice.site", siteLabel)))
		b.WriteString(locale.Render(localize.New("waf.notice.alert_period", alertCfg.WindowSeconds, alertCfg.Threshold)))
		b.WriteString(locale.Render(localize.New("waf.notice.alert_totals", count, uniqueIPs)))
		if len(topGroups) > 0 {
			b.WriteString(locale.Render(localize.New("waf.notice.alert_types")))
			for i, g := range topGroups {
				b.WriteString(locale.Render(localize.New("waf.notice.count", i+1, g.RuleGroup, g.Count)))
			}
		}
		if len(topIPs) > 0 {
			b.WriteString(locale.Render(localize.New("waf.notice.alert_sources")))
			for i, item := range topIPs {
				loc := strings.TrimSpace(geoip.LocationFor(item.ClientIP, locale))
				if loc != "" {
					b.WriteString(locale.Render(localize.New("waf.notice.count_geo", i+1, item.ClientIP, loc, item.Count)))
				} else {
					b.WriteString(locale.Render(localize.New("waf.notice.count", i+1, item.ClientIP, item.Count)))
				}
			}
		}
		if len(topURIs) > 0 {
			b.WriteString(locale.Render(localize.New("waf.notice.alert_paths")))
			for i, u := range topURIs {
				uri := u.URI
				if runes := []rune(uri); len(runes) > 80 {
					uri = string(runes[:80]) + "..."
				}
				b.WriteString(locale.Render(localize.New("waf.notice.count", i+1, uri, u.Count)))
			}
		}
		b.WriteString("\n\n请及时登录面板查看 WAF 攻击日志与自动封禁状态。")
		if err := m.alertSender.SendSystemNotice(noticeCtx, "waf-attack-alert", alertCfg.ChannelIDs, title, b.String()); err != nil {
			slog.Warn("runtime.send_waf_attack_alarm_failed", "siteId", siteID, "error", err)
		}
	}
}

func (m *Module) evaluateAutoBan(ctx context.Context, targets map[siteIPKey]struct{}) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	globalCfg, err := m.loadGlobalConfig(ctx)
	if err != nil {
		return
	}
	now := time.Now().Unix()
	changed := false
	globalDenyChanged := false
	for sk := range targets {
		ip := sk.ip
		siteID := sk.siteID
		if isLoopbackIP(ip) {
			continue
		}
		siteCfg := m.loadEffectiveSiteConfig(ctx, siteID, globalCfg)
		if !siteCfg.AutoBanEnabled || siteCfg.AutoBanThreshold <= 0 || siteCfg.AutoBanWindow <= 0 {
			continue
		}
		effectiveSince := now - int64(siteCfg.AutoBanWindow)
		if maxUnban := m.maxUnbannedAt(ctx, ip, siteID); maxUnban > effectiveSince {
			effectiveSince = maxUnban
		}
		var count int64
		q := m.wafDB.WithContext(ctx).Model(&Event{}).
			Where("client_ip = ? AND occurred_at > ? AND action != 'observe' AND unverified_ip = 0", ip, effectiveSince)
		if siteID != "" {
			q = q.Where("site_id = ?", siteID)
		}
		if err := q.Count(&count).Error; err != nil || count < int64(siteCfg.AutoBanThreshold) {
			continue
		}
		var existing Ban
		if err := m.wafDB.WithContext(ctx).Where("ip = ? AND site_id = ? AND (status = '' OR status = 'active') AND (expires_at = 0 OR expires_at > ?)", ip, siteID, now).First(&existing).Error; err == nil {
			continue
		}
		const autoBanReason = "高频触发 WAF 防护规则自动封禁"
		// 若为永久封禁，直接写入全局 IP 黑名单并联动系统防火墙（全局拦截所有站点），不进入临时拉黑记录。
		if siteCfg.AutoBanDuration <= 0 {
			exists := false
			for _, item := range globalCfg.DenyIPs {
				if strings.TrimSpace(item) == ip {
					exists = true
					break
				}
			}
			if globalCfg.ListRemarks == nil {
				globalCfg.ListRemarks = map[string]map[string]string{}
			}
			if globalCfg.ListRemarks["deny_ip"] == nil {
				globalCfg.ListRemarks["deny_ip"] = map[string]string{}
			}
			globalCfg.ListRemarks["deny_ip"][ip] = autoBanReason
			if !exists {
				globalCfg.DenyIPs = append(globalCfg.DenyIPs, ip)
			}
			globalDenyChanged = true
			changed = true
			continue
		}
		// 临时封禁严格按站点隔离（SiteID: siteID），不同步到系统防火墙，不影响其他网站访问。
		expiresAt := now + int64(siteCfg.AutoBanDuration)
		ban := Ban{
			IP:        ip,
			SiteID:    siteID,
			Location:  geoip.Location(ip),
			Reason:    autoBanReason,
			Source:    "auto",
			Status:    "active",
			Duration:  int64(siteCfg.AutoBanDuration),
			NFTSynced: false,
			ExpiresAt: expiresAt,
			CreatedAt: now,
		}
		if err := m.saveBan(ctx, &ban); err != nil {
			slog.Warn("runtime.auto_enhancement_saved_failed", "ip", ip, "siteId", siteID, "error", err)
			continue
		}
		changed = true
	}
	if globalDenyChanged {
		if err := m.persistGlobalConfig(ctx, &globalCfg); err != nil {
			slog.Warn("runtime.automatically_and_permanently_blocked_writing_to_ip", "error", err)
		} else if m.firewall != nil && globalCfg.SyncFirewall {
			if err := m.firewall.SyncWAFDenyIPs(ctx, globalCfg.DenyIPs); err != nil {
				slog.Warn("runtime.automatically_and_permanently_blocking_the_synchronous_system", "error", err)
			}
		}
	}
	if changed && !globalDenyChanged {
		if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
			slog.Warn("runtime.auto_enhancement_sync_engine_failed", "error", err)
		}
	}
}

func (m *Module) restoreFirewallBans(ctx context.Context) {
	if m.firewall == nil {
		return
	}
	var ips []string
	if err := m.wafDB.WithContext(ctx).Model(&Ban{}).Where("nft_synced = ?", true).Distinct("ip").Pluck("ip", &ips).Error; err != nil {
		slog.Warn("runtime.reading_waf_link_ban_failed", "error", err)
		return
	}
	for _, ip := range ips {
		if err := m.wafDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return m.reconcileFirewallBan(ctx, tx, ip)
		}); err != nil {
			slog.Warn("runtime.resume_waf_firewall_failure", "ip", ip, "error", err)
		}
	}
	if cfg, err := m.loadGlobalConfig(ctx); err == nil && len(cfg.DenyIPs) > 0 {
		m.syncDenyIPsFirewall(ctx, nil, cfg.DenyIPs)
	}
}

func (m *Module) cleanup(ctx context.Context) {
	now := time.Now().Unix()
	expired := m.wafDB.WithContext(ctx).Model(&Ban{}).Where("(status = '' OR status = 'active') AND expires_at > 0 AND expires_at <= ?", now)
	var ips []string
	if err := expired.Distinct("ip").Pluck("ip", &ips).Error; err != nil {
		slog.Warn("runtime.query_due_waf_ban_failed", "error", err)
	}
	changed := false
	for _, ip := range ips {
		if err := m.wafDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var synced int64
			due := tx.Model(&Ban{}).Where("ip = ? AND (status = '' OR status = 'active') AND expires_at > 0 AND expires_at <= ?", ip, now)
			if err := due.Session(&gorm.Session{}).Where("nft_synced = ?", true).Count(&synced).Error; err != nil {
				return err
			}
			if err := due.Update("status", "expired").Error; err != nil || synced == 0 {
				return err
			}
			return m.reconcileFirewallBan(ctx, tx, ip)
		}); err != nil {
			slog.Warn("runtime.update_due_waf_containment_failed", "ip", ip, "error", err)
		} else {
			changed = true
		}
	}
	if changed {
		_ = m.SyncEngine(ctx, false)
	}

	cfg, err := m.loadGlobalConfig(ctx)
	retention := 30
	if err == nil && cfg.RetentionDays > 0 {
		retention = cfg.RetentionDays
	}
	cutoff := now - int64(retention)*86400
	_ = m.wafDB.WithContext(ctx).Where("occurred_at < ?", cutoff).Delete(&Event{}).Error
	_ = m.wafDB.WithContext(ctx).Where("status IN ('unbanned', 'expired') AND created_at < ?", cutoff).Delete(&Ban{}).Error
	statCutoff := now - 180*86400
	_ = m.wafDB.WithContext(ctx).Where("hour_ts < ?", statCutoff).Delete(&HourlyStat{}).Error
	_ = m.wafDB.WithContext(ctx).Exec("PRAGMA wal_checkpoint(TRUNCATE);").Error
}
