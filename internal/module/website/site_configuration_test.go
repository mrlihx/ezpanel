package website

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func TestPHPDefaultRequiresExistingPath(t *testing.T) {
	m := &Module{}
	row := store.Website{Type: "static", PHPVersion: "8.4", Root: "/www/wwwroot/site", Domains: `["example.test"]`, Enabled: true}
	got := m.renderWithOptions(row, false, WebsiteExtras{})
	if !strings.Contains(got, "try_files $uri $uri/ =404;") || strings.Contains(got, "try_files $uri $uri/ /index.php") {
		t.Fatalf("PHP with no rewrite rule must return 404 for missing paths:\n%s", got)
	}
	if !strings.Contains(got, "try_files $uri =404;") || !strings.Contains(got, "fastcgi_pass unix:") {
		t.Fatal("direct PHP execution was removed")
	}
	row.LegacyPHPFallback = true
	if got := m.renderWithOptions(row, false, WebsiteExtras{}); !strings.Contains(got, "try_files $uri $uri/ /index.php?$query_string;") {
		t.Fatal("legacy PHP fallback changed")
	}
	row.LegacyPHPFallback = false
	row.RewriteRule = "try_files $uri $uri/ /index.php?$args;"
	if got := m.renderWithOptions(row, false, WebsiteExtras{}); !strings.Contains(got, row.RewriteRule) {
		t.Fatal("the explicit framework rule was ignored")
	}
}

func TestGeneratedRewriteIndentation(t *testing.T) {
	row := store.Website{Type: "static", Root: "/www/wwwroot/site", Domains: `["example.test"]`, Enabled: true}
	m := &Module{}
	row.RewriteRule = "location / {\nif (!-e $request_filename) {\nrewrite ^ /index.php last;\n}\n}\nlocation ^~ /plugins {\ndeny all;\n}"
	expected := "    location / {\n        if (!-e $request_filename) {\n            rewrite ^ /index.php last;\n        }\n    }\n    location ^~ /plugins {\n        deny all;\n    }"
	got := m.renderWithOptions(row, false, WebsiteExtras{})
	if strings.Count(got, "location / {") != 1 || !strings.Contains(got, expected) {
		t.Fatalf("generated rewrite was not formatted correctly:\n%s", got)
	}
	row.RewriteRule = "if (!-e $request_filename) {\nrewrite ^ /index.php last;\n}"
	got = m.renderWithOptions(row, false, WebsiteExtras{})
	if strings.Count(got, "location / {") != 1 || !strings.Contains(got, strings.Split(expected, "\n    location ^~")[0]) {
		t.Fatalf("old rewrite was not wrapped and indented correctly:\n%s", got)
	}
}

func TestSiteConfigurationPreviewAndWritePermission(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	m := &Module{db: db, cfg: config.Config{InstallDir: t.TempDir()}}
	router := gin.New()
	m.Routes(router.Group("", func(c *gin.Context) {
		c.Set("panel.session", auth.Session{Token: "session", User: store.User{ID: 1, Role: "user", Permissions: "website"}})
	}))
	for _, kind := range []string{"php", "proxy", "go", "python", "nodejs", "java"} {
		domain := kind + ".example.test"
		site := store.Website{ID: kind, Type: "proxy", ProjectType: kind, Domains: `["` + domain + `"]`}
		if kind == "php" {
			site.Type, site.Root = "static", "/www/wwwroot/site"
		}
		if err := db.Create(&site).Error; err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		path := "/api/websites/" + kind + "/config"
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var result struct {
			Data struct {
				Content  string
				Revision string
				Editable bool
			}
		}
		if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil || w.Code != 200 ||
			!strings.Contains(result.Data.Content, domain) || result.Data.Editable || result.Data.Revision == "" {
			t.Errorf("%s preview returned %d %s", kind, w.Code, w.Body.String())
		}
		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPut, path, strings.NewReader("{}")))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s accepted configuration writes without an admin session: %d", kind, w.Code)
		}
	}
}

func TestSiteConfigurationValidationAndRollback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		enabled  bool
		validate error
		reload   error
		commit   error
		applied  bool
		reloads  int
	}{
		{name: "accept", enabled: true, applied: true, reloads: 1},
		{name: "invalid", enabled: true, validate: errors.New("invalid directive")},
		{name: "reload failure", enabled: true, reload: errors.New("reload failed"), reloads: 2},
		{name: "commit failure", enabled: true, commit: errors.New("commit failed"), reloads: 2},
		{name: "stopped site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "site.conf")
			if err := os.WriteFile(p, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			load := func() string {
				t.Helper()
				data, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			reloads, committed := 0, false
			var reload func(context.Context) error
			if tc.enabled {
				reload = func(context.Context) error {
					reloads++
					if reloads == 1 {
						return tc.reload
					}
					if load() != "original" {
						t.Fatal("reloading an un-restored configuration")
					}
					return nil
				}
			}
			err := applyValidatedSiteFile(t.Context(), p, "candidate", tc.enabled, func(context.Context) error {
				if load() != "candidate" {
					t.Fatal("OpenResty did not validate the candidate")
				}
				return tc.validate
			}, reload, func() error {
				committed = true
				if !tc.enabled && load() != "original" {
					t.Fatal("a stopped site must keep serving its stopped configuration")
				}
				return tc.commit
			})
			want := "original"
			if tc.applied {
				want = "candidate"
			}
			if got := load(); got != want || reloads != tc.reloads || committed != (tc.validate == nil && tc.reload == nil) ||
				(err != nil) != (tc.validate != nil || tc.reload != nil || tc.commit != nil) {
				t.Fatalf("file=%q reloads=%d committed=%v error=%v", got, reloads, committed, err)
			}
		})
	}
}

func TestManualSiteConfigurationSurvivesRegeneration(t *testing.T) {
	m := &Module{}
	site := store.Website{Enabled: true, Type: "static", Root: "/www/wwwroot/a", Domains: `["example.test"]`}
	base := m.renderWithOptions(site, false, WebsiteExtras{})
	site.ConfigOverride = strings.Replace(base, "    location / {", "    client_max_body_size 16m;\n    location / {", 1)
	site.ConfigBaseRevision = configRevision(base)
	if got, err := m.effectiveSiteConfig(site, false, WebsiteExtras{}); err != nil || got != site.ConfigOverride {
		t.Fatalf("manual file not used: %v", err)
	}
	site.Domains = `["changed.example.test"]`
	if _, err := m.effectiveSiteConfig(site, false, WebsiteExtras{}); !errors.Is(err, errManualConfigConflict) {
		t.Fatalf("expected conflict after changing domain with manual file active: %v", err)
	}
}

func TestManualSiteConfigurationScope(t *testing.T) {
	base := "server { listen 80; server_name example.test; include site.conf; set $ezwaf_site_id example; }"
	for _, change := range []string{
		"map $host $value { default 0; } " + base,
		strings.Replace(base, "listen 80", "listen 8080", 1),
		strings.Replace(base, "example.test", "another.test", 1),
		strings.Replace(base, "site.conf", "other.conf", 1),
		strings.Replace(base, "set $ezwaf_site_id example", "set $ezwaf_site_id other", 1),
		strings.Replace(base, "server_name example.test", "location / { server_name example.test; }", 1),
	} {
		if managedDirectivesPreserved(base, change) {
			t.Errorf("managed scope allowed %q", change)
		}
	}
	allowed := strings.Replace(base, "server {", "server { location / { include proxy_params; return 204; }", 1)
	if !managedDirectivesPreserved(base, allowed) {
		t.Fatal("site-level edits and custom includes must remain available")
	}
}
