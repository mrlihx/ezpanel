package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"ezpanel/internal/config"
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

func (m *Module) applyListenerLocked(cfg Config, panel config.Config) error {
	if !cfg.Enabled {
		if m.bound.port != 0 {
			m.listener.Stop()
		}
		m.bound = listenerConfig{}
		return nil
	}
	port := cfg.listenPort(panel.Port)
	if port < 1 || port > 65535 || port == panel.Port {
		return errors.New("MCP 端口须为 1 至 65535，且不能与面板端口相同")
	}
	next := listenerConfig{panel.ListenAddr, port, panel.TLSCert, panel.TLSKey}
	if next == m.bound {
		return nil
	}
	panel.Port = port
	if err := m.listener.Apply(panel); err != nil {
		return fmt.Errorf("无法启动 MCP 端口 %d，请检查端口占用或 TLS 证书", port)
	}
	m.bound = next
	return nil
}

func (m *Module) updateListenerLocked(old, next Config, portSpecified bool) (int, error) {
	panel := m.cfg.Current()
	if portSpecified && (next.Port < 1 || next.Port > 65535 || next.Port == panel.Port) {
		return response.Invalid, errors.New("MCP 端口须为 1 至 65535，且不能与面板端口相同")
	}
	wasRunning := m.bound.port != 0
	if next.Enabled {
		if err := m.applyListenerLocked(next, panel); err != nil {
			return response.Conflict, err
		}
	}
	if err := m.saveConfigLocked(next); err != nil {
		if next.Enabled {
			old.Enabled = wasRunning
			_ = m.applyListenerLocked(old, panel)
		}
		return response.Internal, err
	}
	if !next.Enabled {
		_ = m.applyListenerLocked(next, panel)
	}
	m.listenErr = ""
	return 0, nil
}

// SyncPanelListener 在面板启动或监听配置变化时同步 MCP 的地址和原生 TLS。
func (m *Module) SyncPanelListener(panel config.Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, err := m.loadConfigLocked()
	if err == nil {
		err = m.applyListenerLocked(cfg, panel)
	}
	if err != nil {
		// 如新监听配置不生效，释放旧入口，避免继续通过旧地址或协议接入。
		_ = m.applyListenerLocked(Config{}, panel)
		m.listenErr = "MCP 监听未启动，请检查端口和 HTTPS 配置"
		return err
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
	return m.listener.Close(ctx)
}
