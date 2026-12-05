package file

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const shareCookie = "ezpanel_share"

type publicShareControl struct {
	mu       sync.Mutex
	archives map[string]bool
	minute   int64
	attempts map[string]int
}

func (s *publicShareControl) beginArchive(token string) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.archives) >= 2 || s.archives[token] {
		return nil
	}
	if s.archives == nil {
		s.archives = make(map[string]bool)
	}
	s.archives[token] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.archives, token)
	}
}

func (s *publicShareControl) allowAttempt(now time.Time, token, ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if minute := now.Unix() / 60; s.minute != minute || s.attempts == nil {
		s.minute = minute
		s.attempts = make(map[string]int)
	}
	share, source := "share:"+token, "ip:"+ip
	if s.attempts[share] >= 30 || s.attempts[source] >= 10 {
		return false
	}
	s.attempts[share]++
	s.attempts[source]++
	return true
}

func (m *Module) shareMAC(purpose, token, value string) string {
	mac := hmac.New(sha256.New, []byte(m.cfg.Current().JWTSecret))
	mac.Write([]byte(purpose + "\x00" + token + "\x00" + value))
	return hex.EncodeToString(mac.Sum(nil))
}

func (m *Module) migrateShareCodes() error {
	var legacy []FileShare
	if err := m.db.Select("token", "code").Where("code <> ''").Find(&legacy).Error; err != nil {
		return err
	}
	if len(legacy) == 0 {
		return nil
	}
	return m.db.Transaction(func(tx *gorm.DB) error {
		for _, share := range legacy {
			encrypted, err := store.Encrypt(m.cfg.Current().AESKey, share.Code)
			if err != nil {
				return err
			}
			if err := tx.Model(&FileShare{}).Where("token = ?", share.Token).Updates(map[string]any{
				"code_hash": m.shareMAC("code", share.Token, share.Code),
				"code_enc":  encrypted,
				"code":      "",
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (m *Module) shareUnlocked(c *gin.Context, share *FileShare) bool {
	cookie, err := c.Cookie(shareCookie)
	if err != nil {
		return false
	}
	exp, signature, ok := strings.Cut(cookie, ".")
	deadline, err := strconv.ParseInt(exp, 10, 64)
	if !ok || err != nil || deadline <= time.Now().Unix() {
		return false
	}
	expected := m.shareMAC("access", share.Token, share.CodeHash+":"+exp)
	return hmac.Equal([]byte(signature), []byte(expected))
}

func (m *Module) unlockShare(c *gin.Context) {
	share, ok := m.findPublicShare(c)
	if !ok {
		return
	}
	location := "/share/" + url.PathEscape(share.Token)
	if share.CodeHash == "" || m.shareUnlocked(c, share) {
		c.Redirect(http.StatusSeeOther, location)
		return
	}
	ip := c.ClientIP()
	if m.auth != nil {
		ip = m.auth.ClientIP(c)
	}
	now := time.Now()
	if !m.shareControl.allowAttempt(now, share.Token, ip) {
		c.Header("Retry-After", "60")
		renderShareMessage(c, http.StatusTooManyRequests, "share.too_many_attempts", "share.retry_access_code")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	code := strings.TrimSpace(c.PostForm("code"))
	if len(code) > 32 || !hmac.Equal([]byte(m.shareMAC("code", share.Token, code)), []byte(share.CodeHash)) {
		renderShareCodeForm(c, share.displayName(), share.Token, share.IsDir, "share.invalid_access_code")
		return
	}

	end := now.Add(15 * time.Minute)
	if share.ExpiresAt != nil && share.ExpiresAt.Before(end) {
		end = *share.ExpiresAt
	}
	exp := strconv.FormatInt(end.Unix(), 10)
	secure := c.Request.TLS != nil
	if m.auth != nil {
		secure = m.auth.RequestOrigin(c).Scheme == "https"
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(shareCookie, exp+"."+m.shareMAC("access", share.Token, share.CodeHash+":"+exp),
		max(1, int(end.Sub(now).Seconds())), location, "", secure, true)
	c.Redirect(http.StatusSeeOther, location)
}

func (m *Module) consumeShareDownload(c *gin.Context, token string) bool {
	query := m.db.WithContext(c.Request.Context()).Model(&FileShare{}).
		Where("token = ?", token).
		Where("max_downloads <= 0 OR download_count < max_downloads").
		Where("expires_at IS NULL OR expires_at > ?", time.Now().UTC())
	result := query.UpdateColumn("download_count", gorm.Expr("download_count + 1"))
	if result.Error != nil {
		renderShareMessage(c, http.StatusInternalServerError, "share.download_failed", "share.download_count_update_failed")
		return false
	}
	if result.RowsAffected != 1 {
		renderShareMessage(c, http.StatusGone, "share.download_unavailable", "share.share_unavailable")
		return false
	}
	return true
}
