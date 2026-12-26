package alerts

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/load"
	"github.com/shirou/gopsutil/v3/mem"
	gopsnet "github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

func (m *Module) extendedTargets(ctx context.Context, kind string) ([]target, error) {
	switch kind {
	case "resource":
		rows := []target{
			{ID: "cpu", Name: localize.Encode(localize.New("alert.target.cpu_option"))},
			{ID: "memory", Name: localize.Encode(localize.New("alert.target.memory_option"))},
			{ID: "load", Name: localize.Encode(localize.New("alert.target.load"))},
		}
		if parts, err := disk.PartitionsWithContext(ctx, false); err == nil {
			seen := make(map[string]struct{}, len(parts))
			for _, p := range parts {
				mp := strings.TrimSpace(p.Mountpoint)
				if mp == "" {
					continue
				}
				if _, ok := seen[mp]; ok {
					continue
				}
				seen[mp] = struct{}{}
				rows = append(rows, target{ID: "disk:" + mp, Name: localize.Encode(localize.New("alert.target.disk_option", mp))})
			}
		}
		return rows, nil
	case "docker":
		rows := []target{{ID: "all", Name: localize.Encode(localize.New("alert.target.containers"))}}
		if bin, err := executor.LookPath("docker"); err == nil {
			if res, err := executor.Run(ctx, 10*time.Second, bin, "ps", "-a", "--format", "{{.Names}}"); err == nil {
				for line := range strings.SplitSeq(res.Stdout, "\n") {
					name := strings.TrimSpace(line)
					if name != "" {
						rows = append(rows, target{ID: name, Name: name})
					}
				}
			}
		}
		return rows, nil
	case "port":
		return []target{}, nil
	case "bandwidth":
		rows := []target{{ID: "all", Name: localize.Encode(localize.New("alert.target.bandwidth_option"))}}
		if stats, err := gopsnet.IOCountersWithContext(ctx, true); err == nil {
			for _, s := range stats {
				if s.Name == "" || s.Name == "lo" || strings.HasPrefix(s.Name, "lo") {
					continue
				}
				rows = append(rows, target{ID: s.Name, Name: s.Name + " (MB/s)"})
			}
		}
		return rows, nil
	case "ssh_bruteforce":
		return []target{{ID: "sshd", Name: localize.Encode(localize.New("alert.target.ssh_bruteforce"))}}, nil
	default:
		return nil, localize.Error("api.the_type_of_alarm_is_invalid")
	}
}

func (m *Module) checkExtendedTarget(ctx context.Context, in RuleInput) (name, problem string, err error) {
	switch in.Kind {
	case "resource":
		return checkResourceTarget(ctx, in.Target, in.Threshold)
	case "docker":
		return checkDockerTarget(ctx, in.Target)
	case "port":
		return checkPortOrProcessTarget(ctx, in.Target)
	case "bandwidth":
		return checkBandwidthTarget(ctx, in.Target, in.Threshold)
	case "ssh_bruteforce":
		return checkSSHBruteForceTarget(ctx, in.Threshold)
	default:
		return "", "", localize.Error("api.the_type_of_alarm_is_invalid")
	}
}

func checkResourceTarget(ctx context.Context, targetID string, threshold float64) (string, string, error) {
	switch {
	case targetID == "cpu":
		vals, err := cpu.PercentWithContext(ctx, 500*time.Millisecond, false)
		if err != nil || len(vals) == 0 {
			return localize.Encode(localize.New("alert.target.cpu")), "", localize.Error("alert.cpu_read")
		}
		if vals[0] >= threshold {
			return localize.Encode(localize.New("alert.target.cpu")), localize.Encode(localize.New("alert.problem.resource", localize.New("alert.target.cpu"), fmt.Sprintf("%.1f", vals[0]), fmt.Sprintf("%.1f", threshold))), nil
		}
		return localize.Encode(localize.New("alert.target.cpu")), "", nil
	case targetID == "memory":
		vm, err := mem.VirtualMemoryWithContext(ctx)
		if err != nil {
			return localize.Encode(localize.New("alert.target.memory")), "", localize.Error("alert.memory_read")
		}
		if vm.UsedPercent >= threshold {
			return localize.Encode(localize.New("alert.target.memory")), localize.Encode(localize.New("alert.problem.resource", localize.New("alert.target.memory"), fmt.Sprintf("%.1f", vm.UsedPercent), fmt.Sprintf("%.1f", threshold))), nil
		}
		return localize.Encode(localize.New("alert.target.memory")), "", nil
	case targetID == "load":
		avg, err := load.AvgWithContext(ctx)
		if err != nil {
			return localize.Encode(localize.New("alert.target.load")), "", localize.Error("alert.load_read")
		}
		if avg.Load1 >= threshold {
			return localize.Encode(localize.New("alert.target.load")), localize.Encode(localize.New("alert.problem.load", fmt.Sprintf("%.2f", avg.Load1), fmt.Sprintf("%.2f", threshold))), nil
		}
		return localize.Encode(localize.New("alert.target.load")), "", nil
	case strings.HasPrefix(targetID, "disk:"):
		mount := strings.TrimPrefix(targetID, "disk:")
		usage, err := disk.UsageWithContext(ctx, mount)
		if err != nil {
			return localize.Encode(localize.New("alert.target.disk", mount)), "", localize.Error("alert.disk_read", mount)
		}
		label := localize.Encode(localize.New("alert.target.disk", mount))
		if usage.UsedPercent >= threshold {
			return label, localize.Encode(localize.New("alert.problem.resource", localize.New("alert.target.disk_usage", mount), fmt.Sprintf("%.1f", usage.UsedPercent), fmt.Sprintf("%.1f", threshold))), nil
		}
		return label, "", nil
	default:
		return "", "", localize.Error("error.please_select_a_valid_informant")
	}
}

func checkDockerTarget(ctx context.Context, targetID string) (string, string, error) {
	bin, err := executor.LookPath("docker")
	if err != nil {
		return targetID, "", localize.Error("alert.docker_missing")
	}
	if targetID == "all" {
		res, err := executor.Run(ctx, 10*time.Second, bin, "ps", "-a", "--format", "{{.Names}}\t{{.State}}\t{{.Status}}")
		if err != nil {
			return localize.Encode(localize.New("alert.target.containers")), "", localize.Error("alert.containers_read")
		}
		var bad []string
		for line := range strings.SplitSeq(res.Stdout, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			parts := strings.Split(line, "\t")
			if len(parts) < 3 {
				continue
			}
			cName, state, status := parts[0], strings.ToLower(parts[1]), parts[2]
			lowerStatus := strings.ToLower(status)
			if state == "dead" || state == "restarting" || strings.Contains(lowerStatus, "unhealthy") ||
				(state == "exited" && !strings.Contains(lowerStatus, "exited (0)")) {
				bad = append(bad, fmt.Sprintf("%s (%s)", cName, status))
			}
		}
		if len(bad) > 0 {
			return localize.Encode(localize.New("alert.target.containers")), localize.Encode(localize.New("alert.problem.containers_unhealthy", strings.Join(bad, ", "))), nil
		}
		return localize.Encode(localize.New("alert.target.containers")), "", nil
	}
	res, err := executor.Run(ctx, 10*time.Second, bin, "inspect", "--format", "{{.State.Status}}\t{{.State.OOMKilled}}\t{{if .State.Health}}{{.State.Health.Status}}{{end}}", "--", targetID)
	if err != nil {
		return targetID, localize.Encode(localize.New("alert.problem.container_unavailable", targetID)), nil
	}
	parts := strings.Split(strings.TrimSpace(res.Stdout), "\t")
	state := ""
	oom := ""
	health := ""
	if len(parts) > 0 {
		state = strings.ToLower(strings.TrimSpace(parts[0]))
	}
	if len(parts) > 1 {
		oom = strings.ToLower(strings.TrimSpace(parts[1]))
	}
	if len(parts) > 2 {
		health = strings.ToLower(strings.TrimSpace(parts[2]))
	}
	if state != "running" {
		if oom == "true" {
			return targetID, localize.Encode(localize.New("alert.problem.container_oom", targetID)), nil
		}
		return targetID, localize.Encode(localize.New("alert.problem.container_state", targetID, state)), nil
	}
	if health == "unhealthy" {
		return targetID, localize.Encode(localize.New("alert.problem.container_health", targetID)), nil
	}
	return targetID, "", nil
}

func checkPortOrProcessTarget(ctx context.Context, targetID string) (string, string, error) {
	if procName, ok := strings.CutPrefix(targetID, "proc:"); ok {
		procName = strings.TrimSpace(procName)
		if procName == "" {
			return "", "", localize.Error("error.please_select_a_valid_informant")
		}
		label := localize.Encode(localize.New("alert.target.process", procName))
		procs, err := process.ProcessesWithContext(ctx)
		if err != nil {
			return label, "", localize.Error("alert.processes_read")
		}
		for _, p := range procs {
			if n, err := p.NameWithContext(ctx); err == nil && strings.EqualFold(strings.TrimSpace(n), procName) {
				return label, "", nil
			}
		}
		return label, localize.Encode(localize.New("alert.problem.process_stopped", procName)), nil
	}
	rawPort := strings.TrimPrefix(targetID, "tcp:")
	port, err := strconv.Atoi(strings.TrimSpace(rawPort))
	if err != nil || port < 1 || port > 65535 {
		return "", "", localize.Error("error.please_select_a_valid_informant")
	}
	label := localize.Encode(localize.New("alert.target.port", port))
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	for _, host := range []string{"127.0.0.1", "::1"} {
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			_ = conn.Close()
			return label, "", nil
		}
	}
	return label, localize.Encode(localize.New("alert.problem.port_unresponsive", localize.StoredArgument(label))), nil
}

func checkBandwidthTarget(ctx context.Context, targetID string, threshold float64) (string, string, error) {
	perNIC := targetID != "all"
	s1, err := gopsnet.IOCountersWithContext(ctx, perNIC)
	if err != nil {
		return targetID, "", localize.Error("alert.network_read")
	}
	timer := time.NewTimer(time.Second)
	select {
	case <-ctx.Done():
		timer.Stop()
		return targetID, "", ctx.Err()
	case <-timer.C:
	}
	s2, err := gopsnet.IOCountersWithContext(ctx, perNIC)
	if err != nil {
		return targetID, "", localize.Error("alert.network_read")
	}
	find := func(list []gopsnet.IOCountersStat) (uint64, uint64, bool) {
		if !perNIC {
			if len(list) == 0 {
				return 0, 0, false
			}
			return list[0].BytesRecv, list[0].BytesSent, true
		}
		for _, item := range list {
			if item.Name == targetID {
				return item.BytesRecv, item.BytesSent, true
			}
		}
		return 0, 0, false
	}
	r1, t1, ok1 := find(s1)
	r2, t2, ok2 := find(s2)
	if !ok1 || !ok2 {
		return targetID, "", localize.Error("alert.interface_missing", targetID)
	}
	var rxBytes, txBytes uint64
	if r2 >= r1 {
		rxBytes = r2 - r1
	}
	if t2 >= t1 {
		txBytes = t2 - t1
	}
	rxMB := float64(rxBytes) / (1024 * 1024)
	txMB := float64(txBytes) / (1024 * 1024)
	label := localize.Encode(localize.New("alert.target.interfaces"))
	if perNIC {
		label = localize.Encode(localize.New("alert.target.interface", targetID))
	}
	if rxMB >= threshold || txMB >= threshold {
		return label, localize.Encode(localize.New("alert.problem.bandwidth", localize.StoredArgument(label), fmt.Sprintf("%.2f", rxMB), fmt.Sprintf("%.2f", txMB), fmt.Sprintf("%.2f", threshold))), nil
	}
	return label, "", nil
}

var sshFailedIPPattern = regexp.MustCompile(`(?:^|\s)Failed \S+ for (?:invalid user )?\S+ from (\S+) port \d+`)

func checkSSHBruteForceTarget(ctx context.Context, threshold float64) (string, string, error) {
	label := localize.Encode(localize.New("alert.target.ssh_bruteforce"))
	journalctl, err := executor.LookPath("journalctl")
	if err != nil {
		return label, "", nil
	}
	res, err := executor.Run(ctx, 10*time.Second, journalctl,
		"--identifier=sshd", "--identifier=sshd-session",
		"--since", "10 minutes ago", "--lines=1000", "--no-pager", "--output=cat")
	if err != nil {
		return label, "", nil
	}
	total := 0
	counts := map[string]int{}
	for line := range strings.SplitSeq(res.Stdout, "\n") {
		if m := sshFailedIPPattern.FindStringSubmatch(line); len(m) == 2 {
			total++
			counts[m[1]]++
		}
	}
	limit := int(threshold)
	if limit < 1 {
		limit = 10
	}
	if total >= limit {
		type ipCount struct {
			ip string
			n  int
		}
		top := make([]ipCount, 0, len(counts))
		for ip, n := range counts {
			top = append(top, ipCount{ip: ip, n: n})
		}
		slices.SortFunc(top, func(a, b ipCount) int {
			if b.n != a.n {
				return b.n - a.n
			}
			return strings.Compare(a.ip, b.ip)
		})
		if len(top) > 5 {
			top = top[:5]
		}
		parts := make([]string, 0, len(top))
		for _, item := range top {
			parts = append(parts, fmt.Sprintf("%s(%d)", item.ip, item.n))
		}
		return label, localize.Encode(localize.New("alert.problem.ssh_bruteforce", total, limit, strings.Join(parts, ", "))), nil
	}
	return label, "", nil
}
