package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var validRoles = []string{"admin", "user"}

var validPermissionModules = []string{
	"website",
	"domain",
	"database",
	"docker",
	"file",
	"waf",
	"sitemonitor",
	"security",
	"apps",
	"cron",
	"terminal",
	"tools",
	"oplog",
	"settings",
	"backup",
	"certificate",
	"alerts",
	"phpmyadmin",
	"plugins",
	"sysinfo",
	"node",
}

type userDTO struct {
	ID          uint      `json:"id"`
	Username    string    `json:"username"`
	Role        string    `json:"role"`
	Permissions string    `json:"permissions"`
	Enabled     bool      `json:"enabled"`
	IsSystem    bool      `json:"isSystem"`
	CreatedAt   time.Time `json:"createdAt"`
}

func effectiveRole(u store.User) string {
	switch u.Role {
	case "admin", "":
		return "admin"
	case "user", "operator", "viewer":
		return "user"
	default:
		return "user"
	}
}

func effectivePermissions(u store.User) string {
	if effectiveRole(u) == "admin" {
		return "*"
	}
	perms, _ := normalizePermissions(u.Permissions)
	return perms
}

func permissionModule(module string) string {
	switch module {
	case "software":
		return "apps"
	case "toolbox":
		return "tools"
	case "site-monitor":
		return "sitemonitor"
	}
	return module
}

func normalizePermissions(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "*" {
		return raw, nil
	}
	var modules []string
	for part := range strings.SplitSeq(raw, ",") {
		module := permissionModule(strings.TrimSpace(part))
		if !slices.Contains(validPermissionModules, module) {
			return "", localize.Error("error.permission_module_is_invalid_and_all_permissions")
		}
		if !slices.Contains(modules, module) {
			modules = append(modules, module)
		}
	}
	return strings.Join(modules, ","), nil
}

func hasModulePermission(perms, module string) bool {
	return perms == "*" || slices.Contains(strings.Split(perms, ","), module)
}

func (s Session) EffectiveRole() string { return effectiveRole(s.User) }

func (s Session) EffectivePermissions() string { return effectivePermissions(s.User) }

func (s Session) IsAdminSession() bool {
	return s.Token != "" && s.User.ID != 0 && !s.User.Disabled && !s.IsAPIToken && effectiveRole(s.User) == "admin"
}

func RequireAdminSession(c *gin.Context) bool {
	if !Current(c).IsAdminSession() {
		response.FailEvent(c, response.Forbidden, "api.please_use_the_administrator_account_login_panel")
		return false
	}
	c.Set("panel.requireAdminSession", true)
	return true
}

func RequiresAdminSession(c *gin.Context) bool { return c.GetBool("panel.requireAdminSession") }

func RequireInteractiveSession(c *gin.Context) bool {
	session := Current(c)
	if session.Token == "" || session.User.ID == 0 || session.User.Disabled || session.IsAPIToken {
		response.FailEvent(c, response.Forbidden, "api.please_login_to_the_panel_before_operation")
		return false
	}
	return true
}

func interactiveSession(c *gin.Context) { RequireInteractiveSession(c) }

func adminSession(c *gin.Context) { RequireAdminSession(c) }

func (s Session) CanAccessModule(module string) bool {
	if s.Token == "" || s.User.ID == 0 || s.User.Disabled {
		return false
	}
	if s.IsAdminSession() {
		return true
	}
	module = permissionModule(module)
	if !slices.Contains(validPermissionModules, module) {
		return false
	}
	if module != "sysinfo" && module != "node" && !hasModulePermission(effectivePermissions(s.User), module) {
		return false
	}
	if s.IsAPIToken {
		scopes, err := normalizePermissions(s.TokenScopes)
		return err == nil && hasModulePermission(scopes, module)
	}
	return true
}

func UserHasFilePermission(user store.User) bool {
	if user.ID == 0 || user.Disabled {
		return false
	}
	return effectiveRole(user) == "admin" || slices.Contains(strings.Split(effectivePermissions(user), ","), "file")
}

func (s Session) CanUseFileManager() bool {
	return s.Token != "" && !s.IsAPIToken && UserHasFilePermission(s.User)
}

func RequireFileSession(c *gin.Context) bool {
	if !RequireInteractiveSession(c) {
		return false
	}
	if !UserHasFilePermission(Current(c).User) {
		response.FailEvent(c, response.Forbidden, "api.no_access_to_the_module")
		return false
	}
	return true
}

func RequireModule(c *gin.Context, module string) bool {
	if !Current(c).CanAccessModule(module) {
		response.FailEvent(c, response.Forbidden, "api.no_access_to_the_module")
		return false
	}
	return true
}

func toUserDTO(u store.User) userDTO {
	return userDTO{
		ID:          u.ID,
		Username:    u.Username,
		Role:        effectiveRole(u),
		Permissions: effectivePermissions(u),
		Enabled:     !u.Disabled,
		IsSystem:    u.IsSystem,
		CreatedAt:   u.CreatedAt,
	}
}

func (s *Service) ensureSystemUser() {
	var sysCount int64
	if err := s.db.Model(&store.User{}).Where("is_system = ?", true).Count(&sysCount).Error; err != nil || sysCount > 0 {
		return
	}
	var first store.User
	if err := s.db.Order("id ASC").First(&first).Error; err == nil {
		_ = s.db.Model(&first).Updates(map[string]any{"is_system": true, "role": "admin"}).Error
	}
}

func parseUserIDParam(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.FailEvent(c, response.Invalid, "api.user_id_invalid")
		return 0, false
	}
	return uint(id), true
}

func (s *Service) listUsers(c *gin.Context) {
	s.ensureSystemUser()
	var users []store.User
	if err := s.db.Order("id ASC").Find(&users).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	out := make([]userDTO, 0, len(users))
	for _, u := range users {
		out = append(out, toUserDTO(u))
	}
	response.OK(c, out)
}

func (s *Service) createUser(c *gin.Context) {
	var p struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		Role        string `json:"role"`
		Permissions string `json:"permissions"`
	}
	if !response.Bind(c, &p) {
		return
	}
	p.Username = strings.TrimSpace(p.Username)
	c.Set("panel.auditName", p.Username)
	if err := ValidateUsername(p.Username); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if err := ValidatePassword(p.Password); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if p.Role == "" {
		p.Role = "user"
	}
	if !slices.Contains(validRoles, p.Role) {
		response.FailEvent(c, response.Invalid, "api.role_invalid")
		return
	}
	perms, err := normalizePermissions(p.Permissions)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if p.Role == "admin" {
		perms = "*"
	}
	var existing int64
	if err := s.db.Model(&store.User{}).Where("username = ?", p.Username).Count(&existing).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if existing > 0 {
		response.FailEvent(c, response.Conflict, "api.username_already_exists")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(p.Password), bcrypt.DefaultCost)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	user := store.User{
		Username:     p.Username,
		PasswordHash: string(hash),
		AuthVersion:  1,
		Role:         p.Role,
		Permissions:  perms,
		Disabled:     false,
		IsSystem:     false,
		CreatedAt:    s.now().UTC(),
	}
	if err := s.db.Create(&user).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	s.audit(c, "user-create", true, 0)
	response.OK(c, toUserDTO(user))
}

func (s *Service) updateUserStatus(c *gin.Context) {
	id, ok := parseUserIDParam(c)
	if !ok {
		return
	}
	var p struct {
		Enabled bool `json:"enabled"`
	}
	if !response.Bind(c, &p) {
		return
	}
	s.ensureSystemUser()
	var target store.User
	if err := s.db.First(&target, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.user_does_not_exist")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	c.Set("panel.auditName", target.Username)
	if target.IsSystem && !p.Enabled {
		response.FailEvent(c, response.Forbidden, "api.cannot_disable_system_default_account")
		return
	}
	if target.ID == Current(c).User.ID && !p.Enabled {
		response.FailEvent(c, response.Forbidden, "api.cannot_disable_current_login_account")
		return
	}
	disabled := !p.Enabled
	err := s.db.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"disabled": disabled}
		if disabled {
			updates["auth_version"] = gorm.Expr("auth_version + 1")
		}
		if err := tx.Model(&target).Updates(updates).Error; err != nil {
			return err
		}
		if disabled {
			if err := tx.Where("user_id = ?", target.ID).Delete(&store.AuthSession{}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	target.Disabled = disabled
	s.audit(c, "user-status", true, 0)
	response.OK(c, toUserDTO(target))
}

func (s *Service) updateUserPassword(c *gin.Context) {
	id, ok := parseUserIDParam(c)
	if !ok {
		return
	}
	var p struct {
		Username *string `json:"username"`
		Password string  `json:"password"`
	}
	if !response.Bind(c, &p) {
		return
	}
	if p.Username != nil {
		*p.Username = strings.TrimSpace(*p.Username)
		if err := ValidateUsername(*p.Username); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	if p.Password != "" || p.Username == nil {
		if err := ValidatePassword(p.Password); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	var target store.User
	if err := s.db.First(&target, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.user_does_not_exist")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	c.Set("panel.auditName", target.Username)
	updates := map[string]any{}
	if p.Username != nil && *p.Username != target.Username {
		updates["username"] = *p.Username
	}
	if p.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(p.Password), bcrypt.DefaultCost)
		if err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		updates["password_hash"] = string(hash)
		updates["auth_version"] = gorm.Expr("auth_version + 1")
	}
	if len(updates) == 0 {
		response.OK(c, nil)
		return
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&target).Updates(updates).Error; err != nil {
			return err
		}
		if p.Password != "" {
			if err := tx.Where("user_id = ?", target.ID).Delete(&store.APIToken{}).Error; err != nil {
				return err
			}
			return tx.Where("user_id = ?", target.ID).Delete(&store.AuthSession{}).Error
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(err.Error(), "UNIQUE constraint failed: users.username") {
			response.FailEvent(c, response.Conflict, "api.username_already_exists")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	if p.Username != nil {
		s.audit(c, "audit.edit_panel_user", true, 0)
	} else {
		s.audit(c, "user-password", true, 0)
	}
	response.OK(c, nil)
}

func (s *Service) updateUserPermissions(c *gin.Context) {
	id, ok := parseUserIDParam(c)
	if !ok {
		return
	}
	var p struct {
		Role        string `json:"role"`
		Permissions string `json:"permissions"`
	}
	if !response.Bind(c, &p) {
		return
	}
	s.ensureSystemUser()
	var target store.User
	if err := s.db.First(&target, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.user_does_not_exist")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	c.Set("panel.auditName", target.Username)
	if target.IsSystem {
		response.FailEvent(c, response.Forbidden, "api.the_default_system_account_permissions_cannot_be")
		return
	}
	if !slices.Contains(validRoles, p.Role) {
		response.FailEvent(c, response.Invalid, "api.role_invalid")
		return
	}
	perms, err := normalizePermissions(p.Permissions)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if p.Role == "admin" {
		perms = "*"
	}
	if err := s.db.Model(&target).Updates(map[string]any{
		"role":        p.Role,
		"permissions": perms,
	}).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	target.Role = p.Role
	target.Permissions = perms
	s.audit(c, "user-permissions", true, 0)
	response.OK(c, toUserDTO(target))
}

func (s *Service) deleteUser(c *gin.Context) {
	id, ok := parseUserIDParam(c)
	if !ok {
		return
	}
	s.ensureSystemUser()
	var target store.User
	if err := s.db.First(&target, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.user_does_not_exist")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	c.Set("panel.auditName", target.Username)
	if target.IsSystem {
		response.FailEvent(c, response.Forbidden, "api.cannot_delete_system_default_account")
		return
	}
	if target.ID == Current(c).User.ID {
		response.FailEvent(c, response.Forbidden, "api.cannot_delete_current_login_account")
		return
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", target.ID).Delete(&store.APIToken{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", target.ID).Delete(&store.AuthSession{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&store.Setting{}, "key IN ?", []string{totpUserKey(target.ID), fmt.Sprintf("auth_last_login_ip_%d", target.ID)}).Error; err != nil {
			return err
		}
		// 旧版配置只能属于一个账号，删除前核对归属。
		var legacy store.Setting
		if err := tx.Take(&legacy, "key = ?", totpSettingKey).Error; err == nil {
			raw, err := store.Decrypt(s.cfg.AESKey, legacy.Value)
			var cfg totpConfig
			if err == nil && json.Unmarshal([]byte(raw), &cfg) == nil && cfg.UserID == target.ID {
				if err := tx.Delete(&legacy).Error; err != nil {
					return err
				}
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return tx.Delete(&target).Error
	})
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	s.audit(c, "user-delete", true, 0)
	response.OK(c, nil)
}

// AdminCronTypes 涉及宿主机脚本执行或任意目录读取。
func AdminCronTypes() []string { return []string{"shell", "backup_directory"} }

func CronRequiresAdmin(kind string) bool { return slices.Contains(AdminCronTypes(), kind) }
