package website

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const websiteExtrasSettingPrefix = "website_extras_"

var (
	snapIDPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	basicAuthUserPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	hotlinkSuffixPattern = regexp.MustCompile(`^[A-Za-z0-9]{1,16}$`)
	hotlinkDomainPattern = regexp.MustCompile(`^(\*\.)?[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*(:[0-9]{1,5})?$`)
)

// WebsiteExtras holds per-site maintenance mode, basic auth, gzip, static cache, traffic limit and hotlink settings.
type WebsiteExtras struct {
	MaintenanceEnabled  bool     `json:"maintenanceEnabled"`
	MaintenanceHTML     string   `json:"maintenanceHtml"`
	MaintenanceAllowIPs []string `json:"maintenanceAllowIPs"`
	BasicAuthEnabled    bool     `json:"basicAuthEnabled"`
	BasicAuthUser       string   `json:"basicAuthUser"`
	BasicAuthPassHash   string   `json:"basicAuthPassHash,omitempty"`
	GzipEnabled         bool     `json:"gzipEnabled"`
	StaticCacheDays     int      `json:"staticCacheDays"`
	TrafficLimitEnabled bool     `json:"trafficLimitEnabled"`
	TrafficPerServer    int      `json:"trafficPerServer"`
	TrafficPerIP        int      `json:"trafficPerIP"`
	TrafficRateKB       int      `json:"trafficRateKB"`
	HotlinkEnabled      bool     `json:"hotlinkEnabled"`
	HotlinkSuffixes     string   `json:"hotlinkSuffixes"`
	HotlinkDomains      []string `json:"hotlinkDomains"`
	HotlinkReturn       string   `json:"hotlinkReturn"`
	HotlinkAllowEmpty   bool     `json:"hotlinkAllowEmpty"`
	RunDirectory        string   `json:"runDirectory"`
	OpenBasedirDisabled bool     `json:"openBasedirDisabled,omitempty"`
}

type websiteExtrasRequest struct {
	MaintenanceEnabled  bool     `json:"maintenanceEnabled"`
	MaintenanceHTML     string   `json:"maintenanceHtml"`
	MaintenanceAllowIPs []string `json:"maintenanceAllowIPs"`
	BasicAuthEnabled    bool     `json:"basicAuthEnabled"`
	BasicAuthUser       string   `json:"basicAuthUser"`
	BasicAuthPassword   string   `json:"basicAuthPassword"`
	GzipEnabled         bool     `json:"gzipEnabled"`
	StaticCacheDays     int      `json:"staticCacheDays"`
}

type websiteTrafficLimitRequest struct {
	Enabled   bool `json:"enabled"`
	PerServer int  `json:"perServer"`
	PerIP     int  `json:"perIP"`
	RateKB    int  `json:"rateKB"`
}

type websiteHotlinkRequest struct {
	Enabled    bool     `json:"enabled"`
	Suffixes   string   `json:"suffixes"`
	Domains    []string `json:"domains"`
	Return     string   `json:"return"`
	AllowEmpty bool     `json:"allowEmpty"`
}

type websiteRunDirectoryRequest struct {
	RunDirectory       string `json:"runDirectory"`
	OpenBasedirEnabled *bool  `json:"openBasedirEnabled"`
}

type websiteMaintenanceToggleRequest struct {
	Enabled bool `json:"enabled"`
}

type websiteExtrasResponse struct {
	MaintenanceEnabled   bool     `json:"maintenanceEnabled"`
	MaintenanceHTML      string   `json:"maintenanceHtml"`
	MaintenanceAllowIPs  []string `json:"maintenanceAllowIPs"`
	BasicAuthEnabled     bool     `json:"basicAuthEnabled"`
	BasicAuthUser        string   `json:"basicAuthUser"`
	HasBasicAuthPassword bool     `json:"hasBasicAuthPassword"`
	GzipEnabled          bool     `json:"gzipEnabled"`
	StaticCacheDays      int      `json:"staticCacheDays"`
	TrafficLimitEnabled  bool     `json:"trafficLimitEnabled"`
	TrafficPerServer     int      `json:"trafficPerServer"`
	TrafficPerIP         int      `json:"trafficPerIP"`
	TrafficRateKB        int      `json:"trafficRateKB"`
	HotlinkEnabled       bool     `json:"hotlinkEnabled"`
	HotlinkSuffixes      string   `json:"hotlinkSuffixes"`
	HotlinkDomains       []string `json:"hotlinkDomains"`
	HotlinkReturn        string   `json:"hotlinkReturn"`
	HotlinkAllowEmpty    bool     `json:"hotlinkAllowEmpty"`
	RunDirectory         string   `json:"runDirectory"`
	OpenBasedirEnabled   bool     `json:"openBasedirEnabled"`
}

type cloneSiteRequest struct {
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
	Root    string   `json:"root"`
}

type SiteSnapshot struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size"`
	Note      string    `json:"note"`
}

type DiagnoseItem struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, error
	Detail string `json:"detail"`
}

func (m *Module) siteSnapshotsDir(siteID string) string {
	return filepath.Join(m.cfg.DataDir(), "site-snapshots", siteID)
}

func (m *Module) siteExtrasDir(siteID string) string {
	return filepath.Join(m.cfg.Layout().OpenRestyDir(), "site-extras", siteID)
}

func (m *Module) siteHtpasswdPath(siteID string) string {
	return filepath.Join(m.siteExtrasDir(siteID), ".htpasswd")
}

func (m *Module) siteMaintenancePath(siteID string) string {
	return filepath.Join(m.siteExtrasDir(siteID), "maintenance.html")
}

func (m *Module) loadWebsiteExtras(siteID string) (WebsiteExtras, error) {
	if m.db == nil || siteID == "" {
		return WebsiteExtras{}, nil
	}
	var s store.Setting
	if err := m.db.First(&s, "key = ?", websiteExtrasSettingPrefix+siteID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return WebsiteExtras{}, nil
	} else if err != nil {
		return WebsiteExtras{}, errStorage
	}
	var extras WebsiteExtras
	if err := json.Unmarshal([]byte(s.Value), &extras); err != nil {
		return WebsiteExtras{}, localize.Error("error.site_extension_settings_format_invalid")
	}
	return extras, nil
}

func hashBasicAuth(password string) (string, error) {
	if len(password) > 72 || strings.ContainsRune(password, 0) {
		return "", localize.Error("error.access_password_up_to_72_bytes_and")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func writeTrafficLimitZones(b *strings.Builder, row store.Website, extras WebsiteExtras) {
	if !extras.TrafficLimitEnabled {
		return
	}
	if extras.TrafficPerServer > 0 {
		fmt.Fprintf(b, "limit_conn_zone $server_name zone=%s:10m;\n", proxyZone("lserv", row.ID, ""))
	}
	if extras.TrafficPerIP > 0 {
		fmt.Fprintf(b, "limit_conn_zone $binary_remote_addr zone=%s:10m;\n", proxyZone("lip", row.ID, ""))
	}
}

func normalizeHotlinkSuffixes(raw string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '|'
	})
	seen := map[string]struct{}{}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p), "."))
		if ext == "" {
			continue
		}
		if !hotlinkSuffixPattern.MatchString(ext) {
			return nil, localize.Error("website.hotlink_suffix_invalid", p)
		}
		if ext == "php" || ext == "phtml" || ext == "phar" || strings.HasPrefix(ext, "php") && len(ext) == 4 && ext[3] >= '0' && ext[3] <= '9' {
			return nil, localize.Error("website.hotlink_php_suffix", p)
		}
		if _, ok := seen[ext]; ok {
			continue
		}
		seen[ext] = struct{}{}
		out = append(out, ext)
	}
	return out, nil
}

func normalizeHotlinkDomains(raw []string) ([]string, error) {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		host := strings.ToLower(strings.TrimSpace(item))
		host = strings.TrimPrefix(host, "http://")
		host = strings.TrimPrefix(host, "https://")
		host = strings.TrimRight(host, "/")
		if host == "" {
			continue
		}
		if !hotlinkDomainPattern.MatchString(host) {
			return nil, localize.Error("website.hotlink_domain_invalid", item)
		}
		// Nginx valid_referers matches hostnames only (without :port).
		if idx := strings.LastIndex(host, ":"); idx > 0 {
			host = host[:idx]
		}
		if _, ok := seen[host]; ok {
			continue
		}
		seen[host] = struct{}{}
		out = append(out, host)
	}
	return out, nil
}

func normalizeHotlinkReturn(raw string) (string, error) {
	val := strings.TrimSpace(raw)
	if val == "" {
		return "404", nil
	}
	if strings.ContainsAny(val, "\r\n\t ;\"{}$\\") {
		return "", localize.Error("website.hotlink_response_chars")
	}
	if code, err := strconv.Atoi(val); err == nil {
		if code < 400 || code > 599 {
			return "", localize.Error("website.hotlink_status_invalid")
		}
		return strconv.Itoa(code), nil
	}
	if strings.HasPrefix(val, "/") || strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://") {
		return val, nil
	}
	return "", localize.Error("website.hotlink_resource_invalid")
}

func normalizeRunDirectory(raw string) (string, error) {
	val := strings.TrimSpace(raw)
	if val == "" || val == "/" {
		return "", nil
	}
	if strings.ContainsAny(val, "\r\n\t ;\"{}$\\") {
		return "", localize.Error("website.run_dir_chars")
	}
	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return "", localize.Error("website.run_dir_controls")
		}
	}
	cleaned := filepath.ToSlash(filepath.Clean("/" + val))
	if cleaned == "/" || cleaned == "." {
		return "", nil
	}
	if strings.HasPrefix(cleaned, "/..") || strings.Contains(cleaned, "/../") {
		return "", localize.Error("website.run_dir_parent")
	}
	return cleaned, nil
}

func resolveSiteRunRoot(siteRoot, runDir string) string {
	cleaned, err := normalizeRunDirectory(runDir)
	if err != nil || cleaned == "" || strings.TrimSpace(siteRoot) == "" {
		return siteRoot
	}
	return filepath.Join(siteRoot, strings.TrimPrefix(cleaned, "/"))
}

func (m *Module) writeWebsiteExtrasDirectives(b *strings.Builder, row store.Website, extras WebsiteExtras, cacheKey string, isProxy bool) {
	if extras.GzipEnabled {
		b.WriteString("    gzip on;\n    gzip_min_length 1k;\n    gzip_comp_level 5;\n    gzip_types text/plain text/css application/json application/javascript text/xml application/xml text/javascript image/svg+xml;\n")
	}
	if extras.TrafficLimitEnabled {
		if extras.TrafficPerServer > 0 {
			fmt.Fprintf(b, "    limit_conn %s %d;\n", proxyZone("lserv", row.ID, ""), extras.TrafficPerServer)
		}
		if extras.TrafficPerIP > 0 {
			fmt.Fprintf(b, "    limit_conn %s %d;\n", proxyZone("lip", row.ID, ""), extras.TrafficPerIP)
		}
		if extras.TrafficRateKB > 0 {
			fmt.Fprintf(b, "    limit_rate %dk;\n", extras.TrafficRateKB)
		}
	}
	if extras.HotlinkEnabled {
		if suffixes, err := normalizeHotlinkSuffixes(extras.HotlinkSuffixes); err == nil && len(suffixes) > 0 {
			referers := make([]string, 0, len(extras.HotlinkDomains)+3)
			if extras.HotlinkAllowEmpty {
				referers = append(referers, "none", "blocked")
			}
			domains, derr := normalizeHotlinkDomains(extras.HotlinkDomains)
			if derr == nil && len(domains) > 0 {
				referers = append(referers, domains...)
			} else {
				referers = append(referers, "server_names")
			}
			ret, rerr := normalizeHotlinkReturn(extras.HotlinkReturn)
			if rerr != nil || ret == "" {
				ret = "404"
			}
			var actionLine string
			if code, cerr := strconv.Atoi(ret); cerr == nil {
				actionLine = fmt.Sprintf("return %d;", code)
			} else if strings.HasPrefix(ret, "http://") || strings.HasPrefix(ret, "https://") {
				actionLine = fmt.Sprintf("return 302 %q;", ret)
			} else {
				actionLine = fmt.Sprintf("rewrite ^ %q break;", ret)
			}
			if isProxy {
				// 反代/动态运行环境项目不能用独立静态 location 抢占后缀匹配，否则合法静态请求无法转发到后端。
				fmt.Fprintf(b, "    valid_referers %s;\n    set $ezpanel_hotlink \"\";\n    if ($uri ~* \\.(?:%s)$) {\n        set $ezpanel_hotlink \"1\";\n    }\n    if ($invalid_referer) {\n        set $ezpanel_hotlink \"${ezpanel_hotlink}1\";\n    }\n    if ($ezpanel_hotlink = \"11\") {\n        %s\n    }\n",
					strings.Join(referers, " "), strings.Join(suffixes, "|"), actionLine)
			} else {
				fmt.Fprintf(b, "    location ~* \\.(?:%s)$ {\n        valid_referers %s;\n        if ($invalid_referer) {\n            %s\n        }\n    }\n",
					strings.Join(suffixes, "|"), strings.Join(referers, " "), actionLine)
			}
		}
	}
	if extras.BasicAuthEnabled && extras.BasicAuthUser != "" && extras.BasicAuthPassHash != "" {
		htpasswd := m.siteHtpasswdPath(row.ID)
		if !strings.ContainsAny(htpasswd, "\"\\\r\n$") {
			fmt.Fprintf(b, "    auth_basic \"Restricted Access\";\n    auth_basic_user_file \"%s\";\n", htpasswd)
		}
	}
	if extras.MaintenanceEnabled {
		b.WriteString("    set $ezpanel_maint 1;\n    if ($uri = /_ezpanel_maintenance.html) { set $ezpanel_maint 0; }\n    if ($uri ~ ^/[.]well-known/acme-challenge/) { set $ezpanel_maint 0; }\n")
		for _, ip := range extras.MaintenanceAllowIPs {
			if parsed, err := netip.ParseAddr(strings.TrimSpace(ip)); err == nil && parsed.Zone() == "" {
				fmt.Fprintf(b, "    if ($remote_addr = \"%s\") { set $ezpanel_maint 0; }\n", parsed.Unmap())
			}
		}
		maintPath := filepath.Join(m.pagesDir(), defaultPageFiles["maintenance"])
		if strings.TrimSpace(extras.MaintenanceHTML) != "" {
			maintPath = m.siteMaintenancePath(row.ID)
		}
		fmt.Fprintf(b, "    error_page 503 =503 /_ezpanel_maintenance.html;\n    location = /_ezpanel_maintenance.html {\n        internal;\n        auth_basic off;\n        alias %q;\n    }\n    if ($ezpanel_maint = 1) { return 503; }\n", maintPath)
	}
	if cacheKey != "" {
		fmt.Fprintf(b, "    expires $%s;\n", cacheKey)
	}
}

func (m *Module) websiteAssetChanges(ctx context.Context, row store.Website, extras WebsiteExtras, remove bool, worker string, changes map[string]fileChange) error {
	dir := m.siteExtrasDir(row.ID)
	assets := map[string]fileChange{}
	paths, err := filepath.Glob(filepath.Join(dir, "panel_proxy_ca_*.pem"))
	if err != nil {
		return err
	}
	for _, path := range paths {
		assets[path] = fileChange{}
	}
	assets[m.siteHtpasswdPath(row.ID)] = fileChange{}
	assets[m.siteMaintenancePath(row.ID)] = fileChange{}
	if !remove {
		for _, route := range row.ProxyRoutes {
			if route.Enabled && route.TLSVerify != nil && *route.TLSVerify && route.TLSCAPEM != "" {
				assets[m.proxyCAPath(row.ID, route.Path)] = fileChange{content: []byte(route.TLSCAPEM + "\n"), mode: 0600, exists: true}
			}
		}
		hasCustomMaint := extras.MaintenanceEnabled && strings.TrimSpace(extras.MaintenanceHTML) != ""
		if extras.BasicAuthEnabled || hasCustomMaint {
			uid, err := m.packages.OpenRestyWorkerID(ctx, worker)
			if err != nil {
				return err
			}
			if extras.BasicAuthEnabled {
				if !basicAuthUserPattern.MatchString(extras.BasicAuthUser) || extras.BasicAuthPassHash == "" {
					return localize.Error("error.access_authentication_enabled_but_incomplete")
				}
				assets[m.siteHtpasswdPath(row.ID)] = fileChange{content: []byte(extras.BasicAuthUser + ":" + extras.BasicAuthPassHash + "\n"), mode: 0400, exists: true, uid: &uid}
			}
			if hasCustomMaint {
				assets[m.siteMaintenancePath(row.ID)] = fileChange{content: []byte(strings.TrimSpace(extras.MaintenanceHTML)), mode: 0400, exists: true, uid: &uid}
			}
		}
	}
	for path, asset := range assets {
		if asset.exists {
			if strings.ContainsAny(path, "\"\\\r\n$") {
				return localize.Error("error.site_extension_directory_contains_characters_not_supported")
			}
			if err := os.MkdirAll(dir, 0711); err != nil {
				return err
			}
			// 目录仅允许 worker 穿越，密码哈希和维护页只由 worker 读取。
			for _, folder := range []string{filepath.Dir(dir), dir} {
				if err := os.Chmod(folder, 0711); err != nil {
					return err
				}
			}
			changes[path] = asset
		} else if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			changes[path] = asset
		}
	}
	return nil
}

// 恢复旧版本未挂载的站点扩展文件，以及从数据库导入的私有 CA。
func (m *Module) recoverWebsiteAssets(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	if err := m.db.WithContext(ctx).Model(&store.Website{}).
		Where("EXISTS (SELECT 1 FROM settings WHERE key = ? || websites.id) OR instr(proxy_routes, ?) > 0", websiteExtrasSettingPrefix, `"tlsCaPem"`).
		Pluck("id", &ids).Error; err != nil {
		return errStorage
	}
	if len(ids) == 0 {
		return nil
	}
	if err := m.applyAllConfigs(ctx, nil, func() error { return nil }, ids); err != nil {
		return err
	}
	for _, id := range ids {
		m.clearLegacyWebsiteAssets(id)
	}
	return nil
}

func (m *Module) clearLegacyWebsiteAssets(siteID string) {
	dir := filepath.Join(m.cfg.DataDir(), "site-extras", siteID)
	_ = os.Remove(filepath.Join(dir, ".htpasswd"))
	_ = os.Remove(filepath.Join(dir, "maintenance.html"))
	_ = os.Remove(dir)
}

// POST /api/websites/:id/clone
func (m *Module) cloneSite(c *gin.Context) {
	var req cloneSiteRequest
	if !response.Bind(c, &req) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	src, ok := m.row(c)
	if !ok {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Root = strings.TrimSpace(req.Root)
	if req.Name == "" {
		response.FailEvent(c, response.Invalid, "api.please_fill_in_the_name_of_the")
		return
	}
	if len(req.Domains) == 0 {
		response.FailEvent(c, response.Invalid, "api.please_fill_in_at_least_one_domain")
		return
	}
	if req.Root == "" && src.Type == "static" {
		req.Root = filepath.Join(m.cfg.Current().SiteRoot, req.Name)
	}

	routesCopy := make([]store.ProxyRoute, len(src.ProxyRoutes))
	copy(routesCopy, src.ProxyRoutes)

	in := input{
		Name:                  req.Name,
		Domains:               req.Domains,
		Type:                  src.Type,
		ProjectType:           src.ProjectType,
		Root:                  req.Root,
		PHPVersion:            src.PHPVersion,
		ProxyRoutes:           routesCopy,
		Remark:                src.Remark,
		RuntimeEnvironment:    src.RuntimeEnvironment,
		RuntimeVersion:        src.RuntimeVersion,
		RuntimeLaunch:         src.RuntimeLaunch,
		RuntimeEntry:          src.RuntimeEntry,
		RuntimeCommand:        src.RuntimeCommand,
		RuntimePort:           src.RuntimePort,
		RuntimeWorkers:        src.RuntimeWorkers,
		RuntimeThreads:        src.RuntimeThreads,
		RuntimeTimeout:        src.RuntimeTimeout,
		RuntimeFile:           src.RuntimeFile,
		RuntimeAutoStart:      src.RuntimeAutoStart,
		RuntimePackageManager: src.RuntimePackageManager,
		RuntimeScript:         src.RuntimeScript,
		RuntimeEnv:            m.runtimeEnv(src),
	}

	row, err := m.validate(in, store.Website{ID: store.ID(), Enabled: true})
	if err == nil {
		err = m.enforceNonAdminSiteRoot(c, row.Root)
	}
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	row.RewriteRule = src.RewriteRule
	row.LegacyPHPFallback = src.LegacyPHPFallback
	row.RedirectEnabled = src.RedirectEnabled
	row.RedirectTarget = src.RedirectTarget
	row.RedirectCode = src.RedirectCode
	row.RedirectKeepURI = src.RedirectKeepURI
	if row.RuntimeEnvironment != "" {
		row.Enabled = false
	}

	cleanup, err := prepareRoot(&row, m.cfg.Current().SiteRoot, "", m.readDefaultPage("index", localize.FromRequest(c.Request)))
	if err != nil {
		failure(c, err)
		return
	}

	c.Set("panel.auditResource", row.ID)
	c.Set("panel.auditName", row.Name)
	auditSite(c, "audit.website.clone", localize.New("audit.website.source", src.Name), localize.New("audit.website.domains", strings.Join(websiteDomains(row), ", ")))

	if err := m.changeProject(c.Request.Context(), &row, store.Website{}, false, func() error {
		return m.createSiteRecord(&row)
	}); err != nil {
		cleanup()
		failure(c, err)
		return
	}
	response.OK(c, m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request)))
}

const manualSnapshotHeader = "# ezpanel: manual configuration snapshot\n"

func (m *Module) readSiteConfBytes(row store.Website) ([]byte, error) {
	if !row.Enabled && row.ConfigOverride != "" {
		return []byte(row.ConfigOverride), nil
	}
	data, err := os.ReadFile(m.confPath(row.ID, true))
	if os.IsNotExist(err) && !row.Enabled {
		data, err = os.ReadFile(m.confPath(row.ID, false))
	}
	if err != nil {
		return nil, localize.Error("error.site_profile_not_readable")
	}
	return data, nil
}

func (m *Module) saveSnapshotForSite(row store.Website, note string) (SiteSnapshot, error) {
	data, err := m.readSiteConfBytes(row)
	if err != nil {
		return SiteSnapshot{}, err
	}
	dir := m.siteSnapshotsDir(row.ID)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return SiteSnapshot{}, localize.Error("error.failed_to_create_snapshot_directory")
	}
	now := time.Now()
	id := now.Format("20060102-150405")
	confPath := filepath.Join(dir, id+".conf")
	if _, err := os.Stat(confPath); err == nil {
		id = fmt.Sprintf("%s-%03d", id, now.Nanosecond()/1e6)
		confPath = filepath.Join(dir, id+".conf")
	}
	if row.ConfigOverride != "" {
		data = append([]byte(manualSnapshotHeader), data...)
	}
	if err := atomicWrite(confPath, data, 0640); err != nil {
		return SiteSnapshot{}, localize.Error("error.writing_to_configuration_snapshot_failed")
	}
	note = strings.TrimSpace(note)
	if chars := []rune(note); len(chars) > 200 {
		note = string(chars[:200])
	}
	if note != "" {
		_ = atomicWrite(filepath.Join(dir, id+".note"), []byte(note), 0640)
	}
	return SiteSnapshot{
		ID:        id,
		CreatedAt: now,
		Size:      int64(len(data)),
		Note:      note,
	}, nil
}

// GET /api/websites/:id/snapshots
func (m *Module) listSnapshots(c *gin.Context) {
	page, size, valid := response.Page(c, 100, 8)
	if !valid {
		return
	}
	row, ok := m.row(c)
	if !ok {
		return
	}
	dir := m.siteSnapshotsDir(row.ID)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		response.OK(c, gin.H{"list": []SiteSnapshot{}, "total": 0})
		return
	}
	if err != nil {
		failure(c, localize.Error("error.failed_to_read_snapshot_list"))
		return
	}
	list := make([]SiteSnapshot, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".conf") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".conf")
		info, err := entry.Info()
		if err != nil {
			continue
		}
		list = append(list, SiteSnapshot{
			ID:        id,
			CreatedAt: info.ModTime(),
			Size:      info.Size(),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		}
		return list[i].ID > list[j].ID
	})
	total := len(list)
	if response.PageRequested(c) {
		list = response.PageSlice(list, page, size)
	}
	for i := range list {
		note, _ := os.ReadFile(filepath.Join(dir, list[i].ID+".note"))
		list[i].Note = strings.TrimSpace(string(note))
	}
	response.OK(c, gin.H{"list": list, "total": total})
}

// POST /api/websites/:id/snapshots
func (m *Module) createSnapshot(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)
	snap, err := m.saveSnapshotForSite(row, req.Note)
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, snap)
}

// POST /api/websites/:id/snapshots/:snapId/restore
func (m *Module) restoreSnapshot(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	release, err := m.tasks.Acquire("website:" + row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	snapID := strings.TrimSpace(c.Param("snapId"))
	if !snapIDPattern.MatchString(snapID) || strings.Contains(snapID, "..") {
		response.FailEvent(c, response.Invalid, "api.the_snapshot_s_not_working")
		return
	}
	snapPath := filepath.Join(m.siteSnapshotsDir(row.ID), snapID+".conf")
	snapData, err := os.ReadFile(snapPath)
	if os.IsNotExist(err) {
		response.FailEvent(c, response.NotFound, "api.configure_snapshot_does_not_exist")
		return
	}
	if err != nil {
		failure(c, localize.Error("error.failed_to_read_configuration_snapshot"))
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.db.First(&row, "id = ?", row.ID).Error; err != nil {
		failure(c, err)
		return
	}
	candidate, manualSnapshot := strings.CutPrefix(string(snapData), manualSnapshotHeader)
	if row.ConfigOverride != "" || manualSnapshot {
		if !auth.RequireAdminSession(c) {
			return
		}
		_, base, err := m.siteConfiguration(row, true)
		if err != nil {
			failure(c, err)
			return
		}
		if !managedDirectivesPreserved(base, candidate) {
			response.FailEvent(c, response.Invalid, "api.website_configuration_managed_directives")
			return
		}
		if _, err := m.saveSnapshotForSite(row, "还原前自动备份"); err != nil {
			failure(c, err)
			return
		}
		if err := m.installSiteConfiguration(c.Request.Context(), row, candidate, base); err != nil {
			failure(c, err)
			return
		}
		auditSite(c, "audit.website.restore_snapshot", localize.New("audit.website.snapshot", snapID))
		response.OK(c, gin.H{"restored": snapID})
		return
	}
	targetPath := m.confPath(row.ID, true)
	if _, err := os.Stat(targetPath); os.IsNotExist(err) && !row.Enabled {
		targetPath = m.confPath(row.ID, false)
	}

	err = m.packages.ApplicationChange("openresty", func() error {
		state, e := m.packages.Status(c.Request.Context(), "openresty")
		if e != nil {
			return e
		}
		if !state.Installed || !state.Manageable {
			return pkgmgr.ErrUnsupported
		}
		_, before, err := snapshotFileChanges(map[string]fileChange{targetPath: {}})
		if err != nil {
			return err
		}
		if before[targetPath].exists {
			if _, err := m.saveSnapshotForSite(row, "还原前自动备份"); err != nil {
				return err
			}
		}
		restore := func(cause error) error {
			restoreErr := applyFile(targetPath, before[targetPath])
			if running := state.Running != nil && *state.Running; running && restoreErr == nil {
				recovery, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				restoreErr = m.reload(recovery)
			}
			return errors.Join(cause, restoreErr)
		}
		if err := atomicWrite(targetPath, snapData, 0640); err != nil {
			return localize.Error("error.writing_site_configuration_failed")
		}
		if err := m.openRestyTest(c.Request.Context()); err != nil {
			return restore(err)
		}
		if state.Running != nil && *state.Running {
			if err := m.reload(c.Request.Context()); err != nil {
				return restore(err)
			}
		}
		return nil
	})
	if err != nil {
		failure(c, err)
		return
	}
	auditSite(c, "audit.website.restore_snapshot", localize.New("audit.website.snapshot", snapID))
	response.OK(c, gin.H{"restored": snapID})
}

// GET /api/websites/:id/diagnose
func (m *Module) diagnoseSite(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	domains := websiteDomains(row)
	primaryBinding := ""
	if len(domains) > 0 {
		primaryBinding = domains[0]
	}
	primaryHost, primaryPort := splitBinding(primaryBinding)
	cleanHost := strings.Trim(primaryHost, "[]")
	locale := localize.FromRequest(c.Request)
	checks := make([]DiagnoseItem, 0, 5)

	// 1. Primary domain DNS resolution
	if cleanHost == "" {
		checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.dns")), Status: "error", Detail: locale.Render(localize.New("diagnostic.website.no_domains"))})
	} else if net.ParseIP(cleanHost) != nil {
		checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.dns")), Status: "warn", Detail: locale.Render(localize.New("diagnostic.website.ip_binding", cleanHost))})
	} else {
		lookupHost := strings.TrimPrefix(cleanHost, "*.")
		dnsCtx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		addrs, err := net.DefaultResolver.LookupHost(dnsCtx, lookupHost)
		cancel()
		if err != nil || len(addrs) == 0 {
			detail := locale.Render(localize.New("diagnostic.website.dns_failed"))
			if err != nil {
				detail = locale.Render(localize.New("diagnostic.website.dns_error", err))
			}
			checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.dns")), Status: "error", Detail: detail})
		} else {
			checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.dns")), Status: "ok", Detail: fmt.Sprintf("%s → %s", lookupHost, strings.Join(addrs, ", "))})
		}
	}

	// 2. Local port 80 / 443 TCP reachability
	checkPort := func(port int) DiagnoseItem {
		name := locale.Render(localize.New("diagnostic.website.port_reachability", port))
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
		if err != nil {
			return DiagnoseItem{Name: name, Status: "error", Detail: locale.Render(localize.New("diagnostic.website.port_unreachable", port, err))}
		}
		_ = conn.Close()
		return DiagnoseItem{Name: name, Status: "ok", Detail: locale.Render(localize.New("diagnostic.website.port_listening", port))}
	}
	httpPort := primaryPort
	if httpPort <= 0 {
		httpPort = 80
	}
	checks = append(checks, checkPort(httpPort))
	if row.SSLEnabled {
		checks = append(checks, checkPort(443))
	}

	// 3. SSL certificate validity & days remaining
	if !row.SSLEnabled {
		checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.certificate")), Status: "warn", Detail: locale.Render(localize.New("diagnostic.website.https_disabled"))})
	} else {
		bindings := m.effectiveSSLBindings(row)
		var certPath string
		if len(bindings) > 0 {
			certPath, _ = m.bindingCertPaths(row.ID, bindings[0].ID)
		} else {
			certPath, _ = m.certPaths(row.ID)
		}
		certBytes, err := os.ReadFile(certPath)
		if err != nil {
			checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.certificate")), Status: "error", Detail: locale.Render(localize.New("diagnostic.website.certificate_unreadable"))})
		} else {
			block, _ := pem.Decode(certBytes)
			if block == nil {
				checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.certificate")), Status: "error", Detail: locale.Render(localize.New("diagnostic.website.invalid_pem"))})
			} else if cert, err := x509.ParseCertificate(block.Bytes); err != nil {
				checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.certificate")), Status: "error", Detail: locale.Render(localize.New("diagnostic.website.invalid_certificate", err))})
			} else {
				daysLeft := int(time.Until(cert.NotAfter).Hours() / 24)
				switch {
				case time.Now().After(cert.NotAfter):
					checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.certificate")), Status: "error", Detail: locale.Render(localize.New("diagnostic.website.certificate_expired", cert.NotAfter.Format("2006-01-02")))})
				case daysLeft <= 14:
					checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.certificate")), Status: "warn", Detail: locale.Render(localize.New("diagnostic.website.certificate_expiring", daysLeft, cert.NotAfter.Format("2006-01-02")))})
				default:
					checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.certificate")), Status: "ok", Detail: locale.Render(localize.New("diagnostic.website.certificate_valid", daysLeft, cert.NotAfter.Format("2006-01-02")))})
				}
			}
		}
	}

	// 4. Local HTTP probe
	client := &http.Client{
		Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	probeURL := fmt.Sprintf("http://127.0.0.1:%d/", httpPort)
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, probeURL, nil)
	if err == nil {
		if cleanHost != "" {
			req.Host = strings.TrimPrefix(cleanHost, "*.")
		}
		resp, err := client.Do(req)
		if err != nil {
			checks = append(checks, DiagnoseItem{Name: locale.Render(localize.New("diagnostic.website.local_http")), Status: "error", Detail: locale.Render(localize.New("diagnostic.website.http_request_failed", err))})
		} else {
			_ = resp.Body.Close()
			status := "ok"
			if resp.StatusCode >= 500 {
				status = "error"
			} else if resp.StatusCode >= 400 {
				status = "warn"
			}
			checks = append(checks, DiagnoseItem{
				Name:   locale.Render(localize.New("diagnostic.website.local_http")),
				Status: status,
				Detail: locale.Render(localize.New("diagnostic.website.http_response", resp.StatusCode, http.StatusText(resp.StatusCode), req.Host)),
			})
		}
	}

	response.OK(c, gin.H{
		"siteId":    row.ID,
		"siteName":  row.Name,
		"domain":    primaryBinding,
		"checkedAt": time.Now(),
		"checks":    checks,
	})
}

func buildWebsiteExtrasResponse(extras WebsiteExtras) websiteExtrasResponse {
	allowIPs := extras.MaintenanceAllowIPs
	if allowIPs == nil {
		allowIPs = []string{}
	}
	hotlinkDomains := extras.HotlinkDomains
	if hotlinkDomains == nil {
		hotlinkDomains = []string{}
	}
	return websiteExtrasResponse{
		MaintenanceEnabled:   extras.MaintenanceEnabled,
		MaintenanceHTML:      extras.MaintenanceHTML,
		MaintenanceAllowIPs:  allowIPs,
		BasicAuthEnabled:     extras.BasicAuthEnabled,
		BasicAuthUser:        extras.BasicAuthUser,
		HasBasicAuthPassword: extras.BasicAuthPassHash != "",
		GzipEnabled:          extras.GzipEnabled,
		StaticCacheDays:      extras.StaticCacheDays,
		TrafficLimitEnabled:  extras.TrafficLimitEnabled,
		TrafficPerServer:     extras.TrafficPerServer,
		TrafficPerIP:         extras.TrafficPerIP,
		TrafficRateKB:        extras.TrafficRateKB,
		HotlinkEnabled:       extras.HotlinkEnabled,
		HotlinkSuffixes:      extras.HotlinkSuffixes,
		HotlinkDomains:       hotlinkDomains,
		HotlinkReturn:        extras.HotlinkReturn,
		HotlinkAllowEmpty:    extras.HotlinkAllowEmpty,
		RunDirectory:         extras.RunDirectory,
		OpenBasedirEnabled:   !extras.OpenBasedirDisabled,
	}
}

// GET /api/websites/:id/extras
func (m *Module) getExtras(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	extras, err := m.loadWebsiteExtras(row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, buildWebsiteExtrasResponse(extras))
}

// PUT /api/websites/:id/extras
func (m *Module) saveExtras(c *gin.Context) {
	var req websiteExtrasRequest
	if !response.Bind(c, &req) {
		return
	}
	release, err := m.tasks.Acquire("website:" + c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	row, ok := m.row(c)
	if !ok {
		return
	}
	existing, err := m.loadWebsiteExtras(row.ID)
	if err != nil {
		failure(c, err)
		return
	}

	if req.StaticCacheDays < 0 || req.StaticCacheDays > 3650 {
		response.FailEvent(c, response.Invalid, "api.static_resource_cache_days_between_0_and")
		return
	}
	cleanAllowIPs := make([]string, 0, len(req.MaintenanceAllowIPs))
	for _, raw := range req.MaintenanceAllowIPs {
		ip := strings.TrimSpace(raw)
		if ip == "" {
			continue
		}
		parsed, err := netip.ParseAddr(ip)
		if err != nil || parsed.Zone() != "" {
			response.FailEvent(c, response.Invalid, "api.invalid_ip_format_for_maintaining_mode_white", ip)
			return
		}
		cleanAllowIPs = append(cleanAllowIPs, parsed.Unmap().String())
	}

	passHash := existing.BasicAuthPassHash
	if req.BasicAuthPassword != "" {
		passHash, err = hashBasicAuth(req.BasicAuthPassword)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	req.BasicAuthUser = strings.TrimSpace(req.BasicAuthUser)
	if req.BasicAuthEnabled {
		if !basicAuthUserPattern.MatchString(req.BasicAuthUser) {
			response.FailEvent(c, response.Invalid, "api.access_authentication_username_only_supports_letters_numbers")
			return
		}
		if passHash == "" {
			response.FailEvent(c, response.Invalid, "api.please_set_access_password_when_you_enable")
			return
		}
	}

	next := existing
	next.MaintenanceEnabled = req.MaintenanceEnabled
	next.MaintenanceHTML = req.MaintenanceHTML
	next.MaintenanceAllowIPs = cleanAllowIPs
	next.BasicAuthEnabled = req.BasicAuthEnabled
	next.BasicAuthUser = req.BasicAuthUser
	next.BasicAuthPassHash = passHash
	next.GzipEnabled = req.GzipEnabled
	next.StaticCacheDays = req.StaticCacheDays

	rawJSON, err := json.Marshal(next)
	if err != nil {
		failure(c, errStorage)
		return
	}
	commit := func() error {
		return m.db.Save(&store.Setting{Key: websiteExtrasSettingPrefix + row.ID, Value: string(rawJSON)}).Error
	}
	if err := m.changeWithCertificate(c.Request.Context(), row, false, "", nil, nil, commit, &next); err != nil {
		failure(c, err)
		return
	}

	auditSite(c, "audit.website.edit_runtime_options",
		localize.New("audit.website.maintenance", auditSwitch(next.MaintenanceEnabled)),
		localize.New("audit.website.basic_auth", auditSwitch(next.BasicAuthEnabled)),
		localize.New("audit.website.gzip", auditSwitch(next.GzipEnabled)),
		localize.New("audit.website.static_cache_days", next.StaticCacheDays),
	)
	response.OK(c, buildWebsiteExtrasResponse(next))
}

// PUT /api/websites/:id/traffic-limit
func (m *Module) saveTrafficLimit(c *gin.Context) {
	var req websiteTrafficLimitRequest
	if !response.Bind(c, &req) {
		return
	}
	if req.PerServer < 0 || req.PerServer > 100000 || req.PerIP < 0 || req.PerIP > 100000 || req.RateKB < 0 || req.RateKB > 1048576 {
		response.FailEvent(c, response.Invalid, "website.traffic_limit_range")
		return
	}
	if req.Enabled && req.PerServer == 0 && req.PerIP == 0 && req.RateKB == 0 {
		response.FailEvent(c, response.Invalid, "website.traffic_limit_required")
		return
	}
	release, err := m.tasks.Acquire("website:" + c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	row, ok := m.row(c)
	if !ok {
		return
	}
	next, err := m.loadWebsiteExtras(row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	next.TrafficLimitEnabled = req.Enabled
	next.TrafficPerServer = req.PerServer
	next.TrafficPerIP = req.PerIP
	next.TrafficRateKB = req.RateKB

	rawJSON, err := json.Marshal(next)
	if err != nil {
		failure(c, errStorage)
		return
	}
	commit := func() error {
		return m.db.Save(&store.Setting{Key: websiteExtrasSettingPrefix + row.ID, Value: string(rawJSON)}).Error
	}
	if err := m.changeWithCertificate(c.Request.Context(), row, false, "", nil, nil, commit, &next); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, buildWebsiteExtrasResponse(next))
}

// PUT /api/websites/:id/hotlink
func (m *Module) saveHotlink(c *gin.Context) {
	var req websiteHotlinkRequest
	if !response.Bind(c, &req) {
		return
	}
	suffixes, err := normalizeHotlinkSuffixes(req.Suffixes)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if req.Enabled && len(suffixes) == 0 {
		response.FailEvent(c, response.Invalid, "website.hotlink_suffix_required")
		return
	}
	domains, err := normalizeHotlinkDomains(req.Domains)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	ret, err := normalizeHotlinkReturn(req.Return)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	release, err := m.tasks.Acquire("website:" + c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	row, ok := m.row(c)
	if !ok {
		return
	}
	next, err := m.loadWebsiteExtras(row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	next.HotlinkEnabled = req.Enabled
	next.HotlinkSuffixes = strings.Join(suffixes, ",")
	next.HotlinkDomains = domains
	next.HotlinkReturn = ret
	next.HotlinkAllowEmpty = req.AllowEmpty

	rawJSON, err := json.Marshal(next)
	if err != nil {
		failure(c, errStorage)
		return
	}
	commit := func() error {
		return m.db.Save(&store.Setting{Key: websiteExtrasSettingPrefix + row.ID, Value: string(rawJSON)}).Error
	}
	if err := m.changeWithCertificate(c.Request.Context(), row, false, "", nil, nil, commit, &next); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, buildWebsiteExtrasResponse(next))
}

// GET /api/websites/:id/subdirs
func (m *Module) listSiteSubdirs(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	dirs := []string{"/"}
	root := strings.TrimSpace(row.Root)
	if root != "" {
		if entries, err := os.ReadDir(root); err == nil {
			skip := map[string]bool{"node_modules": true, "vendor": true, "runtime": true, "storage": true}
			for _, entry := range entries {
				name := entry.Name()
				if !entry.IsDir() || strings.HasPrefix(name, ".") || skip[name] {
					continue
				}
				if normalized, nerr := normalizeRunDirectory(name); nerr == nil && normalized != "" {
					dirs = append(dirs, normalized)
				}
			}
		}
	}
	sort.Strings(dirs[1:])
	response.OK(c, dirs)
}

// PUT /api/websites/:id/run-directory
func (m *Module) saveRunDirectory(c *gin.Context) {
	var req websiteRunDirectoryRequest
	if !response.Bind(c, &req) {
		return
	}
	runDir, err := normalizeRunDirectory(req.RunDirectory)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	release, err := m.tasks.Acquire("website:" + c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	row, ok := m.row(c)
	if !ok {
		return
	}
	if row.Type != "static" || strings.TrimSpace(row.Root) == "" {
		response.FailEvent(c, response.Invalid, "website.run_dir_unsupported")
		return
	}
	if runDir != "" {
		target := resolveSiteRunRoot(row.Root, runDir)
		info, statErr := os.Stat(target)
		if statErr != nil || !info.IsDir() {
			response.FailEvent(c, response.Invalid, "website.run_dir_missing")
			return
		}
		realRoot, rErr := filepath.EvalSymlinks(row.Root)
		realTarget, tErr := filepath.EvalSymlinks(target)
		if rErr == nil && tErr == nil {
			rel, relErr := filepath.Rel(realRoot, realTarget)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				response.FailEvent(c, response.Invalid, "website.run_dir_outside_site")
				return
			}
		}
	}

	next, err := m.loadWebsiteExtras(row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	next.RunDirectory = runDir
	if req.OpenBasedirEnabled != nil {
		next.OpenBasedirDisabled = !*req.OpenBasedirEnabled
	}
	rawJSON, err := json.Marshal(next)
	if err != nil {
		failure(c, errStorage)
		return
	}
	commit := func() error {
		return m.db.Save(&store.Setting{Key: websiteExtrasSettingPrefix + row.ID, Value: string(rawJSON)}).Error
	}
	if err := m.changeWithCertificate(c.Request.Context(), row, false, "", nil, nil, commit, &next); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, buildWebsiteExtrasResponse(next))
}

// PUT /api/websites/:id/maintenance
func (m *Module) toggleMaintenance(c *gin.Context) {
	var req websiteMaintenanceToggleRequest
	if !response.Bind(c, &req) {
		return
	}
	release, err := m.tasks.Acquire("website:" + c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	row, ok := m.row(c)
	if !ok {
		return
	}
	next, err := m.loadWebsiteExtras(row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	next.MaintenanceEnabled = req.Enabled
	rawJSON, err := json.Marshal(next)
	if err != nil {
		failure(c, errStorage)
		return
	}
	commit := func() error {
		return m.db.Save(&store.Setting{Key: websiteExtrasSettingPrefix + row.ID, Value: string(rawJSON)}).Error
	}
	if err := m.changeWithCertificate(c.Request.Context(), row, false, "", nil, nil, commit, &next); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, buildWebsiteExtrasResponse(next))
}
