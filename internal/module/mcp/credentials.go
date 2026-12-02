package mcp

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const maxMCPLogRows = 1000

// ToolPermissions defines fine-grained tool authorizations for a single MCP credential.
type ToolPermissions struct {
	AllowSystemRead    bool `json:"allowSystemRead"`
	AllowWebsiteRead   bool `json:"allowWebsiteRead"`
	AllowDockerRead    bool `json:"allowDockerRead"`
	AllowDockerManage  bool `json:"allowDockerManage"`
	AllowFileRead      bool `json:"allowFileRead"`
	AllowWafRead       bool `json:"allowWafRead"`
	AllowServiceRead   bool `json:"allowServiceRead"`
	AllowServiceManage bool `json:"allowServiceManage"`
	AllowCronRead      bool `json:"allowCronRead"`
}

func defaultToolPermissions() ToolPermissions {
	return ToolPermissions{
		AllowSystemRead:  true,
		AllowWebsiteRead: true,
		AllowDockerRead:  true,
		AllowWafRead:     true,
		AllowServiceRead: true,
		AllowCronRead:    true,
	}
}

func (p ToolPermissions) toConfig(enabled bool, token string) Config {
	return Config{
		Enabled:            enabled,
		Token:              token,
		AllowSystemRead:    p.AllowSystemRead,
		AllowWebsiteRead:   p.AllowWebsiteRead,
		AllowDockerRead:    p.AllowDockerRead,
		AllowDockerManage:  p.AllowDockerManage,
		AllowFileRead:      p.AllowFileRead,
		AllowWafRead:       p.AllowWafRead,
		AllowServiceRead:   p.AllowServiceRead,
		AllowServiceManage: p.AllowServiceManage,
		AllowCronRead:      p.AllowCronRead,
	}
}

// MCPCredential stores an individual MCP API credential with its own permissions and expiry.
type MCPCredential struct {
	ID          string          `json:"id" gorm:"primaryKey;size:64"`
	Name        string          `json:"name" gorm:"size:128;not null"`
	TokenPrefix string          `json:"tokenPrefix" gorm:"size:32;not null"`
	TokenEnc    string          `json:"-" gorm:"type:text;not null"`
	TokenHash   string          `json:"-" gorm:"size:64;uniqueIndex;not null"`
	Enabled     bool            `json:"enabled" gorm:"default:true"`
	Permissions ToolPermissions `json:"permissions" gorm:"serializer:json"`
	ExpiresAt   *time.Time      `json:"expiresAt"`
	LastUsedAt  *time.Time      `json:"lastUsedAt"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

func (MCPCredential) TableName() string { return "mcp_credentials" }

// MCPLog stores recent MCP RPC call records.
type MCPLog struct {
	ID             uint      `json:"id" gorm:"primaryKey;autoIncrement"`
	CredentialID   string    `json:"credentialId" gorm:"size:64;index"`
	CredentialName string    `json:"credentialName" gorm:"size:128"`
	ClientIP       string    `json:"clientIp" gorm:"size:64"`
	Method         string    `json:"method" gorm:"size:64"`
	ToolName       string    `json:"toolName" gorm:"size:128"`
	Success        bool      `json:"success"`
	DurationMs     int64     `json:"durationMs"`
	ErrorMsg       string    `json:"errorMsg" gorm:"type:text"`
	CreatedAt      time.Time `json:"createdAt" gorm:"index"`
}

func (MCPLog) TableName() string { return "mcp_logs" }

type credentialView struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	TokenPrefix string          `json:"tokenPrefix"`
	Enabled     bool            `json:"enabled"`
	Permissions ToolPermissions `json:"permissions"`
	ExpiresAt   *time.Time      `json:"expiresAt"`
	Expired     bool            `json:"expired"`
	LastUsedAt  *time.Time      `json:"lastUsedAt"`
	CreatedAt   time.Time       `json:"createdAt"`
	Token       string          `json:"token,omitempty"`
}

func toCredentialView(c MCPCredential, plainToken string) credentialView {
	now := time.Now()
	expired := c.ExpiresAt != nil && !c.ExpiresAt.After(now)
	return credentialView{
		ID:          c.ID,
		Name:        c.Name,
		TokenPrefix: c.TokenPrefix,
		Enabled:     c.Enabled,
		Permissions: c.Permissions,
		ExpiresAt:   c.ExpiresAt,
		Expired:     expired,
		LastUsedAt:  c.LastUsedAt,
		CreatedAt:   c.CreatedAt,
		Token:       plainToken,
	}
}

func hashMCPToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (m *Module) encryptToken(plain string) string {
	if plain == "" || m.cfg.AESKey == "" {
		return plain
	}
	if enc, err := store.Encrypt(m.cfg.AESKey, plain); err == nil {
		return "enc:" + enc
	}
	return plain
}

func (m *Module) decryptToken(stored string) string {
	const prefix = "enc:"
	if strings.HasPrefix(stored, prefix) && m.cfg.AESKey != "" {
		if plain, err := store.Decrypt(m.cfg.AESKey, strings.TrimPrefix(stored, prefix)); err == nil && plain != "" {
			return plain
		}
	}
	return stored
}

func (m *Module) ensureTables() {
	if m.db == nil {
		return
	}
	_ = m.db.AutoMigrate(&MCPCredential{}, &MCPLog{})
	m.migrateLegacyTokenIfNeeded()
}

func (m *Module) migrateLegacyTokenIfNeeded() {
	var count int64
	if err := m.db.Model(&MCPCredential{}).Count(&count).Error; err != nil || count > 0 {
		return
	}
	var row store.Setting
	if err := m.db.Where("key = ?", settingKey).First(&row).Error; err != nil || strings.TrimSpace(row.Value) == "" {
		return
	}
	var legacy Config
	if err := json.Unmarshal([]byte(row.Value), &legacy); err != nil {
		return
	}
	plain := m.decryptToken(strings.TrimSpace(legacy.Token))
	if plain == "" {
		return
	}
	prefix := plain
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	cred := MCPCredential{
		ID:          store.ID(),
		Name:        "默认凭据",
		TokenPrefix: prefix,
		TokenEnc:    m.encryptToken(plain),
		TokenHash:   hashMCPToken(plain),
		Enabled:     true,
		Permissions: ToolPermissions{
			AllowSystemRead:    legacy.AllowSystemRead,
			AllowWebsiteRead:   legacy.AllowWebsiteRead,
			AllowDockerRead:    legacy.AllowDockerRead,
			AllowDockerManage:  legacy.AllowDockerManage,
			AllowFileRead:      legacy.AllowFileRead,
			AllowWafRead:       legacy.AllowWafRead,
			AllowServiceRead:   legacy.AllowServiceRead,
			AllowServiceManage: legacy.AllowServiceManage,
			AllowCronRead:      legacy.AllowCronRead,
		},
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	_ = m.db.Create(&cred).Error
}

func requireAdmin(c *gin.Context) bool {
	u := auth.Current(c).User
	if u.ID != 0 && u.Role != "" && u.Role != "admin" {
		response.Fail(c, response.Forbidden, "仅管理员可管理 MCP 服务")
		return false
	}
	return true
}

func (m *Module) recordCallLog(credID, credName, clientIP, method, toolName string, success bool, durationMs int64, errMsg string) {
	if m.db == nil {
		return
	}
	entry := MCPLog{
		CredentialID:   credID,
		CredentialName: credName,
		ClientIP:       clientIP,
		Method:         method,
		ToolName:       toolName,
		Success:        success,
		DurationMs:     durationMs,
		ErrorMsg:       strings.TrimSpace(errMsg),
		CreatedAt:      time.Now().UTC(),
	}
	go func() {
		if err := m.db.Create(&entry).Error; err != nil {
			return
		}
		var total int64
		if err := m.db.Model(&MCPLog{}).Count(&total).Error; err == nil && total > maxMCPLogRows+100 {
			var cutoff MCPLog
			if err := m.db.Order("id DESC").Offset(maxMCPLogRows).Limit(1).First(&cutoff).Error; err == nil && cutoff.ID > 0 {
				_ = m.db.Where("id <= ?", cutoff.ID).Delete(&MCPLog{}).Error
			}
		}
	}()
}

// authenticateCredential verifies the MCP service is enabled and validates the Bearer token
// against either mcp_credentials or the legacy mcp.config token.
func (m *Module) authenticateCredential(c *gin.Context) (Config, *MCPCredential, bool) {
	cfg, err := m.loadConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32603, Message: "Internal server error"},
		})
		return cfg, nil, false
	}
	if !cfg.Enabled {
		c.JSON(http.StatusForbidden, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32000, Message: "MCP service is disabled"},
		})
		return cfg, nil, false
	}

	provided := extractBearerToken(c)
	if provided == "" {
		m.recordCallLog("", "未知", c.ClientIP(), "auth", "", false, 0, "缺少访问令牌")
		c.JSON(http.StatusUnauthorized, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32001, Message: "Unauthorized"},
		})
		return cfg, nil, false
	}

	// 1. Check multi-credentials table first.
	var cred MCPCredential
	if err := m.db.Where("token_hash = ?", hashMCPToken(provided)).First(&cred).Error; err == nil {
		storedPlain := m.decryptToken(cred.TokenEnc)
		if subtle.ConstantTimeCompare([]byte(provided), []byte(storedPlain)) != 1 {
			m.recordCallLog(cred.ID, cred.Name, c.ClientIP(), "auth", "", false, 0, "密钥校验失败")
			c.JSON(http.StatusUnauthorized, rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32001, Message: "Unauthorized"},
			})
			return cfg, nil, false
		}
		if !cred.Enabled {
			m.recordCallLog(cred.ID, cred.Name, c.ClientIP(), "auth", "", false, 0, "凭据已停用")
			c.JSON(http.StatusForbidden, rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32001, Message: "MCP credential is disabled"},
			})
			return cfg, nil, false
		}
		if cred.ExpiresAt != nil && !cred.ExpiresAt.After(time.Now()) {
			m.recordCallLog(cred.ID, cred.Name, c.ClientIP(), "auth", "", false, 0, "凭据已过期")
			c.JSON(http.StatusUnauthorized, rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32001, Message: "MCP credential has expired"},
			})
			return cfg, nil, false
		}
		now := time.Now().UTC()
		go func(id string, ts time.Time) {
			_ = m.db.Model(&MCPCredential{}).Where("id = ?", id).Update("last_used_at", ts).Error
		}(cred.ID, now)
		return cred.Permissions.toConfig(true, storedPlain), &cred, true
	}

	// 2. Fallback to legacy single token if present (e.g. rotated/updated via /api/mcp/config).
	if cfg.Token != "" && subtle.ConstantTimeCompare([]byte(provided), []byte(cfg.Token)) == 1 {
		return cfg, &MCPCredential{ID: "legacy", Name: "默认凭据"}, true
	}

	m.recordCallLog("", "未知", c.ClientIP(), "auth", "", false, 0, "无效的访问令牌")
	c.JSON(http.StatusUnauthorized, rpcResponse{
		JSONRPC: "2.0",
		Error:   &rpcError{Code: -32001, Message: "Unauthorized"},
	})
	return cfg, nil, false
}

// Admin API handlers

func (m *Module) handleGetStatus(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	m.mu.Lock()
	cfg, err := m.loadConfigLocked()
	bound, listenErr := m.bound, m.listenErr
	m.mu.Unlock()
	if err != nil {
		response.Fail(c, response.Internal, "读取 MCP 状态失败")
		return
	}
	var totalCreds, activeCreds, calls24h int64
	_ = m.db.Model(&MCPCredential{}).Count(&totalCreds).Error
	now := time.Now()
	_ = m.db.Model(&MCPCredential{}).
		Where("enabled = ? AND (expires_at IS NULL OR expires_at > ?)", true, now).
		Count(&activeCreds).Error
	_ = m.db.Model(&MCPLog{}).
		Where("created_at >= ?", now.Add(-24*time.Hour).UTC()).
		Count(&calls24h).Error

	cur := m.cfg.Current()
	scheme := "http"
	if cur.TLSCert != "" {
		scheme = "https"
	}
	response.OK(c, gin.H{
		"enabled":               bound.port != 0,
		"port":                  cfg.listenPort(cur.Port),
		"scheme":                scheme,
		"listenError":           listenErr,
		"endpoint":              endpointPath,
		"credentialCount":       totalCreds,
		"activeCredentialCount": activeCreds,
		"recentCalls24h":        calls24h,
	})
}

func (m *Module) handleSetService(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
		Port    *int  `json:"port"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Enabled == nil && in.Port == nil {
		response.Fail(c, response.Invalid, "请指定 MCP 启停状态或端口")
		return
	}
	m.mu.Lock()
	cfg, err := m.loadConfigLocked()
	if err != nil {
		m.mu.Unlock()
		response.Fail(c, response.Internal, "读取 MCP 配置失败")
		return
	}
	next := cfg
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.Port != nil {
		next.Port = *in.Port
	}
	code, err := m.updateListenerLocked(cfg, next, in.Port != nil)
	m.mu.Unlock()
	if err != nil {
		response.Fail(c, code, err.Error())
		return
	}
	if in.Port != nil {
		c.Set("panel.auditAction", "mcp-port")
		c.Set("panel.auditDetail", "修改 MCP 监听端口为 "+strconv.Itoa(next.Port))
	} else if next.Enabled {
		c.Set("panel.auditAction", "mcp-start")
		c.Set("panel.auditDetail", "启动 MCP 运维服务")
	} else {
		c.Set("panel.auditAction", "mcp-stop")
		c.Set("panel.auditDetail", "停止 MCP 运维服务")
	}
	response.OK(c, gin.H{"enabled": next.Enabled, "port": next.listenPort(m.cfg.Current().Port)})
}

func (m *Module) handleListCredentials(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var rows []MCPCredential
	if err := m.db.Order("created_at DESC").Find(&rows).Error; err != nil {
		response.Fail(c, response.Internal, "读取 MCP 凭据失败")
		return
	}
	out := make([]credentialView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toCredentialView(row, ""))
	}
	response.OK(c, gin.H{"list": out})
}

type credentialInput struct {
	Name          string           `json:"name"`
	ExpireDays    int              `json:"expireDays"` // 0 = permanent
	Permissions   *ToolPermissions `json:"permissions"`
	Enabled       *bool            `json:"enabled"`
	KeepExpiresAt bool             `json:"keepExpiresAt"`
}

func (m *Module) handleCreateCredential(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var in credentialInput
	if !response.Bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		response.Fail(c, response.Invalid, "凭据名称须为 1 至 64 个有效字符")
		return
	}
	if in.ExpireDays < 0 || in.ExpireDays > 3650 {
		response.Fail(c, response.Invalid, "有效期天数须在 0 至 3650 之间（0 表示永久）")
		return
	}
	plain, err := generateToken()
	if err != nil {
		response.Fail(c, response.Internal, "生成 MCP 密钥失败")
		return
	}
	perms := defaultToolPermissions()
	if in.Permissions != nil {
		perms = *in.Permissions
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	now := time.Now().UTC()
	var expiresAt *time.Time
	if in.ExpireDays > 0 {
		t := now.Add(time.Duration(in.ExpireDays) * 24 * time.Hour)
		expiresAt = &t
	}
	prefix := plain
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	cred := MCPCredential{
		ID:          store.ID(),
		Name:        name,
		TokenPrefix: prefix,
		TokenEnc:    m.encryptToken(plain),
		TokenHash:   hashMCPToken(plain),
		Enabled:     enabled,
		Permissions: perms,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := m.db.Create(&cred).Error; err != nil {
		response.Fail(c, response.Internal, "保存 MCP 凭据失败")
		return
	}
	c.Set("panel.auditAction", "mcp-credential-create")
	c.Set("panel.auditDetail", "创建 MCP 凭据["+name+"]")
	response.OK(c, toCredentialView(cred, plain))
}

func (m *Module) handleUpdateCredential(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var cred MCPCredential
	if err := m.db.Where("id = ?", id).First(&cred).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "MCP 凭据不存在")
			return
		}
		response.Fail(c, response.Internal, "读取 MCP 凭据失败")
		return
	}
	var in credentialInput
	if !response.Bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		response.Fail(c, response.Invalid, "凭据名称须为 1 至 64 个有效字符")
		return
	}
	if in.ExpireDays < 0 || in.ExpireDays > 3650 {
		response.Fail(c, response.Invalid, "有效期天数须在 0 至 3650 之间（0 表示永久）")
		return
	}
	cred.Name = name
	if in.Permissions != nil {
		cred.Permissions = *in.Permissions
	}
	if in.Enabled != nil {
		cred.Enabled = *in.Enabled
	}
	if !in.KeepExpiresAt {
		if in.ExpireDays == 0 {
			cred.ExpiresAt = nil
		} else {
			t := time.Now().UTC().Add(time.Duration(in.ExpireDays) * 24 * time.Hour)
			cred.ExpiresAt = &t
		}
	}
	cred.UpdatedAt = time.Now().UTC()
	if err := m.db.Save(&cred).Error; err != nil {
		response.Fail(c, response.Internal, "更新 MCP 凭据失败")
		return
	}
	c.Set("panel.auditAction", "mcp-credential-update")
	c.Set("panel.auditDetail", "更新 MCP 凭据["+cred.Name+"]")
	response.OK(c, toCredentialView(cred, ""))
}

func (m *Module) handleToggleCredentialStatus(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var cred MCPCredential
	if err := m.db.Where("id = ?", id).First(&cred).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "MCP 凭据不存在")
			return
		}
		response.Fail(c, response.Internal, "读取 MCP 凭据失败")
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	cred.Enabled = in.Enabled
	cred.UpdatedAt = time.Now().UTC()
	if err := m.db.Model(&MCPCredential{}).Where("id = ?", cred.ID).Updates(map[string]any{
		"enabled":    cred.Enabled,
		"updated_at": cred.UpdatedAt,
	}).Error; err != nil {
		response.Fail(c, response.Internal, "更新凭据状态失败")
		return
	}
	stateText := "停用"
	if cred.Enabled {
		stateText = "启用"
	}
	c.Set("panel.auditAction", "mcp-credential-status")
	c.Set("panel.auditDetail", stateText+" MCP 凭据["+cred.Name+"]")
	response.OK(c, toCredentialView(cred, ""))
}

func (m *Module) handleDeleteCredential(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var cred MCPCredential
	if err := m.db.Where("id = ?", id).First(&cred).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "MCP 凭据不存在")
			return
		}
		response.Fail(c, response.Internal, "读取 MCP 凭据失败")
		return
	}
	if err := m.db.Delete(&MCPCredential{}, "id = ?", id).Error; err != nil {
		response.Fail(c, response.Internal, "删除 MCP 凭据失败")
		return
	}
	c.Set("panel.auditAction", "mcp-credential-delete")
	c.Set("panel.auditDetail", "删除 MCP 凭据["+cred.Name+"]")
	response.OK(c, nil)
}

func (m *Module) handleGetCredentialSecret(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var cred MCPCredential
	if err := m.db.Where("id = ?", id).First(&cred).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "MCP 凭据不存在")
			return
		}
		response.Fail(c, response.Internal, "读取 MCP 凭据失败")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{
		"id":    cred.ID,
		"name":  cred.Name,
		"token": m.decryptToken(cred.TokenEnc),
	})
}

func (m *Module) handleListLogs(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	limit := 100
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 500 {
			limit = v
		}
	}
	query := m.db.WithContext(c.Request.Context()).Order("id DESC").Limit(limit)
	if id := strings.TrimSpace(c.Query("credentialId")); id != "" {
		query = query.Where("credential_id = ?", id)
	}
	var rows []MCPLog
	if err := query.Find(&rows).Error; err != nil {
		response.Fail(c, response.Internal, "读取 MCP 日志失败")
		return
	}
	response.OK(c, gin.H{"list": rows})
}

func (m *Module) handleClearLogs(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	if err := m.db.Exec("DELETE FROM mcp_logs").Error; err != nil {
		response.Fail(c, response.Internal, "清空 MCP 日志失败")
		return
	}
	c.Set("panel.auditAction", "mcp-logs-clear")
	c.Set("panel.auditDetail", "清空 MCP 调用日志")
	response.OK(c, nil)
}
