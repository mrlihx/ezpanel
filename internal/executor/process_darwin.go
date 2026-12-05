package executor

import (
	"os/exec"
	"syscall"

	"ezpanel/internal/localize"
)

func pluginCredentials(cmd *exec.Cmd, o ProcessOptions) error {
	if !o.Dev {
		return localize.Error("error.non_linux_plugin_process_only_supports_dev")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}
