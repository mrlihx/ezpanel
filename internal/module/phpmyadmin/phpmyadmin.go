package phpmyadmin

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type entry struct {
	Session          [32]byte
	Server, Database string
	Expires          time.Time
	LastTouch        time.Time
}
type Module struct {
	db       *gorm.DB
	cfg      config.Config
	packages *pkgmgr.Manager
	auth     *auth.Service
	mu       sync.Mutex
	entries  map[string]entry
}

func New(db *gorm.DB, cfg config.Config, packages *pkgmgr.Manager, a *auth.Service) *Module {
	return &Module{db: db, cfg: cfg, packages: packages, auth: a, entries: map[string]entry{}}
}
func (m *Module) Name() string { return "phpmyadmin" }
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/phpmyadmin")
	r.GET("/status", m.status)
	r.GET("/settings", m.settings)
	r.PUT("/settings", m.settings)
	r.POST("/open", m.open)
	r.Any("/view/:entry/*file", m.serve)
}
func (m *Module) settings(c *gin.Context) {
	versions, err := m.packages.PHPMyAdminPHPVersions(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.php_version_failed_to_read")
		return
	}
	if c.Request.Method == http.MethodGet {
		response.OK(c, gin.H{"phpVersion": m.cfg.Current().PHPMyAdminPHPVersion, "versions": versions})
		return
	}
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		PHPVersion string `json:"phpVersion"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.PHPVersion != "" {
		available := false
		for _, version := range versions {
			if version == in.PHPVersion {
				available = true
				break
			}
		}
		if !available {
			response.FailEvent(c, response.Invalid, "api.please_select_a_fully_installed_and_extended")
			return
		}
	}
	next, err := m.cfg.Apply(func(next *config.Config) error {
		next.PHPMyAdminPHPVersion = in.PHPVersion
		return nil
	})
	if err != nil {
		response.FailEvent(c, response.System, "api.php_version_setup_failed_to_save")
		return
	}
	response.OK(c, gin.H{"phpVersion": next.PHPMyAdminPHPVersion})
}
func (m *Module) status(c *gin.Context) {
	state, err := m.packages.Status(c.Request.Context(), "phpmyadmin")
	if err != nil {
		response.FailEvent(c, response.System, "api.phpmyadmin_installation_failed_to_read")
		return
	}
	_, runtimeErr := m.packages.PHPMyAdminRuntime(c.Request.Context())
	reason := ""
	if runtimeErr != nil {
		reason = localize.FromRequest(c.Request).RenderError(runtimeErr)
	}
	response.OK(c, gin.H{"installed": state.Installed, "phpAvailable": runtimeErr == nil, "phpVersion": m.cfg.Current().PHPMyAdminPHPVersion, "reason": reason})
}
func (m *Module) open(c *gin.Context) {
	var in struct {
		ServerID string `json:"serverId"`
		Database string `json:"database"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if _, err := os.Stat(filepath.Join(m.packages.PHPMyAdminRoot(), "index.php")); err != nil {
		response.FailEvent(c, response.NotFound, "api.please_install_phpmyadmin_at_the_app_store")
		return
	}
	if _, err := m.packages.PHPMyAdminRuntime(c.Request.Context()); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	server, account, err := m.credentials(in.ServerID, in.Database)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	useSocket := server.Network == "unix" && account.Host == "localhost"
	if err := m.packages.PreparePHPMyAdmin(useSocket); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	session := auth.Current(c)
	id := store.ID()
	m.mu.Lock()
	for id, item := range m.entries {
		if time.Now().After(item.Expires) {
			delete(m.entries, id)
		}
	}
	m.entries[id] = entry{Session: sha256.Sum256([]byte(session.Token)), Server: in.ServerID, Database: in.Database, Expires: time.Now().Add(2 * time.Hour), LastTouch: time.Now()}
	m.mu.Unlock()
	response.OK(c, gin.H{"url": "/api/phpmyadmin/view/" + id + "/index.php?route=/database/structure&db=" + url.QueryEscape(in.Database)})
}
func (m *Module) credentials(serverID, database string) (store.DBServer, store.DatabaseMetadata, error) {
	var server store.DBServer
	var account store.DatabaseMetadata
	if err := m.db.First(&server, "id = ?", serverID).Error; err != nil {
		return server, account, localize.Error("error.database_server_does_not_exist")
	}
	if server.Network == "unix" && server.SocketPath != m.packages.MySQLSocket() {
		return server, account, localize.Error("error.please_use_mysql_or_remote_tcp_connection")
	}
	if err := m.db.First(&account, "server_id = ? AND name = ?", serverID, database).Error; err != nil || account.Username == "" || account.PasswordEnc == "" {
		return server, account, localize.Error("error.do_not_store_the_unique_account_password")
	}
	if server.Network != "unix" && server.TLSMode == "verify" && server.TLSServerName != "" && server.TLSServerName != server.Host {
		return server, account, localize.Error("error.phpmyadmin_needs_to_connect_to_the_hostname")
	}
	return server, account, nil
}
func (m *Module) serve(c *gin.Context) {
	id := c.Param("entry")
	m.mu.Lock()
	item, ok := m.entries[id]
	m.mu.Unlock()
	if !ok || time.Now().After(item.Expires) || item.Session != sha256.Sum256([]byte(auth.Current(c).Token)) {
		response.FailEvent(c, response.Forbidden, "api.the_phpmyadmin_entrance_is_disabled_please_re")
		return
	}
	name := strings.TrimPrefix(c.Param("file"), "/")
	if name == "" {
		c.Redirect(http.StatusFound, "/api/phpmyadmin/view/"+id+"/index.php?route=/database/structure&db="+url.QueryEscape(item.Database))
		return
	}
	if path.Clean(name) != name || strings.ContainsAny(name, "\\\x00") || strings.HasPrefix(name, "../") {
		c.Status(http.StatusNotFound)
		return
	}
	root, err := filepath.EvalSymlinks(m.packages.PHPMyAdminRoot())
	if err != nil {
		response.FailEvent(c, response.NotFound, "api.phpmyadmin_is_not_installed_please_re_enter")
		return
	}
	file, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil || !pathsafe.Contains(root, file) {
		c.Status(http.StatusNotFound)
		return
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "same-origin")
	if !strings.HasSuffix(name, ".php") {
		if !(strings.HasPrefix(name, "js/") || strings.HasPrefix(name, "themes/") || name == "favicon.ico") || strings.HasSuffix(name, ".map") {
			c.Status(http.StatusNotFound)
			return
		}
		typeName := mime.TypeByExtension(filepath.Ext(name))
		if typeName == "" {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "private, max-age=86400")
		c.Header("Content-Type", typeName)
		c.File(file)
		return
	}
	c.Header("Cache-Control", "no-store")
	if name != "index.php" && name != "url.php" && name != "js/messages.php" {
		c.Status(http.StatusNotFound)
		return
	}
	if name == "index.php" && (c.Query("ajax_request") == "" || c.Request.Method == http.MethodPost) {
		now := time.Now()
		needTouch := false
		m.mu.Lock()
		if cur, exists := m.entries[id]; exists && now.Sub(cur.LastTouch) >= 45*time.Second {
			cur.LastTouch = now
			m.entries[id] = cur
			needTouch = true
		}
		m.mu.Unlock()
		if needTouch {
			m.auth.Touch(auth.Current(c).Token)
		}
	}
	server, account, err := m.credentials(item.Server, item.Database)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	endpoint, err := m.packages.PHPMyAdminRuntime(c.Request.Context())
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	password, err := store.Decrypt(m.cfg.AESKey, account.PasswordEnc)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	base := m.packages.PHPMyAdminData()
	origin := m.auth.RequestOrigin(c)
	prefix := "/api/phpmyadmin/view/" + id + "/"
	entryURL := strings.TrimRight(origin.String(), "/") + prefix
	host, socket, dbPort := server.Host, "", server.Port
	if server.InstanceID != "" {
		instance, err := m.packages.RunningDatabaseInstance(c.Request.Context(), server.Type, server.InstanceID, server.Port)
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.the_selected_mysql_instance_has_not_been")
			return
		}
		if account.Host == "localhost" {
			path, cleanup, err := m.packages.PHPMyAdminInstanceSocket(c.Request.Context(), instance)
			if err != nil {
				response.FailEvent(c, response.System, "api.could_not_connect_to_the_selected_local")
				return
			}
			defer cleanup()
			host, socket, dbPort = "localhost", path, 0
		} else {
			if instance.ContainerIP == "" {
				response.FailEvent(c, response.Invalid, "api.the_selected_mysql_instance_cannot_be_connected")
				return
			}
			host, dbPort = instance.ContainerIP, instance.ContainerPort
		}
	} else if server.Network == "unix" {
		if account.Host == "localhost" {
			host, socket, dbPort = "localhost", server.SocketPath, 0
		} else {
			// 默认 Docker MySQL 实例：账号 host 为容器内网网段或 % 时，经 ezpanel-network TCP 连接以匹配授权。
			instance, err := m.packages.DatabaseInstance(c.Request.Context(), "mysql", "default")
			if err != nil || instance.ContainerID == "" || !instance.Running {
				response.FailEvent(c, response.Invalid, "api.the_default_mysql_instance_is_not_running")
				return
			}
			if instance.ContainerIP == "" {
				response.FailEvent(c, response.Invalid, "api.the_default_mysql_instance_cannot_be_connected")
				return
			}
			host, socket, dbPort = instance.ContainerIP, "", instance.ContainerPort
		}
	}
	verifyTLS := server.Network != "unix" && server.TLSMode == "verify"
	caPath := ""
	if verifyTLS && server.TLSCAPath != "" {
		data, readErr := os.ReadFile(server.TLSCAPath)
		if readErr != nil {
			response.FailEvent(c, response.System, "api.database_tls_certificate_not_readable")
			return
		}
		caPath = filepath.Join(base, "tmp", store.ID()+".pem")
		if err := os.WriteFile(caPath, data, 0600); err != nil {
			response.FailEvent(c, response.System, "api.database_tls_certificates_cannot_be_provided_to")
			return
		}
		defer os.Remove(caPath)
		// 面板的 umask 会屏蔽读权限，PHP-FPM 需要读取公开的 CA 证书。
		if err := os.Chmod(caPath, 0644); err != nil {
			response.FailEvent(c, response.System, "api.database_tls_certificates_cannot_be_provided_to")
			return
		}
	}
	secret := sha256.Sum256([]byte(m.cfg.AESKey + id))
	values := map[string]any{"base": entryURL, "logout": strings.TrimRight(origin.String(), "/") + "/databases/mysql", "secret": hex.EncodeToString(secret[:])[:32], "user": account.Username, "password": password, "database": account.Name, "host": host, "port": dbPort, "socket": socket, "ssl": verifyTLS, "ca": caPath, "temp": base + "/tmp"}
	data, _ := json.Marshal(values)
	port := origin.Port()
	if port == "" {
		port = "80"
		if origin.Scheme == "https" {
			port = "443"
		}
	}
	env := []string{"REDIRECT_STATUS=200", "GATEWAY_INTERFACE=CGI/1.1", "SCRIPT_FILENAME=" + file, "SCRIPT_NAME=" + prefix + name, "REQUEST_METHOD=" + c.Request.Method, "REQUEST_URI=" + c.Request.URL.RequestURI(), "QUERY_STRING=" + c.Request.URL.RawQuery, "SERVER_PROTOCOL=HTTP/1.1", "SERVER_NAME=" + origin.Hostname(), "SERVER_PORT=" + port, "HTTP_HOST=" + origin.Host, "REMOTE_ADDR=127.0.0.1", "CONTENT_TYPE=" + c.GetHeader("Content-Type"), "EZPANEL_PMA_CONFIG=" + base64.StdEncoding.EncodeToString(data)}
	if origin.Scheme == "https" {
		env = append(env, "HTTPS=on")
	}
	if c.Request.ContentLength > 64<<20 {
		response.FailEvent(c, response.TooLarge, "api.phpmyadmin_uploads_no_more_than_64mib_single")
		return
	}
	if c.Request.ContentLength > 0 {
		env = append(env, "CONTENT_LENGTH="+strconv.FormatInt(c.Request.ContentLength, 10))
	}
	for _, header := range []string{"Accept", "Accept-Language", "User-Agent", "X-Requested-With", "Referer"} {
		env = append(env, "HTTP_"+strings.ToUpper(strings.ReplaceAll(header, "-", "_"))+"="+c.GetHeader(header))
	}
	var cookies []string
	for _, cookie := range c.Request.Cookies() {
		if cookie.Name == "phpMyAdmin" || cookie.Name == "__Secure-phpMyAdmin_https" || strings.HasPrefix(cookie.Name, "pma") || strings.HasPrefix(cookie.Name, "__Secure-pma") {
			cookies = append(cookies, cookie.Name+"="+cookie.Value)
		}
	}
	env = append(env, "HTTP_COOKIE="+strings.Join(cookies, "; "))
	output := &cgiResponse{ctx: c, entryURL: entryURL}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	err = pkgmgr.FastCGI(ctx, "unix", endpoint, env, http.MaxBytesReader(c.Writer, c.Request.Body, 64<<20), output)
	switch {
	case errors.Is(err, errSignonRedirect):
		c.String(http.StatusBadGateway, "%s", localize.FromRequest(c.Request).Render(localize.New("phpmyadmin.login_failed")))
	case c.Writer.Written():
		if err != nil {
			if c.Request.Context().Err() == nil {
				slog.Warn("runtime.phpmyadmin_response_transmission_aborted")
			}
			panic(http.ErrAbortHandler)
		}
	case err == nil || errors.Is(err, errCGIHeaders):
		response.FailEvent(c, response.System, "api.phpmyadmin_response_invalid")
	default:
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			response.FailEvent(c, response.TooLarge, "api.phpmyadmin_uploads_no_more_than_64mib_single")
			return
		}
		response.FailEvent(c, response.System, "api.phpmyadmin_failed_check_php_extension_and_task")
	}
}

var (
	errSignonRedirect = errors.New("phpMyAdmin signon redirected to entry")
	errCGIHeaders     = errors.New("invalid FastCGI response headers")
)

type cgiResponse struct {
	ctx      *gin.Context
	entryURL string
	headers  []byte
	started  bool
}

func (w *cgiResponse) Write(p []byte) (int, error) {
	if w.started {
		n, err := w.ctx.Writer.Write(p)
		if err == nil && n > 0 {
			w.ctx.Writer.Flush()
		}
		return n, err
	}

	// FastCGI 的响应头可能跨多个记录，只缓冲到空行。
	const headerLimit = 64 << 10
	n := len(p)
	w.headers = append(w.headers, p...)
	headEnd, separatorLen := bytes.Index(w.headers, []byte("\r\n\r\n")), 4
	if lfEnd := bytes.Index(w.headers, []byte("\n\n")); lfEnd >= 0 && (headEnd < 0 || lfEnd < headEnd) {
		headEnd, separatorLen = lfEnd, 2
	}
	if headEnd < 0 && len(w.headers) < headerLimit {
		return n, nil
	}
	if headEnd < 0 || headEnd+separatorLen > headerLimit {
		return 0, errCGIHeaders
	}
	bodyStart := headEnd + separatorLen
	reader := bufio.NewReader(bytes.NewReader(w.headers[:bodyStart]))
	headers, err := textproto.NewReader(reader).ReadMIMEHeader()
	if err != nil {
		return 0, errCGIHeaders
	}
	status := http.StatusOK
	if value := headers.Get("Status"); value != "" {
		fields := strings.Fields(value)
		if len(fields) == 0 {
			return 0, errCGIHeaders
		}
		status, err = strconv.Atoi(fields[0])
		if err != nil || status < 200 || status > 599 {
			return 0, errCGIHeaders
		}
	} else if headers.Get("Location") != "" {
		status = http.StatusFound
	}
	if status >= 300 && status < 400 && headers.Get("Location") == w.entryURL {
		return 0, errSignonRedirect
	}
	for _, line := range headers.Values("Connection") {
		for _, name := range strings.Split(line, ",") {
			headers.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range []string{"Status", "Content-Length", "Connection", "Transfer-Encoding", "Keep-Alive", "Upgrade", "Trailer", "TE", "Proxy-Connection"} {
		headers.Del(name)
	}
	for key, values := range headers {
		for _, value := range values {
			w.ctx.Writer.Header().Add(key, value)
		}
	}
	w.ctx.Header("X-Content-Type-Options", "nosniff")
	w.ctx.Header("X-Frame-Options", "SAMEORIGIN")
	w.ctx.Header("Referrer-Policy", "no-referrer")
	if w.ctx.Writer.Header().Get("Content-Security-Policy") == "" {
		w.ctx.Header("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; frame-ancestors 'self'; object-src 'none'; base-uri 'self'")
	}
	w.ctx.Status(status)
	w.started = true
	body := w.headers[bodyStart:]
	w.headers = nil
	if len(body) == 0 {
		w.ctx.Writer.WriteHeaderNow()
	} else if _, err := w.Write(body); err != nil {
		return 0, err
	}
	return n, nil
}
