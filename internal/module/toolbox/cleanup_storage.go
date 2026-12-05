package toolbox

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/store"
)

var (
	productionSnapshotName  = regexp.MustCompile(`^(online-[a-zA-Z0-9]{8}|[0-9]{8}T[0-9]{6}Z-[0-9]+)$`)
	developmentSnapshotName = regexp.MustCompile(`^dev-refresh-([0-9]{8}T[0-9]{6}Z)(-[a-zA-Z0-9]{6})?$`)
)

func expiredPanelSnapshots(installDir string) []string {
	dir := filepath.Join(installDir, ".snapshots")
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil
	}
	entries, _ := os.ReadDir(dir)
	type snapshot struct {
		path string
		time time.Time
	}
	var production, development []snapshot
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		switch {
		case productionSnapshotName.MatchString(entry.Name()):
			info, err := os.Lstat(filepath.Join(path, ".complete"))
			data, dataErr := os.Lstat(filepath.Join(path, "data"))
			if err == nil && info.Mode().IsRegular() && dataErr == nil && data.IsDir() {
				children, err := os.ReadDir(path)
				if err == nil && !slices.ContainsFunc(children, func(child os.DirEntry) bool {
					return strings.HasPrefix(child.Name(), "failed-")
				}) {
					production = append(production, snapshot{path, info.ModTime()})
				}
			}
		case developmentSnapshotName.MatchString(entry.Name()):
			name := developmentSnapshotName.FindStringSubmatch(entry.Name())
			stamp, _ := time.Parse("20060102T150405Z", name[1])
			// 早期开发部署只保存 panel 和 data，后续版本还保存服务单元。
			bin, binErr := os.Lstat(filepath.Join(path, "ezpanel"))
			unit, unitErr := os.Lstat(filepath.Join(path, "ezpanel.service"))
			legacyBin, legacyErr := os.Lstat(filepath.Join(path, "panel"))
			data, dataErr := os.Lstat(filepath.Join(path, "data"))
			current := binErr == nil && unitErr == nil && bin.Mode().IsRegular() && unit.Mode().IsRegular()
			legacy := legacyErr == nil && legacyBin.Mode().IsRegular()
			if !stamp.IsZero() && dataErr == nil && data.IsDir() && (current || legacy) {
				development = append(development, snapshot{path, stamp})
			}
		}
	}

	var paths []string
	for _, group := range [][]snapshot{production, development} {
		slices.SortFunc(group, func(a, b snapshot) int {
			if order := b.time.Compare(a.time); order != 0 {
				return order
			}
			return strings.Compare(b.path, a.path)
		})
		for _, entry := range group[min(3, len(group)):] {
			paths = append(paths, entry.path)
		}
	}
	return paths
}

func (m *Module) expiredTrash(ctx context.Context, cutoff time.Time) ([]store.TrashItem, error) {
	var rows []store.TrashItem
	if m.db == nil {
		return nil, nil
	}
	err := m.db.WithContext(ctx).Where("deleted_at < ?", cutoff.UTC()).Find(&rows).Error
	return rows, err
}

func (m *Module) expiredPanelTemp(layout config.Layout, cutoff time.Time) []string {
	// 工作目录由 mktemp 新建。以其时间判断归属，避免误判解包时保留旧时间戳的文件。
	if m.startedAt.Before(cutoff) {
		cutoff = m.startedAt
	}
	if info, err := os.Lstat(layout.TempDir()); err != nil || !info.IsDir() {
		return nil
	}
	var paths []string
	for _, dir := range append([]string{layout.TempDir()}, existingDirs([]string{filepath.Join(layout.TempDir(), "docker-build")})...) {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			name := entry.Name()
			known := dir == layout.TempDir() && (strings.HasPrefix(name, "ezpanel-webdav-") ||
				strings.HasPrefix(name, "cron-backup-") || strings.HasPrefix(name, "php-extension-")) ||
				dir != layout.TempDir() && strings.HasPrefix(name, "image-")
			if !known {
				continue
			}
			if info, err := entry.Info(); err == nil && (info.IsDir() || info.Mode().IsRegular()) && info.ModTime().Before(cutoff) {
				paths = append(paths, filepath.Join(dir, name))
			}
		}
	}
	return paths
}

func cleanupPathSize(path string) (int64, int) {
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		return info.Size(), 1
	}
	return statDirFiles(path, nil)
}

func (m *Module) cleanExpiredTrash(ctx context.Context, layout config.Layout, cutoff time.Time) (freed int64, count int, err error) {
	rows, err := m.expiredTrash(ctx, cutoff)
	if err != nil || len(rows) == 0 {
		return 0, 0, err
	}
	dir := filepath.Join(layout.TrashDir(), "files")
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	for _, row := range rows {
		if ctx.Err() != nil {
			return freed, count, errors.Join(err, ctx.Err())
		}
		if row.StoragePath != filepath.Join(dir, row.ID) || !filepath.IsLocal(row.ID) || filepath.Base(row.ID) != row.ID || row.ID == "." {
			err = errors.Join(err, &fs.PathError{Op: "trash", Path: row.StoragePath, Err: fs.ErrInvalid})
			continue
		}
		if removeErr := root.RemoveAll(row.ID); removeErr != nil {
			err = errors.Join(err, removeErr)
			continue
		}
		freed += row.Size
		count++
		// 磁盘删除成功后才删该条索引，失败记录仍可在回收站处理。
		err = errors.Join(err, m.db.WithContext(ctx).Delete(&row).Error)
	}
	return freed, count, err
}
