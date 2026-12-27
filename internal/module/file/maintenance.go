package file

import (
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"

	"github.com/gin-gonic/gin"
)

type maintenanceWindow struct {
	mu       sync.RWMutex
	sessions map[string]time.Time
}

func (m *maintenanceWindow) expires(session string) time.Time {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if until, ok := m.sessions[session]; ok && time.Now().Before(until) {
		return until
	}
	return time.Time{}
}

func (m *maintenanceWindow) set(session string, until time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for token, exp := range m.sessions {
		if !now.Before(exp) {
			delete(m.sessions, token)
		}
	}
	if until.IsZero() {
		delete(m.sessions, session)
		return
	}
	if m.sessions == nil {
		m.sessions = map[string]time.Time{}
	}
	m.sessions[session] = until
}

func (m *Module) interactive(handler func(*Module, *gin.Context), write bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		session := auth.Current(c)
		if !session.IsAdminSession() {
			handler(m, c)
			return
		}
		var until time.Time
		if !session.IsNodeProxy {
			until = m.maintenance.expires(session.Token)
		}
		unlocked := !until.IsZero()
		if write && !unlocked {
			handler(m, c)
			return
		}
		var authorizeWrite func() bool
		if unlocked {
			// 后台任务和长上传不能沿用已经关闭或到期的维护窗口。
			authorizeWrite = func() bool { return m.maintenance.expires(session.Token).Equal(until) }
		}
		// 仅为这次文件管理请求派生路径策略，分享和其他模块仍使用原策略。
		operation := &Module{
			maintenance: m.maintenance, db: m.db, cfg: m.cfg, tasks: m.tasks, auth: m.auth,
			rename: m.rename, remove: m.remove, mcpPort: m.mcpPort, webDAV: m.webDAV,
			policy: m.policy.ForInteractiveFiles(authorizeWrite),
		}
		if unlocked {
			c.Set("panel.fileMaintenanceUntil", until.UnixMilli())
		}
		handler(operation, c)
	}
}

func (m *Module) checkInstallWrite(paths ...string) error {
	for _, path := range paths {
		if m.policy.InInstall(path) {
			if _, err := m.policy.CheckLink(path, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *Module) fileProtection(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	session := auth.Current(c)
	if session.IsNodeProxy {
		response.FailEvent(c, response.Forbidden, "api.please_use_the_administrator_account_login_panel")
		return
	}
	until := m.maintenance.expires(session.Token)
	respondFileProtection(c, until)
}

func (m *Module) setFileProtection(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	session := auth.Current(c)
	if session.IsNodeProxy {
		response.FailEvent(c, response.Forbidden, "api.please_use_the_administrator_account_login_panel")
		return
	}
	var input struct {
		Enabled  *bool  `json:"enabled" binding:"required"`
		Hours    int    `json:"hours"`
		Password string `json:"currentPassword"`
	}
	if !response.Bind(c, &input) {
		return
	}
	var until time.Time
	if !*input.Enabled {
		if input.Hours < 1 || input.Hours > 24 {
			response.FailEvent(c, response.Invalid, "file.maintenance_hours_invalid")
			return
		}
		if err := m.auth.ConfirmPassword(m.auth.ClientIP(c), session.User, input.Password); err != nil {
			response.FailError(c, response.Forbidden, err)
			return
		}
		until = time.Now().Add(time.Duration(input.Hours) * time.Hour)
		setAudit(c, "maintenance", "audit.file.maintenance_started", input.Hours)
	} else {
		setAudit(c, "maintenance", "audit.file.maintenance_ended")
	}
	m.maintenance.set(session.Token, until)
	respondFileProtection(c, until)
}

func respondFileProtection(c *gin.Context, until time.Time) {
	if until.IsZero() {
		response.OK(c, gin.H{"enabled": true, "expiresAt": 0})
		return
	}
	response.OK(c, gin.H{"enabled": false, "expiresAt": until.UnixMilli()})
}
