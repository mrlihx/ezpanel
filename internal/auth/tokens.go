package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const apiTokenPrefix = "ezp_"

type apiTokenDTO struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"tokenPrefix"`
	UserID      uint       `json:"userId"`
	Username    string     `json:"username,omitempty"`
	Scopes      string     `json:"scopes"`
	ExpiresAt   *time.Time `json:"expiresAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

func generatePlainAPIToken() (string, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return apiTokenPrefix + hex.EncodeToString(raw[:]), nil
}

func (s *Service) CheckAPIToken(raw string) (Session, error) {
	if !strings.HasPrefix(raw, apiTokenPrefix) || len(raw) < len(apiTokenPrefix)+16 {
		return Session{}, ErrCredentials
	}
	var tok store.APIToken
	if err := s.db.Where("token_hash = ?", tokenHash(raw)).First(&tok).Error; err != nil {
		return Session{}, ErrCredentials
	}
	scopes, err := normalizePermissions(tok.Scopes)
	if err != nil || scopes == "" {
		return Session{}, ErrCredentials
	}
	now := s.now()
	if tok.ExpiresAt != nil && !tok.ExpiresAt.After(now) {
		return Session{}, ErrCredentials
	}
	var u store.User
	if err := s.db.First(&u, tok.UserID).Error; err != nil || u.Disabled {
		return Session{}, ErrCredentials
	}
	usedAt := now.UTC()
	tokenID := tok.ID
	go func() {
		_ = s.db.Model(&store.APIToken{}).Where("id = ?", tokenID).Update("last_used_at", usedAt).Error
	}()
	var exp time.Time
	if tok.ExpiresAt != nil {
		exp = *tok.ExpiresAt
	}
	return Session{
		User:        u,
		Token:       raw,
		ExpiresAt:   exp,
		IsAPIToken:  true,
		APITokenID:  tok.ID,
		TokenScopes: scopes,
	}, nil
}

func (s *Service) listAPITokens(c *gin.Context) {
	u := Current(c).User
	query := s.db.Model(&store.APIToken{}).Order("created_at DESC")
	if effectiveRole(u) != "admin" {
		query = query.Where("user_id = ?", u.ID)
	}
	var tokens []store.APIToken
	if err := query.Find(&tokens).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	userNames := make(map[uint]string)
	if len(tokens) > 0 {
		var users []store.User
		if err := s.db.Select("id", "username").Find(&users).Error; err == nil {
			for _, usr := range users {
				userNames[usr.ID] = usr.Username
			}
		}
	}
	out := make([]apiTokenDTO, 0, len(tokens))
	for _, tok := range tokens {
		out = append(out, apiTokenDTO{
			ID:          tok.ID,
			Name:        tok.Name,
			TokenPrefix: tok.TokenPrefix,
			UserID:      tok.UserID,
			Username:    userNames[tok.UserID],
			Scopes:      tok.Scopes,
			ExpiresAt:   tok.ExpiresAt,
			LastUsedAt:  tok.LastUsedAt,
			CreatedAt:   tok.CreatedAt,
		})
	}
	response.OK(c, out)
}

func (s *Service) createAPIToken(c *gin.Context) {
	u := Current(c).User
	var p struct {
		Name          string `json:"name"`
		Scopes        string `json:"scopes"`
		ExpiresInDays int    `json:"expiresInDays"`
	}
	if !response.Bind(c, &p) {
		return
	}
	name := strings.TrimSpace(p.Name)
	if name == "" || len([]rune(name)) > 64 {
		response.Fail(c, response.Invalid, "令牌名称须为 1 至 64 个字符")
		return
	}
	if p.ExpiresInDays < 0 || p.ExpiresInDays > 3650 {
		response.Fail(c, response.Invalid, "有效期天数无效")
		return
	}
	scopes, err := normalizePermissions(p.Scopes)
	if err != nil || scopes == "" {
		response.Fail(c, response.Invalid, "请选择有效的令牌权限范围；全部权限须单独使用 *")
		return
	}
	plaintext, err := generatePlainAPIToken()
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	now := s.now().UTC()
	var expiresAt *time.Time
	if p.ExpiresInDays > 0 {
		t := now.Add(time.Duration(p.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}
	tok := store.APIToken{
		ID:          store.ID(),
		Name:        name,
		TokenPrefix: plaintext[:12],
		TokenHash:   tokenHash(plaintext),
		UserID:      u.ID,
		Scopes:      scopes,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
	}
	if err := s.db.Create(&tok).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	s.audit(c, "api-token-create", true, 0)
	response.OK(c, gin.H{
		"token": plaintext,
		"item": apiTokenDTO{
			ID:          tok.ID,
			Name:        tok.Name,
			TokenPrefix: tok.TokenPrefix,
			UserID:      tok.UserID,
			Username:    u.Username,
			Scopes:      tok.Scopes,
			ExpiresAt:   tok.ExpiresAt,
			LastUsedAt:  tok.LastUsedAt,
			CreatedAt:   tok.CreatedAt,
		},
	})
}

func (s *Service) deleteAPIToken(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		response.Fail(c, response.Invalid, "令牌 ID 无效")
		return
	}
	var tok store.APIToken
	if err := s.db.First(&tok, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.NotFound, "API 令牌不存在")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	u := Current(c).User
	if effectiveRole(u) != "admin" && tok.UserID != u.ID {
		response.Fail(c, response.Forbidden, "无权吊销他人的 API 令牌")
		return
	}
	if err := s.db.Delete(&tok).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	s.audit(c, "api-token-delete", true, 0)
	response.OK(c, nil)
}
