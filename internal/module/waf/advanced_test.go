package waf

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"ezpanel/internal/config"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestIPRangeValidationAndGeoCN(t *testing.T) {
	list, err := normalizeIPOrCIDRList([]string{
		"192.168.1.1",
		"10.0.0.0/8",
		"192.168.2.10 - 192.168.2.50",
	}, 100)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(list) != 3 || list[2] != "192.168.2.10-192.168.2.50" {
		t.Fatalf("unexpected normalized list: %+v", list)
	}

	if _, err := normalizeIPOrCIDRList([]string{"192.168.2.50-192.168.2.10"}, 10); err == nil {
		t.Fatal("expected error for reversed IP range")
	}

	if !isChinaIPv4("223.5.5.5") {
		t.Fatal("expected 223.5.5.5 (AliDNS) to match CN IPv4 ranges")
	}
	if isChinaIPv4("8.8.8.8") {
		t.Fatal("expected 8.8.8.8 (Google DNS) not to match CN IPv4 ranges")
	}
}

func TestWAFAdvancedEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&wafConfigRow{}, &BuiltinOverride{}, &CustomRule{}, &SitePolicy{}, &Exemption{}, &store.Website{}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{InstallDir: t.TempDir(), Dev: true}
	mod, err := New(db, cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close()

	r := gin.New()
	mod.Routes(&r.RouterGroup)

	// 1. Import IP range list
	impBody, _ := json.Marshal(map[string]any{
		"list": []string{"1.2.3.4", "10.1.0.1-10.1.0.20"},
		"mode": "replace",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/waf/lists/deny_ip/import", bytes.NewReader(impBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import list status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Enable WAF & run attack simulation
	gcfg := DefaultGlobalConfig()
	gcfg.Enabled = true
	gcfg.Mode = "block"
	cfgBody, _ := json.Marshal(gcfg)
	req2 := httptest.NewRequest(http.MethodPut, "/api/waf/config", bytes.NewReader(cfgBody))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)

	req3 := httptest.NewRequest(http.MethodPost, "/api/waf/simulate", nil)
	rec3 := httptest.NewRecorder()
	r.ServeHTTP(rec3, req3)
	var simResp struct {
		Code int `json:"code"`
		Data struct {
			WAFEnabled bool            `json:"wafEnabled"`
			Results    []simCaseResult `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec3.Body.Bytes(), &simResp); err != nil {
		t.Fatal(err)
	}
	if simResp.Code != 0 || !simResp.Data.WAFEnabled || len(simResp.Data.Results) == 0 {
		t.Fatalf("unexpected simulate response: %+v", simResp)
	}
	for _, res := range simResp.Data.Results {
		if !res.Hit || !res.Effective {
			t.Fatalf("expected simulation case %q to hit & block, got %+v", res.Name, res)
		}
	}

	// 3. Reset config restores Enabled=false
	req4 := httptest.NewRequest(http.MethodPost, "/api/waf/config/reset", nil)
	rec4 := httptest.NewRecorder()
	r.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("reset failed: %s", rec4.Body.String())
	}
}
