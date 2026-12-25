package plugin

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

func (m *Module) ui(c *gin.Context) {
	p, ok := m.row(c)
	if !ok {
		return
	}
	if !p.Enabled || p.Operation != nil || m.status(p) != "running" {
		response.FailEvent(c, response.PluginUnavailable, "api.plugin_not_running")
		return
	}
	if c.Param("version") != p.Version {
		response.FailEvent(c, response.NotFound, "api.version_does_not_exist")
		return
	}
	var manifest Manifest
	if json.Unmarshal([]byte(p.Manifest), &manifest) != nil || manifest.UIMode != "legacy" {
		response.FailEvent(c, response.NotFound, "api.resources_do_not_exist")
		return
	}
	c.Header("Content-Security-Policy", isolatedDocument)
	m.serveAsset(c, p.ID, strings.TrimPrefix(c.Param("asset"), "/"))
}

func (m *Module) serveAsset(c *gin.Context, id, name string) {
	if !packagePath(name) {
		response.FailEvent(c, response.NotFound, "api.resources_do_not_exist")
		return
	}
	root := filepath.Join(m.packages(), id, "web")
	realRoot, e := filepath.EvalSymlinks(root)
	if e != nil {
		response.FailEvent(c, response.NotFound, "api.resources_do_not_exist")
		return
	}
	real, e := filepath.EvalSymlinks(filepath.Join(realRoot, filepath.FromSlash(name)))
	if e != nil || !within(real, realRoot) {
		response.FailEvent(c, response.NotFound, "api.resources_do_not_exist")
		return
	}
	f, e := os.Open(real)
	if e != nil {
		response.FailEvent(c, response.NotFound, "api.resources_do_not_exist")
		return
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		response.FailEvent(c, response.NotFound, "api.resources_do_not_exist")
		return
	}
	contentType := mime.TypeByExtension(filepath.Ext(real))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Header("Content-Type", contentType)
	if c.Writer.Header().Get("Cache-Control") == "" {
		c.Header("Cache-Control", "no-cache")
	}
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), f)
}

var sharedPluginProxyTransport = &http.Transport{
	Proxy:                 nil,
	MaxIdleConns:          64,
	MaxIdleConnsPerHost:   16,
	IdleConnTimeout:       60 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
}

func (m *Module) proxy(c *gin.Context) {
	p, ok := m.row(c)
	if !ok {
		return
	}
	rest := strings.TrimPrefix(c.Param("rest"), "/")
	if rest == jobCallback || rest == eventCallback || rest == notificationCallback || rest == serviceCallback || rest == monitorCallback || rest == dnsCallback || rest == deploymentCallback || strings.HasPrefix(rest, storageCallback) {
		response.FailEvent(c, response.Forbidden, "api.this_route_is_called_from_inside_the")
		return
	}
	if rest != "" && !packagePath(rest) {
		response.FailEvent(c, response.Invalid, "api.proxy_path_invalid")
		return
	}
	m.mu.Lock()
	r := m.runs[p.ID]
	ready := r != nil && m.statuses[p.ID] == "running"
	m.mu.Unlock()
	if !p.Enabled || p.Operation != nil || p.Type != "process" || !ready {
		response.FailEvent(c, response.PluginUnavailable, "api.plugin_not_running")
		return
	}
	var manifest Manifest
	if json.Unmarshal([]byte(p.Manifest), &manifest) != nil {
		response.FailEvent(c, response.System, "api.the_plugin_list_is_invalid")
		return
	}
	session := auth.Current(c)
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	timer := time.AfterFunc(60*time.Second, cancel)
	defer timer.Stop()

	go func() {
		tick := time.NewTicker(auth.SessionRecheckInterval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.ctx.Done():
				cancel()
				return
			case <-tick.C:
				if _, e := m.auth.RecheckSession(session); e != nil {
					cancel()
					return
				}
			}
		}
	}()
	grant, _ := m.grant(p.ID)
	if !session.IsAdminSession() && hasEffectivePrivilegedPluginPermission(manifest.Permissions, grant.DisabledPermissions) {
		response.FailEvent(c, response.Forbidden, "api.only_administrators_can_operate")
		return
	}
	target := "127.0.0.1:" + strconv.Itoa(r.port)
	prefix := "/plugin/" + p.ID + "/api/"
	proxy := &httputil.ReverseProxy{}
	proxy.Transport = sharedPluginProxyTransport
	proxy.FlushInterval = -1
	proxy.Rewrite = func(pReq *httputil.ProxyRequest) {
		req := pReq.Out
		req.URL.Scheme = "http"
		req.URL.Host = target
		req.Host = target
		req.URL.Path = "/api/" + rest
		req.URL.RawPath = ""
		for name := range req.Header {
			lower := strings.ToLower(name)
			if lower == "cookie" || lower == "authorization" || lower == "forwarded" || strings.HasPrefix(lower, "x-forwarded-") || strings.HasPrefix(lower, "x-panel-") || lower == "x-plugin-token" || lower == "x-real-ip" {
				req.Header.Del(name)
			}
		}
		req.Header.Set("X-Panel-User", session.User.Username)
		req.Header.Set("X-Panel-User-Role", session.User.Role)
		req.Header.Set("X-Panel-Plugin-Id", p.ID)
		req.Header.Set("X-Panel-Proxy-Token", r.proxy)
	}
	proxy.ModifyResponse = func(res *http.Response) error {
		res.Header.Del("Set-Cookie")
		res.Header.Del("Clear-Site-Data")
		res.Header.Del("Service-Worker-Allowed")
		res.Header.Del("Refresh")
		res.Header.Set("X-Content-Type-Options", "nosniff")
		if manifest.UIMode != "legacy" {
			res.Header.Set("Content-Security-Policy", isolatedDocument)
		} else {
			res.Header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'")
		}
		if res.StatusCode == http.StatusSwitchingProtocols || strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream") {
			timer.Stop()
		}
		location := res.Header.Get("Location")
		if location != "" {
			u, e := url.Parse(location)
			if e != nil || u.IsAbs() || u.Host != "" || strings.HasPrefix(location, "//") || strings.ContainsAny(location, "\\\r\n") {
				return localize.Error("error.plugin_redirection_rejected")
			}
			if strings.HasPrefix(u.Path, "/api/") {
				u.Path = prefix + strings.TrimPrefix(u.Path, "/api/")
				u.RawPath = ""
			} else if !strings.HasPrefix(u.Path, prefix) {
				return localize.Error("error.plugin_redirected_across_the_border")
			}
			if path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") {
				return localize.Error("error.plugin_redirective_path_is_non_standard")
			}
			decoded := u.Path
			for _, part := range strings.Split(decoded, "/") {
				if part == ".." || part == "." {
					return localize.Error("error.plugin_redirected_across_the_border")
				}
			}
			res.Header.Set("Location", u.String())
		}
		return nil
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, e error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		msg := localize.FromRequest(r).Render(localize.New("api.plugin_proxy_unavailable"))
		_ = json.NewEncoder(w).Encode(map[string]any{"code": response.PluginUnavailable, "msg": msg, "data": nil})
	}
	req := c.Request.WithContext(ctx)
	req.Body = http.MaxBytesReader(c.Writer, req.Body, 100<<20)
	proxy.ServeHTTP(c.Writer, req)
}
