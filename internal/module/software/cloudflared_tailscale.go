package software

import (
	"ezpanel/internal/auth"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"

	"github.com/gin-gonic/gin"
)

func (m *Module) cloudflaredTailscaleRoutes(r *gin.RouterGroup) {
	r.GET("/cloudflared/config", m.getCloudflaredConfig)
	r.PUT("/cloudflared/config", m.saveCloudflaredConfig)

	r.GET("/tailscale/status", m.getTailscaleStatus)
	r.POST("/tailscale/up", m.tailscaleUp)
	r.POST("/tailscale/down", m.tailscaleDown)
	r.POST("/tailscale/logout", m.tailscaleLogout)
}

func (m *Module) getCloudflaredConfig(c *gin.Context) {
	cfg, err := m.packages.CloudflaredConfig()
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, cfg)
}

func (m *Module) saveCloudflaredConfig(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		Token      string `json:"token"`
		ClearToken bool   `json:"clearToken"`
		ExtraArgs  string `json:"extraArgs"`
		Restart    bool   `json:"restart"`
	}
	if !response.Bind(c, &in) {
		return
	}
	cfg, err := m.packages.SaveCloudflaredConfig(c.Request.Context(), in.Token, in.ClearToken, in.ExtraArgs, in.Restart)
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	response.OK(c, cfg)
}

func (m *Module) getTailscaleStatus(c *gin.Context) {
	st, err := m.packages.TailscaleNetStatus(c.Request.Context())
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, st)
}

func (m *Module) tailscaleUp(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in pkgmgr.TailscaleUpInput
	if !response.Bind(c, &in) {
		return
	}
	st, err := m.packages.TailscaleUp(c.Request.Context(), in)
	if err != nil {
		response.Fail(c, response.System, err.Error())
		return
	}
	response.OK(c, st)
}

func (m *Module) tailscaleDown(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	st, err := m.packages.TailscaleDown(c.Request.Context())
	if err != nil {
		response.Fail(c, response.System, err.Error())
		return
	}
	response.OK(c, st)
}

func (m *Module) tailscaleLogout(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	st, err := m.packages.TailscaleLogout(c.Request.Context())
	if err != nil {
		response.Fail(c, response.System, err.Error())
		return
	}
	response.OK(c, st)
}
