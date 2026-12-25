package security

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/hardening"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

type Module struct {
	cfg                 config.Config
	auth                *auth.Service
	mu                  sync.Mutex
	sshAlertMu          sync.Mutex
	sshAlertCfg         *SSHLoginAlertConfig
	alertSender         AlertSender
	hardening           *hardening.Manager
	syncFail2banSSHPort func(context.Context, int) error
}

func New(cfg config.Config, a *auth.Service) *Module { return &Module{cfg: cfg, auth: a} }
func (m *Module) Name() string                       { return "security" }
func (m *Module) SetFail2banSSHPortSync(fn func(context.Context, int) error) {
	m.syncFail2banSSHPort = fn
}

type PluginSecurityStatus struct {
	FirewallEnabled    bool       `json:"firewallEnabled"`
	FirewallRules      int        `json:"firewallRules"`
	HardeningEnabled   bool       `json:"hardeningEnabled"`
	HardeningRules     int        `json:"hardeningRules"`
	HardeningCheckedAt *time.Time `json:"hardeningCheckedAt,omitempty"`
}

func (m *Module) PluginStatus() (PluginSecurityStatus, error) {
	m.mu.Lock()
	firewall, err := m.readFirewall()
	m.mu.Unlock()
	if err != nil {
		return PluginSecurityStatus{}, err
	}
	var state hardening.State
	if m.hardening != nil {
		state = m.hardening.State()
	}
	return PluginSecurityStatus{
		FirewallEnabled: firewall.Enabled, FirewallRules: len(firewall.Rules),
		HardeningEnabled: state.Enabled, HardeningRules: len(state.Rules), HardeningCheckedAt: state.CheckedAt,
	}, nil
}

func (m *Module) ScanHardening() error {
	if m.hardening == nil {
		return localize.Error("error.system_hardening_is_not_initialized")
	}
	return m.hardening.Scan()
}
func (m *Module) Routes(g *gin.RouterGroup) {
	adminOnly := func(c *gin.Context) { auth.RequireAdminSession(c) }
	r := g.Group("/api/security")
	m.hardeningRoutes(r, adminOnly)
	r.GET("/firewall", m.firewall)
	r.PUT("/firewall", adminOnly, m.firewallSettings)
	r.POST("/firewall/rules", adminOnly, m.saveRule)
	r.POST("/firewall/rules/batch", adminOnly, m.batchRules)
	r.PUT("/firewall/rules/:id", adminOnly, m.saveRule)
	r.DELETE("/firewall/rules/:id", adminOnly, m.deleteRule)
	r.POST("/firewall/import", adminOnly, m.importRules)
	r.POST("/firewall/ip-pools/update", adminOnly, m.updateIPPools)
	r.GET("/ssh", m.ssh)
	r.PUT("/ssh", adminOnly, m.saveSSH)
	r.POST("/ssh/service", adminOnly, m.sshService)
	r.GET("/ssh/login-alert", m.getSSHLoginAlert)
	r.PUT("/ssh/login-alert", adminOnly, m.saveSSHLoginAlert)
	r.DELETE("/ssh/login-alert/logs", adminOnly, m.clearSSHLoginAlertLogs)
	r.GET("/ssh/users", adminOnly, m.sshUsers)
	r.POST("/ssh/users", adminOnly, m.createSSHUser)
	r.DELETE("/ssh/users/:name", adminOnly, m.deleteSSHUser)
	r.PUT("/ssh/users/:name/password", adminOnly, m.sshPassword)
	r.GET("/ssh/users/:name/keys", adminOnly, m.sshKeys)
	r.POST("/ssh/users/:name/keys", adminOnly, m.sshKeys)
}
func fail(c *gin.Context, err error) {
	response.FailError(c, response.System, err)
}
func run(ctx context.Context, name string, args ...string) (string, error) {
	bin := name
	if !filepath.IsAbs(name) {
		var err error
		bin, err = executor.LookPath(name)
		if err != nil {
			return "", localize.Error("error.system_not_installed", fmt.Sprintf("%s", name))
		}
	}
	result, err := executor.Run(ctx, 30*time.Second, bin, args...)
	if err != nil {
		return "", localize.Error("error.operation_failed", fmt.Sprintf("%s", name), fmt.Sprintf("%s", strings.TrimSpace(result.Stderr+result.Stdout)))
	}
	if result.Truncated {
		return "", localize.Error("error.system_response_exceeded_the_readout_limit")
	}
	return result.Stdout, nil
}

// 面板只写自己管理的文件，保存前保留一份备份。
func write(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil {
		if err = os.WriteFile(path+".panel-backup", old, 0600); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".security-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = file.Chmod(mode)
	if err == nil {
		_, err = file.Write(data)
	}
	err = errors.Join(err, file.Close())
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
