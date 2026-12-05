package sysinfo

import (
	"os"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func (m *Module) restart(c *gin.Context) {
	var input struct {
		Target string `json:"target"`
	}
	if !response.Bind(c, &input) {
		return
	}
	if input.Target != "server" && input.Target != "panel" {
		response.FailEvent(c, response.Invalid, "api.please_select_whether_to_restart_the_server")
		return
	}
	c.Set("panel.auditName", input.Target)
	ctx := c.Request.Context()
	var running int64
	if m.db == nil || m.db.WithContext(ctx).Model(&store.Task{}).Where("status = ?", "running").Count(&running).Error != nil {
		response.FailEvent(c, response.System, "api.could_not_read_panel_task_state")
		return
	}
	if running > 0 {
		response.FailEvent(c, response.Conflict, "api.please_wait_for_the_panel_to_be")
		return
	}
	bin, err := executor.LookPath("systemctl")
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.this_environment_does_not_support_restarting_through")
		return
	}
	runner, err := executor.LookPath("systemd-run")
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.this_environment_is_not_stymd_run_and_2")
		return
	}
	args := []string{"reboot"}
	if input.Target == "panel" {
		const unit = "ezpanel.service"
		result, err := executor.Run(ctx, 5*time.Second, bin, "show", "--property=MainPID", "--value", unit)
		if err != nil || strings.TrimSpace(result.Stdout) != strconv.Itoa(os.Getpid()) {
			response.FailEvent(c, response.Invalid, "api.when_the_front_panel_is_not_started")
			return
		}
		args = []string{"--no-block", "restart", unit}
	}
	// 由独立的定时单元执行，给当前请求留出返回响应和写审计的时间。
	job := append([]string{"--quiet", "--collect", "--unit=ezpanel-restart", "--on-active=2s", "--timer-property=AccuracySec=1s", bin}, args...)
	if _, err = executor.Run(ctx, 10*time.Second, runner, job...); err != nil {
		response.FailEvent(c, response.System, "api.failed_to_restart_request_submission_check_systemmd")
		return
	}
	response.OK(c, nil)
}
