package website

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	settingDefaultSiteID = "website.default_site_id"
	settingTLSProtocols  = "website.tls_protocols"
)

var validTLSProtocols = []string{"TLSv1", "TLSv1.1", "TLSv1.2", "TLSv1.3"}
var defaultTLSProtocols = []string{"TLSv1.2", "TLSv1.3"}

var defaultPageFiles = map[string]string{
	"index":       "default_index.html",
	"404":         "404.html",
	"not_found":   "not_found.html",
	"stopped":     "stopped.html",
	"maintenance": "maintenance.html",
}

var defaultPageTemplates = map[string]string{
	"index": `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{index.title}}</title>
  <style>
    body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #f5f7fa; color: #1f2937; display: flex; min-height: 100vh; align-items: center; justify-content: center; }
    .card { background: #fff; padding: 40px 48px; border-radius: 14px; box-shadow: 0 8px 30px rgba(15, 23, 42, 0.08); max-width: 520px; text-align: center; }
    h1 { margin: 0 0 12px; font-size: 24px; color: #1677ff; }
    p { margin: 8px 0; line-height: 1.7; color: #4b5563; font-size: 14px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>{{index.heading}}</h1>
    <p>{{index.body}}</p>
    <p>Powered by EzPanel</p>
  </div>
</body>
</html>
`,
	"404": `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>404 Not Found</title>
  <style>
    body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #f5f7fa; color: #1f2937; display: flex; min-height: 100vh; align-items: center; justify-content: center; }
    .card { background: #fff; padding: 40px 48px; border-radius: 14px; box-shadow: 0 8px 30px rgba(15, 23, 42, 0.08); max-width: 480px; text-align: center; }
    h1 { margin: 0 0 10px; font-size: 48px; color: #1677ff; }
    p { margin: 8px 0; color: #6b7280; font-size: 14px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>404</h1>
    <p>{{404.body}}</p>
  </div>
</body>
</html>
`,
	"not_found": `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{not_found.heading}}</title>
  <style>
    body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #f5f7fa; color: #1f2937; display: flex; min-height: 100vh; align-items: center; justify-content: center; }
    .card { background: #fff; padding: 40px 48px; border-radius: 14px; box-shadow: 0 8px 30px rgba(15, 23, 42, 0.08); max-width: 500px; text-align: center; }
    h1 { margin: 0 0 12px; font-size: 22px; color: #dc2626; }
    p { margin: 8px 0; line-height: 1.7; color: #4b5563; font-size: 14px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>{{not_found.heading}}</h1>
    <p>{{not_found.body}}</p>
  </div>
</body>
</html>
`,
	"stopped": `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{stopped.heading}}</title>
  <style>
    body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #f5f7fa; color: #1f2937; display: flex; min-height: 100vh; align-items: center; justify-content: center; }
    .card { background: #fff; padding: 40px 48px; border-radius: 14px; box-shadow: 0 8px 30px rgba(15, 23, 42, 0.08); max-width: 500px; text-align: center; }
    h1 { margin: 0 0 12px; font-size: 22px; color: #d97706; }
    p { margin: 8px 0; line-height: 1.7; color: #4b5563; font-size: 14px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>{{stopped.heading}}</h1>
    <p>{{stopped.body}}</p>
  </div>
</body>
</html>
`,
	"maintenance": `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{maintenance.heading}}</title>
  <style>
    body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #f5f7fa; color: #1f2937; display: flex; min-height: 100vh; align-items: center; justify-content: center; }
    .card { background: #fff; padding: 40px 48px; border-radius: 14px; box-shadow: 0 8px 30px rgba(15, 23, 42, 0.08); max-width: 500px; text-align: center; }
    h1 { margin: 0 0 12px; font-size: 22px; color: #d97706; }
    p { margin: 8px 0; line-height: 1.7; color: #4b5563; font-size: 14px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>{{maintenance.heading}}</h1>
    <p>{{maintenance.body}}</p>
  </div>
</body>
</html>
`,
}

func (m *Module) pagesDir() string {
	return filepath.Join(filepath.Dir(m.confDir()), "pages")
}

func (m *Module) defaultServerConfPath() string {
	return filepath.Join(m.confDir(), "00-ezpanel-default.conf")
}

func defaultPageHTML(kind string, locale localize.Locale) string {
	template := defaultPageTemplates[kind]
	args := []string{"zh-CN", string(locale)}
	for _, part := range []string{"title", "heading", "body"} {
		key := "{{" + kind + "." + part + "}}"
		if strings.Contains(template, key) {
			args = append(args, key, locale.Render(localize.New("website.default_page."+kind+"."+part)))
		}
	}
	return strings.NewReplacer(args...).Replace(template)
}

func (m *Module) ensureDefaultPages() error {
	dir := m.pagesDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0755)
	locale := store.SystemLocale(m.db)
	for kind, filename := range defaultPageFiles {
		path := filepath.Join(dir, filename)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			if err := atomicWrite(path, []byte(defaultPageHTML(kind, locale)), 0644); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *Module) readDefaultPage(kind string, locale localize.Locale) string {
	filename, ok := defaultPageFiles[kind]
	if !ok {
		return ""
	}
	path := filepath.Join(m.pagesDir(), filename)
	if data, err := os.ReadFile(path); err == nil {
		content := string(data)
		if content != defaultPageHTML(kind, localize.Chinese) && content != defaultPageHTML(kind, localize.English) {
			return content
		}
	}
	return defaultPageHTML(kind, locale)
}

func (m *Module) defaultSiteID() string {
	if m.db == nil {
		return ""
	}
	var row store.Setting
	if err := m.db.First(&row, "key = ?", settingDefaultSiteID).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(row.Value)
}

func normalizeTLSProtocols(list []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(validTLSProtocols))
	for _, item := range list {
		v := strings.TrimSpace(item)
		if !slices.Contains(validTLSProtocols, v) {
			return nil, localize.Error("error.unsupported_tls_version", v)
		}
		seen[v] = true
	}
	for _, proto := range validTLSProtocols {
		if seen[proto] {
			out = append(out, proto)
		}
	}
	if len(out) == 0 {
		return nil, localize.Error("error.keep_at_least_one_tls_version")
	}
	return out, nil
}

func (m *Module) tlsProtocols() []string {
	if m.db == nil {
		return append([]string{}, defaultTLSProtocols...)
	}
	var row store.Setting
	if err := m.db.First(&row, "key = ?", settingTLSProtocols).Error; err != nil {
		return append([]string{}, defaultTLSProtocols...)
	}
	if list, err := normalizeTLSProtocols(strings.Fields(row.Value)); err == nil {
		return list
	}
	return append([]string{}, defaultTLSProtocols...)
}

func (m *Module) tlsProtocolsString() string {
	return strings.Join(m.tlsProtocols(), " ")
}

func (m *Module) resolveDefaultSite(overrideID *string, excludedID string) *store.Website {
	targetID := m.defaultSiteID()
	if overrideID != nil {
		targetID = strings.TrimSpace(*overrideID)
	}
	if targetID == "" || targetID == excludedID {
		return nil
	}
	var site store.Website
	if err := m.db.First(&site, "id = ?", targetID).Error; err != nil || !site.Enabled {
		return nil
	}
	return &site
}

func (m *Module) renderDefaultServer(defaultSite *store.Website) string {
	hasDefault80 := false
	hasDefault443 := false
	if defaultSite != nil && defaultSite.Enabled {
		for _, srv := range siteServers(*defaultSite) {
			if srv.Port == 80 && !srv.SSL {
				hasDefault80 = true
			}
			if srv.Port == 443 && srv.SSL {
				hasDefault443 = true
			}
		}
	}
	var b strings.Builder
	b.WriteString("# 由 ezpanel 管理：默认站点兜底与 HTTPS 防窜站，请勿手工修改。\n")
	if !hasDefault80 {
		fmt.Fprintf(&b, `server {
    listen 80 default_server;
    server_name _;
    root %s;
    location / {
        return 404;
    }
    error_page 404 /not_found.html;
    location = /not_found.html {
        internal;
        root %s;
    }
}
`, m.pagesDir(), m.pagesDir())
	}
	if !hasDefault443 {
		b.WriteString(`server {
    listen 443 ssl http2 default_server;
    server_name _;
    ssl_reject_handshake on;
}
`)
	}
	return b.String()
}

func (m *Module) renderStopped(row store.Website) string {
	var b strings.Builder
	b.WriteString("# 由 ezpanel 管理（{{stopped.heading}}），请通过面板修改。\n")
	tlsStr := m.tlsProtocolsString()
	for _, server := range siteServers(row) {
		fmt.Fprintf(&b, "server {\n    listen %d", server.Port)
		if server.SSL {
			b.WriteString(" ssl http2")
		}
		if slices.ContainsFunc(server.Hosts, func(host string) bool { return strings.HasPrefix(host, "[") }) {
			b.WriteString(";\n    listen [::]:" + strconv.Itoa(server.Port))
			if server.SSL {
				b.WriteString(" ssl http2")
			}
		}
		fmt.Fprintf(&b, ";\n    server_name %s;\n", strings.Join(server.Hosts, " "))
		if server.SSL {
			cert, key := m.bindingCertPaths(row.ID, server.BindingID)
			fmt.Fprintf(&b, "    ssl_certificate \"%s\";\n    ssl_certificate_key \"%s\";\n    ssl_protocols %s;\n", cert, key, tlsStr)
		}
		fmt.Fprintf(&b, "    root %s;\n    location / {\n        return 503;\n    }\n    error_page 503 /stopped.html;\n    location = /stopped.html {\n        internal;\n        root %s;\n    }\n}\n", m.pagesDir(), m.pagesDir())
	}
	return b.String()
}

func (m *Module) applyAllConfigs(ctx context.Context, defaultIDOverride *string, commit func() error, recoveryIDs ...[]string) error {
	return m.packages.ApplicationChange("openresty", func() error {
		state, e := m.packages.Status(ctx, "openresty")
		if e != nil {
			return e
		}
		if !state.Installed || !state.Manageable {
			return pkgmgr.ErrUnsupported
		}
		if err := m.ensureDefaultPages(); err != nil {
			return localize.Error("error.default_page_directory_initialization_failed")
		}
		worker := "nobody"
		if err := m.inspectConfiguration(store.Website{}, true, &worker); err != nil {
			return err
		}
		var rows []store.Website
		query := m.db.WithContext(ctx).Order("id ASC")
		if len(recoveryIDs) != 0 {
			query = query.Where("id IN ?", recoveryIDs[0])
		}
		if err := query.Find(&rows).Error; err != nil {
			return errStorage
		}
		defaultSite := m.resolveDefaultSite(defaultIDOverride, "")
		defID := ""
		if defaultSite != nil {
			defID = defaultSite.ID
		}
		changes := map[string]fileChange{
			m.defaultServerConfPath(): {content: []byte(m.renderDefaultServer(defaultSite)), mode: 0644, exists: true},
		}
		if len(recoveryIDs) != 0 {
			changes = map[string]fileChange{}
		}
		changes[m.accessLogConfPath()] = fileChange{content: []byte(accessLogFormat), mode: 0644, exists: true}
		for _, row := range rows {
			extras, err := m.loadWebsiteExtras(row.ID)
			if err != nil {
				return err
			}
			if err := m.websiteAssetChanges(ctx, row, extras, false, worker, changes); err != nil {
				return err
			}
			changes[m.confPath(row.ID, false)] = fileChange{}
			if row.Enabled {
				content, err := m.effectiveSiteConfig(row, row.ID == defID, extras)
				if err != nil {
					return err
				}
				changes[m.confPath(row.ID, true)] = fileChange{content: []byte(content), mode: 0640, exists: true}
			} else {
				changes[m.confPath(row.ID, true)] = fileChange{content: []byte(m.renderStopped(row)), mode: 0640, exists: true}
			}
		}
		paths, old, err := snapshotFileChanges(changes)
		if err != nil {
			return err
		}
		paths = slices.DeleteFunc(paths, func(path string) bool {
			before, after := old[path], changes[path]
			return before.exists == after.exists && before.mode == after.mode && bytes.Equal(before.content, after.content) &&
				(after.uid == nil || before.uid != nil && *before.uid == *after.uid)
		})
		if len(paths) == 0 {
			return commit()
		}
		running := state.Running != nil && *state.Running
		restore := func(cause error) error {
			for _, p := range paths {
				cause = errors.Join(cause, applyFile(p, old[p]))
			}
			recovery, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if running {
				cause = errors.Join(cause, m.reload(recovery))
			}
			return cause
		}
		for _, p := range paths {
			if err := applyFile(p, changes[p]); err != nil {
				return restore(localize.Error("error.writing_to_openresty_configuration_failed"))
			}
		}
		if err := m.openRestyTest(ctx); err != nil {
			return restore(err)
		}
		if running {
			if err := m.reload(ctx); err != nil {
				return restore(err)
			}
		}
		if err := commit(); err != nil {
			return restore(err)
		}
		return nil
	})
}

func (m *Module) getAdvanced(c *gin.Context) {
	_ = m.ensureDefaultPages()
	pages := make(map[string]string, len(defaultPageFiles))
	for kind := range defaultPageFiles {
		pages[kind] = m.readDefaultPage(kind, localize.FromRequest(c.Request))
	}
	var sites []store.Website
	if err := m.db.Select("id", "name", "domains", "enabled", "ssl_enabled").Order("name ASC").Find(&sites).Error; err != nil {
		failure(c, errStorage)
		return
	}
	siteOptions := make([]gin.H, 0, len(sites))
	for _, s := range sites {
		siteOptions = append(siteOptions, gin.H{
			"id":         s.ID,
			"name":       s.Name,
			"enabled":    s.Enabled,
			"sslEnabled": s.SSLEnabled,
		})
	}
	response.OK(c, gin.H{
		"pages":         pages,
		"defaultSiteId": m.defaultSiteID(),
		"tlsProtocols":  m.tlsProtocols(),
		"sites":         siteOptions,
	})
}

func (m *Module) saveDefaultPage(c *gin.Context) {
	kind := c.Param("kind")
	filename, ok := defaultPageFiles[kind]
	if !ok {
		response.FailEvent(c, response.Invalid, "api.default_page_type_invalid")
		return
	}
	var in struct {
		Content string `json:"content"`
		Reset   bool   `json:"reset"`
	}
	if !response.Bind(c, &in) {
		return
	}
	content := in.Content
	if in.Reset {
		content = defaultPageHTML(kind, localize.FromRequest(c.Request))
	}
	if len(content) > 256<<10 || strings.ContainsRune(content, 0) {
		response.FailEvent(c, response.Invalid, "api.page_content_cannot_exceed_256_kib_or")
		return
	}
	if err := m.ensureDefaultPages(); err != nil {
		failure(c, localize.Error("error.default_page_directory_creation_failed"))
		return
	}
	if err := atomicWrite(filepath.Join(m.pagesDir(), filename), []byte(content), 0644); err != nil {
		failure(c, localize.Error("error.default_page_save_failed"))
		return
	}
	response.OK(c, gin.H{"kind": kind, "content": content})
}

func (m *Module) saveDefaultSite(c *gin.Context) {
	var in struct {
		SiteID string `json:"siteId"`
	}
	if !response.Bind(c, &in) {
		return
	}
	siteID := strings.TrimSpace(in.SiteID)
	if siteID != "" {
		var site store.Website
		if err := m.db.First(&site, "id = ?", siteID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				response.FailEvent(c, response.NotFound, "api.the_selected_site_does_not_exist")
				return
			}
			failure(c, errStorage)
			return
		}
		if !site.Enabled {
			response.FailEvent(c, response.Invalid, "api.the_disabled_site_cannot_be_set_as")
			return
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.applyAllConfigs(c.Request.Context(), &siteID, func() error {
		return m.db.Save(&store.Setting{Key: settingDefaultSiteID, Value: siteID}).Error
	}); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"defaultSiteId": siteID})
}

func (m *Module) saveTLSProtocols(c *gin.Context) {
	var in struct {
		Protocols []string `json:"protocols"`
	}
	if !response.Bind(c, &in) {
		return
	}
	protocols, err := normalizeTLSProtocols(in.Protocols)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	joined := strings.Join(protocols, " ")
	m.mu.Lock()
	defer m.mu.Unlock()
	oldVal := m.tlsProtocolsString()
	if err := m.db.Save(&store.Setting{Key: settingTLSProtocols, Value: joined}).Error; err != nil {
		failure(c, errStorage)
		return
	}
	if err := m.applyAllConfigs(c.Request.Context(), nil, func() error { return nil }); err != nil {
		_ = m.db.Save(&store.Setting{Key: settingTLSProtocols, Value: oldVal}).Error
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"tlsProtocols": protocols})
}
