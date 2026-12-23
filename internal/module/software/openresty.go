package software

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v3/process"
)

var (
	openrestyStubStatusMu sync.Mutex
	openrestyQPSMu        sync.Mutex
	openrestyLastReqs     int64
	openrestyLastAt       time.Time
	openrestyCPUMu        sync.Mutex
	openrestyLastCPU      map[int32]float64
	openrestyLastCPUAt    time.Time
)

var openrestyPerformanceContexts = map[string]string{
	"worker_processes":              "",
	"worker_rlimit_nofile":          "",
	"worker_connections":            "events",
	"keepalive_timeout":             "http",
	"server_tokens":                 "http",
	"client_max_body_size":          "http",
	"server_names_hash_bucket_size": "http",
	"client_header_buffer_size":     "http",
	"client_body_buffer_size":       "http",
}

var openrestyPerformanceDefaults = map[string]string{
	"worker_processes":              "auto",
	"worker_rlimit_nofile":          "65535",
	"worker_connections":            "51200",
	"keepalive_timeout":             "60",
	"server_tokens":                 "off",
	"client_max_body_size":          "50m",
	"server_names_hash_bucket_size": "512",
	"client_header_buffer_size":     "32k",
	"client_body_buffer_size":       "512k",
}

var (
	openrestyActiveRe   = regexp.MustCompile(`Active connections:\s*(\d+)`)
	openrestyCountersRe = regexp.MustCompile(`(?m)^\s*(\d+)\s+(\d+)\s+(\d+)\s*$`)
	openrestyStatesRe   = regexp.MustCompile(`Reading:\s*(\d+)\s+Writing:\s*(\d+)\s+Waiting:\s*(\d+)`)
	openrestyDigitsRe   = regexp.MustCompile(`^[0-9]+$`)
)

func (m *Module) openrestyStubStatusConfPath() string {
	return filepath.Join(m.packages.Layout().OpenRestyConfDir(), "00-panel-stub-status.conf")
}

func (m *Module) openrestyStubStatusSockPaths(state pkgmgr.State) (hostPath, listenPath string) {
	hostPath = filepath.Join(m.packages.Layout().OpenRestyLogDir(), "stub_status.sock")
	if state.PkgManager == "Docker" {
		// In ezpanel-openresty container, OpenRestyLogDir() is bind-mounted RW at /var/log/ezpanel.
		return hostPath, "/var/log/ezpanel/stub_status.sock"
	}
	return hostPath, hostPath
}

func (m *Module) ensureOpenRestyStubStatus(ctx context.Context, state pkgmgr.State) error {
	openrestyStubStatusMu.Lock()
	defer openrestyStubStatusMu.Unlock()

	hostSock, listenSock := m.openrestyStubStatusSockPaths(state)
	confPath := m.openrestyStubStatusConfPath()
	expected := fmt.Sprintf(`# 由 ezpanel 管理：OpenResty 负载状态查询，请勿手工修改。
server {
    listen unix:%s;
    server_name _;
    access_log off;
    location = /nginx_status {
        stub_status on;
    }
}
`, listenSock)

	cur, err := os.ReadFile(confPath)
	if err == nil && string(cur) == expected {
		if _, statErr := os.Stat(hostSock); statErr == nil {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(hostSock), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(confPath, []byte(expected), 0o644); err != nil {
		return err
	}
	// Reload OpenResty so the stub_status Unix socket listener becomes active.
	if _, err := m.packages.Service(ctx, "openresty", "reload"); err != nil {
		// Remove broken conf if reload fails so we don't leave bad config behind.
		_ = os.Remove(confPath)
		return err
	}
	// Wait briefly for asynchronous reload to bind the Unix socket.
	for range 12 {
		if _, statErr := os.Stat(hostSock); statErr == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	return nil
}

type stubStatusStats struct {
	ActiveConnections int64
	Accepts           int64
	Handled           int64
	Requests          int64
	Reading           int64
	Writing           int64
	Waiting           int64
}

func fetchOpenRestyStubStatus(ctx context.Context, sockPath string) (stubStatusStats, error) {
	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Timeout:   3 * time.Second,
		Transport: tr,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/nginx_status", nil)
	if err != nil {
		return stubStatusStats{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return stubStatusStats{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return stubStatusStats{}, fmt.Errorf("stub_status returned %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return stubStatusStats{}, err
	}
	return parseStubStatus(string(body))
}

func parseStubStatus(body string) (stubStatusStats, error) {
	var st stubStatusStats
	m1 := openrestyActiveRe.FindStringSubmatch(body)
	m2 := openrestyCountersRe.FindStringSubmatch(body)
	m3 := openrestyStatesRe.FindStringSubmatch(body)
	if len(m1) != 2 || len(m2) != 4 || len(m3) != 4 {
		return st, fmt.Errorf("unexpected stub_status output")
	}
	st.ActiveConnections, _ = strconv.ParseInt(m1[1], 10, 64)
	st.Accepts, _ = strconv.ParseInt(m2[1], 10, 64)
	st.Handled, _ = strconv.ParseInt(m2[2], 10, 64)
	st.Requests, _ = strconv.ParseInt(m2[3], 10, 64)
	st.Reading, _ = strconv.ParseInt(m3[1], 10, 64)
	st.Writing, _ = strconv.ParseInt(m3[2], 10, 64)
	st.Waiting, _ = strconv.ParseInt(m3[3], 10, 64)
	return st, nil
}

func (m *Module) findOpenRestyMasterPID(ctx context.Context, state pkgmgr.State) int32 {
	// 1. Docker container: inspect host PID directly.
	if state.PkgManager == "Docker" {
		if dockerBin, err := m.packages.LookPath("docker"); err == nil {
			if res, err := m.packages.Run(ctx, 5*time.Second, nil, dockerBin, "inspect", "--format", "{{.State.Pid}}", "ezpanel-openresty"); err == nil {
				if pid, err := strconv.ParseInt(strings.TrimSpace(res.Stdout), 10, 32); err == nil && pid > 0 {
					return int32(pid)
				}
			}
		}
	}
	// 2. Systemd unit: query MainPID.
	if state.Unit != "" {
		if bin, err := m.packages.LookPath("systemctl"); err == nil {
			if res, err := m.packages.Run(ctx, 5*time.Second, nil, bin, "show", state.Unit, "--property=MainPID", "--value"); err == nil {
				if pid, err := strconv.ParseInt(strings.TrimSpace(res.Stdout), 10, 32); err == nil && pid > 0 {
					return int32(pid)
				}
			}
		}
	}
	// 3. Fallback: scan /proc for OpenResty master process.
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return 0
	}
	for _, p := range procs {
		cmd, err := p.CmdlineWithContext(ctx)
		if err != nil {
			continue
		}
		if strings.Contains(cmd, "nginx: master process") && strings.Contains(cmd, "openresty") {
			return p.Pid
		}
	}
	return 0
}

func (m *Module) openrestyLoad(c *gin.Context) {
	ctx := c.Request.Context()
	state, err := m.packages.Status(ctx, "openresty")
	if err != nil {
		fail(c, err)
		return
	}
	if !state.Installed || !state.Manageable {
		fail(c, pkgmgr.ErrUnsupported)
		return
	}
	running := state.Running != nil && *state.Running
	out := gin.H{
		"running":             running,
		"activeConnections":   nil,
		"accepts":             nil,
		"handled":             nil,
		"requests":            nil,
		"reading":             nil,
		"writing":             nil,
		"waiting":             nil,
		"qps":                 nil,
		"uptimeSeconds":       nil,
		"workers":             0,
		"workerCpuPercent":    0.0,
		"workerMemoryBytes":   uint64(0),
		"stubStatusAvailable": false,
	}
	if !running {
		response.OK(c, out)
		return
	}

	// Collect master + worker process metrics.
	if masterPID := m.findOpenRestyMasterPID(ctx, state); masterPID > 0 {
		master := &process.Process{Pid: masterPID}
		if started, err := master.CreateTimeWithContext(ctx); err == nil && started > 0 {
			out["uptimeSeconds"] = max(int64(0), time.Now().Unix()-started/1000)
		}
		children, _ := master.ChildrenWithContext(ctx)
		out["workers"] = len(children)
		allProcs := append([]*process.Process{master}, children...)
		var totalMem uint64
		curCPU := make(map[int32]float64, len(allProcs))
		for _, pr := range allProcs {
			if mem, err := pr.MemoryInfoWithContext(ctx); err == nil && mem != nil {
				totalMem += mem.RSS
			}
			if times, err := pr.TimesWithContext(ctx); err == nil && times != nil {
				curCPU[pr.Pid] = times.User + times.System
			}
		}
		nowCPU := time.Now()
		openrestyCPUMu.Lock()
		cpuPct := 0.0
		if !openrestyLastCPUAt.IsZero() && len(openrestyLastCPU) > 0 {
			dt := nowCPU.Sub(openrestyLastCPUAt).Seconds()
			if dt >= 0.5 && dt <= 60 {
				var delta float64
				for pid, total := range curCPU {
					if prev, ok := openrestyLastCPU[pid]; ok && total >= prev {
						delta += total - prev
					}
				}
				cpuPct = (delta / dt) * 100.0
			}
		}
		openrestyLastCPU = curCPU
		openrestyLastCPUAt = nowCPU
		openrestyCPUMu.Unlock()
		out["workerMemoryBytes"] = totalMem
		out["workerCpuPercent"] = float64(int(cpuPct*10+0.5)) / 10
	}

	// Query stub_status over Unix socket (auto-provisioning conf once if needed).
	hostSock, _ := m.openrestyStubStatusSockPaths(state)
	stats, err := fetchOpenRestyStubStatus(ctx, hostSock)
	if err != nil {
		if ensureErr := m.ensureOpenRestyStubStatus(ctx, state); ensureErr == nil {
			stats, err = fetchOpenRestyStubStatus(ctx, hostSock)
		}
	}
	if err == nil {
		out["stubStatusAvailable"] = true
		out["activeConnections"] = stats.ActiveConnections
		out["accepts"] = stats.Accepts
		out["handled"] = stats.Handled
		out["requests"] = stats.Requests
		out["reading"] = stats.Reading
		out["writing"] = stats.Writing
		out["waiting"] = stats.Waiting

		now := time.Now()
		openrestyQPSMu.Lock()
		qps := 0.0
		if !openrestyLastAt.IsZero() && stats.Requests >= openrestyLastReqs {
			dt := now.Sub(openrestyLastAt).Seconds()
			if dt >= 0.5 && dt <= 60 {
				qps = float64(int((float64(stats.Requests-openrestyLastReqs)/dt)*10+0.5)) / 10
			}
		}
		openrestyLastReqs = stats.Requests
		openrestyLastAt = now
		openrestyQPSMu.Unlock()
		out["qps"] = qps
	}
	response.OK(c, out)
}

func (m *Module) openrestyPerformance(c *gin.Context) {
	settings, err := m.packages.Settings(c.Request.Context(), "openresty")
	if err != nil {
		fail(c, err)
		return
	}
	doc, err := parseNginx(settings.Content)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	values := map[string]string{}
	for _, directive := range doc.directives {
		contextName, ok := openrestyPerformanceContexts[directive.name]
		if !ok || directive.context != contextName {
			continue
		}
		if _, exists := values[directive.name]; exists {
			response.FailEvent(c, response.System, "api.main_configuration_contains_repeated_performance_commands_please")
			return
		}
		values[directive.name] = strings.Join(directive.args, " ")
	}
	for name, def := range openrestyPerformanceDefaults {
		if _, ok := values[name]; !ok {
			values[name] = def
		}
	}
	response.OK(c, gin.H{"values": values, "revision": settings.Revision, "path": settings.Path})
}

func normalizeOpenRestyPerfValue(name, raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", true
	}
	switch name {
	case "worker_processes":
		if value == "auto" {
			return "auto", true
		}
		n, err := strconv.Atoi(value)
		return value, err == nil && n >= 1 && n <= 1024
	case "worker_rlimit_nofile":
		n, err := strconv.Atoi(value)
		return value, err == nil && n >= 1024 && n <= 1048576
	case "worker_connections":
		n, err := strconv.Atoi(value)
		return value, err == nil && n >= 1 && n <= 1048576
	case "keepalive_timeout":
		return value, len(value) <= 32 && nginxDuration.MatchString(value)
	case "server_tokens":
		return value, value == "on" || value == "off"
	case "server_names_hash_bucket_size":
		n, err := strconv.Atoi(value)
		return value, err == nil && n >= 32 && n <= 65536
	case "client_header_buffer_size", "client_body_buffer_size":
		if openrestyDigitsRe.MatchString(value) {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 || n > 1048576 {
				return "", false
			}
			if n == 0 {
				return "0", true
			}
			return value + "k", true
		}
		return value, len(value) <= 16 && nginxBodySize.MatchString(value)
	case "client_max_body_size":
		if openrestyDigitsRe.MatchString(value) {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 || n > 1048576 {
				return "", false
			}
			if n == 0 {
				return "0", true
			}
			return value + "m", true
		}
		return value, len(value) <= 16 && nginxBodySize.MatchString(value)
	}
	return "", false
}

func (m *Module) saveOpenrestyPerformance(c *gin.Context) {
	var in struct {
		Values   map[string]string `json:"values"`
		Revision string            `json:"revision"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Revision) != 64 || len(in.Values) == 0 || len(in.Values) > len(openrestyPerformanceContexts) {
		response.FailEvent(c, response.Invalid, "api.performance_configuration_or_amendment_number_is_invalid")
		return
	}
	normalized := make(map[string]string, len(in.Values))
	for name, raw := range in.Values {
		if _, ok := openrestyPerformanceContexts[name]; !ok {
			response.FailEvent(c, response.Invalid, "api.include_unsupported_performance_commands")
			return
		}
		v, ok := normalizeOpenRestyPerfValue(name, raw)
		if !ok {
			response.FailEvent(c, response.Invalid, "api.invalid_value_for_follow_the_field_instructions", name)
			return
		}
		normalized[name] = v
	}
	ctx := c.Request.Context()
	settings, err := m.packages.Settings(ctx, "openresty")
	if err != nil {
		fail(c, err)
		return
	}
	if settings.Revision != in.Revision {
		response.FailEvent(c, response.Conflict, "api.configure_changed_save_after_reloading")
		return
	}
	doc, err := parseNginx(settings.Content)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	additions := map[string][]string{}
	for name, value := range normalized {
		contextName := openrestyPerformanceContexts[name]
		count := 0
		for _, directive := range doc.directives {
			if directive.name != name || directive.context != contextName {
				continue
			}
			count++
			text := ""
			if value != "" {
				text = name + " " + value + ";"
			}
			edits = append(edits, edit{directive.start, directive.end, text})
		}
		if count > 1 {
			response.FailEvent(c, response.Invalid, "api.main_configuration_contains_repeated_performance_commands_please")
			return
		}
		if count == 0 && value != "" {
			additions[contextName] = append(additions[contextName], name+" "+value+";")
		}
	}
	for contextName, lines := range additions {
		sort.Strings(lines)
		if contextName == "" {
			edits = append(edits, edit{0, 0, strings.Join(lines, "\n") + "\n"})
			continue
		}
		if len(doc.blocks[contextName]) != 1 {
			response.FailEvent(c, response.Invalid, "api.the_main_configuration_must_directly_contain_exactly", contextName)
			return
		}
		position := doc.blocks[contextName][0]
		edits = append(edits, edit{position, position, "\n    " + strings.Join(lines, "\n    ") + "\n"})
	}
	sort.Slice(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start > edits[j].start
		}
		return edits[i].end > edits[j].end
	})
	content := settings.Content
	for _, e := range edits {
		content = content[:e.start] + e.text + content[e.end:]
	}
	if err = m.packages.SaveSettings(ctx, "openresty", content, in.Revision); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	state, err := m.packages.Status(ctx, "openresty")
	if err == nil && state.Running != nil && *state.Running {
		_, err = m.packages.Service(ctx, "openresty", "reload")
	}
	if err != nil {
		response.FailError(c, response.System, localize.Wrap("api.openresty_performance_saved_reload_failed", 0, err))
		return
	}
	response.OK(c, gin.H{"saved": true, "applied": state.Running != nil && *state.Running})
}
