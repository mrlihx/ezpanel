package sitemonitor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func TestMonitorPaginationUsesLiteralSearchAndReportsQueryErrors(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	m, err := New(db, config.Config{InstallDir: t.TempDir(), Dev: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	now := time.Now()
	for i, path := range []string{"/literal%_path", "/literalXYpath"} {
		session := VisitorSessionRow{SessionKey: path, SiteID: "s1", DateStr: now.Format("2006-01-02"), EntryURL: path, LastURL: path}
		if err := m.monDB.Create(&session).Error; err != nil {
			t.Fatal(err)
		}
		row := AccessLogRow{SiteID: "s1", URI: path, OccurredAt: now.Unix() - int64(i), SpiderType: "bing"}
		if err := m.monDB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	m.Routes(r.Group(""))
	for _, tc := range []struct{ path, field string }{
		{"/visitors", "entryUrl"}, {"/visitors", "exitUrl"}, {"/visitors", "browseUrl"}, {"/spiders/logs", "keyword"},
	} {
		w := httptest.NewRecorder()
		target := "/api/v2/site-monitor" + tc.path + "?" + tc.field + "=" + url.QueryEscape("%_")
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		var result struct {
			Data struct {
				Total int
				List  []json.RawMessage
			}
		}
		err := json.Unmarshal(w.Body.Bytes(), &result)
		if err != nil || w.Code != http.StatusOK || result.Data.Total != 1 || len(result.Data.List) != 1 {
			t.Errorf("%s: expected one literal match, got %s", tc.field, w.Body.String())
		}
	}
	if err := m.monDB.Migrator().DropTable(&VisitorSessionRow{}, &AccessLogRow{}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, code string }{
		{"/visitors", "api.site_monitor_visitors_unavailable"},
		{"/spiders/logs", "api.site_monitor_spider_logs_unavailable"},
		{"/sites", "api.failed_to_read_site_monitor_list"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v2/site-monitor"+tc.path, nil))
		var failure struct {
			Error string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || w.Code != http.StatusInternalServerError || failure.Error != tc.code {
			t.Errorf("%s: expected HTTP 500 and %s, got %d %s", tc.path, tc.code, w.Code, w.Body.String())
		}
	}
}

func TestSummaryAllKeepsPerSiteCountsAndEmptySites(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	m, err := New(db, config.Config{InstallDir: t.TempDir(), Dev: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	sites := []store.Website{{ID: "active", Name: "Active"}, {ID: "empty", Domains: "empty.example"}}
	if err := db.Create(&sites).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	noon := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location()).Unix()
	logs := []AccessLogRow{
		{SiteID: "active", OccurredAt: noon, IP: "192.0.2.1", IsPV: true, SpiderType: "bing", BytesOut: 10},
		{SiteID: "active", OccurredAt: noon, IP: "192.0.2.1", IsPV: true, BytesOut: 20},
		{SiteID: "active", OccurredAt: noon, IP: "192.0.2.2", BytesOut: 30},
		{SiteID: "active", OccurredAt: noon - 86400, IP: "192.0.2.3", IsPV: true},
	}
	if err := m.monDB.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	m.Routes(r.Group(""))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/site-monitor/summary-all", nil))
	var result struct {
		Data struct {
			SiteRanks []struct {
				SiteID, Name string
				summaryCounts
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK {
		t.Fatalf("summary failed: %d %v", w.Code, err)
	}
	byID := map[string]summaryCounts{}
	for _, r := range result.Data.SiteRanks {
		byID[r.SiteID] = r.summaryCounts
	}
	if len(byID) != 2 || byID["active"] != (summaryCounts{Requests: 3, PV: 2, UV: 1, IPs: 2, Traffic: 60, Spiders: 1}) || byID["empty"] != (summaryCounts{}) {
		t.Fatalf("unexpected site ranks: %+v", result.Data.SiteRanks)
	}
}

func TestSiteMonitorCollectorAndEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	db, err := store.Open(":memory:")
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

	// 模拟偏移提交失败：记录、会话和采集位置必须一起回滚。
	if err := mod.monDB.Exec(`CREATE TRIGGER reject_offset BEFORE UPDATE ON monitor_log_offsets
		BEGIN SELECT RAISE(ABORT, 'test offset failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(lines[0])
	if err != nil {
		t.Fatal(err)
	}
	next, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next.Write(append(body, '\n')); err != nil {
		t.Fatal(err)
	}
	next.Close()
	if err := mod.collectOnce(t.Context()); err == nil {
		t.Fatal("expected the offset write to fail")
	}
	var count int64
	if err := mod.monDB.Model(&AccessLogRow{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("unexpected rows after rollback: %d, %v", count, err)
	}
	if err := mod.monDB.Exec("DROP TRIGGER reject_offset").Error; err != nil {
		t.Fatal(err)
	}
	if err := mod.collectOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := mod.monDB.Model(&AccessLogRow{}).Count(&count).Error; err != nil || count != 3 {
		t.Fatalf("expected exactly one appended row: %d, %v", count, err)
	}

	rotated := logPath + ".20261205T000000"
	if err := os.Rename(logPath, rotated); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, append(body, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := mod.collectOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := mod.monDB.Model(&AccessLogRow{}).Count(&count).Error; err != nil || count != 4 {
		t.Fatalf("rotation must preserve the old offset and ingest only the new event: %d, %v", count, err)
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

	for _, path := range []string{"/sites", "/visitors", "/spiders/logs", "/spiders/urls", "/logs/error", "/logs/access", "/logs/slow"} {
		t.Run(path, func(t *testing.T) {
			legacyQuery := "?page=1&page_size=1"
			switch path {
			case "/visitors", "/spiders/logs", "/logs/access", "/logs/slow":
				legacyQuery = "?page=1&pageSize=1"
			}
			read := func(prefix, query string) (*httptest.ResponseRecorder, map[string]json.RawMessage) {
				t.Helper()
				w := httptest.NewRecorder()
				r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, prefix+path+query, nil))
				var body map[string]json.RawMessage
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				return w, body
			}
			oldRecorder, oldBody := read("/api/site-monitor", legacyQuery)
			newRecorder, newBody := read("/api/v2/site-monitor", "?page=1&page_size=1")
			if oldRecorder.Code != http.StatusOK || newRecorder.Code != http.StatusOK {
				t.Fatalf("unexpected legacy or v2 status: %d, %d", oldRecorder.Code, newRecorder.Code)
			}
			var legacy, v2 map[string]json.RawMessage
			if err := json.Unmarshal(oldBody["data"], &legacy); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(newBody["data"], &v2); err != nil {
				t.Fatal(err)
			}
			if len(legacy["items"]) == 0 || legacy["list"] != nil || v2["items"] != nil ||
				string(legacy["items"]) != string(v2["list"]) || string(legacy["total"]) != string(v2["total"]) {
				t.Fatalf("legacy pagination changed: old=%s new=%s", oldBody["data"], newBody["data"])
			}
			if path == "/logs/access" && string(v2["total"]) != "4" {
				t.Fatalf("expected the full result count, got %s", v2["total"])
			}
			w, body := read("/api/v2/site-monitor", "?page_size=101")
			if w.Code != http.StatusBadRequest || string(body["code"]) != "1001" || string(body["error"]) != `"api.page.size_limit"` {
				t.Fatalf("unexpected v2 pagination error: %d %s", w.Code, w.Body.String())
			}
		})
	}

	legacyRank := httptest.NewRecorder()
	r.ServeHTTP(legacyRank, httptest.NewRequest(http.MethodGet, "/api/site-monitor/spiders/urls", nil))
	var rank struct {
		Data []json.RawMessage
	}
	if err := json.Unmarshal(legacyRank.Body.Bytes(), &rank); err != nil || len(rank.Data) != 1 {
		t.Fatalf("legacy unpaged rank must remain an array: %s (%v)", legacyRank.Body.String(), err)
	}
}
