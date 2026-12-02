package alerts

import (
	"bytes"
	"encoding/json"
	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/store"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestUptimeCRUDAndCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	t.Cleanup(func() { conn.Close() })
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(db, cfg, pkgmgr.New(), nil)
	t.Cleanup(m.StopUptime)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{Token: "test-session", User: store.User{ID: 1, Role: "admin"}})
	})
	m.Routes(router.Group(""))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	// Create target
	body, _ := json.Marshal(map[string]any{
		"name":            "Local Test",
		"type":            "http",
		"target":          srv.URL,
		"intervalSeconds": 60,
		"timeoutSeconds":  5,
		"expectedStatus":  200,
		"certWarnDays":    14,
		"enabled":         true,
		"channelIds":      []string{},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/alerts/uptime", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("create failed: %d %s", res.Code, res.Body.String())
	}
	var created struct {
		Code int          `json:"code"`
		Data UptimeTarget `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Data.ID == "" || created.Data.LastStatus != uptimeStatusUnknown {
		t.Fatalf("unexpected created target: %+v", created.Data)
	}

	// Immediate check
	checkRes := httptest.NewRecorder()
	router.ServeHTTP(checkRes, httptest.NewRequest(http.MethodPost, "/api/alerts/uptime/"+created.Data.ID+"/check", nil))
	if checkRes.Code != http.StatusOK {
		t.Fatalf("check failed: %d %s", checkRes.Code, checkRes.Body.String())
	}
	var checkPayload struct {
		Code int         `json:"code"`
		Data UptimeCheck `json:"data"`
	}
	if err := json.Unmarshal(checkRes.Body.Bytes(), &checkPayload); err != nil {
		t.Fatal(err)
	}
	if checkPayload.Data.Status != uptimeStatusUp || checkPayload.Data.StatusCode != 200 {
		t.Fatalf("expected up/200, got %+v", checkPayload.Data)
	}

	// History
	histRes := httptest.NewRecorder()
	router.ServeHTTP(histRes, httptest.NewRequest(http.MethodGet, "/api/alerts/uptime/"+created.Data.ID+"/history", nil))
	if histRes.Code != http.StatusOK {
		t.Fatalf("history failed: %d %s", histRes.Code, histRes.Body.String())
	}
	var histPayload struct {
		Code int `json:"code"`
		Data struct {
			List []UptimeCheck `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(histRes.Body.Bytes(), &histPayload); err != nil {
		t.Fatal(err)
	}
	if len(histPayload.Data.List) != 1 {
		t.Fatalf("expected 1 history item, got %d", len(histPayload.Data.List))
	}

	// Delete
	delRes := httptest.NewRecorder()
	router.ServeHTTP(delRes, httptest.NewRequest(http.MethodDelete, "/api/alerts/uptime/"+created.Data.ID, nil))
	if delRes.Code != http.StatusOK {
		t.Fatalf("delete failed: %d %s", delRes.Code, delRes.Body.String())
	}
}
