package store

import (
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebsitePHPFallbackMigrationKeepsExistingSites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panel.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	old := Website{ID: "old-php", Type: "static", PHPVersion: "8.4"}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE websites DROP COLUMN legacy_php_fallback").Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ = db.DB()
	defer sqlDB.Close()
	if err := db.First(&old, "id = ?", old.ID).Error; err != nil || !old.LegacyPHPFallback {
		t.Fatalf("existing site's fallback was removed: %v", err)
	}
	fresh := Website{ID: "new-php", Type: "static", PHPVersion: "8.4"}
	if err := db.Create(&fresh).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&fresh, "id = ?", fresh.ID).Error; err != nil || fresh.LegacyPHPFallback {
		t.Fatalf("new site unexpectedly uses legacy fallback: %v", err)
	}
}

func TestStore(t *testing.T) {
	p := filepath.Join(t.TempDir(), "db")
	db, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	if !db.Migrator().HasTable("users") || !db.Migrator().HasTable("websites") {
		t.Fatal("expected core tables to exist")
	}
	if db.Migrator().HasTable("op_logs") || db.Migrator().HasTable("schema_migrations") {
		t.Fatal("removed tables should not be created")
	}
	s, _ := db.DB()
	s.Close()

	// Re-opening must be idempotent
	db, e = Open(p)
	if e != nil {
		t.Fatal(e)
	}
	s, _ = db.DB()
	defer s.Close()

	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	a, e := Encrypt(key, "secret")
	if e != nil {
		t.Fatal(e)
	}
	b, _ := Encrypt(key, "secret")
	if a == b {
		t.Fatal("nonce reused")
	}
	if v, e := Decrypt(key, a); e != nil || v != "secret" {
		t.Fatal(v, e)
	}
	bad := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("y", 32)))
	if _, e := Decrypt(bad, a); e == nil {
		t.Fatal("wrong key")
	}
}
