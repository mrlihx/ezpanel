package executor

import (
	"os/exec"
	"syscall"

	"ezpanel/internal/localize"
)

func pluginCredentials(cmd *exec.Cmd, o ProcessOptions) error {
	if o.UID == 0 || o.GID == 0 {
		return localize.Error("error.plugin_must_use_non_root_uid_gid")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Credential: &syscall.Credential{Uid: o.UID, Gid: o.GID, Groups: []uint32{}, NoSetGroups: false}}
	return nil
}
