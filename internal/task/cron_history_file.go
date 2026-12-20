package task

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	defaultCronHistoryLimit = 200
	maxNonCronTaskRows      = 500
)

// cronHistoryRecord 用于 JSONL 持久化，显式保留 store.Task 中标记为 json:"-" 的日志定位字段，
// 避免归档后读不到执行日志。
type cronHistoryRecord struct {
	store.Task
	LogPath  string `json:"logPath,omitempty"`
	LogStart int64  `json:"logStart,omitempty"`
	LogSize  *int64 `json:"logSize,omitempty"`
}

func toCronHistoryRecord(row store.Task) cronHistoryRecord {
	return cronHistoryRecord{
		Task:     row,
		LogPath:  row.LogPath,
		LogStart: row.LogStart,
		LogSize:  row.LogSize,
	}
}

func (r cronHistoryRecord) toTask() store.Task {
	t := r.Task
	t.LogPath = r.LogPath
	t.LogStart = r.LogStart
	t.LogSize = r.LogSize
	return t
}

func countFileLines(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	buf := make([]byte, 32<<10)
	count := 0
	for {
		n, err := f.Read(buf)
		if n > 0 {
			count += bytes.Count(buf[:n], []byte{'\n'})
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return count
		}
	}
	return count
}

func (m *Manager) cronHistoryPath(cronJobID string) string {
	return filepath.Join(m.cfg.DataDir(), "cron-history", cronJobID+".jsonl")
}

func (m *Manager) readCronHistoryFile(cronJobID string) []store.Task {
	path := m.cronHistoryPath(cronJobID)
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var rows []store.Task
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64<<10), 2<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item cronHistoryRecord
		if json.Unmarshal([]byte(line), &item) == nil && item.ID != "" {
			rows = append(rows, item.toTask())
		}
	}
	return rows
}

func (m *Manager) rewriteCronHistoryFile(cronJobID string, rows []store.Task) error {
	path := m.cronHistoryPath(cronJobID)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cron-history-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	_ = tmp.Chmod(0600)
	w := bufio.NewWriter(tmp)
	for _, item := range rows {
		raw, err := json.Marshal(toCronHistoryRecord(item))
		if err != nil {
			continue
		}
		_, _ = w.Write(raw)
		_ = w.WriteByte('\n')
	}
	if err := w.Flush(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func (m *Manager) archiveCronRun(row store.Task, maxKeep int) error {
	if row.CronJobID == nil || *row.CronJobID == "" {
		return nil
	}
	if maxKeep <= 0 {
		maxKeep = defaultCronHistoryLimit
	}
	cronID := *row.CronJobID
	// 归档文件只保留元数据，大体积 Result 不写入历史索引。
	row.Result = nil

	m.historyMu.Lock()
	defer m.historyMu.Unlock()

	path := m.cronHistoryPath(cronID)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	raw, err := json.Marshal(toCronHistoryRecord(row))
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(raw, '\n'))
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}

	if countFileLines(path) > maxKeep+40 {
		existing := m.readCronHistoryFile(cronID)
		if len(existing) > maxKeep {
			trimmed := existing[len(existing)-maxKeep:]
			_ = m.rewriteCronHistoryFile(cronID, trimmed)
		}
	}
	return nil
}

// ListCronRuns 合并数据库中的运行中/历史遗留记录与 JSONL 归档记录，按时间倒序返回。
func (m *Manager) ListCronRuns(cronJobID string) ([]store.Task, error) {
	var dbRows []store.Task
	if err := m.db.Model(&store.Task{}).Omit("result").Where("cron_job_id = ?", cronJobID).Order("started_at DESC, id DESC").Find(&dbRows).Error; err != nil {
		return nil, err
	}
	m.historyMu.Lock()
	fileRows := m.readCronHistoryFile(cronJobID)
	m.historyMu.Unlock()

	seen := make(map[string]struct{}, len(dbRows)+len(fileRows))
	merged := make([]store.Task, 0, len(dbRows)+len(fileRows))
	for _, r := range dbRows {
		if _, ok := seen[r.ID]; ok {
			continue
		}
		seen[r.ID] = struct{}{}
		merged = append(merged, r)
	}
	for i := len(fileRows) - 1; i >= 0; i-- {
		r := fileRows[i]
		if _, ok := seen[r.ID]; ok {
			continue
		}
		seen[r.ID] = struct{}{}
		merged = append(merged, r)
	}
	slices.SortFunc(merged, func(a, b store.Task) int {
		if a.StartedAt.After(b.StartedAt) {
			return -1
		}
		if a.StartedAt.Before(b.StartedAt) {
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})
	return merged, nil
}

// FindCronRun 查找单条计划任务运行记录（runID 为空时返回最新一条）。
func (m *Manager) FindCronRun(cronJobID, runID string) (store.Task, error) {
	rows, err := m.ListCronRuns(cronJobID)
	if err != nil {
		return store.Task{}, err
	}
	if len(rows) == 0 {
		return store.Task{}, gorm.ErrRecordNotFound
	}
	if runID == "" {
		return rows[0], nil
	}
	for _, r := range rows {
		if r.ID == runID {
			return r, nil
		}
	}
	return store.Task{}, gorm.ErrRecordNotFound
}

// ClearCronHistory 删除指定计划任务的 JSONL 历史归档文件。
func (m *Manager) ClearCronHistory(cronJobID string) error {
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	err := os.Remove(m.cronHistoryPath(cronJobID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (m *Manager) findArchivedTaskByID(taskID string) (store.Task, bool) {
	if taskID == "" {
		return store.Task{}, false
	}
	dir := filepath.Join(m.cfg.DataDir(), "cron-history")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return store.Task{}, false
	}
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		cronID := strings.TrimSuffix(entry.Name(), ".jsonl")
		rows := m.readCronHistoryFile(cronID)
		for i := len(rows) - 1; i >= 0; i-- {
			if rows[i].ID == taskID {
				return rows[i], true
			}
		}
	}
	return store.Task{}, false
}

// RenderDetail 输出指定任务记录与日志分页，支持已归档到文件的计划任务。
func (m *Manager) RenderDetail(c *gin.Context, row store.Task) {
	offset, limit := 0, 200
	for _, p := range []struct {
		key      string
		dst      *int
		min, max int
	}{{"offset", &offset, 0, int(^uint(0) >> 1)}, {"limit", &limit, 1, 1000}} {
		if s, ok := c.GetQuery(p.key); ok {
			v, e := strconv.Atoi(s)
			if e != nil || v < p.min || v > p.max {
				response.FailEvent(c, response.Invalid, "api.invalid_log_tab_parameter")
				return
			}
			*p.dst = v
		}
	}
	locale := localize.FromRequest(c.Request)
	logs, next, e := m.readLogs(row, offset, limit, locale)
	if e != nil {
		response.FailEvent(c, response.System, "api.could_not_read_task_logs")
		return
	}
	v := view(row, locale)
	v["logs"] = logs
	v["nextOffset"] = next
	response.OK(c, v)
}

func (m *Manager) pruneNonCronTasks() {
	var count int64
	if m.db.Model(&store.Task{}).Where("cron_job_id IS NULL AND status <> ?", "running").Count(&count).Error != nil || count <= maxNonCronTaskRows+50 {
		return
	}
	var old []store.Task
	if m.db.Select("id", "log_path").Where("cron_job_id IS NULL AND status <> ?", "running").
		Order("started_at DESC, id DESC").Offset(maxNonCronTaskRows).Limit(200).Find(&old).Error != nil || len(old) == 0 {
		return
	}
	ids := make([]string, 0, len(old))
	for _, r := range old {
		ids = append(ids, r.ID)
	}
	if m.db.Where("id IN ?", ids).Delete(&store.Task{}).Error == nil {
		for _, r := range old {
			if r.LogPath != "" {
				_ = m.CleanupLogFile(r.LogPath)
			}
		}
	}
}
