package database

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var tableNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.$ -]{0,127}$`)

type DBSession struct {
	ID      int64  `json:"id"`
	User    string `json:"user"`
	Host    string `json:"host"`
	DB      string `json:"db"`
	Command string `json:"command"`
	Time    int64  `json:"time"`
	State   string `json:"state"`
	Info    string `json:"info"`
}

type DBTableInfo struct {
	Name   string `json:"name"`
	Engine string `json:"engine"`
	Rows   int64  `json:"rows"`
	Size   int64  `json:"size"`
}

func (m *Module) registerEnhancementRoutes(r *gin.RouterGroup) {
	r.GET("/servers/:sid/sessions", m.listSessions)
	r.POST("/servers/:sid/sessions/:pid/kill", m.killSession)
	r.GET("/servers/:sid/databases/:name/tables", m.listDatabaseTables)
	r.POST("/servers/:sid/databases/:name/backup-tables", m.backupDatabaseTables)
}

func (m *Module) resolveServerOrPG(ctx context.Context, id string) (*store.DBServer, string, error) {
	id = strings.TrimSpace(id)
	if instance, ok := strings.CutPrefix(id, "mysql:"); ok {
		row, err := m.packages.DatabaseInstance(ctx, "mysql", instance)
		if err != nil {
			return nil, "", err
		}
		if row.ContainerID == "" {
			return nil, "", localize.Error("error.database_instance_does_not_exist")
		}
		if !row.Running {
			return nil, "", localize.Error("error.the_selected_database_instance_has_not_been")
		}
		server, err := m.mysqlInstanceServer(ctx, row)
		return &server, "", err
	}
	if strings.HasPrefix(id, "pg:") {
		pgID := strings.TrimPrefix(id, "pg:")
		inst, err := m.pgContainer(ctx, pgID)
		if err != nil {
			return nil, "", err
		}
		return nil, inst.ID, nil
	}
	s, err := m.server(id)
	if err == nil {
		return &s, "", nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if inst, pgErr := m.pgContainer(ctx, id); pgErr == nil {
			return nil, inst.ID, nil
		}
	}
	return nil, "", err
}

// GET /api/database/servers/:id/sessions
func (m *Module) listSessions(c *gin.Context) {
	ctx := c.Request.Context()
	sid := c.Param("sid")
	srv, pgID, err := m.resolveServerOrPG(ctx, sid)
	if err != nil {
		failure(c, err)
		return
	}

	if srv != nil {
		db, err := m.connect(ctx, *srv, false)
		if err != nil {
			failure(c, err)
			return
		}
		defer db.Close()

		rows, err := db.QueryContext(ctx, "SHOW FULL PROCESSLIST")
		if err != nil {
			failure(c, err)
			return
		}
		defer rows.Close()

		cols, err := rows.Columns()
		if err != nil {
			failure(c, err)
			return
		}
		sessions := make([]DBSession, 0)
		for rows.Next() {
			raw := make([]sql.RawBytes, len(cols))
			dest := make([]any, len(cols))
			for i := range raw {
				dest[i] = &raw[i]
			}
			if err := rows.Scan(dest...); err != nil {
				continue
			}
			var s DBSession
			for i, col := range cols {
				val := string(raw[i])
				switch strings.ToLower(col) {
				case "id":
					s.ID, _ = strconv.ParseInt(val, 10, 64)
				case "user":
					s.User = val
				case "host":
					s.Host = val
				case "db":
					s.DB = val
				case "command":
					s.Command = val
				case "time":
					s.Time, _ = strconv.ParseInt(val, 10, 64)
				case "state":
					s.State = val
				case "info":
					s.Info = val
				}
			}
			sessions = append(sessions, s)
		}
		response.OK(c, gin.H{"engine": srv.Type, "list": sessions})
		return
	}

	// PostgreSQL
	inst, err := m.pgContainer(ctx, pgID)
	if err != nil {
		failure(c, err)
		return
	}
	query := `SELECT coalesce(json_agg(t), '[]'::json) FROM (
		SELECT pid AS id,
		       coalesce(usename, '') AS "user",
		       coalesce(client_addr::text, 'local') AS host,
		       coalesce(datname, '') AS db,
		       coalesce(state, '') AS command,
		       coalesce(EXTRACT(EPOCH FROM (now() - query_start))::int, 0) AS "time",
		       coalesce(state, '') AS state,
		       coalesce(query, '') AS info
		FROM pg_stat_activity
		WHERE pid <> pg_backend_pid()
		ORDER BY query_start ASC NULLS LAST
	) t;`
	out, err := m.pgExec(ctx, inst.ContainerID, "postgres", query)
	if err != nil {
		failure(c, err)
		return
	}
	var sessions []DBSession
	if err := json.Unmarshal([]byte(out), &sessions); err != nil {
		failure(c, localize.Error("error.could_not_parse_postgresql_session_list"))
		return
	}
	response.OK(c, gin.H{"engine": "postgresql", "list": sessions})
}

// POST /api/database/servers/:id/sessions/:pid/kill
func (m *Module) killSession(c *gin.Context) {
	ctx := c.Request.Context()
	sid := c.Param("sid")
	pid, err := strconv.ParseInt(strings.TrimSpace(c.Param("pid")), 10, 64)
	if err != nil || pid <= 0 {
		response.FailEvent(c, response.Invalid, "api.invalid_session_pid")
		return
	}
	srv, pgID, err := m.resolveServerOrPG(ctx, sid)
	if err != nil {
		failure(c, err)
		return
	}

	if srv != nil {
		db, err := m.connect(ctx, *srv, false)
		if err != nil {
			failure(c, err)
			return
		}
		defer db.Close()
		if _, err := db.ExecContext(ctx, fmt.Sprintf("KILL %d", pid)); err != nil {
			failure(c, err)
			return
		}
		response.OK(c, gin.H{"killed": pid})
		return
	}

	inst, err := m.pgContainer(ctx, pgID)
	if err != nil {
		failure(c, err)
		return
	}
	if _, err := m.pgExec(ctx, inst.ContainerID, "postgres", fmt.Sprintf("SELECT pg_terminate_backend(%d);", pid)); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"killed": pid})
}

// GET /api/database/servers/:id/databases/:db/tables
func (m *Module) listDatabaseTables(c *gin.Context) {
	ctx := c.Request.Context()
	sid := c.Param("sid")
	dbName := strings.TrimSpace(c.Param("name"))
	if dbName == "" {
		response.FailEvent(c, response.Invalid, "api.database_name_cannot_be_empty")
		return
	}
	srv, pgID, err := m.resolveServerOrPG(ctx, sid)
	if err != nil {
		failure(c, err)
		return
	}

	if srv != nil {
		if !identifier.MatchString(dbName) {
			response.FailEvent(c, response.Invalid, "api.invalid_database_name_format")
			return
		}
		db, err := m.connect(ctx, *srv, false)
		if err != nil {
			failure(c, err)
			return
		}
		defer db.Close()

		rows, err := db.QueryContext(ctx,
			"SELECT TABLE_NAME, IFNULL(ENGINE, ''), IFNULL(TABLE_ROWS, 0), IFNULL(DATA_LENGTH + INDEX_LENGTH, 0) FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME",
			dbName,
		)
		if err != nil {
			failure(c, err)
			return
		}
		defer rows.Close()

		tables := make([]DBTableInfo, 0)
		for rows.Next() {
			var t DBTableInfo
			if err := rows.Scan(&t.Name, &t.Engine, &t.Rows, &t.Size); err == nil {
				tables = append(tables, t)
			}
		}
		response.OK(c, gin.H{"list": tables})
		return
	}

	// PostgreSQL
	if !pgIdent.MatchString(dbName) {
		response.FailEvent(c, response.Invalid, "api.invalid_postgresql_database_name_format")
		return
	}
	inst, err := m.pgContainer(ctx, pgID)
	if err != nil {
		failure(c, err)
		return
	}
	query := `SELECT coalesce(json_agg(t), '[]'::json) FROM (
		SELECT schemaname || '.' || tablename AS name,
		       'postgresql' AS engine,
		       coalesce(n_live_tup, 0) AS rows,
		       coalesce(pg_total_relation_size(quote_ident(schemaname) || '.' || quote_ident(tablename)), 0) AS size
		FROM pg_tables pt
		LEFT JOIN pg_stat_user_tables st ON st.schemaname = pt.schemaname AND st.relname = pt.tablename
		WHERE pt.schemaname NOT IN ('pg_catalog', 'information_schema')
		ORDER BY pt.schemaname, pt.tablename
	) t;`
	out, err := m.pgExec(ctx, inst.ContainerID, dbName, query)
	if err != nil {
		failure(c, err)
		return
	}
	var tables []DBTableInfo
	if err := json.Unmarshal([]byte(out), &tables); err != nil {
		failure(c, localize.Error("error.could_not_parse_list_of_postgresql_data"))
		return
	}
	response.OK(c, gin.H{"list": tables})
}

// POST /api/database/servers/:id/databases/:db/backup-tables
func (m *Module) backupDatabaseTables(c *gin.Context) {
	ctx := c.Request.Context()
	sid := c.Param("sid")
	dbName := strings.TrimSpace(c.Param("name"))
	var req struct {
		Tables []string `json:"tables"`
	}
	if !response.Bind(c, &req) {
		return
	}
	if len(req.Tables) == 0 {
		response.FailEvent(c, response.Invalid, "api.please_select_at_least_one_data_sheet")
		return
	}
	cleanTables := make([]string, 0, len(req.Tables))
	for _, t := range req.Tables {
		t = strings.TrimSpace(t)
		if t == "" || !tableNamePattern.MatchString(t) || strings.ContainsAny(t, ";`'\"\\/") {
			response.FailEvent(c, response.Invalid, "api.data_sheet_name_is_invalid", t)
			return
		}
		cleanTables = append(cleanTables, t)
	}

	srv, pgID, err := m.resolveServerOrPG(ctx, sid)
	if err != nil {
		failure(c, err)
		return
	}

	backupRoot := m.cfg.Current().BackupRoot
	location, locErr := time.LoadLocation(m.cfg.Current().Timezone)
	if locErr != nil {
		location = time.UTC
	}
	safeDB := pathsafe.BackupName(dbName)

	if srv != nil {
		if !identifier.MatchString(dbName) {
			response.FailEvent(c, response.Invalid, "api.invalid_database_name_format")
			return
		}
		dumpCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()

		path, args, env, err := m.client(dumpCtx, *srv, true)
		if err != nil {
			failure(c, err)
			return
		}
		args = append(args, "--single-transaction", "--quick", "--", dbName)
		args = append(args, cleanTables...)

		engine := srv.Type
		if engine == "" {
			engine = "mysql"
		}
		dir := filepath.Join(backupRoot, "database", engine, srv.InstanceID, safeDB)
		policy, err := pathsafe.New(m.cfg.InstallDir)
		if err != nil {
			failure(c, err)
			return
		}
		if _, err := policy.Check(dir, true); err != nil {
			failure(c, localize.Error("error.database_backup_directory_is_not_available_or"))
			return
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			failure(c, localize.Error("error.backup_directory_is_not_written"))
			return
		}
		filename := fmt.Sprintf("%s_tables_%s_%d.sql.gz", safeDB, time.Now().In(location).Format("20060102_150405"), rand.IntN(900000)+100000)
		finalPath := filepath.Join(dir, filename)
		partPath := finalPath + ".part"
		f, err := os.OpenFile(partPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			failure(c, localize.Error("error.cannot_create_backup_file"))
			return
		}
		gz := gzip.NewWriter(f)
		res, runErr := executor.Pipe(dumpCtx, 30*time.Minute, env, nil, struct {
			io.Writer
			io.Closer
		}{gz, f}, path, args...)
		closeErr := gz.Close()
		_ = f.Close()
		if runErr != nil || closeErr != nil {
			_ = os.Remove(partPath)
			msg := strings.TrimSpace(res.Stderr)
			if msg == "" && runErr != nil {
				msg = runErr.Error()
			}
			failure(c, localize.Error("error.table_backup_failed", response.Summary(msg)))
			return
		}
		if err := os.Rename(partPath, finalPath); err != nil {
			_ = os.Remove(partPath)
			failure(c, localize.Error("error.failed_to_save_backup_file"))
			return
		}
		info, _ := os.Stat(finalPath)
		var size int64
		if info != nil {
			size = info.Size()
		}
		record := store.DBBackup{
			ID:         store.ID(),
			ServerID:   &srv.ID,
			ServerName: srv.Name,
			Database:   dbName,
			FilePath:   finalPath,
			Size:       size,
		}
		_ = m.db.Create(&record).Error
		response.OK(c, gin.H{
			"id":       record.ID,
			"filename": filename,
			"path":     finalPath,
			"size":     size,
			"tables":   cleanTables,
		})
		return
	}

	// PostgreSQL table-level backup
	if !pgIdent.MatchString(dbName) {
		response.FailEvent(c, response.Invalid, "api.invalid_postgresql_database_name_format")
		return
	}
	inst, err := m.pgContainer(ctx, pgID)
	if err != nil {
		failure(c, err)
		return
	}
	docker, err := executor.LookPath("docker")
	if err != nil {
		failure(c, localize.Error("error.docker_command_not_found"))
		return
	}
	args := []string{"exec", "-i", inst.ContainerID, "pg_dump", "-U", "postgres", "-d", dbName}
	for _, tbl := range cleanTables {
		args = append(args, "-t", tbl)
	}
	dir := filepath.Join(backupRoot, "database", "postgresql", inst.ID, safeDB)
	if err := os.MkdirAll(dir, 0700); err != nil {
		failure(c, localize.Error("error.backup_directory_is_not_written"))
		return
	}
	filename := fmt.Sprintf("%s_tables_%s_%d.sql.gz", safeDB, time.Now().In(location).Format("20060102_150405"), rand.IntN(900000)+100000)
	finalPath := filepath.Join(dir, filename)
	partPath := finalPath + ".part"
	f, err := os.OpenFile(partPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		failure(c, localize.Error("error.cannot_create_backup_file"))
		return
	}
	gz := gzip.NewWriter(f)
	dumpCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	res, runErr := executor.Pipe(dumpCtx, 30*time.Minute, nil, nil, struct {
		io.Writer
		io.Closer
	}{gz, f}, docker, args...)
	closeErr := gz.Close()
	_ = f.Close()
	if runErr != nil || closeErr != nil {
		_ = os.Remove(partPath)
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		failure(c, localize.Error("error.postgres_table_backup_failed", response.Summary(msg)))
		return
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		_ = os.Remove(partPath)
		failure(c, localize.Error("error.failed_to_save_backup_file"))
		return
	}
	info, _ := os.Stat(finalPath)
	var size int64
	if info != nil {
		size = info.Size()
	}
	response.OK(c, gin.H{
		"filename": filename,
		"path":     finalPath,
		"size":     size,
		"tables":   cleanTables,
	})
}
