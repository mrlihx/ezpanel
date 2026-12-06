package cron

import (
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
