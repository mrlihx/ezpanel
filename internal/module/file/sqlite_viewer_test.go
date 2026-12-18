package file

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"ezpanel/internal/pathsafe"

	"github.com/gin-gonic/gin"
	_ "github.com/glebarez/go-sqlite"
)

func TestSQLiteViewerReadOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sample.db")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sample db: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			bio TEXT,
			avatar BLOB
		);
		INSERT INTO users (name, bio, avatar) VALUES
			('alice', 'admin user', X'00010203'),
			('bob', NULL, NULL);
		CREATE VIEW active_users AS SELECT id, name FROM users;
	`)
	if err != nil {
		db.Close()
		t.Fatalf("seed sample db: %v", err)
	}
	db.Close()

	// 验证底层连接严格只读，任何写操作必须失败
	roDB, _, err := openSQLiteReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("openSQLiteReadOnly: %v", err)
	}
	if _, err := roDB.Exec("INSERT INTO users (name) VALUES ('hacker')"); err == nil {
		roDB.Close()
		t.Fatalf("expected write to fail on read-only SQLite connection")
	}
	roDB.Close()

	// 验证非 SQLite 文件被拒绝
	txtPath := filepath.Join(dir, "not-a-db.db")
	if err := os.WriteFile(txtPath, []byte("plain text file"), 0644); err != nil {
		t.Fatalf("write txt file: %v", err)
	}
	if _, _, err := openSQLiteReadOnly(context.Background(), txtPath); err == nil {
		t.Fatalf("expected non-sqlite file to be rejected")
	}

	policy, err := pathsafe.NewFileManager(filepath.Join(dir, "install"))
	if err != nil {
		t.Fatalf("NewFileManager: %v", err)
	}
	m := &Module{policy: policy}

	// 测试 /sqlite/tables
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/files/sqlite/tables?path="+url.QueryEscape(dbPath), nil)
	m.sqliteTables(c)
	if rec.Code != http.StatusOK {
		t.Fatalf("sqliteTables status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tablesResp struct {
		Code int `json:"code"`
		Data struct {
			Tables []sqliteTableInfo `json:"tables"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tablesResp); err != nil {
		t.Fatalf("unmarshal tablesResp: %v", err)
	}
	if tablesResp.Code != 0 || len(tablesResp.Data.Tables) != 2 {
		t.Fatalf("unexpected tables response: %+v", tablesResp)
	}
	if tablesResp.Data.Tables[0].Name != "users" || tablesResp.Data.Tables[0].RowCount != 2 {
		t.Fatalf("unexpected first table: %+v", tablesResp.Data.Tables[0])
	}

	// 测试 /sqlite/rows + 关键词过滤
	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/files/sqlite/rows?path="+url.QueryEscape(dbPath)+"&table=users&page=1&page_size=50&keyword=alice", nil)
	m.sqliteRows(c)
	if rec.Code != http.StatusOK {
		t.Fatalf("sqliteRows status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rowsResp struct {
		Code int `json:"code"`
		Data struct {
			Total   int64              `json:"total"`
			Columns []sqliteColumnInfo `json:"columns"`
			Rows    []map[string]any   `json:"rows"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rowsResp); err != nil {
		t.Fatalf("unmarshal rowsResp: %v", err)
	}
	if rowsResp.Code != 0 || rowsResp.Data.Total != 1 || len(rowsResp.Data.Rows) != 1 {
		t.Fatalf("unexpected rows response: %+v", rowsResp)
	}
	if rowsResp.Data.Rows[0]["avatar"] != "<BLOB 4 bytes>" {
		t.Fatalf("expected formatted BLOB, got %v", rowsResp.Data.Rows[0]["avatar"])
	}
}
