package alerts

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/load"
	gopsnet "github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/mem"
	"github.com/shirou/gopsutil/v3/process"
)

func (m *Module) extendedTargets(ctx context.Context, kind string) ([]target, error) {
	switch kind {
	case "resource":
		rows := []target{
			{ID: "cpu", Name: "CPU 使用率 (%)"},
			{ID: "memory", Name: "内存使用率 (%)"},
			{ID: "load", Name: "系统 1 分钟负载"},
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
				rows = append(rows, target{ID: "disk:" + mp, Name: "磁盘使用率 · " + mp + " (%)"})
			}
		}
		return rows, nil
	case "docker":
		rows := []target{{ID: "all", Name: "全部 Docker 容器"}}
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
		rows := []target{{ID: "all", Name: "全部网卡总带宽 (MB/s)"}}
		if stats, err := gopsnet.IOCountersWithContext(ctx, true); err == nil {
			for _, s := range stats {
				if s.Name == "" || s.Name == "lo" || strings.HasPrefix(s.Name, "lo") {
					continue
				}
				rows = append(rows, target{ID: s.Name, Name: s.Name + " (MB/s)"})
			}
		}
		return rows, nil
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
	default:
		return "", "", localize.Error("api.the_type_of_alarm_is_invalid")
	}
}

func checkResourceTarget(ctx context.Context, targetID string, threshold float64) (string, string, error) {
	switch {
	case targetID == "cpu":
		vals, err := cpu.PercentWithContext(ctx, 500*time.Millisecond, false)
		if err != nil || len(vals) == 0 {
			return "CPU 使用率", "", fmt.Errorf("无法读取 CPU 使用率")
		}
		if vals[0] >= threshold {
			return "CPU 使用率", fmt.Sprintf("CPU 使用率当前为 %.1f%%，已超过阈值 %.1f%%", vals[0], threshold), nil
		}
		return "CPU 使用率", "", nil
	case targetID == "memory":
		vm, err := mem.VirtualMemoryWithContext(ctx)
		if err != nil {
			return "内存使用率", "", fmt.Errorf("无法读取内存使用率")
		}
		if vm.UsedPercent >= threshold {
			return "内存使用率", fmt.Sprintf("内存使用率当前为 %.1f%%，已超过阈值 %.1f%%", vm.UsedPercent, threshold), nil
		}
		return "内存使用率", "", nil
	case targetID == "load":
		avg, err := load.AvgWithContext(ctx)
		if err != nil {
			return "系统 1 分钟负载", "", fmt.Errorf("无法读取系统负载")
		}
		if avg.Load1 >= threshold {
			return "系统 1 分钟负载", fmt.Sprintf("系统 1 分钟负载当前为 %.2f，已超过阈值 %.2f", avg.Load1, threshold), nil
		}
		return "系统 1 分钟负载", "", nil
	case strings.HasPrefix(targetID, "disk:"):
		mount := strings.TrimPrefix(targetID, "disk:")
		usage, err := disk.UsageWithContext(ctx, mount)
		if err != nil {
			return "磁盘 " + mount, "", fmt.Errorf("无法读取磁盘 %s 使用率", mount)
		}
		label := "磁盘 " + mount
		if usage.UsedPercent >= threshold {
			return label, fmt.Sprintf("%s 使用率当前为 %.1f%%，已超过阈值 %.1f%%", label, usage.UsedPercent, threshold), nil
		}
		return label, "", nil
	default:
		return "", "", localize.Error("error.please_select_a_valid_informant")
	}
}

func checkDockerTarget(ctx context.Context, targetID string) (string, string, error) {
	bin, err := executor.LookPath("docker")
	if err != nil {
		return targetID, "", fmt.Errorf("未安装 Docker")
	}
	if targetID == "all" {
		res, err := executor.Run(ctx, 10*time.Second, bin, "ps", "-a", "--format", "{{.Names}}\t{{.State}}\t{{.Status}}")
		if err != nil {
			return "全部 Docker 容器", "", fmt.Errorf("无法读取 Docker 容器列表")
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
			return "全部 Docker 容器", "检测到异常容器：" + strings.Join(bad, "；"), nil
		}
		return "全部 Docker 容器", "", nil
	}
	res, err := executor.Run(ctx, 10*time.Second, bin, "inspect", "--format", "{{.State.Status}}\t{{.State.OOMKilled}}\t{{if .State.Health}}{{.State.Health.Status}}{{end}}", "--", targetID)
	if err != nil {
		return targetID, fmt.Sprintf("Docker 容器 %s 不存在或无法读取状态", targetID), nil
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
			return targetID, fmt.Sprintf("Docker 容器 %s 已停止运行（触发 OOMKilled）", targetID), nil
		}
		return targetID, fmt.Sprintf("Docker 容器 %s 当前状态异常：%s", targetID, state), nil
	}
	if health == "unhealthy" {
		return targetID, fmt.Sprintf("Docker 容器 %s 健康检查异常（unhealthy）", targetID), nil
	}
	return targetID, "", nil
}

func checkPortOrProcessTarget(ctx context.Context, targetID string) (string, string, error) {
	if procName, ok := strings.CutPrefix(targetID, "proc:"); ok {
		procName = strings.TrimSpace(procName)
		if procName == "" {
			return "", "", localize.Error("error.please_select_a_valid_informant")
		}
		label := "进程 " + procName
		procs, err := process.ProcessesWithContext(ctx)
		if err != nil {
			return label, "", fmt.Errorf("无法读取进程列表")
		}
		for _, p := range procs {
			if n, err := p.NameWithContext(ctx); err == nil && strings.EqualFold(strings.TrimSpace(n), procName) {
				return label, "", nil
			}
		}
		return label, fmt.Sprintf("进程 %s 未运行", procName), nil
	}
	rawPort := strings.TrimPrefix(targetID, "tcp:")
	port, err := strconv.Atoi(strings.TrimSpace(rawPort))
	if err != nil || port < 1 || port > 65535 {
		return "", "", localize.Error("error.please_select_a_valid_informant")
	}
	label := fmt.Sprintf("TCP 端口 %d", port)
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	for _, host := range []string{"127.0.0.1", "::1"} {
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			_ = conn.Close()
			return label, "", nil
		}
	}
	return label, fmt.Sprintf("本地 %s 监听无响应", label), nil
}

func checkBandwidthTarget(ctx context.Context, targetID string, threshold float64) (string, string, error) {
	perNIC := targetID != "all"
	s1, err := gopsnet.IOCountersWithContext(ctx, perNIC)
	if err != nil {
		return targetID, "", fmt.Errorf("无法读取网卡流量")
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
		return targetID, "", fmt.Errorf("无法读取网卡流量")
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
		return targetID, "", fmt.Errorf("未找到网卡 %s", targetID)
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
	label := "全部网卡"
	if perNIC {
		label = "网卡 " + targetID
	}
	if rxMB >= threshold || txMB >= threshold {
		return label, fmt.Sprintf("%s 当前带宽 入站 %.2f MB/s / 出站 %.2f MB/s，已超过阈值 %.2f MB/s", label, rxMB, txMB, threshold), nil
	}
	return label, "", nil
}
