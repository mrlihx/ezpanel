package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/server"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	settingKey      = "mcp.config"
	protocolVersion = "2024-11-05"
	serverName      = "ezpanel-mcp"
	serverVersion   = "1.0.0"
	endpointPath    = "/mcp"
	maxRPCBodyBytes = 2 << 20
)

// Config stores the MCP server configuration and tool permission flags.
type Config struct {
	// 只记录新版接口明确设置的上限，旧配置升级后继续按原凭据权限运行。
	ToolLimits         map[string]bool `json:"toolLimits,omitempty"`
	Enabled            bool            `json:"enabled"`
	Port               int             `json:"port,omitempty"`
	Token              string          `json:"token,omitempty"`
	AllowSystemRead    bool            `json:"allowSystemRead"`   // default true: CPU/mem/disk/load/uptime
	AllowWebsiteRead   bool            `json:"allowWebsiteRead"`  // default true: list websites & SSL status
	AllowDockerRead    bool            `json:"allowDockerRead"`   // default true: list containers
	AllowDockerManage  bool            `json:"allowDockerManage"` // default false: start/stop/restart container
	FileRoots          []string        `json:"fileRoots,omitempty"`
	AllowFileRead      bool            `json:"allowFileRead"`      // default false: list/read files (read-only, max 128KB)
	AllowWafRead       bool            `json:"allowWafRead"`       // default true: WAF overview & recent blocked events
	AllowServiceRead   bool            `json:"allowServiceRead"`   // default true: list systemd services & read journalctl logs
	AllowServiceManage bool            `json:"allowServiceManage"` // default false: restart non-protected systemd service
	AllowCronRead      bool            `json:"allowCronRead"`      // default true: list cron jobs
}

// ConfigResponse extends Config with the public MCP endpoint path.
type ConfigResponse struct {
	Config
	Endpoint string `json:"endpoint"`
}

type updateConfigInput struct {
	Enabled            bool   `json:"enabled"`
	Port               *int   `json:"port"`
	Token              string `json:"token"`
	AllowSystemRead    *bool  `json:"allowSystemRead"`
	AllowWebsiteRead   *bool  `json:"allowWebsiteRead"`
	AllowDockerRead    *bool  `json:"allowDockerRead"`
	AllowDockerManage  *bool  `json:"allowDockerManage"`
	AllowFileRead      *bool  `json:"allowFileRead"`
	AllowWafRead       *bool  `json:"allowWafRead"`
	AllowServiceRead   *bool  `json:"allowServiceRead"`
	AllowServiceManage *bool  `json:"allowServiceManage"`
	AllowCronRead      *bool  `json:"allowCronRead"`
}

// WAFReader provides read-only WAF queries backed by the shared waf.Module DB pool.
type WAFReader interface {
	MCPReadOverview(ctx context.Context) (map[string]any, error)
	MCPListEvents(ctx context.Context, limit int, domain, clientIP string) ([]map[string]any, error)
}

// Module implements the panel MCP operations server.
type Module struct {
	toolsOnce   sync.Once
	toolsByName map[string]registeredTool
	db          *gorm.DB
	cfg         config.Config
	wafReader   WAFReader
	mu          sync.Mutex
	listener    *server.Listener
	syncPort    func(context.Context, int) error
	bound       listenerConfig
	listenErr   string
	initErr     error
	logMu       sync.Mutex
	logLoaded   bool
	logSeq      uint
	logMem      []MCPLog
	authFailMu  sync.Mutex
	authFails   map[string]mcpAuthFailState
}

type mcpAuthFailState struct {
	count       int
	windowStart time.Time
	lastLogged  time.Time
}

// SetFirewallPortSync 在启动监听前接入面板管理的防火墙。
func (m *Module) SetFirewallPortSync(sync func(context.Context, int) error) {
	m.syncPort = sync
}

// SetWAFReader injects a shared read-only WAF query provider.
func (m *Module) SetWAFReader(r WAFReader) {
	m.mu.Lock()
	m.wafReader = r
	m.mu.Unlock()
}

// New creates a new MCP module instance.
func New(db *gorm.DB, cfg config.Config) *Module {
	m := &Module{
		db:  db,
		cfg: cfg,
	}
	m.initErr = m.ensureTables()
	m.listener = server.NewListener(m.publicHandler())
	return m
}

// Name returns the module name for server.Module.
func (m *Module) Name() string {
	return "mcp"
}

// Routes registers authenticated panel admin routes.
func (m *Module) Routes(r *gin.RouterGroup) {
	g := r.Group("/api/mcp", func(c *gin.Context) { auth.RequireAdminSession(c) })
	g.GET("/status", m.handleGetStatus)
	g.POST("/service", m.handleSetService)
	g.GET("/credentials", m.handleListCredentials)
	g.POST("/credentials", m.handleCreateCredential)
	g.PUT("/credentials/:id", m.handleUpdateCredential)
	g.PUT("/credentials/:id/status", m.handleToggleCredentialStatus)
	g.DELETE("/credentials/:id", m.handleDeleteCredential)
	g.GET("/credentials/:id/secret", m.handleGetCredentialSecret)
	g.GET("/logs", m.handleListLogs)
	g.DELETE("/logs", m.handleClearLogs)
	g.GET("/config", m.handleGetConfig)
	g.PUT("/config", m.handleUpdateConfig)
	g.POST("/token/rotate", m.handleRotateToken)
}

// RegisterPublicRoutes registers the public MCP endpoint on the root engine.
func (m *Module) RegisterPublicRoutes(r *gin.Engine) {
	r.GET(endpointPath, m.handleMCPGet)
	r.POST(endpointPath, m.handleMCPPost)
}

func defaultConfig() Config {
	return Config{
		Enabled:            false,
		AllowSystemRead:    true,
		AllowWebsiteRead:   true,
		AllowDockerRead:    true,
		AllowDockerManage:  false,
		AllowFileRead:      false,
		AllowWafRead:       true,
		AllowServiceRead:   true,
		AllowServiceManage: false,
		AllowCronRead:      true,
	}
}

func generateToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "ezmcp_" + hex.EncodeToString(b[:]), nil
}

func (m *Module) loadConfigLocked() (Config, error) {
	cfg := defaultConfig()
	if m.initErr != nil {
		return cfg, m.initErr
	}
	var row store.Setting
	err := m.db.Where("key = ?", settingKey).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return cfg, nil
		}
		return cfg, err
	}
	if strings.TrimSpace(row.Value) != "" {
		if unmarshalErr := json.Unmarshal([]byte(row.Value), &cfg); unmarshalErr != nil {
			return cfg, unmarshalErr
		}
	}
	cfg.Token = ""
	return cfg, nil
}

func (m *Module) saveConfigLocked(cfg Config) error {
	cfg.Token = ""

	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return m.db.Save(&store.Setting{
		Key:   settingKey,
		Value: string(raw),
	}).Error
}

func (m *Module) loadConfig() (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadConfigLocked()
}

func (m *Module) handleGetConfig(c *gin.Context) {
	cfg, err := m.loadConfig()
	if err != nil {
		response.FailEvent(c, response.Internal, "api.reading_mcp_configuration_failed")
		return
	}
	response.OK(c, ConfigResponse{
		Config:   cfg,
		Endpoint: endpointPath,
	})
}

func (m *Module) handleUpdateConfig(c *gin.Context) {
	var in updateConfigInput
	if !response.Bind(c, &in) {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	existing, err := m.loadConfigLocked()
	if err != nil {
		response.FailEvent(c, response.Internal, "api.reading_mcp_configuration_failed")
		return
	}

	next := existing
	next.ToolLimits = maps.Clone(existing.ToolLimits)
	next.Enabled = in.Enabled
	for _, change := range []struct {
		name    string
		input   *bool
		current *bool
	}{
		{"allowSystemRead", in.AllowSystemRead, &next.AllowSystemRead},
		{"allowWebsiteRead", in.AllowWebsiteRead, &next.AllowWebsiteRead},
		{"allowDockerRead", in.AllowDockerRead, &next.AllowDockerRead},
		{"allowDockerManage", in.AllowDockerManage, &next.AllowDockerManage},
		{"allowFileRead", in.AllowFileRead, &next.AllowFileRead},
		{"allowWafRead", in.AllowWafRead, &next.AllowWafRead},
		{"allowServiceRead", in.AllowServiceRead, &next.AllowServiceRead},
		{"allowServiceManage", in.AllowServiceManage, &next.AllowServiceManage},
		{"allowCronRead", in.AllowCronRead, &next.AllowCronRead},
	} {
		if change.input == nil {
			continue
		}
		*change.current = *change.input
		if next.ToolLimits == nil {
			next.ToolLimits = make(map[string]bool)
		}
		next.ToolLimits[change.name] = *change.input
	}
	if strings.TrimSpace(in.Token) != "" {
		response.FailEvent(c, response.Invalid, "api.please_create_or_update_keys_in_the")
		return
	}
	if in.Port != nil {
		next.Port = *in.Port
	}

	if code, err := m.updateListenerLocked(c.Request.Context(), existing, next, in.Port != nil); err != nil {
		response.FailError(c, code, err)
		return
	}

	response.OK(c, ConfigResponse{
		Config:   next,
		Endpoint: endpointPath,
	})
}

func (m *Module) handleRotateToken(c *gin.Context) {
	// 保留旧客户端的轮换入口，新客户端使用独立凭据 API。
	c.Header("Deprecation", "@1796428800")
	m.mu.Lock()
	defer m.mu.Unlock()

	cfg, err := m.loadConfigLocked()
	if err != nil {
		response.FailEvent(c, response.Internal, "api.reading_mcp_configuration_failed")
		return
	}
	token, err := generateToken()
	if err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_generate_mcp_tokens")
		return
	}
	encToken, err := m.encryptToken(token)
	if err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_save_mcp_token")
		return
	}
	now := time.Now().UTC()
	cred := MCPCredential{
		ID: "legacy-managed", Name: "兼容凭据", TokenPrefix: token[:12],
		TokenEnc: encToken, TokenHash: hashMCPToken(token), Enabled: true,
		Permissions: ToolPermissions{
			AllowSystemRead: cfg.AllowSystemRead, AllowWebsiteRead: cfg.AllowWebsiteRead,
			AllowDockerRead: cfg.AllowDockerRead, AllowDockerManage: cfg.AllowDockerManage,
			AllowWafRead: cfg.AllowWafRead, AllowServiceRead: cfg.AllowServiceRead,
			AllowServiceManage: cfg.AllowServiceManage, AllowCronRead: cfg.AllowCronRead,
		},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := m.db.Save(&cred).Error; err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_save_mcp_token")
		return
	}

	c.Header("Cache-Control", "no-store")
	cfg.Token = token
	response.OK(c, ConfigResponse{
		Config:   cfg,
		Endpoint: endpointPath,
	})
}

// JSON-RPC 2.0 wire types

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type callToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callToolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError"`
}

func extractBearerToken(c *gin.Context) string {
	authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(authHeader) >= 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	return ""
}

func (m *Module) handleMCPGet(c *gin.Context) {
	if _, _, ok := m.authenticateCredential(c); !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"name":            serverName,
		"version":         serverVersion,
		"protocolVersion": protocolVersion,
		"status":          "ok",
	})
}

func (m *Module) handleMCPPost(c *gin.Context) {
	start := time.Now()
	cfg, cred, ok := m.authenticateCredential(c)
	if !ok {
		return
	}
	credID, credName := "", ""
	if cred != nil {
		credID = cred.ID
		credName = cred.Name
	}

	body := http.MaxBytesReader(c.Writer, c.Request.Body, maxRPCBodyBytes)
	raw, err := io.ReadAll(body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32600, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.body_limit"))},
			})
			return
		}
		c.JSON(http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.read_body"))},
		})
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		c.JSON(http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.parse_error"))},
		})
		return
	}

	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		c.JSON(http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32600, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.invalid_request"))},
		})
		return
	}

	switch req.Method {
	case "initialize":
		m.recordCallLog(credID, credName, c.ClientIP(), "initialize", "", true, time.Since(start).Milliseconds(), "")
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    serverName,
					"version": serverVersion,
				},
			},
		})

	case "notifications/initialized":
		if len(req.ID) == 0 || string(req.ID) == "null" {
			c.Status(http.StatusAccepted)
			return
		}
		c.JSON(http.StatusAccepted, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		})

	case "ping":
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		})

	case "tools/list":
		m.recordCallLog(credID, credName, c.ClientIP(), "tools/list", "", true, time.Since(start).Milliseconds(), "")
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": m.listEnabledTools(cfg, localize.FromRequest(c.Request)),
			},
		})

	case "tools/call":
		var params callToolParams
		if len(req.Params) == 0 || json.Unmarshal(req.Params, &params) != nil || strings.TrimSpace(params.Name) == "" {
			m.recordCallLog(credID, credName, c.ClientIP(), "tools/call", "", false, time.Since(start).Milliseconds(), "Invalid tool call params")
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.invalid_tool_parameters"))},
			})
			return
		}

		tool, exists := m.findTool(params.Name)
		if !exists {
			m.recordCallLog(credID, credName, c.ClientIP(), "tools/call", params.Name, false, time.Since(start).Milliseconds(), "Unknown tool")
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.unknown_tool", params.Name))},
			})
			return
		}

		if !tool.allowed(cfg) {
			m.recordCallLog(credID, credName, c.ClientIP(), "tools/call", params.Name, false, time.Since(start).Milliseconds(), "Permission denied")
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32003, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.tool_permission_denied", params.Name))},
			})
			return
		}

		execCtx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()

		text, execErr := tool.handler(context.WithValue(execCtx, fileRootsKey{}, cfg.FileRoots), params.Arguments)
		if execErr != nil {
			m.recordCallLog(credID, credName, c.ClientIP(), "tools/call", params.Name, false, time.Since(start).Milliseconds(), execErr.Error())
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: callToolResult{
					Content: []toolContent{{Type: "text", Text: execErr.Error()}},
					IsError: true,
				},
			})
			return
		}

		m.recordCallLog(credID, credName, c.ClientIP(), "tools/call", params.Name, true, time.Since(start).Milliseconds(), "")
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: callToolResult{
				Content: []toolContent{{Type: "text", Text: text}},
				IsError: false,
			},
		})

	default:
		c.JSON(http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.unknown_method", req.Method))},
		})
	}
}
