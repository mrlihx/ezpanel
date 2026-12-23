package pkgmgr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errTunnelRollbackIncomplete = errors.New("旧版二进制恢复未完成，已保留回滚文件")

func managedTunnelUnit(raw, expected string) bool {
	for _, key := range []string{"Description=", "WorkingDirectory=", "ExecStart="} {
		var wanted string
		for line := range strings.SplitSeq(expected, "\n") {
			if strings.HasPrefix(line, key) {
				wanted = line
				break
			}
		}
		count := 0
		for line := range strings.SplitSeq(raw, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, key) {
				if line != wanted {
					return false
				}
				count++
			}
		}
		if count != 1 {
			return false
		}
	}
	return true
}

type tunnelUnitState struct {
	installed bool
	running   bool
}

func (m *Manager) tunnelUnit(ctx context.Context, name, content string) (tunnelUnitState, error) {
	path := "/etc/systemd/system/" + name
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return tunnelUnitState{}, fmt.Errorf("服务文件不由面板管理：%s", path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return tunnelUnitState{}, err
		}
		if !managedTunnelUnit(string(raw), content) {
			return tunnelUnitState{}, fmt.Errorf("服务文件已被自定义，请先处理现有配置：%s", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return tunnelUnitState{}, err
	}

	out, err := m.Run(ctx, 15*time.Second, nil, "systemctl", "show", name, "-p", "LoadState", "-p", "ActiveState", "-p", "FragmentPath")
	fields := map[string]string{}
	for line := range strings.SplitSeq(out.Stdout, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			fields[key] = value
		}
	}
	if err != nil && fields["LoadState"] != "not-found" {
		return tunnelUnitState{}, err
	}
	if fragment := fields["FragmentPath"]; fragment != "" && fragment != path {
		return tunnelUnitState{}, fmt.Errorf("已存在其他来源的服务文件：%s", fragment)
	}
	_, err = os.Stat(path)
	installed := err == nil
	if !installed && fields["LoadState"] != "not-found" {
		return tunnelUnitState{}, fmt.Errorf("无法确认现有服务由面板管理：%s", name)
	}
	return tunnelUnitState{installed: installed, running: fields["ActiveState"] == "active" || fields["ActiveState"] == "activating"}, nil
}

func (m *Manager) tunnelSystemctl(ctx context.Context, args ...string) error {
	out, err := m.Run(ctx, 20*time.Second, nil, "systemctl", args...)
	if err != nil {
		return fmt.Errorf("systemctl %s: %w %s", strings.Join(args, " "), err, strings.TrimSpace(out.Stderr))
	}
	return nil
}

func (m *Manager) verifyTunnelBinary(ctx context.Context, binary, versionArg, expected string) (string, error) {
	out, err := m.Run(ctx, 5*time.Second, nil, binary, versionArg)
	if err != nil {
		return "", err
	}
	version := versionPattern.FindString(out.Stdout + " " + out.Stderr)
	if version == "" || (expected != "latest" && version != expected) {
		return "", fmt.Errorf("%s 版本校验失败，预期 %s，实际 %s", filepath.Base(binary), expected, version)
	}
	return version, nil
}

func (m *Manager) installTunnel(ctx context.Context, stage, unit, content string, binaries []string, start, enable bool, log func(string), commit func() error) (err error) {
	state, err := m.tunnelUnit(ctx, unit, content)
	if err != nil {
		return err
	}
	unitPath := "/etc/systemd/system/" + unit
	type binaryChange struct {
		path  string
		saved string
	}
	var changed []binaryChange
	var links []string
	started, enabled, wroteUnit := false, false, false
	defer func() {
		if err == nil {
			return
		}
		recoverCtx := context.WithoutCancel(ctx)
		if started {
			err = errors.Join(err, m.tunnelSystemctl(recoverCtx, "stop", unit))
		}
		if enabled {
			err = errors.Join(err, m.tunnelSystemctl(recoverCtx, "disable", unit))
		}
		for _, link := range links {
			err = errors.Join(err, removeTunnelLink(link, filepath.Join(filepath.Dir(stage), filepath.Base(link))))
		}
		for _, bin := range changed {
			if bin.saved == "" {
				err = errors.Join(err, os.Remove(bin.path))
			} else if restore := os.Rename(bin.saved, bin.path); restore != nil {
				err = errors.Join(err, fmt.Errorf("%w：%s: %w", errTunnelRollbackIncomplete, bin.saved, restore))
			}
		}
		if wroteUnit {
			err = errors.Join(err, os.Remove(unitPath), m.tunnelSystemctl(recoverCtx, "daemon-reload"))
		}
		if state.running {
			err = errors.Join(err, m.tunnelSystemctl(recoverCtx, "start", unit))
		}
	}()
	if state.running {
		if err := m.tunnelSystemctl(ctx, "stop", unit); err != nil {
			return err
		}
	}
	for _, path := range binaries {
		name := filepath.Base(path)
		change := binaryChange{path: path}
		if info, err := os.Lstat(path); err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("二进制路径已被占用：%s", path)
			}
			change.saved = filepath.Join(stage, name+".previous")
			if err := os.Link(path, change.saved); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Rename(filepath.Join(stage, name), path); err != nil {
			return err
		}
		changed = append(changed, change)
		link := filepath.Join("/usr/local/bin", name)
		if target, err := os.Readlink(link); errors.Is(err, os.ErrNotExist) {
			if err := os.Symlink(path, link); err != nil {
				return err
			}
			links = append(links, link)
		} else if target != path {
			log("保留已有命令：" + link + "，面板服务使用 " + path)
		}
	}
	if !state.installed {
		if err := writeFileAtomic(unitPath, []byte(content), 0644); err != nil {
			return err
		}
		wroteUnit = true
	}
	if err := m.tunnelSystemctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	if enable && !state.installed {
		enabled = true
		if err := m.tunnelSystemctl(ctx, "enable", unit); err != nil {
			return err
		}
	}
	if start || state.running {
		started = true
		if err := m.tunnelSystemctl(ctx, "start", unit); err != nil {
			return err
		}
		// Type=simple 可能在主进程刚启动时就返回成功。
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
		if err := m.tunnelSystemctl(ctx, "is-active", unit); err != nil {
			return err
		}
	}
	return commit()
}

func removeTunnelLink(link, binary string) error {
	target, err := os.Readlink(link)
	if err == nil && target == binary {
		return os.Remove(link)
	}
	return nil
}

func (m *Manager) removeTunnel(ctx context.Context, unit, content, root string, binaries ...string) error {
	state, err := m.tunnelUnit(ctx, unit, content)
	if err != nil {
		return err
	}
	if state.installed {
		if err := m.tunnelSystemctl(ctx, "disable", "--now", unit); err != nil {
			return err
		}
		if err := os.Remove("/etc/systemd/system/" + unit); err != nil {
			return err
		}
		if err := m.tunnelSystemctl(ctx, "daemon-reload"); err != nil {
			return err
		}
	}
	for _, binary := range binaries {
		if err := removeTunnelLink(filepath.Join("/usr/local/bin", filepath.Base(binary)), binary); err != nil {
			return err
		}
	}
	return os.RemoveAll(root)
}
