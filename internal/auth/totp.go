package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const totpSettingKey = "auth.totp.config"

var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

type totpConfig struct {
	Enabled bool   `json:"enabled"`
	Secret  string `json:"secret"`
	UserID  uint   `json:"userId"`
}

func generateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return totpEncoding.EncodeToString(buf), nil
}

func buildOTPAuthURL(issuer, account, secret string) string {
	if strings.TrimSpace(issuer) == "" {
		issuer = "EzPanel"
	}
	label := issuer + ":" + account
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	u := url.URL{
		Scheme:   "otpauth",
		Host:     "totp",
		Path:     "/" + label,
		RawQuery: q.Encode(),
	}
	return u.String()
}

func totpCodeAt(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset])&0x7f)<<24 |
		(uint32(sum[offset+1])&0xff)<<16 |
		(uint32(sum[offset+2])&0xff)<<8 |
		(uint32(sum[offset+3]) & 0xff)
	return fmt.Sprintf("%06d", code%1000000)
}

func verifyTOTPCode(secret, code string, now time.Time) bool {
	_, ok := totpStep(secret, code, now)
	return ok
}

func totpStep(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0, false
	}
	for i := 0; i < 6; i++ {
		if code[i] < '0' || code[i] > '9' {
			return 0, false
		}
	}
	key, err := totpEncoding.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil || len(key) < 10 {
		return 0, false
	}
	step := now.Unix() / 30
	for delta := int64(-1); delta <= 1; delta++ {
		if step+delta < 0 {
			continue
		}
		expected := totpCodeAt(key, uint64(step+delta))
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step + delta, true
		}
	}
	return 0, false
}

func (s *Service) consumeTOTP(ctx context.Context, cfg totpConfig, code string) (bool, error) {
	step, ok := totpStep(cfg.Secret, code, s.now())
	if !ok {
		return false, nil
	}
	result := s.db.WithContext(ctx).Exec(`INSERT INTO auth_totp_uses (user_id, secret_hash, time_step) VALUES (?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET secret_hash = excluded.secret_hash, time_step = excluded.time_step
		WHERE auth_totp_uses.secret_hash <> excluded.secret_hash OR auth_totp_uses.time_step < excluded.time_step`,
		cfg.UserID, tokenHash(cfg.Secret), step)
	return result.RowsAffected == 1, result.Error
}

func totpUserKey(userID uint) string { return fmt.Sprintf("%s.%d", totpSettingKey, userID) }

func (s *Service) totpSettings(ctx context.Context, userID uint) (totpConfig, error) {
	var cfg totpConfig
	if s.db == nil {
		return cfg, nil
	}
	var row store.Setting
	err := s.db.WithContext(ctx).Take(&row, "key = ?", totpUserKey(userID)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = s.db.WithContext(ctx).Take(&row, "key = ?", totpSettingKey).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	plain, err := store.Decrypt(s.cfg.AESKey, row.Value)
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal([]byte(plain), &cfg)
	if cfg.UserID != userID {
		cfg = totpConfig{}
	}
	return cfg, err
}

func (s *Service) saveTOTPSettings(ctx context.Context, cfg totpConfig) error {
	raw, _ := json.Marshal(cfg)
	cipherText, err := store.Encrypt(s.cfg.AESKey, string(raw))
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Save(&store.Setting{Key: totpUserKey(cfg.UserID), Value: cipherText}).Error
}

func (s *Service) hasEnabledTOTP(ctx context.Context) bool {
	if s.db == nil {
		return false
	}
	var rows []store.Setting
	if s.db.WithContext(ctx).Where("key = ? OR key LIKE ?", totpSettingKey, totpSettingKey+".%").Find(&rows).Error != nil {
		return false
	}
	var users []uint
	if err := s.db.WithContext(ctx).Model(&store.User{}).Where("disabled = ?", false).Pluck("id", &users).Error; err != nil {
		return false
	}
	var legacy totpConfig
	perUser := make(map[uint]bool)
	for _, row := range rows {
		plain, err := store.Decrypt(s.cfg.AESKey, row.Value)
		var cfg totpConfig
		if err != nil || json.Unmarshal([]byte(plain), &cfg) != nil {
			continue
		}
		if !slices.Contains(users, cfg.UserID) {
			continue
		}
		if row.Key == totpSettingKey {
			legacy = cfg
		} else {
			perUser[cfg.UserID] = true
			if cfg.Enabled {
				return true
			}
		}
	}
	return legacy.Enabled && !perUser[legacy.UserID]
}

func (s *Service) getTOTPStatus(c *gin.Context) {
	user := Current(c).User
	cfg, err := s.totpSettings(c.Request.Context(), user.ID)
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_read_the_two_factor_authentication")
		return
	}
	hasSecret := cfg.Secret != "" && cfg.UserID == user.ID
	response.OK(c, gin.H{"enabled": cfg.Enabled && cfg.UserID == user.ID, "hasSecret": hasSecret})
}

func (s *Service) setupTOTP(c *gin.Context) {
	var in struct {
		Reset bool `json:"reset"`
	}
	if c.Request.ContentLength > 0 && !response.Bind(c, &in) {
		return
	}
	user := Current(c).User
	cfg, err := s.totpSettings(c.Request.Context(), user.ID)
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_read_double_factor_authentication_configuration")
		return
	}
	existing := !in.Reset && cfg.Secret != "" && cfg.UserID == user.ID
	c.Header("Cache-Control", "no-store")
	if existing {
		response.OK(c, gin.H{"existing": true})
		return
	}
	secret, err := generateTOTPSecret()
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_generate_authentication_key")
		return
	}
	ip := ""
	if s.publicIP != nil {
		ip = strings.TrimSpace(s.publicIP(c.Request.Context()))
	}
	if ip == "" {
		if origin := s.RequestOrigin(c); origin != nil {
			ip = origin.Hostname()
		}
	}
	issuer := "EzPanel"
	if ip != "" {
		issuer = "EzPanel - " + ip
	}
	response.OK(c, gin.H{
		"secret":     secret,
		"otpauthUrl": buildOTPAuthURL(issuer, user.Username, secret),
		"issuer":     issuer,
		"account":    user.Username,
		"existing":   existing,
	})
}

func (s *Service) enableTOTP(c *gin.Context) {
	var in struct {
		Secret      string `json:"secret"`
		Code        string `json:"code"`
		CurrentCode string `json:"currentCode"`
	}
	if !response.Bind(c, &in) {
		return
	}
	user := Current(c).User
	ctx := c.Request.Context()
	cfg, err := s.totpSettings(ctx, user.ID)
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_read_double_factor_authentication_configuration")
		return
	}
	secret := strings.ToUpper(strings.TrimSpace(in.Secret))
	if secret == "" {
		secret = cfg.Secret
	}
	if !verifyTOTPCode(secret, in.Code, s.now()) {
		s.audit(c, "totp-enable", false, 1001)
		response.FailEvent(c, response.Invalid, "api.dynamic_authentication_code_error_make_sure_your")
		return
	}
	if cfg.Enabled {
		if secret == cfg.Secret {
			response.OK(c, gin.H{"enabled": true})
			return
		}
		if !s.confirmTOTPChange(c, cfg, in.CurrentCode) {
			return
		}
	}
	if err := s.saveTOTPSettings(ctx, totpConfig{Enabled: true, Secret: secret, UserID: user.ID}); err != nil {
		response.FailEvent(c, response.System, "api.could_not_save_double_factor_authentication_configuration")
		return
	}
	s.audit(c, "totp-enable", true, 0)
	response.OK(c, gin.H{"enabled": true})
}

func (s *Service) disableTOTP(c *gin.Context) {
	cfg, err := s.totpSettings(c.Request.Context(), Current(c).User.ID)
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_read_double_factor_authentication_configuration")
		return
	}
	if !cfg.Enabled {
		response.OK(c, gin.H{"enabled": false})
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if !response.Bind(c, &in) || !s.confirmTOTPChange(c, cfg, in.Code) {
		return
	}
	cfg.Enabled = false
	if err := s.saveTOTPSettings(c.Request.Context(), cfg); err != nil {
		response.FailEvent(c, response.System, "api.could_not_disable_two_factor_authentication")
		return
	}
	s.audit(c, "totp-disable", true, 0)
	response.OK(c, gin.H{"enabled": false})
}

func (s *Service) confirmTOTPChange(c *gin.Context, cfg totpConfig, code string) bool {
	ip := s.ClientIP(c)
	err := s.checkLoginLock(ip)
	valid := false
	if err == nil {
		valid, err = s.consumeTOTP(c.Request.Context(), cfg, code)
		if err == nil && !valid {
			err = s.recordLoginFailure(ip)
		}
	}
	switch {
	case errors.Is(err, ErrLocked):
		response.FailError(c, response.Forbidden, err)
	case errors.Is(err, ErrCredentials):
		s.audit(c, "totp-change", false, response.Unauthorized)
		response.FailEvent(c, response.Invalid, "api.the_verification_code_is_incorrect_or_has")
	case err != nil:
		response.FailEvent(c, response.System, "api.unable_to_verify_dynamic_passwords")
	}
	return valid && err == nil
}
