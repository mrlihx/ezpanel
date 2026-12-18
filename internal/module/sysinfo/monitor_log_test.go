package sysinfo

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestMonitorLogRetentionAndReplay(t *testing.T) {
	dir := t.TempDir()
	a := monitorLog{dir: dir, settings: monitorSettings{Enabled: true, RetentionDays: 2}}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	old := filepath.Join(dir, "2026-12-16.jsonl")
	if err := os.WriteFile(old, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.record(Point{TS: now, Load5: new(0.75), Networks: []Network{{Name: "eth0", IP: "192.0.2.20"}}})
	a.record(Point{TS: now.Add(3 * time.Second)})
	a.record(Point{TS: now.Add(time.Minute)})
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("expired log still exists: %v", err)
	}
	got, err := readMonitorPoints(t.Context(), dir, now, now.Add(time.Minute))
	if err != nil || len(got) != 2 {
		t.Fatalf("points = %v, error = %v", got, err)
	}
	if got[0].Load5 == nil || *got[0].Load5 != 0.75 || got[0].Networks[0].IP != "192.0.2.20" {
		t.Fatalf("incorrect replay: %+v", got[0])
	}
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settings, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.files(time.Time{}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(settings); err != nil {
		t.Fatal(err)
	}
	got, err = readMonitorPoints(t.Context(), dir, now, now.Add(time.Minute))
	if err != nil || len(got) != 0 {
		t.Fatalf("points after clear = %v, error = %v", got, err)
	}
}

func TestMonitorRoutesCoexistWithToolbox(t *testing.T) {
	r := gin.New()
	r.GET("/api/toolbox/:section", func(*gin.Context) {})
	r.PUT("/api/toolbox/:section", func(*gin.Context) {})
	(&Module{}).monitorRoutes(r.Group(""))
}

func TestMonitorSettingsSaveFieldsIndependently(t *testing.T) {
	dir := t.TempDir()
	m := &Module{}
	m.SetMonitorStorage(dir)
	r := gin.New()
	r.PUT("/monitor", m.saveMonitorSettings)

	for _, tc := range []struct {
		payload string
		want    monitorSettings
	}{
		{`{"enabled":true}`, monitorSettings{Enabled: true, RetentionDays: 30}},
		{`{"retentionDays":45}`, monitorSettings{Enabled: true, RetentionDays: 45}},
		{`{"enabled":false}`, monitorSettings{RetentionDays: 45}},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/monitor", strings.NewReader(tc.payload)))
		if w.Code != http.StatusOK {
			t.Fatalf("save %s: %s", tc.payload, w.Body.String())
		}
		reloaded := &Module{}
		reloaded.SetMonitorStorage(dir)
		if reloaded.monitor.settings != tc.want {
			t.Fatalf("save %s: got %+v, want %+v", tc.payload, reloaded.monitor.settings, tc.want)
		}
	}
}
