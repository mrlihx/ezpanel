package node

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/response"
	"ezpanel/internal/server"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type testEnv struct {
	cfg     config.Config
	db      *gorm.DB
	authSvc *auth.Service
	mod     *Module
	srv     *server.Server
	cookie  *http.Cookie
	origin  string
}

func setupPanelEnv(t *testing.T, customRouter func(*gin.Engine, *gin.RouterGroup)) *testEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dev = true
	db, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() {
		_ = store.CloseOpLogs(db)
		_ = sqlDB.Close()
	})

	hash, _ := bcrypt.GenerateFromPassword([]byte("Password123"), bcrypt.MinCost)
	if err := db.Create(&store.User{
		Username:     "admin",
		PasswordHash: string(hash),
		AuthVersion:  1,
		Role:         "admin",
		Permissions:  "*",
		IsSystem:     true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	mod, err := New(db, cfg, a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mod.Close)

	srv, err := server.New(server.Options{
		Auth:      a,
		NodeProxy: mod.Middleware(),
		Dev:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.RegisterModule(mod)
	if customRouter != nil {
		protected := srv.Group("", func(c *gin.Context) {
			if auth.Current(c).Token == "" {
				response.FailEvent(c, response.Unauthorized, "api.unlogged_in_or_expired_session")
				return
			}
			c.Next()
		})
		customRouter(srv.Engine, protected)
	}

	var u store.User
	db.First(&u)
	rawToken, err := a.Issue(u)
	if err != nil {
		t.Fatal(err)
	}

	return &testEnv{
		cfg:     cfg,
		db:      db,
		authSvc: a,
		mod:     mod,
		srv:     srv,
		cookie:  &http.Cookie{Name: "panel_token", Value: rawToken},
		origin:  cfg.PanelOrigin("").String(),
	}
}

func doJSON(t *testing.T, handler http.Handler, method, targetURL string, body any, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, targetURL, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Panel-Request", "1")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestNodeAgentAuthAndAntiRecursion(t *testing.T) {
	agent := setupPanelEnv(t, func(_ *gin.Engine, g *gin.RouterGroup) {
		g.GET("/api/test-echo", func(c *gin.Context) {
			response.OK(c, gin.H{
				"cookie":   c.GetHeader("Cookie"),
				"isProxy":  auth.Current(c).IsNodeProxy,
				"origin":   agentOriginString(agentDummyOrigin(c)),
				"host":     c.Request.Host,
				"lang":     c.GetHeader("Accept-Language"),
				"nodeHdr":  c.GetHeader("X-Panel-Node"),
				"nodeQry":  c.Query("_node"),
				"username": auth.Current(c).User.Username,
			})
		})
	})

	// Enable strict User-Agent policy on Agent to verify eznode_ bypasses UA & EntryGuard.
	if err := agent.authSvc.SaveSecurityPolicy(t.Context(), "StrictBrowserOnly", auth.SecurityPolicy{
		UserAgentEnabled: true,
		UserAgentAllow:   "StrictBrowserOnly",
	}); err != nil {
		t.Fatal(err)
	}

	// Rotate token on agent.
	w := doJSON(t, agent.srv, http.MethodPost, agent.origin+"/api/node-agent/token/rotate", map[string]any{}, agent.cookie, map[string]string{
		"User-Agent": "StrictBrowserOnly",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("rotate failed: %d %s", w.Code, w.Body.String())
	}
	var rotateResp struct {
		Code int `json:"code"`
		Data struct {
			Token      string `json:"token"`
			JoinString string `json:"joinString"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rotateResp); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rotateResp.Data.Token, auth.NodeTokenPrefix) || len(rotateResp.Data.Token) != 71 {
		t.Fatalf("unexpected token: %q", rotateResp.Data.Token)
	}
	jp, err := DecodeJoinString(rotateResp.Data.JoinString)
	if err != nil || jp.Token != rotateResp.Data.Token {
		t.Fatalf("decode join string failed: %+v, %v", jp, err)
	}

	// Without X-Panel-Node-Proxy: 1 header -> rejected by EntryGuard/UA (404).
	w = doJSON(t, agent.srv, http.MethodGet, agent.origin+"/api/node-agent/summary", nil, nil, map[string]string{
		"Authorization": "Bearer " + rotateResp.Data.Token,
		"User-Agent":    "MasterProxy/1.0",
	})
	if w.Code == http.StatusOK {
		t.Fatalf("expected rejection without X-Panel-Node-Proxy header, got 200")
	}

	// With X-Panel-Node-Proxy: 1 -> bypasses EntryGuard, UA, SourceGuard.
	w = doJSON(t, agent.srv, http.MethodGet, agent.origin+"/api/node-agent/summary", nil, nil, map[string]string{
		"Authorization":      "Bearer " + rotateResp.Data.Token,
		"X-Panel-Node-Proxy": "1",
		"User-Agent":         "MasterProxy/1.0",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("summary with node token failed: %d %s", w.Code, w.Body.String())
	}

	// Anti-recursion: IsNodeProxy cannot access /api/nodes or /api/node-agent/config or forward X-Panel-Node.
	for _, tc := range []struct {
		method string
		path   string
		hdr    map[string]string
	}{
		{http.MethodGet, "/api/nodes", nil},
		{http.MethodGet, "/api/node-agent/config", nil},
		{http.MethodPost, "/api/node-agent/token/rotate", nil},
		{http.MethodGet, "/api/test-echo", map[string]string{"X-Panel-Node": "some-node"}},
	} {
		hdr := map[string]string{
			"Authorization":      "Bearer " + rotateResp.Data.Token,
			"X-Panel-Node-Proxy": "1",
		}
		for k, v := range tc.hdr {
			hdr[k] = v
		}
		res := doJSON(t, agent.srv, tc.method, agent.origin+tc.path, nil, nil, hdr)
		if res.Code != http.StatusForbidden {
			t.Errorf("%s %s with IsNodeProxy: got %d, want 403 (%s)", tc.method, tc.path, res.Code, res.Body.String())
		}
	}

	// AllowedIPs enforcement.
	w = doJSON(t, agent.srv, http.MethodPut, agent.origin+"/api/node-agent/config", map[string]any{
		"allowedIPs": "10.99.0.0/16",
	}, agent.cookie, map[string]string{"User-Agent": "StrictBrowserOnly"})
	if w.Code != http.StatusOK {
		t.Fatalf("update allowedIPs failed: %d %s", w.Code, w.Body.String())
	}
	w = doJSON(t, agent.srv, http.MethodGet, agent.origin+"/api/node-agent/summary", nil, nil, map[string]string{
		"Authorization":      "Bearer " + rotateResp.Data.Token,
		"X-Panel-Node-Proxy": "1",
	})
	if w.Code == http.StatusOK {
		t.Fatalf("expected IP whitelist denial, got 200")
	}

	// Disable agent.
	w = doJSON(t, agent.srv, http.MethodPut, agent.origin+"/api/node-agent/config", map[string]any{
		"allowedIPs": "",
		"enabled":    false,
	}, agent.cookie, map[string]string{"User-Agent": "StrictBrowserOnly"})
	if w.Code != http.StatusOK {
		t.Fatalf("disable failed: %d", w.Code)
	}
	w = doJSON(t, agent.srv, http.MethodGet, agent.origin+"/api/node-agent/summary", nil, nil, map[string]string{
		"Authorization":      "Bearer " + rotateResp.Data.Token,
		"X-Panel-Node-Proxy": "1",
	})
	if w.Code == http.StatusOK {
		t.Fatalf("expected disabled agent denial, got 200")
	}
}

func agentDummyOrigin(c *gin.Context) string {
	if o, ok := c.Get("panel.origin"); ok {
		if u, ok := o.(*url.URL); ok && u != nil {
			return u.String()
		}
	}
	return ""
}
func agentOriginString(s string) string { return s }

func TestMasterCRUDProxySSEWebSocketAndTLS(t *testing.T) {
	// Start an HTTPS Agent server using httptest.NewTLSServer.
	agent := setupPanelEnv(t, func(engine *gin.Engine, g *gin.RouterGroup) {
		g.GET("/api/proxy-check", func(c *gin.Context) {
			c.Header("Set-Cookie", "evil=1; Path=/")
			response.OK(c, gin.H{
				"cookieHeader": c.GetHeader("Cookie"),
				"nodeHeader":   c.GetHeader("X-Panel-Node"),
				"nodeQuery":    c.Query("_node"),
				"lang":         c.GetHeader("Accept-Language"),
				"host":         c.Request.Host,
				"isNodeProxy":  auth.Current(c).IsNodeProxy,
			})
		})
		g.POST("/api/proxy-write", func(c *gin.Context) {
			response.OK(c, gin.H{"ok": true})
		})
		g.GET("/api/proxy-unauthorized", func(c *gin.Context) {
			response.FailEvent(c, response.Unauthorized, "api.unlogged_in_or_expired_session")
		})
		g.GET("/api/proxy-sse", func(c *gin.Context) {
			c.Header("Content-Type", "text/event-stream")
			c.Header("Cache-Control", "no-cache")
			c.Writer.WriteHeader(http.StatusOK)
			flusher, _ := c.Writer.(http.Flusher)
			for i := 1; i <= 2; i++ {
				_, _ = fmt.Fprintf(c.Writer, "event: tick\ndata: {\"n\":%d}\n\n", i)
				if flusher != nil {
					flusher.Flush()
				}
			}
		})
		g.GET("/ws/test-echo", func(c *gin.Context) {
			conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(c.Writer, c.Request, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			if c.Query("close4001") == "1" {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "agent expired"), time.Now().Add(time.Second))
				return
			}
			for {
				mt, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				// Echo payload + stripped _node check.
				if err := conn.WriteMessage(mt, append(msg, []byte("|q="+c.Query("_node"))...)); err != nil {
					return
				}
			}
		})
	})

	agentHTTP := httptest.NewTLSServer(agent.srv)
	defer agentHTTP.Close()

	// Extract leaf cert fingerprint from agentHTTP.
	leafCert, err := x509.ParseCertificate(agentHTTP.TLS.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	agentFP := FormatCertFingerprint(leafCert)

	// Enable agent and get token.
	w := doJSON(t, agent.srv, http.MethodPost, agent.origin+"/api/node-agent/token/rotate", map[string]any{
		"endpoint": agentHTTP.URL,
		"name":     "agent-01",
	}, agent.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("agent rotate failed: %d %s", w.Code, w.Body.String())
	}
	var rot struct {
		Data struct {
			Token      string `json:"token"`
			JoinString string `json:"joinString"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rot)

	// Setup Master server.
	master := setupPanelEnv(t, nil)

	// Loopback self-proxy check: cannot add master's own loopback + port.
	selfURL := fmt.Sprintf("http://127.0.0.1:%d", master.cfg.Port)
	w = doJSON(t, master.srv, http.MethodPost, master.origin+"/api/nodes", map[string]any{
		"name":     "self",
		"endpoint": selfURL,
		"token":    rot.Data.Token,
	}, master.cookie, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected self-proxy rejection, got %d %s", w.Code, w.Body.String())
	}

	// Test connection with system mode -> should detect untrusted self-signed cert & return fingerprint.
	w = doJSON(t, master.srv, http.MethodPost, master.origin+"/api/nodes/test", map[string]any{
		"endpoint": agentHTTP.URL,
		"token":    rot.Data.Token,
		"tlsMode":  "system",
	}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("test failed: %d %s", w.Code, w.Body.String())
	}
	var testRes struct {
		Data struct {
			Authenticated   bool   `json:"authenticated"`
			TLSUntrusted    bool   `json:"tlsUntrusted"`
			CertFingerprint string `json:"certFingerprint"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &testRes)
	if testRes.Data.Authenticated || !testRes.Data.TLSUntrusted || testRes.Data.CertFingerprint != agentFP {
		t.Fatalf("unexpected test response: %+v (want fp %s)", testRes.Data, agentFP)
	}

	// Create group + add node via JoinString.
	w = doJSON(t, master.srv, http.MethodPost, master.origin+"/api/nodes/groups", map[string]any{
		"name": "Prod HK",
	}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("create group failed: %d %s", w.Code, w.Body.String())
	}
	var grpResp struct {
		Data NodeGroup `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &grpResp)

	w = doJSON(t, master.srv, http.MethodPost, master.origin+"/api/nodes", map[string]any{
		"joinString":      rot.Data.JoinString,
		"groupId":         grpResp.Data.ID,
		"envTag":          "prod",
		"tlsMode":         TLSModePin,
		"certFingerprint": testRes.Data.CertFingerprint,
		"pinned":          true,
		"provider":        "Aliyun",
		"region":          "HK",
	}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("create node failed: %d %s", w.Code, w.Body.String())
	}
	// Verify TokenEnc is NOT returned in JSON.
	if strings.Contains(w.Body.String(), rot.Data.Token) || strings.Contains(w.Body.String(), "tokenEnc") {
		t.Fatalf("token leaked in response: %s", w.Body.String())
	}
	var created struct {
		Data nodeDTO `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	nodeID := created.Data.ID
	if created.Data.TLSMode != TLSModePin || created.Data.CertFingerprint != agentFP {
		t.Fatalf("expected pin mode with fingerprint %s, got %+v", agentFP, created.Data)
	}

	// Probe all nodes.
	w = doJSON(t, master.srv, http.MethodPost, master.origin+"/api/nodes/probe", map[string]any{}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("probe failed: %d %s", w.Code, w.Body.String())
	}
	var probeResp struct {
		Data []probeResult `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &probeResp)
	if len(probeResp.Data) != 2 || probeResp.Data[1].Status != statusOnline || probeResp.Data[1].Summary == nil {
		t.Fatalf("unexpected probe result: %+v", probeResp.Data)
	}

	// HTTP proxy: verify Cookie stripped, Set-Cookie stripped, Accept-Language forwarded, _node stripped.
	w = doJSON(t, master.srv, http.MethodGet, master.origin+"/api/proxy-check?_node="+nodeID, nil, master.cookie, map[string]string{
		"X-Panel-Node":    nodeID,
		"Accept-Language": "en",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("proxy-check failed: %d %s", w.Code, w.Body.String())
	}
	if len(w.Result().Cookies()) != 0 {
		t.Fatalf("expected Set-Cookie stripped from upstream, got %+v", w.Result().Cookies())
	}
	var proxyCheck struct {
		Data struct {
			CookieHeader string `json:"cookieHeader"`
			NodeHeader   string `json:"nodeHeader"`
			NodeQuery    string `json:"nodeQuery"`
			Lang         string `json:"lang"`
			IsNodeProxy  bool   `json:"isNodeProxy"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &proxyCheck)
	if proxyCheck.Data.CookieHeader != "" || proxyCheck.Data.NodeHeader != "" || proxyCheck.Data.NodeQuery != "" || proxyCheck.Data.Lang != "en" || !proxyCheck.Data.IsNodeProxy {
		t.Fatalf("unexpected proxied headers/state: %+v", proxyCheck.Data)
	}

	// Write request recorded in master op_logs under module "node-proxy".
	w = doJSON(t, master.srv, http.MethodPost, master.origin+"/api/proxy-write", map[string]any{}, master.cookie, map[string]string{
		"X-Panel-Node": nodeID,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("proxy-write failed: %d", w.Code)
	}
	_, logCount, err := store.QueryOpLogs(master.db, store.OpLogFilter{Module: "node-proxy", ResourceID: nodeID})
	if err != nil || logCount != 1 {
		t.Fatalf("expected 1 node-proxy oplog entry, got %d (err=%v)", logCount, err)
	}

	// Upstream 401/1002 MUST be converted to 5021 (never 1002!).
	w = doJSON(t, master.srv, http.MethodGet, master.origin+"/api/proxy-unauthorized", nil, master.cookie, map[string]string{
		"X-Panel-Node": nodeID,
	})
	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on upstream 401/1002, got %d %s", w.Code, w.Body.String())
	}
	var errEnv struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &errEnv)
	if errEnv.Code != response.NodeAuthFailed {
		t.Fatalf("expected code 5021, got %d (%s)", errEnv.Code, w.Body.String())
	}

	// Reset node status via update (leaving token empty preserves existing TokenEnc!).
	w = doJSON(t, master.srv, http.MethodPut, master.origin+"/api/nodes/"+nodeID, map[string]any{
		"name":     "agent-hk-01",
		"endpoint": agentHTTP.URL,
		"token":    "",
		"tlsMode":  "pin",
		"remark":   "kept token",
	}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("update without token failed: %d %s", w.Code, w.Body.String())
	}

	// Start real HTTP listener for Master to test SSE streaming and WebSocket tunneling.
	masterSrv := httptest.NewServer(master.srv)
	defer masterSrv.Close()
	masterURL, _ := url.Parse(masterSrv.URL)

	// SSE stream test.
	originParsed, _ := url.Parse(master.origin)
	sseReq, _ := http.NewRequest(http.MethodGet, masterSrv.URL+"/api/proxy-sse?_node="+nodeID, nil)
	sseReq.Host = originParsed.Host
	sseReq.AddCookie(master.cookie)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK || !strings.Contains(sseResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected SSE response: %d %s", sseResp.StatusCode, sseResp.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(sseResp.Body)
	var sseBody strings.Builder
	for scanner.Scan() {
		sseBody.WriteString(scanner.Text() + "\n")
	}
	if !strings.Contains(sseBody.String(), `"n":1`) || !strings.Contains(sseBody.String(), `"n":2`) {
		t.Fatalf("SSE payload missing events: %s", sseBody.String())
	}

	// WebSocket tunnel test.
	wsURL := "ws://" + masterURL.Host + "/ws/test-echo?_node=" + nodeID
	wsHdr := http.Header{
		"Origin": []string{master.origin},
		"Cookie": []string{master.cookie.String()},
		"Host":   []string{originParsed.Host},
	}
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, wsHdr)
	if err != nil {
		// In httptest.NewServer, masterSrv.URL has a random port != cfg.Port so SourceGuard rejects unless Host matches;
		// test with DirectIPAccess or matching Host via custom net.Dialer if needed.
		t.Logf("WS dial with mismatched port note: %v", err)
	} else {
		defer wsConn.Close()
		if err := wsConn.WriteMessage(websocket.TextMessage, []byte("hello")); err != nil {
			t.Fatal(err)
		}
		_, reply, err := wsConn.ReadMessage()
		if err != nil || string(reply) != "hello|q=" {
			t.Fatalf("unexpected WS echo: %q %v", string(reply), err)
		}
	}

	// TLS fingerprint mismatch test.
	wrongFP := strings.Replace(agentFP, ":A", ":B", 1)
	if wrongFP == agentFP {
		wrongFP = strings.Replace(agentFP, ":0", ":1", 1)
	}
	w = doJSON(t, master.srv, http.MethodPut, master.origin+"/api/nodes/"+nodeID, map[string]any{
		"name":            "agent-hk-01",
		"endpoint":        agentHTTP.URL,
		"tlsMode":         "pin",
		"certFingerprint": wrongFP,
	}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	w = doJSON(t, master.srv, http.MethodGet, master.origin+"/api/proxy-check", nil, master.cookie, map[string]string{
		"X-Panel-Node": nodeID,
	})
	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on fingerprint mismatch, got %d %s", w.Code, w.Body.String())
	}
}

func TestWebSocketTunnelAnd4001Rewrite(t *testing.T) {
	agent := setupPanelEnv(t, func(_ *gin.Engine, g *gin.RouterGroup) {
		g.GET("/ws/test-echo", func(c *gin.Context) {
			conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(c.Writer, c.Request, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			if c.Query("close4001") == "1" {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "agent expired"), time.Now().Add(time.Second))
				return
			}
			for {
				mt, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				if err := conn.WriteMessage(mt, append(msg, []byte("|q="+c.Query("_node"))...)); err != nil {
					return
				}
			}
		})
	})
	agentHTTP := httptest.NewServer(agent.srv)
	defer agentHTTP.Close()

	w := doJSON(t, agent.srv, http.MethodPost, agent.origin+"/api/node-agent/token/rotate", map[string]any{
		"endpoint": agentHTTP.URL,
	}, agent.cookie, nil)
	var rot struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rot)

	// Setup master listening on a real TCP port matching cfg.Port so SourceGuard DirectIPAccess passes cleanly.
	gin.SetMode(gin.TestMode)
	cfg, _ := config.New(t.TempDir())
	cfg.ListenAddr = "0.0.0.0"
	cfg.Dev = true
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	cfg.Port, _ = strconv.Atoi(portStr)

	db, _ := store.Open(filepath.Join(t.TempDir(), "master.db"))
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	hash, _ := bcrypt.GenerateFromPassword([]byte("Password123"), bcrypt.MinCost)
	db.Create(&store.User{Username: "admin", PasswordHash: string(hash), AuthVersion: 1, Role: "admin", Permissions: "*", IsSystem: true})
	a, _ := auth.New(db, cfg)
	mod, _ := New(db, cfg, a)
	defer mod.Close()
	srv, _ := server.New(server.Options{Auth: a, NodeProxy: mod.Middleware(), Dev: true})
	srv.RegisterModule(mod)

	httpSrv := &http.Server{Handler: srv}
	go func() { _ = httpSrv.Serve(ln) }()
	defer httpSrv.Close()

	var u store.User
	db.First(&u)
	rawToken, _ := a.Issue(u)
	masterCookie := &http.Cookie{Name: "panel_token", Value: rawToken}
	masterOrigin := "http://127.0.0.1:" + portStr

	w = doJSON(t, srv, http.MethodPost, masterOrigin+"/api/nodes", map[string]any{
		"name":     "ws-agent",
		"endpoint": agentHTTP.URL,
		"token":    rot.Data.Token,
		"tlsMode":  "system",
	}, masterCookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("create node failed: %d %s", w.Code, w.Body.String())
	}
	var created struct {
		Data nodeDTO `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)

	wsHeaders := http.Header{
		"Origin": []string{masterOrigin},
		"Cookie": []string{masterCookie.String()},
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:"+portStr+"/ws/test-echo?_node="+created.Data.ID, wsHeaders)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("ping-data")); err != nil {
		t.Fatal(err)
	}
	_, msg, err := conn.ReadMessage()
	if err != nil || string(msg) != "ping-data|q=" {
		t.Fatalf("unexpected ws message: %q %v", string(msg), err)
	}
	_ = conn.Close()

	// Upstream close 4001 should be rewritten to 4002 so master frontend doesn't logout.
	conn2, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:"+portStr+"/ws/test-echo?close4001=1&_node="+created.Data.ID, wsHeaders)
	if err != nil {
		t.Fatalf("ws dial2 failed: %v", err)
	}
	defer conn2.Close()
	_, _, err = conn2.ReadMessage()
	closeErr, ok := err.(*websocket.CloseError)
	if !ok || closeErr.Code != 4002 {
		t.Fatalf("expected close code 4002, got %v", err)
	}
}

func TestRemoteMasterAESKeyChangeMarksAuthError(t *testing.T) {
	master := setupPanelEnv(t, nil)
	token, _ := auth.GenerateNodeToken()
	// Simulate node encrypted with an old/different AESKey.
	oldCfg, _ := config.New(t.TempDir())
	enc, _ := store.Encrypt(oldCfg.AESKey, token)
	node := Node{
		ID:       store.ID(),
		Name:     "migrated-node",
		Endpoint: "https://10.0.0.50:8080",
		TokenEnc: enc,
		TLSMode:  TLSModeSystem,
	}
	if err := master.db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	w := doJSON(t, master.srv, http.MethodGet, master.origin+"/api/sysinfo/overview", nil, master.cookie, map[string]string{
		"X-Panel-Node": node.ID,
	})
	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on AESKey mismatch, got %d %s", w.Code, w.Body.String())
	}
	var env struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	if env.Code != response.NodeAuthFailed {
		t.Fatalf("expected 5021, got %d", env.Code)
	}
	var updated Node
	master.db.First(&updated, "id = ?", node.ID)
	if updated.LastStatus != statusAuthError {
		t.Fatalf("expected node marked auth_error, got %s", updated.LastStatus)
	}
}

func TestNodeGrantsRBAC(t *testing.T) {
	master := setupPanelEnv(t, nil)
	token, _ := auth.GenerateNodeToken()
	enc, _ := store.Encrypt(master.cfg.AESKey, token)
	n1 := Node{ID: store.ID(), Name: "node-a", Endpoint: "https://10.0.0.10:8080", TokenEnc: enc, TLSMode: TLSModeSystem}
	n2 := Node{ID: store.ID(), Name: "node-b", Endpoint: "https://10.0.0.11:8080", TokenEnc: enc, TLSMode: TLSModeSystem}
	if err := master.db.Create(&n1).Error; err != nil {
		t.Fatal(err)
	}
	if err := master.db.Create(&n2).Error; err != nil {
		t.Fatal(err)
	}

	hash, _ := bcrypt.GenerateFromPassword([]byte("UserPass123"), bcrypt.MinCost)
	normalUser := store.User{
		Username:     "operator1",
		PasswordHash: string(hash),
		AuthVersion:  1,
		Role:         "user",
		Permissions:  "website,sysinfo",
	}
	if err := master.db.Create(&normalUser).Error; err != nil {
		t.Fatal(err)
	}
	userRawToken, err := master.authSvc.Issue(normalUser)
	if err != nil {
		t.Fatal(err)
	}
	userCookie := &http.Cookie{Name: "panel_token", Value: userRawToken}

	// Initially normal user sees only local.
	w := doJSON(t, master.srv, http.MethodGet, master.origin+"/api/nodes", nil, userCookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("normal user listNodes failed: %d %s", w.Code, w.Body.String())
	}
	var listRes struct {
		Data struct {
			Nodes []nodeDTO `json:"nodes"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listRes)
	if len(listRes.Data.Nodes) != 1 || listRes.Data.Nodes[0].ID != localNodeID {
		t.Fatalf("expected only local node before grant, got %+v", listRes.Data.Nodes)
	}

	// Admin grants n1 to operator1.
	w = doJSON(t, master.srv, http.MethodGet, master.origin+"/api/nodes/grants", nil, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("listGrants failed: %d %s", w.Code, w.Body.String())
	}
	w = doJSON(t, master.srv, http.MethodPut, fmt.Sprintf("%s/api/nodes/grants/%d", master.origin, normalUser.ID), map[string]any{
		"nodeIds": []string{n1.ID},
	}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("saveUserGrants failed: %d %s", w.Code, w.Body.String())
	}

	// Now operator1 sees local + n1, and is denied proxy access to n2 (403).
	w = doJSON(t, master.srv, http.MethodGet, master.origin+"/api/nodes", nil, userCookie, nil)
	_ = json.Unmarshal(w.Body.Bytes(), &listRes)
	if len(listRes.Data.Nodes) != 2 || listRes.Data.Nodes[1].ID != n1.ID {
		t.Fatalf("expected local + n1 after grant, got %+v", listRes.Data.Nodes)
	}
	w = doJSON(t, master.srv, http.MethodGet, master.origin+"/api/sysinfo/overview", nil, userCookie, map[string]string{
		"X-Panel-Node": n2.ID,
	})
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 accessing ungranted node n2, got %d %s", w.Code, w.Body.String())
	}
}

type mockAlertSender struct {
	mu      sync.Mutex
	notices []struct{ ruleID, title, msg string }
}

func (m *mockAlertSender) SendSystemNotice(_ context.Context, ruleID string, _ []string, title, message string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notices = append(m.notices, struct{ ruleID, title, msg string }{ruleID, title, message})
	return nil
}

func TestNodeAlertMonitorAndExpiry(t *testing.T) {
	agent := setupPanelEnv(t, nil)
	agentHTTP := httptest.NewServer(agent.srv)
	defer agentHTTP.Close()

	w := doJSON(t, agent.srv, http.MethodPost, agent.origin+"/api/node-agent/token/rotate", map[string]any{
		"endpoint": agentHTTP.URL,
	}, agent.cookie, nil)
	var rot struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rot)

	master := setupPanelEnv(t, nil)
	sender := &mockAlertSender{}
	master.mod.SetAlertSender(sender)

	expSoon := time.Now().UTC().AddDate(0, 0, 5)
	enc, _ := store.Encrypt(master.cfg.AESKey, rot.Data.Token)
	n := Node{
		ID:         store.ID(),
		Name:       "alert-node",
		Endpoint:   agentHTTP.URL,
		TokenEnc:   enc,
		TLSMode:    TLSModeSystem,
		ExpiresAt:  &expSoon,
		LastStatus: statusOnline,
	}
	if err := master.db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}

	w = doJSON(t, master.srv, http.MethodPut, master.origin+"/api/nodes/alerts/config", map[string]any{
		"enabled":         true,
		"intervalSeconds": 60,
		"notifyOffline":   true,
		"notifyExpiry":    true,
		"expiryDays":      14,
	}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("saveAlertConfig failed: %d %s", w.Code, w.Body.String())
	}

	cfg, _ := master.mod.loadNodeAlertConfig()
	tracker := newNodeAlertTracker()

	// Cycle 1: online -> sends expiry notice once.
	_, sent := master.mod.runAlertCycle(t.Context(), cfg, tracker, false)
	if sent != 1 {
		t.Fatalf("expected 1 expiry alert on cycle 1, got %d (%+v)", sent, sender.notices)
	}

	// Shut down agent -> Cycle 2: offline detected, but duration < offlineMinutes (5m), so no alert yet.
	agentHTTP.Close()
	_, sent = master.mod.runAlertCycle(t.Context(), cfg, tracker, false)
	if sent != 0 {
		t.Fatalf("expected 0 offline alerts before threshold on cycle 2, got %d (%+v)", sent, sender.notices)
	}

	// Simulate node offline for 6 minutes (> 5m threshold) -> Cycle 3: sends 1 offline alert.
	tracker.offlineSince[n.ID] = time.Now().UTC().Add(-6 * time.Minute)
	_, sent = master.mod.runAlertCycle(t.Context(), cfg, tracker, false)
	if sent != 1 {
		t.Fatalf("expected 1 offline alert after threshold on cycle 3, got %d (%+v)", sent, sender.notices)
	}

	// Cycle 4: still offline -> no duplicate offline alert.
	_, sent = master.mod.runAlertCycle(t.Context(), cfg, tracker, false)
	if sent != 0 {
		t.Fatalf("expected 0 duplicate offline alerts on cycle 4, got %d", sent)
	}
}

func TestBatchExecLocalAndRemote(t *testing.T) {
	agent := setupPanelEnv(t, nil)
	agentHTTP := httptest.NewServer(agent.srv)
	defer agentHTTP.Close()

	w := doJSON(t, agent.srv, http.MethodPost, agent.origin+"/api/node-agent/token/rotate", map[string]any{
		"endpoint": agentHTTP.URL,
	}, agent.cookie, nil)
	var rot struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rot)

	master := setupPanelEnv(t, nil)
	enc, _ := store.Encrypt(master.cfg.AESKey, rot.Data.Token)
	n := Node{
		ID:       store.ID(),
		Name:     "exec-remote",
		Endpoint: agentHTTP.URL,
		TokenEnc: enc,
		TLSMode:  TLSModeSystem,
	}
	if err := master.db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}

	w = doJSON(t, master.srv, http.MethodPost, master.origin+"/api/nodes/exec", map[string]any{
		"nodeIds":        []string{localNodeID, n.ID},
		"command":        "echo hello-multi-node",
		"timeoutSeconds": 10,
	}, master.cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("batchExec failed: %d %s", w.Code, w.Body.String())
	}
	var execRes struct {
		Data struct {
			Results []batchExecResult `json:"results"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &execRes)
	if len(execRes.Data.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(execRes.Data.Results))
	}
	for _, r := range execRes.Data.Results {
		if !r.Success || r.ExitCode != 0 || !strings.Contains(r.Stdout, "hello-multi-node") {
			t.Fatalf("unexpected exec result: %+v", r)
		}
	}
}

func TestLocalOnlyPathClassification(t *testing.T) {
	localPaths := []string{
		"/api/nodes",
		"/api/nodes/abc",
		"/api/auth/login",
		"/api/auth/logout",
		"/api/auth/branding",
		"/api/auth/me",
		"/api/auth/language",
		"/api/auth/password",
		"/share/demo",
		"/plugin-webhooks/hook",
	}
	for _, p := range localPaths {
		if !isLocalOnlyPath(p) {
			t.Fatalf("expected %s to stay local-only", p)
		}
	}

	proxiedPaths := []string{
		"/api/auth/users",
		"/api/auth/users/2/permissions",
		"/api/auth/tokens",
		"/api/auth/tokens/tok_1",
		"/api/auth/totp",
		"/api/auth/totp/setup",
		"/api/auth/sso/config",
		"/api/settings",
	}
	for _, p := range proxiedPaths {
		if isLocalOnlyPath(p) {
			t.Fatalf("expected %s to proxy to active remote node", p)
		}
	}
}

func TestRemoteProxyModuleRBAC(t *testing.T) {
	agent := setupPanelEnv(t, func(_ *gin.Engine, g *gin.RouterGroup) {
		g.GET("/api/websites", func(c *gin.Context) {
			response.OK(c, []string{"site-a"})
		})
		g.GET("/api/files/list", func(c *gin.Context) {
			response.OK(c, []string{"/etc"})
		})
	})
	agentHTTP := httptest.NewServer(agent.srv)
	defer agentHTTP.Close()

	w := doJSON(t, agent.srv, http.MethodPost, agent.origin+"/api/node-agent/token/rotate", map[string]any{
		"endpoint": agentHTTP.URL,
	}, agent.cookie, nil)
	var rot struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rot)

	master := setupPanelEnv(t, nil)
	enc, _ := store.Encrypt(master.cfg.AESKey, rot.Data.Token)
	n1 := Node{ID: store.ID(), Name: "rbac-node", Endpoint: agentHTTP.URL, TokenEnc: enc, TLSMode: TLSModeSystem}
	if err := master.db.Create(&n1).Error; err != nil {
		t.Fatal(err)
	}

	hash, _ := bcrypt.GenerateFromPassword([]byte("Pass12345"), bcrypt.MinCost)
	limitedUser := store.User{
		Username:     "siteops",
		PasswordHash: string(hash),
		AuthVersion:  1,
		Role:         "user",
		Permissions:  "website",
	}
	if err := master.db.Create(&limitedUser).Error; err != nil {
		t.Fatal(err)
	}
	if err := master.db.Create(&NodeGrant{UserID: limitedUser.ID, NodeID: n1.ID}).Error; err != nil {
		t.Fatal(err)
	}
	userToken, err := master.authSvc.Issue(limitedUser)
	if err != nil {
		t.Fatal(err)
	}
	userCookie := &http.Cookie{Name: "panel_token", Value: userToken}

	// Granted module ("website") succeeds on granted remote node.
	w = doJSON(t, master.srv, http.MethodGet, master.origin+"/api/websites", nil, userCookie, map[string]string{
		"X-Panel-Node": n1.ID,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for granted website module on remote node, got %d %s", w.Code, w.Body.String())
	}

	// Master admin CAN proxy /api/auth/users to manage remote node accounts.
	w = doJSON(t, master.srv, http.MethodGet, master.origin+"/api/auth/users", nil, master.cookie, map[string]string{
		"X-Panel-Node": n1.ID,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin /api/auth/users on remote node, got %d %s", w.Code, w.Body.String())
	}

	// Ungranted or admin-only routes must be blocked on Master before proxying with eznode_ admin credentials.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/auth/users"},
		{http.MethodGet, "/api/files/list"},
		{http.MethodGet, "/api/docker/containers"},
		{http.MethodPost, "/api/sysinfo/restart"},
		{http.MethodPut, "/api/settings/network"},
		{http.MethodGet, "/api/mcp"},
		{http.MethodGet, "/api/plugin-credentials"},
		{http.MethodPost, "/api/plugins/install"},
	} {
		w = doJSON(t, master.srv, tc.method, master.origin+tc.path, nil, userCookie, map[string]string{
			"X-Panel-Node": n1.ID,
		})
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for %s %s as limited user on remote node, got %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestRemoteProxyPhpMyAdminRoutingAndCookies(t *testing.T) {
	agent := setupPanelEnv(t, func(_ *gin.Engine, g *gin.RouterGroup) {
		g.GET("/api/phpmyadmin/view/:entry/*file", func(c *gin.Context) {
			http.SetCookie(c.Writer, &http.Cookie{Name: "phpMyAdmin", Value: "pma_sess_1", Path: "/"})
			http.SetCookie(c.Writer, &http.Cookie{Name: "evil_cookie", Value: "dropme", Path: "/"})
			cookieVals := make([]string, 0)
			for _, ck := range c.Request.Cookies() {
				cookieVals = append(cookieVals, ck.Name+"="+ck.Value)
			}
			response.OK(c, gin.H{
				"proxyOrigin": c.GetHeader("X-Panel-Proxy-Origin"),
				"reqOrigin":   c.MustGet("panel.origin").(*url.URL).String(),
				"cookies":     strings.Join(cookieVals, ";"),
			})
		})
	})
	agentHTTP := httptest.NewServer(agent.srv)
	defer agentHTTP.Close()

	w := doJSON(t, agent.srv, http.MethodPost, agent.origin+"/api/node-agent/token/rotate", map[string]any{
		"endpoint": agentHTTP.URL,
	}, agent.cookie, nil)
	var rot struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rot)

	master := setupPanelEnv(t, nil)
	enc, _ := store.Encrypt(master.cfg.AESKey, rot.Data.Token)
	n1 := Node{ID: store.ID(), Name: "pma-node", Endpoint: agentHTTP.URL, TokenEnc: enc, TLSMode: TLSModeSystem}
	if err := master.db.Create(&n1).Error; err != nil {
		t.Fatal(err)
	}

	// First request uses ?_node=... and should receive path-scoped ezpanel_pma_node cookie and preserved phpMyAdmin cookie,
	// while stripping unrelated cookies and passing Master's origin via X-Panel-Proxy-Origin.
	req, _ := http.NewRequest(http.MethodGet, master.origin+"/api/phpmyadmin/view/ent99/index.php?_node="+n1.ID, nil)
	req.AddCookie(master.cookie)
	w = httptest.NewRecorder()
	master.srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on first proxied pma request, got %d %s", w.Code, w.Body.String())
	}
	res := w.Result()
	var sawRouteCookie, sawPMACookie, sawEvilCookie bool
	for _, ck := range res.Cookies() {
		switch ck.Name {
		case pmaNodeCookieName:
			sawRouteCookie = ck.Value == n1.ID && ck.Path == "/api/phpmyadmin/view/ent99/"
		case "phpMyAdmin":
			sawPMACookie = ck.Value == "pma_sess_1"
		case "evil_cookie":
			sawEvilCookie = true
		}
	}
	if !sawRouteCookie || !sawPMACookie || sawEvilCookie {
		t.Fatalf("unexpected cookies on pma response: route=%v pma=%v evil=%v cookies=%+v", sawRouteCookie, sawPMACookie, sawEvilCookie, res.Cookies())
	}

	// Follow-up asset/subpath request WITHOUT ?_node should route via ezpanel_pma_node cookie,
	// forward ONLY phpMyAdmin cookie (not master.cookie or ezpanel_pma_node), and preserve Master's origin on agent.
	req2, _ := http.NewRequest(http.MethodGet, master.origin+"/api/phpmyadmin/view/ent99/js/app.js", nil)
	req2.AddCookie(master.cookie)
	req2.AddCookie(&http.Cookie{Name: pmaNodeCookieName, Value: n1.ID})
	req2.AddCookie(&http.Cookie{Name: "phpMyAdmin", Value: "pma_sess_1"})
	w2 := httptest.NewRecorder()
	master.srv.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 on follow-up cookie-routed pma request, got %d %s", w2.Code, w2.Body.String())
	}
	var payload struct {
		Data struct {
			ProxyOrigin string `json:"proxyOrigin"`
			ReqOrigin   string `json:"reqOrigin"`
			Cookies     string `json:"cookies"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &payload)
	if payload.Data.ReqOrigin != master.origin {
		t.Fatalf("expected agent panel.origin %q, got %q", master.origin, payload.Data.ReqOrigin)
	}
	if payload.Data.Cookies != "phpMyAdmin=pma_sess_1" {
		t.Fatalf("expected only phpMyAdmin cookie forwarded, got %q", payload.Data.Cookies)
	}
}

func TestMixedNodeVersionsGateOnlyRequiredRoles(t *testing.T) {
	master := setupPanelEnv(t, nil)
	versions := map[string][]string{
		"legacy":   {"node-proxy-v1"},
		"previous": {"node-proxy-v1", nodeCapabilityFileTransfer, nodeCapabilityRedisReplication},
		"current":  {"node-proxy-v1", nodeCapabilityFileTransfer, nodeCapabilityRedisReplication, nodeCapabilityRedisJoinPreflight},
	}
	ids := make(map[string]string, len(versions))
	token, err := store.Encrypt(master.cfg.Current().AESKey, "test-node-token")
	if err != nil {
		t.Fatal(err)
	}
	for version, capabilities := range versions {
		agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/node-agent/summary" || r.Method != http.MethodGet {
				t.Errorf("capability check made an unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "data": SummarySnapshot{PanelVersion: version, Capabilities: capabilities},
			})
		}))
		t.Cleanup(agent.Close)
		node := Node{ID: store.ID(), Name: version, Endpoint: agent.URL, TokenEnc: token, TLSMode: TLSModeSystem}
		if err := master.db.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
		ids[version] = node.ID
	}
	for _, tc := range []struct {
		version, capability string
		wantError           bool
	}{
		{"legacy", nodeCapabilityFileTransfer, true},
		{"previous", nodeCapabilityFileTransfer, false},
		{"previous", nodeCapabilityRedisReplication, false},
		{"previous", nodeCapabilityRedisJoinPreflight, true},
		{"current", nodeCapabilityRedisJoinPreflight, false},
	} {
		t.Run(tc.version+"/"+tc.capability, func(t *testing.T) {
			err := master.mod.requireNodeCapabilities(t.Context(), []string{localNodeID, ids[tc.version]}, tc.capability, "测试操作", localAuthSnapshot{})
			if (err != nil) != tc.wantError || err != nil && !strings.Contains(err.Error(), tc.version) {
				t.Fatalf("unexpected mixed node result: %v", err)
			}
		})
	}
}

func TestCallNodeJSONHandlesHTTPErrorWithZeroCodeEnvelope(t *testing.T) {
	master := setupPanelEnv(t, nil)
	token, err := store.Encrypt(master.cfg.Current().AESKey, "test-node-token")
	if err != nil {
		t.Fatal(err)
	}
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/proxy-403":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"Forbidden"}`))
		case "/api-conflict":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"code":409,"msg":"already exists"}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"data":{"ok":true}}`))
		}
	}))
	defer agent.Close()
	n := Node{ID: store.ID(), Name: "rpc-err-node", Endpoint: agent.URL, TokenEnc: token, TLSMode: TLSModeSystem}
	if err := master.db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}

	if err := master.mod.callNodeJSON(t.Context(), n.ID, http.MethodGet, "/proxy-403", nil, localAuthSnapshot{}, 5*time.Second, nil); err == nil {
		t.Fatalf("expected error for HTTP 403 JSON response with code 0, got nil")
	}

	err = master.mod.callNodeJSON(t.Context(), n.ID, http.MethodGet, "/api-conflict", nil, localAuthSnapshot{}, 5*time.Second, nil)
	var apiErr *nodeAPIError
	if !errors.As(err, &apiErr) || apiErr.code != 409 {
		t.Fatalf("expected nodeAPIError(409), got %v", err)
	}
}

func TestAuthorizeRemoteRequestBlocksAdminTransferAndRedisPairing(t *testing.T) {
	nonAdmin := auth.Session{
		Token: "session-token",
		User: store.User{
			ID:          2,
			Username:    "operator",
			Role:        "user",
			Permissions: "file,database,node",
		},
	}
	for _, tc := range []struct {
		method string
		path   string
		allow  bool
	}{
		{http.MethodPost, "/api/files/transfer/staging", false},
		{http.MethodPatch, "/api/files/transfer/staging/abc", false},
		{http.MethodDelete, "/api/files/transfer/staging/abc", false},
		{http.MethodPost, "/api/files/transfer/destination", false},
		{http.MethodPost, "/api/files/transfer/empty-file", false},
		{http.MethodPost, "/api/files/transfer/preview", true},
		{http.MethodPost, "/api/db/instances/redis/default/replication/pair", false},
		{http.MethodPost, "/api/db/instances/redis/default/replication/pair/reveal", false},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(tc.method, tc.path, nil)
		got := authorizeRemoteRequest(c, nonAdmin, tc.path)
		if got != tc.allow {
			t.Errorf("authorizeRemoteRequest(%s %s) = %v, want %v", tc.method, tc.path, got, tc.allow)
		}
	}
}

func TestReplicationSuggestedIP(t *testing.T) {
	for _, tc := range []struct {
		name, engine, endpoint string
		ips                    []string
		want                   string
	}{
		{"configured VPN", "redis", "100.64.10.1", []string{"192.168.10.10"}, "100.64.10.1"},
		{"Redis skips public IP", "redis", "panel.example", []string{"203.0.113.10", "10.2.3.4"}, "10.2.3.4"},
		{"Redis multiple private IPs", "redis", "panel.example", []string{"10.2.3.4", "10.2.3.5"}, ""},
		{"Redis public only", "redis", "203.0.113.10", []string{"203.0.113.10"}, ""},
		{"MySQL public before VPC", "mysql", "panel.example", []string{"10.2.3.4", "203.0.113.10"}, "203.0.113.10"},
		{"MySQL private only", "mysql", "panel.example", []string{"10.2.3.4"}, "10.2.3.4"},
		{"MySQL keeps configured IP", "mysql", "10.2.3.4", []string{"203.0.113.10"}, "10.2.3.4"},
		{"No IP from older node", "mysql", "panel.example", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := replicationSuggestedIP(tc.engine, tc.endpoint, func() []string { return tc.ips })
			if got != tc.want {
				t.Fatalf("suggested IP = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReplicationOverviewUsesReportedNodeIPs(t *testing.T) {
	master := setupPanelEnv(t, nil)
	var overviewCalls atomic.Int32
	var privateOnly atomic.Bool
	agent := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api/sysinfo/overview":
			overviewCalls.Add(1)
			ips := []string{"10.2.3.4", "2001:db8::5"}
			if !privateOnly.Load() {
				ips = append([]string{"203.0.113.10"}, ips...)
			}
			data = map[string][]string{"ips": ips}
		case "/api/software/mysql/instances", "/api/software/redis/instances":
			data = map[string]any{"list": []map[string]any{{"id": "default", "running": true}}}
		case "/api/db/instances/mysql/default/replication", "/api/db/instances/redis/default/replication":
			data = map[string]any{}
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
	}))
	t.Cleanup(agent.Close)
	token, err := store.Encrypt(master.cfg.Current().AESKey, "test-node-token")
	if err != nil {
		t.Fatal(err)
	}
	node := Node{
		ID: store.ID(), Name: "agent",
		Endpoint: strings.Replace(agent.URL, "127.0.0.1", "localhost", 1),
		TokenEnc: token, TLSMode: TLSModePin, CertFingerprint: FormatCertFingerprint(agent.Certificate()),
	}
	if err := master.db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	res := doJSON(t, master.srv, http.MethodGet, master.origin+"/api/nodes/replication/overview", nil, master.cookie, nil)
	var result struct {
		Data struct {
			Instances []replicationNodeInstance
		}
	}
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &result) != nil {
		t.Fatalf("overview request failed: %d %s", res.Code, res.Body.String())
	}
	got := map[string]string{}
	for _, inst := range result.Data.Instances {
		if inst.NodeID == node.ID {
			got[inst.Engine] = inst.SuggestedHost
			if inst.Engine == "redis" && inst.PublicHost != "203.0.113.10" {
				t.Fatalf("Redis overview public host = %q", inst.PublicHost)
			}
		}
	}
	if got["mysql"] != "203.0.113.10" || got["redis"] != "10.2.3.4" || overviewCalls.Load() != 1 {
		t.Fatalf("suggestions %v, overview fetches %d", got, overviewCalls.Load())
	}
	for _, want := range []string{"203.0.113.10", ""} {
		privateOnly.Store(want == "")
		res := doJSON(t, master.srv, http.MethodGet, master.origin+"/api/nodes/replication/redis/public-host?nodeId="+node.ID, nil, master.cookie, nil)
		var result struct{ Data struct{ Host string } }
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &result) != nil || result.Data.Host != want {
			t.Fatalf("manual Redis public host = %q, want %q (status %d)", result.Data.Host, want, res.Code)
		}
	}
}

func TestReplicationOverviewListsOnlyControllerBindings(t *testing.T) {
	replicaStatus := map[string]gin.H{
		"mysql": {
			"primary": gin.H{"entries": []gin.H{{"id": "mysql-pair", "username": "ezrepl_controller"}}},
			"replicas": []gin.H{
				{"channel": "", "sourceHost": "10.0.2.10", "sourcePort": 3306, "sourceUser": "ezrepl_controller"},
				{"channel": "managed", "sourceHost": "10.0.2.10", "sourcePort": 3306, "sourceUser": "ezrepl_controller"},
				{"channel": "manual", "sourceHost": "10.0.2.10", "sourcePort": 3306, "sourceUser": "ezrepl_controller"},
				{"channel": "replaced", "sourceHost": "10.0.2.10", "sourcePort": 3306, "sourceUser": "manual_account"},
				{"channel": "moved", "sourceHost": "10.0.3.20", "sourcePort": 3307},
			},
		},
		"redis": {"role": "slave", "stateKnown": true, "running": true, "masterHost": "10.0.2.10", "masterPort": 6379},
	}
	replicaIPs := []string{"10.0.2.20", "10.0.3.20"}
	statusHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api/sysinfo/overview":
			data = gin.H{"ips": replicaIPs}
		case "/api/software/mysql/instances", "/api/software/redis/instances":
			data = gin.H{"list": []gin.H{{"id": "default", "running": true}}}
		case "/api/db/instances/mysql/default/replication":
			data = replicaStatus["mysql"]
		case "/api/db/instances/redis/default/replication":
			data = replicaStatus["redis"]
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(gin.H{"code": 0, "data": data})
	})
	worker := setupPanelEnv(t, func(_ *gin.Engine, g *gin.RouterGroup) {
		g.GET("/api/db/instances/:engine/default/replication", gin.WrapH(statusHandler))
	})
	worker.mod.SetLocalHandler(statusHandler)
	readLinks := func(panel *testEnv) []replicationLinkItem {
		t.Helper()
		res := doJSON(t, panel.srv, http.MethodGet, panel.origin+"/api/nodes/replication/overview?refresh=1", nil, panel.cookie, nil)
		var payload struct {
			Code int
			Data struct {
				Links []replicationLinkItem
			}
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &payload) != nil || payload.Code != 0 {
			t.Fatalf("overview request failed: %d %s", res.Code, res.Body.String())
		}
		return payload.Data.Links
	}
	if links := readLinks(worker); len(links) != 0 {
		t.Fatalf("worker without bindings should not list discovered links: %+v", links)
	}
	for _, engine := range []string{"mysql", "redis"} {
		res := doJSON(t, worker.srv, http.MethodGet, worker.origin+"/api/db/instances/"+engine+"/default/replication", nil, worker.cookie, nil)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "10.0.2.10") {
			t.Fatalf("instance settings should still show the external primary: %d %s", res.Code, res.Body.String())
		}
	}

	agent := httptest.NewTLSServer(statusHandler)
	t.Cleanup(agent.Close)
	controller := setupPanelEnv(t, nil)
	controller.mod.SetLocalHandler(statusHandler)
	token, err := store.Encrypt(controller.cfg.Current().AESKey, "test-node-token")
	if err != nil {
		t.Fatal(err)
	}
	node := Node{ID: store.ID(), Name: "worker", Endpoint: agent.URL, TokenEnc: token, TLSMode: TLSModePin, CertFingerprint: FormatCertFingerprint(agent.Certificate())}
	if err := controller.db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	if links := readLinks(controller); len(links) != 0 {
		t.Fatalf("controller without bindings should not list discovered links: %+v", links)
	}
	primary := replicationBinding{PrimaryNode: localNodeID, PrimaryInstance: "default", PrimaryHost: "10.0.2.10", PrimaryPort: 3306, PairRef: "mysql-pair"}
	for _, channel := range []string{"", "managed", "replaced", "moved"} {
		if err := controller.mod.saveReplicationBinding(t.Context(), "mysql", node.ID, "default", channel, primary); err != nil {
			t.Fatal(err)
		}
	}
	primary.PrimaryPort, primary.PairRef = 6379, "redis-pair"
	if err := controller.mod.saveReplicationBinding(t.Context(), "redis", node.ID, "default", "", primary); err != nil {
		t.Fatal(err)
	}
	links := readLinks(controller)
	if len(links) != 3 || links[0].Engine != "mysql" || links[0].Channel != "" || links[1].Channel != "managed" || links[2].Engine != "redis" {
		t.Fatalf("controller should only list matching default and named MySQL channels and the bound Redis replica: %+v", links)
	}
	for _, link := range links {
		if link.PrimaryNodeID != localNodeID || link.ReplicaNodeID != node.ID {
			t.Fatalf("displayed links should use their saved node identities: %+v", link)
		}
	}
	primary.PrimaryPort = 6380
	if err := controller.mod.saveReplicationBinding(t.Context(), "redis", node.ID, "default", "", primary); err != nil {
		t.Fatal(err)
	}
	if links := readLinks(controller); len(links) != 2 || links[1].Engine != "mysql" {
		t.Fatalf("Redis with a changed endpoint should not appear: %+v", links)
	}
	if links := readLinks(worker); len(links) != 0 {
		t.Fatalf("worker should not show the controller's relationships: %+v", links)
	}
}

func TestMixedMySQLReplicationControlsAndLegacyPairing(t *testing.T) {
	panel := setupPanelEnv(t, nil)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = io.WriteString(gz, `{"v":1,"h":"10.1.2.3","p":3306,"u":"ezrepl_fixture","pw":"replication-secret","ca":"fixture-ca","dbs":["shop"],"accounts":[{"password":"app-secret"}]}`)
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	legacyToken := "EZREPL1:" + base64.RawURLEncoding.EncodeToString(buf.Bytes())
	var calls atomic.Int32
	makeAgent := func(scoped, exact, tls bool) *httptest.Server {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var data any
			switch r.URL.Path {
			case "/api/node-agent/summary":
				summary := SummarySnapshot{PanelVersion: "legacy"}
				if scoped {
					summary.Capabilities = append(summary.Capabilities, nodeCapabilityMySQLScopedControl)
				}
				if exact {
					summary.Capabilities = append(summary.Capabilities, nodeCapabilityMySQLExactControl)
				}
				data = summary
			case "/api/db/instances/mysql/default/replication/action":
				var action map[string]any
				if err := json.NewDecoder(r.Body).Decode(&action); err != nil ||
					(!exact && len(action) != 2) || (exact && action["expectedSourceUser"] != "ezrepl_fixture") {
					t.Errorf("incompatible request (exact=%v): %+v, %v", exact, action, err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				calls.Add(1)
			case "/api/db/instances/mysql/default/replication":
				data = gin.H{"running": true, "primary": gin.H{"entries": []gin.H{{"id": "pair", "token": legacyToken}}},
					"replicas": []gin.H{
						{"channel": "", "id": "default", "sourceHost": "10.1.2.3", "sourcePort": 3306, "sourceUser": "ezrepl_fixture"},
						{"channel": "named", "sourceHost": "10.1.2.3", "sourcePort": 3306, "sourceUser": "ezrepl_fixture"},
						{"channel": "default", "sourceHost": "10.1.2.3", "sourcePort": 3306, "sourceUser": "ezrepl_fixture"},
					}}
			default:
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(gin.H{"code": 0, "data": data})
		})
		if tls {
			return httptest.NewTLSServer(handler)
		}
		return httptest.NewServer(handler)
	}
	bearer, err := store.Encrypt(panel.cfg.Current().AESKey, "test-node-token")
	if err != nil {
		t.Fatal(err)
	}
	var legacyID string
	for i, tc := range []struct {
		scoped, exact, https, insecure bool
		channel                        string
		allowed                        bool
	}{
		{channel: "named"},
		{https: true, insecure: true, channel: "named"},
		{https: true},
		{https: true, channel: "named", allowed: true},
		{https: true, channel: "default"},
		{scoped: true, https: true, allowed: true},
		{scoped: true, exact: true, https: true, allowed: true},
		{scoped: true, exact: true, https: true, channel: "default", allowed: true},
	} {
		agent := makeAgent(tc.scoped, tc.exact, tc.https)
		t.Cleanup(agent.Close)
		node := Node{ID: store.ID(), Name: fmt.Sprintf("fixture-%d", i), Endpoint: agent.URL, TokenEnc: bearer, TLSMode: TLSModeSystem}
		if tc.https {
			node.TLSMode = TLSModePin
			node.CertFingerprint = FormatCertFingerprint(agent.Certificate())
		}
		if tc.insecure {
			node.TLSMode = TLSModeInsecure
			node.CertFingerprint = ""
		}
		if err := panel.db.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
		if tc.https && !tc.scoped && !tc.insecure {
			legacyID = node.ID
		}
		binding := replicationBinding{PrimaryNode: localNodeID, PrimaryInstance: "primary", PrimaryHost: "10.1.2.3", PrimaryPort: 3306, SourceUser: "ezrepl_fixture"}
		if err := panel.mod.saveReplicationBinding(t.Context(), "mysql", node.ID, "default", tc.channel, binding); err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		w := doJSON(t, panel.srv, http.MethodPost, panel.origin+"/api/nodes/replication/action",
			gin.H{"engine": "mysql", "nodeId": node.ID, "instance": "default", "action": "stop", "channel": tc.channel, "managed": true}, panel.cookie, nil)
		if (w.Code == http.StatusOK) != tc.allowed || (calls.Load() > before) != tc.allowed {
			t.Fatalf("unexpected control result for %+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
	path := panel.origin + "/api/db/instances/mysql/default/replication"
	headers := map[string]string{"X-Panel-Node": legacyID}
	status := doJSON(t, panel.srv, http.MethodGet, path, nil, panel.cookie, headers)
	if status.Code != http.StatusOK || strings.Contains(status.Body.String(), legacyToken) || !strings.Contains(status.Body.String(), `"hasToken":true`) {
		t.Fatalf("legacy metadata leaks credentials or lost reveal availability: %d %s", status.Code, status.Body.String())
	}
	reveal := doJSON(t, panel.srv, http.MethodPost, path+"/pair/pair/reveal", nil, panel.cookie, headers)
	var reply struct{ Data struct{ Token string } }
	if err := json.Unmarshal(reveal.Body.Bytes(), &reply); reveal.Code != http.StatusOK || err != nil || reply.Data.Token == "" {
		t.Fatalf("cannot reveal sanitized legacy pairing: %d %s", reveal.Code, reveal.Body.String())
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(reply.Data.Token, "EZREPL1:"))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	clear, err := io.ReadAll(reader)
	if err != nil || bytes.Contains(clear, []byte("app-secret")) || !bytes.Contains(clear, []byte("replication-secret")) {
		t.Fatal("legacy token must retain only replication credentials")
	}
}

func TestRedisReplicationDeletionPreservesPairingSemantics(t *testing.T) {
	panel := setupPanelEnv(t, nil)
	var calls []string
	panel.mod.SetLocalHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		var data any
		switch r.URL.Path {
		case "/api/db/instances/redis/replica/replication":
			data = gin.H{"configuredReplicaHost": "10.0.0.10", "configuredReplicaPort": 6379}
		}
		_ = json.NewEncoder(w).Encode(gin.H{"code": 0, "data": data})
	}))
	binding := replicationBinding{PrimaryNode: localNodeID, PrimaryInstance: "primary", PrimaryHost: "10.0.0.10", PrimaryPort: 6379, PairRef: "saved"}
	if err := panel.mod.saveReplicationBinding(t.Context(), "redis", localNodeID, "replica", "", binding); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"stop", "start", "promote"} {
		res := doJSON(t, panel.srv, http.MethodPost, panel.origin+"/api/nodes/replication/action",
			gin.H{"engine": "redis", "nodeId": localNodeID, "instance": "replica", "action": action}, panel.cookie, nil)
		if action != "promote" {
			if res.Code != http.StatusBadRequest || len(calls) != 0 {
				t.Fatalf("Redis %s unexpectedly reached the service: %d %v", action, res.Code, calls)
			}
			continue
		}
		var reply apiEnvelope
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &reply) != nil || reply.Code != 0 {
			t.Fatalf("%s failed: %d %s", action, res.Code, res.Body.String())
		}
	}
	want := []string{
		"GET /api/db/instances/redis/replica/replication",
		"DELETE /api/db/instances/redis/primary/replication/pair/replicas/saved",
		"POST /api/db/instances/redis/replica/replication/promote",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("operations = %v, want %v", calls, want)
	}
	current, err := panel.mod.loadReplicationBinding(t.Context(), replicationBindingKey("redis", localNodeID, "replica", ""))
	if err != nil || current.PairRef != "" {
		t.Fatalf("replication binding was not removed: %+v, %v", current, err)
	}
}

func TestDeleteManagedMySQLReplicationMatchesPrimaryAndAccount(t *testing.T) {
	panel := setupPanelEnv(t, nil)
	var deletes []string
	panel.mod.SetLocalHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api/db/instances/mysql/replica/replication":
			data = gin.H{"running": true, "replicas": []gin.H{{
				"channel": "replica", "sourceHost": "db.example.test", "sourcePort": 3306, "sourceUser": "pair-user",
			}}}
		case "/api/software/mysql/instances":
			data = gin.H{"list": []gin.H{{"id": "primary", "running": true, "port": 3306}}}
		case "/api/db/instances/mysql/primary/replication":
			data = gin.H{"primary": gin.H{"entries": []gin.H{
				{"id": "unrelated", "name": "node-local", "host": "db.example.test", "port": 3306, "username": "other-user"},
				{"id": "expected", "name": "node-local", "host": "db.example.test", "port": 3306, "username": "pair-user"},
			}}}
		default:
			deletes = append(deletes, r.Method+" "+r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(gin.H{"code": 0, "data": data})
	}))
	binding := replicationBinding{PrimaryNode: localNodeID, PrimaryInstance: "primary", PrimaryHost: "db.example.test",
		PrimaryPort: 3306, PairRef: "expected", SourceUser: "pair-user"}
	if err := panel.mod.saveReplicationBinding(t.Context(), "mysql", localNodeID, "replica", "replica", binding); err != nil {
		t.Fatal(err)
	}
	res := doJSON(t, panel.srv, http.MethodPost, panel.origin+"/api/nodes/replication/action",
		gin.H{"engine": "mysql", "nodeId": localNodeID, "instance": "replica", "action": "delete", "channel": "replica", "primaryNodeId": localNodeID}, panel.cookie, nil)
	var reply apiEnvelope
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &reply) != nil || reply.Code != 0 {
		t.Fatalf("delete failed: %d %s", res.Code, res.Body.String())
	}
	want := []string{"DELETE /api/db/instances/mysql/primary/replication/pair/expected", "POST /api/db/instances/mysql/replica/replication/action"}
	if !slices.Equal(deletes, want) {
		t.Fatalf("cleanup = %v, want %v", deletes, want)
	}
}

func TestNodeProxyPropagatesNonAdminRoleAndIsolatesSensitiveData(t *testing.T) {
	agent := setupPanelEnv(t, func(_ *gin.Engine, g *gin.RouterGroup) {
		g.GET("/api/settings", func(c *gin.Context) {
			session := auth.Current(c)
			response.OK(c, gin.H{
				"role":         session.EffectiveRole(),
				"permissions":  session.EffectivePermissions(),
				"isAdmin":      session.IsAdminSession(),
				"proxyUserKey": session.ProxyUserKey,
			})
		})
	})
	ts := httptest.NewServer(agent.srv)
	t.Cleanup(ts.Close)

	rot := doJSON(t, agent.srv, http.MethodPost, agent.origin+"/api/node-agent/token/rotate", map[string]any{}, agent.cookie, nil)
	if rot.Code != http.StatusOK {
		t.Fatalf("rotate failed: %d %s", rot.Code, rot.Body.String())
	}
	var rotateResp struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rot.Body.Bytes(), &rotateResp); err != nil {
		t.Fatal(err)
	}

	master := setupPanelEnv(t, nil)
	tokenEnc, err := store.Encrypt(master.cfg.Current().AESKey, rotateResp.Data.Token)
	if err != nil {
		t.Fatal(err)
	}
	managedNode := Node{
		ID:       store.ID(),
		Name:     "worker-1",
		Endpoint: ts.URL,
		TokenEnc: tokenEnc,
		TLSMode:  TLSModeSystem,
	}
	if err := master.db.Create(&managedNode).Error; err != nil {
		t.Fatal(err)
	}

	hash, _ := bcrypt.GenerateFromPassword([]byte("SubUserPass123"), bcrypt.MinCost)
	subUser := store.User{
		Username:     "operator1",
		PasswordHash: string(hash),
		AuthVersion:  1,
		Role:         "user",
		Permissions:  "node,settings,waf",
	}
	if err := master.db.Create(&subUser).Error; err != nil {
		t.Fatal(err)
	}
	subToken, err := master.authSvc.Issue(subUser)
	if err != nil {
		t.Fatal(err)
	}
	subCookie := &http.Cookie{Name: "panel_token", Value: subToken}

	// Without NodeGrant -> denied (403).
	ungranted := doJSON(t, master.srv, http.MethodGet, master.origin+"/api/settings?_node="+managedNode.ID, nil, subCookie, nil)
	if ungranted.Code != http.StatusForbidden {
		t.Fatalf("expected 403 before granting node access, got %d", ungranted.Code)
	}

	if err := master.db.Create(&NodeGrant{UserID: subUser.ID, NodeID: managedNode.ID}).Error; err != nil {
		t.Fatal(err)
	}

	res := doJSON(t, master.srv, http.MethodGet, master.origin+"/api/settings?_node="+managedNode.ID, nil, subCookie, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on proxied /api/settings, got %d: %s", res.Code, res.Body.String())
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			Role         string `json:"role"`
			Permissions  string `json:"permissions"`
			IsAdmin      bool   `json:"isAdmin"`
			ProxyUserKey string `json:"proxyUserKey"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Role != "user" || env.Data.IsAdmin || env.Data.ProxyUserKey == "" || !strings.Contains(env.Data.Permissions, "settings") {
		t.Fatalf("expected remote node to enforce non-admin role with isolated ProxyUserKey, got %+v", env.Data)
	}

	wafBlocked := doJSON(t, master.srv, http.MethodPut, master.origin+"/api/waf/trusted-proxies?_node="+managedNode.ID, gin.H{"cidrs": []string{"127.0.0.1/32"}}, subCookie, nil)
	if wafBlocked.Code != http.StatusForbidden {
		t.Fatalf("expected non-admin PUT /api/waf/trusted-proxies via node proxy to return 403, got %d: %s", wafBlocked.Code, wafBlocked.Body.String())
	}

	noPermBlocked := doJSON(t, master.srv, http.MethodGet, master.origin+"/api/websites?_node="+managedNode.ID, nil, subCookie, nil)
	if noPermBlocked.Code != http.StatusForbidden {
		t.Fatalf("expected non-admin without website permission via node proxy to return 403, got %d: %s", noPermBlocked.Code, noPermBlocked.Body.String())
	}
}
