package website

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

var wsgiEntry = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*:[A-Za-z_][A-Za-z0-9_]*$`)
var tomcatContextPath = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)*$`)

const (
	goBinaryCommand  = `exec "$PROJECT_FILE"`
	goSourceCommand  = `GO111MODULE="${GO111MODULE:-auto}" exec go run "${PROJECT_FILE%/*}"`
	javaJarCommand   = `exec java -jar "$PROJECT_FILE"`
	dotnetDllCommand = `exec dotnet "$PROJECT_FILE"`
	bunFileCommand   = `exec bun run "$PROJECT_FILE"`
	tomcatCommand    = `cp -- "$PROJECT_FILE" "/usr/local/tomcat/webapps/$EZPANEL_TOMCAT_WAR" && exec catalina.sh run`
)

func (in *input) validateRuntime(old store.Website) error {
	in.RuntimeEntry = strings.TrimSpace(in.RuntimeEntry)
	in.RuntimeCommand = strings.TrimSpace(in.RuntimeCommand)
	in.RuntimeLaunch = strings.TrimSpace(in.RuntimeLaunch)
	if (in.ProjectType != "go" && in.ProjectType != "nodejs" && in.ProjectType != "java" && in.ProjectType != "dotnet" && in.ProjectType != "bun") ||
		(in.ProjectType == "java" && in.RuntimeLaunch != "file" && in.RuntimeLaunch != "tomcat") {
		in.RuntimeFile = ""
	} else if in.RuntimeFile != "" {
		in.RuntimeFile = strings.TrimPrefix(in.RuntimeFile, "./")
		var validName bool
		if in.ProjectType == "java" {
			validName = validJavaArtifactPath(in.RuntimeFile)
		} else {
			validName = executableChars.MatchString(in.RuntimeFile)
		}
		if !validName || !filepath.IsLocal(in.RuntimeFile) ||
			filepath.Clean(in.RuntimeFile) != in.RuntimeFile || in.RuntimeFile == "." {
			return localize.Error("error.the_project_execution_document_must_be_the")
		}
		if in.ProjectType == "go" {
			switch in.RuntimeCommand {
			case "", goBinaryCommand, goSourceCommand:
				in.RuntimeCommand = goBinaryCommand
				// 按包运行，编译入口文件所在目录的其他源码。
				if filepath.Ext(in.RuntimeFile) == ".go" {
					in.RuntimeCommand = goSourceCommand
				}
			}
		}
		if in.ProjectType == "dotnet" {
			if in.RuntimeCommand == "" || in.RuntimeCommand == dotnetDllCommand {
				in.RuntimeCommand = dotnetDllCommand
			}
		}
		if in.ProjectType == "bun" {
			if in.RuntimeCommand == "" || in.RuntimeCommand == bunFileCommand {
				in.RuntimeCommand = bunFileCommand
			}
		}
	}
	if old.RuntimeCommand == "" && in.RuntimeCommand == "" && in.RuntimeLaunch == "" && in.RuntimeEntry == "" && in.RuntimePort == 0 {
		return nil
	}
	if in.ProjectType == "nodejs" {
		if err := in.nodeLaunch(old); err != nil {
			return err
		}
		in.RuntimeEntry = ""
	} else if in.ProjectType == "java" {
		if in.RuntimeLaunch != "tomcat" {
			in.RuntimeEntry = ""
		}
		switch in.RuntimeLaunch {
		case "file":
			if in.RuntimeFile == "" && old.RuntimeCommand == "" && in.RuntimeCommand == "" {
				return nil
			}
			if !strings.EqualFold(filepath.Ext(in.RuntimeFile), ".jar") {
				return localize.Error("error.please_select_the_jar_file_in_the")
			}
			in.RuntimeCommand = javaJarCommand
		case "tomcat":
			if in.RuntimeEntry == "" {
				in.RuntimeEntry = "/"
			}
			if len(in.RuntimeEntry) > 128 || in.RuntimeEntry == "/ROOT" ||
				(in.RuntimeEntry != "/" && !tomcatContextPath.MatchString(in.RuntimeEntry)) {
				return localize.Error("error.tomcat_access_path_should_be_or_a")
			}
			if in.RuntimePort == 0 {
				in.RuntimePort = 8080
			}
			if in.RuntimeFile == "" && old.RuntimeCommand == "" {
				in.RuntimeCommand = ""
				return nil
			}
			if !strings.EqualFold(filepath.Ext(in.RuntimeFile), ".war") {
				return localize.Error("error.please_select_the_war_file_in_the")
			}
			in.RuntimeCommand = tomcatCommand
		case "", "command":
			in.RuntimeLaunch = "command"
		default:
			return localize.Error("error.java_startup_method_invalid")
		}
	} else if in.ProjectType != "python" {
		in.RuntimeLaunch, in.RuntimeEntry = "", ""
	} else {
		if in.RuntimeLaunch == "" && !(old.RuntimeLaunch == "" && old.RuntimePort > 0) {
			in.RuntimeLaunch = old.RuntimeLaunch
			if in.RuntimeLaunch == "" {
				in.RuntimeLaunch = "command"
			}
		}
		switch in.RuntimeLaunch {
		case "command":
			// 自定义命令可指定端口，留空时继续自动探测。
		case "":
			// 旧项目在保存运行设置前继续使用已配置的端口。
		case "uwsgi", "gunicorn":
			if len(in.RuntimeEntry) > 255 || !wsgiEntry.MatchString(in.RuntimeEntry) {
				return localize.Error("error.select_a_valid_python_entry_file_and")
			}
			if in.RuntimeWorkers < 0 || in.RuntimeWorkers > 128 || in.RuntimeThreads < 0 || in.RuntimeThreads > 128 || in.RuntimeTimeout < 0 || in.RuntimeTimeout > 3600 {
				return localize.Error("error.processes_lines_or_timeout_settings_beyond_range")
			}
			in.RuntimeCommand = wsgiCommand(in.RuntimeLaunch, in.RuntimeEntry, in.RuntimePort, in.RuntimeWorkers, in.RuntimeThreads, in.RuntimeTimeout, old.RuntimeRequirements)
		default:
			return localize.Error("error.python_startup_is_invalid")
		}
	}
	if in.RuntimeLaunch != "uwsgi" && in.RuntimeLaunch != "gunicorn" && in.RuntimeLaunch != "tomcat" {
		in.RuntimeEntry = ""
	}
	autoPort := in.ProjectType == "python" && in.RuntimeLaunch == "command" && in.RuntimePort == 0
	if !autoPort && (in.RuntimePort < 1 || in.RuntimePort > 65535) {
		return localize.Error("error.project_port_needs_to_be_1_to")
	}
	if in.RuntimeCommand == "" || len(in.RuntimeCommand) > 8192 || strings.ContainsRune(in.RuntimeCommand, 0) {
		return localize.Error("error.please_fill_in_a_valid_start_up")
	}
	return nil
}

type pythonWSGIConfig struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func wsgiConfig(mode, entry string, port, workers, threads, timeout int) pythonWSGIConfig {
	workers, threads = max(1, workers), max(1, threads)
	if mode == "uwsgi" {
		return pythonWSGIConfig{Path: "/tmp/uwsgi.ini", Content: fmt.Sprintf(`[uwsgi]
module = %s
http-socket = 0.0.0.0:%d
master = true
die-on-term = true
need-app = true
processes = %d
threads = %d
harakiri = %d
`, entry, port, workers, threads, timeout)}
	}
	if timeout == 0 {
		timeout = 30
	}
	return pythonWSGIConfig{Path: "/tmp/gunicorn.conf.py", Content: fmt.Sprintf(`wsgi_app = %q
bind = "0.0.0.0:%d"
workers = %d
threads = %d
timeout = %d
`, entry, port, workers, threads, timeout)}
}

func wsgiCommand(mode, entry string, port, workers, threads, timeout int, requirements string) string {
	file := "'./" + strings.ReplaceAll(pythonRequirementsFile(requirements), "'", "'\\''") + "'"
	// 每个依赖文件首次启动时导入，切换文件后重新安装。
	dependencies := "requirements=" + file + `; if [ -f "$requirements" ] && [ "$(cat "$VIRTUAL_ENV/.requirements" 2>/dev/null)" != "$requirements" ]; then python -m pip install -r "$requirements" && printf '%s\n' "$requirements" > "$VIRTUAL_ENV/.requirements" || exit; fi; `
	config := wsgiConfig(mode, entry, port, workers, threads, timeout)
	write := "cat > " + config.Path + " <<'EZPANEL_WSGI' || exit\n" + config.Content + "EZPANEL_WSGI\n"
	if mode == "uwsgi" {
		return dependencies + write + "python -m pip install --only-binary=:all: pyuwsgi==2.0.30.post1 && exec pyuwsgi --ini " + config.Path
	}
	return dependencies + write + "python -m pip install gunicorn && exec gunicorn --config " + config.Path + " '" + entry + "'"
}

func projectRuntimeCommand(row store.Website) string {
	if row.RuntimeLaunch == "uwsgi" || row.RuntimeLaunch == "gunicorn" {
		return wsgiCommand(row.RuntimeLaunch, row.RuntimeEntry, row.RuntimePort, row.RuntimeWorkers, row.RuntimeThreads, row.RuntimeTimeout, row.RuntimeRequirements)
	}
	return row.RuntimeCommand
}

func (m *Module) runtimeLogs(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	if row.RuntimeVersion == "" {
		response.FailEvent(c, response.Invalid, "api.the_site_has_no_runtime")
		return
	}
	text, running, failed, err := m.packages.ProjectLogs(c.Request.Context(), row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"content": text, "running": running, "failedAttempt": failed})
}

func (m *Module) runtimeEnv(row store.Website) string {
	if row.RuntimeEnv == "" {
		return ""
	}
	value, _ := store.Decrypt(m.cfg.AESKey, row.RuntimeEnv)
	return value
}

func (m *Module) runtimeChanged(row, old store.Website) bool {
	return row.Root != old.Root || row.RuntimeEnvironment != old.RuntimeEnvironment ||
		row.RuntimeLaunch != old.RuntimeLaunch || row.RuntimeEntry != old.RuntimeEntry ||
		row.RuntimePort != old.RuntimePort || row.RuntimeHostPort != old.RuntimeHostPort || row.RuntimeExposePort != old.RuntimeExposePort || row.RuntimeCommand != old.RuntimeCommand ||
		row.RuntimeFile != old.RuntimeFile || row.RuntimeRegistry != old.RuntimeRegistry || m.runtimeEnv(row) != m.runtimeEnv(old)
}

func mappedProjectPort(row store.Website) int {
	target, ok := strings.CutPrefix(row.ProxyTarget, "http://127.0.0.1:")
	if !ok {
		return 0
	}
	port, _ := strconv.Atoi(target)
	return port
}

func projectPortNeedsRemap(row store.Website) bool {
	return row.RuntimePort > 0 && row.RuntimeHostPort > 0 && row.ProxyTarget != "" && mappedProjectPort(row) != row.RuntimeHostPort
}

func projectFirewallPort(row store.Website) int {
	if !row.RuntimeExposePort || !row.Enabled {
		return 0
	}
	if row.ProxyTarget != "" {
		return mappedProjectPort(row)
	}
	return row.RuntimeHostPort
}

func (m *Module) configuredProjectRuntime(row store.Website) (pkgmgr.RuntimeEnvironment, error) {
	if row.RuntimeLaunch == "tomcat" {
		return m.packages.TomcatProjectRuntime(row.RuntimeEnvironment)
	}
	return m.packages.RuntimeEnvironment(row.ProjectType, row.RuntimeEnvironment)
}

func (m *Module) prepareProjectImage(ctx context.Context, row *store.Website, log func(string)) error {
	if row.RuntimeLaunch != "tomcat" || row.RuntimeCommand == "" {
		return nil
	}
	if row.ProxyTarget != "" && !row.RuntimePending {
		needsProbe, err := m.packages.ProjectNeedsTomcatProbe(ctx, row.ID)
		if err != nil {
			return err
		}
		if !needsProbe {
			return nil
		}
		// 已部署的旧容器在下次启动或重启时走原有的安全替换流程。
		row.RuntimePending = true
	}
	runtime, err := m.packages.TomcatProjectRuntime(row.RuntimeEnvironment)
	if err != nil {
		return err
	}
	_, err = m.packages.PrepareProjectTomcat(ctx, runtime, log)
	return err
}

func (m *Module) saveProjectState(row *store.Website) error {
	// 启停期间允许独立保存备注，只更新项目状态相关字段。
	return m.db.Model(row).Select("enabled", "proxy_target", "runtime_version", "runtime_command", "runtime_pending", "updated_at").Updates(row).Error
}

func (m *Module) tomcatRuntimes(c *gin.Context) {
	items, err := m.packages.RuntimeEnvironments("tomcat")
	if err != nil {
		failure(c, err)
		return
	}
	type option struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	presets := pkgmgr.TomcatRuntimePresets()
	available := make([]option, 0, len(presets))
	installed := make([]option, 0, len(items))
	for _, item := range presets {
		available = append(available, option{item.ID, item.Version})
	}
	for _, item := range items {
		installed = append(installed, option{item.ID, item.Version})
	}
	response.OK(c, gin.H{"installed": installed, "presets": available})
}

// 修改启动配置时先保留旧容器，等新路由和记录发布后再删除。
func (m *Module) changeProject(ctx context.Context, row *store.Website, old store.Website, remove bool, commit func() error) error {
	if row.RuntimeEnvironment == "" {
		return m.change(ctx, *row, remove, nil, nil, commit)
	}

	env := m.runtimeEnv(*row)
	if row.RuntimeEnv != "" && env == "" {
		return localize.Error("error.unable_to_read_project_environment_variable")
	}
	existing := old.ProxyTarget != ""
	if row.ProjectType == "python" && row.Enabled && !remove {
		row.RuntimeCommand = projectRuntimeCommand(*row)
	}
	changed := row.RuntimePending || m.runtimeChanged(*row, old) || projectPortNeedsRemap(old)
	if !remove && !row.Enabled && !old.Enabled && row.RuntimePort > 0 && row.RuntimeHostPort > 0 {
		if err := pkgmgr.CheckProjectPort(row.RuntimeHostPort); err != nil {
			return err
		}
	}
	if row.ProjectType == "python" && row.Enabled && !remove && existing && !old.Enabled {
		mounted, err := m.packages.ProjectUsesPythonEnvironment(ctx, row.ID)
		if err != nil {
			return err
		}
		changed = changed || !mounted
	}
	var runtime pkgmgr.RuntimeEnvironment
	runtimeType := row.ProjectType
	if row.RuntimeLaunch == "tomcat" {
		runtimeType = "tomcat"
	}
	if !remove && (row.RuntimeEnvironment != old.RuntimeEnvironment || (row.Enabled && (!existing || changed))) {
		release, err := m.tasks.Acquire("software-install:" + runtimeType)
		if err != nil {
			return err
		}
		defer release()
		runtime, err = m.configuredProjectRuntime(*row)
		if err != nil {
			return err
		}
		row.RuntimeVersion = runtime.Version
	}
	if !remove && row.RuntimeLaunch == "uwsgi" {
		parts := strings.SplitN(row.RuntimeVersion, ".", 3)
		if len(parts) < 2 || parts[0] != "3" {
			return localize.Error("error.uwsgi_for_python_3_8_to_3")
		}
		minor, _ := strconv.Atoi(parts[1])
		if minor < 8 || minor > 14 {
			return localize.Error("error.uwsgi_for_python_3_8_to_3")
		}
	}
	replacing := existing && changed && row.Enabled && !remove
	created, started, stopped := false, false, false
	recovery := context.WithoutCancel(ctx)
	rollback := func() {
		if created {
			_, _ = m.packages.ProjectAction(recovery, row.ID, "remove")
		}
		if replacing {
			_ = m.packages.RenameProject(recovery, row.ID+"-previous", row.ID)
		}
		if started {
			_, _ = m.packages.ProjectAction(recovery, row.ID, "stop")
		}
		if stopped && old.Enabled {
			_, _ = m.packages.ProjectAction(recovery, row.ID, "start")
		}
	}
	if replacing {
		if err := m.packages.RenameProject(ctx, row.ID, row.ID+"-previous"); err != nil {
			return err
		}
		// 端口不变时先让原容器释放绑定，失败后恢复原容器。
		if old.Enabled && row.RuntimeHostPort > 0 && mappedProjectPort(old) == row.RuntimeHostPort {
			if _, err := m.packages.ProjectAction(ctx, row.ID+"-previous", "stop"); err != nil {
				rollback()
				return err
			}
			stopped = true
		}
	}
	switch {
	case row.Enabled && !remove && (!existing || replacing):
		if row.RuntimeFile != "" {
			env += "\nPROJECT_FILE=./" + row.RuntimeFile
		}
		if row.RuntimeLaunch == "tomcat" {
			// Tomcat 按 WAR 文件名映射访问路径，ROOT 对应 /，# 对应路径分隔符。
			war := "ROOT"
			if row.RuntimeEntry != "/" {
				war = strings.ReplaceAll(strings.TrimPrefix(row.RuntimeEntry, "/"), "/", "#")
			}
			env += "\nEZPANEL_TOMCAT_WAR=" + war + ".war"
		}
		target, err := m.packages.StartProject(ctx, row.ID, runtimeType, runtime, row.Root, row.RuntimeCommand, env, row.RuntimeRegistry, row.RuntimePort, row.RuntimeHostPort, row.RuntimeExposePort)
		if err != nil {
			rollback()
			return err
		}
		row.ProxyTarget, created = target, true
	case row.Enabled && existing && !old.Enabled && !remove:
		target, err := m.packages.ResumeProject(ctx, row.ID, "start", row.RuntimePort, mappedProjectPort(old))
		if err != nil {
			return err
		}
		row.ProxyTarget, started = target, true
	case existing && (remove || !row.Enabled) && old.Enabled:
		if _, err := m.packages.ProjectAction(ctx, row.ID, "stop"); err != nil {
			return err
		}
		stopped = true
	}
	// 禁用时修改了运行配置，新配置在再次启用时启动。
	discard := existing && changed && !row.Enabled
	if discard {
		row.ProxyTarget = ""
	}
	if created || started || discard {
		row.RuntimePending = false
	}
	oldFirewallPort, firewallPort := projectFirewallPort(old), 0
	if !remove {
		firewallPort = projectFirewallPort(*row)
	}
	if firewallPort != 0 || oldFirewallPort != 0 {
		if err := m.firewall.SyncProjectPort(ctx, row.ID, firewallPort); err != nil {
			rollback()
			return err
		}
	}
	if err := m.change(ctx, *row, remove, nil, nil, commit); err != nil {
		rollback()
		if firewallPort != oldFirewallPort {
			err = errors.Join(err, m.firewall.SyncProjectPort(recovery, row.ID, oldFirewallPort))
		}
		return err
	}
	if replacing {
		_, _ = m.packages.ProjectAction(recovery, row.ID+"-previous", "remove")
	} else if remove || discard {
		_, _ = m.packages.ProjectAction(recovery, row.ID, "remove")
	}
	if created || remove {
		_, _ = m.packages.ProjectAction(recovery, row.ID+"-failed", "remove")
	}
	if remove && row.ProjectType == "python" {
		_ = m.packages.RemovePythonProjectEnvironment(row.ID)
	}
	return nil
}

func (m *Module) restartProject(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	auditSite(c, "", localize.New("audit.website.project_type", row.ProjectType), localize.New("audit.website.runtime", row.RuntimeVersion))
	if row.RuntimeLaunch == "tomcat" && row.Enabled && row.ProxyTarget != "" {
		m.submitTomcatAction(c, row, task.TomcatRestart)
		return
	}
	release, err := m.tasks.Acquire("website:" + row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	if err := m.RestartProject(c.Request.Context(), row.ID, nil); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, nil)
}

// RestartProject 由服务面板和计划任务共用，调用方持有项目任务锁。
func (m *Module) RestartProject(ctx context.Context, id string, log func(string)) error {
	var row store.Website
	if err := m.db.WithContext(ctx).First(&row, "id = ?", id).Error; err != nil {
		return err
	}
	if row.RuntimeVersion == "" || !row.Enabled || row.ProxyTarget == "" {
		return localize.Error("error.enable_items_first")
	}
	row.RuntimePending = row.RuntimePending || projectPortNeedsRemap(row)
	if err := m.prepareProjectImage(ctx, &row, log); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if row.ProjectType == "python" {
		mounted, err := m.packages.ProjectUsesPythonEnvironment(ctx, row.ID)
		if err != nil {
			return err
		}
		row.RuntimePending = row.RuntimePending || !mounted || row.RuntimeCommand != projectRuntimeCommand(row)
	}
	if row.RuntimePending {
		return m.changeProject(ctx, &row, row, false, func() error { return m.saveProjectState(&row) })
	}
	target, err := m.packages.ResumeProject(ctx, row.ID, "restart", row.RuntimePort, mappedProjectPort(row))
	if err != nil || target != row.ProxyTarget {
		row.Enabled = err == nil
		if err == nil {
			row.ProxyTarget = target
		}
		changeErr := m.change(context.WithoutCancel(ctx), row, false, nil, nil, func() error { return m.saveProjectState(&row) })
		if changeErr != nil && err == nil {
			_, _ = m.packages.ProjectAction(context.WithoutCancel(ctx), row.ID, "stop")
		}
		err = errors.Join(err, changeErr)
	}
	return err
}

func (m *Module) submitTomcatAction(c *gin.Context, row store.Website, action string) {
	id, err := m.tasks.Submit(task.Meta{
		Module: "website", Action: action, Target: row.Name, ResourceID: row.ID,
		LockKey: "website:" + row.ID, Username: auth.Current(c).User.Username, IP: m.auth.ClientIP(c),
	}, func(ctx context.Context, log *task.Log) (any, error) {
		log.Event(localize.New("task.deploying_project", row.RuntimeVersion))
		var err error
		if action == task.TomcatRestart {
			err = m.RestartProject(ctx, row.ID, log.Line)
		} else {
			_, err = m.SetSiteEnabled(ctx, row.ID, true, log.Line)
		}
		if err != nil {
			log.Error(err)
		} else {
			log.Event(localize.New("task.tomcat_project_started"))
		}
		return nil, err
	})
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
