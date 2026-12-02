package sitemonitor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ezpanel/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestSiteMonitorCollectorAndEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{InstallDir: tmp, Dev: true}
	mod, err := New(db, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close()

	// 写入模拟访问日志
	logPath := mod.monitorLogPath()
	if err := os.MkdirAll(filepath.Dir(logPath), 0755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	lines := []rawMonitorEvent{
		{TS: now, SiteID: "s1", Host: "example.com", IP: "1.2.3.4", Method: "GET", URI: "/index.html", Status: 200, BytesOut: 1024, BytesIn: 200, ReqMs: 45, UA: "Mozilla/5.0 Chrome/120.0", Referer: "https://google.com"},
		{TS: now, SiteID: "s1", Host: "example.com", IP: "5.6.7.8", Method: "GET", URI: "/slow-api", Status: 200, BytesOut: 2048, BytesIn: 120, ReqMs: 1500, UA: "Mozilla/5.0 (compatible; Baiduspider/2.0)", Referer: ""},
	}
	f, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		b, _ := json.Marshal(l)
		_, _ = f.Write(append(b, '\n'))
	}
	_ = f.Close()

	if err := mod.collectOnce(context.Background()); err != nil {
		t.Fatalf("collectOnce failed: %v", err)
	}

	r := gin.New()
	mod.Routes(r.Group(""))

	for _, path := range []string{
		"/api/site-monitor/overview",
		"/api/site-monitor/sites",
		"/api/site-monitor/region",
		"/api/site-monitor/visitors",
		"/api/site-monitor/spiders/overview",
		"/api/site-monitor/clients",
		"/api/site-monitor/uri-source",
		"/api/site-monitor/status-codes",
		"/api/site-monitor/logs/slow",
		"/api/site-monitor/settings",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d: %s", path, w.Code, w.Body.String())
		}
	}
}
