package plugin

import (
	"context"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/module/security"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func (m *Module) appStatus(c *gin.Context) {
	id := c.Param("app")
	if !pkgmgr.ValidID(id) {
		response.FailEvent(c, response.NotFound, "api.application_does_not_exist")
		return
	}
	if !m.authorizeResource(c, "apps", id) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	state, err := m.services.Packages.Status(ctx, id)
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_read_application_status")
		return
	}
	response.OK(c, gin.H{"id": state.ID, "name": state.Name, "installed": state.Installed, "running": state.Running, "version": state.Version})
}

func (m *Module) controlApp(c *gin.Context) {
	id := c.Param("app")
	if !m.authorizeResource(c, "apps", id) {
		return
	}
	var in struct{ Action string }
	if !response.Bind(c, &in) {
		return
	}
	switch in.Action {
	case "start", "stop", "restart", "reload":
	default:
		response.FailEvent(c, response.Invalid, "api.application_invalid")
		return
	}
	m.submitManagedAction(c, "app-"+in.Action, pkgmgr.Name(id), id, "plugin-app:"+id, func(ctx context.Context, log *task.Log) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		state, err := m.services.Packages.Service(ctx, id, in.Action)
		if err != nil {
			log.Error(err)
		}
		return gin.H{"running": state.Running}, err
	})
}

func (m *Module) securitySnapshot(c *gin.Context) {
	status, err := m.services.Security.PluginStatus()
	if err != nil {
		response.FailEvent(c, response.System, "api.unable_to_read_security_module_status")
		return
	}
	enabled, err := m.services.WAF.PluginStatus(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.unable_to_read_waf_status")
		return
	}
	response.OK(c, struct {
		security.PluginSecurityStatus
		WAFEnabled bool `json:"wafEnabled"`
	}{status, enabled})
}

func (m *Module) scanHardening(c *gin.Context) {
	m.submitManagedAction(c, "hardening-scan", "系统加固", "", "hardening:scan", func(context.Context, *task.Log) (any, error) {
		return nil, m.services.Security.ScanHardening()
	})
}

func (m *Module) auditHistory(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	rows, total, err := store.QueryOpLogs(m.db, store.OpLogFilter{
		Module: "plugin:" + identity(c).id,
		Page:   page,
		Size:   size,
	})
	if err != nil {
		response.FailEvent(c, response.System, "api.audit_log_unavailable")
		return
	}
	locale := localize.FromRequest(c.Request)
	for i := range rows {
		rows[i].Target = locale.AuditTarget(rows[i].Target)
		rows[i].ErrorMsg = locale.Record(rows[i].ErrorMsg)
	}
	response.OK(c, gin.H{"list": rows, "total": total})
}
