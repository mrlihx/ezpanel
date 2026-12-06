package task

import (
	"bufio"
	"context"
	"encoding/json"
	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestManager(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	cfg.TaskLogMaxBytes = 40
	os.MkdirAll(cfg.DataDir(), 0700)
	db, e := store.Open(filepath.Join(cfg.DataDir(), "panel.db"))
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	defer sql.Close()
	old := store.Task{ID: store.ID(), Status: "running", StartedAt: time.Now()}
	db.Create(&old)
	m, e := New(context.Background(), db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	db.First(&old, "id = ?", old.ID)
	if old.Status != "interrupted" {
		t.Fatal(old.Status)
	}
	started := make(chan struct{})
	finish := make(chan struct{})
	id, e := m.Submit(Meta{Module: "file", Action: "copy", LockKey: "same"}, func(ctx context.Context, l *Log) (any, error) {
		close(started)
		<-finish
		l.Line("one")
		l.Line("two")
		l.Line(strings.Repeat("a", 50))
		return BatchResult{FailedCount: 1}, nil
	})
	if e != nil {
		t.Fatal(e)
	}
	<-started
	if _, e = m.Submit(Meta{LockKey: "same"}, func(context.Context, *Log) (any, error) { return nil, nil }); e == nil {
		t.Fatal("lock allowed")
	}
	close(finish)
	for i := 0; i < 100; i++ {
		var current store.Task
		db.First(&current, "id = ?", id)
		if current.Status != "running" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	m.Close()
	var row store.Task
	db.First(&row, "id = ?", id)
	if row.Status != "failed" || !row.LogTruncated {
		t.Fatal(row)
	}
	logs, next, e := m.ReadLogs(row, 1, 10)
	if e != nil || next != 2 || len(logs) != 1 || logs[0] != "two" {
		t.Fatal(logs, next, e)
	}
	logs, next, e = m.ReadLogs(row, 99, 10)
	if e != nil || next != 2 || len(logs) != 0 {
		t.Fatal(logs, next, e)
	}
}

func TestResultSecretsAndDeadline(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	os.MkdirAll(cfg.DataDir(), 0700)
	db, e := store.Open(filepath.Join(cfg.DataDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	defer sql.Close()
	m, _ := New(context.Background(), db, cfg)
	defer m.Close()
	id, e := m.Submit(Meta{}, func(ctx context.Context, l *Log) (any, error) {
		l.Secrets("1", `a"b`)
		return map[string]any{"count": 123, "text": `a"b`, "id": "ab1cd", "whole": "1"}, context.DeadlineExceeded
	})
	if e != nil {
		t.Fatal(e)
	}
	var row store.Task
	for i := 0; i < 100; i++ {
		db.First(&row, "id = ?", id)
		if row.Status != "running" {
			break
		}
		time.Sleep(time.Millisecond * 5)
	}
	if row.Status != "failed" || row.Result == nil || !strings.Contains(*row.Result, `"count":123`) || !strings.Contains(*row.Result, "[REDACTED]") || !strings.Contains(*row.Result, `"id":"ab1cd"`) {
		t.Fatal(row.Status, row.Result)
	}
}
func TestShutdownAndAudit(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	os.MkdirAll(cfg.DataDir(), 0700)
	db, e := store.Open(filepath.Join(cfg.DataDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	defer sql.Close()
	cron := store.CronJob{ID: store.ID()}
	db.Create(&cron)
	m, _ := New(context.Background(), db, cfg)
	started := make(chan struct{})
	id, e := m.Submit(Meta{CronJobID: cron.ID, Username: "admin"}, func(ctx context.Context, l *Log) (any, error) {
		l.Secrets("dbpass")
		l.Line("password=dbpass")
		close(started)
		<-ctx.Done()
		return BatchResult{FailedCount: 1}, ctx.Err()
	})
	if e != nil {
		t.Fatal(e)
	}
	<-started
	m.Close()
	var row store.Task
	db.First(&row, "id = ?", id)
	db.First(&cron, "id = ?", cron.ID)
	if row.Status != "interrupted" || cron.LastStatus == nil || *cron.LastStatus != "interrupted" {
		t.Fatal(row, cron)
	}
	allLogs, _, err := store.QueryOpLogs(db, store.OpLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var n int64
	for _, entry := range allLogs {
		if entry.TaskID != nil && *entry.TaskID == id {
			n++
		}
	}
	if n != 2 {
		t.Fatal(n)
	}
	b, _ := os.ReadFile(row.LogPath)
	if strings.Contains(string(b), "dbpass") {
		t.Fatal("secret in log")
	}
	if _, e = m.Submit(Meta{}, func(context.Context, *Log) (any, error) { return nil, nil }); e == nil {
		t.Fatal("accepted after close")
	}
}
func TestRoutes(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	os.MkdirAll(cfg.DataDir(), 0700)
	db, e := store.Open(filepath.Join(cfg.DataDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	defer sql.Close()
	m, _ := New(context.Background(), db, cfg)
	defer m.Close()
	id, _ := m.Submit(Meta{Module: "test"}, func(ctx context.Context, l *Log) (any, error) {
		l.Line("first")
		l.Line("second")
		return map[string]int{"count": 2}, nil
	})
	for i := 0; i < 100; i++ {
		var r store.Task
		db.First(&r, "id = ?", id)
		if r.Status != "running" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{Token: "session", User: store.User{ID: 1, Role: "admin"}})
	})
	m.Routes(r.Group(""), nil)
	for _, tc := range []struct {
		path     string
		status   int
		contains string
	}{{"/api/tasks/" + id + "?offset=1&limit=1", 200, `"nextOffset":2`}, {"/api/tasks/" + id + "?offset=999", 200, `"logs":[]`}, {"/api/tasks?page=1&page_size=0", 400, `"code":1001`}, {"/api/tasks?module=%27%20OR%201%3D1--", 200, `"total":0`}, {"/api/tasks/%27%20OR%201=1--", 404, `"code":1004`}} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Fatal(tc.path, w.Code, w.Body.String())
		}
	}
	request := httptest.NewRequest("GET", "/api/tasks/"+id+"/stream", nil)
	first := httptest.NewRecorder()
	r.ServeHTTP(first, httptest.NewRequest("GET", "/api/tasks/"+id+"/stream", nil))
	var row store.Task
	if err := db.First(&row, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	f, log, err := logSection(row)
	if err != nil {
		t.Fatal(err)
	}
	firstLine, err := bufio.NewReader(log).ReadString('\n')
	f.Close()
	if err != nil || !strings.Contains(first.Body.String(), `"logs":["first","second"]`) {
		t.Fatal(err, first.Body.String())
	}
	request.Header.Set("Last-Event-ID", strconv.Itoa(len(firstLine)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, request)
	result := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") ||
		!strings.Contains(result, "id: "+strconv.FormatInt(log.Size(), 10)+"\nevent: done\n") || !strings.Contains(result, `"logs":["second"]`) ||
		!strings.Contains(result, `"status":"success"`) {
		t.Fatal(w.Code, result)
	}
}

func TestTaskRoutesRespectModuleScopes(t *testing.T) {
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	service, err := auth.New(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(t.Context(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	logPath := filepath.Join(t.TempDir(), "task.log")
	if err := os.WriteFile(logPath, []byte("done\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rows := []store.Task{
		{ID: "software-task", Module: "software", Action: "update", Status: "success", LogPath: logPath},
		{ID: "website-task", Module: "website", Action: "project-autostart", Status: "success", LogPath: logPath},
		{ID: "backup-task", Module: "website", Action: "backup", Status: "success", LogPath: logPath},
		{ID: "plugin-task", Module: "plugin:example", Action: "job", Status: "success", LogPath: logPath},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	user := store.User{ID: 1, Role: "user", Permissions: "apps,backup,docker"}
	session := auth.Session{User: user, Token: "api-token", IsAPIToken: true, TokenScopes: "apps,backup,docker,plugins"}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("panel.session", session) })
	m.Routes(r.Group(""), service)
	for _, item := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/api/tasks", `"total":2`, 200},
		{http.MethodGet, "/api/tasks?module=website", `"taskId":"backup-task"`, 200},
		{http.MethodGet, "/api/tasks/software-task", `"logs":["done"]`, 200},
		{http.MethodGet, "/api/tasks/software-task/stream", "event: done", 200},
		{http.MethodGet, "/api/tasks/backup-task", `"taskId":"backup-task"`, 200},
		{http.MethodGet, "/api/tasks/website-task", `"code":1003`, 403},
		{http.MethodGet, "/api/tasks/website-task/stream", `"code":1003`, 403},
		{http.MethodGet, "/api/tasks/plugin-task", `"code":1003`, 403},
		{http.MethodGet, "/api/tasks/changes?module=cron", `"code":1003`, 403},
		{http.MethodGet, "/api/tasks/changes/revisions", `"data":{"software":`, 200},
		{http.MethodGet, "/api/tasks/changes/revisions?includeRunning=1", `"running":0`, 200},
		{http.MethodPost, "/api/tasks/website-task/cancel", `"code":1003`, 403},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(item.method, item.path, nil))
		if w.Code != item.status || !strings.Contains(w.Body.String(), item.body) {
			t.Errorf("%s %s: got %d %s", item.method, item.path, w.Code, w.Body.String())
		}
		if strings.HasPrefix(item.path, "/api/tasks/changes/revisions") && strings.Contains(w.Body.String(), `"docker":`) {
			t.Errorf("revisions exposed Docker to an API token: %s", w.Body.String())
		}
	}
}

func TestTaskChangeRevisions(t *testing.T) {
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	m, err := New(t.Context(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{User: store.User{ID: 1, Role: "admin"}, Token: "session"})
	})
	m.Routes(router.Group(""), nil)
	type moduleStatus struct {
		Revision string
		Running  int
	}
	revisions := func() map[string]moduleStatus {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/tasks/changes/revisions?includeRunning=1", nil))
		var body struct {
			Code int
			Data map[string]moduleStatus
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK || body.Code != 0 {
			t.Fatalf("task revisions response %d: %s", w.Code, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" || len(body.Data) != 4 || body.Data["cron"].Revision == "" {
			t.Fatalf("invalid task revisions snapshot: %v %s", w.Header(), w.Body.String())
		}
		return body.Data
	}
	initial := revisions()
	release := make(chan struct{})
	for _, stop := range []<-chan struct{}{release, m.Done()} {
		if _, err := m.Submit(Meta{Module: "cron"}, func(ctx context.Context, _ *Log) (any, error) {
			select {
			case <-stop:
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	submitted := revisions()
	if initial["cron"].Running != 0 || submitted["cron"].Running != 2 ||
		submitted["cron"].Revision == initial["cron"].Revision || submitted["website"] != initial["website"] {
		t.Fatalf("unexpected revisions after cron submission: before %v, after %v", initial, submitted)
	}
	changes, unsubscribe := m.subscribe("module:cron")
	defer unsubscribe()
	close(release)
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("first cron task did not finish")
	}
	if firstDone := revisions(); firstDone["cron"].Running != 1 ||
		firstDone["cron"].Revision == submitted["cron"].Revision {
		t.Fatalf("unexpected revisions after one cron task finished: %v", firstDone)
	}
	m.Close()
	if completed := revisions(); completed["cron"].Running != 0 {
		t.Fatalf("cron still reports running tasks after completion: %v", completed)
	}
}
