package database

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/auth"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"golang.org/x/sys/unix"
	"gorm.io/gorm"
)

const importUploadLimit = 2 << 30

func (m *Module) importRoutes(r *gin.RouterGroup) {
	r.GET("", m.listImportFiles)
	r.POST("/upload", m.uploadImportFile)
	r.POST("/local", m.copyLocalImportFile)
	r.DELETE("", m.deleteImportFile)
	r.POST("/run", m.startImport)
	r.GET("/logs", m.importLogs)
}

func (m *Module) importTarget(c *gin.Context) (store.DBServer, string, bool) {
	name := c.Param("name")
	if len(name) > 255 || !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, `/\`) || strings.IndexFunc(name, unicode.IsControl) >= 0 || protectedDB(name) {
		response.FailEvent(c, response.Invalid, "api.please_select_a_business_database")
		return store.DBServer{}, "", false
	}
	s, ok := m.row(c)
	return s, name, ok
}

func validImportFile(name string) bool {
	if len(name) > 255 || filepath.Base(name) != name || strings.ContainsRune(name, '\\') || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	name = strings.ToLower(name)
	return strings.HasSuffix(name, ".sql") || strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".gz") || strings.HasSuffix(name, ".tgz")
}

func (m *Module) importDirectory(sid, database string, create bool) (string, *os.Root, error) {
	policy, err := pathsafe.New(m.cfg.InstallDir)
	if err != nil {
		return "", nil, err
	}
	base, err := policy.Check(m.cfg.Current().BackupRoot, true)
	if err != nil {
		return "", nil, err
	}
	dir := filepath.Join(base, "database-import", sid, database)
	resolved, err := policy.Check(dir, true)
	if err != nil || resolved != dir {
		return "", nil, localize.Error("error.import_temporary_directory_not_available")
	}
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", nil, err
		}
	}
	root, err := os.OpenRoot(dir)
	return dir, root, err
}

func (m *Module) localImportBackups(ctx context.Context, sid, database string) *gorm.DB {
	return m.db.WithContext(ctx).Model(&store.DBBackup{}).
		Where("server_id = ? AND database = ? AND storage_type = ?", sid, database, "local").
		Where("id NOT IN (SELECT backup_id FROM database_trash)")
}

func (m *Module) listImportFiles(c *gin.Context) {
	s, name, ok := m.importTarget(c)
	if !ok {
		return
	}
	page, size, ok := response.Page(c, 100, 10)
	if !ok {
		return
	}
	type file struct {
		Name     string    `json:"name"`
		ModTime  time.Time `json:"modTime"`
		Size     int64     `json:"size"`
		BackupID string    `json:"backupId,omitempty"`
	}
	keyword := strings.ToLower(strings.TrimSpace(c.Query("keyword")))
	files := []file{}
	dir, root, err := m.importDirectory(s.ID, name, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		failure(c, localize.Error("error.import_temporary_directory_not_readable"))
		return
	}
	if root != nil {
		defer root.Close()
		entries, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			failure(c, localize.Error("error.failed_to_import_file_list_for_reading"))
			return
		}
		for _, entry := range entries {
			filename := entry.Name()
			if !entry.Type().IsRegular() || !validImportFile(filename) || !strings.Contains(strings.ToLower(filename), keyword) {
				continue
			}
			info, err := entry.Info()
			if err == nil {
				files = append(files, file{Name: filename, ModTime: info.ModTime(), Size: info.Size()})
			}
		}
	}
	var backups []store.DBBackup
	if err := m.localImportBackups(c.Request.Context(), s.ID, name).Select("id", "file_path").Order("id").Find(&backups).Error; err != nil {
		failure(c, localize.Error("error.failed_to_read_backup_list_on_this"))
		return
	}
	for _, backup := range backups {
		filename := filepath.Base(backup.FilePath)
		if !filepath.IsAbs(backup.FilePath) || !validImportFile(filename) || !strings.Contains(strings.ToLower(filename), keyword) {
			continue
		}
		info, err := os.Lstat(backup.FilePath)
		if err == nil && info.Mode().IsRegular() {
			files = append(files, file{Name: filename, ModTime: info.ModTime(), Size: info.Size(), BackupID: backup.ID})
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].ModTime.After(files[j].ModTime) })
	total := len(files)
	start := total
	if page-1 <= total/size {
		start = min((page-1)*size, total)
	}
	response.OK(c, gin.H{"directory": dir, "list": files[start:min(start+size, total)], "total": total})
}

func (m *Module) stageImportFile(ctx context.Context, sid, database, filename string, input io.Reader) error {
	_, root, err := m.importDirectory(sid, database, true)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := "." + store.ID() + ".part"
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	err = copyImportFile(ctx, f, input, importUploadLimit)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Link(tmp, filename)
}

func respondImportFile(c *gin.Context, err error) {
	var maxBytes *http.MaxBytesError
	switch {
	case err == nil:
		response.OK(c, nil)
	case errors.Is(err, os.ErrExist):
		response.FailEvent(c, response.Conflict, "api.a_file_with_the_same_name_already")
	case errors.Is(err, errImportTooLarge), errors.As(err, &maxBytes):
		response.FailEvent(c, response.TooLarge, "api.import_file_cannot_exceed_2_gib")
	default:
		response.FailEvent(c, response.System, "api.failed_to_save_imported_file_check_file")
	}
}

func (m *Module) uploadImportFile(c *gin.Context) {
	s, name, ok := m.importTarget(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, importUploadLimit+(1<<20))
	reader, err := c.Request.MultipartReader()
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.upload_format_invalid")
		return
	}
	part, err := reader.NextPart()
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.please_select_a_backup_file")
		return
	}
	filename := part.FileName()
	if part.FormName() != "file" || !validImportFile(filename) {
		response.FailEvent(c, response.Invalid, "api.invalid_backup_file_format_or_filename")
		return
	}
	respondImportFile(c, m.stageImportFile(c.Request.Context(), s.ID, name, filename, part))
}

func (m *Module) copyLocalImportFile(c *gin.Context) {
	s, database, ok := m.importTarget(c)
	if !ok {
		return
	}
	var input struct {
		Path string `json:"path"`
	}
	if !response.Bind(c, &input) {
		return
	}
	filename := filepath.Base(input.Path)
	if !validImportFile(filename) {
		response.FailEvent(c, response.Invalid, "api.invalid_backup_file_format_or_filename")
		return
	}
	policy, err := pathsafe.New(m.cfg.InstallDir)
	if err != nil {
		failure(c, err)
		return
	}
	path, err := policy.Check(input.Path, false)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.please_select_the_absolute_path_of_the")
		return
	}
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		response.FailEvent(c, response.NotFound, "api.server_backup_file_does_not_exist_or")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		response.FailEvent(c, response.Invalid, "api.please_select_a_normal_backup_file")
		return
	}
	respondImportFile(c, m.stageImportFile(c.Request.Context(), s.ID, database, filename, f))
}

func (m *Module) deleteImportFile(c *gin.Context) {
	s, database, ok := m.importTarget(c)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !validImportFile(in.Name) {
		response.FailEvent(c, response.Invalid, "api.invalid_filename")
		return
	}
	release, err := m.tasks.Acquire(LockKey(s.ID))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	_, root, err := m.importDirectory(s.ID, database, false)
	if err == nil {
		defer root.Close()
		info, statErr := root.Lstat(in.Name)
		err = statErr
		if err == nil && info.Mode().IsRegular() {
			err = root.Remove(in.Name)
		} else if err == nil {
			err = os.ErrNotExist
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		response.FailEvent(c, response.NotFound, "api.suspended_file_does_not_exist")
		return
	}
	if err != nil {
		failure(c, localize.Error("error.failed_to_remove_the_staging_file"))
		return
	}
	response.OK(c, nil)
}

func (m *Module) startImport(c *gin.Context) {
	s, database, ok := m.importTarget(c)
	if !ok {
		return
	}
	var in struct {
		Name            string `json:"name"`
		BackupID        string `json:"backupId"`
		ConfirmDatabase string `json:"confirmDatabase"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.ConfirmDatabase != database || (in.BackupID == "" && !validImportFile(in.Name)) || (in.BackupID != "" && in.Name != "") {
		response.FailEvent(c, response.Invalid, "api.please_select_a_backup_file_and_enter")
		return
	}
	if _, err := clientExecutable(s, false); err != nil {
		response.FailError(c, response.Forbidden, err)
		return
	}
	id, err := m.tasks.Submit(task.Meta{
		Module: "database", Action: "import", Target: s.Name + "/" + database,
		ResourceID: s.ID + "/" + database, Username: auth.Current(c).User.Username,
		IP: m.auth.ClientIP(c), LockKey: LockKey(s.ID),
	}, func(ctx context.Context, log *task.Log) (any, error) {
		s, err := m.server(s.ID)
		if err != nil {
			return nil, err
		}
		err = m.importSQL(ctx, s, database, in.Name, in.BackupID, log)
		if err != nil {
			log.Error(err)
		}
		return nil, err
	})
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}

func (m *Module) openImportSource(ctx context.Context, sid, database, filename, backupID string) (*os.File, string, error) {
	const flags = os.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK
	if backupID == "" {
		_, root, err := m.importDirectory(sid, database, false)
		if err != nil {
			return nil, "", localize.Error("error.import_temporary_directory_not_readable")
		}
		defer root.Close()
		file, err := root.OpenFile(filename, flags, 0)
		if err != nil {
			return nil, "", localize.Error("error.backup_file_does_not_exist_or_cannot")
		}
		return file, filename, nil
	}
	var backup store.DBBackup
	if err := m.localImportBackups(ctx, sid, database).Select("file_path").First(&backup, "id = ?", backupID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", localize.Error("error.the_in_house_backup_does_not_exist")
		}
		return nil, "", localize.Error("error.failed_to_read_backup_record_on_this")
	}
	filename = filepath.Base(backup.FilePath)
	if !validImportFile(filename) {
		return nil, "", localize.Error("error.the_backup_file_format_is_invalid")
	}
	policy, err := pathsafe.New(m.cfg.InstallDir)
	if err != nil {
		return nil, "", err
	}
	source, err := policy.CheckLink(backup.FilePath, false)
	if err != nil {
		return nil, "", localize.Error("error.the_path_to_this_backup_file_is")
	}
	f, err := os.OpenFile(source, flags, 0)
	if err != nil {
		return nil, "", localize.Error("error.backup_file_does_not_exist_or_cannot")
	}
	return f, filename, nil
}

func (m *Module) importSQL(ctx context.Context, s store.DBServer, database, filename, backupID string, log *task.Log) error {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	f, filename, err := m.openImportSource(ctx, s.ID, database, filename, backupID)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return localize.Error("error.please_select_a_normal_backup_file")
	}
	log.Event(localize.New("task.verifying_import_files", filename))
	// 完整校验后再将 SQL 交给 MySQL，压缩包损坏时不会先执行部分语句。
	if err := os.MkdirAll(m.cfg.Layout().TempDir(), 0700); err != nil {
		return localize.Error("error.could_not_create_a_temporary_directory")
	}
	sql, err := os.CreateTemp(m.cfg.Layout().TempDir(), ".mysql-import-*.part")
	if err != nil {
		return localize.Error("error.could_not_create_sql_temporary_file")
	}
	defer os.Remove(sql.Name())
	defer sql.Close()
	cfg := m.cfg.Current()
	if err := readImportSQL(ctx, sql, f, info.Size(), filename, cfg.ExtractMaxBytes, cfg.ExtractMaxEntries); err != nil {
		return localize.Error("error.backup_read_before_sql_failed", err.Error())
	}
	if _, err := sql.Seek(0, io.SeekStart); err != nil {
		return localize.Error("error.could_not_read_verified_sql_temporary_files")
	}
	db, err := m.connect(ctx, s, false)
	if err != nil {
		return err
	}
	err = databaseExists(ctx, db, database)
	db.Close()
	if err != nil {
		return err
	}
	path, args, env, err := m.client(ctx, s, false)
	if err != nil {
		return err
	}
	log.EnvSecrets(env)
	args = append(args, "--batch", "--binary-mode", "--local-infile=0", "--skip-reconnect", "--", database)
	log.Event(localize.New("task.importing_sql_into", s.Name, database))
	result, err := executor.Pipe(ctx, time.Hour, env, sql, nil, path, args...)
	log.ExitCode(result.ExitCode)
	if result.Stderr != "" {
		log.Line(result.Stderr)
	}
	if err != nil {
		return localize.Error("error.sql_import_failed_the_executed_statement_may")
	}
	log.Event(localize.New("task.database_import_completed"))
	return nil
}

func (m *Module) importLogs(c *gin.Context) {
	s, database, ok := m.importTarget(c)
	if !ok {
		return
	}
	page, size, ok := response.Page(c, 100, 10)
	if !ok {
		return
	}
	query := m.db.Model(&store.Task{}).Where("module = ? AND action = ? AND resource_id = ?", "database", "import", s.ID+"/"+database)
	var total int64
	var rows []store.Task
	if err := query.Count(&total).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if int64(page-1) <= total/int64(size) {
		if err := query.Omit("result").Order("started_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, task.Summary(row, localize.FromRequest(c.Request)))
	}
	response.OK(c, gin.H{"list": items, "total": total})
}
