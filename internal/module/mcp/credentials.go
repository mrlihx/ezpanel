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

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const maxMCPLogRows = 1000

// ToolPermissions defines fine-grained tool authorizations for a single MCP credential.
type ToolPermissions struct {
	AllowSystemRead    bool     `json:"allowSystemRead"`
	AllowWebsiteRead   bool     `json:"allowWebsiteRead"`
	AllowDockerRead    bool     `json:"allowDockerRead"`
	AllowDockerManage  bool     `json:"allowDockerManage"`
	AllowFileRead      bool     `json:"allowFileRead"`
	FileRoots          []string `json:"fileRoots,omitempty"`
	AllowWafRead       bool     `json:"allowWafRead"`
	AllowServiceRead   bool     `json:"allowServiceRead"`
	AllowServiceManage bool     `json:"allowServiceManage"`
	AllowCronRead      bool     `json:"allowCronRead"`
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
		FileRoots:          p.FileRoots,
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

func (m *Module) encryptToken(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if m.cfg.AESKey == "" {
		return "", errors.New("missing AES key for MCP token encryption")
	}
	enc, err := store.Encrypt(m.cfg.AESKey, plain)
	if err != nil {
		return "", err
	}
	return "enc:" + enc, nil
}

func (m *Module) decryptToken(stored string) (string, error) {
	const prefix = "enc:"
	if strings.HasPrefix(stored, prefix) {
		if m.cfg.AESKey == "" {
			return "", errors.New("missing AES key for encrypted MCP token")
		}
		plain, err := store.Decrypt(m.cfg.AESKey, strings.TrimPrefix(stored, prefix))
		if err != nil || plain == "" {
			if err == nil {
				err = errors.New("empty decrypted MCP token")
			}
			return "", err
		}
		return plain, nil
	}
	return stored, nil
}

func (m *Module) ensureTables() error {
	if m.db == nil {
		return nil
	}
	if err := m.db.AutoMigrate(&MCPCredential{}); err != nil {
		return err
	}
	m.migrateLegacyMCPLogsTable()
	return m.db.Transaction(m.clearLegacyToken)
}

func (m *Module) clearLegacyToken(tx *gorm.DB) error {
	var row store.Setting
	err := tx.Take(&row, "key = ?", settingKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg Config
	if err := json.Unmarshal([]byte(row.Value), &cfg); err != nil || cfg.Token == "" {
		return nil
	}
	// 仅轮换仍存在的凭据。旧配置里的孤立令牌可能已被撤销，不能用它重建凭据。
	legacyPlain, err := m.decryptToken(strings.TrimSpace(cfg.Token))
	if err != nil {
		return err
	}
	var cred MCPCredential
	err = tx.Take(&cred, "token_hash = ?", hashMCPToken(legacyPlain)).Error
	if err == nil {
		token, err := generateToken()
		if err != nil {
			return err
		}
		encToken, err := m.encryptToken(token)
		if err != nil {
			return err
		}
		if err := tx.Model(&cred).Updates(map[string]any{
			"token_hash": hashMCPToken(token), "token_enc": encToken, "token_prefix": token[:12],
		}).Error; err != nil {
			return err
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	cfg.Token = ""
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return tx.Model(&row).Update("value", string(raw)).Error
}

func (m *Module) recordCallLog(credID, credName, clientIP, method, toolName string, success bool, durationMs int64, errMsg string) {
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
	m.appendMCPLog(entry)
}

const (
	mcpAuthFailLimit  = 15
	mcpAuthFailWindow = 5 * time.Minute
	mcpAuthLogWindow  = time.Minute
)

func (m *Module) isAuthRateLimited(ip string) bool {
	m.authFailMu.Lock()
	defer m.authFailMu.Unlock()
	if m.authFails == nil {
		return false
	}
	st, ok := m.authFails[ip]
	if !ok {
		return false
	}
	if time.Since(st.windowStart) > mcpAuthFailWindow {
		delete(m.authFails, ip)
		return false
	}
	return st.count >= mcpAuthFailLimit
}

func (m *Module) recordAuthFailure(credID, credName, clientIP, errMsg string) {
	now := time.Now()
	shouldLog := false
	m.authFailMu.Lock()
	if m.authFails == nil {
		m.authFails = make(map[string]mcpAuthFailState)
	}
	if len(m.authFails) > 1024 {
		for k, v := range m.authFails {
			if now.Sub(v.windowStart) > mcpAuthFailWindow {
				delete(m.authFails, k)
			}
		}
	}
	st := m.authFails[clientIP]
	if st.windowStart.IsZero() || now.Sub(st.windowStart) > mcpAuthFailWindow {
		st = mcpAuthFailState{count: 1, windowStart: now}
	} else {
		st.count++
	}
	if st.lastLogged.IsZero() || now.Sub(st.lastLogged) >= mcpAuthLogWindow {
		st.lastLogged = now
		shouldLog = true
	}
	m.authFails[clientIP] = st
	m.authFailMu.Unlock()
	if shouldLog {
		m.recordCallLog(credID, credName, clientIP, "auth", "", false, 0, errMsg)
	}
}

func (m *Module) clearAuthFailure(ip string) {
	m.authFailMu.Lock()
	if m.authFails != nil {
		delete(m.authFails, ip)
	}
	m.authFailMu.Unlock()
}

// authenticateCredential verifies the MCP service is enabled and validates the Bearer token
// against the active credential records.
func (m *Module) authenticateCredential(c *gin.Context) (Config, *MCPCredential, bool) {
	cfg, err := m.loadConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32603, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.internal_error"))},
		})
		return cfg, nil, false
	}
	if !cfg.Enabled {
		c.JSON(http.StatusForbidden, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32000, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.disabled"))},
		})
		return cfg, nil, false
	}

	clientIP := c.ClientIP()
	if m.isAuthRateLimited(clientIP) {
		c.JSON(http.StatusTooManyRequests, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32001, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.unauthorized"))},
		})
		return cfg, nil, false
	}

	provided := extractBearerToken(c)
	if provided == "" {
		m.recordAuthFailure("", "", clientIP, localize.Encode(localize.New("mcp.auth.missing_token")))
		c.JSON(http.StatusUnauthorized, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32001, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.unauthorized"))},
		})
		return cfg, nil, false
	}

	var cred MCPCredential
	if err := m.db.Where("token_hash = ?", hashMCPToken(provided)).First(&cred).Error; err == nil {
		storedPlain, decErr := m.decryptToken(cred.TokenEnc)
		if decErr != nil || subtle.ConstantTimeCompare([]byte(provided), []byte(storedPlain)) != 1 {
			m.recordAuthFailure(cred.ID, cred.Name, clientIP, localize.Encode(localize.New("mcp.auth.invalid_key")))
			c.JSON(http.StatusUnauthorized, rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32001, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.unauthorized"))},
			})
			return cfg, nil, false
		}
		m.clearAuthFailure(clientIP)
		if !cred.Enabled {
			m.recordCallLog(cred.ID, cred.Name, c.ClientIP(), "auth", "", false, 0, localize.Encode(localize.New("mcp.auth.disabled")))
			c.JSON(http.StatusForbidden, rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32001, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.credential_disabled"))},
			})
			return cfg, nil, false
		}
		if cred.ExpiresAt != nil && !cred.ExpiresAt.After(time.Now()) {
			m.recordCallLog(cred.ID, cred.Name, c.ClientIP(), "auth", "", false, 0, localize.Encode(localize.New("mcp.auth.expired")))
			c.JSON(http.StatusUnauthorized, rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32001, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.credential_expired"))},
			})
			return cfg, nil, false
		}
		now := time.Now().UTC()
		if cred.LastUsedAt == nil || now.Sub(*cred.LastUsedAt) >= time.Minute {
			_ = m.db.Model(&MCPCredential{}).
				Where("id = ? AND (last_used_at IS NULL OR last_used_at <= ?)", cred.ID, now.Add(-time.Minute)).
				Update("last_used_at", now).Error
		}
		effective := cred.Permissions.toConfig(true, storedPlain)
		for _, limit := range []struct {
			name    string
			allowed *bool
		}{
			{"allowSystemRead", &effective.AllowSystemRead},
			{"allowWebsiteRead", &effective.AllowWebsiteRead},
			{"allowDockerRead", &effective.AllowDockerRead},
			{"allowDockerManage", &effective.AllowDockerManage},
			{"allowFileRead", &effective.AllowFileRead},
			{"allowWafRead", &effective.AllowWafRead},
			{"allowServiceRead", &effective.AllowServiceRead},
			{"allowServiceManage", &effective.AllowServiceManage},
			{"allowCronRead", &effective.AllowCronRead},
		} {
			if allowed, set := cfg.ToolLimits[limit.name]; set && !allowed {
				*limit.allowed = false
			}
		}
		return effective, &cred, true
	}

	m.recordAuthFailure("", "", clientIP, localize.Encode(localize.New("mcp.auth.invalid_token")))
	c.JSON(http.StatusUnauthorized, rpcResponse{
		JSONRPC: "2.0",
		Error:   &rpcError{Code: -32001, Message: localize.FromRequest(c.Request).Render(localize.New("mcp.rpc.unauthorized"))},
	})
	return cfg, nil, false
}

// Admin API handlers

func (m *Module) handleGetStatus(c *gin.Context) {
	m.mu.Lock()
	cfg, err := m.loadConfigLocked()
	bound, listenErr := m.bound, m.listenErr
	m.mu.Unlock()
	if err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_read_mcp_status")
		return
	}
	var totalCreds, activeCreds, calls24h int64
	_ = m.db.Model(&MCPCredential{}).Count(&totalCreds).Error
	now := time.Now()
	_ = m.db.Model(&MCPCredential{}).
		Where("enabled = ? AND (expires_at IS NULL OR expires_at > ?)", true, now).
		Count(&activeCreds).Error
	calls24h = m.countMCPLogsSince(now.Add(-24 * time.Hour).UTC())

	cur := m.cfg.Current()
	scheme := "http"
	if cur.TLSCert != "" {
		scheme = "https"
	}
	response.OK(c, gin.H{
		"enabled":               bound.port != 0,
		"port":                  cfg.listenPort(cur.Port),
		"scheme":                scheme,
		"listenError":           localize.FromRequest(c.Request).Record(listenErr),
		"endpoint":              endpointPath,
		"credentialCount":       totalCreds,
		"activeCredentialCount": activeCreds,
		"recentCalls24h":        calls24h,
	})
}

func (m *Module) handleSetService(c *gin.Context) {
	var in struct {
		Enabled *bool `json:"enabled"`
		Port    *int  `json:"port"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Enabled == nil && in.Port == nil {
		response.FailEvent(c, response.Invalid, "api.please_specify_mcp_startup_state_or_port")
		return
	}
	m.mu.Lock()
	cfg, err := m.loadConfigLocked()
	if err != nil {
		m.mu.Unlock()
		response.FailEvent(c, response.Internal, "api.reading_mcp_configuration_failed")
		return
	}
	next := cfg
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.Port != nil {
		next.Port = *in.Port
	}
	code, err := m.updateListenerLocked(c.Request.Context(), cfg, next, in.Port != nil)
	m.mu.Unlock()
	if err != nil {
		response.FailError(c, code, err)
		return
	}
	if in.Port != nil {
		c.Set("panel.auditAction", "mcp-port")
		c.Set("panel.auditEvent", localize.New("audit.mcp.port", next.Port))
	} else if next.Enabled {
		c.Set("panel.auditAction", "mcp-start")
		c.Set("panel.auditEvent", localize.New("audit.mcp.started"))
	} else {
		c.Set("panel.auditAction", "mcp-stop")
		c.Set("panel.auditEvent", localize.New("audit.mcp.stopped"))
	}
	response.OK(c, gin.H{"enabled": next.Enabled, "port": next.listenPort(m.cfg.Current().Port)})
}

func (m *Module) handleListCredentials(c *gin.Context) {
	var rows []MCPCredential
	if err := m.db.Order("created_at DESC").Find(&rows).Error; err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_read_mcp_credential")
		return
	}
	out := make([]credentialView, 0, len(rows))
	for _, row := range rows {
		if row.ID == "legacy-managed" && row.Name == "兼容凭据" {
			row.Name = localize.FromRequest(c.Request).Render(localize.New("mcp.credential.legacy"))
		}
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
	var in credentialInput
	if !response.Bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		response.FailEvent(c, response.Invalid, "api.the_credential_name_must_be_between_1")
		return
	}
	if in.ExpireDays < 0 || in.ExpireDays > 3650 {
		response.FailEvent(c, response.Invalid, "api.the_number_of_days_valid_must_be")
		return
	}
	plain, err := generateToken()
	if err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_generate_mcp_key")
		return
	}
	perms := defaultToolPermissions()
	if in.Permissions != nil {
		perms = *in.Permissions
		if err := m.validateFileRoots(&perms); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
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
	encToken, err := m.encryptToken(plain)
	if err != nil {
		response.FailEvent(c, response.Internal, "api.saving_mcp_credential_failed")
		return
	}
	cred := MCPCredential{
		ID:          store.ID(),
		Name:        name,
		TokenPrefix: prefix,
		TokenEnc:    encToken,
		TokenHash:   hashMCPToken(plain),
		Enabled:     enabled,
		Permissions: perms,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := m.db.Create(&cred).Error; err != nil {
		response.FailEvent(c, response.Internal, "api.saving_mcp_credential_failed")
		return
	}
	c.Set("panel.auditAction", "mcp-credential-create")
	c.Set("panel.auditEvent", localize.New("audit.mcp.created_credential", name))
	response.OK(c, toCredentialView(cred, plain))
}

func (m *Module) handleUpdateCredential(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var cred MCPCredential
	if err := m.db.Where("id = ?", id).First(&cred).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.mcp_evidence_does_not_exist")
			return
		}
		response.FailEvent(c, response.Internal, "api.failed_to_read_mcp_credential")
		return
	}
	var in credentialInput
	if !response.Bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		response.FailEvent(c, response.Invalid, "api.the_credential_name_must_be_between_1")
		return
	}
	if in.ExpireDays < 0 || in.ExpireDays > 3650 {
		response.FailEvent(c, response.Invalid, "api.the_number_of_days_valid_must_be")
		return
	}
	cred.Name = name
	if in.Permissions != nil {
		if err := m.validateFileRoots(in.Permissions); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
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
		response.FailEvent(c, response.Internal, "api.update_mcp_credential_failed")
		return
	}
	c.Set("panel.auditAction", "mcp-credential-update")
	c.Set("panel.auditEvent", localize.New("audit.mcp.updated_credential", cred.Name))
	response.OK(c, toCredentialView(cred, ""))
}

func (m *Module) handleToggleCredentialStatus(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var cred MCPCredential
	if err := m.db.Where("id = ?", id).First(&cred).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.mcp_evidence_does_not_exist")
			return
		}
		response.FailEvent(c, response.Internal, "api.failed_to_read_mcp_credential")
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
		response.FailEvent(c, response.Internal, "api.failed_to_update_credential_status")
		return
	}
	statusCode := "audit.mcp.disabled_credential"
	if cred.Enabled {
		statusCode = "audit.mcp.enabled_credential"
	}
	c.Set("panel.auditAction", "mcp-credential-status")
	c.Set("panel.auditEvent", localize.New(statusCode, cred.Name))
	response.OK(c, toCredentialView(cred, ""))
}

func (m *Module) handleDeleteCredential(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var cred MCPCredential
	if err := m.db.Where("id = ?", id).First(&cred).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.mcp_evidence_does_not_exist")
			return
		}
		response.FailEvent(c, response.Internal, "api.failed_to_read_mcp_credential")
		return
	}
	if err := m.db.Delete(&MCPCredential{}, "id = ?", id).Error; err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_remove_mcp_credential")
		return
	}
	c.Set("panel.auditAction", "mcp-credential-delete")
	c.Set("panel.auditEvent", localize.New("audit.mcp.deleted_credential", cred.Name))
	response.OK(c, nil)
}

func (m *Module) handleGetCredentialSecret(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var cred MCPCredential
	if err := m.db.Where("id = ?", id).First(&cred).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.mcp_evidence_does_not_exist")
			return
		}
		response.FailEvent(c, response.Internal, "api.failed_to_read_mcp_credential")
		return
	}
	plainToken, err := m.decryptToken(cred.TokenEnc)
	if err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_read_mcp_credential")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{
		"id":    cred.ID,
		"name":  cred.Name,
		"token": plainToken,
	})
}

func (m *Module) handleListLogs(c *gin.Context) {
	credID := strings.TrimSpace(c.Query("credentialId"))
	var rows []MCPLog
	out := gin.H{}
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, 500, 20)
		if !ok {
			return
		}
		var total int64
		rows, total = m.queryMCPLogs(credID, (page-1)*size, size)
		out["total"] = total
	} else {
		limit := 100
		if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
			if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 500 {
				limit = v
			}
		}
		rows, _ = m.queryMCPLogs(credID, 0, limit)
	}
	locale := localize.FromRequest(c.Request)
	for i := range rows {
		rows[i].ErrorMsg = locale.Record(rows[i].ErrorMsg)
		if rows[i].CredentialID == "" && rows[i].CredentialName == "" {
			rows[i].CredentialName = locale.Render(localize.New("mcp.auth.unknown"))
		}
	}
	out["list"] = rows
	response.OK(c, out)
}

func (m *Module) handleClearLogs(c *gin.Context) {
	if err := m.clearMCPLogs(); err != nil {
		response.FailEvent(c, response.Internal, "api.emptying_mcp_log_failed")
		return
	}
	c.Set("panel.auditAction", "mcp-logs-clear")
	c.Set("panel.auditEvent", localize.New("audit.mcp.cleared_logs"))
	response.OK(c, nil)
}
