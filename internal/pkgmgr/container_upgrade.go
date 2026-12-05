package pkgmgr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
)

func newerContainerRelease(id, a, b string) bool {
	if containerBranch(id, a) == "" || containerBranch(id, a) != containerBranch(id, b) {
		return false
	}
	if id == "java" {
		normalize := strings.NewReplacer("u", ".", "+", ".", "-b", ".")
		a, b = normalize.Replace(a), normalize.Replace(b)
	}
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(left), len(right)) {
		var x, y int
		if i < len(left) {
			x, _ = strconv.Atoi(left[i])
		}
		if i < len(right) {
			y, _ = strconv.Atoi(right[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func (m *Manager) upgradeContainerInstance(ctx context.Context, id, instance string, release Release, old containerInfo, log func(string)) (failure error) {
	if id != "openresty" && !IsDatabaseContainer(id) {
		return ErrUnsupported
	}
	if log == nil {
		log = func(string) {}
	}
	current := old.Config.Labels["ezpanel.version"]
	if id == "openresty" && current == "alpine" {
		result, err := m.docker(ctx, 30*time.Second, "run", "--rm", "--pull=never", "--network", "none", old.ImageID, "openresty", "-v")
		if err != nil {
			return err
		}
		current = versionPattern.FindString(result.Stdout + result.Stderr)
	}
	if !newerContainerRelease(id, release.Version, current) {
		return localize.Error("error.please_select_a_higher_patch_version_of")
	}
	if old.State.Status == "restarting" {
		return localize.Error("error.applications_are_being_restarted_repeatedly_please_fix")
	}
	// 补丁升级沿用当前端口，待生效的端口由显式启动或重启应用。
	port := old.databasePort(id)
	if IsDatabaseContainer(id) && port == "" {
		return localize.Error("error.could_not_confirm_the_database_instance_s")
	}
	platform := releasePlatform(release)
	image, err := m.pullContainer(ctx, release.URL, platform, log)
	if err != nil {
		return err
	}
	binary, versionArg := id, "--version"
	switch id {
	case "openresty":
		versionArg = "-v"
	case "mysql":
		binary = "mysqld"
	case "postgresql":
		binary = "postgres"
	case "mongodb":
		binary = "mongod"
	case "redis":
		binary = "redis-server"
	case "memcached":
		versionArg = "-h"
	}
	checkVersion, err := m.docker(ctx, 45*time.Second, "run", "--rm", "--pull=never", "--platform", platform,
		"--network", "none", "--entrypoint", binary, image, versionArg)
	if err != nil {
		return err
	}
	if version := versionPattern.FindString(checkVersion.Stdout + checkVersion.Stderr); version != release.Version {
		return localize.Error("error.image_program_version_as_with_the_chosen", fmt.Sprintf("%q", version), fmt.Sprintf("%s", release.Version))
	}
	name := "ezpanel-" + id
	var args []string
	if instance == "default" {
		args, err = m.serviceContainerArgs(id, port)
		if err != nil {
			return err
		}
	} else {
		name += "-" + instance
		var err error
		args, err = m.databaseExtraBindings(id, instance, old.Config.Labels["ezpanel.instance-name"], port)
		if err != nil {
			return err
		}
	}
	previous, candidate := name+"-previous", name+"-candidate"
	command := m.serviceCommand(id)
	if IsDatabaseContainer(id) {
		if err := m.prepareDatabaseConfig(id, instance); err != nil {
			return err
		}
		args = append(args, m.databaseConfigMount(id, instance)...)
		command = m.databaseConfigCommand(id, instance)
	}

	dataDir, dataMount := "", map[string]string{"mysql": "/var/lib/mysql", "postgresql": "/var/lib/postgresql/data", "mongodb": "/data/db", "redis": "/data"}[id]
	if dataMount != "" {
		dataDir = filepath.Join(m.databaseInstanceRoot(id, instance), "data")
		same := false
		for _, mount := range old.Mounts {
			if mount.Destination == dataMount && mount.Source == dataDir {
				same = true
				break
			}
		}
		if !same {
			return localize.Error("error.a_directory_of_managed_data_that_could")
		}
	}
	if id == "openresty" {
		check := append([]string{"run", "--rm", "--pull=never", "--platform", platform}, args...)
		if _, err := m.docker(ctx, time.Minute, append(check, image, "openresty", "-t", "-c", m.layout().OpenRestyConfig())...); err != nil {
			return localize.Wrap("error.new_version_openresty_configuration_check_failed", 0, err)
		}
		localize.Emit(ctx, log, localize.New("task.a_new_version_of_openretty_has_been"))
	}

	if _, exists, err := m.inspectContainer(ctx, previous); err != nil {
		return err
	} else if exists {
		localize.Emit(ctx, log, localize.New("task.cleans_up_old_containers_that_were_last"))
		if _, err = m.docker(ctx, 30*time.Second, "rm", "-v", previous); err != nil {
			return err
		}
	}
	if _, exists, err := m.inspectContainer(ctx, candidate); err != nil {
		return err
	} else if exists {
		return localize.Error("error.the_last_upgraded_container_is_still_open")
	}

	recovery := context.WithoutCancel(ctx)
	stopped, renamed, created, dataSwapped, public := false, false, false, false, false
	var backup string
	defer func() {
		if failure == nil {
			return
		}
		if public && dataDir != "" {
			failure = localize.Wrap("error.the_new_version_has_been_tried_to", 1, fmt.Sprintf("%s", backup), failure)
			return
		}
		if created {
			if _, err := m.docker(recovery, 30*time.Second, "rm", "-fv", name); err != nil {
				failure = errors.Join(failure, err)
				return
			}
		}
		if dataSwapped {
			if err := os.Rename(dataDir, filepath.Join(filepath.Dir(backup), "failed-data")); err != nil {
				failure = errors.Join(failure, err)
				return
			}
			if err := os.Rename(backup, dataDir); err != nil {
				failure = errors.Join(failure, err)
				return
			}
		}
		if renamed {
			if _, err := m.docker(recovery, 20*time.Second, "rename", old.ID, name); err != nil {
				failure = errors.Join(failure, err)
				return
			}
		}
		if stopped {
			_, err := m.docker(recovery, time.Minute, "start", old.ID)
			failure = errors.Join(failure, err)
		}
	}()
	if old.State.Running {
		if id == "redis" {
			result, err := m.docker(ctx, 10*time.Second, "exec", old.ID, "sh", "-c",
				`REDISCLI_AUTH="$(cat /run/ezpanel-password)" exec redis-cli --raw CONFIG GET appendonly save`)
			if err != nil {
				return err
			}
			lines := strings.Split(result.Stdout, "\n")
			persistent := false
			for i := 0; i+1 < len(lines); i += 2 {
				if lines[i] == "appendonly" && lines[i+1] == "yes" || lines[i] == "save" && strings.TrimSpace(lines[i+1]) != "" {
					persistent = true
					break
				}
			}
			if !persistent {
				return localize.Error("error.could_not_confirm_that_redis_is_enabled")
			}
		}
		localize.Emit(ctx, log, localize.New("task.enter_the_switch_window_and_stop_the"))
		stop := []string{"stop", "--time", "90"}
		if id == "openresty" {
			stop = append(stop, "--signal", "SIGQUIT")
		}
		if _, err := m.docker(ctx, 2*time.Minute, append(stop, old.ID)...); err != nil {
			return err
		}
		stopped = true
	}
	if dataDir != "" {
		info, _, err := m.inspectContainer(ctx, name)
		if err != nil {
			return err
		}
		if info.State.Running || (old.State.Running && info.State.ExitCode != 0) {
			return localize.Error("error.the_old_database_did_not_exit_properly")
		}
		backupDir, err := os.MkdirTemp(filepath.Dir(dataDir), "."+filepath.Base(dataDir)+"-upgrade-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(filepath.Join(backupDir, "staged"))
		stage := filepath.Join(backupDir, "staged")
		backup = filepath.Join(backupDir, "original")
		// 只允许隔离容器写入副本，旧版数据直到切换完成都保持原样。
		localize.Emit(ctx, log, localize.New("task.creating_a_copy_of_isolated_data"))
		cp, err := m.LookPath("cp")
		if err != nil {
			return err
		}
		if _, err = m.Stream(ctx, 30*time.Minute, nil, log, cp, "-a", "--reflink=auto", dataDir, stage); err != nil {
			return err
		}
		if path := m.databaseConfigPath(id, instance); path != "" {
			if _, err := os.Stat(path); err == nil {
				if _, err = m.Run(ctx, 10*time.Second, nil, cp, "-p", path, filepath.Join(backupDir, filepath.Base(path))); err != nil {
					return err
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		private := []string{"--network", "none"}
		mysqlSocketDir := filepath.Dir(m.MySQLSocket())
		for i := 0; i < len(args); i += 2 {
			key, value := args[i], args[i+1]
			if key == "-p" {
				continue
			}
			if key == "--mount" {
				value = strings.Replace(value, "src="+dataDir+",dst="+dataMount, "src="+stage+",dst="+dataMount, 1)
				if id == "mysql" && instance == "default" && strings.Contains(value, ",dst="+mysqlSocketDir) {
					isolatedRun := filepath.Join(backupDir, "run")
					if err = os.Mkdir(isolatedRun, 0700); err != nil {
						return err
					}
					defer os.RemoveAll(isolatedRun)
					if err = os.Chmod(isolatedRun, 0777); err != nil {
						return err
					}
					value = "type=bind,src=" + isolatedRun + ",dst=" + mysqlSocketDir
				}
			}
			private = append(private, key, value)
		}
		if err := m.createServiceContainer(ctx, []string{"run", "-d"}, candidate, release.Version, platform, private, image, command); err != nil {
			_, _ = m.docker(recovery, 30*time.Second, "rm", "-fv", candidate)
			return err
		}
		ready := m.waitDatabaseAfterConfig(ctx, id, instance, candidate)
		_, halt := m.docker(recovery, 2*time.Minute, "stop", "--time", "90", candidate)
		stagedInfo, _, inspectErr := m.inspectContainer(recovery, candidate)
		_, remove := m.docker(recovery, 30*time.Second, "rm", "-fv", candidate)
		if err := errors.Join(ready, halt, inspectErr, remove); err != nil {
			return err
		}
		if stagedInfo.State.ExitCode != 0 {
			return localize.Error("error.dissociate_database_not_exited_properly_cancel_the")
		}
		if err = os.Rename(dataDir, backup); err != nil {
			return err
		}
		if err = os.Rename(stage, dataDir); err != nil {
			if restore := os.Rename(backup, dataDir); restore != nil {
				stopped = false
				return errors.Join(err, restore)
			}
			return err
		}
		dataSwapped = true
		localize.Emit(ctx, log, localize.New("task.the_new_version_of_the_database_has", backup))
	}
	if _, err = m.docker(ctx, 20*time.Second, "rename", old.ID, previous); err != nil {
		return err
	}
	renamed = true
	if err = m.createServiceContainer(ctx, []string{"create"}, name, release.Version, platform, args, image, command); err != nil {
		return err
	}
	created = true
	if old.State.Running {
		public = true
		if _, err = m.docker(ctx, time.Minute, "start", name); err != nil {
			return err
		}
		if IsDatabaseContainer(id) {
			if err = m.waitDatabaseAfterConfig(ctx, id, instance, name); err != nil {
				return err
			}
		} else {
			if _, err = m.docker(ctx, 30*time.Second, "exec", name, "openresty", "-t", "-c", m.layout().OpenRestyConfig()); err != nil {
				return err
			}
		}
	}
	localize.Emit(ctx, log, localize.New("task.the_new_version_has_been_taken_over"))
	return nil
}
