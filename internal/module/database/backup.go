package database

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

var errClient = localize.Error("error.missing_database_compatible_client_install_mysql_client")

var (
	clientHelpMu    sync.RWMutex
	clientHelpCache = map[string]string{}
)

func cachedClientHelp(path string) (string, bool) {
	clientHelpMu.RLock()
	text, ok := clientHelpCache[path]
	clientHelpMu.RUnlock()
	return text, ok
}

func storeClientHelp(path, text string) {
	clientHelpMu.Lock()
	if len(clientHelpCache) >= 32 {
		clear(clientHelpCache)
	}
	clientHelpCache[path] = text
	clientHelpMu.Unlock()
}

func clientPath(kind string, dump bool) (string, error) {
	names := []string{"mysql", "mariadb"}
	if kind == "mariadb" || kind == "" {
		names = []string{"mariadb", "mysql"}
	}
	if dump {
		for i := range names {
			if names[i] == "mariadb" {
				names[i] = "mariadb-dump"
			} else {
				names[i] = "mysqldump"
			}
		}
	}
	for _, name := range names {
		if p, e := executor.LookPath(name); e == nil {
			return p, nil
		}
	}
	return "", errClient
}
func usesContainerClient(s store.DBServer) bool {
	return s.InstanceID != "" || (s.IsLocal && strings.HasSuffix(filepath.ToSlash(s.SocketPath), "/apps/mysql/default/run/mysql.sock"))
}

func clientExecutable(s store.DBServer, dump bool) (string, error) {
	if usesContainerClient(s) {
		path, err := executor.LookPath("docker")
		if err != nil {
			return "", localize.Error("error.docker_not_found_unable_to_run_database")
		}
		return path, nil
	}
	return clientPath(s.Type, dump)
}

func (m *Module) client(ctx context.Context, s store.DBServer, dump bool) (string, []string, []string, error) {
	path, err := clientExecutable(s, dump)
	if err != nil {
		return "", nil, nil, err
	}
	if usesContainerClient(s) {
		command := "mysql"
		if dump {
			command = "mysqldump"
		}
		password := ""
		if s.PasswordEnc != "" {
			password, err = store.Decrypt(m.cfg.AESKey, s.PasswordEnc)
			if err != nil {
				return "", nil, nil, err
			}
		}
		env := append(executor.DefaultEnv(), "MYSQL_PWD="+password)
		container := "ezpanel-mysql"
		connection := []string{"--protocol=SOCKET", "--socket=" + s.SocketPath}
		if s.InstanceID != "" {
			instance, err := m.packages.RunningDatabaseInstance(ctx, s.Type, s.InstanceID, s.Port)
			if err != nil {
				return "", nil, nil, err
			}
			if instance.ContainerIP == "" {
				return "", nil, nil, localize.Error("error.selected_instance_not_connected_to_docker_network")
			}
			container = instance.ContainerID
			connection = []string{"--protocol=TCP", "--host=" + instance.ContainerIP, "--port=" + strconv.Itoa(instance.ContainerPort)}
		}
		args := []string{"exec", "-i", "-e", "MYSQL_PWD", container, command, "--no-defaults", "--user=" + s.Username, "--default-character-set=utf8mb4"}
		return path, append(args, connection...), env, nil
	}
	text, ok := cachedClientHelp(path)
	if !ok {
		help, helpErr := executor.Run(ctx, 10*time.Second, path, "--no-defaults", "--help")
		if helpErr != nil {
			return "", nil, nil, localize.Error("error.could_not_check_database_client_function")
		}
		text = help.Stdout + help.Stderr
		storeClientHelp(path, text)
	}
	var e error
	isMaria := strings.Contains(strings.ToLower(text), "mariadb")
	args := []string{"--no-defaults", "--user=" + s.Username, "--default-character-set=utf8mb4"}
	// mysql 与 mysqldump 支持的参数不同，以实际客户端能力为准。
	if strings.Contains(text, "--connect-timeout") {
		args = append(args, "--connect-timeout=5")
	}
	if s.Network == "unix" {
		args = append(args, "--protocol=SOCKET", "--socket="+s.SocketPath)
	} else {
		args = append(args, "--protocol=TCP", "--host="+s.Host, "--port="+strconv.Itoa(s.Port))
		if s.TLSMode == "verify" {
			if s.TLSServerName != "" && s.TLSServerName != s.Host {
				return "", nil, nil, localize.Error("error.this_client_cannot_overwrite_the_tls_hostname")
			}
			if isMaria {
				if !strings.Contains(text, "ssl-verify-server-cert") {
					return "", nil, nil, localize.Error("error.client_does_not_support_tls_id_verification")
				}
				args = append(args, "--ssl", "--ssl-verify-server-cert")
			} else {
				if !strings.Contains(text, "ssl-mode") {
					return "", nil, nil, localize.Error("error.client_does_not_support_tls_id_verification")
				}
				args = append(args, "--ssl-mode=VERIFY_IDENTITY")
			}
			if s.TLSCAPath != "" {
				args = append(args, "--ssl-ca="+s.TLSCAPath)
			}
		} else {
			if isMaria {
				args = append(args, "--ssl=0")
			} else {
				if !strings.Contains(text, "ssl-mode") {
					return "", nil, nil, localize.Error("error.the_client_cannot_explicitly_disable_tls_install")
				}
				args = append(args, "--ssl-mode=DISABLED")
			}
		}
	}
	env := executor.DefaultEnv()
	password := ""
	if s.PasswordEnc != "" {
		password, e = store.Decrypt(m.cfg.AESKey, s.PasswordEnc)
		if e != nil {
			return "", nil, nil, e
		}
	}
	env = append(env, "MYSQL_PWD="+password)
	return path, args, env, nil
}

// BackupDatabaseNames 返回当前连接账号可见的业务库。
func (m *Module) BackupDatabaseNames(ctx context.Context, serverID string) ([]string, error) {
	server, err := m.server(serverID)
	if err != nil {
		return nil, err
	}
	db, err := m.connect(ctx, server, false)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA ORDER BY SCHEMA_NAME")
	if err != nil {
		return nil, localize.Error("error.database_count_failed_check_account_access")
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if !protectedDB(name) {
			names = append(names, name)
		}
	}
	return names, rows.Err()
}

// Backup 由手工备份和计划任务共用；调用方必须持有 LockKey(serverID)。
func (m *Module) Backup(ctx context.Context, sid, name, cronID string, log *task.Log, directory string, temporary bool) (store.DBBackup, error) {
	return m.backupDatabase(ctx, sid, name, cronID, log, false, directory, temporary)
}

func (m *Module) backupDatabase(ctx context.Context, sid, name, cronID string, log *task.Log, complete bool, directory string, temporary bool) (store.DBBackup, error) {
	var backup store.DBBackup
	s, e := m.server(sid)
	if e != nil {
		return backup, e
	}
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	db, e := m.connect(ctx, s, false)
	if e != nil {
		return backup, e
	}
	e = databaseExists(ctx, db, name)
	db.Close()
	if e != nil {
		return backup, e
	}
	path, args, env, e := m.client(ctx, s, true)
	if e != nil {
		return backup, e
	}
	log.EnvSecrets(env)
	if complete {
		args = append(args, "--routines", "--events")
	}
	args = append(args, "--single-transaction", "--quick", "--", name)
	if directory == "" {
		directory = m.cfg.Current().BackupRoot
	}
	engine := s.Type
	if engine == "" {
		engine = "mysql"
	}
	safeName := pathsafe.BackupName(name)
	dir := filepath.Join(directory, "database", engine, s.InstanceID, safeName)
	if !temporary {
		policy, err := pathsafe.New(m.cfg.InstallDir)
		if err != nil {
			return backup, err
		}
		if _, err = policy.Check(dir, true); err != nil {
			return backup, localize.Error("error.database_backup_directory_is_not_available_or")
		}
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return backup, localize.Error("error.backup_directory_is_not_written")
	}
	location, err := time.LoadLocation(m.cfg.Current().Timezone)
	if err != nil {
		location = time.UTC
	}
	filename := safeName + "_" + engine + "_data_" + time.Now().In(location).Format("20060102") + "_" + strconv.Itoa(rand.IntN(900000)+100000) + ".sql.gz"
	final := filepath.Join(dir, filename)
	part := final + ".part"
	f, e := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return backup, localize.Error("error.cannot_create_backup_file")
	}
	defer func() { f.Close(); os.Remove(part) }()
	gz := gzip.NewWriter(f)
	started := time.Now()
	log.Event(localize.New("task.exporting_and_compressing_database", s.Name, name, started.In(location).Format("2006-01-02 15:04:05 MST")))
	result, e := executor.Pipe(ctx, time.Hour, env, nil, struct {
		io.Writer
		io.Closer
	}{gz, f}, path, args...)
	log.ExitCode(result.ExitCode)
	if result.Stderr != "" {
		log.Line(result.Stderr)
	}
	closeErr := gz.Close()
	if e != nil {
		return backup, localize.Error("error.database_backup_failed_check_client_compatibility_tls")
	}
	if closeErr != nil {
		return backup, closeErr
	}
	if e = f.Sync(); e != nil {
		return backup, e
	}
	if e = f.Close(); e != nil {
		return backup, e
	}
	if e = os.Link(part, final); e != nil {
		return backup, e
	}
	st, e := os.Stat(final)
	if e != nil {
		os.Remove(final)
		return backup, e
	}
	backup = store.DBBackup{BackupFile: store.BackupFile{FileName: filename, StorageType: "local", Method: "manual"}, ID: store.ID(), ServerID: &s.ID, ServerName: s.Name, Database: name, FilePath: final, Size: st.Size(), CreatedAt: time.Now().UTC()}
	if cronID != "" {
		backup.CronJobID = &cronID
		backup.Method = "automatic"
	}
	if e = m.db.Create(&backup).Error; e != nil {
		os.Remove(final)
		return backup, localize.Error("error.backup_registration_failed_unregistered_file_not_kept")
	}
	finished := time.Now()
	log.Event(localize.New("task.compressed_database_backup_in_seconds_archive_size", fmt.Sprintf("%s", finished.In(location).Format("2006-01-02 15:04:05 MST")), fmt.Sprintf("%.2f", finished.Sub(started).Seconds()), fmt.Sprintf("%d", st.Size())))
	if temporary {
		log.Event(localize.New("task.archive_ready_to_upload", filename))
	} else {
		log.Event(localize.New("task.local_backup", final))
	}
	return backup, nil
}
func (m *Module) backupHandler(c *gin.Context) {
	s, ok := m.row(c)
	if !ok {
		return
	}
	var p struct {
		Database string `json:"database"`
	}
	if !response.Bind(c, &p) {
		return
	}
	if !identifier.MatchString(p.Database) {
		response.FailEvent(c, response.Invalid, "api.database_name_is_invalid")
		return
	}
	if _, e := clientExecutable(s, true); e != nil {
		response.FailError(c, response.Forbidden, e)
		return
	}
	id, e := m.tasks.Submit(task.Meta{Module: "database", Action: "backup", Target: s.Name + "/" + p.Database, ResourceID: s.ID, Username: auth.Current(c).User.Username, IP: m.auth.ClientIP(c), LockKey: LockKey(s.ID)}, func(ctx context.Context, log *task.Log) (any, error) {
		b, e := m.Backup(ctx, s.ID, p.Database, "", log, "", false)
		if e != nil {
			log.Error(e)
			return nil, e
		}
		return gin.H{"backupId": b.ID}, nil
	})
	if e != nil {
		failure(c, e)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
func (m *Module) backups(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	query := m.db.Model(&store.DBBackup{}).Where("id NOT IN (SELECT backup_id FROM database_trash)")
	sid := c.Param("sid")
	if sid == "" {
		sid = c.Query("serverId")
	}
	if sid != "" {
		query = query.Where("server_id = ?", sid)
	}
	if name := c.Query("database"); name != "" {
		query = query.Where("database = ?", name)
	}
	var total int64
	var rows []store.DBBackup
	if query.Count(&total).Error != nil || query.Order("created_at DESC,id DESC").Offset((page-1)*size).Limit(size).Find(&rows).Error != nil {
		failure(c, localize.Error("error.backup_list_reading_failed"))
		return
	}
	response.OK(c, gin.H{"list": rows, "total": total})
}
func (m *Module) backupRow(c *gin.Context) (store.DBBackup, bool) {
	var b store.DBBackup
	e := m.db.First(&b, "id = ?", c.Param("id")).Error
	if e != nil {
		failure(c, e)
	}
	if e == nil && b.StorageType == "remote" {
		response.FailEvent(c, response.Forbidden, "api.remote_backups_should_be_operated_through_the")
		return b, false
	}
	return b, e == nil
}
func (m *Module) download(c *gin.Context) {
	b, ok := m.backupRow(c)
	if !ok {
		return
	}
	f, e := os.Open(b.FilePath)
	if e != nil {
		response.FailEvent(c, response.NotFound, "api.backup_file_does_not_exist_or_is")
		return
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		response.FailEvent(c, response.NotFound, "api.backup_file_not_readable")
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+filepath.Base(b.FilePath)+`"`)
	c.DataFromReader(200, st.Size(), "application/gzip", f, nil)
}
func (m *Module) deleteBackup(c *gin.Context) {
	var references int64
	if m.db.Model(&store.DatabaseTrash{}).Where("backup_id = ?", c.Param("id")).Count(&references).Error != nil {
		failure(c, localize.Error("error.could_not_read_the_trash_reference"))
		return
	}
	if references > 0 {
		response.FailEvent(c, response.Forbidden, "api.this_backup_belongs_to_a_deleted_database")
		return
	}
	b, ok := m.backupRow(c)
	if !ok {
		return
	}
	key := "backup:" + b.ID
	if b.ServerID != nil {
		key = LockKey(*b.ServerID)
	}
	release, e := m.tasks.Acquire(key)
	if e != nil {
		failure(c, e)
		return
	}
	defer release()
	if e = os.Remove(b.FilePath); e != nil && !os.IsNotExist(e) {
		failure(c, localize.Error("error.backup_file_deleted_failed_metadata_maintained"))
		return
	}
	if e = m.db.Delete(&b).Error; e != nil {
		failure(c, localize.Error("error.file_deleted_but_metadata_cleanup_failed_please"))
		return
	}
	response.OK(c, nil)
}
func (m *Module) restoreHandler(c *gin.Context) {
	b, ok := m.backupRow(c)
	if !ok {
		return
	}
	var references int64
	if err := m.db.Model(&store.DatabaseTrash{}).Where("backup_id = ?", b.ID).Count(&references).Error; err != nil {
		failure(c, err)
		return
	}
	if references > 0 {
		response.FailEvent(c, response.Invalid, "api.please_implement_recovery_from_the_databasebin_to")
		return
	}

	var p struct {
		ConfirmDatabase string `json:"confirmDatabase"`
	}
	if !response.Bind(c, &p) {
		return
	}
	if p.ConfirmDatabase != b.Database {
		response.FailEvent(c, response.Invalid, "api.the_target_database_name_needs_to_be")
		return
	}
	if b.ServerID == nil {
		response.FailEvent(c, response.Forbidden, "api.original_server_deleted_cannot_be_restored")
		return
	}
	s, e := m.server(*b.ServerID)
	if e != nil {
		failure(c, e)
		return
	}
	if _, e = clientExecutable(s, false); e != nil {
		response.FailError(c, response.Forbidden, e)
		return
	}
	id, e := m.tasks.Submit(task.Meta{Module: "database", Action: "restore", Target: s.Name + "/" + b.Database, ResourceID: s.ID, Username: auth.Current(c).User.Username, IP: m.auth.ClientIP(c), LockKey: LockKey(s.ID)}, func(ctx context.Context, log *task.Log) (any, error) {
		e := m.restore(ctx, b.ID, nil, log)
		if e != nil {
			log.Error(e)
			return gin.H{"backupId": b.ID, "database": b.Database, "targetMayBePartiallyChanged": true}, e
		}
		return gin.H{"backupId": b.ID, "database": b.Database}, nil
	})
	if e != nil {
		failure(c, e)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
func (m *Module) RestorePluginBackup(ctx context.Context, serverID, id, confirm string, log *task.Log) error {
	var row store.DBBackup
	db := m.db.WithContext(ctx)
	if err := db.First(&row, "id = ? AND server_id = ? AND storage_type = ?", id, serverID, "local").Error; err != nil {
		return localize.Error("error.instances_where_local_backups_do_not_exist")
	}
	if row.Database != confirm {
		return localize.Error("error.the_target_database_name_needs_to_be")
	}
	var references int64
	if err := db.Model(&store.DatabaseTrash{}).Where("backup_id = ?", id).Count(&references).Error; err != nil {
		return err
	}
	if references > 0 {
		return localize.Error("error.please_implement_recovery_from_the_databasebin_to")
	}
	return m.restore(ctx, id, nil, log)
}

func (m *Module) restore(ctx context.Context, id string, trash *store.DatabaseTrash, log *task.Log) error {
	var b store.DBBackup
	if e := m.db.First(&b, "id = ?", id).Error; e != nil {
		return e
	}
	if b.ServerID == nil {
		return localize.Error("error.server_deleted")
	}
	s, e := m.server(*b.ServerID)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	f, e := os.Open(b.FilePath)
	if e != nil {
		return localize.Error("error.register_backup_file_not_readable")
	}
	defer f.Close()
	gz, e := gzip.NewReader(f)
	if e != nil {
		return localize.Error("error.backup_gzip_invalid")
	}
	buf := make([]byte, 64<<10)
	for {
		if e = ctx.Err(); e != nil {
			gz.Close()
			return e
		}
		_, e = gz.Read(buf)
		if e == io.EOF {
			break
		}
		if e != nil {
			gz.Close()
			return localize.Error("error.backup_integrity_check_failed_import_not_started")
		}
	}
	gz.Close()
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	gz, e = gzip.NewReader(f)
	if e != nil {
		return e
	}
	defer gz.Close()
	path, args, env, e := m.client(ctx, s, false)
	if e != nil {
		return e
	}
	db, e := m.connect(ctx, s, trash != nil)
	if e != nil {
		return e
	}
	if trash != nil {
		// 先检查归档和客户端，再新建恢复目标。同名库存在时拒绝覆盖。
		_, e = db.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET `%s` COLLATE `%s`", b.Database, trash.Charset, trash.Collation))
		if e != nil {
			e = localize.Error("error.failed_to_create_recovery_target_same_name")
		}
	} else {
		e = databaseExists(ctx, db, b.Database)
	}
	db.Close()
	if e != nil {
		return e
	}
	if trash != nil {
		if e := m.db.Model(trash).Update("state", trashImporting).Error; e != nil {
			return localize.Wrap("error.a_target_library_has_been_created_but", 0, e)
		}
		log.Event(localize.New("task.backup_integrity_check_passed_and_start_importing", b.Database))
	} else {
		log.Event(localize.New("task.backup_integrity_check_passed_starting_to_overwrite"))
	}
	log.EnvSecrets(env)
	args = append(args, "--", b.Database)
	result, e := executor.Pipe(ctx, time.Hour, env, struct {
		io.Reader
		io.Closer
	}{gz, f}, nil, path, args...)
	log.ExitCode(result.ExitCode)
	if result.Stderr != "" {
		log.Line(result.Stderr)
	}
	if e != nil {
		if trash != nil {
			if stateErr := m.db.Model(trash).Update("state", trashImportFailed).Error; stateErr != nil {
				log.Event(localize.New("task.failed_to_register_sql_import_state"))
			}
			return localize.Error("error.sql_import_failed_backups_and_target_libraries")
		}
		return localize.Error("error.recovery_failed_and_the_target_may_have")
	}
	if trash != nil {
		if e := m.db.Model(trash).Update("state", trashRegistrationPending).Error; e != nil {
			return localize.Wrap("error.sql_is_imported_but_cannot_be_saved", 0, e)
		}
	}
	return nil
}

// 同服务器批量备份作为一个任务顺序执行，共用已有服务器锁。
func (m *Module) batchBackup(c *gin.Context) {
	s, ok := m.row(c)
	if !ok {
		return
	}
	var in struct {
		Databases []string `json:"databases"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Databases) == 0 || len(in.Databases) > 100 {
		response.FailEvent(c, response.Invalid, "api.select_1_100_business_databases")
		return
	}
	seen := map[string]bool{}
	names := []string{}
	for _, name := range in.Databases {
		if !identifier.MatchString(name) || protectedDB(name) {
			response.FailEvent(c, response.Invalid, "api.database_name_is_invalid_or_system_database")
			return
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if _, err := clientExecutable(s, true); err != nil {
		response.FailError(c, response.Forbidden, err)
		return
	}
	session := auth.Current(c)
	id, err := m.tasks.Submit(task.Meta{Module: "database", Action: "backup", TargetEvent: localize.New("task.target.batch_database_backup", s.Name), ResourceID: s.ID, Username: session.User.Username, IP: m.auth.ClientIP(c), LockKey: LockKey(s.ID)}, func(ctx context.Context, log *task.Log) (any, error) {
		result := task.BatchResult{Results: []task.ItemResult{}}
		for _, name := range names {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			_, err := m.Backup(ctx, s.ID, name, "", log, "", false)
			item := task.ItemResult{Target: name}
			if err != nil {
				item.Code = response.System
				item.Msg = response.Summary(err.Error())
				result.FailedCount++
				log.Line(name + "：" + item.Msg)
			} else {
				result.SuccessCount++
				item.Msg = "备份完成"
			}
			result.Results = append(result.Results, item)
		}
		if result.FailedCount > 0 {
			return result, localize.Error("error.partial_database_backup_failed_successful_failure", fmt.Sprintf("%d", result.SuccessCount), fmt.Sprintf("%d", result.FailedCount))
		}
		return result, nil
	})
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
