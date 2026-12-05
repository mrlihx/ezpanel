package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"

	"github.com/gin-gonic/gin"
)

const defaultMCPPort = 18765

type listenerConfig struct {
	address string
	port    int
	cert    string
	key     string
}

func (cfg Config) listenPort(panelPort int) int {
	if cfg.Port != 0 {
		return cfg.Port
	}
	if panelPort == defaultMCPPort {
		return defaultMCPPort + 1
	}
	return defaultMCPPort
}

func (m *Module) publicHandler() http.Handler {
	router := gin.New()
	_ = router.SetTrustedProxies(m.cfg.Current().TrustedProxies)
	router.Use(gin.RecoveryWithWriter(io.Discard), func(c *gin.Context) {
		if origin := c.GetHeader("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, c.Request.Host) {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
		}
		c.Next()
	})
	m.RegisterPublicRoutes(router)
	return router
}

func (m *Module) applyListenerLocked(ctx context.Context, cfg Config, panel config.Config) error {
	if !cfg.Enabled {
		_ = m.bindListenerLocked(panel, listenerConfig{})
		return m.syncListenerPort(ctx, m.bound)
	}
	port := cfg.listenPort(panel.Port)
	if port < 1 || port > 65535 || port == panel.Port {
		return localize.Error("error.mcp_port_must_be_1_to_65535")
	}
	next := listenerConfig{panel.ListenAddr, port, panel.TLSCert, panel.TLSKey}
	previous := m.bound
	if err := m.bindListenerLocked(panel, next); err != nil {
		return err
	}
	if err := m.syncListenerPort(ctx, next); err != nil {
		if restoreErr := m.bindListenerLocked(panel, previous); restoreErr != nil {
			_ = m.bindListenerLocked(panel, listenerConfig{})
			return errors.Join(err, restoreErr)
		}
		return err
	}
	return nil
}

func (m *Module) bindListenerLocked(panel config.Config, next listenerConfig) error {
	if next == m.bound {
		return nil
	}
	if next.port == 0 {
		m.listener.Stop()
		m.bound = next
		return nil
	}
	panel.ListenAddr, panel.Port, panel.TLSCert, panel.TLSKey = next.address, next.port, next.cert, next.key
	if err := m.listener.Apply(panel); err != nil {
		return localize.Error("error.could_not_start_mcp_port_check_port", fmt.Sprintf("%d", next.port))
	}
	m.bound = next
	return nil
}

func (m *Module) syncListenerPort(ctx context.Context, bound listenerConfig) error {
	if m.syncPort == nil {
		return nil
	}
	port := bound.port
	if ip, err := netip.ParseAddr(bound.address); err == nil && ip.Unmap().IsLoopback() {
		port = 0
	}
	if err := m.syncPort(ctx, port); err != nil {
		return localize.Wrap("error.synchronising_mcp_firewall_rule_failed", 0, err)
	}
	return nil
}

func (m *Module) updateListenerLocked(ctx context.Context, old, next Config, portSpecified bool) (int, error) {
	panel := m.cfg.Current()
	if portSpecified && (next.Port < 1 || next.Port > 65535 || next.Port == panel.Port) {
		return response.Invalid, localize.Error("error.mcp_port_must_be_1_to_65535")
	}
	if !next.Enabled {
		if err := m.saveConfigLocked(next); err != nil {
			return response.Internal, err
		}
		// 即使防火墙暂时无法更新，也按用户要求关闭监听。
		if err := m.applyListenerLocked(ctx, next, panel); err != nil {
			failure := localize.Error("mcp.port_cleanup_failed", err)
			m.listenErr = localize.StoreError(failure)
			return response.Internal, failure
		}
		m.listenErr = ""
		return 0, nil
	}
	wasRunning := m.bound.port != 0
	if err := m.applyListenerLocked(ctx, next, panel); err != nil {
		return response.Conflict, err
	}
	if err := m.saveConfigLocked(next); err != nil {
		old.Enabled = wasRunning
		restoreErr := m.applyListenerLocked(context.WithoutCancel(ctx), old, panel)
		return response.Internal, errors.Join(err, restoreErr)
	}
	m.listenErr = ""
	return 0, nil
}

// SyncPanelListener 在面板启动或监听配置变化时同步 MCP 的地址和原生 TLS。
func (m *Module) SyncPanelListener(ctx context.Context, panel config.Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, err := m.loadConfigLocked()
	if err == nil {
		err = m.applyListenerLocked(ctx, cfg, panel)
	}
	if err != nil {
		// 如新监听配置不生效，释放旧入口，避免继续通过旧地址或协议接入。
		_ = m.bindListenerLocked(panel, listenerConfig{})
		m.listenErr = localize.StoreError(err)
		return errors.Join(err, m.syncListenerPort(context.WithoutCancel(ctx), listenerConfig{}))
	}
	m.listenErr = ""
	return nil
}

func (m *Module) ManagementPort() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bound.port
}

func (m *Module) Close(ctx context.Context) error {
	err := m.listener.Close(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bound = listenerConfig{}
	return errors.Join(err, m.syncListenerPort(ctx, m.bound))
}
