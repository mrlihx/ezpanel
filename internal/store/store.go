package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"ezpanel/internal/localize"
)

//go:embed schema.sql
var schema string

func ID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}

func Open(path string) (*gorm.DB, error) {
	db, e := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), NowFunc: func() time.Time { return time.Now().UTC() }})
	if e != nil {
		return nil, e
	}
	sql, e := db.DB()
	if e != nil {
		return nil, e
	}
	sql.SetMaxOpenConns(1)
	fail := func(e error) (*gorm.DB, error) { sql.Close(); return nil, e }
	if path != ":memory:" {
		if e = os.Chmod(path, 0600); e != nil {
			return fail(e)
		}
	}
	if e = db.Exec("PRAGMA foreign_keys=ON").Error; e != nil {
		return fail(e)
	}
	if e = db.Exec("PRAGMA busy_timeout=5000").Error; e != nil {
		return fail(e)
	}
	if e = db.Exec("PRAGMA cache_size=-1000").Error; e != nil {
		return fail(e)
	}
	if e = db.Exec("PRAGMA temp_store=FILE").Error; e != nil {
		return fail(e)
	}
	if e = db.Exec(schema).Error; e != nil {
		return fail(e)
	}
	for _, col := range []struct{ name, definition string }{
		{"app_store_id", "TEXT NOT NULL DEFAULT ''"},
		{"app_store_revision", "INTEGER NOT NULL DEFAULT 0"},
		{"app_store_startup_timeout", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if !db.Migrator().HasColumn(&DockerComposeProject{}, col.name) {
			if e = db.Exec("ALTER TABLE docker_compose_projects ADD COLUMN " + col.name + " " + col.definition).Error; e != nil {
				return fail(e)
			}
		}
	}
	if !db.Migrator().HasColumn(&Website{}, "ssl_bindings") {
		if e = db.Migrator().AddColumn(&Website{}, "ssl_bindings"); e != nil {
			return fail(e)
		}
	}
	if !db.Migrator().HasColumn(&Website{}, "runtime_host_port") {
		if e = db.Exec("ALTER TABLE websites ADD COLUMN runtime_host_port INTEGER NOT NULL DEFAULT 0").Error; e != nil {
			return fail(e)
		}
	}
	if !db.Migrator().HasColumn(&Website{}, "runtime_expose_port") {
		if e = db.Exec("ALTER TABLE websites ADD COLUMN runtime_expose_port INTEGER NOT NULL DEFAULT 0").Error; e != nil {
			return fail(e)
		}
	}
	if !db.Migrator().HasColumn(&Website{}, "legacy_php_fallback") {
		if e = db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("ALTER TABLE websites ADD COLUMN legacy_php_fallback INTEGER NOT NULL DEFAULT 0").Error; err != nil {
				return err
			}
			// 现有 PHP 站点继续使用原来的入口回退，直到重新保存伪静态。
			return tx.Exec("UPDATE websites SET legacy_php_fallback = 1 WHERE type = 'static' AND php_version <> ''").Error
		}); e != nil {
			return fail(e)
		}
	}
	for _, column := range []string{"config_override", "config_base_revision"} {
		if !db.Migrator().HasColumn(&Website{}, column) {
			if e = db.Exec("ALTER TABLE websites ADD COLUMN " + column + " TEXT NOT NULL DEFAULT ''").Error; e != nil {
				return fail(e)
			}
		}
	}
	if !db.Migrator().HasColumn(&DatabaseMetadata{}, "additional_hosts") {
		if e = db.Exec("ALTER TABLE db_metadata ADD COLUMN additional_hosts TEXT NOT NULL DEFAULT ''").Error; e != nil {
			return fail(e)
		}
	}
	for _, col := range []struct {
		name string
		ddl  string
	}{
		{"geo_block_foreign", "ALTER TABLE waf_site_policies ADD COLUMN geo_block_foreign BOOLEAN NOT NULL DEFAULT 0"},
		{"geo_block_domestic", "ALTER TABLE waf_site_policies ADD COLUMN geo_block_domestic BOOLEAN NOT NULL DEFAULT 0"},
		{"cdn_enabled", "ALTER TABLE waf_site_policies ADD COLUMN cdn_enabled BOOLEAN NOT NULL DEFAULT 0"},
		{"cdn_config_json", "ALTER TABLE waf_site_policies ADD COLUMN cdn_config_json TEXT NOT NULL DEFAULT ''"},
		{"crawler_protect", "ALTER TABLE waf_site_policies ADD COLUMN crawler_protect BOOLEAN NOT NULL DEFAULT 0"},
		{"config_json", "ALTER TABLE waf_site_policies ADD COLUMN config_json TEXT NOT NULL DEFAULT ''"},
		{"inherit_mode", "ALTER TABLE waf_site_policies ADD COLUMN inherit_mode BOOLEAN NOT NULL DEFAULT 0"},
		{"protection_enabled", "ALTER TABLE waf_site_policies ADD COLUMN protection_enabled BOOLEAN"},
	} {
		if !db.Migrator().HasColumn("waf_site_policies", col.name) {
			if e = db.Exec(col.ddl).Error; e != nil {
				return fail(e)
			}
		}
	}
	for _, col := range []struct {
		name string
		ddl  string
	}{
		{"role", "ALTER TABLE users ADD COLUMN role TEXT NOT NULL DEFAULT 'admin'"},
		{"permissions", "ALTER TABLE users ADD COLUMN permissions TEXT NOT NULL DEFAULT '*'"},
		{"disabled", "ALTER TABLE users ADD COLUMN disabled BOOLEAN NOT NULL DEFAULT 0"},
		{"is_system", "ALTER TABLE users ADD COLUMN is_system BOOLEAN NOT NULL DEFAULT 0"},
		{"language", "ALTER TABLE users ADD COLUMN language TEXT NOT NULL DEFAULT ''"},
	} {
		if !db.Migrator().HasColumn(&User{}, col.name) {
			if e = db.Exec(col.ddl).Error; e != nil {
				return fail(e)
			}
		}
	}
	if e = db.AutoMigrate(&APIToken{}); e != nil {
		return fail(e)
	}
	var sysCount int64
	if e = db.Model(&User{}).Where("is_system = ?", true).Count(&sysCount).Error; e != nil {
		return fail(e)
	}
	if sysCount == 0 {
		var first User
		if err := db.Order("id ASC").First(&first).Error; err == nil {
			if e = db.Model(&first).Updates(map[string]any{"is_system": true, "role": "admin"}).Error; e != nil {
				return fail(e)
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fail(err)
		}
	}
	registerOpLogCallbacks(db, path)
	return db, nil
}

func aead(key string) (cipher.AEAD, error) {
	b, e := base64.StdEncoding.DecodeString(key)
	if e != nil || len(b) != 32 {
		return nil, localize.Error("error.aes_key_invalid")
	}
	c, e := aes.NewCipher(b)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(c)
}

func Encrypt(key, value string) (string, error) {
	a, e := aead(key)
	if e != nil {
		return "", e
	}
	n := make([]byte, a.NonceSize())
	if _, e = rand.Read(n); e != nil {
		return "", e
	}
	return base64.StdEncoding.EncodeToString(a.Seal(n, n, []byte(value), nil)), nil
}

func Decrypt(key, value string) (string, error) {
	a, e := aead(key)
	if e != nil {
		return "", e
	}
	b, e := base64.StdEncoding.DecodeString(value)
	if e != nil || len(b) < a.NonceSize() {
		return "", localize.Error("error.secret_is_invalid")
	}
	out, e := a.Open(nil, b[:a.NonceSize()], b[a.NonceSize():], nil)
	if e != nil {
		return "", localize.Error("error.unable_to_decrypt_check_configuration_key")
	}
	return string(out), nil
}

// DisableTargetJobs 保留已生成备份，仅停用指向已删除目标的单目标计划。
func DisableTargetJobs(tx *gorm.DB, kind, id, targetName, reason string) error {
	var jobs []CronJob
	if e := tx.Where("type = ?", kind).Find(&jobs).Error; e != nil {
		return e
	}
	for _, job := range jobs {
		var cfg struct {
			TargetID   string `json:"targetId"`
			AllSites   bool   `json:"allSites"`
			TargetName string `json:"targetName"`
		}
		if e := json.Unmarshal([]byte(job.Config), &cfg); e != nil {
			return localize.Error("error.planned_task_configuration_is_corrupted_target_not")
		}
		if cfg.TargetID == id && !cfg.AllSites && (targetName == "" || cfg.TargetName == targetName) {
			if e := tx.Model(&job).Updates(map[string]any{"enabled": false, "disabled_reason": reason}).Error; e != nil {
				return e
			}
		}
	}
	return nil
}

// SystemLocale 使用系统管理员的面板语言处理后台生成的内容。
func SystemLocale(db *gorm.DB) localize.Locale {
	var user User
	if db != nil && db.Select("language").Where("is_system = ?", true).Take(&user).Error == nil {
		if locale := localize.Locale(user.Language); locale.Valid() {
			return locale
		}
	}
	return localize.Chinese
}
