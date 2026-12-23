package cron

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestLogViewReturnsOnlyNewOutput(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	tasks, err := task.New(t.Context(), db, config.Config{InstallDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer tasks.Close()
	job := store.CronJob{ID: "job", Name: "示例", Type: "shell"}
	if err := db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "run.log")
	row := store.Task{ID: "run", CronJobID: &job.ID, Status: "success", LogPath: path, StartedAt: time.Now().UTC()}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := Module{db: db, tasks: tasks, location: time.UTC}
	router := gin.New()
	router.GET("/api/crons/:id/log-view", m.logView)
	read := func(cursor string) struct {
		Log    string
		Cursor string
		Append bool
	} {
		t.Helper()
		result := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/crons/job/log-view?cursor="+url.QueryEscape(cursor), nil)
		router.ServeHTTP(result, req)
		var response struct {
			Code int
			Data struct {
				Log    string
				Cursor string
				Append bool
			}
		}
		if err := json.Unmarshal(result.Body.Bytes(), &response); err != nil || result.Code != 200 || response.Code != 0 {
			t.Fatalf("读取日志失败 %d %s", result.Code, result.Body.String())
		}
		return response.Data
	}

	first := localize.EncodeRaw("旧输出") + "\n"
	write(first)
	initial := read("")
	if initial.Log != "旧输出\n" || initial.Append || initial.Cursor == "" {
		t.Fatalf("首次请求应返回完整日志和游标，实际 %+v", initial)
	}
	if unchanged := read(initial.Cursor); !unchanged.Append || unchanged.Log != "" {
		t.Fatalf("日志未变化时应返回空增量，实际 %+v", unchanged)
	}
	write(first + localize.EncodeRaw("新输出") + "\n")
	added := read(initial.Cursor)
	if !added.Append || added.Log != "新输出\n" || added.Cursor == initial.Cursor {
		t.Fatalf("应只返回新增日志并推进游标，实际 %+v", added)
	}
	write(localize.EncodeRaw("保留行") + "\n" + localize.EncodeRaw("新输出") + "\n")
	replaced := read(added.Cursor)
	if replaced.Append || replaced.Log != "保留行\n新输出\n" {
		t.Fatalf("日志窗口变化时应替换旧快照，实际 %+v", replaced)
	}
	if err := m.removeRuns(job.ID); err != nil {
		t.Fatal(err)
	}
	if cleared := read(replaced.Cursor); cleared.Append || cleared.Log != "" {
		t.Fatalf("清空时应返回空快照替换旧日志，实际 %+v", cleared)
	}
}

func TestArchivedCronRunPreservesLogMetadata(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	tasks, err := task.New(t.Context(), db, config.Config{InstallDir: dir, TaskLogMaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer tasks.Close()
	job := store.CronJob{ID: "job-arch", Name: "定时任务", Type: "shell", Enabled: true}
	if err := db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.Submit(task.Meta{
		Module:    "cron",
		Action:    "shell",
		Target:    "echo ok",
		CronJobID: job.ID,
		Username:  "system",
	}, func(_ context.Context, log *task.Log) (any, error) {
		log.Line("cron-archive-line-ok")
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	// 等待异步归档完成
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var count int64
		_ = db.Model(&store.Task{}).Where("cron_job_id = ?", job.ID).Count(&count).Error
		if count == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	runs, err := tasks.ListCronRuns(job.ID)
	if err != nil || len(runs) != 1 {
		t.Fatalf("expected 1 archived run, got %d (err=%v)", len(runs), err)
	}
	if runs[0].LogPath == "" {
		t.Fatalf("archived cron run lost LogPath: %+v", runs[0])
	}
	m := Module{db: db, tasks: tasks, location: time.UTC}
	view, err := m.readLogView(job, time.Now().UTC().Add(-time.Hour), time.Time{})
	if err != nil {
		t.Fatalf("readLogView failed: %v", err)
	}
	if view.Log == "" {
		t.Fatalf("expected non-empty log from archived cron run")
	}
}

func TestCronLogCleanupBatchesDeletes(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		name := "manual"
		if automatic {
			name = "retention"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			db, err := store.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			sql, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer sql.Close()
			cfg := config.Config{InstallDir: dir, TaskRetentionDays: 30, OpLogRetentionDays: 90}
			tasks, err := task.New(t.Context(), db, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer tasks.Close()
			m := Module{cfg: cfg, db: db, tasks: tasks}
			jobID, otherID := "job", "other"
			if err := db.Create(&[]store.CronJob{{ID: jobID}, {ID: otherID}}).Error; err != nil {
				t.Fatal(err)
			}
			live := filepath.Join(dir, "cron-live.log")
			idle := filepath.Join(dir, "cron-idle.log")
			legacy := filepath.Join(dir, "legacy.log")
			for _, path := range []string{live, idle, legacy} {
				if err := os.WriteFile(path, []byte("log\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now().UTC()
			old := now.AddDate(0, 0, -31)
			rows := []store.Task{
				{ID: "completed1", CronJobID: &jobID, Status: "success", LogPath: live, FinishedAt: &old},
				{ID: "completed2", CronJobID: &jobID, Status: "success", LogPath: idle, FinishedAt: &old},
				{ID: "completed3", CronJobID: &jobID, Status: "failed", LogPath: idle, FinishedAt: &old},
				{ID: "completed4", CronJobID: &jobID, Status: "failed", LogPath: legacy, FinishedAt: &old},
				{ID: "running", CronJobID: &jobID, Status: "running", LogPath: live, LogStart: 4},
				{ID: "other", CronJobID: &otherID, Status: "success", FinishedAt: &now},
			}
			if err := db.Create(&rows).Error; err != nil {
				t.Fatal(err)
			}
			deletes := 0
			if err := db.Callback().Delete().Before("gorm:delete").Register("count_task_deletes", func(tx *gorm.DB) {
				if tx.Statement.Table == "tasks" {
					deletes++
				}
			}); err != nil {
				t.Fatal(err)
			}
			if automatic {
				m.cleanupRetention()
			} else if err := m.removeRuns(jobID); err != nil {
				t.Fatal(err)
			}
			if deletes != 1 {
				t.Errorf("期望单条 DELETE 清理任务记录，实际执行 %d 次", deletes)
			}
			var remaining []string
			if err := db.Model(&store.Task{}).Order("id").Pluck("id", &remaining).Error; err != nil {
				t.Fatal(err)
			}
			if len(remaining) != 2 || remaining[0] != "other" || remaining[1] != "running" {
				t.Fatalf("清理后保留的记录错误 %v", remaining)
			}
			if data, err := os.ReadFile(live); err != nil || string(data) != "log\n" {
				t.Fatalf("正在写入的日志发生变化 %q, %v", data, err)
			}
			for _, path := range []string{idle, legacy} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("无引用的日志应被删除 %s, %v", path, err)
				}
			}
		})
	}
}
