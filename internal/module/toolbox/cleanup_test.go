package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestCleanupProtectedPaths(t *testing.T) {
	for _, p := range []string{"/", "/etc", "/etc/nginx", "/boot", "/usr/bin", "/var/lib/mysql/data", "/var/lib/docker/volumes/pg"} {
		if !isProtectedCleanupPath(p) {
			t.Fatalf("expected %s to be protected", p)
		}
	}
	for _, p := range []string{"/opt/ezpanel/trash", "/opt/ezpanel/tmp", "/var/log/nginx", "/tmp"} {
		if isProtectedCleanupPath(p) {
			t.Fatalf("expected %s not to be protected", p)
		}
	}
}

func TestCleanLogDirectoryTruncatesActiveAndRemovesRotated(t *testing.T) {
	dir := t.TempDir()
	activeLog := filepath.Join(dir, "access.log")
	activeJSONL := filepath.Join(dir, "events.jsonl")
	rotatedGZ := filepath.Join(dir, "access.log.1.gz")
	rotatedNum := filepath.Join(dir, "error.log.2")
	unrelated := filepath.Join(dir, "README.txt")

	for _, tc := range []struct {
		path string
		body string
	}{
		{activeLog, "line1\nline2\n"},
		{activeJSONL, `{"event":"block"}` + "\n"},
		{rotatedGZ, "compressed-bytes"},
		{rotatedNum, "old-error-log"},
		{unrelated, "keep-me"},
	} {
		if err := os.WriteFile(tc.path, []byte(tc.body), 0644); err != nil {
			t.Fatal(err)
		}
	}

	freed, count := cleanLogDirectory(dir)
	if count != 4 || freed == 0 {
		t.Fatalf("expected 4 log files cleaned, got count=%d freed=%d", count, freed)
	}

	// Active logs must still exist with size 0
	for _, p := range []string{activeLog, activeJSONL} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatalf("active log %s should still exist: %v", p, err)
		}
		if fi.Size() != 0 {
			t.Fatalf("active log %s should be truncated to 0, got %d", p, fi.Size())
		}
	}
	// Rotated logs must be removed
	for _, p := range []string{rotatedGZ, rotatedNum} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("rotated log %s should be deleted", p)
		}
	}
	// Unrelated file must be untouched
	b, err := os.ReadFile(unrelated)
	if err != nil || string(b) != "keep-me" {
		t.Fatalf("unrelated file should be untouched, err=%v body=%q", err, string(b))
	}
}

func TestCleanupPanelTrashAndWAFDatabase(t *testing.T) {
	installDir := t.TempDir()
	layout := config.NewLayout(installDir)

	if err := os.MkdirAll(layout.TrashDir(), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layout.TempDir(), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layout.WAFLogDir(), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layout.DataDir(), 0755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(layout.TrashDir(), "old.tar.gz"), make([]byte, 4096), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layout.TempDir(), "upload.tmp"), make([]byte, 2048), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.WAFEventLog(), []byte(`{"id":1}`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Seed a tiny waf.db with 1 old event and 1 recent event
	wafDBPath := filepath.Join(layout.DataDir(), "waf.db")
	wdb, err := gorm.Open(sqlite.Open(wafDBPath), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := wdb.Exec(`CREATE TABLE waf_events (id INTEGER PRIMARY KEY, occurred_at INTEGER NOT NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	oldTS := time.Now().AddDate(0, 0, -30).Unix()
	nowTS := time.Now().Unix()
	if err := wdb.Exec(`INSERT INTO waf_events (occurred_at) VALUES (?), (?)`, oldTS, nowTS).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := wdb.DB()
	sqlDB.Close()

	mod := New(nil, nil, nil, installDir)
	freed, err := mod.executeCleanupItem(context.Background(), "panel_trash_tmp", 7, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if freed != 6144 {
		t.Fatalf("expected 6144 bytes freed from trash+tmp, got %d", freed)
	}

	if _, err := mod.executeCleanupItem(context.Background(), "waf_logs", 7, func(string) {}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(layout.WAFEventLog())
	if err != nil || fi.Size() != 0 {
		t.Fatalf("expected events.jsonl truncated to 0, err=%v size=%v", err, fi)
	}
	// Verify only recent event remains in waf.db
	wdb2, err := gorm.Open(sqlite.Open(wafDBPath), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	var remaining int64
	if err := wdb2.Raw(`SELECT COUNT(*) FROM waf_events`).Scan(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("expected 1 recent waf_events row remaining, got %d", remaining)
	}
	sqlDB2, _ := wdb2.DB()
	sqlDB2.Close()
}

func TestScanLargeFilesOnDisk(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.bin")
	big := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(small, make([]byte, 1024), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(big, make([]byte, 2*1024*1024), 0644); err != nil {
		t.Fatal(err)
	}

	list, _, err := scanLargeFilesOnDisk(context.Background(), dir, 1024*1024, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "big.bin" {
		t.Fatalf("expected only big.bin, got %+v", list)
	}
}

func TestSaveCleanupScheduleRejectsUnsafeItem(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.Setting{}); err != nil {
		t.Fatal(err)
	}
	mod := New(db, nil, nil, t.TempDir())
	r := gin.New()
	mod.Routes(&r.RouterGroup)

	// Unsafe item docker_volumes must be rejected
	body, _ := json.Marshal(CleanupSchedule{
		Enabled:       true,
		Weekday:       0,
		Hour:          3,
		Minute:        0,
		RetentionDays: 7,
		ItemIDs:       []string{"pkg_cache", "docker_volumes"},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/toolbox/cleanup/schedule", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Code == 0 {
		t.Fatalf("expected non-zero error code for unsafe schedule item, got 0")
	}

	// Safe items must succeed
	safeBody, _ := json.Marshal(CleanupSchedule{
		Enabled:       true,
		Weekday:       -1,
		Hour:          4,
		Minute:        30,
		RetentionDays: 14,
		ItemIDs:       []string{"pkg_cache", "panel_trash_tmp"},
	})
	req2 := httptest.NewRequest(http.MethodPut, "/api/toolbox/cleanup/schedule", bytes.NewReader(safeBody))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)

	var resp2 struct {
		Code int             `json:"code"`
		Data CleanupSchedule `json:"data"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp2); err != nil {
		t.Fatal(err)
	}
	if resp2.Code != 0 || !resp2.Data.Enabled || resp2.Data.RetentionDays != 14 {
		t.Fatalf("expected safe schedule save to succeed, got %+v", resp2)
	}
}
