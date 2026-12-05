package website

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func (m *Module) projectLoad(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	if !pkgmgr.IsProjectRuntime(row.ProjectType) || row.RuntimeEnvironment == "" {
		response.FailEvent(c, response.Invalid, "api.the_project_has_no_readable_runtime")
		return
	}
	var pid int64
	if raw := c.Query("pid"); raw != "" {
		var err error
		pid, err = strconv.ParseInt(raw, 10, 32)
		if err != nil || pid < 1 {
			response.FailEvent(c, response.Invalid, "api.process_pid_invalid")
			return
		}
	}
	data, err := m.packages.ProjectLoad(c.Request.Context(), row.ID, int32(pid), row.RuntimePort)
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, data)
}

func (m *Module) projectService(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	if !pkgmgr.IsProjectRuntime(row.ProjectType) || row.RuntimeEnvironment == "" {
		response.FailEvent(c, response.Invalid, "api.there_is_no_project_running_environment_at")
		return
	}
	data, err := m.packages.ProjectService(c.Request.Context(), row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"container": data, "configuredPort": row.RuntimePort, "pending": row.RuntimePending, "target": row.ProxyTarget})
}

func (m *Module) StartProjectsOnBoot(ctx context.Context) {
	if err := m.recoverWebsiteAssets(ctx); err != nil && !errors.Is(err, pkgmgr.ErrUnsupported) {
		slog.Warn("runtime.failed_to_restore_openresty_site_extension", "error", err)
	}
	bootID, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return
	}
	marker := filepath.Join(m.cfg.DataDir(), "projects-boot-id")
	previous, _ := os.ReadFile(marker)
	if strings.TrimSpace(string(previous)) == strings.TrimSpace(string(bootID)) {
		return
	}
	var enabled []store.Website
	if err := m.db.Where("enabled = ? AND runtime_auto_start = ? AND runtime_command <> ''", true, true).Find(&enabled).Error; err != nil {
		slog.Error("runtime.failed_to_query_start_up_project", "error", err)
		return
	}
	// 同一次开机仅调度一次，面板重启和应用异常退出均不触发重试。
	if err := atomicWrite(marker, bootID, 0600); err != nil {
		slog.Error("runtime.failed_to_record_project_startup_batch", "error", err)
		return
	}
	for _, site := range enabled {
		if ctx.Err() != nil {
			return
		}
		_, err := m.tasks.Submit(task.Meta{Module: "website", Action: "project-autostart", Target: site.Name, ResourceID: site.ID, LockKey: "website:" + site.ID}, func(ctx context.Context, log *task.Log) (any, error) {
			var row store.Website
			if err := m.db.First(&row, "id = ?", site.ID).Error; err != nil {
				return nil, err
			}
			if !row.RuntimeAutoStart || !row.Enabled || m.packages.ProjectRunning(ctx, row.ID) {
				return nil, nil
			}
			if err := m.prepareProjectImage(ctx, &row, log.Line); err != nil {
				log.Error(err)
				return nil, err
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			old := row
			old.Enabled = false
			return nil, m.changeProject(ctx, &row, old, false, func() error { return m.saveProjectState(&row) })
		})
		if err != nil {
			slog.Warn("runtime.failed_to_submit_project_startup", "site", site.Name, "error", err)
		}
	}
}
