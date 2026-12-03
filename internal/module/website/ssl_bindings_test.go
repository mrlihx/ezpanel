package website

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
)

func TestWildcardBindingLeavesOtherSiteDomainsAvailable(t *testing.T) {
	row := store.Website{
		Domains:    `["www.example.com","example.net","api.example.com:8080","example.com","a.b.example.com"]`,
		SSLEnabled: true,
		SSLBindings: []store.SSLBinding{{
			ID:         "wildcard",
			Domains:    []string{"www.example.com"},
			SANs:       []string{"*.example.com"},
			ForceHTTPS: true,
		}},
	}
	views, uncovered := resolveBindingCoverage(row, row.SSLBindings)
	if want := []string{"www.example.com", "api.example.com"}; !slices.Equal(views[0].CoveredDomains, want) {
		t.Fatalf("通配符覆盖 = %v，期望 %v", views[0].CoveredDomains, want)
	}
	if want := []string{"example.net", "example.com", "a.b.example.com"}; !slices.Equal(uncovered, want) {
		t.Fatalf("可选域名 = %v，期望 %v", uncovered, want)
	}

	row.SSLBindings = append(row.SSLBindings, store.SSLBinding{
		ID:      "other",
		Domains: []string{"example.net"},
		SANs:    []string{"example.net"},
	})
	servers := siteServers(row)
	for _, binding := range row.SSLBindings {
		if !slices.ContainsFunc(servers, func(server siteServer) bool {
			return server.SSL && server.BindingID == binding.ID &&
				slices.Contains(server.Hosts, binding.Domains[0])
		}) {
			t.Errorf("缺少 %s 的独立 HTTPS 监听", binding.ID)
		}
	}
}

func TestSSLBindingCertificateReadsSelectedBinding(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	m := &Module{db: db, cfg: config.Config{InstallDir: t.TempDir()}}
	row := store.Website{
		ID: "site", SSLEnabled: true,
		SSLBindings: []store.SSLBinding{{ID: "first"}, {ID: "second"}},
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(fixture.Close)
	chain := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fixture.Certificate().Raw})
	for _, binding := range row.SSLBindings {
		certPath, keyPath := m.bindingCertPaths(row.ID, binding.ID)
		if err := os.MkdirAll(filepath.Dir(certPath), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(certPath, chain, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, []byte("fixture-key-"+binding.ID), 0600); err != nil {
			t.Fatal(err)
		}
	}

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{Token: "session", User: store.User{ID: 1, Role: "admin"}})
	})
	router.GET("/:id/:bindingId", m.sslBindingCertificate)
	request := func(bindingID string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/site/"+bindingID, nil))
		return rec
	}

	var response struct {
		Data struct {
			Certificate string
			PrivateKey  string
			Domains     []string
		}
	}
	rec := request("second")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("绑定读取状态码: %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.PrivateKey != "fixture-key-second" || response.Data.Certificate != string(chain) || len(response.Data.Domains) == 0 {
		t.Fatal("返回内容与选中的绑定不一致")
	}
	if rec := request("unregistered"); rec.Code != http.StatusNotFound {
		t.Fatalf("不存在的绑定状态码: %d", rec.Code)
	}
}
