//go:build linux

package pkgmgr

import (
	"context"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"strconv"
	"strings"
	"time"
)

func (m *Manager) pinNginx(p oldProcess) (int, error) {
	fd, e := unix.PidfdOpen(p.PID, 0)
	if e != nil {
		return -1, e
	}
	current, e := processInfo(p.PID)
	exe, readErr := os.Readlink(fmt.Sprintf("/proc/%d/exe", p.PID))
	if e != nil || readErr != nil || current.Started != p.Started || !strings.HasPrefix(exe, m.installRoot("nginx")+"/") {
		unix.Close(fd)
		return -1, localize.Error("error.the_nginx_process_identity_changed")
	}
	return fd, nil
}
func (m *Manager) notifyMain(ctx context.Context, pid int) error {
	bin, e := m.LookPath("systemd-notify")
	if e != nil {
		return e
	}
	_, e = m.Run(ctx, 30*time.Second, append(executor.DefaultEnv(), "NOTIFY_SOCKET=/run/systemd/notify"), bin, "--pid="+strconv.Itoa(pid), "MAINPID="+strconv.Itoa(pid))
	return e
}
func (m *Manager) hotNginx(ctx context.Context, prefix, unit string, old oldProcess, log func(string)) (failure error) {
	fd, e := m.pinNginx(old)
	if e != nil {
		return e
	}
	defer unix.Close(fd)
	if e = unix.PidfdSendSignal(fd, unix.SIGUSR2, nil, 0); e != nil {
		return e
	}
	localize.Emit(ctx, log, localize.New("task.nginx_has_started_a_new_main_process"))
	newFD := -1
	defer func() {
		if newFD >= 0 {
			if failure != nil {
				recovery, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				_ = m.notifyMain(recovery, old.PID)
				_ = unix.PidfdSendSignal(newFD, unix.SIGQUIT, nil, 0)
			}
			unix.Close(newFD)
		}
	}()
	deadline := time.Now().Add(30 * time.Second)
	newPID := 0
	for {
		b, e := os.ReadFile("/run/nginx.pid")
		if e == nil {
			pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			if pid > 2 && pid != old.PID {
				exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
				children, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", pid, pid))
				if strings.HasPrefix(exe, prefix+"/") && newFD < 0 {
					p, e := processInfo(pid)
					if e != nil {
						return e
					}
					newFD, e = m.pinNginx(p)
					if e != nil {
						return e
					}
					newPID = pid
				}
				if newPID == pid && newFD >= 0 && len(strings.Fields(string(children))) > 0 {
					break
				}
			}
		}
		if time.Now().After(deadline) {
			return localize.Error("error.the_new_main_process_of_nginx_is")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	if e = m.notifyMain(ctx, newPID); e != nil {
		return localize.Wrap("error.the_main_process_of_systemd_failed", 0, e)
	}
	pid, e := m.mainPID(ctx, unit)
	if e != nil || pid != newPID {
		return localize.Error("error.systemd_has_not_confirmed_the_new_nginx")
	}
	if e = unix.PidfdSendSignal(fd, unix.SIGQUIT, nil, 0); e != nil {
		return e
	}
	localize.Emit(ctx, log, localize.New("task.nginx_main_process_has_been_handed_over"))
	return nil
}
