package waf

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
)

func TestIPRangeValidation(t *testing.T) {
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
}

func TestWAFAdvancedEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{InstallDir: t.TempDir(), Dev: true}
	mod, err := New(db, cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close()

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{Token: "test-admin", User: store.User{ID: 1, Username: "admin", Role: "admin"}})
	})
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

func TestSiteConfigDefaultsAndLuaEnforcement(t *testing.T) {
	// 1. Partial site ConfigJSON preserves defaults instead of zero values.
	cfg, err := unmarshalGlobalConfig(`{"enabled":true,"mode":"block"}`)
	if err != nil {
		t.Fatalf("unmarshal partial site config: %v", err)
	}
	if cfg.RetentionDays != DefaultGlobalConfig().RetentionDays || !cfg.VulnDefense.SQLiEnabled || cfg.VulnDefense.DirScanBanDuration != 1800 {
		t.Fatalf("partial site config lost defaults: retention=%d sqli=%v dirScanBan=%d", cfg.RetentionDays, cfg.VulnDefense.SQLiEnabled, cfg.VulnDefense.DirScanBanDuration)
	}

	// 2. SingleURLCC path trailing slash is normalized.
	cfg.SingleURLCC.Enabled = true
	cfg.SingleURLCC.Rules = []SingleURLCCRule{{Path: "/api/login/", WindowSeconds: 60, MaxRequests: 10, Action: "block"}}
	if err := validateGlobalConfig(&cfg); err != nil {
		t.Fatalf("validateGlobalConfig failed: %v", err)
	}
	if len(cfg.SingleURLCC.Rules) != 1 || cfg.SingleURLCC.Rules[0].Path != "/api/login" {
		t.Fatalf("expected normalized single URL path /api/login, got %+v", cfg.SingleURLCC.Rules)
	}

	// 3. Lua script enforces dirban, sensitiveResponseMask, url_type_exts, http_filter limits, static cc, and scannerExtraUAs.
	script := luaCoreScript("/tmp/waf")
	for _, needle := range []string{
		`local dir_ban_key = "dirban:"`,
		`limit_dict:set("dirban:"`,
		`eff.vuln.sensitiveResponseMask == true`,
		`eff.url_type_exts`,
		`eff.http_filter.maxURILength`,
		`eff.http_filter.maxHeaders`,
		`eff.http_filter.maxPostParams`,
		`eff.http_filter.decodeBase64`,
		`eff.vuln.scannerExtraUAs`,
		`limit_dict:incr("static:"`,
	} {
		if !strings.Contains(script, needle) {
			t.Errorf("luaCoreScript missing expected enforcement %q", needle)
		}
	}
	if strings.Contains(script, `local need_mask = eff.vuln and eff.vuln.sensitiveEnabled == true`) {
		t.Error("header_filter still wrongly gates response masking on sensitiveEnabled")
	}
}
