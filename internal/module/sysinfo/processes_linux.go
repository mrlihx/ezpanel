//go:build linux

package sysinfo

import (
	"context"

	"ezpanel/internal/response"
	"golang.org/x/sys/unix"
)

func terminatePID(ctx context.Context, pid int32, started int64) error {
	// 先固定目标；后续即使 PID 被复用，也只向这个 pidfd 指向的进程发信号。
	fd, e := unix.PidfdOpen(int(pid), 0)
	if e != nil {
		return &processFailure{response.System, "process.cannot_fix_target_process_system_does_not"}
	}
	defer unix.Close(fd)
	identity, ancestors, e := liveIdentity(ctx, pid)
	if e != nil {
		return e
	}
	if identity.Started != started {
		return &processFailure{response.Conflict, "process.process_identity_changed_please_refresh_the_list"}
	}
	if reason := protection(identity, ancestors); reason != "" {
		return &processFailure{response.Forbidden, reason}
	}
	if e := ctx.Err(); e != nil {
		return &processFailure{response.System, "process.identity_read_timeout_no_signal_sent"}
	}
	if e := unix.PidfdSendSignal(fd, unix.SIGTERM, nil, 0); e != nil {
		return &processFailure{response.System, "process.sigterm_sent_failed_process_may_have_been"}
	}
	return nil
}
