package cron

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/eventstream"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (m *Module) runs(c *gin.Context) {
	if _, e := m.row(c.Param("id")); e != nil {
		failure(c, e)
		return
	}
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	allRows, err := m.tasks.ListCronRuns(c.Param("id"))
	if err != nil {
		failure(c, localize.Error("error.failed_to_execute_history_reading"))
		return
	}
	total := int64(len(allRows))
	start := (page - 1) * size
	var rows []store.Task
	if start < len(allRows) {
		end := min(start+size, len(allRows))
		rows = allRows[start:end]
	}
	out := make([]map[string]any, 0, len(rows))
	locale := localize.FromRequest(c.Request)
	for _, r := range rows {
		v := task.Summary(r, locale)
		v["runId"] = r.ID
		out = append(out, v)
	}
	response.OK(c, gin.H{"list": out, "total": total})
}
func (m *Module) logs(c *gin.Context) {
	if _, e := m.row(c.Param("id")); e != nil {
		failure(c, e)
		return
	}
	r, e := m.tasks.FindCronRun(c.Param("id"), c.Query("runId"))
	if errors.Is(e, gorm.ErrRecordNotFound) {
		response.OK(c, nil)
		return
	}
	if e != nil {
		failure(c, localize.Error("error.execution_record_reading_failed"))
		return
	}
	m.tasks.RenderDetail(c, r)
}

type cronLogView struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Log       string `json:"log"`
	Truncated bool   `json:"truncated"`
	LocalPath string `json:"localPath"`
	Running   bool   `json:"running"`
	Cursor    string `json:"cursor,omitempty"`
	Append    bool   `json:"append,omitempty"`
}

func logViewCursor(log string) string {
	return fmt.Sprintf("%d.%x", len(log), sha256.Sum256([]byte(log)))
}

func (m *Module) logView(c *gin.Context) {
	isStream := c.FullPath() == "/api/crons/:id/log-view/stream"
	var changes <-chan struct{}
	if isStream {
		var unsubscribe func()
		changes, unsubscribe = m.tasks.WatchCron(c.Param("id"))
		defer unsubscribe()
	}
	job, err := m.row(c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	var startBound, endBound time.Time
	if from, to := c.Query("from"), c.Query("to"); from != "" || to != "" {
		start, startErr := time.ParseInLocation(time.DateOnly, from, m.location)
		end, endErr := time.ParseInLocation(time.DateOnly, to, m.location)
		if startErr != nil || endErr != nil || end.Before(start) {
			response.FailEvent(c, response.Invalid, "api.date_range_invalid")
			return
		}
		startBound, endBound = start.UTC(), end.AddDate(0, 0, 1).UTC()
	} else {
		switch days := c.DefaultQuery("days", "1"); days {
		case "1":
			startBound = time.Now().UTC().Add(-24 * time.Hour)
		case "3", "7", "30":
			n, _ := strconv.Atoi(days)
			startBound = time.Now().UTC().AddDate(0, 0, -n)
		case "0":
		default:
			response.FailEvent(c, response.Invalid, "api.date_range_invalid")
			return
		}
	}
	view, err := m.readLogView(job, startBound, endBound)
	if err != nil {
		failure(c, err)
		return
	}
	locale := localize.FromRequest(c.Request)
	view.Log = locale.ReadLog(view.Log)
	if !isStream {
		view.Cursor = logViewCursor(view.Log)
		cursor := c.Query("cursor")
		length, _, _ := strings.Cut(cursor, ".")
		offset, err := strconv.Atoi(length)
		// 清空日志或截断历史后，旧游标无法匹配时返回新的完整快照。
		if err == nil && offset >= 0 && offset <= len(view.Log) &&
			(cursor == view.Cursor || cursor == logViewCursor(view.Log[:offset])) {
			view.Log = view.Log[offset:]
			view.Append = true
		}
		c.Header("Cache-Control", "no-store")
		response.OK(c, view)
		return
	}
	first := true
	eventstream.ServeModule(c, m.auth, m.Name(), m.tasks.Done(), changes, func(s eventstream.Stream) bool {
		if first {
			first = false
			return s.Send("snapshot", "", view)
		}
		job, err := m.row(job.ID)
		if err != nil {
			s.Send("stream-error", "", localize.New("api.could_not_read_the_scheduled_task"))
			return false
		}
		next, err := m.readLogView(job, startBound, endBound)
		if err != nil {
			s.Send("stream-error", "", localize.New("api.could_not_read_task_logs"))
			return false
		}
		next.Log = locale.ReadLog(next.Log)
		if next == view {
			return true
		}
		event, payload := "snapshot", next
		if strings.HasPrefix(next.Log, view.Log) {
			event, payload.Log = "append", next.Log[len(view.Log):]
		}
		view = next
		return s.Send(event, "", payload)
	})
}

func (m *Module) readLogView(job store.CronJob, startBound, endBound time.Time) (cronLogView, error) {
	allRows, err := m.tasks.ListCronRuns(job.ID)
	if err != nil {
		return cronLogView{}, err
	}
	rows := make([]store.Task, 0, len(allRows))
	for _, r := range allRows {
		if !startBound.IsZero() && r.StartedAt.Before(startBound) {
			continue
		}
		if !endBound.IsZero() && !r.StartedAt.Before(endBound) {
			continue
		}
		rows = append(rows, r)
	}
	truncated := false
	blocks := make([]string, 0, len(rows))
	for _, row := range rows {
		log, err := task.ReadLogTail(row, math.MaxInt64)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if errors.Is(err, task.ErrLogTrimmed) {
			truncated = true
			break
		}
		if err != nil {
			return cronLogView{}, localize.Error("error.could_not_read_task_logs")
		}
		if log.Content != "" {
			blocks = append(blocks, log.Content)
		}
		if log.Truncated {
			truncated = true
		}
	}
	slices.Reverse(blocks)
	path := m.tasks.CronLogPath(job.ID)
	var size int64
	if info, err := os.Stat(path); err == nil {
		size = info.Size()
	}
	// 兼容旧版归档索引未保存 logPath 的记录：若时间范围内存在执行记录但未能按段读取，回退读取共享日志文件。
	if len(blocks) == 0 && len(rows) > 0 && size > 0 {
		const fallbackMaxBytes = 16 << 20 // 16 MiB safety cap
		if f, err := os.Open(path); err == nil {
			defer f.Close()
			if size > fallbackMaxBytes {
				_, _ = f.Seek(size-fallbackMaxBytes, 0)
				truncated = true
			}
			if raw, err := io.ReadAll(io.LimitReader(f, fallbackMaxBytes)); err == nil && len(raw) > 0 {
				blocks = append(blocks, strings.ToValidUTF8(string(raw), "\uFFFD"))
			}
		}
	}
	localPath := m.localBackupPath(job.Type, decode(job))
	return cronLogView{
		Name: job.Name, Path: path, Size: size,
		Log: strings.Join(blocks, "\n"), Truncated: truncated, LocalPath: localPath,
		Running: job.LastStatus != nil && *job.LastStatus == "running",
	}, nil
}

func (m *Module) removeRuns(cronID string) error {
	defer m.tasks.NotifyCron(cronID)
	var paths []string
	if err := m.db.Transaction(func(tx *gorm.DB) error {
		completed := tx.Model(&store.Task{}).Where("cron_job_id = ? AND status <> ?", cronID, "running")
		if err := completed.Session(&gorm.Session{}).Distinct().Pluck("log_path", &paths).Error; err != nil {
			return err
		}
		return completed.Delete(&store.Task{}).Error
	}); err != nil {
		return err
	}
	if err := m.tasks.ClearCronHistory(cronID); err != nil {
		slog.Warn("runtime.failed_to_collate_planned_task_log", "error", err)
	}
	// 清理上次未能回收的共享日志，即使本次没有剩余历史记录。
	path := m.tasks.CronLogPath(cronID)
	if !slices.Contains(paths, path) {
		paths = append(paths, path)
	}
	var cleanupErr error
	for _, path := range paths {
		if err := m.tasks.CleanupLogFile(path); err != nil {
			slog.Warn("runtime.failed_to_collate_planned_task_log", "error", err)
			cleanupErr = localize.Error("error.task_records_deleted_log_cleanup_failed")
		}
	}
	return cleanupErr
}
func (m *Module) clearLogs(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, e := m.row(c.Param("id")); e != nil {
		failure(c, e)
		return
	}
	if e := m.removeRuns(c.Param("id")); e != nil {
		failure(c, e)
		return
	}
	response.OK(c, nil)
}
func (m *Module) cleanupRetention() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	var rows []store.Task
	cutoff := now.AddDate(0, 0, -m.cfg.TaskRetentionDays)
	if err := m.db.Select("id", "log_path", "cron_job_id").Where("status <> ? AND finished_at < ?", "running", cutoff).
		Order("finished_at,id").Limit(500).Find(&rows).Error; err != nil {
		return
	}
	ids := make([]string, 0, len(rows))
	paths := map[string]struct{}{}
	jobs := map[string]struct{}{}
	for _, r := range rows {
		ids = append(ids, r.ID)
		paths[r.LogPath] = struct{}{}
		if r.CronJobID != nil {
			jobs[*r.CronJobID] = struct{}{}
		}
	}
	if len(ids) > 0 {
		if err := m.db.Where("id IN ?", ids).Delete(&store.Task{}).Error; err != nil {
			slog.Warn("runtime.failed_to_delete_expired_task_records", "error", err)
		} else {
			for path := range paths {
				if err := m.tasks.CleanupLogFile(path); err != nil {
					slog.Warn("runtime.failed_to_collate_planned_task_log", "error", err)
				}
			}
			for id := range jobs {
				m.tasks.NotifyCron(id)
			}
		}
	}
	logCutoff := now.AddDate(0, 0, -m.cfg.OpLogRetentionDays)
	if _, err := store.ClearOpLogs(m.db, store.OpLogFilter{}, &logCutoff); err != nil {
		slog.Warn("runtime.failed_to_clear_expired_operation_log", "error", err)
	}
	if err := m.db.Exec("DELETE FROM alert_delivery_logs WHERE created_at < ?", logCutoff).Error; err != nil {
		slog.Warn("runtime.failed_to_clear_expired_alarm_log", "error", err)
	}
}
