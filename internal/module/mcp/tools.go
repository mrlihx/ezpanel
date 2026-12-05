package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/store"
	"github.com/glebarez/sqlite"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/load"
	"github.com/shirou/gopsutil/v3/mem"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"io/fs"
)

const (
	maxReadFileBytes   = 128 * 1024
	maxLogOutputBytes  = 128 * 1024
	maxDirEntriesLimit = 500
)

var (
	dockerContainerPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	systemdUnitPattern     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9@._-]{0,127}$`)
	systemdStatePattern    = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)
)

var protectedServices = map[string]struct{}{
	"ezpanel":         {},
	"ezpanel.service": {},
	"sshd":            {},
	"sshd.service":    {},
	"ssh":             {},
	"ssh.service":     {},
}

type toolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type registeredTool struct {
	spec    toolSpec
	allowed func(Config) bool
	handler func(ctx context.Context, args json.RawMessage) (string, error)
}

func (m *Module) allTools(locale localize.Locale) []registeredTool {
	return []registeredTool{
		{
			spec: toolSpec{
				Name:        "get_system_status",
				Description: locale.Render(localize.New("mcp.tool.get_system_status")),
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			allowed: func(c Config) bool { return c.AllowSystemRead },
			handler: m.toolGetSystemStatus,
		},
		{
			spec: toolSpec{
				Name:        "list_websites",
				Description: locale.Render(localize.New("mcp.tool.list_websites")),
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			allowed: func(c Config) bool { return c.AllowWebsiteRead },
			handler: m.toolListWebsites,
		},
		{
			spec: toolSpec{
				Name:        "list_docker_containers",
				Description: locale.Render(localize.New("mcp.tool.list_docker_containers")),
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			allowed: func(c Config) bool { return c.AllowDockerRead },
			handler: m.toolListDockerContainers,
		},
		{
			spec: toolSpec{
				Name:        "manage_docker_container",
				Description: locale.Render(localize.New("mcp.tool.manage_docker_container")),
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"container": map[string]any{
							"type":        "string",
							"description": locale.Render(localize.New("mcp.parameter.container")),
						},
						"action": map[string]any{
							"type":        "string",
							"enum":        []string{"start", "stop", "restart"},
							"description": locale.Render(localize.New("mcp.parameter.container_action")),
						},
					},
					"required": []string{"container", "action"},
				},
			},
			allowed: func(c Config) bool { return c.AllowDockerManage },
			handler: m.toolManageDockerContainer,
		},
		{
			spec: toolSpec{
				Name:        "list_systemd_services",
				Description: locale.Render(localize.New("mcp.tool.list_systemd_services")),
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"state": map[string]any{
							"type":        "string",
							"description": locale.Render(localize.New("mcp.parameter.service_state")),
						},
					},
				},
			},
			allowed: func(c Config) bool { return c.AllowServiceRead },
			handler: m.toolListSystemdServices,
		},
		{
			spec: toolSpec{
				Name:        "get_service_logs",
				Description: locale.Render(localize.New("mcp.tool.get_service_logs")),
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"unit": map[string]any{
							"type":        "string",
							"description": locale.Render(localize.New("mcp.parameter.service_name")),
						},
						"lines": map[string]any{
							"type":        "integer",
							"description": locale.Render(localize.New("mcp.parameter.log_line_count")),
							"default":     100,
						},
					},
					"required": []string{"unit"},
				},
			},
			allowed: func(c Config) bool { return c.AllowServiceRead },
			handler: m.toolGetServiceLogs,
		},
		{
			spec: toolSpec{
				Name:        "restart_systemd_service",
				Description: locale.Render(localize.New("mcp.tool.restart_systemd_service")),
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"unit": map[string]any{
							"type":        "string",
							"description": locale.Render(localize.New("mcp.parameter.restart_service_name")),
						},
					},
					"required": []string{"unit"},
				},
			},
			allowed: func(c Config) bool { return c.AllowServiceManage },
			handler: m.toolRestartSystemdService,
		},
		{
			spec: toolSpec{
				Name:        "get_waf_overview",
				Description: locale.Render(localize.New("mcp.tool.get_waf_overview")),
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			allowed: func(c Config) bool { return c.AllowWafRead },
			handler: m.toolGetWafOverview,
		},
		{
			spec: toolSpec{
				Name:        "list_waf_events",
				Description: locale.Render(localize.New("mcp.tool.list_waf_events")),
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"limit": map[string]any{
							"type":        "integer",
							"description": locale.Render(localize.New("mcp.parameter.event_limit")),
							"default":     20,
						},
						"domain": map[string]any{
							"type":        "string",
							"description": locale.Render(localize.New("mcp.parameter.domain_filter")),
						},
						"client_ip": map[string]any{
							"type":        "string",
							"description": locale.Render(localize.New("mcp.parameter.ip_filter")),
						},
					},
				},
			},
			allowed: func(c Config) bool { return c.AllowWafRead },
			handler: m.toolListWafEvents,
		},
		{
			spec: toolSpec{
				Name:        "list_files",
				Description: locale.Render(localize.New("mcp.tool.list_files")),
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]any{
							"type":        "string",
							"description": locale.Render(localize.New("mcp.parameter.directory_path")),
						},
					},
					"required": []string{"path"},
				},
			},
			allowed: func(c Config) bool { return c.AllowFileRead && len(c.FileRoots) > 0 },
			handler: m.toolListFiles,
		},
		{
			spec: toolSpec{
				Name:        "read_file",
				Description: locale.Render(localize.New("mcp.tool.read_file")),
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]any{
							"type":        "string",
							"description": locale.Render(localize.New("mcp.parameter.file_path")),
						},
					},
					"required": []string{"path"},
				},
			},
			allowed: func(c Config) bool { return c.AllowFileRead && len(c.FileRoots) > 0 },
			handler: m.toolReadFile,
		},
		{
			spec: toolSpec{
				Name:        "list_crons",
				Description: locale.Render(localize.New("mcp.tool.list_crons")),
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			allowed: func(c Config) bool { return c.AllowCronRead },
			handler: m.toolListCrons,
		},
		{
			spec: toolSpec{
				Name:        "get_uptime_status",
				Description: locale.Render(localize.New("mcp.tool.get_uptime_status")),
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			allowed: func(c Config) bool { return c.AllowSystemRead },
			handler: m.toolGetUptimeStatus,
		},
	}
}

func (m *Module) listEnabledTools(cfg Config, locale localize.Locale) []toolSpec {
	tools := m.allTools(locale)
	result := make([]toolSpec, 0, len(tools))
	for _, t := range tools {
		if t.allowed(cfg) {
			result = append(result, t.spec)
		}
	}
	return result
}

func (m *Module) findTool(name string) (registeredTool, bool) {
	m.toolsOnce.Do(func() {
		m.toolsByName = make(map[string]registeredTool)
		for _, tool := range m.allTools(localize.English) {
			m.toolsByName[tool.spec.Name] = tool
		}
	})
	tool, ok := m.toolsByName[name]
	return tool, ok
}

func marshalToolResult(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// 1. get_system_status
func (m *Module) toolGetSystemStatus(ctx context.Context, _ json.RawMessage) (string, error) {
	hostname, _ := os.Hostname()
	status := map[string]any{
		"hostname": hostname,
		"os":       runtime.GOOS,
		"arch":     runtime.GOARCH,
	}

	if info, err := host.InfoWithContext(ctx); err == nil && info != nil {
		if info.Hostname != "" {
			status["hostname"] = info.Hostname
		}
		status["platform"] = info.Platform
		status["platformVersion"] = info.PlatformVersion
		status["kernelVersion"] = info.KernelVersion
		status["uptimeSeconds"] = info.Uptime
	}

	if avg, err := load.AvgWithContext(ctx); err == nil && avg != nil {
		status["loadAvg"] = map[string]float64{
			"load1":  avg.Load1,
			"load5":  avg.Load5,
			"load15": avg.Load15,
		}
	}

	cpuInfo := map[string]any{}
	if logical, err := cpu.CountsWithContext(ctx, true); err == nil {
		cpuInfo["logicalCores"] = logical
	}
	if pcts, err := cpu.PercentWithContext(ctx, 200*time.Millisecond, false); err == nil && len(pcts) > 0 {
		cpuInfo["usedPercent"] = pcts[0]
	}
	if len(cpuInfo) > 0 {
		status["cpu"] = cpuInfo
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		status["memory"] = map[string]any{
			"totalBytes":     vm.Total,
			"usedBytes":      vm.Used,
			"availableBytes": vm.Available,
			"usedPercent":    vm.UsedPercent,
		}
	}

	if du, err := disk.UsageWithContext(ctx, "/"); err == nil && du != nil {
		status["disk"] = map[string]any{
			"path":        "/",
			"totalBytes":  du.Total,
			"usedBytes":   du.Used,
			"freeBytes":   du.Free,
			"usedPercent": du.UsedPercent,
		}
	}

	return marshalToolResult(status)
}

// 2. list_websites
func (m *Module) toolListWebsites(ctx context.Context, _ json.RawMessage) (string, error) {
	var sites []store.Website
	if err := m.db.WithContext(ctx).Order("created_at DESC").Find(&sites).Error; err != nil {
		return "", fmt.Errorf("failed to query websites: %w", err)
	}
	type websiteSummary struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Domains     string `json:"domains"`
		ProjectType string `json:"projectType"`
		Enabled     bool   `json:"enabled"`
		SSLEnabled  bool   `json:"sslEnabled"`
		ForceHTTPS  bool   `json:"forceHttps"`
		Root        string `json:"root"`
	}
	out := make([]websiteSummary, 0, len(sites))
	for _, s := range sites {
		out = append(out, websiteSummary{
			ID:          s.ID,
			Name:        s.Name,
			Domains:     s.Domains,
			ProjectType: s.ProjectType,
			Enabled:     s.Enabled,
			SSLEnabled:  s.SSLEnabled,
			ForceHTTPS:  s.ForceHTTPS,
			Root:        s.Root,
		})
	}
	return marshalToolResult(out)
}

// 3. list_docker_containers
func (m *Module) toolListDockerContainers(ctx context.Context, _ json.RawMessage) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", "ps", "-a", "--format", "{{json .}}")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker ps failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	containers := make([]map[string]any, 0)
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item map[string]any
		if unmarshalErr := json.Unmarshal([]byte(line), &item); unmarshalErr == nil {
			containers = append(containers, item)
		}
	}
	return marshalToolResult(containers)
}

// 4. manage_docker_container
func (m *Module) toolManageDockerContainer(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Container string `json:"container"`
		Action    string `json:"action"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	in.Container = strings.TrimSpace(in.Container)
	in.Action = strings.ToLower(strings.TrimSpace(in.Action))

	switch in.Action {
	case "start", "stop", "restart":
	default:
		return "", fmt.Errorf("invalid action %q: must be start, stop, or restart", in.Action)
	}
	if !dockerContainerPattern.MatchString(in.Container) {
		return "", fmt.Errorf("invalid container name or ID: %q", in.Container)
	}

	cmd := exec.CommandContext(ctx, "docker", in.Action, in.Container)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker %s %s failed: %s (%w)", in.Action, in.Container, strings.TrimSpace(string(out)), err)
	}
	return marshalToolResult(map[string]any{
		"container": in.Container,
		"action":    in.Action,
		"status":    "ok",
		"output":    strings.TrimSpace(string(out)),
	})
}

// 5. list_systemd_services
func (m *Module) toolListSystemdServices(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		State string `json:"state"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	cmdArgs := []string{"list-units", "--type=service", "--all", "--no-pager", "--no-legend", "--plain"}
	state := strings.TrimSpace(in.State)
	if state != "" {
		if !systemdStatePattern.MatchString(state) {
			return "", fmt.Errorf("invalid state filter: %q", state)
		}
		cmdArgs = append(cmdArgs, "--state="+state)
	}

	cmd := exec.CommandContext(ctx, "systemctl", cmdArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("systemctl list-units failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}

	type serviceItem struct {
		Unit        string `json:"unit"`
		Load        string `json:"load"`
		Active      string `json:"active"`
		Sub         string `json:"sub"`
		Description string `json:"description"`
	}
	services := make([]serviceItem, 0)
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		services = append(services, serviceItem{
			Unit:        fields[0],
			Load:        fields[1],
			Active:      fields[2],
			Sub:         fields[3],
			Description: desc,
		})
	}
	return marshalToolResult(services)
}

// 6. get_service_logs
func (m *Module) toolGetServiceLogs(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Unit  string `json:"unit"`
		Lines int    `json:"lines"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	in.Unit = strings.TrimSpace(in.Unit)
	if !systemdUnitPattern.MatchString(in.Unit) {
		return "", fmt.Errorf("invalid systemd unit name: %q", in.Unit)
	}
	if in.Lines <= 0 {
		in.Lines = 100
	}
	if in.Lines > 1000 {
		in.Lines = 1000
	}

	cmd := exec.CommandContext(ctx, "journalctl", "-u", in.Unit, "-n", strconv.Itoa(in.Lines), "--no-pager")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("journalctl failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	if len(out) > maxLogOutputBytes {
		out = out[len(out)-maxLogOutputBytes:]
	}
	return string(out), nil
}

// 7. restart_systemd_service
func (m *Module) toolRestartSystemdService(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Unit string `json:"unit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	in.Unit = strings.TrimSpace(in.Unit)
	if !systemdUnitPattern.MatchString(in.Unit) {
		return "", fmt.Errorf("invalid systemd unit name: %q", in.Unit)
	}
	if _, forbidden := protectedServices[strings.ToLower(in.Unit)]; forbidden {
		return "", fmt.Errorf("refusing to restart protected service: %s", in.Unit)
	}

	cmd := exec.CommandContext(ctx, "systemctl", "restart", in.Unit)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("systemctl restart %s failed: %s (%w)", in.Unit, strings.TrimSpace(string(out)), err)
	}
	return marshalToolResult(map[string]any{
		"unit":   in.Unit,
		"action": "restart",
		"status": "ok",
	})
}

func (m *Module) openWAFDBReadOnly() (*gorm.DB, func(), error) {
	wafPath := filepath.Join(m.cfg.DataDir(), "waf.db")
	if _, err := os.Stat(wafPath); err != nil {
		return nil, nil, err
	}
	db, err := gorm.Open(sqlite.Open(wafPath), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	_ = db.Exec("PRAGMA busy_timeout=3000; PRAGMA query_only=ON;").Error
	return db, func() { _ = sqlDB.Close() }, nil
}

// 8. get_waf_overview
func (m *Module) toolGetWafOverview(ctx context.Context, _ json.RawMessage) (string, error) {
	m.mu.Lock()
	reader := m.wafReader
	m.mu.Unlock()
	if reader != nil {
		data, err := reader.MCPReadOverview(ctx)
		if err != nil {
			return "", err
		}
		return marshalToolResult(data)
	}
	wafDB, cleanup, err := m.openWAFDBReadOnly()
	if err != nil {
		if os.IsNotExist(err) {
			return marshalToolResult(map[string]any{
				"available": false,
				"message":   "waf.db not found",
			})
		}
		return "", fmt.Errorf("failed to open waf.db: %w", err)
	}
	defer cleanup()

	since24h := time.Now().Add(-24 * time.Hour).Unix()
	var totalEvents int64
	var events24h int64
	var activeBans int64

	_ = wafDB.WithContext(ctx).Table("waf_events").Count(&totalEvents).Error
	_ = wafDB.WithContext(ctx).Table("waf_events").Where("occurred_at >= ?", since24h).Count(&events24h).Error
	_ = wafDB.WithContext(ctx).Table("waf_bans").Where("status = ? AND (expires_at = 0 OR expires_at > ?)", "active", time.Now().Unix()).Count(&activeBans).Error

	type groupCount struct {
		RuleGroup string `json:"ruleGroup" gorm:"column:rule_group"`
		Count     int64  `json:"count" gorm:"column:cnt"`
	}
	topGroups := make([]groupCount, 0)
	_ = wafDB.WithContext(ctx).
		Table("waf_events").
		Select("rule_group, COUNT(*) AS cnt").
		Where("occurred_at >= ?", since24h).
		Group("rule_group").
		Order("cnt DESC").
		Limit(10).
		Scan(&topGroups).Error

	return marshalToolResult(map[string]any{
		"available":     true,
		"totalEvents":   totalEvents,
		"eventsLast24h": events24h,
		"activeBans":    activeBans,
		"topRuleGroups": topGroups,
	})
}

// 9. list_waf_events
func (m *Module) toolListWafEvents(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Limit    int    `json:"limit"`
		Domain   string `json:"domain"`
		ClientIP string `json:"client_ip"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if in.Limit <= 0 {
		in.Limit = 20
	}
	if in.Limit > 200 {
		in.Limit = 200
	}

	m.mu.Lock()
	reader := m.wafReader
	m.mu.Unlock()
	if reader != nil {
		rows, err := reader.MCPListEvents(ctx, in.Limit, in.Domain, in.ClientIP)
		if err != nil {
			return "", err
		}
		return marshalToolResult(rows)
	}

	wafDB, cleanup, err := m.openWAFDBReadOnly()
	if err != nil {
		if os.IsNotExist(err) {
			return marshalToolResult([]any{})
		}
		return "", fmt.Errorf("failed to open waf.db: %w", err)
	}
	defer cleanup()

	type wafEventRow struct {
		ID         int64  `json:"id" gorm:"column:id"`
		OccurredAt int64  `json:"occurredAt" gorm:"column:occurred_at"`
		Domain     string `json:"domain" gorm:"column:domain"`
		ClientIP   string `json:"clientIp" gorm:"column:client_ip"`
		Location   string `json:"location" gorm:"column:location"`
		Method     string `json:"method" gorm:"column:method"`
		URI        string `json:"uri" gorm:"column:uri"`
		RuleGroup  string `json:"ruleGroup" gorm:"column:rule_group"`
		RuleID     string `json:"ruleId" gorm:"column:rule_id"`
		RuleName   string `json:"ruleName" gorm:"column:rule_name"`
		Action     string `json:"action" gorm:"column:action"`
		StatusCode int    `json:"statusCode" gorm:"column:status_code"`
	}

	q := wafDB.WithContext(ctx).Table("waf_events")
	if domain := strings.TrimSpace(in.Domain); domain != "" {
		q = q.Where("domain = ?", domain)
	}
	if ip := strings.TrimSpace(in.ClientIP); ip != "" {
		q = q.Where("client_ip = ?", ip)
	}
	events := make([]wafEventRow, 0)
	if err := q.Order("occurred_at DESC, id DESC").Limit(in.Limit).Scan(&events).Error; err != nil {
		return "", fmt.Errorf("failed to query waf events: %w", err)
	}
	return marshalToolResult(events)
}

func validateSafePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("path is required")
	}
	if strings.ContainsRune(p, '\x00') {
		return "", errors.New("invalid path")
	}
	// Block any '..' traversal segment before cleaning.
	for _, seg := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", errors.New("path traversal ('..') is not allowed")
		}
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("path must be absolute")
	}
	return filepath.Clean(p), nil
}

type fileRootsKey struct{}

func (m *Module) isSensitivePath(path string) bool {
	for _, root := range []string{m.cfg.InstallDir, m.cfg.DataDir(), "/etc", "/private/etc", "/proc", "/sys", "/dev", "/run", "/root", "/boot", "/var/lib/docker", "/var/lib/containerd"} {
		if root != "" && (pathsafe.Contains(root, path) || pathsafe.Contains(path, root)) {
			return true
		}
	}
	for _, name := range strings.Split(strings.ToLower(path), "/") {
		switch name {
		case "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa", ".ssh", ".gnupg", ".aws", ".kube", ".docker", ".env", "config.yaml", "panel.db", "waf.db", "authorized_keys":
			return true
		}
		if strings.HasPrefix(name, ".env.") || strings.HasSuffix(name, ".key") || strings.HasSuffix(name, ".pem") {
			return true
		}
	}
	return false
}

func openMCPPath(path string) (*os.File, error) {
	root, err := os.Open("/")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := (pathsafe.DirectoryTree{Root: root}).Open(strings.TrimPrefix(path, "/"))
	if err != nil {
		return nil, err
	}
	return file.(*os.File), nil
}

func (m *Module) validateFileRoots(perms *ToolPermissions) error {
	if !perms.AllowFileRead {
		return nil
	}
	if len(perms.FileRoots) == 0 {
		return localize.Error("error.please_specify_a_directory_for_read_only")
	}
	if len(perms.FileRoots) > 32 {
		return localize.Error("error.allow_32_files_to_read_directories")
	}
	for i, item := range perms.FileRoots {
		path, err := validateSafePath(item)
		if err != nil || m.isSensitivePath(path) {
			return localize.Error("error.the_directory_is_invalid_or_protected", fmt.Sprintf("%s", item))
		}
		file, err := openMCPPath(path)
		if err != nil {
			return localize.Error("error.directory_is_not_accessible", fmt.Sprintf("%s", path))
		}
		info, err := file.Stat()
		file.Close()
		if err != nil || !info.IsDir() {
			return localize.Error("error.please_select_a_normal_directory", fmt.Sprintf("%s", path))
		}
		perms.FileRoots[i] = path
	}
	return nil
}

func (m *Module) openPermittedMCPPath(ctx context.Context, raw string) (string, *os.File, error) {
	path, err := validateSafePath(raw)
	if err != nil {
		return "", nil, err
	}
	if !m.isSensitivePath(path) {
		roots, _ := ctx.Value(fileRootsKey{}).([]string)
		for _, root := range roots {
			if pathsafe.Contains(root, path) {
				file, err := openMCPPath(path)
				return path, file, err
			}
		}
	}
	return "", nil, errors.New("path is outside the permitted file directories or is protected")
}

// 10. list_files
func (m *Module) toolListFiles(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	dirPath, dir, err := m.openPermittedMCPPath(ctx, in.Path)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(maxDirEntriesLimit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("failed to read directory: %w", err)
	}

	type fileEntry struct {
		Name    string    `json:"name"`
		IsDir   bool      `json:"isDir"`
		Size    int64     `json:"size"`
		Mode    string    `json:"mode"`
		ModTime time.Time `json:"modTime"`
	}
	truncated := len(entries) > maxDirEntriesLimit
	if truncated {
		entries = entries[:maxDirEntriesLimit]
	}
	items := make([]fileEntry, 0, len(entries))
	for _, entry := range entries {
		fe := fileEntry{
			Name:  entry.Name(),
			IsDir: entry.IsDir(),
		}
		if entry.Type()&os.ModeSymlink != 0 || m.isSensitivePath(filepath.Join(dirPath, entry.Name())) {
			continue
		}
		if info, infoErr := fs.Stat(pathsafe.DirectoryTree{Root: dir}, entry.Name()); infoErr == nil {
			fe.Size = info.Size()
			fe.Mode = info.Mode().String()
			fe.ModTime = info.ModTime().UTC()
		}
		items = append(items, fe)
	}
	return marshalToolResult(map[string]any{
		"path":      dirPath,
		"entries":   items,
		"truncated": truncated,
	})
}

// 11. read_file
func (m *Module) toolReadFile(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	filePath, f, err := m.openPermittedMCPPath(ctx, in.Path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("failed to stat file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("only regular files can be read")
	}

	data, err := io.ReadAll(io.LimitReader(f, maxReadFileBytes+1))
	if err != nil {
		return "", fmt.Errorf("failed to read file: %w", err)
	}
	truncated := len(data) > maxReadFileBytes
	if truncated {
		data = data[:maxReadFileBytes]
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("binary file cannot be read as text")
	}

	return marshalToolResult(map[string]any{
		"path":      filePath,
		"size":      info.Size(),
		"truncated": truncated,
		"content":   string(data),
	})
}

// 12. list_crons
func (m *Module) toolListCrons(ctx context.Context, _ json.RawMessage) (string, error) {
	var jobs []store.CronJob
	if err := m.db.WithContext(ctx).Order("created_at DESC").Find(&jobs).Error; err != nil {
		return "", fmt.Errorf("failed to query cron jobs: %w", err)
	}
	type cronSummary struct {
		ID             string     `json:"id"`
		Name           string     `json:"name"`
		Type           string     `json:"type"`
		Schedule       string     `json:"schedule"`
		Enabled        bool       `json:"enabled"`
		DisabledReason string     `json:"disabledReason,omitempty"`
		LastRunAt      *time.Time `json:"lastRunAt"`
		LastStatus     *string    `json:"lastStatus"`
	}
	out := make([]cronSummary, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, cronSummary{
			ID:             j.ID,
			Name:           j.Name,
			Type:           j.Type,
			Schedule:       j.Schedule,
			Enabled:        j.Enabled,
			DisabledReason: j.DisabledReason,
			LastRunAt:      j.LastRunAt,
			LastStatus:     j.LastStatus,
		})
	}
	return marshalToolResult(out)
}

// 13. get_uptime_status
func (m *Module) toolGetUptimeStatus(ctx context.Context, _ json.RawMessage) (string, error) {
	tableName := ""
	switch {
	case m.db.Migrator().HasTable("alert_uptime_targets"):
		tableName = "alert_uptime_targets"
	case m.db.Migrator().HasTable("uptime_targets"):
		tableName = "uptime_targets"
	default:
		return marshalToolResult([]any{})
	}

	type uptimeRow struct {
		ID            string     `json:"id" gorm:"column:id"`
		Name          string     `json:"name" gorm:"column:name"`
		Type          string     `json:"type" gorm:"column:type"`
		Target        string     `json:"target" gorm:"column:target"`
		Enabled       bool       `json:"enabled" gorm:"column:enabled"`
		LastStatus    string     `json:"lastStatus" gorm:"column:last_status"`
		LastLatencyMs int64      `json:"lastLatencyMs" gorm:"column:last_latency_ms"`
		LastCertDays  *int       `json:"lastCertDays" gorm:"column:last_cert_days"`
		LastError     string     `json:"lastError" gorm:"column:last_error"`
		LastCheckedAt *time.Time `json:"lastCheckedAt" gorm:"column:last_checked_at"`
	}
	rows := make([]uptimeRow, 0)
	if err := m.db.WithContext(ctx).Table(tableName).Order("created_at DESC").Scan(&rows).Error; err != nil {
		return "", fmt.Errorf("failed to query uptime targets: %w", err)
	}
	return marshalToolResult(rows)
}
