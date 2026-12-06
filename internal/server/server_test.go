package server

import (
	"compress/gzip"
	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/module/settings"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ezpanel/web"
)

func visitEntry(t *testing.T, router http.Handler, origin, entry string) *http.Cookie {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, origin+"/"+entry, nil))
	cookies := w.Result().Cookies()
	if w.Code != http.StatusFound || len(cookies) != 1 || cookies[0].Name != "panel_entry" {
		t.Fatalf("entry did not issue a cookie: %d", w.Code)
	}
	return cookies[0]
}

func TestPublicShareUnlockAcceptsSameOriginForm(t *testing.T) {
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	svc, err := auth.New(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	router, err := New(Options{Auth: svc})
	if err != nil {
		t.Fatal(err)
	}
	router.POST(auth.ShareUnlockPath, func(c *gin.Context) { c.Status(http.StatusNoContent) })
	origin := cfg.PanelOrigin("").String()
	for _, tc := range []struct {
		origin string
		status int
	}{{origin, http.StatusNoContent}, {"", http.StatusForbidden}} {
		req := httptest.NewRequest(http.MethodPost, origin+"/share/example/unlock", nil)
		req.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("unlock form: got %d, want %d", w.Code, tc.status)
		}
	}
}

func TestStaticShellAndFallback(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	cfg.Dev = true
	db, _ := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	a, _ := auth.New(db, cfg)
	router, err := New(Options{Auth: a})
	if err != nil {
		t.Fatal(err)
	}
	origin := cfg.PanelOrigin("").String()
	entry := visitEntry(t, router, origin, cfg.Entry)
	for _, path := range []string{"/", "/websites"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, origin+path, nil)
		req.AddCookie(entry)
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestBoundPanelWrongPortUsesUnauthenticatedResponse(t *testing.T) {
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.BoundDomain = "panel.example"
	cfg.PublicURL = "https://panel.example:8443"
	svc, err := auth.New(nil, cfg)
	if err != nil {
		t.Fatal(err)
	}
	router, err := New(Options{Auth: svc})
	if err != nil {
		t.Fatal(err)
	}
	entry := visitEntry(t, router, cfg.PublicURL, cfg.Entry)
	for _, policy := range []auth.SecurityPolicy{
		{UnauthStatus: http.StatusNotFound},
		{UnauthStatus: http.StatusServiceUnavailable, UnauthHTML: "<h1>Unavailable</h1>"},
		{UnauthStatus: 444},
	} {
		if err := svc.SaveSecurityPolicy(t.Context(), "", policy); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, "https://panel.example:9443/", nil)
		req.AddCookie(entry)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != policy.UnauthStatus || w.Body.String() != policy.UnauthHTML {
			t.Errorf("got %d %q, want %d %q", w.Code, w.Body, policy.UnauthStatus, policy.UnauthHTML)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Error("rejected response must not be cached")
		}
	}
}

func TestEmbeddedWorkerOnOriginalURL(t *testing.T) {
	workers, err := fs.Glob(web.Assets, "dist/assets/*.worker-*.js.gz")
	if err != nil {
		t.Fatal(err)
	}
	if len(workers) == 0 {
		t.Skip("frontend was built without embedded worker packing")
	}
	if len(workers) != 5 {
		t.Fatalf("expected five packed workers, got %d", len(workers))
	}
	worker := workers[0]
	file, err := web.Assets.Open(worker)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := io.ReadAll(reader)
	reader.Close()
	if err != nil {
		t.Fatal(err)
	}

	cfg, _ := config.New(t.TempDir())
	db, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	a, err := auth.New(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	router, err := New(Options{Auth: a})
	if err != nil {
		t.Fatal(err)
	}
	origin := cfg.PanelOrigin("").String()
	entry := visitEntry(t, router, origin, cfg.Entry)
	tags := make(map[string]string)
	for _, tc := range []struct{ accept, encoding string }{
		{"gzip", "gzip"}, {"gzip;q=0, *;q=1", ""}, {"", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, origin+strings.TrimSuffix(strings.TrimPrefix(worker, "dist"), ".gz"), nil)
		req.AddCookie(entry)
		req.Header.Set("Accept-Encoding", tc.accept)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != tc.encoding ||
			!strings.Contains(w.Header().Get("Content-Type"), "javascript") {
			t.Fatalf("worker with %q returned %d, %v", tc.accept, w.Code, w.Header())
		}
		tag := w.Header().Get("ETag")
		if tag == "" || w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
			t.Fatalf("worker missing cache headers: %v", w.Header())
		}
		tags[tc.encoding] = tag
		req.Header.Set("If-None-Match", `"other", W/`+tag)
		cached := httptest.NewRecorder()
		router.ServeHTTP(cached, req)
		if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 || !strings.Contains(strings.Join(cached.Header().Values("Vary"), ","), "Accept-Encoding") {
			t.Fatalf("worker conditional request: %d %v", cached.Code, cached.Header())
		}
		var body io.Reader = w.Body
		if tc.encoding == "gzip" {
			decoded, err := gzip.NewReader(body)
			if err != nil {
				t.Fatal(err)
			}
			defer decoded.Close()
			body = decoded
		}
		got, err := io.ReadAll(body)
		if err != nil || string(got) != string(expected) {
			t.Fatalf("worker bytes with %q differ: %v", tc.accept, err)
		}
	}
	if tags["gzip"] == tags[""] {
		t.Fatal("worker encodings share the same strong ETag")
	}
	req := httptest.NewRequest(http.MethodGet, origin+"/ezpanel-icon.png", nil)
	req.AddCookie(entry)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "private, no-cache" || w.Header().Get("ETag") == "" {
		t.Fatalf("unversioned icon cache headers: %d %v", w.Code, w.Header())
	}
	req.Header.Set("If-None-Match", w.Header().Get("ETag"))
	cached := httptest.NewRecorder()
	router.ServeHTTP(cached, req)
	if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
		t.Fatalf("icon conditional request: %d %v", cached.Code, cached.Header())
	}
}

func TestDevModeDisablesAssetBrowserCache(t *testing.T) {
	workers, err := fs.Glob(web.Assets, "dist/assets/*.worker-*.js.gz")
	if err != nil || len(workers) == 0 {
		t.Fatalf("embedded workers: %v %v", workers, err)
	}
	workerURL := "/" + strings.TrimSuffix(strings.TrimPrefix(workers[0], "dist/"), ".gz")
	cfg, _ := config.New(t.TempDir())
	cfg.Dev = true
	db, _ := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	a, _ := auth.New(db, cfg)
	router, err := New(Options{Auth: a, Dev: true})
	if err != nil {
		t.Fatal(err)
	}
	origin := cfg.PanelOrigin("").String()
	entry := visitEntry(t, router, origin, cfg.Entry)
	for _, target := range []string{workerURL, "/ezpanel-icon.png"} {
		req := httptest.NewRequest(http.MethodGet, origin+target, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("If-None-Match", "*")
		req.AddCookie(entry)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
			t.Fatalf("dev mode asset %s should disable browser cache: %d %v", target, w.Code, w.Header())
		}
	}
}

func TestFallbackDoesNotMaskMissingResources(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	cfg.Dev = true
	db, _ := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	a, _ := auth.New(db, cfg)
	router, err := New(Options{Auth: a})
	if err != nil {
		t.Fatal(err)
	}
	origin := cfg.PanelOrigin("").String()
	entry := visitEntry(t, router, origin, cfg.Entry)
	for _, path := range []string{"/api", "/api/missing", "/ws", "/ws/missing", "/plugin", "/plugin/example/ui/1/index.js", "/assets/missing.js", "/missing.css", "/../go.mod"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, origin+path, nil)
		req.AddCookie(entry)
		router.ServeHTTP(rec, req)
		if (rec.Code != http.StatusNotFound && rec.Code != http.StatusUnauthorized) || strings.Contains(rec.Body.String(), "<html") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, origin+"/websites", nil)
	req.AddCookie(entry)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST fallback: %d", rec.Code)
	}
}

func TestOpaquePluginOriginCanOnlyLoadFrameResources(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	defer sql.Close()
	a, err := auth.New(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	router, err := New(Options{Auth: a})
	if err != nil {
		t.Fatal(err)
	}
	router.GET(auth.PluginFramePath, func(c *gin.Context) { c.Status(http.StatusNoContent) })
	origin := cfg.PanelOrigin("").String()
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/plugin-frame/test/1.0.0/123/example/assets/entry.js", http.StatusNoContent},
		{"/api/auth/branding", http.StatusNotFound},
		{"/plugin/test/api/status", http.StatusNotFound},
		{"/plugin-frame.html", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, origin+tc.path, nil)
		req.Header.Set("Origin", "null")
		router.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("opaque origin for %s: got %d, want %d", tc.path, w.Code, tc.want)
		}
	}
}

type writeModule struct{ calls *int }

func (writeModule) Name() string { return "test" }
func (m writeModule) Routes(g *gin.RouterGroup) {
	g.POST("/api/test-write", func(c *gin.Context) { *m.calls++; c.Status(200) })
}
func TestSourceRejectedBeforeSideEffects(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	cfg.Dev = true
	db, _ := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	user := store.User{Username: "admin", PasswordHash: "unused", AuthVersion: 1}
	db.Create(&user)
	a, _ := auth.New(db, cfg)
	token, _ := a.Issue(user)
	r, _ := New(Options{Auth: a})
	calls := 0
	r.RegisterModule(writeModule{&calls})
	for _, tt := range []struct {
		origin, header string
		want           int
	}{{"http://evil.example", "1", 403}, {"", "", 403}, {"", "1", 200}} {
		q := httptest.NewRequest("POST", "http://127.0.0.1:"+strconv.Itoa(cfg.Port)+"/api/test-write", nil)
		q.AddCookie(&http.Cookie{Name: "panel_token", Value: token})
		q.Header.Set("Origin", tt.origin)
		q.Header.Set("X-Panel-Request", tt.header)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		if w.Code != tt.want {
			t.Fatal(w.Code)
		}
		if tt.want == 403 && calls != 0 {
			t.Fatal("side effect before source validation")
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestEntryAuthPasswordAndLogout(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	cfg.Dev = true
	cfg = config.Shared(cfg)
	db, _ := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	h, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	db.Create(&store.User{Username: "admin", PasswordHash: string(h), AuthVersion: 1})
	a, _ := auth.New(db, cfg)
	r, _ := New(Options{Auth: a})
	settingsModule, err := settings.New(db, cfg, a, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.RegisterModule(settingsModule)
	origin := "http://192.0.2.10:" + strconv.Itoa(cfg.Port)
	do := func(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		q := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		q.Header.Set("X-Panel-Request", "1")
		q.Header.Set("Origin", origin)
		q.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			q.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		return w
	}
	for _, p := range []string{"/", "/login", "/api/auth/me", "/ws/test", "/assets/missing.js", "/api/auth/login/"} {
		w := do("GET", p, "")
		if w.Code != 404 || w.Body.Len() != 0 {
			t.Fatalf("entry %s: %d %s", p, w.Code, w.Body.String())
		}
	}
	if w := do("POST", "/api/auth/login", `{"username":"admin","password":"password123"}`); w.Code != 404 || len(w.Result().Cookies()) != 0 {
		t.Fatalf("login without entry: %d", w.Code)
	}
	entry := visitEntry(t, r, origin, cfg.Entry)
	if w := do("GET", "/", "", entry); w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Body.String(), `data-auth="0"`) {
		t.Fatal("login bootstrap should identify entry-only visitors as anonymous")
	}
	for _, p := range []string{"/api/tasks", "/api/missing", "/ws/test"} {
		if w := do("GET", p, "", entry); w.Code != 401 {
			t.Fatalf("auth %s: %d", p, w.Code)
		}
	}
	login := func(password string) *httptest.ResponseRecorder {
		return do("POST", "/api/auth/login", `{"username":"admin","password":"`+password+`"}`, entry)
	}
	w := login("password123")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 2 || cookies[1].Name != "panel_entry" || cookies[1].MaxAge != -1 {
		t.Fatal("login should clear the entry cookie")
	}
	token := cookies[0]
	if token.Secure || !token.HttpOnly || token.SameSite != http.SameSiteStrictMode {
		t.Fatal(token)
	}
	if w := do("GET", "/", "", token); w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Body.String(), `data-auth="1"`) {
		t.Fatal("panel bootstrap should identify an authenticated browser session")
	}
	for _, path := range []string{"/", "/websites", "/api/auth/me"} {
		if w := do("GET", path, "", token); w.Code != http.StatusOK {
			t.Fatalf("authenticated access without entry %s: %d", path, w.Code)
		}
	}
	w = do("PUT", "/api/settings/network", `{"entry":"12345"}`, token)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"loginRequired":false`) || !strings.Contains(w.Body.String(), origin+"/12345") || cfg.Current().Entry != "12345" || cfg.Current().PublicURL != "" {
		t.Fatalf("change entry: %d %s", w.Code, w.Body.String())
	}
	if do("GET", "/api/auth/me", "", token).Code != 200 {
		t.Fatal("changing the entry revoked a valid session")
	}
	if do("GET", "/login", "", entry).Code != 404 {
		t.Fatal("old entry cookie is still accepted")
	}
	entry = visitEntry(t, r, origin, cfg.Current().Entry)
	w = do("POST", "/api/auth/password", `{"oldPassword":"password123","newPassword":"newPassword123"}`, entry, token)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if do("GET", "/api/auth/me", "", entry, token).Code != 401 {
		t.Fatal("password did not revoke")
	}
	w = login("newPassword123")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	token = w.Result().Cookies()[0]
	if do("POST", "/api/auth/logout", "", entry, token).Code != 200 {
		t.Fatal("logout failed")
	}
	if do("GET", "/api/auth/me", "", entry, token).Code != 401 {
		t.Fatal("logout did not revoke")
	}
	if do("GET", "/login", "", token).Code != 404 {
		t.Fatal("revoked token opened the login page")
	}
	logs, _, err := store.QueryOpLogs(db, store.OpLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) < 4 {
		t.Fatal("missing audit")
	}
	for _, log := range logs {
		if strings.Contains(log.Target, "password") || strings.Contains(log.ErrorMsg, "password123") {
			t.Fatal("secret audit")
		}
	}
}
