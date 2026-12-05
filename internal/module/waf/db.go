package waf

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"ezpanel/internal/localize"
)

const wafDBSchema = `
CREATE TABLE IF NOT EXISTS waf_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	occurred_at INTEGER NOT NULL,
	site_id TEXT NOT NULL,
	domain TEXT NOT NULL,
	scheme TEXT NOT NULL DEFAULT '',
	client_ip TEXT NOT NULL,
	reported_ip TEXT NOT NULL DEFAULT '',
	unverified_ip BOOLEAN NOT NULL DEFAULT 0,
	location TEXT NOT NULL DEFAULT '',
	method TEXT NOT NULL,
	uri TEXT NOT NULL,
	query_string TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	rule_group TEXT NOT NULL,
	rule_id TEXT NOT NULL,
	rule_name TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	matched_data TEXT NOT NULL DEFAULT '',
	match_bytes INTEGER NOT NULL DEFAULT 0,
	status_code INTEGER NOT NULL DEFAULT 403,
	raw_request TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_waf_events_time ON waf_events(occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_waf_events_site_time ON waf_events(site_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_waf_events_ip ON waf_events(client_ip, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_waf_events_group ON waf_events(rule_group, occurred_at DESC);

CREATE TABLE IF NOT EXISTS waf_bans (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ip TEXT NOT NULL,
	site_id TEXT NOT NULL DEFAULT '',
	location TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'manual',
	status TEXT NOT NULL DEFAULT 'active',
	unbanned_at INTEGER NOT NULL DEFAULT 0,
	duration INTEGER NOT NULL DEFAULT 0,
	nft_synced BOOLEAN NOT NULL DEFAULT 0,
	expires_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
DROP INDEX IF EXISTS idx_waf_bans_ip_site;
CREATE INDEX IF NOT EXISTS idx_waf_bans_expires ON waf_bans(expires_at);

CREATE TABLE IF NOT EXISTS waf_hourly_stats (
	hour_ts INTEGER NOT NULL,
	site_id TEXT NOT NULL,
	rule_group TEXT NOT NULL,
	blocked_count INTEGER NOT NULL DEFAULT 0,
	observed_count INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (hour_ts, site_id, rule_group)
);

CREATE TABLE IF NOT EXISTS waf_log_offsets (
	file_path TEXT PRIMARY KEY,
	inode INTEGER NOT NULL,
	offset INTEGER NOT NULL
);
`

// openWAFDB 打开独立的 waf.db（WAL 模式），避免高频攻击日志阻塞 panel.db。
func openWAFDB(path string) (*gorm.DB, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
	}
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{
		Logger:  logger.Default.LogMode(logger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	if path != ":memory:" {
		if err = os.Chmod(path, 0600); err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
	}
	if err = db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=5000; PRAGMA cache_size=-1000; PRAGMA temp_store=FILE;").Error; err != nil {
		_ = sqlDB.Close()
		return nil, localize.Wrap("error.failed_to_initialize_waf_db_pragma", 0, err)
	}
	if err = db.Exec(wafDBSchema).Error; err != nil {
		_ = sqlDB.Close()
		return nil, localize.Wrap("error.initializing_waf_db_table_structure_failed", 0, err)
	}
	for _, stmt := range []string{
		"ALTER TABLE waf_bans ADD COLUMN status TEXT NOT NULL DEFAULT 'active'",
		"ALTER TABLE waf_bans ADD COLUMN unbanned_at INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE waf_bans ADD COLUMN duration INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE waf_events ADD COLUMN raw_request TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE waf_events ADD COLUMN reported_ip TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE waf_events ADD COLUMN unverified_ip BOOLEAN NOT NULL DEFAULT 0",
		"ALTER TABLE waf_events ADD COLUMN match_bytes INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE waf_events ADD COLUMN scheme TEXT NOT NULL DEFAULT ''",
	} {
		if err = db.Exec(stmt).Error; err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column name") && !errors.Is(err, gorm.ErrInvalidDB) {
			_ = sqlDB.Close()
			return nil, localize.Wrap("error.moving_waf_bans_table_structure_failed", 0, err)
		}
	}
	if err = db.Exec("CREATE INDEX IF NOT EXISTS idx_waf_bans_ip_site_status ON waf_bans(ip, site_id, status);").Error; err != nil {
		_ = sqlDB.Close()
		return nil, localize.Wrap("error.initializing_waf_bans_index_failed", 0, err)
	}
	return db, nil
}
