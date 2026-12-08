package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const nodeAlertsSettingKey = "panel.node_alerts"

type AlertSender interface {
	SendSystemNotice(ctx context.Context, ruleID string, channelIDs []string, title, message string) error
}

type NodeAlertConfig struct {
	Enabled         bool     `json:"enabled"`
	IntervalSeconds int      `json:"intervalSeconds"`
	ChannelIDs      []string `json:"channelIds"`
	NotifyOffline   bool     `json:"notifyOffline"`
	NotifyExpiry    bool     `json:"notifyExpiry"`
	ExpiryDays      int      `json:"expiryDays"`
}

func defaultNodeAlertConfig() NodeAlertConfig {
	return NodeAlertConfig{
		Enabled:         false,
		IntervalSeconds: 120,
		ChannelIDs:      []string{},
		NotifyOffline:   true,
		NotifyExpiry:    true,
		ExpiryDays:      14,
	}
}

func normalizeNodeAlertConfig(cfg NodeAlertConfig) (NodeAlertConfig, error) {
	if cfg.IntervalSeconds == 0 {
		cfg.IntervalSeconds = 120
	}
	if cfg.IntervalSeconds < 60 || cfg.IntervalSeconds > 3600 {
		return cfg, localize.Error("error.node_alert_interval_invalid")
	}
	if cfg.ExpiryDays == 0 {
		cfg.ExpiryDays = 14
	}
	if cfg.ExpiryDays < 1 || cfg.ExpiryDays > 90 {
		return cfg, localize.Error("error.node_alert_expiry_days_invalid")
	}
	cleaned := make([]string, 0, len(cfg.ChannelIDs))
	for _, id := range cfg.ChannelIDs {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(cleaned, id) {
			cleaned = append(cleaned, id)
		}
	}
	cfg.ChannelIDs = cleaned
	return cfg, nil
}

func (m *Module) loadNodeAlertConfig() (NodeAlertConfig, error) {
	def := defaultNodeAlertConfig()
	if m.db == nil {
		return def, nil
	}
	var row store.Setting
	err := m.db.Take(&row, "key = ?", nodeAlertsSettingKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || strings.TrimSpace(row.Value) == "" {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	var cfg NodeAlertConfig
	if err := json.Unmarshal([]byte(row.Value), &cfg); err != nil {
		return def, nil
	}
	norm, err := normalizeNodeAlertConfig(cfg)
	if err != nil {
		return def, nil
	}
	return norm, nil
}

func (m *Module) saveNodeAlertConfigDB(cfg NodeAlertConfig) error {
	if m.db == nil {
		return localize.Error("error.database_not_initialized")
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return m.db.Save(&store.Setting{Key: nodeAlertsSettingKey, Value: string(data)}).Error
}

func (m *Module) getAlertConfig(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	cfg, err := m.loadNodeAlertConfig()
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, cfg)
}

func (m *Module) saveAlertConfig(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	var in NodeAlertConfig
	if !response.Bind(c, &in) {
		return
	}
	cfg, err := normalizeNodeAlertConfig(in)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	m.alertMu.Lock()
	err = m.saveNodeAlertConfigDB(cfg)
	m.alertMu.Unlock()
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	select {
	case m.alertWake <- struct{}{}:
	default:
	}
	c.Set("panel.auditName", "node-alerts")
	response.OK(c, cfg)
}

type nodeAlertTracker struct {
	offlineNotified  map[string]bool
	expiryNotifiedOn map[string]string
}

func newNodeAlertTracker() *nodeAlertTracker {
	return &nodeAlertTracker{
		offlineNotified:  make(map[string]bool),
		expiryNotifiedOn: make(map[string]string),
	}
}

func (m *Module) triggerAlertCheck(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	cfg, err := m.loadNodeAlertConfig()
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	tracker := newNodeAlertTracker()
	checked, alerted := m.runAlertCycle(c.Request.Context(), cfg, tracker, true)
	response.OK(c, gin.H{"checked": checked, "alertsSent": alerted})
}

func (m *Module) cacheSummary(id string, snap SummarySnapshot) {
	if id == "" || id == localNodeID {
		return
	}
	m.summaryMu.Lock()
	if m.summaryCache == nil {
		m.summaryCache = make(map[string]SummarySnapshot)
	}
	m.summaryCache[id] = snap
	m.summaryMu.Unlock()
}

func (m *Module) cachedSummary(id string) *SummarySnapshot {
	m.summaryMu.RLock()
	snap, ok := m.summaryCache[id]
	m.summaryMu.RUnlock()
	if !ok {
		return nil
	}
	copySnap := snap
	return &copySnap
}

func (m *Module) evictSummary(id string) {
	m.summaryMu.Lock()
	delete(m.summaryCache, id)
	m.summaryMu.Unlock()
}

func (m *Module) wakeRefresh(force bool) {
	if !force {
		m.lastCycleMu.Lock()
		recent := !m.lastCycleAt.IsZero() && time.Since(m.lastCycleAt) < 10*time.Second
		m.lastCycleMu.Unlock()
		if recent {
			return
		}
	}
	select {
	case m.refreshWake <- struct{}{}:
	default:
	}
}

func (m *Module) RunAlertMonitor(ctx context.Context) {
	tracker := newNodeAlertTracker()
	runOnce := func() {
		cfg, err := m.loadNodeAlertConfig()
		if err != nil {
			cfg = defaultNodeAlertConfig()
		}
		m.runAlertCycle(ctx, cfg, tracker, false)
	}
	runOnce()
	for {
		cfg, err := m.loadNodeAlertConfig()
		interval := 30 * time.Second
		if err == nil && cfg.Enabled && cfg.IntervalSeconds >= 60 {
			interval = time.Duration(cfg.IntervalSeconds) * time.Second
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-m.alertWake:
			timer.Stop()
			continue
		case <-m.refreshWake:
			timer.Stop()
			runOnce()
		case <-timer.C:
			runOnce()
		}
	}
}

func (m *Module) runAlertCycle(ctx context.Context, cfg NodeAlertConfig, tracker *nodeAlertTracker, forceCheck bool) (int, int) {
	if m.db == nil {
		return 0, 0
	}
	m.lastCycleMu.Lock()
	m.lastCycleAt = time.Now()
	m.lastCycleMu.Unlock()
	var nodes []Node
	if err := m.db.Order("sort_order ASC, created_at ASC").Find(&nodes).Error; err != nil || len(nodes) == 0 {
		return 0, 0
	}

	alertsSent := 0
	var mu sync.Mutex
	sem := make(chan struct{}, probeConcurrency)
	var wg sync.WaitGroup
	aesKey := m.cfg.Current().AESKey
	now := time.Now().UTC()
	today := now.Format("2006-01-02")

	for _, item := range nodes {
		wg.Add(1)
		go func(n Node) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			nextStatus := statusOffline
			errText := ""
			token, decErr := store.Decrypt(aesKey, n.TokenEnc)
			if decErr != nil {
				m.evictSummary(n.ID)
				nextStatus = statusAuthError
				errText = localize.Chinese.Render(localize.New("error.node_token_decrypt_failed"))
			} else {
				snap, latency, _, status, err := m.probeSummary(ctx, n.Endpoint, token, n.TLSMode, n.CertFingerprint, "zh-CN")
				if err == nil {
					nextStatus = statusOnline
					m.cacheSummary(n.ID, snap)
					_ = m.db.Model(&Node{}).Where("id = ?", n.ID).Updates(map[string]any{
						"last_status":     statusOnline,
						"last_version":    snap.PanelVersion,
						"last_os":         snap.OS,
						"last_latency_ms": latency,
						"last_error":      "",
						"last_seen_at":    &now,
					}).Error
				} else {
					m.evictSummary(n.ID)
					if status != "" {
						nextStatus = status
					}
					errText = response.Summary(localize.Chinese.RenderError(err))
					_ = m.db.Model(&Node{}).Where("id = ?", n.ID).Updates(map[string]any{
						"last_status":     nextStatus,
						"last_latency_ms": latency,
						"last_error":      errText,
					}).Error
				}
			}

			if (cfg.Enabled || forceCheck) && cfg.NotifyOffline && m.alertSender != nil {
				mu.Lock()
				wasNotified := tracker.offlineNotified[n.ID]
				if !wasNotified && n.LastStatus == statusOffline {
					// 若启动时库内已是离线，仅当状态变化或主动触发时补记。
					wasNotified = !forceCheck && n.LastStatus == nextStatus
					if wasNotified {
						tracker.offlineNotified[n.ID] = true
					}
				}
				shouldNotifyOffline := nextStatus != statusOnline && !wasNotified
				shouldNotifyRecover := nextStatus == statusOnline && wasNotified
				if shouldNotifyOffline {
					tracker.offlineNotified[n.ID] = true
				} else if shouldNotifyRecover {
					delete(tracker.offlineNotified, n.ID)
				}
				mu.Unlock()

				if shouldNotifyOffline {
					title := localize.Chinese.Render(localize.New("node.alert.offline_title", n.Name))
					msg := localize.Chinese.Render(localize.New("node.alert.offline_body", n.Name, n.Endpoint, nextStatus, errText))
					if m.alertSender.SendSystemNotice(ctx, "node.offline."+n.ID, cfg.ChannelIDs, title, msg) == nil {
						mu.Lock()
						alertsSent++
						mu.Unlock()
					}
				} else if shouldNotifyRecover {
					title := localize.Chinese.Render(localize.New("node.alert.recovered_title", n.Name))
					msg := localize.Chinese.Render(localize.New("node.alert.recovered_body", n.Name, n.Endpoint))
					if m.alertSender.SendSystemNotice(ctx, "node.recovered."+n.ID, cfg.ChannelIDs, title, msg) == nil {
						mu.Lock()
						alertsSent++
						mu.Unlock()
					}
				}
			}

			if cfg.NotifyExpiry && n.ExpiresAt != nil && m.alertSender != nil {
				daysLeft := int(math.Ceil(n.ExpiresAt.Sub(now).Hours() / 24))
				if daysLeft <= cfg.ExpiryDays {
					mu.Lock()
					alreadyToday := tracker.expiryNotifiedOn[n.ID] == today
					if !alreadyToday {
						tracker.expiryNotifiedOn[n.ID] = today
					}
					mu.Unlock()
					if !alreadyToday {
						title := localize.Chinese.Render(localize.New("node.alert.expiry_title", n.Name))
						var msg string
						if daysLeft < 0 {
							msg = localize.Chinese.Render(localize.New("node.alert.expired_body", n.Name, n.Endpoint, fmt.Sprintf("%d", -daysLeft)))
						} else {
							msg = localize.Chinese.Render(localize.New("node.alert.expiring_body", n.Name, n.Endpoint, fmt.Sprintf("%d", daysLeft), n.ExpiresAt.Format("2006-01-02")))
						}
						if m.alertSender.SendSystemNotice(ctx, "node.expiry."+n.ID, cfg.ChannelIDs, title, msg) == nil {
							mu.Lock()
							alertsSent++
							mu.Unlock()
						}
					}
				}
			}
		}(item)
	}
	wg.Wait()
	return len(nodes), alertsSent
}
