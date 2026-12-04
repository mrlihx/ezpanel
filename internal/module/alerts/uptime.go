package alerts

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	uptimeStatusUp      = "up"
	uptimeStatusDown    = "down"
	uptimeStatusUnknown = "unknown"
	uptimeHistoryLimit  = 500
	uptimeCertCooldown  = 24 * time.Hour
)

type UptimeTarget struct {
	ID              string     `json:"id" gorm:"primaryKey"`
	Name            string     `json:"name"`
	Type            string     `json:"type"`
	Target          string     `json:"target"`
	IntervalSeconds int        `json:"intervalSeconds"`
	TimeoutSeconds  int        `json:"timeoutSeconds"`
	ExpectedStatus  int        `json:"expectedStatus"`
	CertWarnDays    int        `json:"certWarnDays"`
	Enabled         bool       `json:"enabled"`
	ChannelIDs      []string   `json:"channelIds" gorm:"serializer:json"`
	LastStatus      string     `json:"lastStatus"`
	LastLatencyMs   int64      `json:"lastLatencyMs"`
	LastCertDays    *int       `json:"lastCertDays"`
	LastError       string     `json:"lastError"`
	LastCheckedAt   *time.Time `json:"lastCheckedAt"`
	LastCertAlertAt *time.Time `json:"-"`
	CreatedAt       time.Time  `json:"createdAt"`
}

func (UptimeTarget) TableName() string { return "alert_uptime_targets" }

type UptimeCheck struct {
	ID         string    `json:"id" gorm:"primaryKey"`
	TargetID   string    `json:"targetId" gorm:"index"`
	Status     string    `json:"status"`
	StatusCode int       `json:"statusCode"`
	LatencyMs  int64     `json:"latencyMs"`
	CertDays   *int      `json:"certDays"`
	Error      string    `json:"error,omitempty"`
	CheckedAt  time.Time `json:"checkedAt" gorm:"index"`
}

func (UptimeCheck) TableName() string { return "alert_uptime_checks" }

type uptimeInput struct {
	Name            string   `json:"name"`
	Type            string   `json:"type"`
	Target          string   `json:"target"`
	IntervalSeconds int      `json:"intervalSeconds"`
	TimeoutSeconds  int      `json:"timeoutSeconds"`
	ExpectedStatus  int      `json:"expectedStatus"`
	CertWarnDays    int      `json:"certWarnDays"`
	Enabled         *bool    `json:"enabled"`
	ChannelIDs      []string `json:"channelIds"`
}

func (in *uptimeInput) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 128 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 {
		return errors.New("请输入 1 至 128 个字符的名称")
	}
	in.Type = strings.ToLower(strings.TrimSpace(in.Type))
	if !slices.Contains([]string{"http", "tcp", "ping"}, in.Type) {
		return errors.New("拨测类型须为 http、tcp 或 ping")
	}
	in.Target = strings.TrimSpace(in.Target)
	if in.Target == "" || len(in.Target) > 512 || strings.IndexFunc(in.Target, unicode.IsControl) >= 0 {
		return errors.New("请输入有效的拨测目标")
	}
	switch in.Type {
	case "http":
		u, err := url.Parse(in.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("HTTP 拨测目标须为有效的 http:// 或 https:// 地址")
		}
	case "tcp":
		host, portStr, err := net.SplitHostPort(in.Target)
		if err != nil || host == "" {
			return errors.New("TCP 拨测目标须为 host:port 格式")
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return errors.New("TCP 端口须在 1 至 65535 之间")
		}
	case "ping":
		if !validUptimeHost(in.Target) {
			return errors.New("Ping 拨测目标须为有效的主机名或 IP")
		}
	}
	if in.IntervalSeconds == 0 {
		in.IntervalSeconds = 60
	}
	if in.IntervalSeconds < 15 || in.IntervalSeconds > 86400 {
		return errors.New("检测间隔须在 15 至 86400 秒之间")
	}
	if in.TimeoutSeconds == 0 {
		in.TimeoutSeconds = 10
	}
	if in.TimeoutSeconds < 1 || in.TimeoutSeconds > 60 {
		return errors.New("超时时间须在 1 至 60 秒之间")
	}
	if in.Type == "http" {
		if in.ExpectedStatus != 0 && (in.ExpectedStatus < 100 || in.ExpectedStatus > 599) {
			return errors.New("期望状态码须为 0 或 100 至 599")
		}
		if in.CertWarnDays < 0 || in.CertWarnDays > 365 {
			return errors.New("证书到期预警天数须在 0 至 365 天之间")
		}
	} else {
		in.ExpectedStatus = 0
		in.CertWarnDays = 0
	}
	if in.ChannelIDs == nil {
		in.ChannelIDs = []string{}
	}
	slices.Sort(in.ChannelIDs)
	in.ChannelIDs = slices.Compact(in.ChannelIDs)
	return nil
}

func (m *Module) initUptime() {
	if m.db == nil {
		return
	}
	_ = m.db.AutoMigrate(&UptimeTarget{}, &UptimeCheck{})
	m.uptimeOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		m.uptimeCancel = cancel
		go m.runUptimeLoop(ctx)
	})
}

func (m *Module) StopUptime() {
	if m.uptimeCancel != nil {
		m.uptimeCancel()
	}
}

func (m *Module) runUptimeLoop(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := m.checkDueUptime(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("可用性拨测任务执行失败", "error", err)
			}
		}
	}
}

func (m *Module) checkDueUptime(ctx context.Context) error {
	if m.db == nil {
		return nil
	}
	var targets []UptimeTarget
	if err := m.db.WithContext(ctx).Where("enabled = ?", true).Find(&targets).Error; err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, t := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		interval := time.Duration(max(t.IntervalSeconds, 15)) * time.Second
		if t.LastCheckedAt != nil && now.Sub(*t.LastCheckedAt) < interval {
			continue
		}
		if _, err := m.executeUptimeCheck(ctx, t); err != nil && ctx.Err() == nil {
			slog.Warn("拨测目标检查失败", "target", t.ID, "error", err)
		}
	}
	return nil
}

type probeOutcome struct {
	Status     string
	StatusCode int
	LatencyMs  int64
	CertDays   *int
	ErrMsg     string
}

func validUptimeHost(value string) bool {
	if _, err := netip.ParseAddr(value); err == nil {
		return true
	}
	host := strings.TrimSuffix(value, ".")
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return true
}

func (m *Module) probeUptimeTarget(ctx context.Context, t UptimeTarget) probeOutcome {
	timeout := time.Duration(max(t.TimeoutSeconds, 1)) * time.Second
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()

	switch t.Type {
	case "http":
		client := &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				DialContext:         m.dialDelivery,
				DisableKeepAlives:   true,
				TLSHandshakeTimeout: timeout,
				TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			},
		}
		req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, t.Target, nil)
		if err != nil {
			return probeOutcome{Status: uptimeStatusDown, LatencyMs: time.Since(start).Milliseconds(), ErrMsg: err.Error()}
		}
		req.Header.Set("User-Agent", "ezpanel-uptime/1.0")
		res, err := client.Do(req)
		latency := time.Since(start).Milliseconds()
		if err != nil {
			return probeOutcome{Status: uptimeStatusDown, LatencyMs: latency, ErrMsg: response.Summary(err.Error())}
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		res.Body.Close()

		var certDays *int
		if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
			days := int(time.Until(res.TLS.PeerCertificates[0].NotAfter).Hours() / 24)
			certDays = &days
		}
		ok := false
		if t.ExpectedStatus > 0 {
			ok = res.StatusCode == t.ExpectedStatus
		} else {
			ok = res.StatusCode >= 200 && res.StatusCode < 400
		}
		if !ok {
			return probeOutcome{
				Status:     uptimeStatusDown,
				StatusCode: res.StatusCode,
				LatencyMs:  latency,
				CertDays:   certDays,
				ErrMsg:     fmt.Sprintf("HTTP 状态码异常：%d", res.StatusCode),
			}
		}
		return probeOutcome{
			Status:     uptimeStatusUp,
			StatusCode: res.StatusCode,
			LatencyMs:  latency,
			CertDays:   certDays,
		}

	case "tcp":
		conn, err := m.dialDelivery(probeCtx, "tcp", t.Target)
		latency := time.Since(start).Milliseconds()
		if err != nil {
			return probeOutcome{Status: uptimeStatusDown, LatencyMs: latency, ErrMsg: response.Summary(err.Error())}
		}
		_ = conn.Close()
		return probeOutcome{Status: uptimeStatusUp, LatencyMs: latency}

	case "ping":
		// 存量目标也执行同样的限制，避免启用前遗留的无效目标被解释成参数。
		if !validUptimeHost(t.Target) {
			return probeOutcome{Status: uptimeStatusDown, ErrMsg: "无效的 Ping 主机名或 IP"}
		}
		args := []string{"-c", "1", "-W", strconv.Itoa(max(t.TimeoutSeconds, 1)), "--", t.Target}
		if runtime.GOOS == "darwin" {
			args = []string{"-c", "1", "-t", strconv.Itoa(max(t.TimeoutSeconds, 1)), "--", t.Target}
		}
		cmd := exec.CommandContext(probeCtx, "ping", args...)
		out, err := cmd.CombinedOutput()
		latency := time.Since(start).Milliseconds()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return probeOutcome{Status: uptimeStatusDown, LatencyMs: latency, ErrMsg: response.Summary(msg)}
		}
		return probeOutcome{Status: uptimeStatusUp, LatencyMs: latency}

	default:
		return probeOutcome{Status: uptimeStatusDown, LatencyMs: 0, ErrMsg: "不支持的拨测类型"}
	}
}

func (m *Module) executeUptimeCheck(ctx context.Context, t UptimeTarget) (UptimeCheck, error) {
	outcome := m.probeUptimeTarget(ctx, t)
	now := time.Now().UTC()
	check := UptimeCheck{
		ID:         store.ID(),
		TargetID:   t.ID,
		Status:     outcome.Status,
		StatusCode: outcome.StatusCode,
		LatencyMs:  outcome.LatencyMs,
		CertDays:   outcome.CertDays,
		Error:      outcome.ErrMsg,
		CheckedAt:  now,
	}
	if err := m.db.WithContext(ctx).Create(&check).Error; err != nil {
		return check, err
	}
	// Keep only the latest 500 checks per target.
	var staleIDs []string
	_ = m.db.WithContext(ctx).Model(&UptimeCheck{}).
		Where("target_id = ?", t.ID).
		Order("checked_at DESC, id DESC").
		Offset(uptimeHistoryLimit).
		Pluck("id", &staleIDs).Error
	if len(staleIDs) > 0 {
		_ = m.db.WithContext(ctx).Where("id IN ?", staleIDs).Delete(&UptimeCheck{}).Error
	}

	updates := map[string]any{
		"last_status":     outcome.Status,
		"last_latency_ms": outcome.LatencyMs,
		"last_cert_days":  outcome.CertDays,
		"last_error":      outcome.ErrMsg,
		"last_checked_at": now,
	}

	prevStatus := t.LastStatus
	ruleID := "uptime:" + t.ID
	if prevStatus == uptimeStatusUp && outcome.Status == uptimeStatusDown {
		title := fmt.Sprintf("可用性告警：%s 离线", t.Name)
		msg := fmt.Sprintf("拨测目标 %s (%s) 检测失败：%s", t.Name, t.Target, outcome.ErrMsg)
		_ = m.SendSystemNotice(ctx, ruleID, t.ChannelIDs, title, msg)
	} else if prevStatus == uptimeStatusDown && outcome.Status == uptimeStatusUp {
		title := fmt.Sprintf("可用性恢复：%s 已上线", t.Name)
		msg := fmt.Sprintf("拨测目标 %s (%s) 已恢复正常，延迟 %dms", t.Name, t.Target, outcome.LatencyMs)
		_ = m.SendSystemNotice(ctx, ruleID, t.ChannelIDs, title, msg)
	}

	if outcome.CertDays != nil && t.CertWarnDays > 0 && *outcome.CertDays <= t.CertWarnDays {
		if t.LastCertAlertAt == nil || now.Sub(*t.LastCertAlertAt) >= uptimeCertCooldown {
			title := fmt.Sprintf("TLS 证书到期预警：%s", t.Name)
			msg := fmt.Sprintf("拨测目标 %s (%s) 的 TLS 证书剩余有效期仅 %d 天（预警阈值 %d 天）", t.Name, t.Target, *outcome.CertDays, t.CertWarnDays)
			_ = m.SendSystemNotice(ctx, ruleID, t.ChannelIDs, title, msg)
			updates["last_cert_alert_at"] = now
		}
	}

	if err := m.db.WithContext(ctx).Model(&UptimeTarget{}).Where("id = ?", t.ID).Updates(updates).Error; err != nil {
		return check, err
	}
	return check, nil
}

func (m *Module) uptimeRoutes(group *gin.RouterGroup) {
	u := group.Group("/api/alerts/uptime")
	u.GET("", m.listUptimeTargets)
	u.POST("", m.saveUptimeTarget)
	u.PUT("/:id", m.saveUptimeTarget)
	u.DELETE("/:id", m.deleteUptimeTarget)
	u.POST("/:id/check", m.checkUptimeTargetNow)
	u.GET("/:id/history", m.uptimeTargetHistory)
}

func (m *Module) listUptimeTargets(c *gin.Context) {
	rows := []UptimeTarget{}
	query := m.db.WithContext(c.Request.Context()).Model(&UptimeTarget{})
	var total int64
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, 100, 20)
		if !ok {
			return
		}
		if query.Count(&total).Error != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		query = query.Offset((page - 1) * size).Limit(size)
	}
	if err := query.Order("created_at DESC, id DESC").Find(&rows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	for i := range rows {
		if rows[i].ChannelIDs == nil {
			rows[i].ChannelIDs = []string{}
		}
	}
	response.OK(c, gin.H{"list": rows, "total": max(total, int64(len(rows)))})
}

func (m *Module) saveUptimeTarget(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in uptimeInput
	if !response.Bind(c, &in) {
		return
	}
	if err := in.validate(); err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	id := c.Param("id")
	db := m.db.WithContext(c.Request.Context())
	if id == "" {
		row := UptimeTarget{
			ID:              store.ID(),
			Name:            in.Name,
			Type:            in.Type,
			Target:          in.Target,
			IntervalSeconds: in.IntervalSeconds,
			TimeoutSeconds:  in.TimeoutSeconds,
			ExpectedStatus:  in.ExpectedStatus,
			CertWarnDays:    in.CertWarnDays,
			Enabled:         enabled,
			ChannelIDs:      in.ChannelIDs,
			LastStatus:      uptimeStatusUnknown,
			CreatedAt:       time.Now().UTC(),
		}
		if err := db.Create(&row).Error; err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		response.OK(c, row)
		return
	}

	var existing UptimeTarget
	if err := db.First(&existing, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "拨测目标不存在")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	existing.Name = in.Name
	existing.Type = in.Type
	existing.Target = in.Target
	existing.IntervalSeconds = in.IntervalSeconds
	existing.TimeoutSeconds = in.TimeoutSeconds
	existing.ExpectedStatus = in.ExpectedStatus
	existing.CertWarnDays = in.CertWarnDays
	existing.Enabled = enabled
	existing.ChannelIDs = in.ChannelIDs
	if err := db.Save(&existing).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, existing)
}

func (m *Module) deleteUptimeTarget(c *gin.Context) {
	id := c.Param("id")
	db := m.db.WithContext(c.Request.Context())
	var target UptimeTarget
	if err := db.First(&target, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "拨测目标不存在")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("target_id = ?", id).Delete(&UptimeCheck{}).Error; err != nil {
			return err
		}
		return tx.Delete(&target).Error
	}); err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, nil)
}

func (m *Module) checkUptimeTargetNow(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	id := c.Param("id")
	var target UptimeTarget
	if err := m.db.WithContext(c.Request.Context()).First(&target, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "拨测目标不存在")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	check, err := m.executeUptimeCheck(c.Request.Context(), target)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, check)
}

func (m *Module) uptimeTargetHistory(c *gin.Context) {
	id := c.Param("id")
	query := m.db.WithContext(c.Request.Context()).Model(&UptimeCheck{}).Where("target_id = ?", id)
	rows := []UptimeCheck{}
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, uptimeHistoryLimit, 20)
		if !ok {
			return
		}
		var total int64
		if query.Count(&total).Error != nil || query.Order("checked_at DESC, id DESC").Offset((page-1)*size).Limit(size).Find(&rows).Error != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		response.OK(c, gin.H{"list": rows, "total": total})
		return
	}
	limit := 100
	if raw := c.Query("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= uptimeHistoryLimit {
			limit = n
		}
	}
	if err := query.
		Order("checked_at DESC, id DESC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, gin.H{"list": rows})
}
