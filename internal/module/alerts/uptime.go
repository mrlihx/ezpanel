package alerts

import (
	"context"
	"crypto/tls"
	"errors"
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
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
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
		return localize.Error("error.please_enter_a_name_for_1_to")
	}
	in.Type = strings.ToLower(strings.TrimSpace(in.Type))
	if !slices.Contains([]string{"http", "tcp", "ping"}, in.Type) {
		return localize.Error("error.the_dial_type_should_be_http_tcp")
	}
	in.Target = strings.TrimSpace(in.Target)
	if in.Target == "" || len(in.Target) > 512 || strings.IndexFunc(in.Target, unicode.IsControl) >= 0 {
		return localize.Error("error.please_enter_a_valid_dial_target")
	}
	switch in.Type {
	case "http":
		u, err := url.Parse(in.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return localize.Error("error.enter_a_valid_http_or_https_url")
		}
	case "tcp":
		host, portStr, err := net.SplitHostPort(in.Target)
		if err != nil || host == "" {
			return localize.Error("error.tcp_dial_target_must_be_host_port")
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return localize.Error("error.tcp_port_must_be_between_1_and")
		}
	case "ping":
		if !validUptimeHost(in.Target) {
			return localize.Error("error.ping_dial_target_must_be_a_valid")
		}
	}
	if in.IntervalSeconds == 0 {
		in.IntervalSeconds = 60
	}
	if in.IntervalSeconds < 15 || in.IntervalSeconds > 86400 {
		return localize.Error("error.the_detection_interval_must_be_between_15")
	}
	if in.TimeoutSeconds == 0 {
		in.TimeoutSeconds = 10
	}
	if in.TimeoutSeconds < 1 || in.TimeoutSeconds > 60 {
		return localize.Error("error.timeout_must_be_between_1_and_60")
	}
	if in.Type == "http" {
		if in.ExpectedStatus != 0 && (in.ExpectedStatus < 100 || in.ExpectedStatus > 599) {
			return localize.Error("error.the_desired_status_code_must_be_0")
		}
		if in.CertWarnDays < 0 || in.CertWarnDays > 365 {
			return localize.Error("error.early_warning_days_for_certificate_expiry_must")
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
		m.uptimeDone = make(chan struct{})
		go func() {
			defer close(m.uptimeDone)
			m.runUptimeLoop(ctx)
		}()
	})
}

func (m *Module) StopUptime() {
	if m.uptimeCancel != nil {
		m.uptimeCancel()
		<-m.uptimeDone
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
				slog.Warn("runtime.availability_check_failed", "error", err)
			}
		}
	}
}

func (m *Module) checkDueUptime(ctx context.Context) error {
	if m.db == nil {
		return nil
	}
	var ids []string
	now := time.Now().UTC()
	if err := m.db.WithContext(ctx).Model(&UptimeTarget{}).
		Where("enabled = ?", true).Order("last_checked_at, id").Pluck("id", &ids).Error; err != nil {
		return err
	}
	const concurrency = 4
	jobs := make(chan string)
	var workers sync.WaitGroup
	for range min(concurrency, len(ids)) {
		workers.Go(func() {
			for id := range jobs {
				if ctx.Err() != nil {
					return
				}
				if _, err := m.runUptimeCheck(ctx, id, &now); err != nil &&
					!errors.Is(err, errUptimeBusy) && !errors.Is(err, gorm.ErrRecordNotFound) && ctx.Err() == nil {
					slog.Warn("runtime.could_not_check_the_target", "target", id, "error", err)
				}
			}
		})
	}
	defer workers.Wait()
	defer close(jobs)
	for _, id := range ids {
		select {
		case jobs <- id:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

var errUptimeBusy = localize.Error("uptime.check_in_progress")

func (m *Module) runUptimeCheck(ctx context.Context, id string, dueBefore *time.Time) (UptimeCheck, error) {
	if _, busy := m.uptimeActive.LoadOrStore(id, struct{}{}); busy {
		return UptimeCheck{}, errUptimeBusy
	}
	defer m.uptimeActive.Delete(id)
	var target UptimeTarget
	if err := m.db.WithContext(ctx).First(&target, "id = ?", id).Error; err != nil {
		return UptimeCheck{}, err
	}
	if dueBefore != nil {
		interval := time.Duration(max(target.IntervalSeconds, 15)) * time.Second
		if !target.Enabled || target.LastCheckedAt != nil && dueBefore.Sub(*target.LastCheckedAt) < interval {
			return UptimeCheck{}, nil
		}
	}
	return m.executeUptimeCheck(ctx, target)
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
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return localize.Error("error.redirecting_more_than_five_times")
				}
				if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
					return localize.Error("error.only_supports_http_or_https_addresses")
				}
				return nil
			},
		}
		defer client.CloseIdleConnections()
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
				ErrMsg:     localize.Encode(localize.New("uptime.unexpected_http_status", res.StatusCode)),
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
			return probeOutcome{Status: uptimeStatusDown, ErrMsg: localize.Encode(localize.New("uptime.invalid_ping_host"))}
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
		return probeOutcome{Status: uptimeStatusDown, LatencyMs: 0, ErrMsg: localize.Encode(localize.New("uptime.unsupported_probe"))}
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
	updates := map[string]any{
		"last_status": outcome.Status, "last_latency_ms": outcome.LatencyMs,
		"last_cert_days": outcome.CertDays, "last_error": outcome.ErrMsg, "last_checked_at": now,
	}
	certAlert := outcome.CertDays != nil && t.CertWarnDays > 0 && *outcome.CertDays <= t.CertWarnDays &&
		(t.LastCertAlertAt == nil || now.Sub(*t.LastCertAlertAt) >= uptimeCertCooldown)
	if certAlert {
		updates["last_cert_alert_at"] = now
	}
	if err := m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&UptimeTarget{}).Where("id = ?", t.ID).Updates(updates).Error; err != nil {
			return err
		}
		if err := tx.Create(&check).Error; err != nil {
			return err
		}
		if check.CheckedAt.Unix()%16 == 0 {
			cutoff := now.AddDate(0, 0, -7)
			if err := tx.Where("target_id = ? AND checked_at < ?", t.ID, cutoff).Delete(&UptimeCheck{}).Error; err != nil {
				return err
			}
			stale := tx.Model(&UptimeCheck{}).Select("id").Where("target_id = ?", t.ID).
				Order("checked_at DESC, id DESC").Offset(uptimeHistoryLimit)
			return tx.Where("id IN (?)", stale).Delete(&UptimeCheck{}).Error
		}
		return nil
	}); err != nil {
		return check, err
	}
	locale := m.noticeLocale(ctx)
	ctx = localize.WithLocale(ctx, locale)
	ruleID := "uptime:" + t.ID
	if t.LastStatus == uptimeStatusUp && outcome.Status == uptimeStatusDown {
		title := locale.Render(localize.New("uptime.down_title", t.Name))
		msg := locale.Render(localize.New("uptime.down", t.Name, t.Target, localize.StoredArgument(outcome.ErrMsg)))
		_ = m.SendSystemNotice(ctx, ruleID, t.ChannelIDs, title, msg)
	} else if t.LastStatus == uptimeStatusDown && outcome.Status == uptimeStatusUp {
		title := locale.Render(localize.New("uptime.up_title", t.Name))
		msg := locale.Render(localize.New("uptime.up", t.Name, t.Target, outcome.LatencyMs))
		_ = m.SendSystemNotice(ctx, ruleID, t.ChannelIDs, title, msg)
	}
	if certAlert {
		title := locale.Render(localize.New("uptime.cert_title", t.Name))
		msg := locale.Render(localize.New("uptime.cert_expiry", t.Name, t.Target, *outcome.CertDays, t.CertWarnDays))
		_ = m.SendSystemNotice(ctx, ruleID, t.ChannelIDs, title, msg)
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
	locale := localize.FromRequest(c.Request)
	for i := range rows {
		rows[i].LastError = locale.Record(rows[i].LastError)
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
		response.FailError(c, response.Invalid, err)
		return
	}
	c.Set("panel.auditName", in.Name+" ("+in.Target+")")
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

	if _, busy := m.uptimeActive.LoadOrStore(id, struct{}{}); busy {
		response.FailError(c, response.Conflict, errUptimeBusy)
		return
	}
	defer m.uptimeActive.Delete(id)

	var existing UptimeTarget
	if err := db.First(&existing, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.availability_check_target_not_found")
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
	existing.LastError = localize.FromRequest(c.Request).Record(existing.LastError)
	response.OK(c, existing)
}

func (m *Module) deleteUptimeTarget(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	id := c.Param("id")
	if _, busy := m.uptimeActive.LoadOrStore(id, struct{}{}); busy {
		response.FailError(c, response.Conflict, errUptimeBusy)
		return
	}
	defer m.uptimeActive.Delete(id)

	db := m.db.WithContext(c.Request.Context())
	var target UptimeTarget
	if err := db.First(&target, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.availability_check_target_not_found")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditName", target.Name+" ("+target.Target+")")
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
	var target UptimeTarget
	if err := m.db.WithContext(c.Request.Context()).Select("name", "target").First(&target, "id = ?", c.Param("id")).Error; err == nil && target.Name != "" {
		c.Set("panel.auditName", target.Name+" ("+target.Target+")")
	}
	check, err := m.runUptimeCheck(c.Request.Context(), c.Param("id"), nil)
	if err != nil {
		switch {
		case errors.Is(err, errUptimeBusy):
			response.FailError(c, response.Conflict, err)
		case errors.Is(err, gorm.ErrRecordNotFound):
			response.FailEvent(c, response.NotFound, "api.availability_check_target_not_found")
		default:
			response.Fail(c, response.Internal, "")
		}
		return
	}
	check.Error = localize.FromRequest(c.Request).Record(check.Error)
	response.OK(c, check)
}

func (m *Module) uptimeTargetHistory(c *gin.Context) {
	id := c.Param("id")
	query := m.db.WithContext(c.Request.Context()).Model(&UptimeCheck{}).Where("target_id = ?", id)
	rows := []UptimeCheck{}
	locale := localize.FromRequest(c.Request)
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
		for i := range rows {
			rows[i].Error = locale.Record(rows[i].Error)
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
	for i := range rows {
		rows[i].Error = locale.Record(rows[i].Error)
	}
	response.OK(c, gin.H{"list": rows})
}
