package store

import (
	"context"
	"os"

	"ezpanel/internal/localize"

	"gorm.io/gorm"
)

func SQLiteFreeBytes(db *gorm.DB) (int64, error) {
	var bytes int64
	err := db.Raw("SELECT freelist_count * page_size FROM pragma_freelist_count(), pragma_page_size()").Scan(&bytes).Error
	return bytes, err
}

func SQLiteDiskBytes(path string) int64 {
	var total int64
	for _, name := range []string{path, path + "-wal"} {
		if info, err := os.Stat(name); err == nil {
			total += info.Size()
		}
	}
	return total
}

func CompactSQLite(ctx context.Context, db *gorm.DB, path string) (int64, error) {
	db = db.WithContext(ctx)
	before := SQLiteDiskBytes(path)
	free, err := SQLiteFreeBytes(db)
	if err != nil {
		return 0, err
	}
	if free > 0 {
		if err := db.Exec("VACUUM").Error; err != nil {
			return 0, err
		}
	}
	var busy, pages, checkpointed int
	if err := db.Raw("PRAGMA wal_checkpoint(TRUNCATE)").Row().Scan(&busy, &pages, &checkpointed); err != nil {
		return 0, err
	}
	freed := max(0, before-SQLiteDiskBytes(path))
	if busy != 0 {
		return freed, localize.Error("error.sqlite_cleanup_checkpoint_busy")
	}
	return freed, nil
}
