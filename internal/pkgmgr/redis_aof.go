package pkgmgr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func redisAOFEnabled(content string) bool {
	enabled := false
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.EqualFold(fields[0], "appendonly") {
			enabled = strings.EqualFold(strings.Trim(fields[1], "\"'"), "yes")
		}
	}
	return enabled
}

func redisRDBDisabled(content string) bool {
	disabled := false
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "save") {
			disabled = len(fields) == 2 && (fields[1] == "\"\"" || fields[1] == "''")
		}
	}
	return disabled
}

// 仅跟踪会改变持久化语义的指令，其他旧配置仍可照常编辑。
func redisPersistenceDirectives(content string) (hasInclude bool, relevant string, dbfilename string) {
	dbfilename = "dump.rdb"
	var directives strings.Builder
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "include":
			hasInclude = true
		case "dbfilename":
			dbfilename = strings.Trim(fields[1], "\"'")
		case "appendonly", "save", "dir", "appendfilename", "appenddirname", "shutdown-on-sigterm":
		default:
			continue
		}
		directives.WriteString(strings.Join(fields, " "))
		directives.WriteByte('\n')
	}
	return hasInclude, directives.String(), dbfilename
}

func RedisConfigHasIncludes(content string) bool {
	hasInclude, _, _ := redisPersistenceDirectives(content)
	return hasInclude
}

func (m *Manager) redisConfigCLI(containerID string) func(context.Context, ...string) (string, error) {
	return func(ctx context.Context, args ...string) (string, error) {
		cmd := []string{"exec", containerID, "sh", "-ec",
			`REDISCLI_AUTH="$(cat /run/ezpanel-password)" exec redis-cli --raw -e "$@"`, "redis-cli"}
		result, err := m.docker(ctx, 10*time.Second, append(cmd, args...)...)
		return strings.ReplaceAll(result.Stdout, "\r\n", "\n"), err
	}
}

func (m *Manager) applyRedisAOF(ctx context.Context, instance string, enabled bool) error {
	row, err := m.DatabaseInstance(ctx, "redis", instance)
	if err != nil {
		return err
	}
	if !row.Running {
		return errors.New("请先启动 Redis，再切换 AOF 持久化")
	}
	run := m.redisConfigCLI(row.ContainerID)
	current, err := run(ctx, "CONFIG", "GET", "appendonly")
	if err != nil {
		return err
	}
	wasEnabled := strings.TrimSpace(current) == "appendonly\nyes"
	value := "no"
	if enabled {
		value = "yes"
	}
	if wasEnabled != enabled {
		if _, err := run(ctx, "CONFIG", "SET", "appendonly", value); err != nil {
			return err
		}
	}
	if !enabled {
		return nil
	}
	// 用运行中的数据生成 AOF，确认重写完成后才保存启动配置。
	wait, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		info, err := run(wait, "INFO", "persistence")
		if err == nil && strings.Contains(info, "aof_rewrite_in_progress:0\n") &&
			strings.Contains(info, "aof_rewrite_scheduled:0\n") {
			if strings.Contains(info, "aof_last_bgrewrite_status:ok\n") {
				return nil
			}
			err = errors.New("Redis AOF 重写失败")
		}
		if err == nil {
			select {
			case <-ticker.C:
				continue
			case <-wait.Done():
				err = wait.Err()
			}
		}
		if !wasEnabled {
			_, rollback := run(context.WithoutCancel(ctx), "CONFIG", "SET", "appendonly", "no")
			err = errors.Join(err, rollback)
		}
		return err
	}
}

// Redis 正常退出时在停止写入后保存 RDB。保持容器停止直到发布新配置。
func (m *Manager) switchRedisToRDB(ctx context.Context, instance, candidate string, publish func() error) error {
	if redisRDBDisabled(candidate) {
		return errors.New("关闭 AOF 前请在启动配置中保留 RDB 自动快照")
	}
	row, err := m.DatabaseInstance(ctx, "redis", instance)
	if err != nil {
		return err
	}
	if !row.Running {
		return errors.New("请启动 Redis 后再切换到 RDB，以便安全生成关机快照")
	}
	info, exists, err := m.inspectContainer(ctx, row.ContainerID)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("Redis 容器已变化，请刷新后重试")
	}
	run := m.redisConfigCLI(row.ContainerID)
	_, _, filename := redisPersistenceDirectives(candidate)
	for _, setting := range []struct{ key, value string }{{"dir", "/data"}, {"dbfilename", filename}, {"save", ""}, {"shutdown-on-sigterm", ""}} {
		out, err := run(ctx, "CONFIG", "GET", setting.key)
		if err != nil {
			return err
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		value := ""
		if len(lines) == 2 && lines[0] == setting.key {
			value = lines[1]
		}
		switch setting.key {
		case "save":
			if value == "" {
				return errors.New("当前 Redis 未启用 RDB 自动快照，请先配置并启用，再关闭 AOF")
			}
		case "shutdown-on-sigterm":
			if strings.Contains(value, "nosave") {
				return errors.New("当前 Redis 不会在停止时保存 RDB，请先清除 shutdown-on-sigterm nosave")
			}
		default:
			if value != setting.value {
				return errors.New("运行中 Redis 的快照位置与启动配置不一致，请先对齐后再关闭 AOF")
			}
		}
	}
	var snapshot string
	for _, mount := range info.Mounts {
		if mount.Destination == "/data" {
			snapshot = filepath.Join(mount.Source, filename)
			break
		}
	}
	if snapshot == "" || filepath.Base(filename) != filename || filename == "." {
		return errors.New("无法确认 Redis 快照的持久化路径")
	}
	configDir, err := os.Open(filepath.Dir(row.ConfigPath))
	if err != nil {
		return err
	}
	defer configDir.Close()
	before, err := os.Stat(snapshot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// 停止阶段允许 Redis 完成保存，Docker 超时后也不能强杀。
	recovery := context.WithoutCancel(ctx)
	if _, err := m.docker(recovery, 2*time.Minute, "stop", "--timeout=-1", info.ID); err != nil {
		return err
	}
	restartOriginal := func(cause error) error {
		_, startErr := m.docker(recovery, 30*time.Second, "start", info.ID)
		return errors.Join(cause, startErr)
	}
	stopped, exists, err := m.inspectContainer(recovery, info.ID)
	if err != nil || !exists || stopped.State.Running || stopped.State.ExitCode != 0 {
		return restartOriginal(errors.Join(errors.New("无法确认 Redis 已正常退出，保留原持久化配置"), err))
	}
	after, err := os.Stat(snapshot)
	if err != nil || !after.Mode().IsRegular() || (before != nil && os.SameFile(before, after)) {
		return restartOriginal(errors.Join(errors.New("未发现 Redis 关机时生成的新 RDB 快照，保留原持久化配置"), err))
	}
	if err := publish(); err != nil {
		return restartOriginal(err)
	}
	if err := configDir.Sync(); err != nil {
		return errors.Join(errors.New("Redis 已停止，请确认 RDB 启动配置落盘后再启动"), err)
	}
	if applied, err := m.applyLegacyDatabaseConfig(recovery, "redis", instance, row.ContainerHost, stopped); applied || err != nil {
		return err
	}
	_, err = m.docker(recovery, 30*time.Second, "start", stopped.ID)
	return err
}
