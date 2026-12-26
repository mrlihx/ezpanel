package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type target struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type PluginCheck struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type PluginChecks interface {
	MonitorChecks(context.Context) ([]PluginCheck, error)
	RunMonitorCheck(context.Context, string) (name, problem string, err error)
}

func (m *Module) SetPluginChecks(checks PluginChecks) { m.checks = checks }

var projectTypes = pkgmgr.ProjectRuntimes()
var databaseTypes = []string{"mysql", "postgresql", "mongodb", "redis", "memcached"}

func (m *Module) targets(c *gin.Context) {
	ctx := c.Request.Context()
	db := m.db.WithContext(ctx)
	rows := []target{}
	var err error
	switch c.Query("kind") {
	case "service":
		for _, app := range m.packages.Catalog(ctx) {
			if !pkgmgr.IsDatabaseContainer(app.ID) && app.Installed && app.Running != nil {
				rows = append(rows, target{ID: app.ID, Name: app.Name})
			}
		}
		for _, engine := range databaseTypes {
			instances, scanErr := m.packages.DatabaseInstances(ctx, engine)
			if scanErr != nil {
				continue
			}
			for _, instance := range instances {
				rows = append(rows, target{ID: engine + "/" + instance.ID, Name: pkgmgr.Name(engine) + " · " + instance.Name})
			}
		}
	case "project":
		err = db.Model(&store.Website{}).Select("id, name").Where("project_type IN ?", projectTypes).Order("name, id").Find(&rows).Error
	case "certificate":
		var sites []store.Website
		err = db.Select("id", "name", "certificate_id", "ssl_bindings").
			Where("ssl_enabled = ?", true).Order("name, id").Find(&sites).Error
		for _, site := range sites {
			if site.CertificateID != "" {
				rows = append(rows, target{ID: site.ID, Name: localize.Encode(localize.New("alert.target.primary_cert", site.Name))})
			}
			for _, binding := range site.SSLBindings {
				rows = append(rows, target{
					ID:   site.ID + "/" + binding.ID,
					Name: site.Name + " · " + strings.Join(binding.Domains, "、"),
				})
			}
		}
		if err == nil {
			var certificates []store.Certificate
			err = db.Select("id", "domains").Order("created_at DESC, id DESC").Find(&certificates).Error
			for _, cert := range certificates {
				var domains []string
				_ = json.Unmarshal([]byte(cert.Domains), &domains)
				name := strings.Join(domains, " · ")
				if strings.TrimSpace(name) == "" {
					name = cert.ID
				}
				rows = append(rows, target{ID: "folder:" + cert.ID, Name: name})
			}
		}
	case "plugin":
		if m.checks != nil {
			var checks []PluginCheck
			checks, err = m.checks.MonitorChecks(ctx)
			for _, check := range checks {
				rows = append(rows, target(check))
			}
		}
	case "resource", "docker", "port", "bandwidth", "ssh_bruteforce":
		rows, err = m.extendedTargets(ctx, c.Query("kind"))
	default:
		response.FailEvent(c, response.Invalid, "api.the_type_of_alarm_is_invalid")
		return
	}
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	locale := localize.FromRequest(c.Request)
	for i := range rows {
		rows[i].Name = locale.Record(rows[i].Name)
	}
	response.OK(c, gin.H{"list": rows})
}

func (m *Module) checkTarget(ctx context.Context, in RuleInput, now time.Time) (name, problem string, err error) {
	switch in.Kind {
	case "service":
		if engine, id, ok := strings.Cut(in.Target, "/"); ok {
			instance, err := m.packages.DatabaseInstance(ctx, engine, id)
			if err != nil || instance.ID == "" {
				return "", "", localize.Error("error.could_not_read_the_status_of_the")
			}
			name = pkgmgr.Name(engine) + " · " + instance.Name
			if !instance.Running {
				problem = localize.Encode(localize.New("alert.problem.service_stopped", name))
			}
			return name, problem, nil
		}
		app, err := m.packages.Status(ctx, in.Target)
		if err != nil || !app.Installed || app.Running == nil {
			return "", "", localize.Error("error.could_not_read_the_current_status_of")
		}
		if !*app.Running {
			problem = localize.Encode(localize.New("alert.problem.service_stopped", app.Name))
		}
		return app.Name, problem, nil
	case "project":
		var row store.Website
		if err := m.db.WithContext(ctx).Select("id, name").Where("id = ? AND project_type IN ?", in.Target, projectTypes).Take(&row).Error; err != nil {
			return "", "", localize.Error("error.could_not_read_selected_item")
		}
		service, err := m.packages.ProjectService(ctx, row.ID)
		if err != nil {
			return "", "", localize.Error("error.could_not_read_run_state_of_selected")
		}
		if !service.Running {
			problem = localize.Encode(localize.New("alert.problem.service_stopped", row.Name))
		}
		return row.Name, problem, nil
	case "certificate":
		name, notAfter, err := certificateAlertTarget(m.db.WithContext(ctx), in.Target)
		if err != nil {
			return "", "", err
		}
		if !notAfter.After(now.Add(time.Duration(in.Days) * 24 * time.Hour)) {
			problem = localize.Encode(localize.New("alert.problem.cert_expiry", name, notAfter.Format(time.RFC3339)))
		}
		return name, problem, nil
	case "plugin":
		if m.checks != nil {
			return m.checks.RunMonitorCheck(ctx, in.Target)
		}
		return "", "", localize.Error("error.unconfigured_plugin_detection")
	case "resource", "docker", "port", "bandwidth", "ssh_bruteforce":
		return m.checkExtendedTarget(ctx, in)
	default:
		return "", "", localize.Error("error.the_type_of_alarm_is_invalid")
	}
}

type pendingDelivery struct {
	ID          string
	RuleID      string
	ChannelID   string
	ChannelName string
	Kind        string
	Title       string
	Message     string
	CreatedAt   time.Time
}

func (pendingDelivery) TableName() string { return "alert_delivery_queue" }

func (m *Module) Run(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.runDelivery(ctx)
	}()
	defer func() { <-done }()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		if err := m.checkDue(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("runtime.the_alarm_check_failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Module) checkDue(ctx context.Context) error {
	var rules []rule
	if err := m.db.WithContext(ctx).Where("enabled = ? AND next_check_at <= ?", true, time.Now().UTC()).Order("next_check_at, id").Limit(20).Find(&rules).Error; err != nil {
		return err
	}
	zone := time.Local
	if tz := m.cfg.Current().Timezone; tz != "" {
		if loaded, err := time.LoadLocation(tz); err == nil {
			zone = loaded
		}
	}
	for _, row := range rules {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		now := time.Now().UTC()
		if err := m.checkRule(ctx, row, now, now.In(zone).Format(time.DateOnly)); err != nil {
			slog.Warn("runtime.the_alarm_mission_failed", "rule", row.ID, "error", err)
		}
	}
	return nil
}

func (m *Module) checkRule(ctx context.Context, row rule, now time.Time, date string) error {
	probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	name, problem, probeErr := m.checkTarget(probeCtx, row.RuleInput, now)
	cancel()
	updates := map[string]any{
		"state": "normal", "last_checked_at": now, "next_check_at": now.Add(time.Duration(row.IntervalSeconds) * time.Second),
	}
	if probeErr != nil {
		updates["state"] = "error"
	} else {
		updates["target_name"] = name
		if problem != "" {
			updates["state"] = "triggered"
		}
	}
	if row.SentDate != date {
		row.SentToday = 0
	}
	canNotify := problem != "" && row.SentToday < row.MaxDaily
	if row.Kind == "certificate" && m.certNotifyAfterHour > 0 {
		zone := time.Local
		if tz := m.cfg.Current().Timezone; tz != "" {
			if loaded, err := time.LoadLocation(tz); err == nil {
				zone = loaded
			}
		}
		localNow := now.In(zone)
		todayTarget := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), m.certNotifyAfterHour, 0, 0, 0, zone)
		if localNow.Hour() < m.certNotifyAfterHour {
			canNotify = false
			updates["next_check_at"] = todayTarget.UTC()
		} else if probeErr == nil {
			// SSL 证书到期提醒每天 09:00 检测一次，当天检测完成后直接排到次日 09:00。
			updates["next_check_at"] = todayTarget.AddDate(0, 0, 1).UTC()
		}
	}
	var channels []channel
	db := m.db.WithContext(ctx)
	if canNotify {
		selected := db.Model(&ruleChannel{}).Select("channel_id").Where("rule_id = ?", row.ID)
		if err := db.Where("enabled = ? AND id IN (?)", true, selected).Order("id").Find(&channels).Error; err != nil {
			return err
		}
		if len(channels) > 0 {
			updates["sent_date"] = date
			updates["sent_today"] = row.SentToday + 1
		}
	}
	// 检测进度、每日额度和待投递记录一起提交。
	return db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&rule{}).Where("id = ? AND enabled = ? AND updated_at = ?", row.ID, true, row.UpdatedAt).UpdateColumns(updates)
		if result.Error != nil || result.RowsAffected == 0 || len(channels) == 0 {
			return result.Error
		}
		queue := make([]pendingDelivery, 0, len(channels))
		for _, item := range channels {
			queue = append(queue, pendingDelivery{
				ID: store.ID(), RuleID: row.ID, ChannelID: item.ID, ChannelName: item.Name,
				Kind: item.Kind, Title: row.Title, Message: problem, CreatedAt: now,
			})
		}
		return tx.CreateInBatches(queue, 100).Error
	})
}

const deliveryWorkers = 4

func (m *Module) runDelivery(ctx context.Context) {
	type completion struct {
		id  string
		err error
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	done := make(chan completion, deliveryWorkers)
	active := make(map[string]bool, deliveryWorkers)
	retry := false
	for ctx.Err() == nil {
		if !retry && len(active) < deliveryWorkers {
			inFlight := make([]string, 0, len(active))
			for id := range active {
				inFlight = append(inFlight, id)
			}
			rows, err := m.queuedDeliveries(ctx, deliveryWorkers-len(active), inFlight)
			if err != nil && ctx.Err() == nil {
				slog.Warn("runtime.failed_to_read_pending_delivery", "error", err)
			}
			for _, row := range rows {
				active[row.ID] = true
				go func() { done <- completion{row.ID, m.deliverQueued(ctx, row)} }()
			}
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
			retry = false
		case result := <-done:
			delete(active, result.id)
			if result.err != nil {
				retry = true
				slog.Warn("runtime.failed_to_record_the_delivery_of_the", "id", result.id, "error", result.err)
			}
		}
	}
	for range len(active) {
		<-done
	}
}

func (m *Module) queuedDeliveries(ctx context.Context, limit int, inFlight []string) ([]pendingDelivery, error) {
	var rows []pendingDelivery
	query := m.db.WithContext(ctx).Order("created_at, id").Limit(limit)
	if len(inFlight) > 0 {
		query = query.Where("id NOT IN ?", inFlight)
	}
	err := query.Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *Module) deliverQueued(ctx context.Context, row pendingDelivery) error {
	if ctx.Err() != nil {
		return nil
	}
	var item channel
	sendErr := m.db.WithContext(ctx).First(&item, "id = ?", row.ChannelID).Error
	switch {
	case errors.Is(sendErr, gorm.ErrRecordNotFound), sendErr == nil && !item.Enabled:
		sendErr = localize.Error("error.the_alarm_channel_is_disabled_or_deleted")
	case sendErr != nil:
		return sendErr
	default:
		sendErr = m.send(ctx, item, row.Title, row.Message)
	}
	// 已开始的投递在关闭时也保留结果，避免启动后重复发送。
	return m.db.Transaction(func(tx *gorm.DB) error {
		log := deliveryResult(row.RuleID, row.Title, channel{Name: row.ChannelName, Kind: row.Kind}, sendErr)
		if err := tx.Create(log).Error; err != nil {
			return err
		}
		return tx.Delete(&row).Error
	})
}

// 保留旧站点级规则，同时允许新规则跟踪单个绑定而不依赖证书 ID。
func certificateAlertTarget(db *gorm.DB, targetID string) (string, time.Time, error) {
	if id, ok := strings.CutPrefix(targetID, "folder:"); ok {
		var cert store.Certificate
		if err := db.Select("domains", "not_after").Take(&cert, "id = ?", id).Error; err != nil {
			return "", time.Time{}, err
		}
		var domains []string
		_ = json.Unmarshal([]byte(cert.Domains), &domains)
		return strings.Join(domains, " · "), cert.NotAfter, nil
	}
	siteID, bindingID, hasBinding := strings.Cut(targetID, "/")
	var site store.Website
	missing := localize.Error("error.site_not_enabled_for_detectable_https_certificates")
	if err := db.Select("id", "name", "certificate_id", "ssl_bindings").
		Where("id = ? AND ssl_enabled = ?", siteID, true).Take(&site).Error; err != nil {
		return "", time.Time{}, missing
	}
	var bindingExpiry time.Time
	if hasBinding {
		index := slices.IndexFunc(site.SSLBindings, func(binding store.SSLBinding) bool {
			return binding.ID == bindingID
		})
		if index >= 0 {
			binding := site.SSLBindings[index]
			site.Name += " · " + strings.Join(binding.Domains, "、")
			bindingExpiry = binding.ExpireAt
			site.CertificateID = binding.CertificateID
		} else if bindingID != "legacy" || len(site.SSLBindings) != 0 {
			return "", time.Time{}, missing
		}
	}

	var cert store.Certificate
	if site.CertificateID != "" {
		if err := db.Select("not_after").Take(&cert, "id = ?", site.CertificateID).Error; err == nil {
			return site.Name, cert.NotAfter, nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", time.Time{}, err
		}
	}
	if !bindingExpiry.IsZero() {
		return site.Name, bindingExpiry, nil
	}
	return "", time.Time{}, missing
}
