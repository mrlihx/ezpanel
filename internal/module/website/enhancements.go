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

	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const websiteExtrasSettingPrefix = "website_extras_"

const defaultMaintenanceHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>站点维护中</title>
  <style>
    body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #f5f7fa; color: #1f2937; display: flex; min-height: 100vh; align-items: center; justify-content: center; }
    .card { background: #fff; padding: 40px 48px; border-radius: 14px; box-shadow: 0 8px 30px rgba(15, 23, 42, 0.08); max-width: 500px; text-align: center; }
    h1 { margin: 0 0 12px; font-size: 24px; color: #d97706; }
    p { margin: 8px 0; line-height: 1.7; color: #4b5563; font-size: 14px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>站点维护中</h1>
    <p>系统正在进行例行维护升级，预计很快恢复访问，请稍后再试。</p>
  </div>
</body>
</html>
`

var (
	snapIDPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	basicAuthUserPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// WebsiteExtras holds per-site maintenance mode, basic auth, gzip and static cache settings.
type WebsiteExtras struct {
	MaintenanceEnabled  bool     `json:"maintenanceEnabled"`
	MaintenanceHTML     string   `json:"maintenanceHtml"`
	MaintenanceAllowIPs []string `json:"maintenanceAllowIPs"`
	BasicAuthEnabled    bool     `json:"basicAuthEnabled"`
	BasicAuthUser       string   `json:"basicAuthUser"`
	BasicAuthPassHash   string   `json:"basicAuthPassHash,omitempty"`
	GzipEnabled         bool     `json:"gzipEnabled"`
	StaticCacheDays     int      `json:"staticCacheDays"`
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

type websiteExtrasResponse struct {
	MaintenanceEnabled   bool     `json:"maintenanceEnabled"`
	MaintenanceHTML      string   `json:"maintenanceHtml"`
	MaintenanceAllowIPs  []string `json:"maintenanceAllowIPs"`
	BasicAuthEnabled     bool     `json:"basicAuthEnabled"`
	BasicAuthUser        string   `json:"basicAuthUser"`
	HasBasicAuthPassword bool     `json:"hasBasicAuthPassword"`
	GzipEnabled          bool     `json:"gzipEnabled"`
	StaticCacheDays      int      `json:"staticCacheDays"`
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
		return WebsiteExtras{}, errors.New("站点扩展设置格式无效")
	}
	return extras, nil
}

func hashBasicAuth(password string) (string, error) {
	if len(password) > 72 || strings.ContainsRune(password, 0) {
		return "", errors.New("访问密码最多 72 字节，且不能包含空字符")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (m *Module) writeWebsiteExtrasDirectives(b *strings.Builder, row store.Website, extras WebsiteExtras, cacheKey string) {
	if extras.GzipEnabled {
		b.WriteString("    gzip on;\n    gzip_min_length 1k;\n    gzip_comp_level 5;\n    gzip_types text/plain text/css application/json application/javascript text/xml application/xml text/javascript image/svg+xml;\n")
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
		fmt.Fprintf(b, "    error_page 503 =503 /_ezpanel_maintenance.html;\n    location = /_ezpanel_maintenance.html {\n        internal;\n        auth_basic off;\n        alias %q;\n    }\n    if ($ezpanel_maint = 1) { return 503; }\n", m.siteMaintenancePath(row.ID))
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
		if extras.BasicAuthEnabled || extras.MaintenanceEnabled {
			uid, err := m.packages.OpenRestyWorkerID(ctx, worker)
			if err != nil {
				return err
			}
			if extras.BasicAuthEnabled {
				if !basicAuthUserPattern.MatchString(extras.BasicAuthUser) || extras.BasicAuthPassHash == "" {
					return errors.New("启用了访问认证但凭据不完整")
				}
				assets[m.siteHtpasswdPath(row.ID)] = fileChange{content: []byte(extras.BasicAuthUser + ":" + extras.BasicAuthPassHash + "\n"), mode: 0400, exists: true, uid: &uid}
			}
			if extras.MaintenanceEnabled {
				html := strings.TrimSpace(extras.MaintenanceHTML)
				if html == "" {
					html = defaultMaintenanceHTML
				}
				assets[m.siteMaintenancePath(row.ID)] = fileChange{content: []byte(html), mode: 0400, exists: true, uid: &uid}
			}
		}
	}
	for path, asset := range assets {
		if asset.exists {
			if strings.ContainsAny(path, "\"\\\r\n$") {
				return errors.New("站点扩展目录包含 OpenResty 不支持的字符")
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
		response.Fail(c, response.Invalid, "请填写新站点名称")
		return
	}
	if len(req.Domains) == 0 {
		response.Fail(c, response.Invalid, "请至少填写一个域名")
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
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	row.RewriteRule = src.RewriteRule
	row.RedirectEnabled = src.RedirectEnabled
	row.RedirectTarget = src.RedirectTarget
	row.RedirectCode = src.RedirectCode
	row.RedirectKeepURI = src.RedirectKeepURI
	if row.RuntimeEnvironment != "" {
		row.Enabled = false
	}

	cleanup, err := prepareRoot(&row, m.cfg.Current().SiteRoot, "", m.readDefaultPage("index"))
	if err != nil {
		failure(c, err)
		return
	}

	c.Set("panel.auditResource", row.ID)
	c.Set("panel.auditName", row.Name)
	auditSite(c, "克隆网站", "源站点 "+src.Name, "绑定域名 "+strings.Join(websiteDomains(row), "、"))

	if err := m.changeProject(c.Request.Context(), &row, store.Website{}, false, func() error {
		return m.createSiteRecord(&row)
	}); err != nil {
		cleanup()
		failure(c, err)
		return
	}
	response.OK(c, m.view(row, m.running(c.Request.Context())))
}

func (m *Module) readSiteConfBytes(row store.Website) ([]byte, error) {
	data, err := os.ReadFile(m.confPath(row.ID, true))
	if os.IsNotExist(err) && !row.Enabled {
		data, err = os.ReadFile(m.confPath(row.ID, false))
	}
	if err != nil {
		return nil, errors.New("站点配置文件无法读取")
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
		return SiteSnapshot{}, errors.New("创建快照目录失败")
	}
	now := time.Now()
	id := now.Format("20060102-150405")
	confPath := filepath.Join(dir, id+".conf")
	if _, err := os.Stat(confPath); err == nil {
		id = fmt.Sprintf("%s-%03d", id, now.Nanosecond()/1e6)
		confPath = filepath.Join(dir, id+".conf")
	}
	if err := atomicWrite(confPath, data, 0640); err != nil {
		return SiteSnapshot{}, errors.New("写入配置快照失败")
	}
	note = strings.TrimSpace(note)
	if len(note) > 200 {
		note = note[:200]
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
		failure(c, errors.New("读取快照列表失败"))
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
	snapID := strings.TrimSpace(c.Param("snapId"))
	if !snapIDPattern.MatchString(snapID) || strings.Contains(snapID, "..") {
		response.Fail(c, response.Invalid, "快照标识无效")
		return
	}
	snapPath := filepath.Join(m.siteSnapshotsDir(row.ID), snapID+".conf")
	snapData, err := os.ReadFile(snapPath)
	if os.IsNotExist(err) {
		response.Fail(c, response.NotFound, "配置快照不存在")
		return
	}
	if err != nil {
		failure(c, errors.New("读取配置快照失败"))
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Auto-save current config before restoring
	_, _ = m.saveSnapshotForSite(row, "还原前自动备份")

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
		oldData, oldErr := os.ReadFile(targetPath)
		if err := atomicWrite(targetPath, snapData, 0640); err != nil {
			return errors.New("写入站点配置失败")
		}
		if err := m.openRestyTest(c.Request.Context()); err != nil {
			if oldErr == nil {
				_ = atomicWrite(targetPath, oldData, 0640)
			}
			return err
		}
		if state.Running != nil && *state.Running {
			if err := m.reload(c.Request.Context()); err != nil {
				if oldErr == nil {
					_ = atomicWrite(targetPath, oldData, 0640)
				}
				return err
			}
		}
		return nil
	})
	if err != nil {
		failure(c, err)
		return
	}
	auditSite(c, "还原配置快照", "快照 "+snapID)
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
	checks := make([]DiagnoseItem, 0, 5)

	// 1. Primary domain DNS resolution
	if cleanHost == "" {
		checks = append(checks, DiagnoseItem{Name: "域名 DNS 解析", Status: "error", Detail: "站点未绑定任何域名"})
	} else if net.ParseIP(cleanHost) != nil {
		checks = append(checks, DiagnoseItem{Name: "域名 DNS 解析", Status: "warn", Detail: "主绑定为 IP 地址（" + cleanHost + "），无需 DNS 解析"})
	} else {
		lookupHost := strings.TrimPrefix(cleanHost, "*.")
		dnsCtx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		addrs, err := net.DefaultResolver.LookupHost(dnsCtx, lookupHost)
		cancel()
		if err != nil || len(addrs) == 0 {
			detail := "解析失败"
			if err != nil {
				detail = "解析失败：" + err.Error()
			}
			checks = append(checks, DiagnoseItem{Name: "域名 DNS 解析", Status: "error", Detail: detail})
		} else {
			checks = append(checks, DiagnoseItem{Name: "域名 DNS 解析", Status: "ok", Detail: fmt.Sprintf("%s → %s", lookupHost, strings.Join(addrs, ", "))})
		}
	}

	// 2. Local port 80 / 443 TCP reachability
	checkPort := func(port int) DiagnoseItem {
		name := fmt.Sprintf("本地端口 %d 连通性", port)
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
		if err != nil {
			return DiagnoseItem{Name: name, Status: "error", Detail: fmt.Sprintf("127.0.0.1:%d 不可达（%v）", port, err)}
		}
		_ = conn.Close()
		return DiagnoseItem{Name: name, Status: "ok", Detail: fmt.Sprintf("127.0.0.1:%d 监听正常", port)}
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
		checks = append(checks, DiagnoseItem{Name: "SSL 证书状态", Status: "warn", Detail: "站点未启用 HTTPS"})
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
			checks = append(checks, DiagnoseItem{Name: "SSL 证书状态", Status: "error", Detail: "无法读取证书文件"})
		} else {
			block, _ := pem.Decode(certBytes)
			if block == nil {
				checks = append(checks, DiagnoseItem{Name: "SSL 证书状态", Status: "error", Detail: "证书 PEM 格式无效"})
			} else if cert, err := x509.ParseCertificate(block.Bytes); err != nil {
				checks = append(checks, DiagnoseItem{Name: "SSL 证书状态", Status: "error", Detail: "证书解析失败：" + err.Error()})
			} else {
				daysLeft := int(time.Until(cert.NotAfter).Hours() / 24)
				switch {
				case time.Now().After(cert.NotAfter):
					checks = append(checks, DiagnoseItem{Name: "SSL 证书状态", Status: "error", Detail: fmt.Sprintf("证书已过期（到期日 %s）", cert.NotAfter.Format("2006-01-02"))})
				case daysLeft <= 14:
					checks = append(checks, DiagnoseItem{Name: "SSL 证书状态", Status: "warn", Detail: fmt.Sprintf("证书即将到期，剩余 %d 天（到期日 %s）", daysLeft, cert.NotAfter.Format("2006-01-02"))})
				default:
					checks = append(checks, DiagnoseItem{Name: "SSL 证书状态", Status: "ok", Detail: fmt.Sprintf("证书有效，剩余 %d 天（到期日 %s）", daysLeft, cert.NotAfter.Format("2006-01-02"))})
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
			checks = append(checks, DiagnoseItem{Name: "本地 HTTP 响应", Status: "error", Detail: "请求失败：" + err.Error()})
		} else {
			_ = resp.Body.Close()
			status := "ok"
			if resp.StatusCode >= 500 {
				status = "error"
			} else if resp.StatusCode >= 400 {
				status = "warn"
			}
			checks = append(checks, DiagnoseItem{
				Name:   "本地 HTTP 响应",
				Status: status,
				Detail: fmt.Sprintf("HTTP %d %s（Host: %s）", resp.StatusCode, http.StatusText(resp.StatusCode), req.Host),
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
	allowIPs := extras.MaintenanceAllowIPs
	if allowIPs == nil {
		allowIPs = []string{}
	}
	response.OK(c, websiteExtrasResponse{
		MaintenanceEnabled:   extras.MaintenanceEnabled,
		MaintenanceHTML:      extras.MaintenanceHTML,
		MaintenanceAllowIPs:  allowIPs,
		BasicAuthEnabled:     extras.BasicAuthEnabled,
		BasicAuthUser:        extras.BasicAuthUser,
		HasBasicAuthPassword: extras.BasicAuthPassHash != "",
		GzipEnabled:          extras.GzipEnabled,
		StaticCacheDays:      extras.StaticCacheDays,
	})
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
		response.Fail(c, response.Invalid, "静态资源缓存天数需在 0 至 3650 之间")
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
			response.Fail(c, response.Invalid, "维护模式白名单 IP 格式无效："+ip)
			return
		}
		cleanAllowIPs = append(cleanAllowIPs, parsed.Unmap().String())
	}

	passHash := existing.BasicAuthPassHash
	if req.BasicAuthPassword != "" {
		passHash, err = hashBasicAuth(req.BasicAuthPassword)
		if err != nil {
			response.Fail(c, response.Invalid, err.Error())
			return
		}
	}
	req.BasicAuthUser = strings.TrimSpace(req.BasicAuthUser)
	if req.BasicAuthEnabled {
		if !basicAuthUserPattern.MatchString(req.BasicAuthUser) {
			response.Fail(c, response.Invalid, "访问认证用户名仅支持字母、数字及 ._- 且长度 1~64")
			return
		}
		if passHash == "" {
			response.Fail(c, response.Invalid, "启用访问认证时请设置访问密码")
			return
		}
	}

	next := WebsiteExtras{
		MaintenanceEnabled:  req.MaintenanceEnabled,
		MaintenanceHTML:     req.MaintenanceHTML,
		MaintenanceAllowIPs: cleanAllowIPs,
		BasicAuthEnabled:    req.BasicAuthEnabled,
		BasicAuthUser:       req.BasicAuthUser,
		BasicAuthPassHash:   passHash,
		GzipEnabled:         req.GzipEnabled,
		StaticCacheDays:     req.StaticCacheDays,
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

	auditSite(c, "修改维护/性能设置",
		"维护模式 "+auditSwitch(next.MaintenanceEnabled),
		"BasicAuth "+auditSwitch(next.BasicAuthEnabled),
		"Gzip "+auditSwitch(next.GzipEnabled),
		"静态缓存天数 "+strconv.Itoa(next.StaticCacheDays),
	)
	response.OK(c, websiteExtrasResponse{
		MaintenanceEnabled:   next.MaintenanceEnabled,
		MaintenanceHTML:      next.MaintenanceHTML,
		MaintenanceAllowIPs:  next.MaintenanceAllowIPs,
		BasicAuthEnabled:     next.BasicAuthEnabled,
		BasicAuthUser:        next.BasicAuthUser,
		HasBasicAuthPassword: next.BasicAuthPassHash != "",
		GzipEnabled:          next.GzipEnabled,
		StaticCacheDays:      next.StaticCacheDays,
	})
}
