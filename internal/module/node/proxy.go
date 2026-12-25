package node

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/database"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

type proxyBufferPool struct {
	pool sync.Pool
}

func newProxyBufferPool() *proxyBufferPool {
	return &proxyBufferPool{
		pool: sync.Pool{
			New: func() any {
				return make([]byte, 32*1024)
			},
		},
	}
}

func (p *proxyBufferPool) Get() []byte {
	return p.pool.Get().([]byte)
}

func (p *proxyBufferPool) Put(b []byte) {
	if cap(b) >= 32*1024 {
		p.pool.Put(b[:32*1024])
	}
}

const (
	pmaNodeCookieName  = "ezpanel_pma_node"
	pmaViewEntryPrefix = "/api/phpmyadmin/view/"
)

func pmaViewEntryID(reqPath string) (string, bool) {
	if !strings.HasPrefix(reqPath, pmaViewEntryPrefix) {
		return "", false
	}
	rest := strings.TrimPrefix(reqPath, pmaViewEntryPrefix)
	id, _, _ := strings.Cut(rest, "/")
	if id == "" || strings.ContainsAny(id, ";,\r\n ") {
		return "", false
	}
	return id, true
}

func isPMACookieName(name string) bool {
	return name == "phpMyAdmin" ||
		name == "__Secure-phpMyAdmin_https" ||
		strings.HasPrefix(name, "pma") ||
		strings.HasPrefix(name, "__Secure-pma")
}

func extractNodeID(c *gin.Context) string {
	if h := strings.TrimSpace(c.GetHeader("X-Panel-Node")); h != "" {
		return h
	}
	if q := strings.TrimSpace(c.Query("_node")); q != "" {
		return q
	}
	if _, ok := pmaViewEntryID(c.Request.URL.Path); ok {
		if cookie, err := c.Request.Cookie(pmaNodeCookieName); err == nil {
			if v := strings.TrimSpace(cookie.Value); v != "" {
				return v
			}
		}
	}
	return ""
}

func isNodesControlPath(p string) bool {
	return p == "/api/nodes" || strings.HasPrefix(p, "/api/nodes/")
}

var localOnlyAuthPaths = []string{
	"/api/auth/login",
	"/api/auth/logout",
	"/api/auth/branding",
	"/api/auth/me",
	"/api/auth/language",
	"/api/auth/password",
}

func isLocalOnlyPath(p string) bool {
	if isNodesControlPath(p) {
		return true
	}
	for _, authPath := range localOnlyAuthPaths {
		if p == authPath || strings.HasPrefix(p, authPath+"/") {
			return true
		}
	}
	for _, prefix := range []string{"/share/", "/plugin-webhooks/"} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func isProxyablePath(p string) bool {
	return strings.HasPrefix(p, "/api/") ||
		p == "/ws" ||
		strings.HasPrefix(p, "/ws/") ||
		strings.HasPrefix(p, "/plugin/") ||
		strings.HasPrefix(p, "/plugin-frame/")
}

func isWriteMethod(method string) bool {
	return method != http.MethodGet && method != http.MethodHead
}

func rejectAdminOnlyRemote(c *gin.Context) bool {
	response.FailEvent(c, response.Forbidden, "api.please_use_the_administrator_account_login_panel")
	return false
}

func rejectModuleRemote(c *gin.Context) bool {
	response.FailEvent(c, response.Forbidden, "api.no_access_to_the_module")
	return false
}

// authorizeRemoteRequest 在主控端依据当前用户真实角色和模块权限进行二次拦截，
// 防止受限普通用户借助受控端 eznode_ 管理员凭证在远程节点越权操作。
func authorizeRemoteRequest(c *gin.Context, session auth.Session, reqPath string) bool {
	if session.IsAdminSession() {
		return true
	}
	method := c.Request.Method
	// 仅对前端已登录交互态且具备 node 权限后的业务路由放行；先拦截管理员专属接口。
	switch {
	case strings.HasPrefix(reqPath, "/api/db/instances/mysql/") &&
		(strings.HasSuffix(reqPath, "/replication/pair/create") ||
			strings.Contains(reqPath, "/replication/pair/") && strings.HasSuffix(reqPath, "/reveal")),
		strings.HasPrefix(reqPath, "/api/db/instances/redis/") &&
			(strings.HasSuffix(reqPath, "/replication/pair") ||
				strings.HasSuffix(reqPath, "/replication/pair/reveal") ||
				strings.HasSuffix(reqPath, "/replication/pair/rotate")):
		return rejectAdminOnlyRemote(c)

	case reqPath == "/api/files/transfer/staging",
		strings.HasPrefix(reqPath, "/api/files/transfer/staging/"),
		reqPath == "/api/files/transfer/destination",
		reqPath == "/api/files/transfer/empty-file":
		return rejectAdminOnlyRemote(c)

	case strings.HasPrefix(reqPath, "/api/auth/users"),
		reqPath == "/api/auth/sso/config",
		strings.HasPrefix(reqPath, "/api/auth/totp"),
		strings.HasPrefix(reqPath, "/api/auth/tokens"),
		reqPath == "/api/mcp" || strings.HasPrefix(reqPath, "/api/mcp/"),
		reqPath == "/api/plugin-credentials" || strings.HasPrefix(reqPath, "/api/plugin-credentials/"),
		strings.HasPrefix(reqPath, "/api/backup/panel"):
		return rejectAdminOnlyRemote(c)

	case reqPath == "/api/files" || strings.HasPrefix(reqPath, "/api/files/"):
		if !session.CanUseFileManager() {
			return rejectModuleRemote(c)
		}
		if reqPath == "/api/files/webdav" || strings.HasPrefix(reqPath, "/api/files/webdav/") {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case reqPath == "/api/docker" || strings.HasPrefix(reqPath, "/api/docker/"):
		if !session.CanAccessModule("docker") {
			return rejectModuleRemote(c)
		}
		if reqPath != "/api/docker/overview" {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case reqPath == "/api/software/docker" || strings.HasPrefix(reqPath, "/api/software/docker/"):
		if !session.CanAccessModule("apps") {
			return rejectModuleRemote(c)
		}
		return rejectAdminOnlyRemote(c)

	case reqPath == "/api/sysinfo" || strings.HasPrefix(reqPath, "/api/sysinfo/") || reqPath == "/ws/sysinfo":
		if !session.CanAccessModule("sysinfo") {
			return rejectModuleRemote(c)
		}
		switch {
		case reqPath == "/api/sysinfo/restart",
			strings.HasPrefix(reqPath, "/api/sysinfo/panel-update/"),
			strings.HasPrefix(reqPath, "/api/sysinfo/network/"),
			strings.HasPrefix(reqPath, "/api/sysinfo/processes/"):
			return rejectAdminOnlyRemote(c)
		}
		return true

	case reqPath == "/api/settings/alerts" || strings.HasPrefix(reqPath, "/api/settings/alerts/") ||
		reqPath == "/api/alerts/uptime" || strings.HasPrefix(reqPath, "/api/alerts/uptime/"):
		if !session.CanAccessModule("alerts") {
			return rejectModuleRemote(c)
		}
		if reqPath == "/api/settings/alerts/channels" || strings.HasPrefix(reqPath, "/api/settings/alerts/channels/") ||
			strings.HasPrefix(reqPath, "/api/settings/alerts/clawbot") ||
			(strings.HasPrefix(reqPath, "/api/alerts/uptime") && isWriteMethod(method)) {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case reqPath == "/api/settings" || strings.HasPrefix(reqPath, "/api/settings/"):
		if !session.CanAccessModule("settings") {
			return rejectModuleRemote(c)
		}
		if isWriteMethod(method) && reqPath != "/api/settings/navigation" {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case reqPath == "/api/plugins" || strings.HasPrefix(reqPath, "/api/plugins/") ||
		strings.HasPrefix(reqPath, "/plugin/") || strings.HasPrefix(reqPath, "/plugin-frame/"):
		if !session.CanAccessModule("plugins") {
			return rejectModuleRemote(c)
		}
		if strings.HasPrefix(reqPath, "/api/plugins/") && (strings.HasSuffix(reqPath, "/logs") || (isWriteMethod(method) && !strings.HasSuffix(reqPath, "/ui-session"))) {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case strings.HasPrefix(reqPath, "/api/websites/") && strings.Contains(reqPath, "/logs/cdn"):
		if !session.CanAccessModule("waf") {
			return rejectModuleRemote(c)
		}
		if isWriteMethod(method) {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case reqPath == "/api/tasks" || strings.HasPrefix(reqPath, "/api/tasks/"):
		if reqPath != "/api/tasks" {
			return rejectAdminOnlyRemote(c)
		}
		mod := strings.TrimSpace(c.Query("module"))
		if mod == "" || !session.CanAccessModule(mod) || mod == "docker" {
			return rejectModuleRemote(c)
		}
		return true

	case reqPath == "/api/crons" || strings.HasPrefix(reqPath, "/api/crons/"):
		if !session.CanAccessModule("cron") {
			return rejectModuleRemote(c)
		}
		if isWriteMethod(method) {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case reqPath == "/ws/terminal":
		if !session.CanAccessModule("terminal") {
			return rejectModuleRemote(c)
		}
		if strings.TrimSpace(c.Query("hostId")) == "" {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case reqPath == "/api/security" || strings.HasPrefix(reqPath, "/api/security/"):
		if !session.CanAccessModule("security") {
			return rejectModuleRemote(c)
		}
		if isWriteMethod(method) || strings.HasPrefix(reqPath, "/api/security/ssh/users") {
			return rejectAdminOnlyRemote(c)
		}
		return true

	case strings.HasPrefix(reqPath, "/api/websites/") && (strings.HasSuffix(reqPath, "/rewrite") || strings.HasSuffix(reqPath, "/config") || (strings.Contains(reqPath, "/snapshots/") && strings.HasSuffix(reqPath, "/restore"))) && isWriteMethod(method),
		reqPath == "/api/phpmyadmin/settings" && isWriteMethod(method),
		strings.HasPrefix(reqPath, "/api/db/postgresql/") && strings.HasSuffix(reqPath, "/query") && isWriteMethod(method),
		strings.HasPrefix(reqPath, "/api/db/sqlite/files/") && strings.HasSuffix(reqPath, "/query") && isWriteMethod(method),
		(reqPath == "/api/domains/providers" && isWriteMethod(method)) || (strings.HasPrefix(reqPath, "/api/domains/providers/") && reqPath != "/api/domains/providers/types"),
		strings.HasPrefix(reqPath, "/api/certificates/") && (strings.HasSuffix(reqPath, "/download") || (isWriteMethod(method) && (strings.HasPrefix(reqPath, "/api/certificates/orders") || strings.HasPrefix(reqPath, "/api/certificates/brands")))),
		strings.HasPrefix(reqPath, "/api/software/") && (isWriteMethod(method) && reqPath != "/api/software/check-updates" || strings.HasSuffix(reqPath, "/password")),
		reqPath == "/api/waf/trusted-proxies" || strings.HasPrefix(reqPath, "/api/waf/trusted-proxies/"),
		reqPath == "/api/waf/cdn-origins" || strings.HasPrefix(reqPath, "/api/waf/cdn-origins/"),
		(reqPath == "/api/waf/config" || reqPath == "/api/waf/config/reset" || reqPath == "/api/waf/config/import" || reqPath == "/api/waf/engine/sync" || reqPath == "/api/waf/events") && isWriteMethod(method),
		strings.HasPrefix(reqPath, "/api/waf/lists/deny_ip") && isWriteMethod(method),
		strings.HasPrefix(reqPath, "/api/waf/bans/") && strings.HasSuffix(reqPath, "/firewall") && isWriteMethod(method),
		reqPath == "/api/oplogs/clear" || (strings.HasPrefix(reqPath, "/api/logs/") && method == http.MethodDelete),
		strings.HasPrefix(reqPath, "/api/toolbox/") && isWriteMethod(method) && reqPath != "/api/toolbox/dns/test" && reqPath != "/api/toolbox/mirrors/test" && reqPath != "/api/toolbox/cleanup/large-files",
		strings.HasPrefix(reqPath, "/api/toolbox/monitor") && (isWriteMethod(method) || strings.HasSuffix(reqPath, "/report")):
		return rejectAdminOnlyRemote(c)
	}

	prefixModules := []struct {
		prefix string
		module string
	}{
		{"/api/websites", "website"},
		{"/api/domains", "domain"},
		{"/api/certificates", "certificate"},
		{"/api/db", "database"},
		{"/api/database", "database"},
		{"/api/phpmyadmin", "phpmyadmin"},
		{"/api/security", "security"},
		{"/api/waf", "waf"},
		{"/api/site-monitor", "sitemonitor"},
		{"/api/v2/site-monitor", "sitemonitor"},
		{"/api/software", "apps"},
		{"/api/crons", "cron"},
		{"/api/terminal", "terminal"},
		{"/ws/terminal", "terminal"},
		{"/api/toolbox", "tools"},
		{"/api/oplogs", "oplog"},
		{"/api/logs", "oplog"},
		{"/api/backups", "backup"},
	}
	for _, entry := range prefixModules {
		if reqPath == entry.prefix || strings.HasPrefix(reqPath, entry.prefix+"/") {
			if !session.CanAccessModule(entry.module) {
				return rejectModuleRemote(c)
			}
			return true
		}
	}
	return rejectModuleRemote(c)
}

func stripNodeQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawQuery
	}
	q.Del("_node")
	return q.Encode()
}

func isWebSocketRequest(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

func isValidPluginFramePath(reqPath string) bool {
	rest, ok := strings.CutPrefix(reqPath, "/plugin-frame/")
	if !ok {
		return false
	}
	parts := strings.SplitN(rest, "/", 5)
	if len(parts) < 5 || parts[0] == "" || parts[1] == "" {
		return false
	}
	deadline, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || deadline <= time.Now().Unix() {
		return false
	}
	if len(parts[3]) != 64 {
		return false
	}
	_, err = hex.DecodeString(parts[3])
	return err == nil
}

func shouldAuditProxyRequest(method, reqPath string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	case http.MethodGet:
		return strings.HasSuffix(reqPath, "/download") || strings.HasSuffix(reqPath, "/export")
	default:
		return false
	}
}

func (m *Module) recordProxyAudit(c *gin.Context, target Node, method, reqPath string, success bool, errCode int) {
	if m.db == nil || !shouldAuditProxyRequest(method, reqPath) {
		return
	}
	session := auth.Current(c)
	var username *string
	if session.User.ID != 0 {
		username = &session.User.Username
	}
	_ = m.db.Create(&store.OpLog{
		Username:   username,
		IP:         m.auth.ClientIP(c),
		UserAgent:  response.Summary(c.Request.UserAgent()),
		Module:     "node-proxy",
		Action:     method,
		Target:     response.Summary(target.Name + ":" + reqPath),
		ResourceID: target.ID,
		Phase:      "completed",
		Success:    success,
		ErrorCode:  errCode,
		CreatedAt:  time.Now().UTC(),
	}).Error
}

func (m *Module) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		reqPath := c.Request.URL.Path
		nodeID := extractNodeID(c)
		session := auth.Current(c)

		// 防套娃：节点代理会话严禁访问 /api/nodes* 或再次触发代理转发。
		if session.IsNodeProxy || c.GetHeader("X-Panel-Node-Proxy") == "1" {
			if isNodesControlPath(reqPath) || (nodeID != "" && nodeID != localNodeID) {
				response.FailEvent(c, response.Forbidden, "api.node_proxy_recursion_denied")
				return
			}
			c.Next()
			return
		}

		if nodeID == "" || nodeID == localNodeID {
			c.Next()
			return
		}

		if isLocalOnlyPath(reqPath) {
			c.Next()
			return
		}

		if strings.HasPrefix(reqPath, "/api/node-agent/") {
			response.FailEvent(c, response.Forbidden, "api.node_agent_remote_forbidden")
			return
		}

		if !isProxyablePath(reqPath) {
			c.Next()
			return
		}

		isPluginFrame := strings.HasPrefix(reqPath, "/plugin-frame/") &&
			(c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead)
		unauthPluginFrame := isPluginFrame && session.Token == ""
		if !isPluginFrame {
			if session.Token == "" || session.User.ID == 0 || session.User.Disabled {
				response.FailEvent(c, response.Unauthorized, "api.unlogged_in_or_expired_session")
				return
			}
		} else if unauthPluginFrame && !isValidPluginFramePath(reqPath) {
			c.Status(http.StatusNotFound)
			return
		}
		if session.Token != "" {
			allowed, err := m.userCanAccessNode(session, nodeID)
			if err != nil {
				response.Fail(c, response.Internal, "")
				return
			}
			if !allowed {
				response.FailEvent(c, response.Forbidden, "api.no_access_to_the_node")
				return
			}
			if !authorizeRemoteRequest(c, session, reqPath) {
				return
			}
		}

		if m.db == nil {
			response.Fail(c, response.Internal, "")
			return
		}
		var target Node
		if err := m.db.First(&target, "id = ?", nodeID).Error; err != nil {
			if unauthPluginFrame {
				c.Status(http.StatusNotFound)
				return
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				response.FailEvent(c, response.NotFound, "api.node_not_found")
			} else {
				response.Fail(c, response.Internal, "")
			}
			return
		}

		if replicationRPCRequiresTLS(c.Request.Method, reqPath) {
			if err := validateReplicationTransport(target); err != nil {
				response.FailError(c, response.Invalid, err)
				return
			}
		}
		if c.Request.Method == "POST" && strings.HasPrefix(reqPath, "/api/db/instances/mysql/") &&
			strings.HasSuffix(reqPath, "/replication/action") {
			if err := m.requireNodeCapabilities(c.Request.Context(), []string{target.ID}, nodeCapabilityMySQLScopedControl, "MySQL 通道控制", captureLocalAuth(c)); err != nil {
				response.FailError(c, response.Invalid, err)
				return
			}
		}

		var token string
		if !unauthPluginFrame {
			var err error
			token, err = store.Decrypt(m.cfg.Current().AESKey, target.TokenEnc)
			if err != nil {
				msg := localize.FromRequest(c.Request).Render(localize.New("error.node_token_decrypt_failed"))
				_ = m.db.Model(&Node{}).Where("id = ?", target.ID).Updates(map[string]any{
					"last_status": statusAuthError,
					"last_error":  response.Summary(msg),
				}).Error
				response.FailEvent(c, response.NodeAuthFailed, "error.node_token_decrypt_failed")
				return
			}
		}

		normalizedEndpoint, err := validateNodeEndpoint(target.Endpoint, m.cfg.Current())
		if err != nil {
			response.FailError(c, response.NodeUnavailable, err)
			return
		}
		targetURL, err := url.Parse(normalizedEndpoint)
		if err != nil {
			response.FailEvent(c, response.NodeUnavailable, "error.node_endpoint_invalid")
			return
		}

		if isWebSocketRequest(c.Request) {
			m.proxyWebSocket(c, target, targetURL, token, session)
			return
		}
		m.proxyHTTP(c, target, targetURL, token)
	}
}

type proxyResponseWriter struct {
	w gin.ResponseWriter
}

func (p *proxyResponseWriter) Header() http.Header         { return p.w.Header() }
func (p *proxyResponseWriter) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *proxyResponseWriter) WriteHeader(code int)        { p.w.WriteHeader(code) }
func (p *proxyResponseWriter) Flush()                      { p.w.Flush() }

func (m *Module) proxyHTTP(c *gin.Context, target Node, targetURL *url.URL, token string) {
	tr, _, err := m.pool.get(target.TLSMode, target.CertFingerprint)
	if err != nil {
		response.FailError(c, response.NodeUnavailable, err)
		return
	}

	reqPath := c.Request.URL.Path
	method := c.Request.Method
	session := auth.Current(c)
	mysqlReplication := isMySQLReplicationPath(reqPath)
	locale := localize.FromRequest(c.Request)
	acceptLang := c.GetHeader("Accept-Language")

	var masterOrigin *url.URL
	if m.auth != nil {
		masterOrigin = m.auth.RequestOrigin(c)
	}
	masterOriginStr := ""
	isHTTPS := c.Request.TLS != nil
	if masterOrigin != nil && masterOrigin.Host != "" {
		masterOriginStr = strings.TrimRight(masterOrigin.String(), "/")
		if strings.EqualFold(masterOrigin.Scheme, "https") {
			isHTTPS = true
		}
	}
	pmaEntryID, isPMAView := pmaViewEntryID(reqPath)

	var recordedErrCode int
	var handledByProxy bool

	proxy := &httputil.ReverseProxy{
		Transport:     tr,
		BufferPool:    m.bufPool,
		FlushInterval: -1,
		Rewrite: func(pReq *httputil.ProxyRequest) {
			out := pReq.Out
			out.URL.Scheme = targetURL.Scheme
			out.URL.Host = targetURL.Host
			out.URL.RawQuery = stripNodeQuery(out.URL.RawQuery)
			out.Host = targetURL.Host

			var pmaCookies []string
			if isPMAView {
				for _, ck := range pReq.In.Cookies() {
					if isPMACookieName(ck.Name) {
						pmaCookies = append(pmaCookies, ck.Name+"="+ck.Value)
					}
				}
			}

			for name := range out.Header {
				lower := strings.ToLower(name)
				switch {
				case lower == "cookie",
					lower == "authorization",
					lower == "origin",
					lower == "referer",
					lower == "forwarded",
					lower == "x-real-ip",
					lower == "x-panel-node",
					lower == "x-panel-activity",
					lower == "x-panel-proxy-origin",
					strings.HasPrefix(lower, "x-panel-proxy-"),
					strings.HasPrefix(lower, "x-forwarded-"):
					out.Header.Del(name)
				}
			}
			if len(pmaCookies) > 0 {
				out.Header.Set("Cookie", strings.Join(pmaCookies, "; "))
			}
			if masterOriginStr != "" {
				out.Header.Set("X-Panel-Proxy-Origin", masterOriginStr)
			}
			// 避免 SSE / JSON 错误页因上游压缩缓冲导致流延迟或转换失败。
			if mysqlReplication || strings.Contains(strings.ToLower(out.Header.Get("Accept")), "text/event-stream") {
				out.Header.Del("Accept-Encoding")
			}
			if token != "" {
				out.Header.Set("Authorization", "Bearer "+token)
			}
			if session.Token != "" {
				out.Header.Set(auth.NodeProxyRoleHeader, session.EffectiveRole())
				out.Header.Set(auth.NodeProxyPermissionsHeader, session.EffectivePermissions())
				out.Header.Set(auth.NodeProxyUserHeader, session.User.Username)
				out.Header.Set(auth.NodeProxyUserIDHeader, strconv.FormatUint(uint64(session.User.ID), 10))
			}
			out.Header.Set("X-Panel-Request", "1")
			out.Header.Set("X-Panel-Node-Proxy", "1")
			if acceptLang != "" {
				out.Header.Set("Accept-Language", acceptLang)
			}
		},
		ModifyResponse: func(res *http.Response) error {
			var preservedPMASetCookies []string
			if isPMAView {
				for _, ck := range res.Cookies() {
					if !isPMACookieName(ck.Name) {
						continue
					}
					ck.Domain = ""
					if ck.Path == "" || !strings.HasPrefix(ck.Path, pmaViewEntryPrefix+pmaEntryID) {
						ck.Path = pmaViewEntryPrefix + pmaEntryID + "/"
					}
					if !isHTTPS {
						ck.Secure = false
						if strings.HasPrefix(ck.Name, "__Secure-") {
							continue
						}
					}
					preservedPMASetCookies = append(preservedPMASetCookies, ck.String())
				}
			}
			res.Header.Del("Set-Cookie")
			res.Header.Del("Clear-Site-Data")
			res.Header.Del("Service-Worker-Allowed")
			res.Header.Del("Refresh")
			for _, raw := range preservedPMASetCookies {
				res.Header.Add("Set-Cookie", raw)
			}
			if isPMAView {
				pmaRouteCookie := &http.Cookie{
					Name:     pmaNodeCookieName,
					Value:    target.ID,
					Path:     pmaViewEntryPrefix + pmaEntryID + "/",
					HttpOnly: true,
					SameSite: http.SameSiteLaxMode,
					Secure:   isHTTPS,
					MaxAge:   7200,
				}
				res.Header.Add("Set-Cookie", pmaRouteCookie.String())
				if loc := res.Header.Get("Location"); loc != "" {
					targetBase := strings.TrimRight(targetURL.Scheme+"://"+targetURL.Host, "/")
					if strings.HasPrefix(loc, targetBase+"/") {
						res.Header.Set("Location", strings.TrimPrefix(loc, targetBase))
					}
				}
			}

			// 仅在认证失败或非 2xx JSON 响应时检查并改写 1002 -> 5021，避免影响正常大文件与 SSE 流式传输。
			contentType := strings.ToLower(res.Header.Get("Content-Type"))
			if mysqlReplication && res.StatusCode == http.StatusNotFound && method == http.MethodPost && strings.HasSuffix(reqPath, "/reveal") {
				if err := m.revealLegacyMySQLPairing(c.Request.Context(), target.ID, reqPath, res); err != nil {
					return err
				}
			}
			if mysqlReplication && method != http.MethodHead && res.StatusCode == http.StatusOK && strings.Contains(contentType, "application/json") {
				if err := filterMySQLReplicationResponse(res, reqPath); err != nil {
					return err
				}
			}
			if res.StatusCode == http.StatusUnauthorized || (res.StatusCode >= 400 && strings.Contains(contentType, "application/json")) {
				rewritten, errCode := m.rewriteAuthFailureIfNeeded(res, target, locale)
				if rewritten {
					recordedErrCode = errCode
				} else if errCode != 0 {
					recordedErrCode = errCode
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, proxyErr error) {
			handledByProxy = true
			if errors.Is(proxyErr, context.Canceled) {
				return
			}
			recordedErrCode = response.NodeUnavailable
			msg := locale.Render(localize.New("api.node_proxy_connect_failed", target.Name, response.Summary(locale.RenderError(proxyErr))))
			payload, _ := json.Marshal(gin.H{
				"code": response.NodeUnavailable,
				"msg":  msg,
				"data": nil,
			})
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write(payload)
		},
	}

	proxy.ServeHTTP(&proxyResponseWriter{w: c.Writer}, c.Request)
	c.Abort()

	status := c.Writer.Status()
	success := !handledByProxy && status < 400
	m.recordProxyAudit(c, target, method, reqPath, success, recordedErrCode)
}

func (m *Module) revealLegacyMySQLPairing(ctx context.Context, nodeID, path string, res *http.Response) error {
	statusPath, suffix, ok := strings.Cut(path, "/pair/")
	if !ok {
		return nil
	}
	id := strings.TrimSuffix(suffix, "/reveal")
	var state struct {
		Primary struct {
			Entries []struct {
				ID    string `json:"id"`
				Token string `json:"token"`
			} `json:"entries"`
		} `json:"primary"`
	}
	if err := m.callNodeJSON(ctx, nodeID, http.MethodGet, statusPath, nil, localAuthSnapshot{}, 10*time.Second, &state); err != nil {
		return err
	}
	for _, entry := range state.Primary.Entries {
		if entry.ID != id || entry.Token == "" {
			continue
		}
		token, err := database.NormalizeMySQLPairingToken(entry.Token)
		if err != nil {
			return err
		}
		payload, err := json.Marshal(gin.H{"code": 0, "data": gin.H{"token": token}})
		if err != nil {
			return err
		}
		_ = res.Body.Close()
		res.Body = io.NopCloser(bytes.NewReader(payload))
		res.StatusCode, res.Status = http.StatusOK, "200 OK"
		res.ContentLength = int64(len(payload))
		res.Header.Del("Content-Encoding")
		res.Header.Set("Content-Length", strconv.Itoa(len(payload)))
		res.Header.Set("Content-Type", "application/json; charset=utf-8")
		res.Header.Set("Cache-Control", "no-store")
		return nil
	}
	return nil
}

func filterMySQLReplicationResponse(res *http.Response, path string) error {
	defer res.Body.Close()
	var env map[string]any
	decoder := json.NewDecoder(io.LimitReader(res.Body, 16<<20))
	decoder.UseNumber()
	if err := decoder.Decode(&env); err != nil {
		return err
	}
	if data, ok := env["data"].(map[string]any); ok {
		// 旧节点会把配对码附在普通状态响应里，代理只保留元数据。
		state := data
		if nested, ok := data["state"].(map[string]any); ok {
			state = nested
		}
		if primary, ok := state["primary"].(map[string]any); ok {
			if entries, ok := primary["entries"].([]any); ok {
				for _, value := range entries {
					if entry, ok := value.(map[string]any); ok {
						if token, ok := entry["token"].(string); ok && token != "" {
							entry["hasToken"] = true
						}
						delete(entry, "token")
					}
				}
			}
		}
		if entry, ok := data["entry"].(map[string]any); ok {
			delete(entry, "token")
		}
		if token, ok := data["token"].(string); ok {
			if !strings.HasSuffix(path, "/pair/create") && !strings.HasSuffix(path, "/reveal") {
				delete(data, "token")
			} else {
				clean, err := database.NormalizeMySQLPairingToken(token)
				if err != nil {
					return err
				}
				data["token"] = clean
				res.Header.Set("Cache-Control", "no-store")
			}
		}
	}
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}
	res.Body = io.NopCloser(bytes.NewReader(payload))
	res.ContentLength = int64(len(payload))
	res.Header.Set("Content-Length", strconv.Itoa(len(payload)))
	res.Header.Del("ETag")
	return nil
}

func (m *Module) rewriteAuthFailureIfNeeded(res *http.Response, target Node, locale localize.Locale) (bool, int) {
	peeked, readErr := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if readErr != nil {
		res.Body = io.NopCloser(io.MultiReader(bytes.NewReader(peeked), res.Body))
		return false, 0
	}

	jsonBytes := peeked
	if strings.EqualFold(res.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(bytes.NewReader(peeked))
		if err == nil {
			if dec, decErr := io.ReadAll(io.LimitReader(gz, 128<<10)); decErr == nil {
				jsonBytes = dec
			}
			_ = gz.Close()
		}
	}

	var env struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	_ = json.Unmarshal(jsonBytes, &env)

	if res.StatusCode == http.StatusUnauthorized || env.Code == response.Unauthorized {
		_ = res.Body.Close()
		msg := locale.Render(localize.New("api.node_proxy_auth_failed", target.Name))
		if m.db != nil {
			_ = m.db.Model(&Node{}).Where("id = ?", target.ID).Updates(map[string]any{
				"last_status": statusAuthError,
				"last_error":  response.Summary(msg),
			}).Error
		}
		body, _ := json.Marshal(gin.H{
			"code": response.NodeAuthFailed,
			"msg":  msg,
			"data": nil,
		})
		res.StatusCode = http.StatusBadGateway
		res.Status = "502 Bad Gateway"
		res.Header.Del("Content-Encoding")
		res.Header.Set("Content-Type", "application/json; charset=utf-8")
		res.Header.Set("Content-Length", strconv.Itoa(len(body)))
		res.ContentLength = int64(len(body))
		res.Body = io.NopCloser(bytes.NewReader(body))
		return true, response.NodeAuthFailed
	}

	res.Body = io.NopCloser(io.MultiReader(bytes.NewReader(peeked), res.Body))
	return false, env.Code
}

func (m *Module) proxyWebSocket(c *gin.Context, target Node, targetURL *url.URL, token string, session auth.Session) {
	_, tlsCfg, err := m.pool.get(target.TLSMode, target.CertFingerprint)
	if err != nil {
		response.FailError(c, response.NodeUnavailable, err)
		return
	}
	wsScheme := "ws"
	if targetURL.Scheme == "https" {
		wsScheme = "wss"
	}
	upstreamURL := url.URL{
		Scheme:   wsScheme,
		Host:     targetURL.Host,
		Path:     c.Request.URL.Path,
		RawQuery: stripNodeQuery(c.Request.URL.RawQuery),
	}

	dialHeader := http.Header{}
	dialHeader.Set("Authorization", "Bearer "+token)
	dialHeader.Set("X-Panel-Request", "1")
	dialHeader.Set("X-Panel-Node-Proxy", "1")
	if session.Token != "" {
		dialHeader.Set(auth.NodeProxyRoleHeader, session.EffectiveRole())
		dialHeader.Set(auth.NodeProxyPermissionsHeader, session.EffectivePermissions())
		dialHeader.Set(auth.NodeProxyUserHeader, session.User.Username)
		dialHeader.Set(auth.NodeProxyUserIDHeader, strconv.FormatUint(uint64(session.User.ID), 10))
	}
	if lang := c.GetHeader("Accept-Language"); lang != "" {
		dialHeader.Set("Accept-Language", lang)
	}
	if subProto := c.GetHeader("Sec-WebSocket-Protocol"); subProto != "" {
		dialHeader.Set("Sec-WebSocket-Protocol", subProto)
	}

	dialer := websocket.Dialer{
		TLSClientConfig:  tlsCfg,
		HandshakeTimeout: 8 * time.Second,
	}
	upstreamConn, upstreamResp, dialErr := dialer.DialContext(c.Request.Context(), upstreamURL.String(), dialHeader)
	if dialErr != nil {
		if upstreamResp != nil {
			defer upstreamResp.Body.Close()
			if upstreamResp.StatusCode == http.StatusUnauthorized {
				_ = m.db.Model(&Node{}).Where("id = ?", target.ID).Update("last_status", statusAuthError).Error
				response.FailEvent(c, response.NodeAuthFailed, "api.node_proxy_auth_failed", target.Name)
				return
			}
		}
		locale := localize.FromRequest(c.Request)
		response.FailEvent(c, response.NodeUnavailable, "api.node_proxy_connect_failed", target.Name, response.Summary(locale.RenderError(dialErr)))
		return
	}
	defer upstreamConn.Close()

	var respHeader http.Header
	if proto := upstreamConn.Subprotocol(); proto != "" {
		respHeader = http.Header{"Sec-WebSocket-Protocol": []string{proto}}
	}
	upgrader := websocket.Upgrader{
		CheckOrigin: func(*http.Request) bool { return true },
	}
	clientConn, err := upgrader.Upgrade(c.Writer, c.Request, respHeader)
	if err != nil {
		return
	}
	defer clientConn.Close()
	c.Abort()

	m.recordProxyAudit(c, target, c.Request.Method, c.Request.URL.Path, true, 0)

	done := make(chan struct{})
	var closeOnce sync.Once
	finish := func() {
		closeOnce.Do(func() {
			close(done)
			_ = clientConn.Close()
			_ = upstreamConn.Close()
		})
	}

	// 转发控制帧 Ping/Pong，保持长连接活性。
	clientConn.SetPingHandler(func(appData string) error {
		return upstreamConn.WriteControl(websocket.PingMessage, []byte(appData), time.Now().Add(5*time.Second))
	})
	clientConn.SetPongHandler(func(appData string) error {
		return upstreamConn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(5*time.Second))
	})
	upstreamConn.SetPingHandler(func(appData string) error {
		return clientConn.WriteControl(websocket.PingMessage, []byte(appData), time.Now().Add(5*time.Second))
	})
	upstreamConn.SetPongHandler(func(appData string) error {
		return clientConn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(5*time.Second))
	})

	var clientWriteMu, upstreamWriteMu sync.Mutex

	// 主控会话过期监控：若本地用户被登出或禁用，立即断开代理隧道。
	reqCtx := c.Request.Context()
	go func() {
		tick := time.NewTicker(auth.SessionRecheckInterval)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-reqCtx.Done():
				finish()
				return
			case <-tick.C:
				if fresh, err := m.auth.RecheckSession(session); err != nil {
					clientWriteMu.Lock()
					_ = clientConn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "session expired"), time.Now().Add(time.Second))
					clientWriteMu.Unlock()
					finish()
					return
				} else if ok, err := m.userCanAccessNode(fresh, target.ID); err != nil || !ok {
					clientWriteMu.Lock()
					_ = clientConn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4003, "node access revoked"), time.Now().Add(time.Second))
					clientWriteMu.Unlock()
					finish()
					return
				}
			}
		}
	}()

	// client -> upstream
	go func() {
		defer finish()
		for {
			msgType, payload, err := clientConn.ReadMessage()
			if err != nil {
				if closeErr, ok := err.(*websocket.CloseError); ok {
					upstreamWriteMu.Lock()
					_ = upstreamConn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(closeErr.Code, closeErr.Text), time.Now().Add(time.Second))
					upstreamWriteMu.Unlock()
				}
				return
			}
			upstreamWriteMu.Lock()
			err = upstreamConn.WriteMessage(msgType, payload)
			upstreamWriteMu.Unlock()
			if err != nil {
				return
			}
		}
	}()

	// upstream -> client
	for {
		msgType, payload, err := upstreamConn.ReadMessage()
		if err != nil {
			if closeErr, ok := err.(*websocket.CloseError); ok {
				code := closeErr.Code
				// 避免远程节点关闭码 4001 误触发主控前端判断为主控会话失效。
				if code == 4001 {
					code = 4002
				}
				clientWriteMu.Lock()
				_ = clientConn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, closeErr.Text), time.Now().Add(time.Second))
				clientWriteMu.Unlock()
			}
			finish()
			return
		}
		clientWriteMu.Lock()
		err = clientConn.WriteMessage(msgType, payload)
		clientWriteMu.Unlock()
		if err != nil {
			finish()
			return
		}
	}
}
