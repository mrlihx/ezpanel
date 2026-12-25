package software

import (
	"context"
	"ezpanel/internal/localize"
	"net/http"
	"path/filepath"

	"ezpanel/internal/auth"
	"ezpanel/internal/logview"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func (m *Module) frpRoutes(r *gin.RouterGroup) {
	r.GET("/frp/services", func(c *gin.Context) {
		rows, err := m.packages.FRPServices(c.Request.Context())
		if err != nil {
			fail(c, err)
			return
		}
		response.OK(c, gin.H{"list": rows})
	})
	r.GET("/frp/services/:role/config", m.frpConfig)
	r.PUT("/frp/services/:role/config", m.frpConfig)
	r.POST("/frp/services/:role/action", m.frpAction)
	r.GET("/frp/services/:role/log", m.frpLog)
	r.DELETE("/frp/services/:role/log", m.frpLog)
}
func (m *Module) frpConfig(c *gin.Context) {
	role := c.Param("role")
	if !pkgmgr.ValidFRPRole(role) {
		response.FailEvent(c, response.Invalid, "api.frp_service_type_invalid")
		return
	}
	if c.Request.Method == http.MethodGet {
		out, err := m.packages.FRPConfig(role)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		response.OK(c, out)
		return
	}
	if !auth.RequireAdminSession(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	var input pkgmgr.FRPConfigInput
	if !response.Bind(c, &input) {
		return
	}
	c.Set("panel.auditName", role)
	release, err := m.tasks.Acquire("software-install:frp")
	if err != nil {
		fail(c, err)
		return
	}
	defer release()
	mode, err := m.packages.SaveFRPConfig(c.Request.Context(), role, input)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{"mode": mode})
}
func (m *Module) frpAction(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	role := c.Param("role")
	var input struct {
		Action      string `json:"action"`
		Version     string `json:"version"`
		GitHubProxy string `json:"githubProxy"`
	}
	if !response.Bind(c, &input) {
		return
	}
	labels := map[string]string{"install": "software.frp.action.install", "reinstall": "software.frp.action.reinstall", "uninstall": "software.frp.action.uninstall", "start": "software.frp.action.start", "stop": "software.frp.action.stop", "restart": "software.frp.action.restart", "reload": "software.frp.action.reload"}
	if !pkgmgr.ValidFRPRole(role) || labels[input.Action] == "" || input.Action == "reload" && role != "frpc" {
		response.FailEvent(c, response.Invalid, "api.frp_service_operation_invalid")
		return
	}
	rows, err := m.packages.FRPServices(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	var service pkgmgr.FRPService
	for _, row := range rows {
		if row.Role == role {
			service = row
		}
	}
	if input.Action == "install" && service.Installed || input.Action != "install" && !service.Installed {
		response.FailEvent(c, response.Invalid, "api.the_service_status_has_changed_please_refresh")
		return
	}
	if input.Action == "reinstall" {
		input.Version = service.Version
	}
	if input.Action == "install" && input.Version == "" {
		response.FailEvent(c, response.Invalid, "api.please_select_the_installation_version")
		return
	}
	c.Set("panel.auditName", role)
	if input.Action != "install" && input.Action != "reinstall" && input.Action != "uninstall" {
		release, err := m.tasks.Acquire("software-install:frp")
		if err != nil {
			fail(c, err)
			return
		}
		defer release()
		if err = m.packages.FRPAction(c.Request.Context(), role, input.Action, "", nil); err != nil {
			fail(c, err)
			return
		}
		rows, err = m.packages.FRPServices(c.Request.Context())
		if err != nil {
			fail(c, err)
			return
		}
		response.OK(c, gin.H{"list": rows})
		return
	}
	var choice pkgmgr.SourceSelection
	if input.Action == "install" || input.Action == "reinstall" {
		choice, err = m.packages.SelectSource("frp", pkgmgr.SourceSelection{
			Source:      "official",
			GitHubProxy: input.GitHubProxy,
		})
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	session := auth.Current(c)
	id, err := m.tasks.Submit(task.Meta{Module: "software", Action: input.Action, TargetEvent: localize.New("task.target.frp_service", localize.New(labels[input.Action]), role), ResourceID: "frp", LockKey: "software-install:frp", Username: session.User.Username, IP: m.auth.ClientIP(c)}, func(ctx context.Context, log *task.Log) (any, error) {
		err := m.packages.FRPAction(ctx, role, input.Action, input.Version, log.Line, choice)
		if err != nil {
			return nil, err
		}
		return m.packages.FRPServices(ctx)
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
func (m *Module) frpLog(c *gin.Context) {
	role := c.Param("role")
	if !pkgmgr.ValidFRPRole(role) {
		response.FailEvent(c, response.Invalid, "api.frp_service_type_invalid")
		return
	}
	path := filepath.Join(m.cfg.Layout().AppLogDir("frp"), role+".log")
	if c.Request.Method == http.MethodDelete {
		if err := logview.Clear(path); err != nil {
			response.FailError(c, response.System, err)
			return
		}
		response.OK(c, nil)
		return
	}
	if c.Query("stream") == "true" {
		m.streamSoftwareLog(c, path)
		return
	}
	text, err := logview.ReadRecent(path, logview.DefaultRecentAge, logview.DefaultRecentMaxBytes)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, text)
}
