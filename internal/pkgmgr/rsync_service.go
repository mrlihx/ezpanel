package pkgmgr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ezpanel/internal/localize"
)

const rsyncConfig = "/etc/rsyncd.conf"

func (m *Manager) rsyncDefaultConfig() string {
	return "address = 0.0.0.0\nport = 873\nlog file = " + m.layout().RsyncLog() + "\n"
}

// ManagedRsyncService 识别面板专用接收服务，保留共用配置和系统客户端。
func (m *Manager) ManagedRsyncService(ctx context.Context) (string, bool, error) {
	data, err := os.ReadFile(rsyncConfig)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	content := string(data)
	if content != m.rsyncDefaultConfig() {
		before, managed, found := strings.Cut(content, rsyncStart+"\n")
		_, after, complete := strings.Cut(managed, rsyncEnd)
		if !found || !complete {
			return "", false, nil
		}
		panelLog := false
		for line := range strings.SplitSeq(before+after, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") && !strings.EqualFold(line, "[global]") {
				return "", false, nil
			}
			key, value, _ := strings.Cut(line, "=")
			if strings.TrimSpace(key) == "log file" {
				panelLog = strings.TrimSpace(value) == m.layout().RsyncLog()
			}
		}
		if !panelLog {
			return "", false, nil
		}
	}
	state, err := m.Status(ctx, "rsync")
	return state.Unit, err == nil, err
}

func (m *Manager) prepareRsync() error {
	if err := ensurePublicTree(m.layout().Root(), m.layout().LogDir(), m.layout().RsyncLogDir()); err != nil {
		return err
	}
	if _, err := os.Lstat(rsyncConfig); !os.IsNotExist(err) {
		return err
	}
	return writeHostConfig(rsyncConfig, []byte(m.rsyncDefaultConfig()))
}

func (m *Manager) rsyncDetachedPath() string {
	return filepath.Join(m.cfg.DataDir(), "rsync-detached")
}

func (m *Manager) enableRsync(ctx context.Context, unit string) error {
	if _, err := m.Run(ctx, 30*time.Second, nil, systemctlPath, "enable", "--now", unit); err != nil {
		return err
	}
	if _, err := m.Run(ctx, 10*time.Second, nil, systemctlPath, "is-active", "--quiet", unit); err != nil {
		return localize.Error("error.rsync_reception_service_not_started_please_check")
	}
	if err := os.Remove(m.rsyncDetachedPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// 系统依赖要求保留包时，只移除面板管理的接收服务。
func (m *Manager) detachRsync(ctx context.Context, state State, dependency string, log func(string)) (State, error) {
	result, err := m.Run(ctx, 30*time.Second, nil, systemctlPath, "disable", "--now", state.Unit)
	if err != nil {
		return state, localize.Error("error.failed_to_stop_the_rsync_receiver", fmt.Sprintf("%s", strings.TrimSpace(result.Stdout+" "+result.Stderr)))
	}
	if err := writeHostConfig(m.rsyncDetachedPath(), []byte(dependency+"\n")); err != nil {
		return state, err
	}
	localize.Emit(ctx, log, localize.New("task.the_rsync_receiver_is_disabled_its_system", dependency))
	return m.Status(ctx, "rsync")
}
