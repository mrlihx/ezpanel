package pkgmgr

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ezpanel/internal/localize"
)

const projectStartupTimeout = 2 * time.Minute
const projectIDLabel = "ezpanel.project-id"

func CheckProjectPort(port int) error {
	listener, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
	if errors.Is(err, syscall.EADDRINUSE) {
		return localize.Error("error.project_host_port_in_use", strconv.Itoa(port))
	}
	if err != nil {
		return err
	}
	return listener.Close()
}

func AllocateProjectHostPort() (int, error) {
	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func projectStartError(port int, err error) error {
	if err != nil && port > 0 {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "port is already allocated") || strings.Contains(message, "address already in use") {
			return localize.Error("error.project_host_port_in_use", strconv.Itoa(port))
		}
	}
	return err
}

func (m *Manager) projectContainerName(ctx context.Context, id string) (string, error) {
	siteID, stage, _ := strings.Cut(id, "-")
	result, err := m.docker(ctx, 5*time.Second, "ps", "-a",
		"--filter", "label=ezpanel.project=true", "--filter", "label="+projectIDLabel+"="+siteID, "--format", "{{.Names}}")
	if err != nil {
		return "", err
	}
	for _, name := range strings.Fields(result.Stdout) {
		_, suffix, _ := strings.Cut(name, "-")
		_, currentStage, _ := strings.Cut(suffix, "-")
		if currentStage == stage {
			return name, nil
		}
	}
	// 旧版容器没有项目 ID 标签，仍按原名称管理。
	return "ezpanel-site-" + id, nil
}

func (m *Manager) StartProject(ctx context.Context, id, kind string, runtime RuntimeEnvironment, root, command, environment, registry string, port, hostPort int, exposePort bool) (string, error) {
	if port > 0 && hostPort > 0 {
		if err := CheckProjectPort(hostPort); err != nil {
			return "", err
		}
	}
	if err := m.ensureManagedNetwork(ctx); err != nil {
		return "", err
	}
	name, err := m.freeContainerName(ctx, kind+"-")
	if err != nil {
		return "", err
	}
	args := []string{"create", "--pull=never", "--name", name, "--label", "ezpanel.managed=true", "--label", "ezpanel.project=true", "--label", projectIDLabel + "=" + id, "--restart=no",
		"--network", ManagedNetwork,
		"--security-opt", "no-new-privileges=true", "--cap-drop", "ALL", "--log-opt", "max-size=10m", "--log-opt", "max-file=3",
		"--workdir", "/app", "--mount", "type=bind,src=" + root + ",dst=/app"}
	if runtime.Platform != "" {
		args = append(args, "--platform", runtime.Platform)
	}
	if kind == "tomcat" {
		probe := "_ezpanel_" + strings.ToLower(rand.Text())
		args = append(args, "--label", tomcatProjectLabel+"=true", "--label", tomcatProbeLabel+"="+probe,
			"-e", "EZPANEL_TOMCAT_PROBE="+probe)
		command = tomcatProbeSetup + command
	}
	if port > 0 {
		bind := "127.0.0.1"
		if exposePort {
			bind = "0.0.0.0"
		}
		if hostPort == 0 {
			// 创建容器时固定随机挑选的端口，普通重启继续使用同一个映射。
			var err error
			hostPort, err = AllocateProjectHostPort()
			if err != nil {
				return "", err
			}
		}
		portText := strconv.Itoa(port)
		args = append(args, "-p", net.JoinHostPort(bind, strconv.Itoa(hostPort))+":"+portText+"/tcp", "-e", "PORT="+portText)
		if kind == "java" {
			// Spring Boot 默认使用项目端口，其他 Java 服务也可读取 PORT。
			args = append(args, "-e", "SERVER_PORT="+portText)
		}
		if kind == "dotnet" {
			// ASP.NET Core 默认绑定到 0.0.0.0 与项目端口，用户可在环境变量中自行覆盖。
			args = append(args, "-e", "ASPNETCORE_URLS=http://0.0.0.0:"+portText, "-e", "ASPNETCORE_HTTP_PORTS="+portText)
		}
	}
	for line := range strings.SplitSeq(environment, "\n") {
		if line != "" {
			args = append(args, "-e", line)
		}
	}
	args = appendProjectRegistry(args, kind, registry)
	if kind == "python" {
		mount, err := m.pythonProjectMount(id, runtime.ID)
		if err != nil {
			return "", err
		}
		args = append(args, "--mount", mount, "--label", "ezpanel.python-venv=true")
		command = activateProjectVenv + command
	}
	if _, err := m.docker(ctx, time.Minute, append(args, runtime.Image, "sh", "-c", command)...); err != nil {
		return "", projectStartError(hostPort, err)
	}
	_, err = m.docker(ctx, 30*time.Second, "start", name)
	err = projectStartError(hostPort, err)
	var target string
	if err == nil {
		target, err = m.waitProject(ctx, name, port)
	}
	if err == nil {
		return target, nil
	}

	// 新容器未通过启动检查时，将它移出正式名称，保留输出供排查和重试。
	recovery := context.WithoutCancel(ctx)
	_, _ = m.ProjectAction(recovery, id, "stop")
	_, _ = m.ProjectAction(recovery, id+"-failed", "remove")
	if archiveErr := m.RenameProject(recovery, id, id+"-failed"); archiveErr != nil {
		_, _ = m.ProjectAction(recovery, id, "remove")
		return "", errors.Join(err, archiveErr)
	}
	return "", err
}

func (m *Manager) ResumeProject(ctx context.Context, id, action string, port, hostPort int) (string, error) {
	name, err := m.projectContainerName(ctx, id)
	if err != nil {
		return "", err
	}
	info, exists, err := m.inspectContainer(ctx, name)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", localize.Error("error.the_project_container_does_not_exist")
	}
	if err := m.connectManagedNetwork(ctx, info); err != nil {
		return "", err
	}
	if _, err := m.docker(ctx, 10*time.Second, "update", "--restart=no", name); err != nil {
		return "", err
	}
	_, _ = m.ProjectAction(ctx, id+"-failed", "remove")
	if _, err := m.docker(ctx, 30*time.Second, action, name); err != nil {
		return "", projectStartError(hostPort, err)
	}
	target, err := m.waitProject(ctx, name, port)
	if err != nil {
		_, _ = m.ProjectAction(context.WithoutCancel(ctx), id, "stop")
	}
	return target, err
}

func (m *Manager) waitProject(ctx context.Context, name string, port int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, projectStartupTimeout)
	defer cancel()
	client := &http.Client{
		Timeout:       time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	probe := func(ctx context.Context, address string) bool {
		request, err := http.NewRequestWithContext(ctx, http.MethodHead, address, nil)
		if err != nil {
			return false
		}
		res, err := client.Do(request)
		if err != nil {
			return false
		}
		res.Body.Close()
		return true
	}
	var containerIP string
	timedOut := func() error {
		if port == 0 {
			return localize.Error("error.no_http_service_detected_in_120_seconds")
		}
		expectedPort := strconv.Itoa(port)
		// 保留完整启动窗口，确认探测失败后再读取实际监听端口。
		diagnostic, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		table, err := m.docker(diagnostic, 3*time.Second, "exec", name, "cat", "/proc/net/tcp", "/proc/net/tcp6")
		if err == nil {
			visible := listeningProjectPorts(table.Stdout, true)
			if !slices.Contains(visible, expectedPort) {
				if slices.Contains(listeningProjectPorts(table.Stdout, false), expectedPort) {
					return localize.Error("error.project_port_loopback_only", expectedPort)
				}
				for _, actualPort := range visible {
					if containerIP != "" && probe(diagnostic, "http://"+net.JoinHostPort(containerIP, actualPort)) {
						return localize.Error("error.project_listening_on_different_port", expectedPort, actualPort)
					}
				}
			}
		}
		return localize.Error("error.the_project_did_not_respond_to_http", expectedPort)
	}
	for {
		info, exists, err := m.inspectContainer(ctx, name)
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", timedOut()
			}
			return "", ctx.Err()
		}
		if err != nil {
			return "", err
		}
		if !exists || !info.State.Running || info.State.Status == "restarting" {
			return "", localize.Error("error.project_process_exited_exit_code_see_the", fmt.Sprintf("%d", info.State.ExitCode))
		}
		containerIP = info.managedAddress()
		host := "127.0.0.1"
		var ports []string
		if port > 0 {
			for _, binding := range info.NetworkSettings.Ports[strconv.Itoa(port)+"/tcp"] {
				if binding.HostPort != "" {
					ports = append(ports, binding.HostPort)
				}
			}
		} else if host = containerIP; host != "" {
			result, _ := m.docker(ctx, 5*time.Second, "exec", name, "cat", "/proc/net/tcp", "/proc/net/tcp6")
			ports = listeningProjectPorts(result.Stdout, false)
		}
		var target string
		for _, candidate := range ports {
			address := "http://" + net.JoinHostPort(host, candidate)
			if !probe(ctx, address) {
				continue
			}
			if target != "" && target != address {
				return "", localize.Error("error.multiple_http_services_have_been_detected_please")
			}
			target = address
		}
		if target != "" {
			if info.Config.Labels[tomcatProjectLabel] == "true" {
				if err := m.checkTomcatDeployment(ctx, name, info.Config.Labels[tomcatProbeLabel]); err != nil {
					return "", err
				}
			}
			return target, nil
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", timedOut()
			}
			return "", ctx.Err()
		case <-ticker.C:
		}
	}
}

func listeningProjectPorts(table string, excludeLoopback bool) []string {
	var ports []string
	for line := range strings.SplitSeq(table, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] == "sl" || fields[3] != "0A" {
			continue
		}
		address, value, _ := strings.Cut(fields[1], ":")
		// Docker 的内置 DNS 也使用回环地址，不能作为项目监听端口。
		if excludeLoopback && (address == "00000000000000000000000001000000" ||
			(len(address) == 8 || strings.HasPrefix(address, "0000000000000000FFFF0000")) && strings.HasSuffix(address, "7F")) {
			continue
		}
		if port, err := strconv.ParseUint(value, 16, 16); err == nil && port > 0 {
			value = strconv.FormatUint(port, 10)
			if !slices.Contains(ports, value) {
				ports = append(ports, value)
			}
		}
	}
	return ports
}

func (m *Manager) ProjectAction(ctx context.Context, id, action string) (string, error) {
	name, err := m.projectContainerName(ctx, id)
	if err != nil {
		return "", err
	}
	switch action {
	case "logs":
		result, err := m.docker(ctx, 10*time.Second, "logs", "--timestamps", "--since", "24h", "--tail", "300", name)
		if err != nil {
			return "", err
		}
		// Docker 时间戳使用补齐的 RFC3339Nano UTC 格式，可直接按字符串合并两路日志。
		type logLine struct{ timestamp, content string }
		var lines []logLine
		for _, stream := range []string{result.Stdout, result.Stderr} {
			if stream == "" {
				continue
			}
			for line := range strings.SplitSeq(strings.TrimSuffix(stream, "\n"), "\n") {
				stamp, body, ok := strings.Cut(line, " ")
				if !ok || len(stamp) != len("2006-01-02T15:04:05.000000000Z") || !strings.HasSuffix(stamp, "Z") {
					stamp, body = "", line
				}
				lines = append(lines, logLine{stamp, body})
			}
		}
		slices.SortStableFunc(lines, func(a, b logLine) int { return strings.Compare(a.timestamp, b.timestamp) })
		var out strings.Builder
		for _, line := range lines {
			out.WriteString(line.content)
			out.WriteByte('\n')
		}
		return out.String(), nil
	case "remove":
		if _, exists, err := m.inspectContainer(ctx, name); err != nil || !exists {
			return "", err
		}
		_, err = m.docker(ctx, 30*time.Second, "rm", "-f", name)
		return "", err
	default:
		_, err = m.docker(ctx, 30*time.Second, action, name)
		return "", err
	}
}

func (m *Manager) ProjectLogs(ctx context.Context, id string) (string, bool, bool, error) {
	failedID := id + "-failed"
	failedName, err := m.projectContainerName(ctx, failedID)
	if err != nil {
		return "", false, false, err
	}
	_, failed, err := m.inspectContainer(ctx, failedName)
	if err != nil {
		return "", false, false, err
	}
	name, err := m.projectContainerName(ctx, id)
	if err != nil {
		return "", false, failed, err
	}
	info, exists, err := m.inspectContainer(ctx, name)
	if err != nil {
		return "", false, failed, err
	}
	running := exists && info.State.Running && info.State.Status == "running"
	targetName := name
	if failed {
		targetName = failedName
	} else if !exists {
		return "", false, false, nil
	}
	log, err := m.dockerLogs(ctx, targetName)
	return log, running, failed, err
}

func (m *Manager) dockerLogs(ctx context.Context, name string) (string, error) {
	result, err := m.docker(ctx, 10*time.Second, "logs", "--timestamps", "--since", "24h", "--tail", "300", name)
	if err != nil {
		return "", err
	}
	// Docker 时间戳使用补齐的 RFC3339Nano UTC 格式，可直接按字符串合并两路日志。
	type logLine struct{ timestamp, content string }
	var lines []logLine
	for _, stream := range []string{result.Stdout, result.Stderr} {
		if stream == "" {
			continue
		}
		for _, line := range strings.Split(strings.TrimSuffix(stream, "\n"), "\n") {
			if line == "" {
				continue
			}
			timestamp, _, _ := strings.Cut(line, " ")
			lines = append(lines, logLine{timestamp: timestamp, content: line})
		}
	}
	slices.SortStableFunc(lines, func(a, b logLine) int {
		return strings.Compare(a.timestamp, b.timestamp)
	})
	var out strings.Builder
	for _, line := range lines {
		out.WriteString(line.content)
		out.WriteByte('\n')
	}
	return out.String(), nil
}

func (m *Manager) RenameProject(ctx context.Context, from, to string) error {
	name, err := m.projectContainerName(ctx, from)
	if err != nil {
		return err
	}
	_, fromStage, _ := strings.Cut(from, "-")
	_, toStage, _ := strings.Cut(to, "-")
	target := strings.TrimSuffix(name, "-"+fromStage)
	if toStage != "" {
		target += "-" + toStage
	}
	_, err = m.docker(ctx, 15*time.Second, "rename", name, target)
	return err
}

func (m *Manager) ProjectRunning(ctx context.Context, id string) bool {
	service, err := m.ProjectService(ctx, id)
	return err == nil && service.Running
}

type ProjectService struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Image       string            `json:"image"`
	Status      string            `json:"status"`
	Running     bool              `json:"running"`
	PID         int32             `json:"pid"`
	StartedAt   string            `json:"startedAt"`
	ContextPath string            `json:"contextPath,omitempty"`
	Ports       map[string]string `json:"ports"`
}

func (m *Manager) ProjectService(ctx context.Context, id string) (ProjectService, error) {
	name, err := m.projectContainerName(ctx, id)
	if err != nil {
		return ProjectService{}, err
	}
	info, exists, err := m.inspectContainer(ctx, name)
	if err != nil || !exists {
		return ProjectService{}, err
	}
	ports := map[string]string{}
	for port, bindings := range info.HostConfig.PortBindings {
		if len(bindings) > 0 {
			ports[port] = bindings[0].HostPort
		}
	}
	service := ProjectService{ID: info.ID, Name: name, Image: info.Config.Image, Status: info.State.Status, Running: info.State.Status == "running", PID: info.State.Pid, StartedAt: info.State.StartedAt, Ports: ports}
	if info.Config.Labels[tomcatProjectLabel] == "true" {
		for _, value := range info.Config.Env {
			if war, ok := strings.CutPrefix(value, "EZPANEL_TOMCAT_WAR="); ok {
				service.ContextPath = "/"
				if war != "ROOT.war" {
					service.ContextPath += strings.ReplaceAll(strings.TrimSuffix(war, ".war"), "#", "/")
				}
				break
			}
		}
	}
	return service, nil
}

type ProjectContainerState struct {
	Running bool
	Tomcat  bool
}

func (m *Manager) ProjectContainerStates(ctx context.Context) map[string]ProjectContainerState {
	rows := map[string]ProjectContainerState{}
	result, err := m.docker(ctx, 5*time.Second, "ps", "-a", "--filter", "label=ezpanel.project=true",
		"--format", `{{.Names}}	{{.Label "ezpanel.project-id"}}	{{.State}}	{{.Label "ezpanel.project-tomcat"}}`)
	if err == nil {
		for line := range strings.SplitSeq(strings.TrimSpace(result.Stdout), "\n") {
			name, fields, _ := strings.Cut(line, "\t")
			if strings.HasSuffix(name, "-previous") || strings.HasSuffix(name, "-failed") {
				continue
			}
			id, fields, _ := strings.Cut(fields, "\t")
			state, tomcat, _ := strings.Cut(fields, "\t")
			if id == "" {
				id, _ = strings.CutPrefix(name, "ezpanel-site-")
			}
			if id != "" {
				rows[id] = ProjectContainerState{Running: state == "running", Tomcat: tomcat == "true"}
			}
		}
	}
	return rows
}
