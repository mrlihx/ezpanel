package pkgmgr

import "ezpanel/internal/localize"

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/executor"
)

var installedPackageName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9+._-]*$`)

func (m *Manager) installedPackageNames(ctx context.Context, sys System) ([]string, error) {
	command, args := "rpm", []string{"-qa", "--qf", "%{NAME}\n"}
	if sys.Manager == "apt-get" {
		command, args = "dpkg-query", []string{"-W", "-f=${db:Status-Status}\t${Package}\n"}
	}
	result, err := m.Run(ctx, 20*time.Second, nil, command, args...)
	if err != nil || result.Truncated {
		return nil, localize.Error("error.could_not_read_full_system_package_list")
	}
	var names []string
	for _, line := range strings.Split(result.Stdout, "\n") {
		if sys.Manager == "apt-get" {
			status, name, _ := strings.Cut(line, "\t")
			if status != "installed" {
				continue
			}
			line = name
		}
		if installedPackageName.MatchString(line) {
			names = append(names, line)
		}
	}
	return names, nil
}

func (m *Manager) recordInstalledPackages(ctx context.Context, sys System, before []string) error {
	after, err := m.installedPackageNames(ctx, sys)
	if err != nil {
		return err
	}
	prior := make(map[string]bool, len(before))
	for _, name := range before {
		prior[name] = true
	}
	var added []string
	for _, name := range after {
		if !prior[name] {
			added = append(added, name)
		}
	}
	if len(added) == 0 {
		return nil
	}
	path := filepath.Join(m.layout().DataDir(), "installed-os-packages")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(strings.Join(added, "\n") + "\n")
	return errors.Join(err, file.Close())
}

func (m *Manager) ManagedSystemPackages(ctx context.Context) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(m.layout().DataDir(), "installed-os-packages"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	sys, err := m.Detect()
	if err != nil {
		return nil, err
	}
	recorded := strings.Fields(string(data))
	if sys.Manager == "apt-get" {
		legacy, err := legacyAPTPackages()
		if err != nil {
			return nil, err
		}
		recorded = append(recorded, legacy...)
	}
	if len(recorded) == 0 {
		return nil, nil
	}
	installed, err := m.installedPackageNames(ctx, sys)
	if err != nil {
		return nil, err
	}
	active := make(map[string]bool, len(installed))
	for _, name := range installed {
		active[name] = true
	}
	var names []string
	for _, name := range recorded {
		if !installedPackageName.MatchString(name) {
			return nil, localize.Error("error.install_a_package_name_with_invalid_logs", fmt.Sprintf("%q", name))
		}
		if active[name] {
			names = append(names, name)
			delete(active, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// PurgeSystemPackages 先核对卸载事务，防止连带移除面板之外的软件。
func (m *Manager) PurgeSystemPackages(ctx context.Context, names []string, preview bool) error {
	if len(names) == 0 {
		return nil
	}
	sys, err := m.Detect()
	if err != nil {
		return err
	}
	action := "remove"
	args := []string{"-y", "--setopt=clean_requirements_on_remove=False", "--setopt=obsoletes=False"}
	env := executor.DefaultEnv()
	if sys.Manager == "apt-get" {
		action = "purge"
		args = []string{"-y"}
		env = append(env, "DEBIAN_FRONTEND=noninteractive")
	}
	if err := m.checkPlan(ctx, sys, action, names, names, nil); err != nil || preview {
		return err
	}
	_, err = m.Stream(ctx, 15*time.Minute, env, func(line string) { fmt.Println(line) }, sys.Command, append(append(args, action), names...)...)
	return err
}

// SourceInstallIDs 从本地安装批次记录识别源码和独立二进制安装。
func (m *Manager) SourceInstallIDs() ([]string, error) {
	var ids []string
	for _, app := range applications {
		if _, err := m.sourceRecord(app.id); err == nil {
			ids = append(ids, app.id)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, localize.Wrap("error.read_installation_records", 1, fmt.Sprintf("%s", app.id), err)
		}
	}
	return ids, nil
}

func (m *Manager) PurgeSourceInstall(ctx context.Context, id string) error {
	_, err := m.uninstallSource(ctx, id, func(string) {})
	return err
}
