package software

import (
	"ezpanel/internal/auth"
	"ezpanel/internal/logview"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (m *Module) databaseInstances(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 10)
	if !ok {
		return
	}
	id := c.Param("id")
	if !pkgmgr.IsDatabaseContainer(id) {
		response.FailEvent(c, response.Invalid, "api.database_service_is_invalid")
		return
	}
	items, err := m.packages.DatabaseInstances(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	total := len(items)
	if response.PageRequested(c) {
		if focus := c.Query("focus"); focus != "" {
			for i, item := range items {
				if item.ID == focus {
					copy(items[1:i+1], items[:i])
					items[0] = item
					break
				}
			}
		}
		items = response.PageSlice(items, page, size)
	}
	response.OK(c, gin.H{"list": items, "total": total})
}

func (m *Module) databaseInstance(c *gin.Context) {
	item, err := m.packages.DatabaseInstance(c.Request.Context(), c.Param("id"), c.Param("instance"))
	if err != nil {
		fail(c, err)
		return
	}
	if item.ContainerID == "" {
		response.FailEvent(c, response.NotFound, "api.database_instance_does_not_exist")
		return
	}
	response.OK(c, item)
}

func (m *Module) databaseInstanceAction(c *gin.Context) {
	id, instance := c.Param("id"), c.Param("instance")
	var in struct {
		Action string `json:"action"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !pkgmgr.IsDatabaseContainer(id) ||
		(in.Action != "start" && in.Action != "stop" && in.Action != "restart" && in.Action != "remove") {
		response.FailEvent(c, response.Invalid, "api.database_instance_operation_is_invalid")
		return
	}
	if err := m.packages.DatabaseInstanceAction(c.Request.Context(), id, instance, in.Action); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if (id == "mysql" && instance != "default" || id == "mongodb" || id == "redis") && (in.Action == "start" || in.Action == "restart") {
		ctx := c.Request.Context()
		row, err := m.packages.DatabaseInstance(ctx, id, instance)
		if err == nil && id == "mysql" {
			err = m.db.WithContext(ctx).Model(&store.DBServer{}).Where("is_local = ? AND type = ? AND instance_id = ?", true, id, instance).Update("port", row.Port).Error
		} else if err == nil {
			connection := id + "-" + instance
			if instance == "default" {
				connection = "local"
			}
			err = m.db.WithContext(ctx).Model(&store.Setting{}).Where("key = ?", "database."+id+"."+connection).
				Update("value", gorm.Expr("json_set(value, '$.port', ?)", row.Port)).Error
		}
		if err != nil {
			fail(c, err)
			return
		}
	}
	response.OK(c, nil)
}

func (m *Module) saveDatabaseInstancePort(c *gin.Context) {
	var in struct {
		Port int `json:"port"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if err := m.packages.SaveDatabaseInstancePort(c.Request.Context(), c.Param("id"), c.Param("instance"), in.Port); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) saveDatabaseInstanceRemoteAccess(c *gin.Context) {
	id, instance := c.Param("id"), c.Param("instance")
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	row, err := m.packages.SaveDatabaseInstanceRemoteAccess(c.Request.Context(), id, instance, in.Enabled)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, row)
}

func (m *Module) databaseInstancePassword(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	id, instance := c.Param("id"), c.Param("instance")
	if !pkgmgr.IsDatabaseContainer(id) {
		response.FailEvent(c, response.Invalid, "api.database_service_is_invalid")
		return
	}
	password, err := m.packages.DatabaseInstancePassword(id, instance)
	if err != nil {
		response.FailEvent(c, response.NotFound, "api.initial_password_not_available_for_instance")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"password": password})
}

func (m *Module) databaseInstanceSettings(c *gin.Context) {
	ctx, id, instance := c.Request.Context(), c.Param("id"), c.Param("instance")
	if c.Request.Method == "PUT" {
		var in struct {
			Content  string `json:"content"`
			Revision string `json:"revision"`
		}
		if !response.Bind(c, &in) {
			return
		}
		if err := m.packages.SaveDatabaseInstanceSettings(ctx, id, instance, in.Content, in.Revision); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	out, err := m.packages.DatabaseInstanceSettings(ctx, id, instance)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, out)
}

func (m *Module) databaseInstanceOptions(c *gin.Context) {
	ctx, id, instance := c.Request.Context(), c.Param("id"), c.Param("instance")
	if c.Request.Method == "PUT" {
		var in struct {
			Values   map[string]string `json:"values"`
			Revision string            `json:"revision"`
		}
		if !response.Bind(c, &in) {
			return
		}
		if err := m.packages.SaveDatabaseInstanceOptions(ctx, id, instance, in.Revision, in.Values); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	config, values, err := m.packages.DatabaseInstanceOptions(ctx, id, instance)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{"revision": config.Revision, "values": values})
}

func (m *Module) databaseInstanceLog(c *gin.Context) {
	ctx, id, instance := c.Request.Context(), c.Param("id"), c.Param("instance")
	if id != "mysql" && id != "mongodb" && id != "postgresql" {
		response.FailEvent(c, response.Invalid, "api.invalid_log_type")
		return
	}
	row, err := m.packages.DatabaseInstance(ctx, id, instance)
	if err != nil {
		fail(c, err)
		return
	}
	if row.ContainerID == "" {
		response.FailEvent(c, response.NotFound, "api.database_instance_does_not_exist")
		return
	}
	if id == "mysql" {
		out, err := m.packages.MySQLErrorLog(ctx, row, c.Request.Method == "DELETE")
		if err != nil {
			fail(c, err)
			return
		}
		response.OK(c, out)
		return
	}
	if c.Request.Method == "DELETE" {
		response.FailEvent(c, response.Invalid, "api.this_log_does_not_support_emptying")
		return
	}
	sources, err := m.packages.DatabaseLogSources(ctx, id, row)
	if err != nil {
		fail(c, err)
		return
	}
	path := ""
	if len(sources) > 0 && sources[0].ID == "file" {
		out, err := logview.ReadRecent(sources[0].Path, logview.DefaultRecentAge, logview.DefaultRecentMaxBytes)
		if err != nil {
			fail(c, err)
			return
		}
		out.Clearable = false
		response.OK(c, out)
		return
	}
	if row.Running {
		// 读取运行中容器挂载的配置，避免使用尚未生效的日志路径。
		path = m.packages.MongoInstanceLogPath(ctx, row)
	}
	out, err := m.packages.DatabaseInstanceLog(ctx, id, row, path)
	if err != nil {
		fail(c, err)
		return
	}
	response.OK(c, out)
}
