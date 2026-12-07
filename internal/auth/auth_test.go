package auth

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Service, config.Config) {
	t.Helper()
	cfg, e := config.New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	cfg.PublicURL = "https://panel.example"
	db, e := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if e != nil {
		t.Fatal(e)
	}
	h, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	db.Create(&store.User{Username: "admin", PasswordHash: string(h), AuthVersion: 1})
	s, e := New(db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	return s, cfg
}
func TestPasswordBoundary(t *testing.T) {
	for _, p := range []string{"12345678", "abcdefgh", "a1短", "a1" + strings.Repeat("中", 24)} {
		if ValidatePassword(p) == nil {
			t.Errorf("accepted %q", p)
		}
	}
	for _, p := range []string{"password123", "a1" + strings.Repeat("中", 23)} {
		if e := ValidatePassword(p); e != nil {
			t.Fatal(e)
		}
	}
}
func TestSessionClaimsAndRevocation(t *testing.T) {
	s, _ := fixture(t)
	var u store.User
	s.db.First(&u)
	token, e := s.Issue(u)
	if e != nil {
		t.Fatal(e)
	}
	session, e := s.CheckSession(token)
	if e != nil {
		t.Fatal(e)
	}
	if session.User.Username != "admin" {
		t.Fatal(session)
	}
	for _, mutate := range []func(*Claims){func(c *Claims) { c.ExpiresAt = nil }, func(c *Claims) { c.Issuer = "other" }, func(c *Claims) { c.Audience = []string{"entry"} }, func(c *Claims) { c.Purpose = "entry" }, func(c *Claims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute)) }} {
		c := s.claims(u)
		mutate(&c)
		bad, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.key)
		if _, e := s.CheckSession(bad); e == nil {
			t.Fatal("invalid claims accepted")
		}
	}
	bad, _ := jwt.NewWithClaims(jwt.SigningMethodHS384, s.claims(u)).SignedString(s.key)
	if _, e := s.CheckSession(bad); e == nil {
		t.Fatal("algorithm accepted")
	}
	s.db.Model(&u).Update("auth_version", 2)
	if _, e := s.CheckSession(token); e == nil {
		t.Fatal("old session accepted")
	}
}
func TestEntryCookie(t *testing.T) {
	s, cfg := fixture(t)
	r := gin.New()
	r.Use(s.EntryGuard())
	r.GET("/", func(c *gin.Context) { c.Status(200) })
	r.GET("/login", func(c *gin.Context) { c.Status(200) })
	request := func(path, cookie string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		q := httptest.NewRequest("GET", path, nil)
		if cookie != "" {
			q.Header.Set("Cookie", cookie)
		}
		r.ServeHTTP(w, q)
		return w
	}
	if w := request("/", ""); w.Code != 404 || w.Body.Len() != 0 {
		t.Fatal(w)
	}
	w := request("/"+cfg.Entry, "")
	if w.Code != 302 {
		t.Fatal(w)
	}
	ck := w.Result().Cookies()[0]
	if !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" {
		t.Fatal(ck)
	}
	if request("/", ck.String()).Code != 200 {
		t.Fatal("entry denied")
	}
	if w := request("/"+cfg.Entry, ck.String()); w.Code != 302 || w.Header().Get("Location") != "/" {
		t.Fatalf("entry with valid cookie should redirect to /: code=%d loc=%s", w.Code, w.Header().Get("Location"))
	}
	// Logged-in session visiting panel entry should redirect to /
	var u store.User
	s.db.First(&u)
	tok, err := s.Issue(u)
	if err != nil {
		t.Fatal(err)
	}
	if w := request("/"+cfg.Entry, "panel_session="+tok); w.Code != 302 || w.Header().Get("Location") != "/" {
		t.Fatalf("logged-in entry visit should redirect to /: code=%d loc=%s", w.Code, w.Header().Get("Location"))
	}
	if request("/", "panel_entry="+ck.Value+"x").Code != 404 {
		t.Fatal("tamper accepted")
	}
	s.cfg.Entry = "newentry"
	if request("/", ck.String()).Code != 404 {
		t.Fatal("old entry accepted")
	}
	s.cfg.Entry = "login"
	w = request("/login", "")
	if w.Code != 302 || request("/login", w.Result().Cookies()[0].String()).Code != 200 {
		t.Fatal("login as configured entry did not open the login page")
	}
}
func TestOriginAndProxy(t *testing.T) {
	s, _ := fixture(t)
	for _, tt := range []struct {
		host, origin, remote, forward string
		want                          int
	}{{"panel.example", "https://panel.example", "127.0.0.1:4", "", 200}, {"evil.example", "https://evil.example", "127.0.0.1:4", "", 404}, {"panel.example", "https://evil.example", "127.0.0.1:4", "", 403}, {"internal", "https://panel.example", "127.0.0.1:4", "panel.example", 404}} {
		r := gin.New()
		r.Use(s.SourceGuard())
		r.POST("/", func(c *gin.Context) { c.Status(200) })
		w := httptest.NewRecorder()
		q := httptest.NewRequest("POST", "/", nil)
		q.TLS = &tls.ConnectionState{}
		q.Host = tt.host
		q.RemoteAddr = tt.remote
		q.Header.Set("Origin", tt.origin)
		q.Header.Set("X-Panel-Request", "1")
		q.Header.Set("X-Forwarded-Host", tt.forward)
		r.ServeHTTP(w, q)
		if w.Code != tt.want {
			t.Fatalf("%+v: %d", tt, w.Code)
		}
	}
}

func TestDirectIPSourceGuard(t *testing.T) {
	s, cfg := fixture(t)
	cfg.PublicURL = ""
	cfg.Port = 18080
	const direct = "http://192.0.2.10:18080"
	for _, test := range []struct {
		listen, host, origin string
		want                 int
	}{
		{"0.0.0.0", direct, direct, 200},
		{"0.0.0.0", direct, "http://192.0.2.11:18080", 403},
		{"0.0.0.0", "http://192.0.2.10:18081", "http://192.0.2.10:18081", 404},
		{"0.0.0.0", "http://unbound.example:18080", "http://unbound.example:18080", 404},
		{"127.0.0.1", direct, direct, 404},
		{"127.0.0.1", "http://127.0.0.1:18080", "http://127.0.0.1:18080", 200},
	} {
		cfg.ListenAddr = test.listen
		s.cfg = cfg
		r := gin.New()
		r.Use(s.SourceGuard())
		r.POST("/", func(c *gin.Context) { c.Status(200) })
		q := httptest.NewRequest("POST", test.host+"/", nil)
		q.Header.Set("Origin", test.origin)
		q.Header.Set("X-Panel-Request", "1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		if w.Code != test.want {
			t.Fatalf("%+v: %d", test, w.Code)
		}
	}
}
func TestSharedPasswordLock(t *testing.T) {
	s, cfg := fixture(t)
	var u store.User
	s.db.First(&u)
	const ip = "127.0.0.1"
	now := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return now }
	for range 4 {
		if err := s.ConfirmPassword(ip, u, "wrong"); !errors.Is(err, ErrCredentials) {
			t.Fatalf("expected invalid credentials, got %v", err)
		}
	}
	if err := s.ConfirmPassword(ip, u, "wrong"); !errors.Is(err, ErrLocked) {
		t.Fatalf("fifth failure did not lock: %v", err)
	}
	restarted, err := New(s.db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	restarted.now = s.now
	now = now.Add(59 * time.Minute)
	if err := restarted.ConfirmPassword(ip, u, "password123"); !errors.Is(err, ErrLocked) {
		t.Fatalf("correct password bypassed the persisted lock: %v", err)
	}
	if err := restarted.ConfirmPassword("127.0.0.2", u, "password123"); err != nil {
		t.Fatalf("lock leaked to another IP: %v", err)
	}
	now = now.Add(time.Minute)
	if err := restarted.ConfirmPassword(ip, u, "password123"); err != nil {
		t.Fatalf("still locked after an hour: %v", err)
	}
}
func TestTrustedProxyAndWebSocket(t *testing.T) {
	s, cfg := fixture(t)
	cfg.TrustedProxies = []string{"127.0.0.1"}
	s, _ = New(s.db, cfg)
	r := gin.New()
	r.Use(s.SourceGuard())
	r.GET("/ws/test", func(c *gin.Context) { c.String(200, s.ClientIP(c)) })
	for _, tt := range []struct {
		remote, origin, forwardIP string
		want                      int
		ip                        string
	}{{"127.0.0.1:4", "https://panel.example", "198.51.100.8", 200, "198.51.100.8"}, {"127.0.0.1:4", "", "198.51.100.8", 403, ""}, {"192.0.2.1:4", "https://panel.example", "198.51.100.8", 404, ""}} {
		q := httptest.NewRequest("GET", "http://internal/ws/test", nil)
		q.RemoteAddr = tt.remote
		q.Header.Set("X-Forwarded-Host", "panel.example")
		q.Header.Set("X-Forwarded-Proto", "https")
		q.Header.Set("X-Forwarded-For", tt.forwardIP)
		q.Header.Set("Origin", tt.origin)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		if w.Code != tt.want || (tt.ip != "" && w.Body.String() != tt.ip) {
			t.Fatal(tt, w.Code, w.Body.String())
		}
	}
}
func TestExpiredEntryAndTokenPurpose(t *testing.T) {
	s, _ := fixture(t)
	s.now = func() time.Time { return time.Now().Add(-13 * time.Hour) }
	r := gin.New()
	r.Use(s.EntryGuard())
	r.GET("/", func(c *gin.Context) { c.Status(200) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/"+s.cfg.Entry, nil))
	cookie := w.Result().Cookies()[0]
	s.now = time.Now
	q := httptest.NewRequest("GET", "/", nil)
	q.AddCookie(cookie)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, q)
	if w.Code != 404 {
		t.Fatal("expired entry")
	}
	if _, e := s.CheckSession(cookie.Value); e == nil {
		t.Fatal("entry accepted as jwt")
	}
	var u store.User
	s.db.First(&u)
	token, _ := s.Issue(u)
	q = httptest.NewRequest("GET", "/", nil)
	q.AddCookie(&http.Cookie{Name: "panel_entry", Value: token})
	w = httptest.NewRecorder()
	r.ServeHTTP(w, q)
	if w.Code != 404 {
		t.Fatal("jwt accepted as entry")
	}
}

func TestSevenDayIdleSession(t *testing.T) {
	s, _ := fixture(t)
	s.cfg.IdleMinutes = 168 * 60
	now := time.Now().UTC().Truncate(time.Second)
	s.now = func() time.Time { return now }
	var user store.User
	s.db.First(&user)
	token, err := s.Issue(user)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(167 * time.Hour)
	if _, err = s.CheckSession(token); err != nil {
		t.Fatal("168小时以内不应因令牌提前过期", err)
	}
	if !s.Touch(token) {
		t.Fatal("会话活动未延长空闲时间")
	}
	now = now.Add(167 * time.Hour)
	if _, err = s.CheckSession(token); err != nil {
		t.Fatal("有效活动后仍应保持会话", err)
	}
	now = now.Add(time.Hour)
	if _, err = s.CheckSession(token); err == nil {
		t.Fatal("达到168小时空闲应退出")
	}
}

func TestSourceGuardAllowsPluginWebhook(t *testing.T) {
	s, cfg := fixture(t)
	r := gin.New()
	r.Use(s.EntryGuard())
	r.Use(s.SourceGuard())
	r.POST("/plugin-webhooks/:id/:job", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/api/settings", func(c *gin.Context) { c.Status(http.StatusOK) })

	q := httptest.NewRequest(http.MethodPost, "/plugin-webhooks/demo/sync", nil)
	q.Host = "panel.example"
	q.TLS = &tls.ConnectionState{}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, q)
	if w.Code != http.StatusOK {
		t.Fatalf("expected plugin webhook to bypass SourceGuard X-Panel-Request check, got %d (%s)", w.Code, w.Body.String())
	}

	r.GET("/"+cfg.Entry, s.EntryGuard(), func(c *gin.Context) { c.Status(http.StatusOK) })
	entryReq := httptest.NewRequest(http.MethodGet, "/"+cfg.Entry, nil)
	entryReq.Host = "panel.example"
	entryReq.TLS = &tls.ConnectionState{}
	entryW := httptest.NewRecorder()
	r.ServeHTTP(entryW, entryReq)
	entryCookie := entryW.Result().Cookies()[0]

	q2 := httptest.NewRequest(http.MethodPost, "/api/settings", nil)
	q2.Host = "panel.example"
	q2.TLS = &tls.ConnectionState{}
	q2.AddCookie(entryCookie)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, q2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("expected /api/settings without X-Panel-Request to be forbidden, got %d", w2.Code)
	}
}

type mockAlertSender struct {
	mu      sync.Mutex
	notices []struct {
		eventKey string
		title    string
		message  string
	}
	ch chan struct{}
}

func newMockAlertSender() *mockAlertSender {
	return &mockAlertSender{ch: make(chan struct{}, 10)}
}

func (m *mockAlertSender) SendSystemNotice(_ context.Context, eventKey string, _ []string, title, message string) error {
	m.mu.Lock()
	m.notices = append(m.notices, struct {
		eventKey string
		title    string
		message  string
	}{eventKey: eventKey, title: title, message: message})
	m.mu.Unlock()
	select {
	case m.ch <- struct{}{}:
	default:
	}
	return nil
}

func setupAuthRouter(s *Service) *gin.Engine {
	r := gin.New()
	r.Use(s.EntryGuard())
	r.Use(func(c *gin.Context) {
		p := c.Request.URL.Path
		if (p == "/api" || strings.HasPrefix(p, "/api/")) && p != "/api/auth/login" && p != "/api/auth/branding" {
			s.Auth()(c)
			if c.IsAborted() {
				return
			}
		}
	}, s.SourceGuard())
	s.Routes(r.Group(""))
	r.GET("/api/website/list", s.Audit("website"), func(c *gin.Context) { c.JSON(200, gin.H{"code": 0}) })
	r.POST("/api/website/create", s.Audit("website"), func(c *gin.Context) { c.JSON(200, gin.H{"code": 0}) })
	r.GET("/api/database/list", s.Audit("database"), func(c *gin.Context) { c.JSON(200, gin.H{"code": 0}) })
	r.GET("/api/sysinfo/status", s.Audit("sysinfo"), func(c *gin.Context) { c.JSON(200, gin.H{"code": 0}) })
	return r
}

func doAuthJSON(r *gin.Engine, method, path string, body any, cookie, bearer string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	q := httptest.NewRequest(method, path, &buf)
	q.Host = "panel.example"
	q.TLS = &tls.ConnectionState{}
	q.RemoteAddr = "198.51.100.10:12345"
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		q.Header.Set("Cookie", cookie)
		q.Header.Set("Origin", "https://panel.example")
		q.Header.Set("X-Panel-Request", "1")
	}
	if bearer != "" {
		q.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, q)
	return w
}

func TestMultiUserRBACAndAudit(t *testing.T) {
	s, _ := fixture(t)
	var admin store.User
	s.db.First(&admin)
	adminToken, err := s.Issue(admin)
	if err != nil {
		t.Fatal(err)
	}
	adminCookie := "panel_token=" + adminToken
	r := setupAuthRouter(s)

	// List users: should auto-mark first user as isSystem
	w := doAuthJSON(r, http.MethodGet, "/api/auth/users", nil, adminCookie, "")
	if w.Code != 200 {
		t.Fatalf("list users failed: %d %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data []userDTO `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil || len(listResp.Data) != 1 || !listResp.Data[0].IsSystem || !listResp.Data[0].Enabled {
		t.Fatalf("unexpected users list: %+v", listResp)
	}
	sysID := listResp.Data[0].ID

	// Create normal user (explicit role "user") and default role user (defaults to "user")
	w = doAuthJSON(r, http.MethodPost, "/api/auth/users", map[string]any{
		"username": "ops_user",
		"password": "Password123",
		"role":     "user",
	}, adminCookie, "")
	if w.Code != 200 {
		t.Fatalf("create user failed: %d %s", w.Code, w.Body.String())
	}
	var opsResp struct {
		Data userDTO `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &opsResp)
	opsID := opsResp.Data.ID
	if opsResp.Data.Role != "user" {
		t.Fatalf("expected role user, got %q", opsResp.Data.Role)
	}

	w = doAuthJSON(r, http.MethodPost, "/api/auth/users", map[string]any{
		"username": "default_user",
		"password": "Password123",
	}, adminCookie, "")
	if w.Code != 200 {
		t.Fatalf("create default role user failed: %d %s", w.Code, w.Body.String())
	}
	var defResp struct {
		Data userDTO `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &defResp)
	if defResp.Data.Role != "user" {
		t.Fatalf("expected default role user, got %q", defResp.Data.Role)
	}
	var defaultUser store.User
	if err := s.db.First(&defaultUser, defResp.Data.ID).Error; err != nil || defaultUser.Permissions != "" {
		t.Fatalf("expected no assigned modules, got %q (%v)", defaultUser.Permissions, err)
	}

	// Legacy roles in DB normalize to "user"
	if got := effectiveRole(store.User{Role: "operator"}); got != "user" {
		t.Fatalf("expected legacy operator to normalize to user, got %q", got)
	}
	if got := effectiveRole(store.User{Role: "viewer"}); got != "user" {
		t.Fatalf("expected legacy viewer to normalize to user, got %q", got)
	}

	// System user permissions/status/delete must be forbidden
	if w := doAuthJSON(r, http.MethodPut, fmt.Sprintf("/api/auth/users/%d/permissions", sysID), map[string]any{"role": "user", "permissions": "website"}, adminCookie, ""); w.Code != 403 {
		t.Fatalf("expected 403 modifying system user permissions, got %d", w.Code)
	}
	if w := doAuthJSON(r, http.MethodPut, fmt.Sprintf("/api/auth/users/%d/status", sysID), map[string]any{"enabled": false}, adminCookie, ""); w.Code != 403 {
		t.Fatalf("expected 403 disabling system user, got %d", w.Code)
	}
	if w := doAuthJSON(r, http.MethodDelete, fmt.Sprintf("/api/auth/users/%d", sysID), nil, adminCookie, ""); w.Code != 403 {
		t.Fatalf("expected 403 deleting system user, got %d", w.Code)
	}

	// Update user permissions to website only
	if w := doAuthJSON(r, http.MethodPut, fmt.Sprintf("/api/auth/users/%d/permissions", opsID), map[string]any{"role": "user", "permissions": "website"}, adminCookie, ""); w.Code != 200 {
		t.Fatalf("update user permissions failed: %d %s", w.Code, w.Body.String())
	}

	var opsUser store.User
	s.db.Where("username = ?", "ops_user").First(&opsUser)
	opsTok, _ := s.Issue(opsUser)

	// Non-admin cannot list users
	if w := doAuthJSON(r, http.MethodGet, "/api/auth/users", nil, "panel_token="+opsTok, ""); w.Code != 403 {
		t.Fatalf("expected 403 for user listing users, got %d", w.Code)
	}

	// Normal user can access website & sysinfo, but not database
	if w := doAuthJSON(r, http.MethodGet, "/api/website/list", nil, "panel_token="+opsTok, ""); w.Code != 200 {
		t.Fatalf("user website GET failed: %d", w.Code)
	}
	if w := doAuthJSON(r, http.MethodPost, "/api/website/create", nil, "panel_token="+opsTok, ""); w.Code != 200 {
		t.Fatalf("user website POST failed: %d", w.Code)
	}
	if w := doAuthJSON(r, http.MethodGet, "/api/sysinfo/status", nil, "panel_token="+opsTok, ""); w.Code != 200 {
		t.Fatalf("user sysinfo GET failed: %d", w.Code)
	}
	if w := doAuthJSON(r, http.MethodGet, "/api/database/list", nil, "panel_token="+opsTok, ""); w.Code != 403 {
		t.Fatalf("user database GET should be 403, got %d", w.Code)
	}

	// Disable user: existing session immediately invalidated
	if w := doAuthJSON(r, http.MethodPut, fmt.Sprintf("/api/auth/users/%d/status", opsID), map[string]any{"enabled": false}, adminCookie, ""); w.Code != 200 {
		t.Fatalf("disable user failed: %d", w.Code)
	}
	if _, err := s.CheckSession(opsTok); err == nil {
		t.Fatal("disabled user session should be rejected by CheckSession")
	}
	if w := doAuthJSON(r, http.MethodGet, "/api/website/list", nil, "panel_token="+opsTok, ""); w.Code != 404 && w.Code != 401 {
		t.Fatalf("disabled user session should be rejected, got %d", w.Code)
	}

	// Delete user
	if w := doAuthJSON(r, http.MethodDelete, fmt.Sprintf("/api/auth/users/%d", opsID), nil, adminCookie, ""); w.Code != 200 {
		t.Fatalf("delete user failed: %d", w.Code)
	}
}

func TestAPITokensAndBearerAuth(t *testing.T) {
	s, _ := fixture(t)
	var admin store.User
	s.db.First(&admin)
	adminTok, _ := s.Issue(admin)
	adminCookie := "panel_token=" + adminTok
	r := setupAuthRouter(s)

	// Create token scoped to website
	w := doAuthJSON(r, http.MethodPost, "/api/auth/tokens", map[string]any{
		"name":          "CI Deploy",
		"scopes":        "website",
		"expiresInDays": 30,
	}, adminCookie, "")
	if w.Code != 200 {
		t.Fatalf("create token failed: %d %s", w.Code, w.Body.String())
	}
	var createResp struct {
		Data struct {
			Token string      `json:"token"`
			Item  apiTokenDTO `json:"item"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil || !strings.HasPrefix(createResp.Data.Token, "ezp_") {
		t.Fatalf("invalid token response: %s", w.Body.String())
	}
	plain := createResp.Data.Token
	tokenID := createResp.Data.Item.ID
	if w := doAuthJSON(r, http.MethodGet, "/api/auth/tokens", nil, "", plain); w.Code != http.StatusForbidden {
		t.Fatalf("token management requires interactive login: %d", w.Code)
	}
	for _, scopes := range []string{"", "website,*", "unknown-module"} {
		if w := doAuthJSON(r, http.MethodPost, "/api/auth/tokens", map[string]any{"name": "API integration", "scopes": scopes}, adminCookie, ""); w.Code != http.StatusBadRequest {
			t.Errorf("unexpected status for scopes %q: %d", scopes, w.Code)
		}
	}

	// Bearer token works without X-Panel-Request or Origin or panel_entry cookie
	if w := doAuthJSON(r, http.MethodPost, "/api/website/create", nil, "", plain); w.Code != 200 {
		t.Fatalf("bearer POST /api/website/create failed: %d %s", w.Code, w.Body.String())
	}
	// Bearer token blocked from out-of-scope module
	if w := doAuthJSON(r, http.MethodGet, "/api/database/list", nil, "", plain); w.Code != 403 {
		t.Fatalf("bearer out-of-scope should be 403, got %d", w.Code)
	}

	// Revoke token
	if w := doAuthJSON(r, http.MethodDelete, "/api/auth/tokens/"+tokenID, nil, adminCookie, ""); w.Code != 200 {
		t.Fatalf("delete token failed: %d", w.Code)
	}
	if _, err := s.CheckAPIToken(plain); err == nil {
		t.Fatal("revoked bearer token should be rejected by CheckAPIToken")
	}
	if w := doAuthJSON(r, http.MethodPost, "/api/website/create", nil, "", plain); w.Code != 404 && w.Code != 401 {
		t.Fatalf("revoked bearer token should be rejected, got %d", w.Code)
	}
}

func TestLoginAnomalyAlerts(t *testing.T) {
	s, cfg := fixture(t)
	sender := newMockAlertSender()
	s.SetAlertSender(sender)
	r := setupAuthRouter(s)

	// Obtain entry cookie first
	entryReq := httptest.NewRequest(http.MethodGet, "/"+cfg.Entry, nil)
	entryReq.Host = "panel.example"
	entryReq.TLS = &tls.ConnectionState{}
	entryW := httptest.NewRecorder()
	r.ServeHTTP(entryW, entryReq)
	entryCookie := entryW.Result().Cookies()[0].String()

	loginFromIP := func(ip, password string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(map[string]string{"username": "admin", "password": password})
		q := httptest.NewRequest(http.MethodPost, "/api/auth/login", &buf)
		q.Host = "panel.example"
		q.TLS = &tls.ConnectionState{}
		q.RemoteAddr = ip + ":12345"
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Cookie", entryCookie)
		q.Header.Set("Origin", "https://panel.example")
		q.Header.Set("X-Panel-Request", "1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		return w
	}

	// First login from IP 1: no new-IP alert
	if w := loginFromIP("198.51.100.1", "password123"); w.Code != 200 {
		t.Fatalf("first login failed: %d %s", w.Code, w.Body.String())
	}

	// Second login from IP 2: triggers new-IP alert
	if w := loginFromIP("198.51.100.2", "password123"); w.Code != 200 {
		t.Fatalf("second login failed: %d %s", w.Code, w.Body.String())
	}
	select {
	case <-sender.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("expected new-IP login alert")
	}

	// 5 failed logins from IP 3: triggers lock alert
	for range 5 {
		_ = loginFromIP("198.51.100.3", "wrongpass123")
	}
	select {
	case <-sender.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("expected login lock alert")
	}

	sender.mu.Lock()
	defer sender.mu.Unlock()
	if len(sender.notices) < 2 {
		t.Fatalf("expected at least 2 alerts, got %d: %+v", len(sender.notices), sender.notices)
	}
}
