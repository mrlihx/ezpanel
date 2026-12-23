package backup

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/store"
)

type recoveryRemote struct {
	RemoteStorage
	content string
}

func (r recoveryRemote) Open(context.Context, string, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(r.content)), nil
}

func TestBackupRegistrationPreservesCopiesUntilCommitted(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "archive")
	if err := os.WriteFile(path, []byte("backup"), 0600); err != nil {
		t.Fatal(err)
	}
	m := &Module{db: db, remote: recoveryRemote{content: "backup"}}
	channel := backupChannel{ID: "storage", Name: "original", Protocol: "webdav", Endpoint: "https://example.test/backup"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	pending := backupTransfer{Kind: "site", ID: "backup-id", StorageID: "storage", Key: "archive", FilePath: path, Size: 6, CreatedAt: now.Add(-time.Hour)}
	if err := m.saveBackupTransfer(ctx, pending); err != nil {
		t.Fatal(err)
	}
	if err := m.recoverBackupTransfer(ctx, pending, now); err == nil {
		t.Fatal("missing backup index should leave the transfer pending")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "backup" {
		t.Fatalf("local backup was lost on registration failure: %q, %v", raw, err)
	}
	row := store.SiteBackup{ID: pending.ID, SiteName: "example", FilePath: path, Size: pending.Size, BackupFile: store.BackupFile{StorageType: "local"}}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	// 已确认上传只能在原位置登记，即使渠道记录被外部迁移。
	confirmed := pending
	confirmed.Confirmed, confirmed.Location = true, channel.backupLocation()
	if err := m.saveBackupTransfer(ctx, confirmed); err != nil {
		t.Fatal(err)
	}
	if err := checkPendingBackupChannel(db, channel.ID); err != errChannelPendingBackup {
		t.Fatalf("pending transfer did not lock its channel: %v", err)
	}
	if err := db.Model(&channel).UpdateColumn("endpoint", "https://example.test/moved").Error; err != nil {
		t.Fatal(err)
	}
	if err := m.recoverBackupTransfer(ctx, confirmed, now); err == nil {
		t.Fatal("confirmed transfer was registered at a different endpoint")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("local copy disappeared on location mismatch: %v", err)
	}
	if err := db.Model(&channel).UpdateColumn("endpoint", "https://example.test/backup").Error; err != nil {
		t.Fatal(err)
	}
	// 旧日志缺少位置信息时，依靠实际归档内容确认后补登记。
	if err := m.saveBackupTransfer(ctx, pending); err != nil {
		t.Fatal(err)
	}
	if err := m.recoverBackupTransfers(ctx, now); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&row, "id = ?", pending.ID).Error; err != nil || row.StorageType != "remote" || row.RemoteKey != "archive" {
		t.Fatalf("backup was not registered: %+v, %v", row, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("registered remote-only backup should release staging: %v", err)
	}
}

func TestRecoveryDoesNotRegisterDifferentObject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive")
	if err := os.WriteFile(path, []byte("backup"), 0600); err != nil {
		t.Fatal(err)
	}
	m := &Module{remote: recoveryRemote{content: "other!"}}
	if match, err := m.matchesRemoteBackup(t.Context(), backupTransfer{FilePath: path, Size: 6}); err != nil || match {
		t.Fatalf("different object must not match: %v, %v", match, err)
	}
}

func TestRecoveryAbortsStaleS3MultipartWhenChannelDisabled(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	aborted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Query().Get("uploadId") == "up-123" {
			aborted = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	aesKey := base64.StdEncoding.EncodeToString(make([]byte, 32))
	encSecret, err := store.Encrypt(aesKey, "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	channel := backupChannel{
		ID:          "s3-disabled",
		Name:        "disabled-s3",
		Protocol:    "s3",
		Endpoint:    server.URL,
		Username:    "test-ak",
		Secret:      encSecret,
		Fingerprint: `{"bucket":"backups","region":"us-east-1","pathStyle":true}`,
		Enabled:     false,
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&channel).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	channels := &channelStorage{db: db, key: aesKey, webDAVClient: server.Client()}
	m := &Module{db: db, channels: channels, remote: channels}
	now := time.Now()
	stale := backupTransfer{
		Kind:      "site",
		ID:        "stale-id",
		StorageID: channel.ID,
		Key:       "site/archive.tar.gz",
		FilePath:  filepath.Join(t.TempDir(), "missing-local"),
		Size:      10,
		UploadID:  "up-123",
		Location:  channel.backupLocation(),
		CreatedAt: now.Add(-25 * time.Hour),
	}
	if err := m.saveBackupTransfer(ctx, stale); err != nil {
		t.Fatal(err)
	}
	if err := m.recoverBackupTransfer(ctx, stale, now); err != nil {
		t.Fatalf("recoverBackupTransfer failed on disabled channel: %v", err)
	}
	if !aborted {
		t.Fatal("expected S3 multipart upload abort request to be sent")
	}
	if err := checkPendingBackupChannel(db, channel.ID); err != nil {
		t.Fatalf("expected channel pending lock to be cleared, got: %v", err)
	}
}
