package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ezpanel/internal/auth"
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

func TestCleanupRetainsActiveWorkAndRecentTrash(t *testing.T) {
	installDir := t.TempDir()
	layout := config.NewLayout(installDir)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.TrashItem{}); err != nil {
		t.Fatal(err)
	}
	mod := New(db, nil, nil, installDir)
	old := time.Now().AddDate(0, 0, -30)
	trash := filepath.Join(layout.TrashDir(), "files")
	files := map[string]bool{
		filepath.Join(trash, "old"):                                         true,
		filepath.Join(trash, "recent"):                                      false,
		filepath.Join(layout.TempDir(), "ezpanel-webdav-expired"):           true,
		filepath.Join(layout.TempDir(), "file-uploads", "resume"):           false,
		filepath.Join(layout.TempDir(), "php-extension-active", "old-file"): false,
	}
	for path := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	rows := []store.TrashItem{
		{ID: "old", StoragePath: filepath.Join(trash, "old"), Size: 4, DeletedAt: old},
		{ID: "recent", StoragePath: filepath.Join(trash, "recent"), Size: 4, DeletedAt: time.Now()},
		{ID: "invalid", StoragePath: filepath.Join(installDir, "outside"), Size: 4, DeletedAt: old},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	freed, err := mod.executeCleanupItem(t.Context(), "panel_trash_tmp", 7, func(string) {})
	if freed != 8 || err == nil {
		t.Fatalf("expected 8 bytes reclaimed and a partial failure, got %d, %v", freed, err)
	}
	for path, removed := range files {
		_, err := os.Stat(path)
		if removed && !os.IsNotExist(err) || !removed && err != nil {
			t.Errorf("unexpected state for %s: %v", path, err)
		}
	}
	var remaining []string
	if err := db.Model(&store.TrashItem{}).Order("id").Pluck("id", &remaining).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(remaining, []string{"invalid", "recent"}) {
		t.Fatalf("expected failed and recent trash entries to remain, got %v", remaining)
	}
}

func TestCleanupSkipsSystemdPrivateTree(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "systemd-private-service", "tmp")
	if err := os.MkdirAll(private, 0700); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(private, "data")
	if err := os.WriteFile(kept, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "orphan"), []byte("remove"), 0600); err != nil {
		t.Fatal(err)
	}
	size, count := statDirFiles(dir, nil)
	freed, deleted := cleanDirContents(dir, nil, false)
	if size != 6 || count != 1 || freed != size || deleted != count {
		t.Fatalf("scan = %d/%d, cleanup = %d/%d", size, count, freed, deleted)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatal(err)
	}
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
	r.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{Token: "test-admin", User: store.User{ID: 1, Username: "admin", Role: "admin"}})
	})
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

func TestExpiredPanelSnapshotsKeepsLatestAndRecoveryData(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, ".snapshots")
	testTime := time.Now().Add(-time.Hour)
	names := []string{"online-aaaaaaaa", "20261205T000001Z-123", "online-bbbbbbbb", "online-cccccccc",
		"online-xxxxxxxx", "online-dddddddd", "rsync-receiver", "dev-refresh-20261205T000001Z-Abcd12",
		"dev-refresh-20261205T000002Z", "dev-refresh-20261205T000003Z", "dev-refresh-20261205T000004Z"}
	for i, name := range names {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(path, "data"), 0700); err != nil {
			t.Fatal(err)
		}
		files := []string{".complete", "ezpanel", "ezpanel.service"}
		if name == "online-xxxxxxxx" {
			files = []string{".restored"}
		}
		if i == 7 {
			files = []string{"panel"}
		}
		if name == "online-dddddddd" {
			if err := os.Mkdir(filepath.Join(path, "failed-20261205T000000Z-1"), 0700); err != nil {
				t.Fatal(err)
			}
		}
		for _, file := range files {
			target := filepath.Join(path, file)
			if err := os.WriteFile(target, nil, 0600); err != nil {
				t.Fatal(err)
			}
			ts := testTime.Add(time.Duration(i) * time.Second)
			if err := os.Chtimes(target, ts, ts); err != nil {
				t.Fatal(err)
			}
		}
	}
	expected := []string{filepath.Join(root, names[0]), filepath.Join(root, names[7])}
	if got := expiredPanelSnapshots(dir); !slices.Equal(got, expected) {
		t.Fatalf("unexpected rotation candidates: %v", got)
	}
}

func TestSQLiteCleanupEstimateAndCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "website #监控.db")
	dsn := (&url.URL{Scheme: "file", Path: path}).String()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	for _, statement := range []string{
		"PRAGMA journal_mode(WAL)",
		"CREATE TABLE logs (body BLOB)",
		"INSERT INTO logs VALUES (zeroblob(131072)), (x'01')",
		"DELETE FROM logs WHERE length(body) > 1",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if got := sqliteCleanupEstimate(t.Context(), path); got < 64*1024 {
		t.Fatalf("expected estimate to include freed database pages, got %d", got)
	}
	freed, err := store.CompactSQLite(t.Context(), db, path)
	if err != nil || freed == 0 {
		t.Fatalf("expected to free disk space, got %d, %v", freed, err)
	}
	var remaining int
	if err := db.Raw("SELECT count(*) FROM logs").Scan(&remaining).Error; err != nil || remaining != 1 {
		t.Fatalf("expected remaining data to survive compaction, got %d, %v", remaining, err)
	}
}
