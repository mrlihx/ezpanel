package sitemonitor

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
)

const monitorDBSchema = `
CREATE TABLE IF NOT EXISTS monitor_access_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	occurred_at INTEGER NOT NULL,
	site_id TEXT NOT NULL,
	host TEXT NOT NULL,
	scheme TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL,
	peer_ip TEXT NOT NULL DEFAULT '',
	country TEXT NOT NULL DEFAULT '',
	province TEXT NOT NULL DEFAULT '',
	city TEXT NOT NULL DEFAULT '',
	isp TEXT NOT NULL DEFAULT '',
	method TEXT NOT NULL,
	uri TEXT NOT NULL,
	status INTEGER NOT NULL,
	bytes_out INTEGER NOT NULL DEFAULT 0,
	bytes_in INTEGER NOT NULL DEFAULT 0,
	req_ms INTEGER NOT NULL DEFAULT 0,
	ua TEXT NOT NULL DEFAULT '',
	referer TEXT NOT NULL DEFAULT '',
	client_type TEXT NOT NULL DEFAULT '',
	spider_type TEXT NOT NULL DEFAULT '',
	is_pv BOOLEAN NOT NULL DEFAULT 0,
	is_slow BOOLEAN NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_mon_time ON monitor_access_logs(occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_mon_site_time ON monitor_access_logs(site_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_mon_site_slow ON monitor_access_logs(site_id, is_slow, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_mon_slow_time ON monitor_access_logs(is_slow, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_mon_spider_time ON monitor_access_logs(spider_type, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_mon_ip ON monitor_access_logs(ip, occurred_at DESC);

CREATE TABLE IF NOT EXISTS monitor_sessions (
	session_key TEXT PRIMARY KEY,
	site_id TEXT NOT NULL,
	date_str TEXT NOT NULL,
	ip TEXT NOT NULL,
	region TEXT NOT NULL DEFAULT '',
	entry_url TEXT NOT NULL DEFAULT '',
	last_url TEXT NOT NULL DEFAULT '',
	referer TEXT NOT NULL DEFAULT '',
	last_status INTEGER NOT NULL DEFAULT 200,
	started_at INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL,
	duration_sec INTEGER NOT NULL DEFAULT 0,
	page_views INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_sess_site_date ON monitor_sessions(site_id, date_str, last_seen_at DESC);
CREATE INDEX IF NOT EXISTS idx_sess_last_seen ON monitor_sessions(last_seen_at DESC);
CREATE INDEX IF NOT EXISTS idx_sess_date ON monitor_sessions(date_str, last_seen_at DESC);

CREATE TABLE IF NOT EXISTS monitor_log_offsets (
	file_path TEXT PRIMARY KEY,
	inode INTEGER NOT NULL,
	offset INTEGER NOT NULL
);
`

// openMonitorDB 打开独立的 sitemonitor.db（WAL 模式），避免高频日志写入阻塞 panel.db。
func openMonitorDB(path string) (*gorm.DB, error) {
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
		return nil, localize.Wrap("error.failed_to_initialize_site_db_pragma", 0, err)
	}
	if err = db.Exec(monitorDBSchema).Error; err != nil {
		_ = sqlDB.Close()
		return nil, localize.Wrap("error.initialization_of_table_structure_failed", 0, err)
	}
	if !db.Migrator().HasColumn(&AccessLogRow{}, "peer_ip") {
		if err = db.Exec("ALTER TABLE monitor_access_logs ADD COLUMN peer_ip TEXT NOT NULL DEFAULT ''").Error; err != nil {
			_ = sqlDB.Close()
			return nil, localize.Wrap("error.failed_to_migrate_website_monitor_connection_ip", 0, err)
		}
	}
	if !db.Migrator().HasColumn(&AccessLogRow{}, "scheme") {
		if err = db.Exec("ALTER TABLE monitor_access_logs ADD COLUMN scheme TEXT NOT NULL DEFAULT ''").Error; err != nil {
			_ = sqlDB.Close()
			return nil, localize.Wrap("error.failed_to_migrate_protocol_fields_in_website", 0, err)
		}
	}
	return db, nil
}

// CompactLogs 回收历史记录清理后留在 SQLite 中的空页。
func (m *Module) CompactLogs(ctx context.Context) (int64, error) {
	return store.CompactSQLite(ctx, m.monDB, filepath.Join(m.cfg.DataDir(), "sitemonitor.db"))
}
