package server

import (
	"bytes"
	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"runtime/debug"
	"strings"

	"ezpanel/web"
	"github.com/gin-gonic/gin"
)

type Module interface {
	Name() string
	Routes(*gin.RouterGroup)
}
type Options struct {
	Auth      *auth.Service
	Tasks     *task.Manager
	NodeProxy gin.HandlerFunc
	Dev       bool
}
type Server struct {
	*gin.Engine
	protected *gin.RouterGroup
	auth      *auth.Service
}

func (s *Server) RegisterModule(module Module) {
	module.Routes(s.protected.Group("", s.auth.Audit(module.Name())))
}
func New(options Options) (*Server, error) {
	files, err := fs.Sub(web.Assets, "dist")
	if err != nil {
		return nil, err
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, err
	}
	var etags *assetETagCache
	if !options.Dev {
		etags = newAssetETagCache(files)
	}
	router := gin.New()
	router.RedirectTrailingSlash = false
	router.RedirectFixedPath = false
	if options.Auth == nil {
		return nil, localize.Error("error.certification_services_not_initialized")
	}
	router.Use(func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler || c.Writer.Written() {
					panic(http.ErrAbortHandler)
				}
				slog.Error("runtime.request_for_processing_anomalies", "error", recovered, "method", c.Request.Method, "path", c.Request.URL.Path, "stack", string(debug.Stack()))
				response.Fail(c, 5000, "")
			}
		}()
		c.Next()
	}, func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		reqPath := c.Request.URL.Path
		if !strings.HasPrefix(reqPath, "/plugin-frame/") && !strings.HasPrefix(reqPath, "/api/phpmyadmin/view/") {
			c.Header("X-Frame-Options", "DENY")
		}
		if c.Request.TLS != nil {
			c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}, options.Auth.EntryGuard())
	// API和保留路径先认证，再检查来源；登录及面板别名允许匿名。
	router.Use(func(c *gin.Context) {
		p := c.Request.URL.Path
		protected := p == "/api" || strings.HasPrefix(p, "/api/") || p == "/ws" || strings.HasPrefix(p, "/ws/") || p == "/plugin" || strings.HasPrefix(p, "/plugin/")
		isGDriveCallback := p == auth.GDriveOAuthCallbackPath && c.Request.Method == http.MethodGet
		isDeployWebhook := strings.HasPrefix(p, "/api/deploy/webhooks/") && c.Request.Method == http.MethodPost
		if protected && p != "/api/auth/login" && p != "/api/auth/branding" && !isGDriveCallback && !isDeployWebhook {
			options.Auth.Auth()(c)
			if c.IsAborted() {
				return
			}
		}
	}, options.Auth.SourceGuard())
	if options.NodeProxy != nil {
		router.Use(options.NodeProxy)
	}
	options.Auth.Routes(router.Group(""))
	protected := router.Group("")
	if options.Tasks != nil {
		options.Tasks.Routes(protected, options.Auth)
	}
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, err
	}
	router.NoRoute(func(c *gin.Context) {
		requestPath := c.Request.URL.Path
		for _, prefix := range []string{"/api", "/ws", "/plugin", "/plugin-frame", "/mcp", "/webdav"} {
			if requestPath == prefix || strings.HasPrefix(requestPath, prefix+"/") {
				c.Status(http.StatusNotFound)
				return
			}
		}
		if c.Request.Method != http.MethodGet {
			c.Status(http.StatusNotFound)
			return
		}
		name := strings.TrimPrefix(requestPath, "/")
		if name != "" && name != "plugin-frame.html" && fs.ValidPath(name) {
			if servePackedAsset(c, files, etags, name, !options.Dev) {
				return
			}
			if file, err := fs.Stat(files, name); err == nil && !file.IsDir() {
				if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "shared/v1/") {
					assetOrigin(c)
				}
				if !options.Dev {
					if assetNotModified(c, name, etags.get(name)) {
						return
					}
				} else {
					c.Header("Cache-Control", "no-store")
					c.Request.Header.Del("If-None-Match")
					c.Request.Header.Del("If-Modified-Since")
				}
				c.FileFromFS(name, http.FS(files))
				return
			}
		}
		// 缺失资源和非规范路径不得回退为 HTML。
		if strings.Contains(requestPath, "..") || path.Ext(requestPath) != "" || strings.HasPrefix(requestPath, "/assets/") {
			c.Status(http.StatusNotFound)
			return
		}
		locale := options.Auth.PageLanguage(c)
		signedIn := "0"
		if options.Auth.HasBrowserSession(c) {
			signedIn = "1"
		}
		html := bytes.Replace(index, []byte(`<html lang="zh-CN">`), []byte(`<html lang="`+string(locale)+`">`), 1)
		html = bytes.Replace(html, []byte(`<div id="root">`), []byte(`<div id="root" data-language="`+string(locale)+`" data-auth="`+signedIn+`">`), 1)
		c.Header("Cache-Control", "private, no-store")
		c.Data(http.StatusOK, "text/html; charset=utf-8", html)
	})
	return &Server{Engine: router, protected: protected, auth: options.Auth}, nil
}
