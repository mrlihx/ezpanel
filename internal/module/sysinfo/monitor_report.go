package sysinfo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	monitorReportSetting = "system-monitor.report"
	monitorReportSlot    = "system-monitor.report.last"
)

type monitorReportConfig struct {
	Enabled    bool     `json:"enabled"`
	Cycle      string   `json:"cycle"`
	Time       string   `json:"time"`
	ChannelIDs []string `json:"channelIds"`
}

type monitorReportRecord struct {
	monitorReportConfig
	Locale    localize.Locale `json:"locale"`
	EnabledAt time.Time       `json:"enabledAt,omitempty"`
}

type monitorReporter struct {
	timezone func() string
	send     func(context.Context, string, []string, string, string) error
}

func (m *Module) SetMonitorReporter(timezone func() string, send func(context.Context, string, []string, string, string) error) {
	m.monitorReports = monitorReporter{timezone: timezone, send: send}
}

func (m *Module) monitorReportZone() *time.Location {
	if m.monitorReports.timezone != nil {
		if name := m.monitorReports.timezone(); name != "" {
			if zone, err := time.LoadLocation(name); err == nil {
				return zone
			}
		}
	}
	return time.Local
}

func (m *Module) readMonitorReport(ctx context.Context) (monitorReportRecord, error) {
	cfg := monitorReportRecord{
		monitorReportConfig: monitorReportConfig{Cycle: "daily", Time: "08:00", ChannelIDs: []string{}},
		Locale:              localize.Chinese,
	}
	var row store.Setting
	err := m.db.WithContext(ctx).First(&row, "key = ?", monitorReportSetting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal([]byte(row.Value), &cfg)
	return cfg, err
}

func formatMonitorZoneLabel(zone *time.Location, now time.Time) string {
	if zone == time.Local {
		return now.In(zone).Format("MST (UTC-07:00)")
	}
	return zone.String()
}

func (m *Module) getMonitorReport(c *gin.Context) {
	cfg, err := m.readMonitorReport(c.Request.Context())
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	zone := m.monitorReportZone()
	response.OK(c, gin.H{"settings": cfg.monitorReportConfig, "timezone": formatMonitorZoneLabel(zone, time.Now())})
}

func bindMonitorReport(c *gin.Context, test bool) (monitorReportConfig, bool) {
	var cfg monitorReportConfig
	if !response.Bind(c, &cfg) {
		return cfg, false
	}
	switch cfg.Cycle {
	case "daily", "weekly", "monthly":
	default:
		response.FailEvent(c, response.Invalid, "api.invalid_time_cycle_parameter")
		return cfg, false
	}
	if clock, err := time.Parse("15:04", cfg.Time); err != nil || clock.Format("15:04") != cfg.Time {
		response.FailEvent(c, response.Invalid, "api.invalid_execution_time")
		return cfg, false
	}
	cfg.ChannelIDs = slices.DeleteFunc(cfg.ChannelIDs, func(id string) bool { return strings.TrimSpace(id) == "" })
	slices.Sort(cfg.ChannelIDs)
	cfg.ChannelIDs = slices.Compact(cfg.ChannelIDs)
	if (cfg.Enabled || test) && len(cfg.ChannelIDs) == 0 {
		response.FailEvent(c, response.Invalid, "error.at_least_choose_a_channel_for_the")
		return cfg, false
	}
	return cfg, true
}

func (m *Module) saveMonitorReport(c *gin.Context) {
	cfg, ok := bindMonitorReport(c, false)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	prev, _ := m.readMonitorReport(ctx)
	record := monitorReportRecord{monitorReportConfig: cfg, Locale: localize.FromRequest(c.Request), EnabledAt: prev.EnabledAt}
	if cfg.Enabled && (!prev.Enabled || prev.Cycle != cfg.Cycle || prev.Time != cfg.Time) {
		record.EnabledAt = time.Now().Truncate(time.Minute)
	}
	data, _ := json.Marshal(record)
	if err := m.db.WithContext(ctx).Save(&store.Setting{Key: monitorReportSetting, Value: string(data)}).Error; err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if cfg.Enabled {
		c.Set("panel.auditName", localize.Encode(localize.New("monitor.audit.report_enabled", localize.New("monitor.audit.cycle."+cfg.Cycle), cfg.Time)))
	} else {
		c.Set("panel.auditName", localize.Encode(localize.New("monitor.audit.report_disabled")))
	}
	response.OK(c, cfg)
}

func (m *Module) testMonitorReport(c *gin.Context) {
	cfg, ok := bindMonitorReport(c, true)
	if !ok {
		return
	}
	record := monitorReportRecord{monitorReportConfig: cfg, Locale: localize.FromRequest(c.Request)}
	if err := m.sendMonitorReport(c.Request.Context(), record, time.Now().In(m.monitorReportZone()), true, nil); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, nil)
}

func monitorReportSlotAt(cfg monitorReportRecord, now time.Time) time.Time {
	clock, err := time.Parse("15:04", cfg.Time)
	if !cfg.Enabled || err != nil {
		return time.Time{}
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), clock.Hour(), clock.Minute(), 0, 0, now.Location())
	slot := day
	window := 24 * time.Hour
	switch cfg.Cycle {
	case "daily":
		if slot.After(now) {
			slot = slot.AddDate(0, 0, -1)
		}
	case "weekly":
		window = 48 * time.Hour
		slot = day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
		if slot.After(now) {
			slot = slot.AddDate(0, 0, -7)
		}
	case "monthly":
		window = 48 * time.Hour
		slot = day.AddDate(0, 0, 1-day.Day())
		if slot.After(now) {
			slot = slot.AddDate(0, -1, 0)
		}
	default:
		return time.Time{}
	}
	if now.Sub(slot) >= window || slot.Before(cfg.EnabledAt) {
		return time.Time{}
	}
	return slot
}

func monitorReportRange(now time.Time, cycle string) (time.Time, time.Time) {
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch cycle {
	case "weekly":
		end = end.AddDate(0, 0, -(int(end.Weekday())+6)%7)
		return end.AddDate(0, 0, -7), end
	case "monthly":
		end = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		return end.AddDate(0, -1, 0), end
	default:
		return end.AddDate(0, 0, -1), end
	}
}

func (m *Module) RunMonitorReports(ctx context.Context) {
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	var checked string
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			now = now.In(m.monitorReportZone())
			minute := now.Format("2006-01-02 15:04")
			if minute == checked {
				continue
			}
			checked = minute
			if err := m.runMonitorReport(ctx, now); err != nil {
				slog.Warn("system monitor report", "error", err)
			}
		}
	}
}

type monitorReportProgress struct {
	Slot      string          `json:"slot"`
	Delivered map[string]bool `json:"delivered"`
}

func (m *Module) runMonitorReport(ctx context.Context, now time.Time) error {
	cfg, err := m.readMonitorReport(ctx)
	if err != nil {
		return err
	}
	slot := monitorReportSlotAt(cfg, now)
	if slot.IsZero() {
		return nil
	}
	var previous store.Setting
	err = m.db.WithContext(ctx).First(&previous, "key = ?", monitorReportSlot).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	// 兼容升级前已经尝试发送的日期，避免升级当天向所有渠道重复投递。
	if previous.Value == slot.Format(monitorDayLayout) && cfg.EnabledAt.IsZero() {
		return nil
	}
	key := cfg.Cycle + "/" + slot.Format(time.RFC3339)
	progress := monitorReportProgress{Slot: key, Delivered: map[string]bool{}}
	if strings.HasPrefix(previous.Value, "{") {
		var saved monitorReportProgress
		if err := json.Unmarshal([]byte(previous.Value), &saved); err != nil {
			return err
		}
		if saved.Slot == key && saved.Delivered != nil {
			progress = saved
		}
	}
	cfg.ChannelIDs = slices.DeleteFunc(cfg.ChannelIDs, func(id string) bool { return progress.Delivered[id] })
	if len(cfg.ChannelIDs) == 0 {
		return nil
	}
	return m.sendMonitorReport(ctx, cfg, slot, false, func(channelID string) error {
		progress.Delivered[channelID] = true
		raw, err := json.Marshal(progress)
		if err != nil {
			return err
		}
		return m.db.WithContext(context.WithoutCancel(ctx)).Save(&store.Setting{Key: monitorReportSlot, Value: string(raw)}).Error
	})
}

type reportMetric struct {
	sum, peak float64
	count     int
	peakAt    time.Time
}

func (s *reportMetric) add(at time.Time, value *float64) {
	if value == nil {
		return
	}
	if s.count == 0 || *value > s.peak {
		s.peak, s.peakAt = *value, at
	}
	s.sum += *value
	s.count++
}

func (s reportMetric) maximumTime(zone *time.Location) string {
	if s.count == 0 {
		return "—"
	}
	return s.peakAt.In(zone).Format("01-02 15:04")
}

func (s reportMetric) rates() (string, string) {
	if s.count == 0 {
		return "—", "—"
	}
	return monitorReportBytes(s.sum/float64(s.count)) + "/s", monitorReportBytes(s.peak) + "/s"
}

func (s reportMetric) average(suffix string) string {
	if s.count == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%s", s.sum/float64(s.count), suffix)
}

func (s reportMetric) maximum(suffix string) string {
	if s.count == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%s", s.peak, suffix)
}

func monitorReportBytes(bytes float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	unit := 0
	for bytes >= 1024 && unit < len(units)-1 {
		bytes /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", bytes, units[unit])
}

func (m *Module) sendMonitorReport(ctx context.Context, cfg monitorReportRecord, now time.Time, test bool, accepted func(string) error) error {
	start, end := monitorReportRange(now, cfg.Cycle)
	m.monitor.mu.Lock()
	dir, retention := m.monitor.dir, m.monitor.settings.RetentionDays
	m.monitor.mu.Unlock()
	cutoff := monitorCutoff(now, retention)
	from := start
	if cutoff.After(from) {
		from = cutoff
	}
	var cpu, memory, root, load1, load5, load15 reportMetric
	var diskRead, diskWrite, readOps, writeOps, readLatency, writeLatency reportMetric
	var netUp, netDown reportMetric
	traffic := monitorTrafficTotals{zone: now.Location(), maxGap: 2 * time.Minute}
	var first, last time.Time
	count := 0
	if err := walkMonitorPoints(ctx, dir, from, end.Add(-time.Nanosecond), func(p Point) {
		if count == 0 {
			first = p.TS
		}
		last = p.TS
		count++
		cpu.add(p.TS, p.CPU)
		memory.add(p.TS, p.MemPercent)
		root.add(p.TS, p.RootPercent)
		load1.add(p.TS, p.Load1)
		load5.add(p.TS, p.Load5)
		load15.add(p.TS, p.Load15)
		diskRead.add(p.TS, p.DiskRead)
		diskWrite.add(p.TS, p.DiskWrite)
		readOps.add(p.TS, p.DiskReadOps)
		writeOps.add(p.TS, p.DiskWriteOps)
		readLatency.add(p.TS, p.DiskReadLatency)
		writeLatency.add(p.TS, p.DiskWriteLatency)
		netUp.add(p.TS, p.NetUp)
		netDown.add(p.TS, p.NetDown)
		traffic.add(p)
	}); err != nil {
		return err
	}

	locale := cfg.Locale
	if !locale.Valid() {
		locale = localize.Chinese
	}
	titleKey := "monitor.report.title"
	if test {
		titleKey = "monitor.report.test_title"
	}
	host := m.Snapshot()
	title := locale.Render(localize.New(titleKey, host.Hostname))
	lines := []string{locale.Render(localize.New("monitor.report.period", start.Format(monitorDayLayout), end.Add(-time.Nanosecond).Format(monitorDayLayout), formatMonitorZoneLabel(now.Location(), now)))}
	system := host.Release
	if system == "" {
		system = strings.TrimSpace(host.Platform + " " + host.PlatformVersion)
	}
	cores, capacity := "—", "—"
	if host.CPU.Cores != nil {
		cores = fmt.Sprint(*host.CPU.Cores)
	}
	if host.Mem != nil {
		capacity = monitorReportBytes(float64(host.Mem.Total))
	}
	if system != "" {
		lines = append(lines, locale.Render(localize.New("monitor.report.host", system, host.Arch, cores, capacity)))
	}
	if host.Uptime != nil {
		uptime := *host.Uptime / 3600
		lines = append(lines, locale.Render(localize.New("monitor.report.uptime", uptime/24, uptime%24)))
	}
	for _, disk := range host.Disks {
		if disk.Mount == "/" {
			lines = append(lines, locale.Render(localize.New("monitor.report.root_current", monitorReportBytes(float64(disk.Used)), monitorReportBytes(float64(disk.Total)), monitorReportBytes(float64(disk.Free)))))
			break
		}
	}
	if count == 0 {
		lines = append(lines, locale.Render(localize.New("monitor.report.no_samples")))
	} else {
		var up, down float64
		for _, day := range traffic.days {
			up += day.Up
			down += day.Down
		}
		readAvg, readPeak := diskRead.rates()
		writeAvg, writePeak := diskWrite.rates()
		upAvg, upPeak := netUp.rates()
		downAvg, downPeak := netDown.rates()
		for _, event := range []localize.Event{
			localize.New("monitor.report.sample_count", count, first.In(now.Location()).Format("01-02 15:04"), last.In(now.Location()).Format("01-02 15:04")),
			localize.New("monitor.report.cpu", cpu.average("%"), cpu.maximum("%"), cpu.maximumTime(now.Location())),
			localize.New("monitor.report.memory", memory.average("%"), memory.maximum("%"), memory.maximumTime(now.Location())),
			localize.New("monitor.report.load", load1.average(""), load1.maximum(""), load5.average(""), load5.maximum(""), load15.average(""), load15.maximum("")),
			localize.New("monitor.report.root", root.average("%"), root.maximum("%")),
			localize.New("monitor.report.disk", readAvg, readPeak, writeAvg, writePeak),
			localize.New("monitor.report.disk_ops", readOps.average(""), readOps.maximum(""), writeOps.average(""), writeOps.maximum("")),
			localize.New("monitor.report.disk_latency", readLatency.average(""), readLatency.maximum(""), writeLatency.average(""), writeLatency.maximum("")),
			localize.New("monitor.report.network", monitorReportBytes(up), monitorReportBytes(down)),
			localize.New("monitor.report.network_rate", upAvg, upPeak, downAvg, downPeak),
		} {
			lines = append(lines, locale.Render(event))
		}
	}
	if m.monitorReports.send == nil {
		return errors.New("monitor reporter not configured")
	}
	ctx = localize.WithLocale(ctx, locale)
	body := strings.Join(lines, "\n")
	var errs []error
	for _, channelID := range cfg.ChannelIDs {
		if err := m.monitorReports.send(ctx, "monitor-report", []string{channelID}, title, body); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", channelID, err))
		} else if accepted != nil {
			errs = append(errs, accepted(channelID))
		}
	}
	return errors.Join(errs...)
}
