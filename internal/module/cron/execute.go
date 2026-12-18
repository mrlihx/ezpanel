package cron

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/backup"
	"ezpanel/internal/module/database"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/shirou/gopsutil/v3/mem"
	"gorm.io/gorm"
)

const logTime = "2006-01-02 15:04:05"

var dbIdentifier = regexp.MustCompile(`^[a-zA-Z0-9_]{1,64}$`)

func (m *Module) executeWithRetryAndAlert(ctx context.Context, r store.CronJob, cfg jobConfig, log *task.Log) (any, error) {
	retries := cfg.RetryCount
	if retries < 0 {
		retries = 0
	}
	if retries > 5 {
		retries = 5
	}
	backoffFn := m.retryBackoff
	if backoffFn == nil {
		backoffFn = func(attempt int) time.Duration {
			sec := attempt * 2
			if sec > 10 {
				sec = 10
			}
			return time.Duration(sec) * time.Second
		}
	}

	var result any
	var err error
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 {
			wait := backoffFn(attempt)
			log.Event(localize.New("task.execution_failed_1_wait_then_we_ll", err, wait, fmt.Sprintf("%d", attempt), fmt.Sprintf("%d", retries)))
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return result, ctx.Err()
			case <-timer.C:
			}
		}
		result, err = m.execute(ctx, r, cfg, log)
		if err == nil || ctx.Err() != nil {
			break
		}
	}

	if err != nil && cfg.AlertOnFailure {
		m.mu.Lock()
		sender := m.alertSender
		m.mu.Unlock()
		if sender != nil {
			locale := localize.InContext(ctx)
			title := locale.Render(localize.New("cron.alert.failed_title", r.Name))
			body := locale.Render(localize.New("cron.alert.failed", r.Name, r.Type, retries+1, err))
			if alertErr := sender.SendAlert(ctx, cfg.AlertChannelIDs, title, body); alertErr != nil {
				log.Event(localize.New("task.failed_alarm_failed", alertErr))
			} else {
				log.Event(localize.New("task.sended_failed_alarm_notification"))
			}
		}
	}
	return result, err
}

func (m *Module) execute(ctx context.Context, r store.CronJob, cfg jobConfig, log *task.Log) (any, error) {
	remoteOnly := cfg.BackupStorageID != "" && cfg.BackupStorageID != "local" && !cfg.KeepLocal
	if remoteOnly {
		if err := os.MkdirAll(m.cfg.Layout().TempDir(), 0700); err != nil {
			return nil, err
		}
		dir, err := os.MkdirTemp(m.cfg.Layout().TempDir(), "cron-backup-")
		if err != nil {
			return nil, localize.Wrap("error.could_not_create_the_backup_staging_directory", 0, err)
		}
		defer os.RemoveAll(dir)
		cfg.BackupDirectory = dir
	} else if cfg.BackupDirectory != "" {
		dir, err := m.backupDirectory(cfg.BackupDirectory)
		if err != nil {
			return nil, err
		}
		cfg.BackupDirectory = dir
	}
	options := backup.ArchiveOptions{Directory: cfg.BackupDirectory, Temporary: remoteOnly}
	if cfg.ExcludeRules != "" {
		options.Exclude = strings.Split(cfg.ExcludeRules, "\n")
	}
	switch r.Type {
	case "restart_project":
		m.mu.Lock()
		restart := m.restartProject
		m.mu.Unlock()
		if restart == nil {
			return nil, localize.Error("error.project_services_are_not_ready")
		}
		log.Event(localize.New("task.restart_item", cfg.TargetName))
		return nil, restart(ctx, cfg.TargetID, log.Line)
	case "shell":
		script, err := os.ReadFile(cfg.ScriptPath)
		if err != nil {
			return nil, localize.Error("error.schedule_script_not_readable")
		}
		// 文件是新的输入边界，旧任务和外部编辑后的脚本也执行同一限制。
		if err = m.checkShell(string(script)); err != nil {
			return nil, err
		}
		result, e := executor.Stream(ctx, time.Duration(cfg.TimeoutSec)*time.Second, nil, log.Line, "/bin/bash", cfg.ScriptPath)
		log.ExitCode(result.ExitCode)
		return nil, e
	case "backup_db":
		if !cfg.AllDatabases {
			id, err := m.backupDatabase(ctx, r, cfg, cfg.TargetName, remoteOnly, log)
			if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, database.ErrDatabaseMissing) {
				m.disableInvalid(r.ID, "cron.disabled.database_target_missing")
			}
			if id == "" {
				return nil, err
			}
			return map[string]any{"backupId": id}, err
		}
		names, err := m.databases.BackupDatabaseNames(ctx, cfg.TargetID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				m.disableInvalid(r.ID, "cron.disabled.database_server_missing")
			}
			return nil, err
		}
		if len(names) == 0 {
			return nil, localize.Error("error.no_backup_business_database")
		}
		log.Event(localize.New("task.total_business_database_back_up_by_library", fmt.Sprintf("%d", len(names))))
		batch := task.BatchResult{Results: []task.ItemResult{}}
		for i, name := range names {
			if err := ctx.Err(); err != nil {
				return batch, err
			}
			log.Line("")
			log.Line(fmt.Sprintf("──────────────── [%d/%d] %s ────────────────", i+1, len(names), name))
			started := time.Now()
			log.Event(localize.New("task.start_backup_database", name))
			_, err := m.backupDatabase(ctx, r, cfg, name, remoteOnly, log)
			item := task.ItemResult{Target: name, Msg: localize.Encode(localize.New("task.backup_succeeded"))}
			if err != nil {
				item.Code = response.System
				item.Msg = localize.StoreError(err)
				batch.FailedCount++
			} else {
				batch.SuccessCount++
			}
			finished := time.Now()
			status := localize.New("cron.backup.succeeded")
			if err != nil {
				status = localize.New("cron.backup.failed")
			}
			log.Event(localize.New("file.task_result", name, localize.StoredArgument(item.Msg)))
			log.Event(localize.New("task.in_seconds", fmt.Sprintf("%s", finished.In(m.location).Format(logTime)), status, name, fmt.Sprintf("%.2f", finished.Sub(started).Seconds())))
			log.Line("────────────────────────────────────────────────")
			batch.Results = append(batch.Results, item)
		}
		if batch.FailedCount > 0 {
			return batch, localize.Error("error.database_backup_failed_see_library_by_file")
		}
		return batch, nil
	case "backup_site":
		var sites []store.Website
		q := m.db.Where("root <> ?", "")
		if !cfg.AllSites {
			q = q.Where("id = ?", cfg.TargetID)
		}
		if e := q.Order("id").Find(&sites).Error; e != nil {
			return nil, localize.Error("error.static_webshot_access_failed")
		}
		if len(sites) == 0 {
			if !cfg.AllSites {
				m.disableInvalid(r.ID, "cron.disabled.static_site_missing")
			}
			return nil, localize.Error("error.no_static_website_to_back_up")
		}
		if !cfg.AllSites && cfg.SkipDisabledSite && !sites[0].Enabled {
			log.Event(localize.New("task.site_disabled_skip_the_backup"))
			return nil, nil
		}
		batch := task.BatchResult{Results: []task.ItemResult{}}
		for i, site := range sites {
			if e := ctx.Err(); e != nil {
				return batch, e
			}
			if i > 0 {
				log.Line("")
			}
			if cfg.SkipDisabledSite && !site.Enabled {
				if len(sites) > 1 {
					log.Line(fmt.Sprintf("──────────────── [%d/%d] %s ────────────────", i+1, len(sites), site.Name))
				}
				log.Event(localize.New("task.site_disabled_skip_backup", fmt.Sprintf("%s", site.Name)))
				batch.Results = append(batch.Results, task.ItemResult{Target: site.Name, Msg: localize.Encode(localize.New("task.site_backup_skipped"))})
				continue
			}
			started := time.Now()
			if len(sites) > 1 {
				log.Line(fmt.Sprintf("════════════════ [%d/%d] %s ════════════════", i+1, len(sites), site.Name))
			} else {
				log.Line("════════════════════════════════════════════════")
			}
			log.Event(localize.New("task.start_back_up_website", fmt.Sprintf("%s", started.In(m.location).Format(logTime)), fmt.Sprintf("%s", site.Name)))
			release := func() {}
			var e error
			if cfg.AllSites {
				release, e = m.tasks.Acquire("website:" + site.ID)
			}
			if e == nil {
				e = m.backupSite(ctx, r, cfg, site.ID, log, options)
				release()
			}
			item := task.ItemResult{Target: site.Name}
			if e != nil {
				item.Code = response.System
				item.Msg = localize.StoreError(e)
				batch.FailedCount++
				log.Event(localize.New("task.failure_reason", localize.StoredArgument(item.Msg)))
			} else {
				item.Msg = localize.Encode(localize.New("task.backup_succeeded"))
				batch.SuccessCount++
			}
			finished := time.Now()
			status := localize.New("cron.backup.succeeded")
			if e != nil {
				status = localize.New("cron.backup.failed")
			}
			log.Event(localize.New("task.in_seconds", fmt.Sprintf("%s", finished.In(m.location).Format(logTime)), status, fmt.Sprintf("%s", site.Name), fmt.Sprintf("%.2f", finished.Sub(started).Seconds())))
			log.Line("════════════════════════════════════════════════")
			batch.Results = append(batch.Results, item)
		}
		if batch.FailedCount > 0 {
			return batch, localize.Error("error.some_site_backup_failed_please_check_the")
		}
		return batch, nil
	case "backup_directory":
		backup, err := m.backups.CreateDirectory(ctx, cfg.DirectoryPath, r.ID, log, options)
		if err != nil {
			return nil, err
		}
		result := map[string]any{"backupId": backup.ID}
		if err = m.backups.MoveToStorage(ctx, "site", backup.ID, cfg.BackupStorageID, cfg.BackupDirectory, cfg.KeepLocal, log); err != nil {
			if remoteOnly {
				return nil, err
			}
			return result, err
		}
		return result, m.rotateSite(ctx, r, cfg, "", log)
	case "url":
		return m.visitURL(ctx, cfg.urlSettings, log)
	case "renew_certificate":
		m.mu.Lock()
		renew := m.renewCertificates
		m.mu.Unlock()
		if renew == nil {
			return nil, localize.Error("error.certificate_autorenewal_service_not_initialized")
		}
		return renew(ctx, cfg.RenewBeforeDays, log)
	case "free_memory":
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		before, e := mem.VirtualMemoryWithContext(ctx)
		if e != nil {
			return nil, localize.Error("error.memory_status_reading_failed")
		}
		path, e := executor.LookPath("sync")
		if e != nil {
			return nil, e
		}
		result, e := executor.Run(ctx, 30*time.Second, path)
		log.ExitCode(result.ExitCode)
		if e != nil {
			return nil, localize.Error("error.sync_execution_failed_cache_not_cleared")
		}
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		if e = os.WriteFile("/proc/sys/vm/drop_caches", []byte("3\n"), 0200); e != nil {
			return nil, localize.Error("error.cache_cleanup_failed_only_permissiond_linux_environment")
		}
		after, e := mem.VirtualMemoryWithContext(ctx)
		if e != nil {
			return nil, localize.Error("error.cache_cleared_but_post_execution_memory_read")
		}
		log.Event(localize.New("task.available_memory_bytes_cleaning_only_recoverable_caches", fmt.Sprintf("%d", before.Available), fmt.Sprintf("%d", after.Available)))
		return map[string]any{"availableBefore": before.Available, "availableAfter": after.Available}, nil
	}
	return nil, localize.Error("error.invalid_task_type")
}
func (m *Module) disableInvalid(id, reason string) {
	m.mu.Lock()
	if entryID, ok := m.entries[id]; ok {
		m.engine.Remove(entryID)
		delete(m.entries, id)
	}
	m.mu.Unlock()
	m.db.Model(&store.CronJob{}).Where("id = ?", id).Updates(map[string]any{"enabled": false, "disabled_reason": reason})
}
func (m *Module) backupSite(ctx context.Context, r store.CronJob, cfg jobConfig, id string, log *task.Log, options backup.ArchiveOptions) (err error) {
	backup, err := m.backups.CreateSite(ctx, id, r.ID, log, options)
	defer func() { m.backups.ReportSiteBackup(id, backup.ID, log.TaskID(), err) }()
	if err != nil {
		return err
	}
	if err = m.backups.MoveToStorage(ctx, "site", backup.ID, cfg.BackupStorageID, cfg.BackupDirectory, cfg.KeepLocal, log); err != nil {
		return err
	}
	return m.rotateSite(ctx, r, cfg, id, log)
}
func (m *Module) backupDatabase(ctx context.Context, r store.CronJob, cfg jobConfig, name string, remoteOnly bool, log *task.Log) (string, error) {
	row, err := m.databases.Backup(ctx, cfg.TargetID, name, r.ID, log, cfg.BackupDirectory, remoteOnly)
	if err != nil {
		return "", err
	}
	if err = m.backups.MoveToStorage(ctx, "database", row.ID, cfg.BackupStorageID, cfg.BackupDirectory, cfg.KeepLocal, log); err != nil {
		if remoteOnly {
			return "", err
		}
		return row.ID, err
	}
	return row.ID, m.rotateDatabase(ctx, r, cfg, name, log)
}

func (m *Module) backupRetentionQuery(cronID, storageID string) *gorm.DB {
	query := m.db.Where("cron_job_id = ?", cronID)
	if storageID == "" || storageID == "local" {
		return query.Where("storage_type = ?", "local")
	}
	return query.Where("storage_type = ? AND storage_id = ?", "remote", storageID)
}

// selectGFSToDelete returns indices (in a newest-first slice of timestamps) to prune under GFS policy.
// Always retains index 0 (newest backup), plus latest backup per distinct day/week/month up to configured limits.
func selectGFSToDelete(times []time.Time, keepDaily, keepWeekly, keepMonthly int, loc *time.Location) []int {
	if len(times) <= 1 {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}
	keep := make([]bool, len(times))
	keep[0] = true

	dailySeen := make(map[string]struct{})
	weeklySeen := make(map[string]struct{})
	monthlySeen := make(map[string]struct{})

	for i, ts := range times {
		t := ts.In(loc)
		dayKey := t.Format("2006-01-02")
		if len(dailySeen) < keepDaily {
			if _, ok := dailySeen[dayKey]; !ok {
				dailySeen[dayKey] = struct{}{}
				keep[i] = true
			}
		}
		yr, wk := t.ISOWeek()
		weekKey := fmt.Sprintf("%04d-W%02d", yr, wk)
		if len(weeklySeen) < keepWeekly {
			if _, ok := weeklySeen[weekKey]; !ok {
				weeklySeen[weekKey] = struct{}{}
				keep[i] = true
			}
		}
		monthKey := t.Format("2006-01")
		if len(monthlySeen) < keepMonthly {
			if _, ok := monthlySeen[monthKey]; !ok {
				monthlySeen[monthKey] = struct{}{}
				keep[i] = true
			}
		}
	}

	var toDelete []int
	for i, kept := range keep {
		if !kept {
			toDelete = append(toDelete, i)
		}
	}
	return toDelete
}

func (m *Module) rotateDatabase(ctx context.Context, r store.CronJob, cfg jobConfig, name string, log *task.Log) error {
	var rows []store.DBBackup
	query := m.backupRetentionQuery(r.ID, cfg.BackupStorageID).Where("server_id = ? AND database = ?", cfg.TargetID, name)
	if cfg.RetentionMode == "gfs" {
		var all []store.DBBackup
		if e := query.Order("created_at DESC,id DESC").Find(&all).Error; e != nil {
			return e
		}
		times := make([]time.Time, len(all))
		for i, b := range all {
			times[i] = b.CreatedAt
		}
		for _, idx := range selectGFSToDelete(times, cfg.KeepDaily, cfg.KeepWeekly, cfg.KeepMonthly, m.location) {
			rows = append(rows, all[idx])
		}
		log.Event(localize.New("task.clean_up_obsolete_backups_using_the_gfs", fmt.Sprintf("%d", cfg.KeepDaily), fmt.Sprintf("%d", cfg.KeepWeekly), fmt.Sprintf("%d", cfg.KeepMonthly), fmt.Sprintf("%d", len(rows))))
	} else {
		if e := query.Order("created_at DESC,id DESC").Offset(r.KeepCount).Find(&rows).Error; e != nil {
			return e
		}
		log.Event(localize.New("task.clear_expired_backups_and_keep_up_to", fmt.Sprintf("%d", r.KeepCount), fmt.Sprintf("%d", len(rows))))
	}
	for _, b := range rows {
		if e := m.backups.RemoveFile(ctx, b.BackupFile, b.FilePath); e != nil {
			return localize.Error("error.the_new_backup_works_the_old_backup")
		}
		if e := m.db.Delete(&b).Error; e != nil {
			return localize.Error("error.old_backup_file_cleared_but_log_deleted")
		}
		if b.FilePath != "" {
			log.Event(localize.New("task.local_expired_backup_removed", b.FilePath))
		}
		if b.RemoteKey != "" {
			log.Event(localize.New("task.deleted_expired_remote_backup", m.backups.StorageName(b.StorageID), b.RemoteKey))
		}
	}
	return nil
}
func (m *Module) rotateSite(ctx context.Context, r store.CronJob, cfg jobConfig, siteID string, log *task.Log) error {
	var rows []store.SiteBackup
	query := m.backupRetentionQuery(r.ID, cfg.BackupStorageID)
	if siteID == "" {
		query = query.Where("website_id IS NULL AND site_name = ?", cfg.DirectoryPath)
	} else {
		query = query.Where("website_id = ?", siteID)
	}
	if cfg.RetentionMode == "gfs" {
		var all []store.SiteBackup
		if e := query.Order("created_at DESC,id DESC").Find(&all).Error; e != nil {
			return e
		}
		times := make([]time.Time, len(all))
		for i, b := range all {
			times[i] = b.CreatedAt
		}
		for _, idx := range selectGFSToDelete(times, cfg.KeepDaily, cfg.KeepWeekly, cfg.KeepMonthly, m.location) {
			rows = append(rows, all[idx])
		}
		log.Event(localize.New("task.clean_up_obsolete_backups_using_the_gfs", fmt.Sprintf("%d", cfg.KeepDaily), fmt.Sprintf("%d", cfg.KeepWeekly), fmt.Sprintf("%d", cfg.KeepMonthly), fmt.Sprintf("%d", len(rows))))
	} else {
		if e := query.Order("created_at DESC,id DESC").Offset(r.KeepCount).Find(&rows).Error; e != nil {
			return e
		}
		log.Event(localize.New("task.clear_expired_backups_and_keep_up_to", fmt.Sprintf("%d", r.KeepCount), fmt.Sprintf("%d", len(rows))))
	}
	for _, b := range rows {
		if e := m.backups.RemoveFile(ctx, b.BackupFile, b.FilePath); e != nil {
			return localize.Error("error.the_new_backup_works_the_old_backup")
		}
		if e := m.db.Delete(&b).Error; e != nil {
			return localize.Error("error.old_backup_file_cleared_but_log_deleted")
		}
		if b.FilePath != "" {
			log.Event(localize.New("task.local_expired_backup_removed", b.FilePath))
		}
		if b.RemoteKey != "" {
			log.Event(localize.New("task.deleted_expired_remote_backup", m.backups.StorageName(b.StorageID), b.RemoteKey))
		}
	}
	return nil
}
