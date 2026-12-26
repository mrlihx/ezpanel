package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

const (
	gdriveOAuthCallbackPath = auth.GDriveOAuthCallbackPath
	gdriveOAuthStateTTL     = 10 * time.Minute
	gdriveOAuthGrantTTL     = 15 * time.Minute
)

type gdriveOAuthState struct {
	UserID    uint
	RelayURL  string
	ExpiresAt time.Time
}

type gdriveOAuthGrant struct {
	UserID       uint
	RelayURL     string
	RefreshToken string
	Email        string
	ExpiresAt    time.Time
}

type gdriveOAuthStore struct {
	mu     sync.Mutex
	states map[string]gdriveOAuthState
	grants map[string]gdriveOAuthGrant
}

func newGDriveOAuthStore() *gdriveOAuthStore {
	return &gdriveOAuthStore{
		states: map[string]gdriveOAuthState{},
		grants: map[string]gdriveOAuthGrant{},
	}
}

func gdriveRandomToken(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *gdriveOAuthStore) pruneLocked(now time.Time) {
	for k, v := range s.states {
		if now.After(v.ExpiresAt) {
			delete(s.states, k)
		}
	}
	for k, v := range s.grants {
		if now.After(v.ExpiresAt) {
			delete(s.grants, k)
		}
	}
}

func (s *gdriveOAuthStore) putState(st gdriveOAuthState) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.pruneLocked(now)
	if len(s.states) >= 64 {
		clear(s.states)
	}
	id := gdriveRandomToken(24)
	st.ExpiresAt = now.Add(gdriveOAuthStateTTL)
	s.states[id] = st
	return id
}

func (s *gdriveOAuthStore) takeState(id string, userID uint) (gdriveOAuthState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.pruneLocked(now)
	st, ok := s.states[id]
	if !ok {
		return gdriveOAuthState{}, false
	}
	delete(s.states, id)
	if (userID != 0 && st.UserID != userID) || now.After(st.ExpiresAt) {
		return gdriveOAuthState{}, false
	}
	return st, true
}

func (s *gdriveOAuthStore) putGrant(g gdriveOAuthGrant) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.pruneLocked(now)
	if len(s.grants) >= 64 {
		clear(s.grants)
	}
	id := gdriveRandomToken(24)
	g.ExpiresAt = now.Add(gdriveOAuthGrantTTL)
	s.grants[id] = g
	return id
}

func (s *gdriveOAuthStore) peekGrant(id string) (gdriveOAuthGrant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.pruneLocked(now)
	g, ok := s.grants[id]
	if !ok || now.After(g.ExpiresAt) {
		return gdriveOAuthGrant{}, false
	}
	return g, true
}

func (s *gdriveOAuthStore) deleteGrant(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.grants, id)
}

func (m *Module) gdriveRequestOrigin(c *gin.Context) string {
	if m.auth != nil {
		return strings.TrimRight(m.auth.RequestOrigin(c).String(), "/")
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

func (m *Module) startGDriveOAuth(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	relay := gdriveRelayBaseURL()
	if relay == "" {
		response.FailEvent(c, response.Invalid, "backup.gdrive.credentials_required")
		return
	}
	redirectURI := m.gdriveRequestOrigin(c) + gdriveOAuthCallbackPath
	state := m.channels.oauth.putState(gdriveOAuthState{
		UserID:   auth.Current(c).User.ID,
		RelayURL: relay,
	})
	params := url.Values{
		"return_to": {redirectURI},
		"state":     {state},
	}
	response.OK(c, gin.H{
		"authUrl": relay + "/gdrive/start?" + params.Encode(),
	})
}

func (m *Module) gdriveOAuthCallback(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	locale := localize.FromRequest(c.Request)
	renderResult := func(ok bool, grantID, email, errMsg string) {
		payload, _ := json.Marshal(map[string]any{
			"type":    "ezpanel-gdrive-oauth",
			"ok":      ok,
			"grantId": grantID,
			"email":   email,
			"error":   errMsg,
		})
		title := locale.Render(localize.New("backup.gdrive.oauth_success_title"))
		desc := locale.Render(localize.New("backup.gdrive.oauth_success_desc"))
		if !ok {
			title = locale.Render(localize.New("backup.gdrive.oauth_failed_title"))
			desc = errMsg
		}
		page := fmt.Sprintf(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>%s</title>
<style>body{font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;display:grid;place-items:center;min-height:100vh;margin:0;background:#f5f5f7;color:#1f2329}
.box{background:#fff;border:1px solid #e5e6eb;border-radius:10px;padding:24px 28px;max-width:420px;text-align:center}
h2{margin:0 0 8px;font-size:16px}p{margin:0;color:#4e5969;word-break:break-word}</style></head>
<body><div class="box"><h2>%s</h2><p>%s</p></div>
<script>(function(){var d=%s;try{if(window.opener){window.opener.postMessage(d,window.location.origin);if(d.ok)window.close();}}catch(e){}})();</script>
</body></html>`, html.EscapeString(title), html.EscapeString(title), html.EscapeString(desc), string(payload))
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
	}

	// 跨站 302 回调时浏览器不会携带 SameSite=Strict 会话 Cookie；
	// 安全性由管理员在 /oauth/start 签发的 192-bit 一次性 state 令牌保障，且最终保存渠道仍需管理员会话。
	var sessionUserID uint
	if session := auth.Current(c); session.IsAdminSession() {
		sessionUserID = session.User.ID
	}
	if oauthErr := strings.TrimSpace(c.Query("error")); oauthErr != "" {
		renderResult(false, "", "", locale.Render(localize.New("backup.gdrive.api_error", oauthErr)))
		return
	}
	ticket := strings.TrimSpace(c.Query("ticket"))
	stateID := strings.TrimSpace(c.Query("state"))
	if ticket == "" || stateID == "" {
		renderResult(false, "", "", locale.Render(localize.New("backup.gdrive.oauth_state_invalid")))
		return
	}
	st, ok := m.channels.oauth.takeState(stateID, sessionUserID)
	if !ok || st.RelayURL == "" {
		renderResult(false, "", "", locale.Render(localize.New("backup.gdrive.oauth_state_invalid")))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	client := webDAVClient
	if m.channels.webDAVClient != nil {
		client = m.channels.webDAVClient
	}

	claimBody, _ := json.Marshal(map[string]string{"ticket": ticket})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, st.RelayURL+"/gdrive/claim", bytes.NewReader(claimBody))
	if err != nil {
		renderResult(false, "", "", err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		renderResult(false, "", "", locale.Render(localize.New("backup.gdrive.auth_failed", err.Error())))
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		renderResult(false, "", "", locale.Render(localize.New("backup.gdrive.api_error", gdriveAPIError(res.StatusCode, raw).Error())))
		return
	}
	var claimResp struct {
		RefreshToken string `json:"refresh_token"`
		Email        string `json:"email"`
	}
	if err := json.Unmarshal(raw, &claimResp); err != nil || claimResp.RefreshToken == "" {
		renderResult(false, "", "", locale.Render(localize.New("backup.gdrive.refresh_token_missing")))
		return
	}
	grantID := m.channels.oauth.putGrant(gdriveOAuthGrant{
		UserID:       st.UserID,
		RelayURL:     st.RelayURL,
		RefreshToken: claimResp.RefreshToken,
		Email:        strings.TrimSpace(claimResp.Email),
	})
	renderResult(true, grantID, strings.TrimSpace(claimResp.Email), "")
}
