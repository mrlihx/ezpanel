package file

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"gorm.io/gorm"
)

const webDAVLocation = "    location ^~ /webdav/ {\n"
const webDAVWAFMarker = "        set $ezwaf_site_id \"__ezpanel_webdav__\";\n"

var webDAVHost = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

type webDAVRuntime struct {
	cfg       config.Config
	db        *gorm.DB
	packages  *pkgmgr.Manager
	ports     func(context.Context, string, int) error
	worker    func(context.Context) (int, error)
	checkPort func(context.Context, int, bool) error
	handler   http.Handler
	locks     sync.Map
	server    *http.Server
	ctx       context.Context
}

func (m *Module) SetWebDAVRuntime(ctx context.Context, packages *pkgmgr.Manager, ports func(context.Context, string, int) error, worker func(context.Context) (int, error), checkPort func(context.Context, int, bool) error) error {
	r := &webDAVRuntime{cfg: m.cfg, db: m.db, packages: packages, ports: ports, worker: worker, checkPort: checkPort, handler: http.HandlerFunc(m.serveWebDAV), ctx: ctx}
	m.webDAV = r
	var origins []string
	if err := m.db.Model(&webDAVShare{}).Distinct().Pluck("origin", &origins).Error; err != nil || len(origins) == 0 {
		return err
	}
	if err := r.start(); err != nil {
		return err
	}
	return r.packages.ApplicationChange("openresty", func() error {
		layout := r.cfg.Layout()
		legacy := filepath.Join(layout.OpenRestyConfDir(), "ezpanel-webdav.conf")
		content, err := os.ReadFile(legacy)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		// 旧配置只允许一个入口，保留原证书路径和共享链接。
		if len(origins) != 1 {
			return localize.Error("api.webdav_invalid_domain")
		}
		origin := origins[0]
		id := webDAVOriginID(origin)
		conf := r.originConfig(id)
		old := string(content)
		next := strings.Replace(old, "        proxy_set_header Host $http_host;\n",
			"        proxy_set_header Host $http_host;\n        proxy_set_header X-Ezpanel-Dav-Origin "+origin+";\n", 1)
		if !strings.Contains(next, webDAVLocation+webDAVWAFMarker) {
			next = strings.Replace(next, webDAVLocation, webDAVLocation+webDAVWAFMarker, 1)
		}
		if err := os.Rename(legacy, conf); err != nil {
			return err
		}
		if err := os.WriteFile(conf, []byte(next), 0600); err != nil {
			return errors.Join(err, os.Rename(conf, legacy), os.WriteFile(legacy, content, 0600))
		}
		cleanup := context.WithoutCancel(ctx)
		if err := r.reload(ctx); err != nil {
			return errors.Join(err, os.Rename(conf, legacy), os.WriteFile(legacy, content, 0600))
		}
		u, _ := url.Parse(origin)
		if err := r.ports(cleanup, id, webDAVPort(u)); err != nil {
			return errors.Join(err, os.Rename(conf, legacy), os.WriteFile(legacy, content, 0600), r.reload(cleanup))
		}
		return r.ports(cleanup, "panel", 0)
	})
}

func webDAVOriginID(origin string) string {
	sum := sha256.Sum256([]byte(origin))
	return fmt.Sprintf("%x", sum[:])
}

func webDAVPort(origin *url.URL) int {
	if value := origin.Port(); value != "" {
		port, _ := strconv.Atoi(value)
		return port
	}
	if origin.Scheme == "https" {
		return 443
	}
	return 80
}

func (r *webDAVRuntime) originConfig(id string) string {
	return filepath.Join(r.cfg.Layout().OpenRestyConfDir(), "ezpanel-webdav-"+id+".conf")
}

func (r *webDAVRuntime) socket() string {
	return filepath.Join(r.cfg.Layout().OpenRestyDir(), "panel-dav.sock")
}

func (r *webDAVRuntime) proxyKey() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("ezpanel-webdav-proxy:"+r.cfg.Current().AESKey)))
}

func (r *webDAVRuntime) start() error {
	if r.server != nil {
		return nil
	}
	if err := os.MkdirAll(r.cfg.Layout().TempDir(), 0700); err != nil {
		return err
	}
	socket := r.socket()
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return err
	}
	// 仅允许同机转发。代理密钥限制哪些进程能使用此套接字。
	if err := os.Chmod(socket, 0666); err != nil {
		listener.Close()
		return err
	}
	server := &http.Server{Handler: r.handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	r.server = server
	go func() { _ = server.Serve(listener) }()
	go func() { <-r.ctx.Done(); _ = server.Close() }()
	return nil
}

func (r *webDAVRuntime) reload(ctx context.Context) error {
	result, err := r.packages.OpenRestyCommand(ctx, "-t")
	output := strings.TrimSpace(result.Stderr + " " + result.Stdout)
	if err != nil || strings.Contains(strings.ToLower(output), "conflicting server name") {
		return localize.Error("error.openresty_validation", response.Summary(output))
	}
	result, err = r.packages.OpenRestyCommand(ctx, "-s", "reload")
	if err != nil {
		return localize.Error("error.openresty_reload", response.Summary(result.Stderr))
	}
	return nil
}

func (r *webDAVRuntime) create(ctx context.Context, share webDAVShare, commit func() error) error {
	return r.packages.ApplicationChange("openresty", func() error {
		return r.configureOrigin(ctx, share.Origin, "", commit)
	})
}

func (r *webDAVRuntime) setSSL(ctx context.Context, id string, enabled bool, update func(*gorm.DB, string) error) error {
	return r.packages.ApplicationChange("openresty", func() error {
		db := r.db.WithContext(ctx)
		var share webDAVShare
		if err := db.First(&share, "id = ?", id).Error; err != nil {
			return err
		}
		origin, err := url.Parse(share.Origin)
		if err != nil {
			return err
		}
		scheme := "http"
		if enabled {
			scheme = "https"
		}
		if origin.Scheme == scheme {
			return update(db, share.Origin)
		}
		address, ok := webDAVOrigin(scheme+"://"+origin.Host, scheme)
		if !ok {
			return localize.Error("api.webdav_invalid_domain")
		}
		return r.configureOrigin(ctx, address, share.Origin, func() error {
			return db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Model(&webDAVShare{}).Where("origin = ?", share.Origin).
					Updates(map[string]any{
						"origin": address,
						"url":    gorm.Expr("? || id || '/'", address+"/webdav/"),
					}).Error; err != nil {
					return err
				}
				return update(tx, address)
			})
		})
	})
}

func (r *webDAVRuntime) configureOrigin(ctx context.Context, address, previous string, commit func() error) error {
	origin, _ := url.Parse(address)
	host := origin.Hostname()
	if !webDAVHost.MatchString(host) || len(host) > 253 {
		return localize.Error("api.webdav_invalid_domain")
	}
	port := webDAVPort(origin)
	var origins []string
	if err := r.db.WithContext(ctx).Model(&webDAVShare{}).Distinct().Pluck("origin", &origins).Error; err != nil {
		return err
	}
	for _, value := range origins {
		if value == previous {
			continue
		}
		if value == address {
			if previous != "" {
				return localize.Error("api.webdav_ssl_origin_in_use")
			}
			if err := r.start(); err != nil {
				return err
			}
			return commit()
		}
		existing, _ := url.Parse(value)
		if webDAVPort(existing) == port && existing.Scheme != origin.Scheme {
			return localize.Error("api.webdav_mixed_protocol_port", port)
		}
	}
	if port == r.cfg.Current().Port {
		return localize.Error("api.webdav_panel_port_conflict")
	}
	if err := r.checkPort(ctx, port, origin.Scheme == "https"); err != nil {
		return err
	}
	if _, err := r.worker(ctx); err != nil {
		return err
	}
	if err := r.start(); err != nil {
		return err
	}
	layout := r.cfg.Layout()
	id := webDAVOriginID(address)
	dir := filepath.Join(layout.OpenRestyDir(), "panel-webdav", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	conf := r.originConfig(id)
	var oldConf, oldID string
	var oldContent []byte
	var oldPort int
	if previous != "" {
		oldID = webDAVOriginID(previous)
		oldOrigin, _ := url.Parse(previous)
		oldPort = webDAVPort(oldOrigin)
		oldConf = r.originConfig(oldID)
		var err error
		oldContent, err = os.ReadFile(oldConf)
		if err != nil {
			return err
		}
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(dir)
		}
	}()
	tlsConfig, err := r.writeTLS(ctx, origin, dir)
	if err != nil {
		return err
	}
	listenTLS := ""
	if tlsConfig != "" {
		listenTLS = " ssl"
	}
	front := fmt.Sprintf(`
server {
    listen %d%s;
    server_name %s;
    %s
    if ($host != %s) { return 404; }
%s%s        client_max_body_size 10240m;
        proxy_request_buffering off;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_set_header Host $http_host;
        proxy_set_header X-Ezpanel-Dav-Origin %s;
        proxy_set_header X-Ezpanel-Dav %s;
        proxy_pass http://unix:%s:;
    }
    location / { return 404; }
}
`, port, listenTLS, host, tlsConfig, host, webDAVLocation, webDAVWAFMarker, address, r.proxyKey(), r.socket())
	if err := os.WriteFile(conf, []byte(front), 0600); err != nil {
		return err
	}
	cleanup := context.WithoutCancel(ctx)
	oldPortRemoved := false
	defer func() {
		if !committed {
			_ = os.Remove(conf)
			if oldConf != "" {
				_ = os.WriteFile(oldConf, oldContent, 0600)
			}
			_ = r.reload(cleanup)
			_ = r.ports(cleanup, id, 0)
			if oldPortRemoved {
				_ = r.ports(cleanup, oldID, oldPort)
			}
		}
	}()
	if oldConf != "" {
		if err := os.Remove(oldConf); err != nil {
			return err
		}
	}
	if err := r.reload(ctx); err != nil {
		return err
	}
	if err := r.ports(ctx, id, port); err != nil {
		return err
	}
	if oldID != "" {
		if err := r.ports(ctx, oldID, 0); err != nil {
			return err
		}
		oldPortRemoved = true
	}
	if err := commit(); err != nil {
		return err
	}
	committed = true
	if oldID != "" {
		r.cleanTLS(oldID)
	}
	return nil
}

func (r *webDAVRuntime) writeTLS(ctx context.Context, origin *url.URL, dir string) (string, error) {
	if origin.Scheme != "https" {
		return "", nil
	}
	var certificates []store.Certificate
	if err := r.db.WithContext(ctx).Where("not_after > ?", time.Now()).Order("not_after DESC").Find(&certificates).Error; err != nil {
		return "", err
	}
	for _, row := range certificates {
		key, err := store.Decrypt(r.cfg.Current().AESKey, row.KeyEnc)
		if err != nil {
			continue
		}
		pair, err := tls.X509KeyPair([]byte(row.Certificate), []byte(key))
		if err != nil {
			continue
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil || time.Now().Before(leaf.NotBefore) || leaf.VerifyHostname(origin.Hostname()) != nil {
			continue
		}
		certPath, keyPath := filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "private.key")
		if err := os.WriteFile(certPath, []byte(row.Certificate), 0600); err != nil {
			return "", err
		}
		if err := os.WriteFile(keyPath, []byte(key), 0600); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s%s\n    ssl_certificate %q;\n    ssl_certificate_key %q;", webDAVCertificateMarker, row.ID, certPath, keyPath), nil
	}
	return "", localize.Error("api.webdav_openresty_certificate_required")
}

func (r *webDAVRuntime) remove(ctx context.Context, origin string, commit func() error) error {
	return r.packages.ApplicationChange("openresty", func() error {
		var count int64
		if err := r.db.WithContext(ctx).Model(&webDAVShare{}).Where("origin = ?", origin).Count(&count).Error; err != nil {
			return err
		}
		if count > 1 {
			return commit()
		}
		id := webDAVOriginID(origin)
		conf := r.originConfig(id)
		content, err := os.ReadFile(conf)
		if errors.Is(err, os.ErrNotExist) {
			return commit()
		}
		if err != nil {
			return err
		}
		if err := os.Remove(conf); err != nil {
			return err
		}
		cleanup := context.WithoutCancel(ctx)
		if err := r.reload(ctx); err != nil {
			return errors.Join(err, os.WriteFile(conf, content, 0600), r.reload(cleanup))
		}
		if err := r.ports(ctx, id, 0); err != nil {
			return errors.Join(err, os.WriteFile(conf, content, 0600), r.reload(cleanup))
		}
		if err := commit(); err != nil {
			u, _ := url.Parse(origin)
			return errors.Join(err, os.WriteFile(conf, content, 0600), r.reload(cleanup), r.ports(cleanup, id, webDAVPort(u)))
		}
		r.cleanTLS(id)
		return nil
	})
}

func (r *webDAVRuntime) cleanTLS(id string) {
	if err := os.RemoveAll(filepath.Join(r.cfg.Layout().OpenRestyDir(), "panel-webdav", id)); err != nil {
		slog.Warn("runtime.webdav_certificate_cleanup_failed", "error", err)
	}
}
