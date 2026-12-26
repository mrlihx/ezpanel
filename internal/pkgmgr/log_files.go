package pkgmgr

import (
	"context"
	"ezpanel/internal/localize"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/executor"

	"gopkg.in/yaml.v3"
)

var nginxErrorLogDirectivePattern = regexp.MustCompile(`(?m)^\s*error_log\s+([^;\s]+)`)

type LogSource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Unit      string `json:"-"`
	Container string `json:"-"`
	StartedAt string `json:"-"`
	Clearable bool   `json:"clearable"`
}

// 日志位置取受管应用的配置与固定目录，不接受浏览器传入的路径。
func (m *Manager) LogSources(ctx context.Context, id string) ([]LogSource, error) {
	state, err := m.Status(ctx, id)
	if err != nil {
		return nil, err
	}
	if !state.Installed {
		return []LogSource{}, nil
	}
	out := []LogSource{}
	if state.PkgManager == "Docker" && IsDatabaseContainer(id) {
		row, err := m.DatabaseInstance(ctx, id, "default")
		if err != nil {
			return nil, err
		}
		return m.DatabaseLogSources(ctx, id, row)
	}
	add := func(key, name, path string) {
		out = append(out, LogSource{ID: key, Name: name, Path: path, Clearable: true})
	}
	cfgPath := m.configPath(id)
	if cfgPath == "" && isHostTool(id) {
		paths := hostToolConfigs[id][""]
		cfgPath = paths[0]
		if state.PkgManager != "apt-get" {
			cfgPath = paths[1]
		}
	}
	content, _ := m.ReadFile(cfgPath)
	settings := Settings{Content: string(content)}
	values := map[string]string{}
	for _, line := range strings.Split(settings.Content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok {
			norm := strings.ReplaceAll(strings.TrimSpace(key), "_", "-")
			norm = strings.ReplaceAll(norm, " ", "-")
			values[norm] = strings.Trim(strings.TrimSpace(value), "\"'")
		}
	}
	switch id {
	case "frp":
		services, err := m.FRPServices(ctx)
		if err != nil {
			return nil, err
		}
		for _, service := range services {
			if service.Installed {
				add(service.Role, localize.Encode(localize.New("logs.frp_service", service.Role)), service.LogPath)
			}
		}
	case "syncthing":
		add("file", localize.Encode(localize.New("logs.syncthing_log")), m.SyncthingLogPath())
	case "cloudflared":
		add("file", localize.Encode(localize.New("logs.cloudflared_log")), m.CloudflaredLogPath())
	case "tailscale":
		add("file", localize.Encode(localize.New("logs.tailscale_log")), m.TailscaleLogPath())
	case "supervisor":
		snapshot, err := m.SupervisorSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, supervisorLogSources(snapshot)...)
	case "ftp":
		if values, err := m.ftpValues(state); err == nil {
			if _, file, ok := strings.Cut(values["AltLog"], ":"); ok && filepath.IsAbs(file) {
				add("transfer", localize.Encode(localize.New("logs.transfer_log")), file)
			}
		}
	case "rsync":
		if path := values["log-file"]; filepath.IsAbs(path) {
			add("file", localize.Encode(localize.New("logs.synchronization_log")), path)
		} else {
			add("file", localize.Encode(localize.New("logs.synchronization_log")), m.layout().RsyncLog())
		}
	case "openresty":
		if match := nginxErrorLogDirectivePattern.FindStringSubmatch(settings.Content); len(match) > 1 {
			path := strings.Trim(match[1], "\"'")
			if mapped := m.mountedLogPath(m.layout().OpenRestyLogDir(), path); mapped != "" {
				add("error", localize.Encode(localize.New("logs.service_error_log")), mapped)
			} else if filepath.IsAbs(path) && strings.HasPrefix(filepath.Clean(path), WebsiteLogRoot+"/") {
				add("error", localize.Encode(localize.New("logs.service_error_log")), path)
			}
		}
	case "nginx":
		for _, kind := range []string{"error", "access"} {
			path := "/var/log/nginx/" + kind + ".log"
			if match := regexp.MustCompile(`(?m)^\s*` + kind + `_log\s+([^;\s]+)`).FindStringSubmatch(settings.Content); len(match) > 1 && filepath.IsAbs(strings.Trim(match[1], "\"'")) {
				path = strings.Trim(match[1], "\"'")
			}
			name := localize.Encode(localize.New("logs.error_logs"))
			if kind == "access" {
				name = localize.Encode(localize.New("logs.access_logs"))
			}
			add(kind, name, path)
		}
	case "mysql", "mariadb":
		data := values["datadir"]
		if data == "" {
			data = state.DataDir
		}
		if data == "" {
			data = "/var/lib/mysql"
		}
		errorPath := values["log-error"]
		if errorPath == "" {
			matches, _ := filepath.Glob(filepath.Join(data, "*.err"))
			if len(matches) > 0 {
				errorPath = matches[0]
			} else if _, err := os.Stat("/var/log/mysql/error.log"); err == nil {
				errorPath = "/var/log/mysql/error.log"
			}
		}
		slowPath := values["slow-query-log-file"]
		if slowPath == "" {
			hostname, _ := os.Hostname()
			slowPath = filepath.Join(data, hostname+"-slow.log")
		}
		if !filepath.IsAbs(slowPath) {
			slowPath = filepath.Join(data, slowPath)
		}
		add("slow", localize.Encode(localize.New("logs.slow_log")), slowPath)
		if errorPath != "" && errorPath != "stderr" {
			if !filepath.IsAbs(errorPath) {
				errorPath = filepath.Join(data, errorPath)
			}
			add("error", localize.Encode(localize.New("logs.error_logs")), errorPath)
		}
	case "redis":
		for _, line := range strings.Split(settings.Content, "\n") {
			parts := strings.Fields(line)
			if len(parts) >= 2 && parts[0] == "logfile" {
				path := strings.Trim(strings.Join(parts[1:], " "), "\"'")
				if filepath.IsAbs(path) {
					add("file", localize.Encode(localize.New("logs.runtime_logs")), path)
				}
			}
		}
	case "mongodb":
		var cfg struct {
			SystemLog struct {
				Path string `yaml:"path"`
			} `yaml:"systemLog"`
		}
		_ = yaml.Unmarshal([]byte(settings.Content), &cfg)
		if filepath.IsAbs(cfg.SystemLog.Path) {
			add("file", localize.Encode(localize.New("logs.runtime_logs")), cfg.SystemLog.Path)
		}
	default:
		if IsPHP(id) {
			path := values["error-log"]
			if mapped := m.mountedLogPath(m.layout().PHPLogDir(phpBranch(id)), path); mapped != "" {
				add("error", localize.Encode(localize.New("logs.error_logs")), mapped)
			}
		}
	}
	if len(out) == 0 && state.PkgManager == "Docker" && !IsRuntimeEnvironment(id) {
		out = append(out, containerLogSource("ezpanel-"+id))
	}
	if state.Unit != "" {
		out = append(out, LogSource{ID: "journal", Name: localize.Encode(localize.New("logs.service_log")), Path: "journalctl · " + state.Unit, Unit: state.Unit})
	}
	return out, nil
}

func containerLogSource(name string) LogSource {
	return LogSource{ID: "container", Name: localize.Encode(localize.New("logs.service_output")), Path: localize.Encode(localize.New("logs.docker_driver")), Container: name}
}

func (m *Manager) DatabaseLogSources(_ context.Context, app string, instance DatabaseInstance) ([]LogSource, error) {
	if instance.ContainerID == "" {
		return []LogSource{}, nil
	}
	var sources []LogSource
	add := func(key, name, path string, clearable bool) {
		if path == "" {
			return
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			sources = append(sources, LogSource{ID: key, Name: name, Path: path, Clearable: clearable})
		}
	}
	raw, _ := os.ReadFile(m.databaseConfigPath(app, instance.ID))
	logDir := m.layout().AppInstanceLogDir(app, instance.ID)
	switch app {
	case "mysql", "mariadb":
		add("error", localize.Encode(localize.New("logs.error_logs")), filepath.Join(logDir, "error.log"), true)
		for line := range strings.SplitSeq(string(raw), "\n") {
			if key, value := databaseDirective(app, line); key == "slow_query_log_file" {
				add("slow", localize.Encode(localize.New("logs.slow_log")), m.mountedDatabaseLogPath(app, instance, strings.Trim(value, "\"'")), false)
				break
			}
		}
		if len(sources) == 1 {
			if _, err := os.Stat(filepath.Join(logDir, "slow.log")); err == nil {
				add("slow", localize.Encode(localize.New("logs.slow_log")), filepath.Join(logDir, "slow.log"), false)
			} else if matches, _ := filepath.Glob(filepath.Join(instance.DataDir, "*-slow.log")); len(matches) > 0 {
				add("slow", localize.Encode(localize.New("logs.slow_log")), matches[len(matches)-1], false)
			}
		}
	case "postgresql":
		add("file", localize.Encode(localize.New("logs.service_log")), filepath.Join(logDir, "postgresql.log"), true)
	case "mongodb":
		add("file", localize.Encode(localize.New("logs.service_log")), m.mountedDatabaseLogPath(app, instance, mongoOptionValues(string(raw))["logPath"]), false)
	case "memcached":
		add("file", localize.Encode(localize.New("logs.service_log")), instance.LogFile, true)
	case "redis":
		for line := range strings.SplitSeq(string(raw), "\n") {
			if key, value := databaseDirective(app, line); key == "logfile" {
				add("file", localize.Encode(localize.New("logs.service_log")), m.mountedDatabaseLogPath(app, instance, strings.Trim(value, "\"'")), false)
				break
			}
		}
	}
	if len(sources) == 0 {
		source := containerLogSource(instance.ContainerID)
		if app == "memcached" {
			source.StartedAt = instance.StartedAt
		}
		sources = append(sources, source)
	}
	return sources, nil
}

func (m *Manager) ReadContainerLog(ctx context.Context, name string) (executor.Result, error) {
	result, err := m.docker(ctx, 15*time.Second, "logs", "--timestamps", "--since", "24h", "--tail", "500", name)
	if err == nil && result.Stderr != "" {
		var lines []string
		for _, stream := range []string{result.Stdout, result.Stderr} {
			if stream == "" {
				continue
			}
			for _, line := range strings.Split(strings.TrimSuffix(stream, "\n"), "\n") {
				if line != "" {
					lines = append(lines, line)
				}
			}
		}
		slices.SortStableFunc(lines, func(a, b string) int {
			first, _, _ := strings.Cut(a, " ")
			second, _, _ := strings.Cut(b, " ")
			return strings.Compare(first, second)
		})
		if len(lines) > 0 {
			result.Stdout = strings.Join(lines, "\n") + "\n"
		} else {
			result.Stdout = ""
		}
		result.Stderr = ""
	}
	return result, err
}

func (m *Manager) ReadServiceOutput(ctx context.Context, source LogSource) (executor.Result, error) {
	result, err := m.ReadContainerLog(ctx, source.Container)
	if err == nil && strings.TrimSpace(result.Stdout+result.Stderr) == "" {
		if started, err := time.Parse(time.RFC3339Nano, source.StartedAt); err == nil && !started.IsZero() {
			result.Stdout = "[" + started.UTC().Format(time.RFC3339) + "] 容器启动记录（来自 Docker 实例状态）\n"
		}
	}
	return result, err
}
