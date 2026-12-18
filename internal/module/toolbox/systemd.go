package toolbox

import (
	"context"
	"ezpanel/internal/executor"
	"ezpanel/internal/response"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type systemdService struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	LoadState     string `json:"loadState"`
	ActiveState   string `json:"activeState"`
	SubState      string `json:"subState"`
	UnitFileState string `json:"unitFileState"`
	Enabled       bool   `json:"enabled"`
	Protected     bool   `json:"protected,omitempty"`
}

var systemdUnitPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@._-]*\.service$`)

var protectedSystemdUnits = map[string]bool{
	"ezpanel.service": true,
	"sshd.service":    true,
	"ssh.service":     true,
}

var allowedSystemdActions = map[string]bool{
	"start":   true,
	"stop":    true,
	"restart": true,
	"reload":  true,
	"enable":  true,
	"disable": true,
}

func normalizeSystemdUnitName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, "/\\\x00") {
		return "", false
	}
	if !strings.HasSuffix(name, ".service") {
		name += ".service"
	}
	if len(name) > 160 || !systemdUnitPattern.MatchString(name) {
		return "", false
	}
	return name, true
}

func isProtectedSystemdUnit(name string) bool {
	return protectedSystemdUnits[strings.ToLower(name)]
}

func parseSystemdUnitFiles(out string) map[string]string {
	result := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		if !strings.HasSuffix(name, ".service") {
			continue
		}
		result[name] = fields[1]
	}
	return result
}

func parseSystemdUnits(out string) map[string]systemdService {
	result := make(map[string]systemdService)
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		// systemctl prefixes failed/not-found units with a bullet symbol in some locales.
		line = strings.TrimLeft(line, "●×* ")
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		name := fields[0]
		if !strings.HasSuffix(name, ".service") {
			continue
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		result[name] = systemdService{
			Name:        name,
			LoadState:   fields[1],
			ActiveState: fields[2],
			SubState:    fields[3],
			Description: desc,
			Protected:   isProtectedSystemdUnit(name),
		}
	}
	return result
}

func mergeSystemdServices(unitFiles map[string]string, units map[string]systemdService) []systemdService {
	merged := make(map[string]systemdService, len(units)+len(unitFiles))
	for name, svc := range units {
		if state, ok := unitFiles[name]; ok {
			svc.UnitFileState = state
			svc.Enabled = state == "enabled" || state == "enabled-runtime"
		}
		merged[name] = svc
	}
	for name, state := range unitFiles {
		if _, exists := merged[name]; exists {
			continue
		}
		merged[name] = systemdService{
			Name:          name,
			LoadState:     "loaded",
			ActiveState:   "inactive",
			SubState:      "dead",
			UnitFileState: state,
			Enabled:       state == "enabled" || state == "enabled-runtime",
			Protected:     isProtectedSystemdUnit(name),
		}
	}
	list := make([]systemdService, 0, len(merged))
	for _, svc := range merged {
		list = append(list, svc)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Name < list[j].Name
	})
	return list
}

func filterSystemdServices(list []systemdService, q, state, enabled string) []systemdService {
	query := strings.ToLower(strings.TrimSpace(q))
	state = strings.ToLower(strings.TrimSpace(state))
	enabled = strings.ToLower(strings.TrimSpace(enabled))
	if query == "" && (state == "" || state == "all") && (enabled == "" || enabled == "all") {
		return list
	}
	filtered := make([]systemdService, 0, len(list))
	for _, svc := range list {
		if query != "" {
			if !strings.Contains(strings.ToLower(svc.Name), query) &&
				!strings.Contains(strings.ToLower(svc.Description), query) {
				continue
			}
		}
		if state != "" && state != "all" {
			switch state {
			case "active", "running":
				if svc.ActiveState != "active" {
					continue
				}
			case "inactive", "stopped":
				if svc.ActiveState != "inactive" && svc.ActiveState != "deactivating" {
					continue
				}
			case "failed":
				if svc.ActiveState != "failed" {
					continue
				}
			default:
				if !strings.EqualFold(svc.ActiveState, state) {
					continue
				}
			}
		}
		if enabled != "" && enabled != "all" {
			switch enabled {
			case "enabled", "true", "1":
				if !svc.Enabled {
					continue
				}
			case "disabled", "false", "0":
				if svc.Enabled {
					continue
				}
			}
		}
		filtered = append(filtered, svc)
	}
	return filtered
}

func (m *Module) listSystemdServices(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 15)
	if !ok {
		return
	}
	if _, err := executor.LookPath("systemctl"); err != nil {
		response.OK(c, gin.H{"supported": false, "list": []systemdService{}, "total": 0})
		return
	}
	ctx := c.Request.Context()
	unitFilesOut, err := command(ctx, "systemctl", "list-unit-files", "--type=service", "--no-pager", "--no-legend")
	if err != nil {
		// Non-systemd host (e.g. container without systemd PID 1) should degrade gracefully.
		if strings.Contains(err.Error(), "System has not been booted with systemd") ||
			strings.Contains(err.Error(), "Failed to connect to bus") {
			response.OK(c, gin.H{"supported": false, "list": []systemdService{}, "total": 0})
			return
		}
		fail(c, err)
		return
	}
	unitsOut, err := command(ctx, "systemctl", "list-units", "--type=service", "--all", "--no-pager", "--no-legend")
	if err != nil {
		if strings.Contains(err.Error(), "System has not been booted with systemd") ||
			strings.Contains(err.Error(), "Failed to connect to bus") {
			response.OK(c, gin.H{"supported": false, "list": []systemdService{}, "total": 0})
			return
		}
		fail(c, err)
		return
	}
	list := mergeSystemdServices(parseSystemdUnitFiles(unitFilesOut), parseSystemdUnits(unitsOut))
	list = filterSystemdServices(list, c.Query("q"), c.Query("state"), c.Query("enabled"))
	total := len(list)
	if response.PageRequested(c) {
		list = response.PageSlice(list, page, size)
	}
	response.OK(c, gin.H{"supported": true, "list": list, "total": total})
}

type systemdActionInput struct {
	Action string `json:"action"`
}

func (m *Module) systemdServiceAction(c *gin.Context) {
	unitName, ok := normalizeSystemdUnitName(c.Param("name"))
	if !ok {
		response.FailEvent(c, response.Invalid, "api.invalid_systemd_service_name")
		return
	}
	var in systemdActionInput
	if !response.Bind(c, &in) {
		return
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if !allowedSystemdActions[action] {
		response.FailEvent(c, response.Invalid, "api.unsupported_operation_type")
		return
	}
	if isProtectedSystemdUnit(unitName) && (action == "stop" || action == "disable") {
		response.FailEvent(c, response.Forbidden, "api.to_prevent_panel_or_ssh_failure_it")
		return
	}
	if _, err := executor.LookPath("systemctl"); err != nil {
		response.FailEvent(c, response.System, "api.systemd_is_unavailable_on_this_system_systemctl")
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.runSystemctlAction(c.Request.Context(), action, unitName); err != nil {
		fail(c, err)
		return
	}
	c.Set("panel.auditName", unitName)
	c.Set("panel.auditAction", action)
	response.OK(c, gin.H{"name": unitName, "action": action, "ok": true})
}

func (m *Module) runSystemctlAction(ctx context.Context, action, unitName string) (string, error) {
	return command(ctx, "systemctl", action, unitName)
}

func (m *Module) systemdServiceLogs(c *gin.Context) {
	unitName, ok := normalizeSystemdUnitName(c.Param("name"))
	if !ok {
		response.FailEvent(c, response.Invalid, "api.invalid_systemd_service_name")
		return
	}
	lines := 200
	if raw := strings.TrimSpace(c.Query("lines")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 10 || n > 2000 {
			response.FailEvent(c, response.Invalid, "api.log_lines_must_be_between_10_and")
			return
		}
		lines = n
	}
	if _, err := executor.LookPath("journalctl"); err != nil {
		response.OK(c, gin.H{"supported": false, "name": unitName, "lines": lines, "content": ""})
		return
	}
	out, err := command(c.Request.Context(), "journalctl", "-u", unitName, "--since", "24 hours ago", "-n", strconv.Itoa(lines), "--no-pager")
	if err != nil {
		fail(c, err)
		return
	}
	if strings.TrimSpace(out) == "" || strings.Contains(out, "-- No entries --") {
		if fallback, ferr := command(c.Request.Context(), "journalctl", "-u", unitName, "-n", strconv.Itoa(lines), "--no-pager"); ferr == nil {
			out = fallback
		}
	}
	response.OK(c, gin.H{"supported": true, "name": unitName, "lines": lines, "content": out})
}
