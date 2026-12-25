package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupTestEnv(t *testing.T) (*Module, *gin.Engine, *gorm.DB, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	installDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(installDir, "data"), 0700); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	cfg, err := config.New(installDir)
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	cfg.ListenAddr = "127.0.0.1"
	cfg.Port = 8512
	mod := New(db, cfg)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = mod.Close(ctx)
	})

	r := gin.New()
	mod.Routes(r.Group("", func(c *gin.Context) {
		c.Set("panel.session", auth.Session{User: store.User{ID: 1, Role: "admin"}, Token: "interactive-session"})
	}))
	mod.RegisterPublicRoutes(r)
	return mod, r, db, installDir
}

func TestMcpPanelConfigRequiresInteractiveAdmin(t *testing.T) {
	mod, _, _, _ := setupTestEnv(t)
	for _, session := range []auth.Session{
		{Token: "session", User: store.User{ID: 1, Role: "user", Permissions: "*"}},
		{Token: "api-token", User: store.User{ID: 1, Role: "admin"}, IsAPIToken: true, TokenScopes: "*"},
	} {
		r := gin.New()
		mod.Routes(r.Group("", func(c *gin.Context) { c.Set("panel.session", session) }))
		if rec := doJSONRequest(t, r, http.MethodGet, "/api/mcp/config", nil, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("MCP settings must require interactive admin, got %d", rec.Code)
		}
	}
}

func TestLegacyTokenCleanupKeepsRevokedCredentialsRevoked(t *testing.T) {
	for _, migrated := range []bool{false, true} {
		mod, _, db, _ := setupTestEnv(t)
		legacy := "legacy-fixture-token"
		raw, _ := json.Marshal(Config{Enabled: true, Token: legacy})
		if err := db.Create(&store.Setting{Key: settingKey, Value: string(raw)}).Error; err != nil {
			t.Fatal(err)
		}
		cred := MCPCredential{ID: "migrated", Name: "Migrated", Enabled: true, TokenPrefix: legacy[:12], TokenHash: hashMCPToken(legacy), TokenEnc: legacy}
		if migrated {
			if err := db.Create(&cred).Error; err != nil {
				t.Fatal(err)
			}
		}
		restarted := New(db, mod.cfg)
		if restarted.initErr != nil {
			t.Fatal(restarted.initErr)
		}
		var setting store.Setting
		if err := db.Take(&setting, "key = ?", settingKey).Error; err != nil || strings.Contains(setting.Value, "token") {
			t.Fatalf("old setting was not cleared: %v", err)
		}
		r := gin.New()
		restarted.RegisterPublicRoutes(r)
		check := func(token string, want int) {
			t.Helper()
			rec := doJSONRequest(t, r, http.MethodPost, "/mcp", rpcRequest{JSONRPC: "2.0", Method: "ping", ID: json.RawMessage("1")}, map[string]string{"Authorization": "Bearer " + token})
			if rec.Code != want {
				t.Fatalf("migrated=%t: expected status %d, got %d", migrated, want, rec.Code)
			}
		}
		check(legacy, http.StatusUnauthorized)
		if migrated {
			if err := db.Take(&cred, "id = ?", cred.ID).Error; err != nil {
				t.Fatal(err)
			}
			rotated, err := restarted.decryptToken(cred.TokenEnc)
			if err != nil {
				t.Fatal(err)
			}
			check(rotated, http.StatusOK)
			if err := db.Delete(&cred).Error; err != nil {
				t.Fatal(err)
			}
			check(rotated, http.StatusUnauthorized)
		}
	}
}

func doJSONRequest(t *testing.T, r http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestConfigAdminAPIAndTokenRotation(t *testing.T) {
	_, r, db, _ := setupTestEnv(t)

	// Reading settings on a fresh install must not create credentials.
	rec := doJSONRequest(t, r, http.MethodGet, "/api/mcp/config", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mcp/config status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var getResp struct {
		Code int            `json:"code"`
		Data ConfigResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("unmarshal getResp: %v", err)
	}
	if getResp.Code != 0 {
		t.Fatalf("expected code 0, got %d", getResp.Code)
	}
	if getResp.Data.Endpoint != "/mcp" {
		t.Fatalf("expected endpoint /mcp, got %q", getResp.Data.Endpoint)
	}
	if getResp.Data.Token != "" {
		t.Fatal("fresh config contains a token")
	}
	if getResp.Data.Enabled {
		t.Fatalf("expected disabled by default")
	}
	if !getResp.Data.AllowSystemRead || getResp.Data.AllowDockerManage || getResp.Data.AllowFileRead || getResp.Data.AllowServiceManage {
		t.Fatalf("unexpected default permission flags: %+v", getResp.Data.Config)
	}
	var count int64
	if err := db.Model(&store.Setting{}).Where("key = ?", settingKey).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("reading default settings created a row: count=%d err=%v", count, err)
	}
	origToken := "existing-legacy-token"
	if rec := doJSONRequest(t, r, http.MethodPut, "/api/mcp/config", map[string]any{"token": origToken}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("retired explicit token returned %d", rec.Code)
	}

	// Settings updates do not expose credentials.
	rec = doJSONRequest(t, r, http.MethodPut, "/api/mcp/config", map[string]any{
		"enabled":            true,
		"allowSystemRead":    true,
		"allowWebsiteRead":   false,
		"allowDockerRead":    true,
		"allowDockerManage":  false,
		"allowFileRead":      true,
		"allowWafRead":       true,
		"allowServiceRead":   false,
		"allowServiceManage": false,
		"allowCronRead":      true,
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/mcp/config status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var putResp struct {
		Code int            `json:"code"`
		Data ConfigResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &putResp); err != nil {
		t.Fatalf("unmarshal putResp: %v", err)
	}
	if putResp.Data.Token != "" {
		t.Fatal("settings unexpectedly returned a token")
	}
	if !putResp.Data.Enabled || putResp.Data.AllowWebsiteRead || !putResp.Data.AllowFileRead {
		t.Fatalf("unexpected updated config: %+v", putResp.Data.Config)
	}

	// Rotate token generates a new token
	rec = doJSONRequest(t, r, http.MethodPost, "/api/mcp/token/rotate", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/mcp/token/rotate status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var rotResp struct {
		Code int            `json:"code"`
		Data ConfigResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rotResp); err != nil {
		t.Fatalf("unmarshal rotResp: %v", err)
	}
	if rotResp.Data.Token == origToken || !strings.HasPrefix(rotResp.Data.Token, "ezmcp_") {
		t.Fatalf("expected rotated token, got %q", rotResp.Data.Token)
	}
}

func TestServiceStartsWithoutProvisioningCredentials(t *testing.T) {
	mod, r, db, _ := setupTestEnv(t)
	status := doJSONRequest(t, r, http.MethodGet, "/api/mcp/status", nil, nil)
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"enabled":false`) || !strings.Contains(status.Body.String(), `"credentialCount":0`) {
		t.Fatalf("unexpected fresh MCP status: %d %s", status.Code, status.Body.String())
	}
	if rec := doJSONRequest(t, r, http.MethodPost, "/api/mcp/service", map[string]bool{"enabled": true}, nil); rec.Code != http.StatusOK {
		t.Fatalf("starting MCP service returned %d", rec.Code)
	}
	restarted := New(db, mod.cfg)
	cfg, err := restarted.loadConfig()
	if err != nil || !cfg.Enabled || cfg.Token != "" {
		t.Fatalf("starting or restarting created a token or lost the service state: enabled=%t err=%v", cfg.Enabled, err)
	}
	var count int64
	if err := db.Model(&MCPCredential{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("credential count = %d, err = %v", count, err)
	}
	if rec := doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("MCP request without a credential returned %d", rec.Code)
	}
}

func TestCredentialCallLogFilter(t *testing.T) {
	m, r, _, _ := setupTestEnv(t)
	for _, entry := range []MCPLog{
		{CredentialID: "first", Method: "initialize"},
		{CredentialID: "second", Method: "tools/call"},
	} {
		m.recordCallLog(entry.CredentialID, "", "127.0.0.1", entry.Method, "", true, 1, "")
	}
	for path, want := range map[string]string{
		"/api/mcp/logs?limit=1":                    "second",
		"/api/mcp/logs?limit=1&credentialId=first": "first",
	} {
		res := doJSONRequest(t, r, http.MethodGet, path, nil, nil)
		var result struct {
			Data struct {
				List []MCPLog `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if res.Code != http.StatusOK || len(result.Data.List) != 1 || result.Data.List[0].CredentialID != want {
			t.Fatalf("unexpected logs for %s: %d %s", path, res.Code, res.Body.String())
		}
	}
}

func TestMCPIndependentListenerPort(t *testing.T) {
	mod, r, _, _ := setupTestEnv(t)
	set := func(in map[string]any, want int) {
		t.Helper()
		res := doJSONRequest(t, r, http.MethodPost, "/api/mcp/service", in, nil)
		if res.Code != want {
			t.Fatalf("service returned %d, want %d: %s", res.Code, want, res.Body.String())
		}
	}
	reserve := func() net.Listener {
		t.Helper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		return ln
	}
	first, second := reserve(), reserve()
	firstPort, secondPort := first.Addr().(*net.TCPAddr).Port, second.Addr().(*net.TCPAddr).Port
	_ = first.Close()
	set(map[string]any{"port": mod.cfg.Port}, http.StatusBadRequest)
	set(map[string]any{"port": firstPort}, http.StatusOK)
	if mod.ManagementPort() != 0 {
		t.Fatal("saving the port started the disabled MCP listener")
	}
	set(map[string]any{"enabled": true}, http.StatusOK)
	set(map[string]any{"port": secondPort}, http.StatusConflict)
	if mod.ManagementPort() != firstPort {
		t.Fatal("failed port change did not preserve the current listener")
	}
	_ = second.Close()
	set(map[string]any{"port": secondPort}, http.StatusOK)
	client := &http.Client{Timeout: time.Second}
	res, err := client.Get("http://127.0.0.1:" + strconv.Itoa(secondPort) + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("dedicated endpoint requires a credential, got %d", res.StatusCode)
	}
	if conn, err := net.DialTimeout("tcp", first.Addr().String(), time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("previous MCP port is still listening")
	}
	set(map[string]any{"enabled": false}, http.StatusOK)
	if mod.ManagementPort() != 0 {
		t.Fatal("MCP port was not released on stop")
	}
}

func TestMCPAuthAndProtocol(t *testing.T) {
	mod, r, _, _ := setupTestEnv(t)

	cfg, err := mod.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}

	// Disabled -> 403
	rec := doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "ping",
	}, map[string]string{"Authorization": "Bearer " + cfg.Token})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when disabled, got %d", rec.Code)
	}

	// Enable MCP
	cfg.Enabled = true
	cfg.Token = "protocol-test-token"
	if err := mod.saveConfigLocked(cfg); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}

	if err := mod.db.Create(&MCPCredential{ID: "test-cred", Name: "Protocol test", TokenPrefix: "test-cred", Enabled: true, TokenEnc: cfg.Token, TokenHash: hashMCPToken(cfg.Token), Permissions: defaultToolPermissions()}).Error; err != nil {
		t.Fatal(err)
	}

	// Wrong token -> 401
	rec = doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "ping",
	}, map[string]string{"Authorization": "Bearer wrong-token"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong token, got %d", rec.Code)
	}

	// GET /mcp with query token is rejected (Bearer header required) -> 401
	rec = doJSONRequest(t, r, http.MethodGet, "/mcp?token="+cfg.Token, nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for query token on GET /mcp, got %d: %s", rec.Code, rec.Body.String())
	}

	authHeader := map[string]string{"Authorization": "Bearer " + cfg.Token}

	// GET /mcp with Authorization Bearer -> 200
	rec = doJSONRequest(t, r, http.MethodGet, "/mcp", nil, authHeader)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET /mcp, got %d: %s", rec.Code, rec.Body.String())
	}

	// initialize
	rec = doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
	}, authHeader)
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"protocolVersion":"2024-11-05"`) || !strings.Contains(rec.Body.String(), `"ezpanel-mcp"`) {
		t.Fatalf("unexpected initialize response: %s", rec.Body.String())
	}

	// notifications/initialized
	rec = doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0", "method": "notifications/initialized",
	}, authHeader)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("notifications/initialized status = %d, want 202", rec.Code)
	}

	// ping
	rec = doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "ping",
	}, authHeader)
	if rec.Code != http.StatusOK {
		t.Fatalf("ping status = %d", rec.Code)
	}

	// tools/list only returns enabled tools
	rec = doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/list",
	}, authHeader)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/list status = %d", rec.Code)
	}
	var listResp struct {
		Result struct {
			Tools []toolSpec `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	toolNames := map[string]bool{}
	for _, tool := range listResp.Result.Tools {
		toolNames[tool.Name] = true
	}
	if !toolNames["get_system_status"] || !toolNames["list_websites"] || !toolNames["list_crons"] {
		t.Fatalf("expected default read tools in tools/list, got %v", toolNames)
	}
	if toolNames["manage_docker_container"] || toolNames["read_file"] || toolNames["restart_systemd_service"] {
		t.Fatalf("disabled tools must not appear in tools/list, got %v", toolNames)
	}

	// A new global cap can remove a tool from this credential, but cannot grant one.
	cfg.ToolLimits = map[string]bool{"allowWebsiteRead": false, "allowFileRead": true}
	if err := mod.saveConfigLocked(cfg); err != nil {
		t.Fatal(err)
	}
	rec = doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0", "id": 31, "method": "tools/list",
	}, authHeader)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"name":"list_websites"`) ||
		strings.Contains(rec.Body.String(), `"name":"read_file"`) || !strings.Contains(rec.Body.String(), `"name":"get_system_status"`) {
		t.Fatalf("unexpected effective permissions: %d %s", rec.Code, rec.Body.String())
	}

	// tools/call on disabled tool -> permission denied error
	rec = doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "read_file",
			"arguments": map[string]any{"path": "/etc/hosts"},
		},
	}, authHeader)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/call status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":-32003`) {
		t.Fatalf("expected permission denied -32003, got: %s", rec.Body.String())
	}
}

func TestMCPToolsExecution(t *testing.T) {
	mod, r, db, installDir := setupTestEnv(t)

	cfg, err := mod.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	cfg.Enabled = true
	cfg.Token = "tools-test-token"
	cfg.AllowFileRead = true
	cfg.AllowDockerManage = true
	cfg.AllowServiceManage = true
	if err := mod.saveConfigLocked(cfg); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	tmpDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	perms := defaultToolPermissions()
	perms.AllowFileRead = true
	perms.FileRoots = []string{tmpDir}
	perms.AllowDockerManage = true
	perms.AllowServiceManage = true
	if err := db.Create(&MCPCredential{ID: "tool-cred", Name: "Tool test", TokenPrefix: "tool-cred", Enabled: true, TokenEnc: cfg.Token, TokenHash: hashMCPToken(cfg.Token), Permissions: perms}).Error; err != nil {
		t.Fatal(err)
	}
	authHeader := map[string]string{"Authorization": "Bearer " + cfg.Token}

	callTool := func(name string, args map[string]any) callToolResult {
		t.Helper()
		rec := doJSONRequest(t, r, http.MethodPost, "/mcp", map[string]any{
			"jsonrpc": "2.0",
			"id":      10,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      name,
				"arguments": args,
			},
		}, authHeader)
		if rec.Code != http.StatusOK {
			t.Fatalf("call %s HTTP status = %d: %s", name, rec.Code, rec.Body.String())
		}
		var resp struct {
			Result callToolResult `json:"result"`
			Error  *rpcError      `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal %s: %v", name, err)
		}
		if resp.Error != nil {
			t.Fatalf("unexpected RPC error for %s: %+v", name, resp.Error)
		}
		return resp.Result
	}

	// 1. get_system_status
	res := callTool("get_system_status", nil)
	if res.IsError || len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, `"hostname"`) {
		t.Fatalf("unexpected get_system_status result: %+v", res)
	}

	// 2. list_websites
	if err := db.Create(&store.Website{
		ID:          "site-1",
		Name:        "example",
		Domains:     "example.com",
		Type:        "static",
		ProjectType: "static",
		Root:        "/www/wwwroot/example",
		Enabled:     true,
		SSLEnabled:  true,
	}).Error; err != nil {
		t.Fatalf("seed website: %v", err)
	}
	res = callTool("list_websites", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, "example.com") {
		t.Fatalf("unexpected list_websites result: %+v", res)
	}

	// 3. list_crons
	if err := db.Create(&store.CronJob{
		ID:       "cron-1",
		Name:     "Nightly Backup",
		Type:     "shell",
		Schedule: "0 2 * * *",
		Config:   "{}",
		Enabled:  true,
	}).Error; err != nil {
		t.Fatalf("seed cron: %v", err)
	}
	res = callTool("list_crons", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, "Nightly Backup") {
		t.Fatalf("unexpected list_crons result: %+v", res)
	}

	// 4. get_uptime_status (table absent -> empty list)
	res = callTool("get_uptime_status", nil)
	if res.IsError || strings.TrimSpace(res.Content[0].Text) != "[]" {
		t.Fatalf("unexpected get_uptime_status (no table): %+v", res)
	}

	// 5. list_files & read_file + security checks
	sampleFile := filepath.Join(tmpDir, "hello.txt")
	if err := os.WriteFile(sampleFile, []byte("hello ezpanel mcp"), 0600); err != nil {
		t.Fatalf("write sampleFile: %v", err)
	}
	keyFile := filepath.Join(tmpDir, "server.key")
	if err := os.WriteFile(keyFile, []byte("SECRET"), 0600); err != nil {
		t.Fatalf("write keyFile: %v", err)
	}
	rsaFile := filepath.Join(tmpDir, "id_rsa")
	if err := os.WriteFile(rsaFile, []byte("SECRET"), 0600); err != nil {
		t.Fatalf("write rsaFile: %v", err)
	}

	res = callTool("list_files", map[string]any{"path": tmpDir})
	if res.IsError || !strings.Contains(res.Content[0].Text, "hello.txt") {
		t.Fatalf("unexpected list_files result: %+v", res)
	}
	res = callTool("list_files", map[string]any{"path": tmpDir + "/../"})
	if !res.IsError {
		t.Fatalf("expected traversal error for list_files")
	}

	res = callTool("read_file", map[string]any{"path": sampleFile})
	if res.IsError || !strings.Contains(res.Content[0].Text, "hello ezpanel mcp") {
		t.Fatalf("unexpected read_file result: %+v", res)
	}
	for _, blocked := range []string{"/etc/shadow", keyFile, rsaFile, tmpDir + "/../hello.txt"} {
		res = callTool("read_file", map[string]any{"path": blocked})
		if !res.IsError {
			t.Fatalf("expected read_file to refuse %q, got: %+v", blocked, res)
		}
	}

	// 6. WAF overview & events (missing waf.db -> graceful)
	res = callTool("get_waf_overview", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, `"available": false`) {
		t.Fatalf("unexpected get_waf_overview without waf.db: %+v", res)
	}
	res = callTool("list_waf_events", nil)
	if res.IsError || strings.TrimSpace(res.Content[0].Text) != "[]" {
		t.Fatalf("unexpected list_waf_events without waf.db: %+v", res)
	}

	// Seed waf.db and re-test
	wafPath := filepath.Join(installDir, "data", "waf.db")
	wafDB, err := gorm.Open(sqlite.Open(wafPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open waf.db: %v", err)
	}
	if err := wafDB.Exec(`
		CREATE TABLE waf_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			occurred_at INTEGER NOT NULL,
			site_id TEXT NOT NULL,
			domain TEXT NOT NULL,
			client_ip TEXT NOT NULL,
			location TEXT NOT NULL DEFAULT '',
			method TEXT NOT NULL,
			uri TEXT NOT NULL,
			rule_group TEXT NOT NULL,
			rule_id TEXT NOT NULL,
			rule_name TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL,
			status_code INTEGER NOT NULL DEFAULT 403
		);
		CREATE TABLE waf_bans (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ip TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			expires_at INTEGER NOT NULL DEFAULT 0
		);
	`).Error; err != nil {
		t.Fatalf("create waf tables: %v", err)
	}
	now := time.Now().Unix()
	if err := wafDB.Exec(`INSERT INTO waf_events (occurred_at, site_id, domain, client_ip, method, uri, rule_group, rule_id, rule_name, action, status_code) VALUES (?, 's1', 'example.com', '1.2.3.4', 'GET', '/admin?id=1 OR 1=1', 'sqli', 'r1', 'SQLi', 'block', 403)`, now).Error; err != nil {
		t.Fatalf("insert waf event: %v", err)
	}
	if err := wafDB.Exec(`INSERT INTO waf_bans (ip, status, expires_at) VALUES ('1.2.3.4', 'active', 0)`).Error; err != nil {
		t.Fatalf("insert waf ban: %v", err)
	}
	sqlDB, _ := wafDB.DB()
	_ = sqlDB.Close()

	res = callTool("get_waf_overview", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, `"eventsLast24h": 1`) || !strings.Contains(res.Content[0].Text, `"activeBans": 1`) {
		t.Fatalf("unexpected get_waf_overview with waf.db: %+v", res)
	}
	res = callTool("list_waf_events", map[string]any{"limit": 10})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"1.2.3.4"`) {
		t.Fatalf("unexpected list_waf_events with waf.db: %+v", res)
	}

	// 7. Protected service restart & invalid docker args
	for _, protected := range []string{"ezpanel.service", "sshd.service", "ssh.service", "sshd"} {
		res = callTool("restart_systemd_service", map[string]any{"unit": protected})
		if !res.IsError || !strings.Contains(res.Content[0].Text, "protected") {
			t.Fatalf("expected protected service refusal for %q, got: %+v", protected, res)
		}
	}
	res = callTool("manage_docker_container", map[string]any{"container": "bad;rm -rf /", "action": "restart"})
	if !res.IsError {
		t.Fatalf("expected invalid container name error")
	}
	res = callTool("manage_docker_container", map[string]any{"container": "nginx", "action": "kill"})
	if !res.IsError {
		t.Fatalf("expected invalid docker action error")
	}
}
