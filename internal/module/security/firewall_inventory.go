package security

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var ssUsersRe = regexp.MustCompile(`\("([^"]+)",pid=(\d+)`)

// 防火墙列表仅展示面板管理的可编辑规则，不再混入 Docker 自动链或只读内置行。
func (m *Module) firewallRows(state firewallState, listeners []firewallListener) []firewallRow {
	procMap := listenerPortProcesses(listeners)
	rows := make([]firewallRow, 0, len(state.Rules))
	for _, row := range state.Rules {
		fr := firewallRow{Rule: row}
		if row.Kind == "port" && len(procMap) > 0 {
			fr.ListeningProcess = resolveRuleListeningProcess(row, procMap)
		}
		rows = append(rows, fr)
	}
	return rows
}

func listenerPortProcesses(listeners []firewallListener) map[string]string {
	if len(listeners) == 0 {
		return nil
	}
	result := make(map[string]string)
	seen := make(map[string]map[string]struct{})
	for _, l := range listeners {
		if l.Port == 0 || l.PID <= 0 {
			continue
		}
		proto := strings.ToLower(l.Protocol)
		if proto != "tcp" && proto != "udp" {
			continue
		}
		procName := ""
		if fields := strings.Fields(l.Command); len(fields) > 0 {
			procName = filepath.Base(fields[0])
		}
		if procName == "" {
			procName = fmt.Sprintf("pid-%d", l.PID)
		}
		label := fmt.Sprintf("%s (%d)", procName, l.PID)
		key := fmt.Sprintf("%s/%d", proto, l.Port)
		if seen[key] == nil {
			seen[key] = make(map[string]struct{})
		}
		if _, exists := seen[key][label]; exists {
			continue
		}
		seen[key][label] = struct{}{}
		if result[key] == "" {
			result[key] = label
		} else {
			result[key] += ", " + label
		}
	}
	return result
}

// parseSSTulpn parses `ss -tulpn` output into a map of "proto/port" -> "processName (pid)".
func parseSSTulpn(output string) map[string]string {
	result := make(map[string]string)
	seen := make(map[string]map[string]struct{})

	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if strings.HasPrefix(proto, "tcp") {
			proto = "tcp"
		} else if strings.HasPrefix(proto, "udp") {
			proto = "udp"
		} else {
			continue
		}

		localAddr := fields[4]
		colon := strings.LastIndex(localAddr, ":")
		if colon < 0 || colon+1 >= len(localAddr) {
			continue
		}
		portStr := localAddr[colon+1:]
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			continue
		}

		matches := ssUsersRe.FindAllStringSubmatch(line, -1)
		if len(matches) == 0 {
			continue
		}

		key := fmt.Sprintf("%s/%d", proto, port)
		if seen[key] == nil {
			seen[key] = make(map[string]struct{})
		}
		for _, m := range matches {
			label := fmt.Sprintf("%s (%s)", m[1], m[2])
			if _, ok := seen[key][label]; ok {
				continue
			}
			seen[key][label] = struct{}{}
			if result[key] == "" {
				result[key] = label
			} else {
				result[key] += ", " + label
			}
		}
	}
	return result
}

func resolveRuleListeningProcess(rule Rule, procMap map[string]string) string {
	if rule.Kind != "port" || rule.Ports == "" || rule.Ports == "all" {
		return ""
	}
	protos := []string{strings.ToLower(rule.Protocol)}
	if protos[0] == "" || protos[0] == "both" {
		protos = []string{"tcp", "udp"}
	}
	ports := expandRulePorts(rule.Ports, 100)
	if len(ports) == 0 {
		return ""
	}
	seen := make(map[string]struct{})
	var found []string
	for _, p := range ports {
		for _, proto := range protos {
			key := fmt.Sprintf("%s/%d", proto, p)
			val, ok := procMap[key]
			if !ok || val == "" {
				continue
			}
			for _, part := range strings.Split(val, ", ") {
				if _, dup := seen[part]; dup {
					continue
				}
				seen[part] = struct{}{}
				found = append(found, part)
			}
		}
	}
	return strings.Join(found, ", ")
}

func expandRulePorts(spec string, limit int) []int {
	var ports []int
	for _, token := range strings.Split(spec, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		sep := "-"
		if strings.Contains(token, ":") {
			sep = ":"
		}
		if strings.Contains(token, sep) {
			parts := strings.SplitN(token, sep, 2)
			start, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			if err1 != nil || err2 != nil || start <= 0 || end < start {
				continue
			}
			for p := start; p <= end && len(ports) < limit; p++ {
				ports = append(ports, p)
			}
		} else {
			p, err := strconv.Atoi(token)
			if err == nil && p > 0 && p <= 65535 {
				ports = append(ports, p)
			}
		}
		if len(ports) >= limit {
			break
		}
	}
	return ports
}
