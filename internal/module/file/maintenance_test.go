package file

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
)

func TestInteractiveInstallProtection(t *testing.T) {
	m, root := fixture(t)
	install := m.cfg.InstallDir
	if err := m.db.AutoMigrate(&fileNote{}); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(install, "apps", "mysql", "default", "data", "ibdata1")
	secret := filepath.Join(install, "data", "panel.db")
	snapshot := filepath.Join(install, ".snapshots", "previous", "data", "settings.json")
	certificate := filepath.Join(install, "data", "panel-ssl", "fullchain.pem")
	combined := filepath.Join(filepath.Dir(certificate), "combined.pem")
	for _, path := range []string{dbPath, secret, snapshot} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("file contents"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(certificate), 0700); err != nil {
		t.Fatal(err)
	}
	tls := httptest.NewTLSServer(http.NotFoundHandler())
	defer tls.Close()
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tls.Certificate().Raw})
	if err := os.WriteFile(certificate, certPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(combined, append(certPEM, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte{1}})...), 0600); err != nil {
		t.Fatal(err)
	}
	app := gin.New()
	app.Use(func(c *gin.Context) {
		session := auth.Session{User: store.User{ID: 1, Role: "admin"}, Token: c.GetHeader("X-Test-Session")}
		if session.Token == "operator" {
			session.User.Role, session.User.Permissions = "user", "file"
		}
		c.Set("panel.session", session)
	})
	m.Routes(app.Group(""))
	send := func(method, endpoint, token, contentType string, body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/files"+endpoint, body)
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-Test-Session", token)
		result := httptest.NewRecorder()
		app.ServeHTTP(result, req)
		return result
	}
	sendJSON := func(method, endpoint, token string, value any) *httptest.ResponseRecorder {
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return send(method, endpoint, token, "application/json", bytes.NewReader(body))
	}
	request := func(method, endpoint, token, path string) *httptest.ResponseRecorder {
		if method == http.MethodPut {
			return sendJSON(method, endpoint, token, map[string]string{"path": path, "content": "maintenance edit"})
		}
		return send(method, endpoint+"?path="+url.QueryEscape(path), token, "", nil)
	}
	for _, tc := range []struct {
		name, method, endpoint, token, path string
		status                              int
	}{
		{"administrator lists install", "GET", "/list", "admin", install, http.StatusOK},
		{"administrator downloads business data", "GET", "/download", "admin", dbPath, http.StatusOK},
		{"cannot archive the install", "HEAD", "/download", "admin", install, http.StatusForbidden},
		{"operator cannot enter install", "GET", "/list", "operator", install, http.StatusForbidden},
		{"panel database remains protected", "GET", "/download", "admin", secret, http.StatusForbidden},
		{"upgrade snapshot remains protected", "GET", "/download", "admin", snapshot, http.StatusForbidden},
		{"public certificate downloadable", "GET", "/download", "admin", certificate, http.StatusOK},
		{"certificate with private key protected", "GET", "/download", "admin", combined, http.StatusForbidden},
		{"write requires maintenance", "PUT", "/content", "admin", dbPath, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := request(tc.method, tc.endpoint, tc.token, tc.path)
			if result.Code != tc.status {
				t.Fatalf("HTTP %d, want %d: %s", result.Code, tc.status, result.Body)
			}
		})
	}
	m.maintenance.set("admin", time.Now().Add(time.Hour))
	if result := request("PUT", "/content", "admin", dbPath); result.Code != http.StatusOK {
		t.Fatalf("maintenance write: %d %s", result.Code, result.Body)
	}
	for _, target := range []struct{ session, path string }{{"other-admin", dbPath}, {"admin", secret}} {
		if result := request("PUT", "/content", target.session, target.path); result.Code != http.StatusForbidden {
			t.Fatalf("maintenance restriction: %d %s", result.Code, result.Body)
		}
	}
	for _, state := range []string{"closed", "expired"} {
		t.Run(state, func(t *testing.T) {
			m.maintenance.set("admin", time.Now().Add(time.Hour))
			target := state + "-upload.txt"
			begin := sendJSON("POST", "/uploads", "admin", map[string]any{
				"dir": filepath.Dir(dbPath), "path": target, "size": 4, "fingerprint": state,
			})
			var started struct{ Data struct{ ID string } }
			if err := json.Unmarshal(begin.Body.Bytes(), &started); err != nil || started.Data.ID == "" {
				t.Fatalf("begin upload: HTTP %d %s", begin.Code, begin.Body)
			}
			upload := "/uploads/" + started.Data.ID
			if chunk := send("PATCH", upload+"?offset=0", "admin", "application/octet-stream", strings.NewReader("test")); chunk.Code != http.StatusOK {
				t.Fatalf("append chunk: HTTP %d %s", chunk.Code, chunk.Body)
			}

			if state == "closed" {
				closed := sendJSON("PUT", "/protection", "admin", map[string]bool{"enabled": true})
				if closed.Code != http.StatusOK {
					t.Fatalf("close maintenance: HTTP %d %s", closed.Code, closed.Body)
				}
			} else {
				m.maintenance.set("admin", time.Now().Add(-time.Second))
			}

			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			if err := form.WriteField("dir", filepath.Dir(dbPath)); err != nil {
				t.Fatal(err)
			}
			part, err := form.CreateFormFile("files[]", target)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = io.WriteString(part, "upload"); err != nil {
				t.Fatal(err)
			}
			if err = form.Close(); err != nil {
				t.Fatal(err)
			}
			for name, result := range map[string]*httptest.ResponseRecorder{
				"edit":          request("PUT", "/content", "admin", dbPath),
				"delete":        sendJSON("POST", "/delete", "admin", map[string]any{"paths": []string{dbPath}, "permanent": true}),
				"move out":      sendJSON("POST", "/move", "admin", map[string]any{"paths": []string{dbPath}, "dest": root}),
				"rename":        sendJSON("POST", "/rename", "admin", map[string]string{"path": dbPath, "newName": "renamed"}),
				"upload":        send("POST", "/upload", "admin", form.FormDataContentType(), &body),
				"append chunk":  send("PATCH", upload+"?offset=4", "admin", "application/octet-stream", strings.NewReader("x")),
				"finish upload": send("POST", upload+"/finish", "admin", "", nil),
			} {
				if result.Code != http.StatusForbidden {
					t.Errorf("%s: HTTP %d %s", name, result.Code, result.Body)
				}
			}
			for _, path := range []string{filepath.Join(filepath.Dir(dbPath), target), filepath.Join(root, filepath.Base(dbPath))} {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected destination %s: %v", path, err)
				}
			}
			listed := request("GET", "/list", "admin", filepath.Dir(dbPath))
			if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"readOnly":true`) {
				t.Errorf("browse: HTTP %d %s", listed.Code, listed.Body)
			}
			download := request("GET", "/download", "admin", dbPath)
			if download.Code != http.StatusOK || download.Body.String() != "maintenance edit" {
				t.Errorf("download: HTTP %d %s", download.Code, download.Body)
			}
		})
	}
}

type closingReader struct {
	*strings.Reader
	beforeRead func()
}

func (r closingReader) Read(p []byte) (int, error) {
	r.beforeRead()
	return r.Reader.Read(p)
}

func TestMaintenanceRecheckedBeforePublishingFile(t *testing.T) {
	m, _ := fixture(t)
	path := filepath.Join(m.cfg.InstallDir, "existing.txt")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, end := range []string{"closed", "expired", "reopened"} {
		t.Run(end, func(t *testing.T) {
			m.maintenance.set("admin", time.Now().Add(time.Hour))
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("panel.session", auth.Session{User: store.User{ID: 1, Role: "admin"}, Token: "admin"})
			m.interactive(func(operation *Module, _ *gin.Context) {
				reader := closingReader{Reader: strings.NewReader("new"), beforeRead: func() {
					switch end {
					case "closed":
						m.maintenance.set("admin", time.Time{})
					case "expired":
						m.maintenance.set("admin", time.Now().Add(-time.Second))
					case "reopened":
						m.maintenance.set("admin", time.Now().Add(2*time.Hour))
					}
				}}
				if err := operation.atomic(context.Background(), path, reader, true, 1024, 0600); !errors.Is(err, pathsafe.ErrProtected) {
					t.Errorf("expected protected at publish time, got %v", err)
				}
			}, true)(c)
			if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
				t.Fatalf("existing file changed: %q, %v", data, err)
			}
		})
	}
}
