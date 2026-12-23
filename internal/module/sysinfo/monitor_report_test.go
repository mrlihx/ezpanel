package sysinfo

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
)

func TestMonitorReportPeriods(t *testing.T) {
	now := time.Date(2026, time.June, 1, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	for _, tc := range []struct{ cycle, start string }{
		{"daily", "2026-05-31"},
		{"weekly", "2026-05-25"},
		{"monthly", "2026-05-01"},
	} {
		cfg := monitorReportRecord{monitorReportConfig: monitorReportConfig{Enabled: true, Cycle: tc.cycle, Time: "08:00"}}
		start, end := monitorReportRange(now, tc.cycle)
		if !monitorReportSlotAt(cfg, now).Equal(now) || !monitorReportSlotAt(cfg, now.Add(time.Minute)).Equal(now) ||
			start.Format(monitorDayLayout) != tc.start || end.Format(monitorDayLayout) != "2026-06-01" {
			t.Fatalf("%s: got %s to %s", tc.cycle, start, end)
		}
		if tc.cycle != "daily" && !monitorReportSlotAt(cfg, now.AddDate(0, 0, 1)).Equal(now) {
			t.Fatalf("%s missed the cross-day retry window", tc.cycle)
		}
	}
}

func TestMonitorReportSendsOnceAndUsesSelectedChannels(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := &Module{db: db, overview: Overview{Hostname: "report-host"}}
	m.SetMonitorStorage(dir)
	now := time.Date(2026, time.June, 1, 8, 0, 0, 0, time.UTC)
	sample := now.AddDate(0, 0, -1)
	if err = m.monitor.append(Point{
		TS: sample, CPU: new(25.0), Load5: new(1.25), Load15: new(2.0),
		RootPercent: new(64.0), DiskRead: new(1024.0), DiskReadOps: new(15.0),
		NetUp: new(2048.0),
	}, sample.Format(monitorDayLayout)); err != nil {
		t.Fatal(err)
	}
	record := monitorReportRecord{
		monitorReportConfig: monitorReportConfig{
			Enabled: true, Cycle: "daily", Time: "08:00", ChannelIDs: []string{"chosen"},
		},
		Locale: localize.English,
	}
	data, _ := json.Marshal(record)
	if err = db.Create(&store.Setting{Key: monitorReportSetting, Value: string(data)}).Error; err != nil {
		t.Fatal(err)
	}
	sent := 0
	m.SetMonitorReporter(func() string { return "UTC" }, func(_ context.Context, rule string, channels []string, title, body string) error {
		sent++
		if rule != "monitor-report" || !slices.Equal(channels, []string{"chosen"}) ||
			!strings.Contains(title, "report-host") || !strings.Contains(body, "25.0%") ||
			!strings.Contains(body, "2026-05-31") ||
			!strings.Contains(body, "Recorded samples: 1, from 05-31 08:00 to 05-31 08:00") ||
			!strings.Contains(body, "Root filesystem usage: average 64.0%, peak 64.0%") ||
			!strings.Contains(body, "read 15.0 / 15.0") ||
			!strings.Contains(body, "outbound 2.0 KiB/s / 2.0 KiB/s") {
			t.Fatalf("unexpected report: %s %v %s %s", rule, channels, title, body)
		}
		return nil
	})
	for _, at := range []time.Time{now, now.Add(15 * time.Second), now.Add(time.Minute)} {
		if err := m.runMonitorReport(t.Context(), at); err != nil {
			t.Fatal(err)
		}
	}
	if sent != 1 {
		t.Fatalf("scheduled notifications = %d, want 1", sent)
	}
}

func TestMonitorReportUsesHostTime(t *testing.T) {
	m := &Module{}
	hostZone := "Asia/Kathmandu"
	m.SetMonitorReporter(func() string { return hostZone }, nil)
	at := time.Date(2026, time.June, 1, 2, 15, 0, 0, time.UTC)
	cfg := monitorReportRecord{monitorReportConfig: monitorReportConfig{Enabled: true, Cycle: "daily", Time: "08:00"}}
	if !monitorReportSlotAt(cfg, at.In(m.monitorReportZone())).Equal(at) {
		t.Fatal("report was not due at 08:00 host time")
	}
	hostZone = "UTC"
	if slot := monitorReportSlotAt(cfg, at.In(m.monitorReportZone())); !slot.Equal(time.Date(2026, 5, 31, 8, 0, 0, 0, time.UTC)) {
		t.Fatal("report ignored the updated host time zone")
	}
	hostZone = ""
	if m.monitorReportZone() != time.Local {
		t.Fatal("report did not fall back to system-local time")
	}
}

func TestMonitorReportRetriesFailedChannelAfterScheduledMinute(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := &Module{db: db}
	m.SetMonitorStorage(dir)
	slot := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	cfg := monitorReportRecord{monitorReportConfig: monitorReportConfig{
		Enabled: true, Cycle: "weekly", Time: "08:00", ChannelIDs: []string{"unavailable", "healthy"},
	}, EnabledAt: slot.Add(-time.Hour)}
	data, _ := json.Marshal(cfg)
	if err := db.Create(&store.Setting{Key: monitorReportSetting, Value: string(data)}).Error; err != nil {
		t.Fatal(err)
	}
	sent := map[string]int{}
	m.SetMonitorReporter(nil, func(_ context.Context, _ string, ids []string, _, _ string) error {
		sent[ids[0]]++
		if ids[0] == "unavailable" && sent[ids[0]] == 1 {
			return errors.New("provider unavailable")
		}
		return nil
	})
	if err := m.runMonitorReport(t.Context(), slot.Add(time.Minute)); err == nil {
		t.Fatal("expected first delivery failure")
	}
	if err := m.runMonitorReport(t.Context(), slot.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if sent["unavailable"] != 2 || sent["healthy"] != 1 {
		t.Fatalf("unexpected report deliveries: %v", sent)
	}
}
