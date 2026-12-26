package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"ezpanel/internal/config"
	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	SessionRecheckInterval = 60 * time.Second
	passwordAttemptLimit   = 5
	passwordLockDuration   = time.Hour
)

var ErrCredentials = localize.Error("error.incorrect_username_or_password")
var ErrLocked = localize.Error("error.too_many_attempts_sign_in_is_locked")
var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{2,31}$`)

type Claims struct {
	jwt.RegisteredClaims
	AuthVersion uint   `json:"authVersion"`
	Purpose     string `json:"purpose"`
}
type LoginAlertSender interface {
	SendSystemNotice(ctx context.Context, eventKey string, channelIDs []string, title, message string) error
}

type Session struct {
	User         store.User
	Token        string
	ExpiresAt    time.Time
	IsAPIToken   bool
	APITokenID   string
	TokenScopes  string
	IsNodeProxy  bool
	ProxyUserKey string
	ClientIP     string
}
type Service struct {
	db           *gorm.DB
	cfg          config.Config
	key          []byte
	proxies      []*net.IPNet
	now          func() time.Time
	ssoPlugin    func(string) (title string, available bool)
	publicIP     func(context.Context) string
	alertSender  LoginAlertSender
	policyMu     sync.RWMutex
	policyLoaded bool
	policyCache  SecurityPolicy
	nodeAgentMu  sync.Mutex
}

func (s *Service) SetPublicIP(fn func(context.Context) string) { s.publicIP = fn }
func (s *Service) SetAlertSender(sender LoginAlertSender)      { s.alertSender = sender }
func (s *Service) CurrentConfig() config.Config                { return s.cfg.Current() }

func (s *Service) userProfile(u store.User) gin.H {
	info := s.userInfo(u)
	info["id"] = u.ID
	info["role"] = effectiveRole(u)
	info["permissions"] = effectivePermissions(u)
	info["isSystem"] = u.IsSystem
	info["language"] = u.Language
	return info
}

func (s *Service) sendLoginAlert(eventKey string, title, message localize.Event) {
	sender := s.alertSender
	if sender == nil {
		return
	}
	var channelIDs []string
	if cfg, configured := s.readLoginAlertConfig(); configured {
		if !cfg.Enabled {
			return
		}
		channelIDs = cfg.ChannelIDs
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = sender.SendSystemNotice(ctx, eventKey, channelIDs, localize.Encode(title), localize.Encode(message))
	}()
}

func (s *Service) sendLoginAlertText(eventKey string, channelIDs []string, title, message string) {
	sender := s.alertSender
	if sender == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = sender.SendSystemNotice(ctx, eventKey, channelIDs, title, message)
	}()
}

func (s *Service) trackLoginIP(u store.User, ip string) {
	if s.db == nil || u.ID == 0 || ip == "" {
		return
	}
	key := fmt.Sprintf("auth_last_login_ip_%d", u.ID)
	var prev store.Setting
	err := s.db.Take(&prev, "key = ?", key).Error
	cfg, configured := s.readLoginAlertConfig()
	if configured {
		if cfg.Enabled && len(cfg.ChannelIDs) > 0 {
			loc := strings.TrimSpace(geoip.Location(ip))
			ipDisplay := ip
			if loc != "" {
				ipDisplay = fmt.Sprintf("%s (%s)", ip, loc)
			}
			msg := localize.New("alert.panel_login.body", u.Username, ipDisplay, s.now().Format("2006-01-02 15:04:05"))
			if err == nil && prev.Value != "" && prev.Value != ip {
				msg = localize.New("alert.panel_login.body_previous", msg, localize.New("alert.panel_login.previous_ip", prev.Value))
			}
			s.sendLoginAlertText(fmt.Sprintf("auth.login.%d", u.ID), cfg.ChannelIDs, localize.Encode(localize.New("alert.panel_login.title", u.Username)), localize.Encode(msg))
		}
	} else if err == nil && prev.Value != "" && prev.Value != ip {
		s.sendLoginAlert(
			fmt.Sprintf("auth.login.new_ip.%d", u.ID),
			localize.New("auth.notice.login_new_ip_title"),
			localize.New("auth.notice.login_new_ip", u.Username, ip, prev.Value, s.now().Format("2006-01-02 15:04:05")),
		)
	}
	_ = s.db.Save(&store.Setting{Key: key, Value: ip}).Error
}

func New(db *gorm.DB, cfg config.Config) (*Service, error) {
	key, e := base64.StdEncoding.DecodeString(cfg.JWTSecret)
	if e != nil {
		return nil, e
	}
	s := &Service{db: db, cfg: cfg, key: key, now: time.Now}
	for _, p := range cfg.TrustedProxies {
		if ip := net.ParseIP(p); ip != nil {
			bits := 128
			if ip.To4() != nil {
				bits = 32
			}
			s.proxies = append(s.proxies, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		} else {
			_, n, e := net.ParseCIDR(p)
			if e != nil {
				return nil, e
			}
			s.proxies = append(s.proxies, n)
		}
	}
	return s, nil
}
func ValidateUsername(username string) error {
	if !usernamePattern.MatchString(username) {
		return localize.Error("error.the_account_number_shall_be_3_to")
	}
	return nil
}
func ValidatePassword(p string) error {
	var letter, digit bool
	for _, r := range p {
		letter = letter || unicode.IsLetter(r)
		digit = digit || unicode.IsDigit(r)
	}
	if !utf8.ValidString(p) || utf8.RuneCountInString(p) < 8 || len(p) > 72 || !letter || !digit {
		return localize.Error("error.password_of_at_least_8_characters_with")
	}
	return nil
}

const sessionLifetime = 30 * 24 * time.Hour

func (s *Service) claims(u store.User) Claims {
	now := s.now()
	return Claims{RegisteredClaims: jwt.RegisteredClaims{ID: store.ID(), Subject: strconv.FormatUint(uint64(u.ID), 10), Issuer: "ezpanel", Audience: jwt.ClaimStrings{"panel-session"}, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(sessionLifetime))}, AuthVersion: u.AuthVersion, Purpose: "session"}
}
func (s *Service) Issue(u store.User) (string, error) {
	claims := s.claims(u)
	raw, e := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.key)
	if e != nil {
		return "", e
	}
	now := s.now()
	if e = s.db.Where("expires_at <= ?", now).Delete(&store.AuthSession{}).Error; e != nil {
		return "", e
	}
	e = s.db.Create(&store.AuthSession{TokenHash: tokenHash(raw), UserID: u.ID, LastActive: now, ExpiresAt: claims.ExpiresAt.Time}).Error
	return raw, e
}

// CheckSession 每次读取账户版本；WS 拥有者每60秒调用，失败后关闭连接并清理资源。
func (s *Service) CheckSession(raw string) (Session, error) {
	var c Claims
	t, e := jwt.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) { return s.key, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("ezpanel"), jwt.WithAudience("panel-session"), jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithTimeFunc(s.now))
	if e != nil || !t.Valid || c.Purpose != "session" || c.IssuedAt == nil {
		return Session{}, ErrCredentials
	}
	id, e := strconv.ParseUint(c.Subject, 10, 64)
	if e != nil {
		return Session{}, ErrCredentials
	}
	var u store.User
	if s.db.First(&u, id).Error != nil || u.AuthVersion != c.AuthVersion || u.Disabled {
		return Session{}, ErrCredentials
	}
	var active store.AuthSession
	if s.db.Where("token_hash = ? AND user_id = ?", tokenHash(raw), u.ID).First(&active).Error != nil || !active.LastActive.Add(time.Duration(s.cfg.Current().IdleMinutes)*time.Minute).After(s.now()) {
		return Session{}, ErrCredentials
	}
	return Session{User: u, Token: raw, ExpiresAt: c.ExpiresAt.Time}, nil
}
func Current(c *gin.Context) Session { v, _ := c.Get("panel.session"); s, _ := v.(Session); return s }

// RecheckSession 保持最初的凭据类型，流式连接也能感知令牌吊销。
func (s *Service) RecheckSession(session Session) (Session, error) {
	if session.IsNodeProxy {
		checked, err := s.CheckNodeToken(session.Token, session.ClientIP)
		if err != nil {
			return Session{}, err
		}
		if effectiveRole(session.User) != "admin" {
			checked.User.Role = session.User.Role
			checked.User.IsSystem = false
			checked.User.Permissions = session.User.Permissions
			checked.User.Username = session.User.Username
			checked.ProxyUserKey = session.ProxyUserKey
		}
		return checked, nil
	}
	if session.IsAPIToken {
		return s.CheckAPIToken(session.Token)
	}
	return s.CheckSession(session.Token)
}

func (s *Service) requestSession(c *gin.Context) Session {
	if _, checked := c.Get("panel.session"); checked {
		return Current(c)
	}
	var session Session
	if authz := strings.TrimSpace(c.GetHeader("Authorization")); strings.HasPrefix(authz, "Bearer ") {
		raw := strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
		if strings.HasPrefix(raw, apiTokenPrefix) {
			session, _ = s.CheckAPIToken(raw)
		} else if strings.HasPrefix(raw, NodeTokenPrefix) && c.GetHeader("X-Panel-Node-Proxy") == "1" {
			if checked, err := s.CheckNodeToken(raw, s.ClientIP(c)); err == nil {
				session = applyNodeProxyCaller(checked, c.Request.Header)
			}
		}
	}
	if session.Token == "" {
		if raw, err := c.Cookie("panel_token"); err == nil {
			session, _ = s.CheckSession(raw)
		}
	}
	c.Set("panel.session", session)
	return session
}

func (s *Service) Auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.requestSession(c).Token == "" {
			s.audit(c, "unauthenticated", false, 1002)
			response.FailEvent(c, 1002, "api.unlogged_in_or_expired_session")
			return
		}
		session := Current(c)
		if locale := localize.Locale(session.User.Language); !session.IsAPIToken && !session.IsNodeProxy && locale.Valid() {
			c.Request = c.Request.WithContext(localize.WithLocale(c.Request.Context(), locale))
		}
		c.Next()
	}
}
func (s *Service) cookie(c *gin.Context, name, value string, age int) {
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(name, value, age, "/", "", s.RequestOrigin(c).Scheme == "https", true)
}
func (s *Service) entryCookie(c *gin.Context, value string, age int) {
	// 入口 Cookie 仅用于放行登录页；使用 Lax 以允许跨站点/跨协议跳转到 /<entry> 后跟随 302 到达 /。
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("panel_entry", value, age, "/", "", s.RequestOrigin(c).Scheme == "https", true)
}
func (s *Service) entryMAC(value string) string {
	h := hmac.New(sha256.New, s.key)
	h.Write([]byte("panel-entry:" + value))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

const PluginWebhookPath = "/plugin-webhooks/:id/:job"
const PluginFramePath = "/plugin-frame/:id/:version/:expires/:signature/*asset"
const ShareUnlockPath = "/share/:token/unlock"
const GDriveOAuthCallbackPath = "/api/backups/channels/gdrive/oauth/callback"
const DeployWebhookPath = "/api/deploy/webhooks/:id"

// 隔离页的只读资源使用独立签名和匿名 CORS，面板 API 仍要求正常认证。
func PluginFrameAssetRequest(c *gin.Context) bool {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		return false
	}
	if c.FullPath() == PluginFramePath {
		return true
	}
	p := c.Request.URL.Path
	return c.GetHeader("Origin") == "null" && (strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/shared/v1/"))
}

func (s *Service) EntryGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Referrer-Policy", "no-referrer")
		if PluginFrameAssetRequest(c) {
			c.Next()
			return
		}
		// 此精确路由由插件模块校验签名；面板会话、API 和来源校验仍走原入口。
		if c.FullPath() == PluginWebhookPath && c.Request.Method == http.MethodPost {
			c.Next()
			return
		}
		if c.FullPath() == DeployWebhookPath && c.Request.Method == http.MethodPost {
			c.Next()
			return
		}
		if c.FullPath() == ssoCallbackPath && c.Request.Method == http.MethodGet {
			c.Next()
			return
		}
		if c.FullPath() == GDriveOAuthCallbackPath && c.Request.Method == http.MethodGet {
			c.Next()
			return
		}
		if c.FullPath() == ShareUnlockPath && c.Request.Method == http.MethodPost {
			c.Next()
			return
		}
		if strings.HasPrefix(c.Request.URL.Path, "/share/") && (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) {
			c.Next()
			return
		}
		// 已通过校验的节点接入令牌跳过安全入口与 UA 限制。
		if s.requestSession(c).IsNodeProxy {
			c.Next()
			return
		}
		policy := s.SecurityPolicy()
		if policy.UserAgentEnabled && policy.UserAgentAllow != "" && !matchesUserAgent(c.Request.UserAgent(), policy.UserAgentAllow) {
			s.abortUnauthenticated(c, policy)
			return
		}
		cfg := s.cfg.Current()
		if s.requestSession(c).Token != "" {
			if cfg.Entry != "" && c.Request.Method == http.MethodGet && (c.Request.URL.Path == "/"+cfg.Entry || c.Request.URL.Path == "/"+cfg.Entry+"/") {
				c.Header("Cache-Control", "no-store")
				c.Redirect(http.StatusFound, "/")
				c.Abort()
				return
			}
			c.Next()
			return
		}
		v, _ := c.Cookie("panel_entry")
		parts := strings.Split(v, ".")
		if len(parts) == 3 && parts[0] == cfg.Entry {
			expiry, e := strconv.ParseInt(parts[1], 10, 64)
			expected := s.entryMAC(parts[0] + "." + parts[1])
			if e == nil && expiry > s.now().Unix() && hmac.Equal([]byte(expected), []byte(parts[2])) {
				if cfg.Entry != "" && cfg.Entry != "login" && c.Request.Method == http.MethodGet && (c.Request.URL.Path == "/"+cfg.Entry || c.Request.URL.Path == "/"+cfg.Entry+"/") {
					c.Header("Cache-Control", "no-store")
					c.Redirect(http.StatusFound, "/")
					c.Abort()
					return
				}
				c.Next()
				return
			}
		}
		c.Header("Cache-Control", "no-store")
		if c.Request.Method == http.MethodGet && (c.Request.URL.Path == "/"+cfg.Entry || c.Request.URL.Path == "/"+cfg.Entry+"/") {
			if cfg.DirectIPAccess() && directRequestOrigin(cfg, c.Request) == nil {
				s.abortUnauthenticated(c, policy)
				return
			}
			v := cfg.Entry + "." + strconv.FormatInt(s.now().Add(12*time.Hour).Unix(), 10)
			s.entryCookie(c, v+"."+s.entryMAC(v), 43200)
			c.Redirect(http.StatusFound, "/")
			c.Abort()
			return
		}
		s.abortUnauthenticated(c, policy)
	}
}
func parseTrustedProxies(raw []string) []*net.IPNet {
	if len(raw) == 0 {
		return nil
	}
	out := make([]*net.IPNet, 0, len(raw))
	for _, p := range raw {
		if ip := net.ParseIP(p); ip != nil {
			bits := 128
			if ip.To4() != nil {
				bits = 32
			}
			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		} else if _, n, err := net.ParseCIDR(p); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (s *Service) activeProxies() []*net.IPNet {
	if s.cfg.Current().TrustedProxies != nil {
		return parseTrustedProxies(s.cfg.Current().TrustedProxies)
	}
	return s.proxies
}

func (s *Service) trusted(remote string) bool {
	host, _, e := net.SplitHostPort(remote)
	if e != nil {
		return false
	}
	ip := net.ParseIP(host)
	for _, n := range s.activeProxies() {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
func (s *Service) ClientIP(c *gin.Context) string {
	host, _, _ := net.SplitHostPort(c.Request.RemoteAddr)
	if s.trusted(c.Request.RemoteAddr) {
		proxies := s.activeProxies()
		hops := strings.Split(c.GetHeader("X-Forwarded-For"), ",")
		for i := len(hops) - 1; i >= 0; i-- {
			ip := net.ParseIP(strings.TrimSpace(hops[i]))
			if ip == nil {
				return host
			}
			host = ip.String()
			trusted := false
			for _, n := range proxies {
				trusted = trusted || n.Contains(ip)
			}
			if !trusted {
				break
			}
		}
	}
	return host
}

// 直连仅允许 IP 和实际监听端口，公网 IP 可由 NAT 转发，无需属于本机网卡。
func directRequestOrigin(cfg config.Config, request *http.Request) *url.URL {
	scheme, defaultPort := "http", 80
	if request.TLS != nil {
		scheme, defaultPort = "https", 443
	}
	parsed, err := url.Parse(scheme + "://" + request.Host)
	if err != nil || parsed.Host != request.Host || parsed.User != nil || strings.HasSuffix(request.Host, ":") {
		return nil
	}
	ip := net.ParseIP(parsed.Hostname())
	if !ip.IsGlobalUnicast() && !ip.IsLoopback() {
		return nil
	}
	port := defaultPort
	if parsed.Port() != "" {
		port, err = strconv.Atoi(parsed.Port())
		if err != nil {
			return nil
		}
	}
	origin := cfg.PanelOrigin(parsed.Hostname())
	if port != cfg.Port || scheme != origin.Scheme {
		return nil
	}
	return origin
}

func (s *Service) SourceGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := s.cfg.Current()
		host := c.Request.Host
		scheme := "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
		if s.trusted(c.Request.RemoteAddr) {
			if h := c.GetHeader("X-Forwarded-Host"); h != "" {
				host = h
			}
			if p := c.GetHeader("X-Forwarded-Proto"); p != "" {
				scheme = p
			}
		}
		session := s.requestSession(c)
		if session.IsNodeProxy {
			if c.GetHeader("X-Panel-Node-Proxy") != "1" {
				response.FailEvent(c, 1003, "api.request_source_not_allowed")
				return
			}
			currentOrigin := cfg.PanelOrigin("")
			if proxyOrigin := strings.TrimSpace(c.GetHeader("X-Panel-Proxy-Origin")); proxyOrigin != "" {
				if parsed, err := url.Parse(proxyOrigin); err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" {
					parsed.Path = ""
					parsed.RawPath = ""
					parsed.RawQuery = ""
					parsed.Fragment = ""
					currentOrigin = parsed
				}
			} else if parsed, err := url.Parse(scheme + "://" + host); err == nil && parsed.Host != "" {
				currentOrigin = parsed
			}
			c.Set("panel.origin", currentOrigin)
			c.Next()
			return
		}
		currentOrigin := cfg.PanelOrigin("")
		hostOK := strings.EqualFold(host, currentOrigin.Host) && (scheme == currentOrigin.Scheme || cfg.Dev)
		if cfg.DirectIPAccess() {
			currentOrigin = directRequestOrigin(cfg, c.Request)
			hostOK = currentOrigin != nil
		}
		if !hostOK {
			c.Header("Cache-Control", "no-store")
			s.abortUnauthenticated(c, s.SecurityPolicy())
			return
		}
		allowed := currentOrigin.String()
		origin := c.GetHeader("Origin")
		devOrigin := cfg.Dev && (origin == "http://127.0.0.1:5173" || origin == "http://localhost:5173")
		ws := c.Request.URL.Path == "/ws" || strings.HasPrefix(c.Request.URL.Path, "/ws/") || strings.EqualFold(c.GetHeader("Upgrade"), "websocket")
		unsafe := c.Request.Method != "GET" && c.Request.Method != "HEAD" && c.Request.Method != "OPTIONS"
		// phpMyAdmin使用标准HTML表单；仍要求已认证且浏览器明确来自同源。
		pmaForm := strings.HasPrefix(c.Request.URL.Path, "/api/phpmyadmin/view/") && origin == allowed
		frameAsset := origin == "null" && PluginFrameAssetRequest(c)
		pluginWebhook := c.FullPath() == PluginWebhookPath && c.Request.Method == http.MethodPost
		deployWebhook := c.FullPath() == DeployWebhookPath && c.Request.Method == http.MethodPost
		shareUnlock := c.FullPath() == ShareUnlockPath && c.Request.Method == http.MethodPost
		apiToken := session.IsAPIToken
		sameOriginShare := origin == allowed || (origin == "" || origin == "null") && c.GetHeader("Sec-Fetch-Site") == "same-origin"
		if shareUnlock && !sameOriginShare || !apiToken && !shareUnlock && ((origin != "" && origin != allowed && !devOrigin && !frameAsset && !pluginWebhook && !deployWebhook) || (ws && origin == "") || (unsafe && c.GetHeader("X-Panel-Request") != "1" && !pmaForm && !pluginWebhook && !deployWebhook)) {
			response.FailEvent(c, 1003, "api.request_source_not_allowed")
			return
		}
		c.Set("panel.origin", currentOrigin)
		if session.Token != "" && !apiToken && !ws {
			// 活动标记随已通过来源校验的面板请求发送。用户主动打开面板也算一次操作。
			apiActivity := strings.HasPrefix(c.FullPath(), "/api/") && c.GetHeader("X-Panel-Request") == "1" && c.GetHeader("X-Panel-Activity") == "1"
			navigation := c.FullPath() == "" && c.Request.Method == http.MethodGet && c.GetHeader("Sec-Fetch-User") == "?1" && c.GetHeader("Sec-Fetch-Dest") == "document"
			if apiActivity || navigation {
				s.Touch(session.Token)
			}
		}
		c.Next()
	}
}
func (s *Service) ConfirmPassword(ip string, u store.User, password string) error {
	if err := s.checkPassword(ip, u, password); err != nil {
		return err
	}
	return s.clearLoginFailures(ip)
}

var dummyPasswordHash = func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("ezpanel-dummy-password"), bcrypt.DefaultCost)
	return h
}()

func (s *Service) checkLoginLock(ip string) error {
	var attempt store.LoginAttempt
	if err := s.db.Take(&attempt, "ip = ?", ip).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if attempt.Count >= passwordAttemptLimit && attempt.ExpiresAt > s.now().Unix() {
		return ErrLocked
	}
	return nil
}

func (s *Service) checkPassword(ip string, u store.User, password string) error {
	if err := s.checkLoginLock(ip); err != nil {
		return err
	}
	hash := []byte(u.PasswordHash)
	if len(hash) == 0 {
		hash = dummyPasswordHash
	}
	if len(password) > 72 || bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || len(u.PasswordHash) == 0 {
		return s.recordLoginFailure(ip)
	}
	return nil
}

func (s *Service) recordLoginFailure(ip string) error {
	now := s.now()
	if err := s.db.Where("expires_at <= ?", now.Unix()).Delete(&store.LoginAttempt{}).Error; err != nil {
		return err
	}
	// 到达上限后固定解锁时间，并发失败请求也不会延长锁定。
	var count int
	err := s.db.Raw(`INSERT INTO login_attempts (ip, count, expires_at) VALUES (?, 1, ?)
		ON CONFLICT(ip) DO UPDATE SET count = count + 1, expires_at = excluded.expires_at
		WHERE count < ? RETURNING count`, ip, now.Add(passwordLockDuration).Unix(), passwordAttemptLimit).Row().Scan(&count)
	if err == nil && count >= passwordAttemptLimit {
		s.sendLoginAlert(
			"auth.login.locked."+ip,
			localize.New("auth.notice.login_locked_title"),
			localize.New("auth.notice.login_locked", ip, passwordAttemptLimit, now.Format("2006-01-02 15:04:05")),
		)
	}
	if errors.Is(err, sql.ErrNoRows) || count >= passwordAttemptLimit {
		return ErrLocked
	}
	if err != nil {
		return err
	}
	return ErrCredentials
}

func (s *Service) clearLoginFailures(ip string) error {
	now := s.now()
	var attempt store.LoginAttempt
	result := s.db.Where("ip = ? AND (count < ? OR expires_at <= ?)", ip, passwordAttemptLimit, now.Unix()).Delete(&store.LoginAttempt{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		if err := s.db.Take(&attempt, "ip = ? AND count >= ? AND expires_at > ?", ip, passwordAttemptLimit, now.Unix()).Error; err == nil {
			return ErrLocked
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	return nil
}
func (s *Service) audit(c *gin.Context, action string, success bool, code int) {
	var username *string
	if v := Current(c); v.User.ID != 0 {
		username = &v.User.Username
	}
	target := ""
	if strings.HasPrefix(action, "audit.") {
		target = localize.Encode(localize.New(action))
	}
	_ = s.db.Create(&store.OpLog{Username: username, IP: s.ClientIP(c), UserAgent: response.Summary(c.Request.UserAgent()), Module: "auth", Action: action, Target: target, Phase: "completed", Success: success, ErrorCode: code, CreatedAt: s.now().UTC()}).Error
}
func (s *Service) Routes(g *gin.RouterGroup) {
	g.POST("/api/auth/login", s.login)
	g.GET("/api/auth/branding", s.branding)
	g.GET(ssoPath+"start", s.startSSO)
	g.GET(ssoCallbackPath, s.finishSSO)
	admin := g.Group("/api/auth", adminSession)
	admin.GET("/login-alert", s.getLoginAlertConfig)
	admin.PUT("/login-alert", s.saveLoginAlertConfig)
	admin.GET("/sso/config", s.getSSOConfig)
	admin.PUT("/sso/config", s.saveSSOConfig)
	admin.GET("/totp", s.getTOTPStatus)
	admin.POST("/totp/setup", s.setupTOTP)
	admin.POST("/totp/enable", s.enableTOTP)
	admin.POST("/totp/disable", s.disableTOTP)
	admin.GET("/users", s.listUsers)
	admin.POST("/users", s.createUser)
	admin.PUT("/users/:id/status", s.updateUserStatus)
	admin.PUT("/users/:id/password", s.updateUserPassword)
	admin.PUT("/users/:id/permissions", s.updateUserPermissions)
	admin.DELETE("/users/:id", s.deleteUser)
	personal := g.Group("/api/auth", interactiveSession)
	personal.GET("/me", s.currentProfile)
	personal.PUT("/language", s.saveLanguage)
	personal.POST("/logout", s.logout)
	personal.POST("/password", s.password)
	personal.GET("/tokens", s.listAPITokens)
	personal.POST("/tokens", s.createAPIToken)
	personal.DELETE("/tokens/:id", s.deleteAPIToken)
}
func (s *Service) login(c *gin.Context) {
	var p struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TotpCode string `json:"totpCode"`
	}
	if !response.Bind(c, &p) {
		code := 1001
		if v, ok := c.Get("panel.errorCode"); ok {
			code = v.(int)
		}
		s.audit(c, "login", false, code)
		return
	}
	var u store.User
	if e := s.db.Where("username = ?", p.Username).First(&u).Error; e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
		s.audit(c, "login", false, 5000)
		response.Fail(c, 5000, "")
		return
	}
	ip := s.ClientIP(c)
	e := s.checkPassword(ip, u, p.Password)
	if e != nil {
		code := response.Internal
		switch {
		case errors.Is(e, ErrLocked):
			code = 1003
		case errors.Is(e, ErrCredentials):
			code = 1002
		}
		s.audit(c, "login", false, code)
		response.FailError(c, code, e)
		return
	}
	if u.Disabled {
		s.audit(c, "login", false, response.Forbidden)
		response.FailEvent(c, response.Forbidden, "api.the_account_number_is_disabled")
		return
	}
	if cfg, err := s.totpSettings(c.Request.Context(), u.ID); err != nil {
		s.audit(c, "login", false, 5000)
		response.Fail(c, 5000, "")
		return
	} else if cfg.Enabled && cfg.UserID == u.ID {
		valid, err := s.consumeTOTP(c.Request.Context(), cfg, p.TotpCode)
		if err == nil && !valid {
			err = s.recordLoginFailure(ip)
		}
		if err != nil {
			code := response.Internal
			if errors.Is(err, ErrLocked) {
				code = response.Forbidden
			} else if errors.Is(err, ErrCredentials) {
				code = response.Unauthorized
				err = localize.Error("auth.totp_invalid_or_used")
			}
			s.audit(c, "login-totp", false, code)
			response.FailError(c, code, err)
			return
		}
	}
	if err := s.clearLoginFailures(ip); err != nil {
		if errors.Is(err, ErrLocked) {
			response.FailError(c, response.Forbidden, err)
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	if e := s.initializeLanguage(c.Request, &u); e != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	raw, e := s.Issue(u)
	if e != nil {
		response.Fail(c, 5000, "")
		return
	}
	c.Set("panel.session", Session{User: u})
	s.cookie(c, "panel_token", raw, int(sessionLifetime/time.Second))
	s.entryCookie(c, "", -1)
	s.trackLoginIP(u, ip)
	s.audit(c, "login", true, 0)
	response.OK(c, s.userProfile(u))
}
func (s *Service) logout(c *gin.Context) {
	if e := s.db.Where("token_hash = ?", tokenHash(Current(c).Token)).Delete(&store.AuthSession{}).Error; e != nil {
		response.Fail(c, 5000, "")
		return
	}
	s.cookie(c, "panel_token", "", -1)
	s.entryCookie(c, "", -1)
	s.audit(c, "logout", true, 0)
	response.OK(c, nil)
}
func (s *Service) password(c *gin.Context) {
	var p struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if !response.Bind(c, &p) {
		return
	}
	if e := ValidatePassword(p.NewPassword); e != nil {
		response.FailError(c, 1001, e)
		return
	}
	u := Current(c).User
	if e := s.ConfirmPassword(s.ClientIP(c), u, p.OldPassword); e != nil {
		s.audit(c, "password", false, 1003)
		response.FailError(c, 1003, e)
		return
	}
	h, e := bcrypt.GenerateFromPassword([]byte(p.NewPassword), bcrypt.DefaultCost)
	if e == nil {
		e = s.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&u).Updates(map[string]any{"password_hash": string(h), "auth_version": gorm.Expr("auth_version + 1")}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ?", u.ID).Delete(&store.APIToken{}).Error; err != nil {
				return err
			}
			return tx.Where("user_id = ?", u.ID).Delete(&store.AuthSession{}).Error
		})
	}
	if e != nil {
		response.Fail(c, 5000, "")
		return
	}
	s.cookie(c, "panel_token", "", -1)
	s.entryCookie(c, "", -1)
	s.audit(c, "password", true, 0)
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"loginUrl": "/" + s.cfg.Current().Entry})
}

// Audit 记录已注册模块的写操作；记录路由模板及处理器确认的资源标识，不采集查询串、正文和实际文件路径。
func (s *Service) Audit(module string) gin.HandlerFunc {
	record := s.auditModule(module)
	return func(c *gin.Context) {
		if Current(c).User.ID != 0 && !RequireModule(c, module) {
			return
		}
		record(c)
	}
}

// AuditTask 记录已经由任务来源模块授权的操作。
func (s *Service) AuditTask() gin.HandlerFunc { return s.auditModule("task") }

func (s *Service) auditModule(module string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		method := c.Request.Method
		if c.GetBool("panel.taskSubmitted") || c.GetBool("panel.auditRecorded") {
			return
		}
		if (method == "GET" && !strings.HasSuffix(c.FullPath(), "/download")) || method == "HEAD" || method == "OPTIONS" {
			return
		}
		session := Current(c)
		var username *string
		if session.User.ID != 0 {
			username = &session.User.Username
		}
		code := 0
		if v, ok := c.Get("panel.errorCode"); ok {
			code = v.(int)
		}
		action := c.GetString("panel.auditAction")
		if action == "" {
			action = method
		}
		auditModule, target, skip := classifyAudit(c, module, method, action, c.GetString("panel.auditName"))
		if skip {
			return
		}
		event, _ := c.Get("panel.auditEvent")
		if detail, ok := event.(localize.Event); ok {
			target = localize.Encode(detail)
		}
		if value, exists := c.Get("panel.auditDetails"); exists {
			target = localize.AppendDetails(target, value.([]localize.Event))
		}
		if value := c.GetString("panel.auditModule"); value != "" {
			auditModule = value
		}
		_ = s.db.Create(&store.OpLog{Username: username, IP: s.ClientIP(c), Module: auditModule, Action: action, Target: target, ResourceID: c.GetString("panel.auditResource"), Phase: "completed", Success: c.Writer.Status() < 400, ErrorCode: code, CreatedAt: s.now().UTC()}).Error
		c.Set("panel.auditRecorded", true)
	}
}
