package security

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"ezpanel/internal/hardening"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

func (m *Module) ConfigureHardening(ctx context.Context) error {
	manager, err := hardening.New(filepath.Join(m.cfg.DataDir(), "hardening"))
	if err != nil {
		return localize.Wrap("error.loading_systems_to_strengthen_configuration", 0, err)
	}
	m.hardening = manager
	go func() {
		manager.Start(ctx)
		if err := manager.Close(); err != nil {
			slog.Warn("runtime.hardening_close_failed", "error", err)
		}
	}()
	return nil
}

func (m *Module) hardeningRoutes(r *gin.RouterGroup, adminOnly gin.HandlerFunc) {
	r.GET("/hardening", m.hardeningState)
	r.PUT("/hardening", adminOnly, m.hardeningSettings)
	r.POST("/hardening/scan", adminOnly, m.hardeningScan)
	r.POST("/hardening/rules", adminOnly, m.hardeningRule)
	r.PUT("/hardening/rules/:id", adminOnly, m.hardeningRule)
	r.DELETE("/hardening/rules/:id", adminOnly, m.hardeningRule)
	r.POST("/hardening/rules/:id/action", adminOnly, m.hardeningAction)
}

func (m *Module) hardeningState(c *gin.Context) {
	if m.hardening == nil {
		response.FailEvent(c, response.System, "api.system_hardening_is_not_initialized")
		return
	}
	state := m.hardening.State()
	locale := localize.FromRequest(c.Request)
	state.Notice = locale.Record(state.Notice)
	state.DirectoryNotice = locale.Record(state.DirectoryNotice)
	for i := range state.Rules {
		state.Rules[i].Message = locale.Record(state.Rules[i].Message)
	}
	for i := range state.Events {
		state.Events[i].Message = locale.Record(state.Events[i].Message)
	}
	response.OK(c, struct {
		hardening.State
		RecoveryCommand string `json:"recoveryCommand"`
	}{state, fmt.Sprintf("ezpanel hardening-recover --install-dir '%s'", strings.ReplaceAll(m.cfg.InstallDir, "'", "'\"'\"'"))})
}

func (m *Module) hardeningSettings(c *gin.Context) {
	if m.hardening == nil {
		response.FailEvent(c, response.System, "api.system_hardening_is_not_initialized_2")
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !response.Bind(c, &input) {
		return
	}
	if input.Enabled == nil {
		response.FailEvent(c, response.Invalid, "api.select_the_system_to_strengthen_the_switch")
		return
	}
	action := "disable"
	if *input.Enabled {
		action = "enable"
	}
	c.Set("panel.auditAction", action)
	if err := m.hardening.SetEnabled(*input.Enabled); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	m.hardeningState(c)
}

func (m *Module) hardeningScan(c *gin.Context) {
	if m.hardening == nil {
		response.FailEvent(c, response.System, "api.system_hardening_is_not_initialized_2")
		return
	}
	c.Set("panel.auditAction", "scan")
	if err := m.hardening.Scan(); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	m.hardeningState(c)
}

func (m *Module) hardeningRule(c *gin.Context) {
	if m.hardening == nil {
		response.FailEvent(c, response.System, "api.system_hardening_is_not_initialized_2")
		return
	}
	id := c.Param("id")
	if c.Request.Method == http.MethodDelete {
		for _, row := range m.hardening.State().Rules {
			if row.ID == id {
				c.Set("panel.auditName", row.Path)
				break
			}
		}
		if err := m.hardening.DeleteRule(id); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	} else {
		var input hardening.RuleInput
		if !response.Bind(c, &input) {
			return
		}
		c.Set("panel.auditName", input.Path)
		if _, err := m.hardening.SaveRule(id, input); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	m.hardeningState(c)
}

func (m *Module) hardeningAction(c *gin.Context) {
	if m.hardening == nil {
		response.FailEvent(c, response.System, "api.system_hardening_is_not_initialized_2")
		return
	}
	var input struct {
		Action  string `json:"action"`
		Minutes int    `json:"minutes"`
	}
	if !response.Bind(c, &input) {
		return
	}
	c.Set("panel.auditAction", input.Action)
	for _, row := range m.hardening.State().Rules {
		if row.ID == c.Param("id") {
			c.Set("panel.auditName", row.Path)
			break
		}
	}
	if err := m.hardening.Action(c.Param("id"), input.Action, input.Minutes); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	m.hardeningState(c)
}
