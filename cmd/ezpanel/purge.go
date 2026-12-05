package main

import "ezpanel/internal/localize"

import (
	"bufio"
	"context"
	"database/sql"
	"debug/buildinfo"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/hardening"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/pkgmgr"
	"golang.org/x/sys/unix"
)

type purgePath struct {
	name string
	tree bool
}

type purgePlan struct {
	docker            purgeDocker
	paths             []purgePath
	units, packages   []string
	sources, retained []string
	dockerProgram     string
	userOwn           bool
}

func purgeHighlight(text, color string) string {
	stdout, err := os.Stdout.Stat()
	if err == nil && stdout.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" {
		return color + text + "\x1b[0m"
	}
	return text
}

func runPanelPurge(install string, preview bool, input *bufio.Reader) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return localize.Error("error.reload_needs_linux")
	}
	if !preview && !terminal() {
		return localize.Error("error.uninstalling_completely_can_only_enter_confirmation_text")
	}
	install = filepath.Clean(install)
	if err := checkPurgePath(install); err != nil {
		return localize.Wrap("error.the_installation_directory_does_not_meet_the", 0, err)
	}
	cfg, err := config.Load(install)
	if err != nil {
		return localize.Wrap("error.read_panel_installation_configuration", 0, err)
	}
	ctx := context.Background()
	const unitPath = "/etc/systemd/system/ezpanel.service"
	unit, err := os.ReadFile(unitPath)
	if err != nil || !slices.Contains(strings.Split(string(unit), "\n"), "WorkingDirectory="+install) ||
		!strings.Contains(string(unit), "ExecStart=/usr/local/bin/ezpanel server ") {
		return localize.Error("error.ezpanel_service_does_not_match_this_installation")
	}

	manager := pkgmgr.New()
	manager.Configure(cfg)
	plan, err := readPurgePlan(ctx, cfg, manager, preview)
	if err != nil {
		return err
	}
	plan.print(install)
	if preview {
		return nil
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	fmt.Print(cliText("cli.purge.target", purgeHighlight(host, "\x1b[1m"), purgeHighlight(install, "\x1b[1m")))
	confirmation := cliText("cli.purge.confirmation")
	fmt.Print(cliText("cli.purge.prompt", purgeHighlight(confirmation, "\x1b[1;31m")))
	text, err := input.ReadString('\n')
	if err != nil || strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r") != confirmation {
		return localize.Error("error.confirms_that_text_does_not_match_completely")
	}
	// 预览和等待确认不占锁，只把实际卸载阶段串行化。
	dir, err := os.Open(install)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return localize.Error("error.another_fully_uninstalled_operation_is_already_running")
		}
		return localize.Wrap("error.could_not_lock_the_panel_installation_directory", 0, err)
	}
	if err := checkPurgeTasks(ctx, cfg); err != nil {
		return err
	}
	wasRunning := isPanelServiceActive()
	if err := purgeCommand(ctx, "systemctl", "stop", panelUnit); err != nil {
		return err
	}

	// 停止后台写入后复核清单，业务在确认期间有变化时须重新确认。
	current, err := readPurgePlan(ctx, cfg, manager, false)
	if err != nil || !reflect.DeepEqual(plan, current) {
		if wasRunning {
			err = errors.Join(err, purgeCommand(ctx, "systemctl", "start", panelUnit))
		}
		return errors.Join(localize.Error("error.change_of_list_after_discontinuation_panel_re"), err)
	}
	if err := plan.apply(ctx, cfg, manager); err != nil {
		return localize.Wrap("error.uninstall_completely_incomplete_panel_stopped_you_can", 0, err)
	}
	if len(plan.retained) != 0 {
		fmt.Println(cliText("cli.purge.completed_partial"))
	} else {
		fmt.Println(cliText("cli.purge.completed"))
	}
	return nil
}

func checkPurgeTasks(ctx context.Context, cfg config.Config) error {
	db, err := openPanelDatabase(cfg, "ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE status = 'running'").Scan(&count); err != nil {
		return localize.Wrap("error.could_not_read_the_panel_task_status", 0, err)
	}
	if count != 0 {
		return localize.Error("error.still_fields_running_wait_until_the_task", fmt.Sprintf("%d", count))
	}
	return nil
}

func (p *purgePlan) print(install string) {
	fmt.Print(cliText("cli.purge.plan_header", purgeHighlight(cliText("cli.purge.plan"), "\x1b[1;31m"), panelUnit, install))
	for _, name := range p.units {
		fmt.Println(cliText("cli.purge.service", name))
	}
	for _, name := range p.sources {
		fmt.Println(cliText("cli.purge.standalone_app", name))
	}
	for _, name := range p.packages {
		fmt.Println(cliText("cli.purge.system_package", name))
	}
	for _, id := range p.docker.containers {
		fmt.Println(cliText("cli.purge.container", id))
	}
	for _, name := range p.docker.volumes {
		fmt.Println(cliText("cli.purge.volume", name))
	}
	for _, name := range p.docker.networks {
		fmt.Println(cliText("cli.purge.network", name))
	}
	for _, image := range p.docker.images {
		fmt.Println(cliText("cli.purge.image", image))
	}
	for _, item := range p.paths {
		fmt.Println(cliText("cli.purge.path", item.name))
	}
	if p.userOwn {
		fmt.Println(cliText("cli.purge.plugin_account"))
	}
	for _, keep := range p.retained {
		fmt.Println(" ", purgeHighlight(cliText("cli.purge.keep"), "\x1b[33m"), keep)
	}
	fmt.Println(purgeHighlight(cliText("cli.purge.irreversible"), "\x1b[1;31m") + cliText("cli.purge.remote_kept"))
}

func readPurgePlan(ctx context.Context, cfg config.Config, manager *pkgmgr.Manager, preview bool) (purgePlan, error) {
	var p purgePlan
	db, err := openPanelDatabase(cfg, "ro")
	if err != nil {
		return p, err
	}
	defer db.Close()
	projects, err := p.readPurgeData(ctx, db, cfg)
	if err != nil {
		return p, err
	}
	p.docker, err = readPurgeDocker(ctx, cfg, projects, preview)
	if err != nil {
		return p, err
	}
	p.retained = append(p.retained, p.docker.foreign...)
	p.sources, err = manager.SourceInstallIDs()
	if err != nil {
		return p, err
	}
	p.packages, err = manager.ManagedSystemPackages(ctx)
	if err != nil {
		return p, err
	}
	if slices.Contains(p.sources, "docker") {
		p.sources = slices.DeleteFunc(p.sources, func(name string) bool { return name == "docker" })
		p.dockerProgram = cfg.Layout().AppDir("docker")
		p.retained = append(p.retained, cliText("cli.purge.retained.docker_standalone", p.dockerProgram))
	}
	if p.docker.binary != "" || p.dockerProgram != "" {
		p.retained = append(p.retained, cliText("cli.purge.retained.docker_engine"))
	}
	p.packages = slices.DeleteFunc(p.packages, func(name string) bool {
		switch name {
		case "runc", "iptables", "nftables", "pigz", "uidmap", "rootlesskit", "fuse-overlayfs", "slirp4netns":
			return true
		}
		return strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "containerd") || strings.HasPrefix(name, "moby-")
	})
	if err := manager.PurgeSystemPackages(ctx, p.packages, true); err != nil {
		return p, localize.Wrap("error.system_package_uninstalled_precheck_failed", 0, err)
	}

	for _, unit := range []string{"ezpanel-firewall.service", "ezpanel-frpc.service", "ezpanel-frps.service"} {
		path := filepath.Join("/etc/systemd/system", unit)
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return p, err
		}
		if unit == "ezpanel-firewall.service" && strings.Contains(string(data), "Description=ezpanel managed firewall") ||
			unit != "ezpanel-firewall.service" && strings.Contains(string(data), cfg.Layout().AppDir("frp")+"/") {
			p.units = append(p.units, unit)
			p.addPath(path, false)
		}
	}
	for _, path := range []string{
		"/etc/logrotate.d/panel-nginx", "/etc/nftables.d/ezpanel.nft",
		"/etc/nftables.d/ezpanel-forward.sh", "/etc/nftables.d/ezpanel-forward.v4", "/etc/nftables.d/ezpanel-forward.v6",
		"/etc/sysctl.d/90-ezpanel-forward.conf", "/etc/fail2ban/jail.d/zz-ezpanel.local",
		"/etc/fail2ban/ezpanel-blacklist.nft", "/etc/systemd/system/fail2ban.service.d/ezpanel-blacklist.conf",
		"/etc/rsyncd.ezpanel.secrets",
	} {
		p.addPath(path, false)
	}
	p.addManagedLinks(cfg)
	p.addOldPanelBinaries()
	pluginUID, _ := os.ReadFile(filepath.Join(cfg.DataDir(), "installed-plugin-uid"))
	if account, err := user.Lookup("panel-plugin"); err == nil {
		uid, uidErr := strconv.ParseUint(account.Uid, 10, 32)
		if recorded := strings.TrimSpace(string(pluginUID)); recorded != "" {
			p.userOwn = account.Uid == recorded && account.HomeDir == "/nonexistent" && panelPluginNoLogin(account.Uid)
		} else {
			// 旧版使用固定的无登录插件账号和专用主组。
			group, groupErr := user.LookupGroup("panel-plugin")
			p.userOwn = uidErr == nil && uid > 0 && uid < 1000 && groupErr == nil && group.Gid == account.Gid &&
				(account.HomeDir == "/home/panel-plugin" || account.HomeDir == "/nonexistent") && panelPluginNoLogin(account.Uid)
		}
		if !p.userOwn {
			p.retained = append(p.retained, cliText("cli.purge.retained.unverified_plugin_account"))
		} else if account.HomeDir == "/home/panel-plugin" {
			if info, err := os.Lstat(account.HomeDir); err == nil && info.IsDir() && uint64(info.Sys().(*syscall.Stat_t).Uid) == uid {
				p.addPath(account.HomeDir, true)
			}
		}
	}
	guards, err := filepath.Glob("/etc/systemd/system/*.service.d/ezpanel-guard.conf")
	if err != nil {
		return p, err
	}
	for _, path := range guards {
		unit := filepath.Base(filepath.Dir(path))
		if unit != "docker.service.d" && unit != "containerd.service.d" {
			p.addPath(path, false)
		}
	}
	if unit, owned, err := manager.ManagedRsyncService(ctx); err != nil {
		return p, err
	} else if owned {
		if unit != "" && !slices.Contains(p.packages, "rsync") && !slices.Contains(p.packages, "rsync-daemon") {
			p.units = append(p.units, unit)
			p.retained = append(p.retained, cliText("cli.purge.retained.rsync_package"))
		}
		p.addPath("/etc/rsyncd.conf", false)
	}
	if !isPurgeFilePresent(filepath.Join(cfg.DataDir(), "installed-os-packages")) {
		p.retained = append(p.retained, cliText("cli.purge.retained.unverified_system_packages"))
	}
	return p, p.validatePaths(cfg)
}

func (p *purgePlan) readPurgeData(ctx context.Context, db *sql.DB, cfg config.Config) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT COALESCE(root, ''), COALESCE(root_created_by_panel, 0), id, COALESCE(log_directory, '') FROM websites ORDER BY id")
	if err != nil {
		return nil, err
	}
	type site struct {
		root, id, log string
		owned         bool
	}
	var sites []site
	for rows.Next() {
		var v site
		if err := rows.Scan(&v.root, &v.owned, &v.id, &v.log); err != nil {
			rows.Close()
			return nil, err
		}
		sites = append(sites, v)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for _, v := range sites {
		if v.root != "" && !pathsafe.Contains(cfg.InstallDir, v.root) {
			owned := v.owned
			for _, other := range sites {
				if !other.owned && other.root != "" && (pathsafe.Contains(other.root, v.root) || pathsafe.Contains(v.root, other.root)) {
					owned = false
				}
			}
			if owned {
				p.addPath(v.root, true)
			} else {
				p.retained = append(p.retained, cliText("cli.purge.retained.unverified_shared_site", v.root))
			}
		}
		log := v.log
		if log == "" {
			log = v.id
		}
		if filepath.IsLocal(log) && filepath.Base(log) == log && log != "." && log != ".services" {
			p.addPath(filepath.Join(pkgmgr.WebsiteLogRoot, log), true)
		}
	}
	projects := map[string]string{}
	rows, err = db.QueryContext(ctx, "SELECT name, source, owned_dir, work_dir FROM docker_compose_projects ORDER BY name")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var name, source, dir string
		var owned bool
		if err := rows.Scan(&name, &source, &owned, &dir); err != nil {
			rows.Close()
			return nil, err
		}
		if source == "managed" {
			projects[name] = dir
		}
		if dir != "" && !pathsafe.Contains(cfg.InstallDir, dir) {
			if source == "managed" && owned {
				p.addPath(dir, true)
			} else {
				p.retained = append(p.retained, cliText("cli.purge.retained.unverified_compose", dir))
			}
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for _, table := range []string{"db_backups", "mongo_backups", "site_backups"} {
		rows, err := db.QueryContext(ctx, "SELECT file_path, COALESCE(file_name, '') FROM "+table+" WHERE COALESCE(file_path, '') != '' ORDER BY id")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var name, filename string
			if err := rows.Scan(&name, &filename); err != nil {
				rows.Close()
				return nil, err
			}
			if !pathsafe.Contains(cfg.InstallDir, name) {
				if filename == filepath.Base(name) && purgeBusinessPath(name) {
					p.addPath(name, false)
				} else if isPurgeFilePresent(name) {
					p.retained = append(p.retained, cliText("cli.purge.retained.unverified_backup", name))
				}
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return projects, nil
}

func (p *purgePlan) addManagedLinks(cfg config.Config) {
	for _, dir := range []string{"/usr/local/bin", "/usr/local/sbin", "/usr/bin"} {
		items, _ := os.ReadDir(dir)
		for _, item := range items {
			file := filepath.Join(dir, item.Name())
			target, err := os.Readlink(file)
			if err == nil {
				if !filepath.IsAbs(target) {
					target = filepath.Join(dir, target)
				}
				if p.dockerProgram != "" && pathsafe.Contains(p.dockerProgram, target) {
					continue
				}
				if pathsafe.Contains(cfg.InstallDir, target) || target == "/usr/local/bin/ezpanel" {
					p.addPath(file, false)
				}
				continue
			}
			if dir == "/usr/local/bin" && strings.HasPrefix(item.Name(), "php") {
				if info, err := item.Info(); err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
					continue
				}
				if data, err := os.ReadFile(file); err == nil && strings.Contains(string(data), "\n# ezpanel-managed-php-cli: ") {
					p.addPath(file, false)
				}
			}
		}
	}
}

func (p *purgePlan) addOldPanelBinaries() {
	paths := []string{"/usr/local/bin/ezpanel.new", "/usr/local/bin/.ezpanel.next"}
	for _, pattern := range []string{"/usr/local/bin/ezpanel.update.*", "/tmp/ezpanel-install.*/previous-program", "/tmp/ezpanel-self-update-*/ezpanel.new"} {
		matches, _ := filepath.Glob(pattern)
		paths = append(paths, matches...)
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if build, err := buildinfo.ReadFile(path); err == nil && build.Path == "ezpanel/cmd/ezpanel" {
			p.addPath(path, false)
		}
	}
}

func panelPluginNoLogin(uid string) bool {
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) == 7 && fields[0] == "panel-plugin" && fields[2] == uid {
			return filepath.Base(fields[6]) == "nologin" || filepath.Base(fields[6]) == "false"
		}
	}
	return false
}

func (p *purgePlan) addPath(name string, tree bool) {
	if info, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
		return
	} else if err == nil && !tree && info.IsDir() {
		p.retained = append(p.retained, cliText("cli.purge.retained.unexpected_directory", name))
		return
	}
	item := purgePath{name: name, tree: tree}
	if !slices.Contains(p.paths, item) {
		p.paths = append(p.paths, item)
	}
}

func checkPurgePath(name string) error {
	if !filepath.IsAbs(name) || filepath.Clean(name) != name || strings.ContainsAny(name, "\x00\r\n\t") {
		return localize.Error("error.path_invalid", fmt.Sprintf("%q", name))
	}
	for _, system := range []string{"/", "/opt", "/www", "/srv", "/home", "/root", "/var", "/var/lib", "/var/log", "/tmp", "/mnt", "/media"} {
		if name == system {
			return localize.Error("error.prohibit_deletion_of_systems_or_shared_directories", name)
		}
	}
	return nil
}

func purgeMounts() ([]string, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	decode := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")
	var mounts []string
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) > 4 {
			mounts = append(mounts, decode.Replace(f[4]))
		}
	}
	return mounts, nil
}

func checkPurgeTree(name string, mounts []string) error {
	if err := checkPurgePath(name); err != nil {
		return err
	}
	if !purgeBusinessPath(name) {
		return localize.Error("error.disable_recursive_delete_system_path", name)
	}
	real, err := filepath.EvalSymlinks(name)
	if err != nil || real != name {
		return localize.Error("error.path_does_not_exist_or_contains_symbolic", name)
	}
	for _, mount := range mounts {
		if pathsafe.Contains(name, mount) {
			return localize.Error("error.directory_contains_mount_points", mount)
		}
	}
	return nil
}

func purgeBusinessPath(name string) bool {
	if !filepath.IsAbs(name) {
		return false
	}
	for _, system := range []string{"/etc", "/usr", "/bin", "/sbin", "/boot", "/dev", "/proc", "/sys", "/run", "/lib", "/lib64", "/root", "/var/lib/dpkg", "/var/lib/rpm", "/var/lib/systemd", "/var/lib/kubelet"} {
		if pathsafe.Contains(system, name) {
			return false
		}
	}
	return true
}

func (p *purgePlan) validatePaths(cfg config.Config) error {
	mounts, err := purgeMounts()
	if err != nil {
		return err
	}
	if err := checkPurgeTree(cfg.InstallDir, mounts); err != nil {
		return err
	}
	if root := p.docker.dataRoot; root != "" &&
		(pathsafe.Contains(root, cfg.InstallDir) || pathsafe.Contains(cfg.InstallDir, root) &&
			(p.dockerProgram == "" || !pathsafe.Contains(p.dockerProgram, root))) {
		return localize.Error("error.docker_data_catalogue_overlapsing_panel_installation_directory", root)
	}
	for _, mount := range p.docker.mounts {
		if pathsafe.Contains(cfg.InstallDir, mount) || pathsafe.Contains(mount, cfg.InstallDir) {
			return localize.Error("error.other_docker_packagings_use_panel_catalogue_please", mount)
		}
	}
	p.paths = slices.DeleteFunc(p.paths, func(item purgePath) bool {
		err := checkPurgePath(item.name)
		if err == nil && item.tree {
			err = checkPurgeTree(item.name, mounts)
		} else if err == nil {
			parent := filepath.Dir(item.name)
			real, resolveErr := filepath.EvalSymlinks(parent)
			if resolveErr != nil || real != parent {
				err = localize.Error("error.parent_directory_contains_a_symbol_link_or")
			}
		}
		for _, root := range []string{"/etc/docker", "/var/lib/docker", "/var/lib/containerd", p.docker.dataRoot, p.dockerProgram} {
			if root != "" && (pathsafe.Contains(item.name, root) || pathsafe.Contains(root, item.name)) {
				err = localize.Error("error.docker_engine_is_in_use")
				break
			}
		}
		for _, mount := range p.docker.mounts {
			if pathsafe.Contains(item.name, mount) || pathsafe.Contains(mount, item.name) {
				err = localize.Error("error.other_docker_packagings_in_use")
				break
			}
		}
		if err != nil {
			p.retained = append(p.retained, fmt.Sprintf("%s (%s)", item.name, cliLocale.RenderError(err)))
		}
		return err != nil
	})
	return nil
}

func (p purgePlan) apply(ctx context.Context, cfg config.Config, manager *pkgmgr.Manager) error {
	if path := filepath.Join(cfg.DataDir(), "hardening"); isPurgeFilePresent(path) {
		protection, err := hardening.New(path)
		if err == nil {
			err = protection.Recover()
		}
		if err != nil {
			return localize.Wrap("error.disable_panel_system_hardening", 0, err)
		}
	}
	for _, unit := range p.units {
		if err := purgeCommand(ctx, "systemctl", "disable", "--now", unit); err != nil {
			return err
		}
	}
	if err := p.docker.remove(ctx); err != nil {
		return err
	}
	for _, source := range p.sources {
		if err := manager.PurgeSourceInstall(ctx, source); err != nil {
			return localize.Wrap("error.uninstall", 1, source, err)
		}
	}
	if nft, err := executor.LookPath("nft"); err == nil {
		output, err := executor.Run(ctx, 10*time.Second, nft, "list", "tables")
		if err != nil {
			return err
		}
		tables := strings.Split(strings.TrimSpace(output.Stdout), "\n")
		for _, name := range []string{"ezpanel", "ezpanel_waf", "ezpanel_fail2ban"} {
			if slices.Contains(tables, "table inet "+name) {
				if err := purgeCommand(ctx, nft, "delete", "table", "inet", name); err != nil {
					return err
				}
			}
		}
	}
	if err := manager.PurgeSystemPackages(ctx, p.packages, false); err != nil {
		return err
	}
	if p.userOwn {
		if err := purgeCommand(ctx, "userdel", "panel-plugin"); err != nil {
			return err
		}
	}
	mounts, err := purgeMounts()
	if err != nil {
		return err
	}
	for _, item := range p.paths {
		if item.tree {
			if !isPurgeFilePresent(item.name) {
				continue
			}
			if err := checkPurgeTree(item.name, mounts); err != nil {
				return err
			}
			err = os.RemoveAll(item.name)
		} else {
			err = os.Remove(item.name)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	// 仅清理空的默认父目录，保留系统或业务中已有的其它内容。
	for _, dir := range []string{"/www/wwwlogs", "/www/wwwroot", "/www/backup", "/www"} {
		if info, err := os.Lstat(dir); err == nil && info.IsDir() {
			_ = os.Remove(dir)
		}
	}
	if err := purgeCommand(ctx, "systemctl", "disable", panelUnit); err != nil {
		return err
	}
	if err := checkPurgeTree(cfg.InstallDir, mounts); err != nil {
		return err
	}
	if err := p.removePanelFiles(cfg); err != nil {
		return err
	}
	for _, name := range []string{"/etc/systemd/system/ezpanel.service", "/usr/local/bin/ezpanel"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return purgeCommand(ctx, "systemctl", "daemon-reload")
}

func (p purgePlan) removePanelFiles(cfg config.Config) error {
	if p.dockerProgram == "" {
		return os.RemoveAll(cfg.InstallDir)
	}
	// 旧版独立 Docker 引擎安装在 apps/docker，保留其二进制和服务所用目录。
	for _, dir := range []string{cfg.InstallDir, cfg.Layout().AppsDir()} {
		items, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, item := range items {
			path := filepath.Join(dir, item.Name())
			if !pathsafe.Contains(path, p.dockerProgram) {
				if err := os.RemoveAll(path); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func isPurgeFilePresent(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}

func purgeCommand(ctx context.Context, name string, args ...string) error {
	if !filepath.IsAbs(name) {
		path, err := executor.LookPath(name)
		if err != nil {
			return err
		}
		name = path
	}
	result, err := executor.Run(ctx, 2*time.Minute, name, args...)
	if err != nil {
		return fmt.Errorf("%s %s：%w %s", filepath.Base(name), strings.Join(args, " "), err, strings.TrimSpace(result.Stderr))
	}
	return nil
}
