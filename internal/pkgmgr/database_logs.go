package pkgmgr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/logview"
)

func (m *Manager) DatabaseInstanceLog(ctx context.Context, id string, row DatabaseInstance, path string) (logview.Text, error) {
	if path == "" || path == "stderr" {
		result, err := m.ReadContainerLog(ctx, row.ContainerID)
		body := result.Stdout + result.Stderr
		return logview.Text{Path: localize.InContext(ctx).Render(localize.New("database.logs.container")), Content: strings.ToValidUTF8(body, "�"), Size: int64(len(body)), Truncated: result.Truncated}, err
	}
	if local := m.mountedDatabaseLogPath(id, row, path); local != "" {
		out, err := logview.ReadRecent(local, logview.DefaultRecentAge, logview.DefaultRecentMaxBytes)
		out.Clearable = false
		return out, err
	}
	if !row.Running {
		return logview.Text{Path: path}, localize.Error("error.instance_stopped_read_container_log_file_after")
	}
	result, err := m.docker(ctx, 8*time.Second, "exec", row.ContainerID, "sh", "-c",
		`if [ -f "$1" ]; then tail -c 262144 -- "$1"; fi`, "log", path)
	return logview.Text{Path: path, Content: strings.ToValidUTF8(result.Stdout, "�"), Size: int64(len(result.Stdout)), Truncated: len(result.Stdout) == 262144}, err
}

func (m *Manager) MySQLErrorLog(ctx context.Context, row DatabaseInstance, clear bool) (logview.Text, error) {
	logPath := filepath.Join(m.layout().AppInstanceLogDir("mysql", row.ID), "error.log")
	if clear {
		return logview.Text{}, logview.Clear(logPath)
	}
	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		return m.DatabaseInstanceLog(ctx, "mysql", row, "")
	}
	return logview.ReadRecent(logPath, logview.DefaultRecentAge, logview.DefaultRecentMaxBytes)
}

func (m *Manager) MongoInstanceLogPath(ctx context.Context, row DatabaseInstance) string {
	result, err := m.docker(ctx, 5*time.Second, "exec", row.ContainerID, "cat", databaseConfigurations["mongodb"].mount)
	if err != nil {
		return ""
	}
	return mongoOptionValues(result.Stdout)["logPath"]
}
