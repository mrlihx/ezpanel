package backup

import (
	"context"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v3/disk"
)

type ArchiveOptions struct {
	Directory string
	Exclude   []string
	Temporary bool
}

func (m *Module) CreateDirectory(ctx context.Context, source, cronID string, log *task.Log, options ArchiveOptions) (store.SiteBackup, error) {
	var backup store.SiteBackup
	path, size, err := m.archiveDirectory(ctx, source, filepath.Base(source), "directory", log, options)
	if err != nil {
		return backup, err
	}
	backup = store.SiteBackup{BackupFile: store.BackupFile{FileName: filepath.Base(path), StorageType: "local", Method: "automatic"}, ID: store.ID(), SiteName: source, FilePath: path, Size: size, CronJobID: &cronID, CreatedAt: time.Now().UTC()}
	if err = m.db.Create(&backup).Error; err != nil {
		os.Remove(path)
		return backup, localize.Error("error.backup_directory_registration_failed")
	}
	log.Event(localize.New("task.backup_registered_at", source, backup.ID))
	return backup, nil
}

func (m *Module) archiveDirectory(ctx context.Context, source, label, kind string, log *task.Log, options ArchiveOptions) (string, int64, error) {
	policy, e := pathsafe.New(m.cfg.InstallDir)
	if e != nil {
		return "", 0, e
	}
	root, e := policy.Check(source, false)
	if e != nil {
		return "", 0, localize.Error("error.backup_source_not_readable_or_pointed_to")
	}
	info, e := os.Stat(root)
	if e != nil || !info.IsDir() {
		return "", 0, localize.Error("error.backup_source_must_be_a_directory")
	}
	if e := policy.CheckTree(root); e != nil {
		return "", 0, localize.Error("error.backup_source_contains_a_protected_directory")
	}
	destination := options.Directory
	if destination == "" {
		destination = m.cfg.Current().BackupRoot
	}
	name := pathsafe.BackupName(label)
	dir := filepath.Join(destination, kind, name)
	if !options.Temporary {
		if _, err := policy.Check(dir, true); err != nil {
			return "", 0, localize.Error("error.backup_directory_is_not_available_or_pointed")
		}
	}
	if pathsafe.Contains(root, dir) {
		return "", 0, localize.Error("error.backup_directory_is_in_the_source_directory")
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", 0, localize.Error("error.backup_directory_is_not_written")
	}
	realDir, e := filepath.EvalSymlinks(dir)
	if e != nil || pathsafe.Contains(root, realDir) {
		return "", 0, localize.Error("error.the_actual_backup_directory_is_not_available")
	}
	if kind == "site" {
		log.Event(localize.New("task.website_root", root))
	} else {
		log.Event(localize.New("task.backup_directory", root))
	}
	var sourceSize int64
	e = filepath.WalkDir(root, func(entryPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if entryPath == root {
			return nil
		}
		relative := strings.TrimPrefix(entryPath, root+string(filepath.Separator))
		for _, rule := range options.Exclude {
			target := d.Name()
			if strings.Contains(rule, "/") {
				target = filepath.ToSlash(relative)
			}
			if matched, _ := path.Match(rule, target); matched {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			sourceSize += info.Size()
		}
		return nil
	})
	if e != nil {
		return "", 0, localize.Wrap("error.failed_to_calculate_the_backup_directory_size", 0, e)
	}
	log.Event(localize.New("task.size_of_directory_to_include_backup_bytes", fmt.Sprintf("%d", sourceSize), fmt.Sprintf("%.2f", float64(sourceSize)/(1<<20))))
	if len(options.Exclude) != 0 {
		log.Event(localize.New("task.exclusion_rules", strings.Join(options.Exclude, "，")))
	} else {
		log.Event(localize.New("task.no_exclusion_rules"))
	}
	if usage, err := disk.Usage(realDir); err == nil {
		log.Event(localize.New("task.available_disk_space_gib_free_inodes", fmt.Sprintf("%.2f", float64(usage.Free)/(1<<30)), fmt.Sprintf("%d", usage.InodesFree)))
	}
	location, err := time.LoadLocation(m.cfg.Current().Timezone)
	if err != nil {
		location = time.UTC
	}
	path := filepath.Join(dir, name+"_"+time.Now().In(location).Format("20060102")+"_"+strconv.Itoa(rand.IntN(900000)+100000)+".tar.gz")
	part := path + ".part"
	file, e := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", 0, localize.Error("error.backup_file_creation_failed")
	}
	defer func() { file.Close(); os.Remove(part) }()
	tar, e := executor.LookPath("tar")
	if e != nil {
		return "", 0, e
	}
	args := []string{"-czf", "-", "-C", root}
	if len(options.Exclude) > 0 {
		args = append(args, "--wildcards", "--no-wildcards-match-slash")
	}
	for _, rule := range options.Exclude {
		if strings.Contains(rule, "/") {
			args = append(args, "--anchored", "--exclude=./"+rule)
		} else {
			args = append(args, "--no-anchored", "--exclude="+rule)
		}
	}
	started := time.Now()
	log.Event(localize.New("task.zoom_start_compressing_files", started.In(location).Format("2006-01-02 15:04:05 MST")))
	result, e := executor.Pipe(ctx, time.Hour, nil, nil, file, tar, append(args, "--", ".")...)
	log.ExitCode(result.ExitCode)
	if result.Stderr != "" {
		log.Line(result.Stderr)
	}
	if e != nil {
		return "", 0, localize.Error("error.the_archive_failed_and_the_backup_was")
	}
	if e = file.Sync(); e != nil {
		return "", 0, e
	}
	if e = file.Close(); e != nil {
		return "", 0, e
	}
	if e = os.Link(part, path); e != nil {
		return "", 0, e
	}
	st, e := os.Stat(path)
	if e != nil {
		os.Remove(path)
		return "", 0, e
	}
	finished := time.Now()
	log.Event(localize.New("task.compressed_in_seconds_archive_size_bytes", fmt.Sprintf("%s", finished.In(location).Format("2006-01-02 15:04:05 MST")), fmt.Sprintf("%.2f", finished.Sub(started).Seconds()), fmt.Sprintf("%d", st.Size())))
	if options.Temporary {
		log.Event(localize.New("task.archive_ready_to_upload", filepath.Base(path)))
	} else {
		log.Event(localize.New("task.local_backup", path))
	}
	return path, st.Size(), nil
}
