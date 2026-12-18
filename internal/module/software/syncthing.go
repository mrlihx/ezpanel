package software

import (
	"net/http"

	"ezpanel/internal/logview"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

func (m *Module) syncthingRoutes(r *gin.RouterGroup) {
	st := r.Group("/syncthing")
	st.GET("/overview", m.syncthingOverview)
	st.PUT("/options", m.saveSyncthingOptions)

	st.GET("/pending", m.syncthingPending)
	st.DELETE("/pending/devices/:deviceId", m.dismissSyncthingPendingDevice)
	st.DELETE("/pending/folders/:folderId", m.dismissSyncthingPendingFolder)

	st.GET("/devices", m.syncthingDevices)
	st.POST("/devices", m.createSyncthingDevice)
	st.PUT("/devices/:deviceId", m.updateSyncthingDevice)
	st.DELETE("/devices/:deviceId", m.deleteSyncthingDevice)
	st.POST("/devices/:deviceId/pause", func(c *gin.Context) { m.toggleSyncthingDevice(c, true) })
	st.POST("/devices/:deviceId/resume", func(c *gin.Context) { m.toggleSyncthingDevice(c, false) })

	st.GET("/folders", m.syncthingFolders)
	st.POST("/folders", m.createSyncthingFolder)
	st.PUT("/folders/:folderId", m.updateSyncthingFolder)
	st.DELETE("/folders/:folderId", m.deleteSyncthingFolder)
	st.POST("/folders/:folderId/action", m.syncthingFolderAction)
	st.GET("/folders/:folderId/ignores", m.syncthingFolderIgnores)
	st.PUT("/folders/:folderId/ignores", m.saveSyncthingFolderIgnores)
	st.GET("/folders/:folderId/conflicts", m.syncthingFolderConflicts)
	st.POST("/folders/:folderId/conflicts/resolve", m.resolveSyncthingConflict)

	st.GET("/log", m.syncthingLog)
	st.DELETE("/log", m.syncthingLog)
}

func (m *Module) syncthingOverview(c *gin.Context) {
	out, err := m.packages.SyncthingOverview(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	response.OK(c, out)
}

func (m *Module) saveSyncthingOptions(c *gin.Context) {
	var in pkgmgr.SyncthingOptions
	if !response.Bind(c, &in) {
		return
	}
	c.Set("panel.auditName", "Syncthing")
	restarted, err := m.packages.SaveSyncthingOptions(c.Request.Context(), in)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{"restarted": restarted})
}

func (m *Module) syncthingPending(c *gin.Context) {
	out, err := m.packages.SyncthingPending(c.Request.Context())
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, out)
}

func (m *Module) dismissSyncthingPendingDevice(c *gin.Context) {
	id := c.Param("deviceId")
	c.Set("panel.auditName", id)
	if err := m.packages.DismissSyncthingPendingDevice(c.Request.Context(), id); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) dismissSyncthingPendingFolder(c *gin.Context) {
	id := c.Param("folderId")
	c.Set("panel.auditName", id)
	if err := m.packages.DismissSyncthingPendingFolder(c.Request.Context(), id, c.Query("deviceId")); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) syncthingDevices(c *gin.Context) {
	list, err := m.packages.SyncthingDevices(c.Request.Context())
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{"list": list})
}

func (m *Module) createSyncthingDevice(c *gin.Context) {
	var in pkgmgr.SyncthingDevice
	if !response.Bind(c, &in) {
		return
	}
	c.Set("panel.auditName", in.DeviceID)
	if err := m.packages.SaveSyncthingDevice(c.Request.Context(), in, true); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) updateSyncthingDevice(c *gin.Context) {
	var in pkgmgr.SyncthingDevice
	if !response.Bind(c, &in) {
		return
	}
	in.DeviceID = c.Param("deviceId")
	c.Set("panel.auditName", in.DeviceID)
	if err := m.packages.SaveSyncthingDevice(c.Request.Context(), in, false); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) deleteSyncthingDevice(c *gin.Context) {
	id := c.Param("deviceId")
	c.Set("panel.auditName", id)
	if err := m.packages.DeleteSyncthingDevice(c.Request.Context(), id); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) toggleSyncthingDevice(c *gin.Context, paused bool) {
	id := c.Param("deviceId")
	c.Set("panel.auditName", id)
	if err := m.packages.ToggleSyncthingDevice(c.Request.Context(), id, paused); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) syncthingFolders(c *gin.Context) {
	list, err := m.packages.SyncthingFolders(c.Request.Context())
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{"list": list})
}

func (m *Module) createSyncthingFolder(c *gin.Context) {
	var in pkgmgr.SyncthingFolder
	if !response.Bind(c, &in) {
		return
	}
	c.Set("panel.auditName", in.ID)
	if err := m.packages.SaveSyncthingFolder(c.Request.Context(), in, true); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) updateSyncthingFolder(c *gin.Context) {
	var in pkgmgr.SyncthingFolder
	if !response.Bind(c, &in) {
		return
	}
	in.ID = c.Param("folderId")
	c.Set("panel.auditName", in.ID)
	if err := m.packages.SaveSyncthingFolder(c.Request.Context(), in, false); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) deleteSyncthingFolder(c *gin.Context) {
	id := c.Param("folderId")
	c.Set("panel.auditName", id)
	if err := m.packages.DeleteSyncthingFolder(c.Request.Context(), id); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) syncthingFolderAction(c *gin.Context) {
	id := c.Param("folderId")
	var in struct {
		Action string `json:"action"`
	}
	if !response.Bind(c, &in) {
		return
	}
	c.Set("panel.auditName", id)
	if err := m.packages.SyncthingFolderAction(c.Request.Context(), id, in.Action); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) syncthingFolderIgnores(c *gin.Context) {
	out, err := m.packages.SyncthingFolderIgnores(c.Request.Context(), c.Param("folderId"))
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, out)
}

func (m *Module) saveSyncthingFolderIgnores(c *gin.Context) {
	var in struct {
		Ignore []string `json:"ignore"`
	}
	if !response.Bind(c, &in) {
		return
	}
	id := c.Param("folderId")
	c.Set("panel.auditName", id)
	out, err := m.packages.SaveSyncthingFolderIgnores(c.Request.Context(), id, in.Ignore)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, out)
}

func (m *Module) syncthingFolderConflicts(c *gin.Context) {
	list, err := m.packages.SyncthingFolderConflicts(c.Request.Context(), c.Param("folderId"))
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{"list": list})
}

func (m *Module) resolveSyncthingConflict(c *gin.Context) {
	var in struct {
		RelativePath string `json:"relativePath"`
		Action       string `json:"action"`
	}
	if !response.Bind(c, &in) {
		return
	}
	id := c.Param("folderId")
	c.Set("panel.auditName", id+":"+in.RelativePath)
	if err := m.packages.ResolveSyncthingConflict(c.Request.Context(), id, in.RelativePath, in.Action); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) syncthingLog(c *gin.Context) {
	path := m.packages.SyncthingLogPath()
	if c.Request.Method == http.MethodDelete {
		c.Set("panel.auditName", "Syncthing")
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
