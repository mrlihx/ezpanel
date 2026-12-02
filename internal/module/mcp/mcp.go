package mcp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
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
	Enabled            bool   `json:"enabled"`
	Port               int    `json:"port,omitempty"`
	Token              string `json:"token"`
	AllowSystemRead    bool   `json:"allowSystemRead"`    // default true: CPU/mem/disk/load/uptime
	AllowWebsiteRead   bool   `json:"allowWebsiteRead"`   // default true: list websites & SSL status
	AllowDockerRead    bool   `json:"allowDockerRead"`    // default true: list containers
	AllowDockerManage  bool   `json:"allowDockerManage"`  // default false: start/stop/restart container
	AllowFileRead      bool   `json:"allowFileRead"`      // default false: list/read files (read-only, max 128KB)
	AllowWafRead       bool   `json:"allowWafRead"`       // default true: WAF overview & recent blocked events
	AllowServiceRead   bool   `json:"allowServiceRead"`   // default true: list systemd services & read journalctl logs
	AllowServiceManage bool   `json:"allowServiceManage"` // default false: restart non-protected systemd service
	AllowCronRead      bool   `json:"allowCronRead"`      // default true: list cron jobs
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
	AllowSystemRead    bool   `json:"allowSystemRead"`
	AllowWebsiteRead   bool   `json:"allowWebsiteRead"`
	AllowDockerRead    bool   `json:"allowDockerRead"`
	AllowDockerManage  bool   `json:"allowDockerManage"`
	AllowFileRead      bool   `json:"allowFileRead"`
	AllowWafRead       bool   `json:"allowWafRead"`
	AllowServiceRead   bool   `json:"allowServiceRead"`
	AllowServiceManage bool   `json:"allowServiceManage"`
	AllowCronRead      bool   `json:"allowCronRead"`
	Endpoint           string `json:"endpoint,omitempty"`
}

// WAFReader provides read-only WAF queries backed by the shared waf.Module DB pool.
type WAFReader interface {
	MCPReadOverview(ctx context.Context) (map[string]any, error)
	MCPListEvents(ctx context.Context, limit int, domain, clientIP string) ([]map[string]any, error)
}

// Module implements the panel MCP operations server.
type Module struct {
	db        *gorm.DB
	cfg       config.Config
	wafReader WAFReader
	mu        sync.Mutex
	listener  *server.Listener
	bound     listenerConfig
	listenErr string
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
	m.ensureTables()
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
	const encPrefix = "enc:"
	if strings.HasPrefix(cfg.Token, encPrefix) {
		if m.cfg.AESKey != "" {
			if plain, decErr := store.Decrypt(m.cfg.AESKey, strings.TrimPrefix(cfg.Token, encPrefix)); decErr == nil && plain != "" {
				cfg.Token = plain
			}
		}
	} else if strings.TrimSpace(cfg.Token) != "" && m.cfg.AESKey != "" {
		// Smoothly migrate legacy plaintext token to encrypted storage.
		_ = m.saveConfigLocked(cfg)
	}
	return cfg, nil
}

func (m *Module) saveConfigLocked(cfg Config) error {
	toStore := cfg
	if strings.TrimSpace(toStore.Token) != "" && !strings.HasPrefix(toStore.Token, "enc:") && m.cfg.AESKey != "" {
		if enc, err := store.Encrypt(m.cfg.AESKey, toStore.Token); err == nil {
			toStore.Token = "enc:" + enc
		}
	}
	raw, err := json.Marshal(toStore)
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
		response.Fail(c, response.Internal, "读取 MCP 配置失败")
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
		response.Fail(c, response.Internal, "读取 MCP 配置失败")
		return
	}

	next := Config{
		Enabled:            in.Enabled,
		Port:               existing.Port,
		Token:              strings.TrimSpace(in.Token),
		AllowSystemRead:    in.AllowSystemRead,
		AllowWebsiteRead:   in.AllowWebsiteRead,
		AllowDockerRead:    in.AllowDockerRead,
		AllowDockerManage:  in.AllowDockerManage,
		AllowFileRead:      in.AllowFileRead,
		AllowWafRead:       in.AllowWafRead,
		AllowServiceRead:   in.AllowServiceRead,
		AllowServiceManage: in.AllowServiceManage,
		AllowCronRead:      in.AllowCronRead,
	}
	if next.Token == "" {
		next.Token = existing.Token
	}
	if in.Port != nil {
		next.Port = *in.Port
	}

	if code, err := m.updateListenerLocked(existing, next, in.Port != nil); err != nil {
		response.Fail(c, code, err.Error())
		return
	}

	response.OK(c, ConfigResponse{
		Config:   next,
		Endpoint: endpointPath,
	})
}

func (m *Module) handleRotateToken(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cfg, err := m.loadConfigLocked()
	if err != nil {
		response.Fail(c, response.Internal, "读取 MCP 配置失败")
		return
	}
	token, err := generateToken()
	if err != nil {
		response.Fail(c, response.Internal, "生成 MCP 令牌失败")
		return
	}
	cfg.Token = token
	if err := m.saveConfigLocked(cfg); err != nil {
		response.Fail(c, response.Internal, "保存 MCP 令牌失败")
		return
	}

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
	return strings.TrimSpace(c.Query("token"))
}

func (m *Module) authenticate(c *gin.Context) (Config, bool) {
	cfg, err := m.loadConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32603, Message: "Internal server error"},
		})
		return cfg, false
	}
	if !cfg.Enabled {
		c.JSON(http.StatusForbidden, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32000, Message: "MCP service is disabled"},
		})
		return cfg, false
	}
	provided := extractBearerToken(c)
	if cfg.Token == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(cfg.Token)) != 1 {
		c.JSON(http.StatusUnauthorized, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32001, Message: "Unauthorized"},
		})
		return cfg, false
	}
	return cfg, true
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
				Error:   &rpcError{Code: -32600, Message: "Request body too large"},
			})
			return
		}
		c.JSON(http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "Failed to read request body"},
		})
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		c.JSON(http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "Parse error"},
		})
		return
	}

	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		c.JSON(http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32600, Message: "Invalid Request"},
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
				"tools": m.listEnabledTools(cfg),
			},
		})

	case "tools/call":
		var params callToolParams
		if len(req.Params) == 0 || json.Unmarshal(req.Params, &params) != nil || strings.TrimSpace(params.Name) == "" {
			m.recordCallLog(credID, credName, c.ClientIP(), "tools/call", "", false, time.Since(start).Milliseconds(), "Invalid tool call params")
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "Invalid tool call params"},
			})
			return
		}

		tool, exists := m.findTool(params.Name)
		if !exists {
			m.recordCallLog(credID, credName, c.ClientIP(), "tools/call", params.Name, false, time.Since(start).Milliseconds(), "Unknown tool")
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: fmt.Sprintf("Unknown tool: %s", params.Name)},
			})
			return
		}

		if !tool.allowed(cfg) {
			m.recordCallLog(credID, credName, c.ClientIP(), "tools/call", params.Name, false, time.Since(start).Milliseconds(), "Permission denied")
			c.JSON(http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32003, Message: fmt.Sprintf("Permission denied for tool: %s", params.Name)},
			})
			return
		}

		execCtx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()

		text, execErr := tool.handler(execCtx, params.Arguments)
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
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("Method not found: %s", req.Method)},
		})
	}
}
