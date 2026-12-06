package auth

import (
	"net/http"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func (s *Service) PageLanguage(c *gin.Context) localize.Locale {
	session := s.requestSession(c)
	if locale := localize.Locale(session.User.Language); !session.IsAPIToken && locale.Valid() {
		return locale
	}
	return localize.FromBrowser(c.Request)
}

func (s *Service) HasBrowserSession(c *gin.Context) bool {
	session := s.requestSession(c)
	return session.Token != "" && !session.IsAPIToken
}

// 已有账号首次通过浏览器登录时填入偏好。并行登录沿用最先保存的值。
func (s *Service) initializeLanguage(request *http.Request, user *store.User) error {
	if localize.Locale(user.Language).Valid() {
		return nil
	}
	locale := localize.FromBrowser(request)
	db := s.db.WithContext(request.Context())
	result := db.Model(&store.User{}).Where("id = ? AND language = ''", user.ID).Update("language", string(locale))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 0 {
		user.Language = string(locale)
		return nil
	}
	var saved store.User
	if err := db.Select("language").First(&saved, user.ID).Error; err != nil {
		return err
	}
	user.Language = saved.Language
	return nil
}

func (s *Service) currentProfile(c *gin.Context) {
	user := Current(c).User
	if err := s.initializeLanguage(c.Request, &user); err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, s.userProfile(user))
}

func (s *Service) saveLanguage(c *gin.Context) {
	var input struct {
		Language localize.Locale `json:"language"`
	}
	if !response.Bind(c, &input) {
		return
	}
	if !input.Language.Valid() {
		response.FailEvent(c, response.Invalid, "auth.invalid_language")
		return
	}
	user := Current(c).User
	if err := s.db.WithContext(c.Request.Context()).Model(&store.User{}).
		Where("id = ?", user.ID).Update("language", string(input.Language)).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	user.Language = string(input.Language)
	response.OK(c, s.userProfile(user))
}
