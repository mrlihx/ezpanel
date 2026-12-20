package file

import (
	"bytes"
	"context"
	"database/sql"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ezpanel/internal/response"

	"github.com/gin-gonic/gin"
	_ "github.com/glebarez/go-sqlite"
	"golang.org/x/sys/unix"
)

var sqliteFileHeader = []byte("SQLite format 3\x00")

const (
	sqliteDefaultPageSize = 50
	sqliteMaxPageSize     = 200
	sqliteMaxCellRunes    = 4096
	sqliteQueryTimeout    = 15 * time.Second
)

type sqliteTableInfo struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	SQL      string `json:"sql"`
	RowCount int64  `json:"rowCount"`
}

type sqliteColumnInfo struct {
	CID          int     `json:"cid"`
	Name         string  `json:"name"`
	Type         string  `json:"type"`
	NotNull      bool    `json:"notNull"`
	DefaultValue *string `json:"defaultValue"`
	PK           int     `json:"pk"`
}

func quoteSQLiteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func openSQLiteReadOnly(ctx context.Context, path string) (*sql.DB, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, statErr := f.Stat()
	if statErr != nil {
		f.Close()
		return nil, nil, statErr
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, localize.Error("file.sqlite.regular_file")
	}
	var header [16]byte
	n, readErr := f.ReadAt(header[:], 0)
	f.Close()
	if readErr != nil && readErr != io.EOF {
		return nil, nil, readErr
	}
	if n < len(sqliteFileHeader) || !bytes.Equal(header[:len(sqliteFileHeader)], sqliteFileHeader) {
		return nil, nil, localize.Error("file.sqlite.invalid_file")
	}

	dsn := (&url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(3000)&_pragma=cache_size(-1000)&_pragma=temp_store(FILE)",
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if _, err := db.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		db.Close()
		return nil, nil, err
	}
	return db, info, nil
}

func (m *Module) sqliteTables(c *gin.Context) {
	path, err := m.policy.Check(c.Query("path"), false)
	if err != nil {
		fail(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), sqliteQueryTimeout)
	defer cancel()

	db, info, err := openSQLiteReadOnly(ctx, path)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `
		SELECT name, type, COALESCE(sql, '')
		FROM sqlite_master
		WHERE type IN ('table', 'view')
		  AND name NOT LIKE 'sqlite_%'
		ORDER BY CASE type WHEN 'table' THEN 0 ELSE 1 END, name ASC
	`)
	if err != nil {
		response.FailEvent(c, response.System, "file.sqlite.tables_read", err)
		return
	}
	defer rows.Close()

	tables := make([]sqliteTableInfo, 0)
	for rows.Next() {
		var item sqliteTableInfo
		if err := rows.Scan(&item.Name, &item.Type, &item.SQL); err != nil {
			response.FailEvent(c, response.System, "file.sqlite.tables_parse", err)
			return
		}
		tables = append(tables, item)
	}
	if err := rows.Err(); err != nil {
		response.FailEvent(c, response.System, "file.sqlite.tables_read", err)
		return
	}

	for i := range tables {
		var count int64
		countSQL := "SELECT COUNT(*) FROM " + quoteSQLiteIdent(tables[i].Name)
		if err := db.QueryRowContext(ctx, countSQL).Scan(&count); err == nil {
			tables[i].RowCount = count
		} else {
			tables[i].RowCount = -1
		}
	}

	response.OK(c, gin.H{
		"path":   path,
		"name":   filepath.Base(path),
		"size":   info.Size(),
		"tables": tables,
	})
}

func (m *Module) sqliteRows(c *gin.Context) {
	path, err := m.policy.Check(c.Query("path"), false)
	if err != nil {
		fail(c, err)
		return
	}
	tableName := strings.TrimSpace(c.Query("table"))
	if tableName == "" {
		response.FailEvent(c, response.Invalid, "file.sqlite.table_required")
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", strconv.Itoa(sqliteDefaultPageSize)))
	if pageSize < 1 {
		pageSize = sqliteDefaultPageSize
	}
	if pageSize > sqliteMaxPageSize {
		pageSize = sqliteMaxPageSize
	}
	keyword := strings.TrimSpace(c.Query("keyword"))

	ctx, cancel := context.WithTimeout(c.Request.Context(), sqliteQueryTimeout)
	defer cancel()

	db, _, err := openSQLiteReadOnly(ctx, path)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	defer db.Close()

	// 先在 sqlite_master 中校验表/视图是否存在，避免拼接未验证的表名。
	var objType, ddl string
	err = db.QueryRowContext(ctx, `
		SELECT type, COALESCE(sql, '')
		FROM sqlite_master
		WHERE type IN ('table', 'view')
		  AND name = ?
		  AND name NOT LIKE 'sqlite_%'
	`, tableName).Scan(&objType, &ddl)
	if err == sql.ErrNoRows {
		response.FailEvent(c, response.NotFound, "file.sqlite.table_missing")
		return
	}
	if err != nil {
		response.FailEvent(c, response.System, "file.sqlite.table_validate", err)
		return
	}

	columns, err := readSQLiteColumns(ctx, db, tableName)
	if err != nil {
		response.FailEvent(c, response.System, "file.sqlite.schema_read", err)
		return
	}

	quotedTable := quoteSQLiteIdent(tableName)
	whereClause := ""
	args := make([]any, 0)
	if keyword != "" && len(columns) > 0 {
		parts := make([]string, 0, len(columns))
		likeArg := "%" + keyword + "%"
		for _, col := range columns {
			parts = append(parts, fmt.Sprintf("CAST(%s AS TEXT) LIKE ?", quoteSQLiteIdent(col.Name)))
			args = append(args, likeArg)
		}
		whereClause = " WHERE " + strings.Join(parts, " OR ")
	}

	var total int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quotedTable+whereClause, args...).Scan(&total); err != nil {
		response.FailEvent(c, response.System, "file.sqlite.row_count", err)
		return
	}

	offset := (page - 1) * pageSize
	queryArgs := append(append([]any{}, args...), pageSize, offset)
	dataRows, err := db.QueryContext(ctx, "SELECT * FROM "+quotedTable+whereClause+" LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		response.FailEvent(c, response.System, "file.sqlite.table_query", err)
		return
	}
	defer dataRows.Close()

	colNames, err := dataRows.Columns()
	if err != nil {
		response.FailEvent(c, response.System, "file.sqlite.columns_read", err)
		return
	}

	resultRows := make([]map[string]any, 0)
	for dataRows.Next() {
		rawVals := make([]any, len(colNames))
		dest := make([]any, len(colNames))
		for i := range rawVals {
			dest[i] = &rawVals[i]
		}
		if err := dataRows.Scan(dest...); err != nil {
			response.FailEvent(c, response.System, "file.sqlite.rows_read", err)
			return
		}
		rowMap := make(map[string]any, len(colNames))
		for i, name := range colNames {
			rowMap[name] = formatSQLiteCell(rawVals[i])
		}
		resultRows = append(resultRows, rowMap)
	}
	if err := dataRows.Err(); err != nil {
		response.FailEvent(c, response.System, "file.sqlite.rows_read", err)
		return
	}

	response.OK(c, gin.H{
		"table":    tableName,
		"type":     objType,
		"ddl":      ddl,
		"columns":  columns,
		"rows":     resultRows,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func readSQLiteColumns(ctx context.Context, db *sql.DB, tableName string) ([]sqliteColumnInfo, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+quoteSQLiteIdent(tableName)+")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols := make([]sqliteColumnInfo, 0)
	for rows.Next() {
		var col sqliteColumnInfo
		var notNullInt int
		var dflt sql.NullString
		if err := rows.Scan(&col.CID, &col.Name, &col.Type, &notNullInt, &dflt, &col.PK); err != nil {
			return nil, err
		}
		col.NotNull = notNullInt != 0
		if dflt.Valid {
			v := dflt.String
			col.DefaultValue = &v
		}
		cols = append(cols, col)
	}
	return cols, rows.Err()
}

func formatSQLiteCell(v any) any {
	switch val := v.(type) {
	case nil:
		return nil
	case []byte:
		if utf8.Valid(val) && !bytes.ContainsRune(val, 0) {
			return truncateRunes(string(val), sqliteMaxCellRunes)
		}
		return fmt.Sprintf("<BLOB %d bytes>", len(val))
	case string:
		return truncateRunes(val, sqliteMaxCellRunes)
	case time.Time:
		return val.Format(time.RFC3339)
	default:
		return val
	}
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "…"
}
