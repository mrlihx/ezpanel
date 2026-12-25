package file

import (
	"encoding/json"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type directoryTab struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type fileWorkspace struct {
	Tabs   []directoryTab `json:"tabs"`
	Active string         `json:"active"`
}

func workspaceSettingKey(session auth.Session) string {
	if session.ProxyUserKey != "" {
		return "files.workspace." + session.ProxyUserKey
	}
	return fmt.Sprintf("files.workspace.%d", session.User.ID)
}

func (m *Module) workspace(c *gin.Context) {
	var setting store.Setting
	key := workspaceSettingKey(auth.Current(c))
	err := m.db.Where("key = ?", key).First(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.OK(c, fileWorkspace{Tabs: []directoryTab{{ID: "1", Path: "/"}}, Active: "1"})
		return
	}
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_file_workspace")
		return
	}
	var workspace fileWorkspace
	if json.Unmarshal([]byte(setting.Value), &workspace) != nil {
		response.FailEvent(c, response.System, "api.document_workspace_records_are_corrupted")
		return
	}
	response.OK(c, workspace)
}

func (m *Module) saveWorkspace(c *gin.Context) {
	var workspace fileWorkspace
	if !response.Bind(c, &workspace) {
		return
	}
	ids := make(map[string]bool, len(workspace.Tabs))
	for i, tab := range workspace.Tabs {
		if tab.ID == "" || len(tab.ID) > 64 || ids[tab.ID] || !filepath.IsAbs(tab.Path) || strings.ContainsRune(tab.Path, 0) {
			response.FailEvent(c, response.Invalid, "api.invalid_file_workspace_parameter")
			return
		}
		ids[tab.ID] = true
		workspace.Tabs[i].Path = filepath.Clean(tab.Path)
	}
	if !ids[workspace.Active] {
		response.FailEvent(c, response.Invalid, "api.current_directory_tab_does_not_exist")
		return
	}
	// 这里只保存目录位置；恢复后仍由文件接口执行原有路径保护。
	data, err := json.Marshal(workspace)
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_save_file_workspace")
		return
	}
	key := workspaceSettingKey(auth.Current(c))
	err = m.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&store.Setting{Key: key, Value: string(data)}).Error
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_save_file_workspace")
		return
	}
	response.OK(c, nil)
}
