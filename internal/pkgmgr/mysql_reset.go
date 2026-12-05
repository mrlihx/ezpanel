package pkgmgr

import (
	"context"
	"errors"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// 用一次性init-file恢复本机root，不依赖旧密码，不开启免认证监听。
func (m *Manager) ResetMySQLRoot(ctx context.Context, password string, verify func(context.Context) error, log func(string)) (err error) {
	if err = m.lock("mysql"); err != nil {
		return err
	}
	defer m.unlock("mysql")
	state, err := m.Status(ctx, "mysql")
	if err != nil {
		return err
	}
	if !state.Installed || !state.Manageable || m.upgradeBusy(ctx, "mysql") {
		return localize.Error("error.mysql_cannot_currently_perform_controlled_recovery_or")
	}
	if UsesDocker("mysql") && state.PkgManager == "Docker" {
		return m.resetDockerMySQLRoot(ctx, state, password, verify, log)
	}
	return localize.Error("error.mysql_cannot_currently_perform_controlled_recovery_or")
}

func (m *Manager) resetDockerMySQLRoot(ctx context.Context, state State, password string, verify func(context.Context) error, log func(string)) (err error) {
	if log == nil {
		log = func(string) {}
	}
	const (
		containerName  = "ezpanel-mysql"
		resetContainer = "ezpanel-mysql-root-reset"
	)
	info, exists, err := m.inspectContainer(ctx, containerName)
	if err != nil {
		return err
	}
	if !exists || info.ImageID == "" {
		return localize.Error("error.mysql_container_not_found_password_could_not")
	}
	dataDir := state.DataDir
	if dataDir == "" {
		dataDir = m.serviceDataDir("mysql")
	}
	dataInfo, err := os.Stat(dataDir)
	if err != nil || !dataInfo.IsDir() {
		return localize.Error("error.could_not_confirm_mysql_data_directory_no")
	}
	file, err := os.CreateTemp(dataDir, ".panel-root-reset-*.sql")
	if err != nil {
		return err
	}
	initPath := file.Name()
	defer os.Remove(initPath)
	escaped := strings.ReplaceAll(password, "'", "''")
	// 容器版 MySQL 同时维护 localhost 和 % 两个 root 账号，兼容 MySQL 5.7 与 8.0。
	sql := "SET SESSION sql_mode = 'NO_BACKSLASH_ESCAPES';\n" +
		"CREATE USER IF NOT EXISTS 'root'@'localhost' IDENTIFIED BY '" + escaped + "';\n" +
		"ALTER USER 'root'@'localhost' IDENTIFIED BY '" + escaped + "';\n" +
		"CREATE USER IF NOT EXISTS 'root'@'%' IDENTIFIED BY '" + escaped + "';\n" +
		"ALTER USER 'root'@'%' IDENTIFIED BY '" + escaped + "';\n" +
		"GRANT ALL PRIVILEGES ON *.* TO 'root'@'localhost' WITH GRANT OPTION;\n" +
		"GRANT ALL PRIVILEGES ON *.* TO 'root'@'%' WITH GRANT OPTION;\n" +
		"FLUSH PRIVILEGES;\n"
	if err = file.Chmod(0600); err == nil {
		if owner, ok := dataInfo.Sys().(*syscall.Stat_t); ok {
			err = file.Chown(int(owner.Uid), int(owner.Gid))
		}
	}
	if err == nil {
		_, err = file.WriteString(sql)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}

	recovery := context.WithoutCancel(ctx)
	localize.Emit(ctx, log, localize.New("task.stopping_mysql_packagings_and_preparing_to_reset"))
	if _, err = m.docker(ctx, 2*time.Minute, "stop", "--time", "60", containerName); err != nil {
		return localize.Error("error.stop_mysql_container_failed_no_password_changed")
	}
	_, _ = m.docker(recovery, 20*time.Second, "rm", "-f", resetContainer)

	containerInitFile := "/var/lib/mysql/" + filepath.Base(initPath)
	localize.Emit(ctx, log, localize.New("task.one_time_root_password_reset_script_is"))
	_, resetErr := m.docker(ctx, 2*time.Minute,
		"run", "-d", "--name", resetContainer, "--network", "none",
		"--mount", "type=bind,src="+dataDir+",dst=/var/lib/mysql",
		info.ImageID,
		"mysqld",
		"--init-file="+containerInitFile,
		"--skip-networking",
		"--mysqlx=OFF",
		"--event-scheduler=OFF",
		"--skip-replica-start",
	)
	if resetErr == nil {
		deadline := time.Now().Add(45 * time.Second)
		readyErr := localize.Error("error.isolated_re_container_is_not_ready_in")
		dockerBin, lookErr := m.LookPath("docker")
		if lookErr != nil {
			dockerBin = "docker"
		}
		pingEnv := append(executor.DefaultEnv(), "MYSQL_PWD="+password)
		for time.Now().Before(deadline) {
			if _, pingErr := m.Run(ctx, 10*time.Second, pingEnv, dockerBin, "exec", "-e", "MYSQL_PWD", resetContainer, "mysqladmin", "--protocol=socket", "-uroot", "ping"); pingErr == nil {
				readyErr = nil
				break
			} else {
				readyErr = pingErr
			}
			select {
			case <-ctx.Done():
				readyErr = ctx.Err()
				deadline = time.Time{}
			case <-time.After(1500 * time.Millisecond):
			}
		}
		resetErr = readyErr
		_, stopErr := m.docker(recovery, time.Minute, "stop", "--time", "30", resetContainer)
		_, rmErr := m.docker(recovery, 20*time.Second, "rm", "-f", resetContainer)
		if resetErr == nil {
			resetErr = errors.Join(stopErr, rmErr)
		}
	} else {
		_, _ = m.docker(recovery, 20*time.Second, "rm", "-f", resetContainer)
	}
	_ = os.Remove(initPath)

	localize.Emit(ctx, log, localize.New("task.restarting_mysql_official_packaging_and_verifying_new"))
	_, startErr := m.docker(recovery, 2*time.Minute, "start", containerName)
	if resetErr != nil {
		return errors.Join(localize.Error("error.the_root_password_reset_failed_and_the"), resetErr, startErr)
	}
	if startErr != nil {
		return errors.Join(localize.Error("error.the_root_password_has_been_reset_but"), startErr)
	}
	var verifyErr error
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if err := verify(ctx); err == nil {
			verifyErr = nil
			break
		} else {
			verifyErr = err
		}
		select {
		case <-ctx.Done():
			verifyErr = ctx.Err()
			deadline = time.Time{}
		case <-time.After(1500 * time.Millisecond):
		}
	}
	if verifyErr != nil {
		return errors.Join(localize.Error("error.mysql_packagings_are_active_but_new_password"), verifyErr)
	}
	if state.InitialPasswordPath != "" {
		_ = os.WriteFile(state.InitialPasswordPath, []byte(password), 0600)
	}
	localize.Emit(ctx, log, localize.New("task.mysql_container_root_password_restored_temporary_files"))
	return nil
}
