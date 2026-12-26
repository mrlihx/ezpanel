package backup

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func TestGDriveTestUploadOpenDeleteAndEditPreserveSecrets(t *testing.T) {
	var (
		mu             sync.Mutex
		folders        = map[string]string{"root:ezpanel": "fld-ezpanel"} // parent:name -> id
		files          = map[string][]byte{}                              // fileID -> bytes
		fileByParent   = map[string]string{}                              // parent:name -> fileID
		uploadSessions = map[string]struct {
			parent string
			name   string
			buf    bytes.Buffer
			chunks int
		}{}
		seq int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/gdrive/refresh":
			var body struct {
				RefreshToken string `json:"refresh_token"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.RefreshToken != "1//rtok-456" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ya29.test-token"})
			return

		case r.Header.Get("Authorization") != "Bearer ya29.test-token" && !strings.HasPrefix(r.URL.Path, "/resumable/"):
			w.WriteHeader(http.StatusUnauthorized)
			return

		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/about":
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"emailAddress": "boss@example.com"}})
			return

		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/files/fld-target":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "fld-target", "mimeType": gdriveFolderMimeType, "trashed": false})
			return

		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/files/fld-trashed":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "fld-trashed", "mimeType": gdriveFolderMimeType, "trashed": true})
			return

		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/files":
			q := r.URL.Query().Get("q")
			mu.Lock()
			defer mu.Unlock()
			var matched []map[string]string
			if strings.Contains(q, "mimeType = '"+gdriveFolderMimeType+"'") {
				for k, id := range folders {
					parts := strings.SplitN(k, ":", 2)
					if strings.Contains(q, "'"+parts[0]+"' in parents") && strings.Contains(q, "name = '"+parts[1]+"'") {
						matched = append(matched, map[string]string{"id": id, "name": parts[1]})
					}
				}
			} else {
				for k, id := range fileByParent {
					parts := strings.SplitN(k, ":", 2)
					if strings.Contains(q, "'"+parts[0]+"' in parents") && strings.Contains(q, "name = '"+parts[1]+"'") {
						matched = append(matched, map[string]string{"id": id, "name": parts[1]})
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"files": matched})
			return

		case r.Method == http.MethodPost && r.URL.Path == "/drive/v3/files":
			var body struct {
				Name    string   `json:"name"`
				Parents []string `json:"parents"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			seq++
			id := fmt.Sprintf("fld-%d", seq)
			folders[body.Parents[0]+":"+body.Name] = id
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id})
			return

		case r.Method == http.MethodPost && r.URL.Path == "/upload/drive/v3/files":
			var body struct {
				Name    string   `json:"name"`
				Parents []string `json:"parents"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			seq++
			sid := fmt.Sprintf("sess-%d", seq)
			uploadSessions[sid] = struct {
				parent string
				name   string
				buf    bytes.Buffer
				chunks int
			}{parent: body.Parents[0], name: body.Name}
			mu.Unlock()
			w.Header().Set("Location", "http://"+r.Host+"/resumable/"+sid)
			w.WriteHeader(http.StatusOK)
			return

		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/resumable/"):
			sid := strings.TrimPrefix(r.URL.Path, "/resumable/")
			chunk, _ := io.ReadAll(r.Body)
			cr := r.Header.Get("Content-Range")
			mu.Lock()
			sess := uploadSessions[sid]
			sess.buf.Write(chunk)
			sess.chunks++
			uploadSessions[sid] = sess
			if strings.HasSuffix(cr, "/*") {
				mu.Unlock()
				w.WriteHeader(http.StatusPermanentRedirect)
				return
			}
			seq++
			fid := fmt.Sprintf("file-%d", seq)
			files[fid] = append([]byte(nil), sess.buf.Bytes()...)
			fileByParent[sess.parent+":"+sess.name] = fid
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"id": fid})
			return

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/drive/v3/files/") && r.URL.Query().Get("alt") == "media":
			fid := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
			mu.Lock()
			data, ok := files[fid]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
			return

		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/drive/v3/files/"):
			fid := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
			mu.Lock()
			delete(files, fid)
			for k, v := range fileByParent {
				if v == fid {
					delete(fileByParent, k)
				}
			}
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	t.Setenv("EZPANEL_GDRIVE_OAUTH_RELAY", srv.URL)
	origAPIBase, origChunk := gdriveAPIBaseURL, gdriveChunkSize
	gdriveAPIBaseURL = srv.URL
	gdriveChunkSize = 256 << 10 // 256 KiB for multi-chunk test
	t.Cleanup(func() {
		gdriveAPIBaseURL, gdriveChunkSize = origAPIBase, origChunk
	})

	db, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&backupChannel{}); err != nil {
		t.Fatal(err)
	}
	aesKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("a"), 32))
	oauth := newGDriveOAuthStore()
	storage := &channelStorage{webDAVClient: srv.Client(), db: db, key: aesKey, oauth: oauth}
	grantID := oauth.putGrant(gdriveOAuthGrant{
		UserID:       1,
		RelayURL:     srv.URL,
		RefreshToken: "1//rtok-456",
		Email:        "boss@example.com",
	})

	prefix := "ezpanel"
	target, err := storage.draft(channelInput{
		Name:         "My GDrive",
		Protocol:     "gdrive",
		OAuthGrantID: grantID,
		FolderID:     "fld-target",
		Directory:    &prefix,
		Enabled:      true,
	}, backupChannel{})
	if err != nil {
		t.Fatalf("draft failed: %v", err)
	}
	row := target.backupChannel
	row.ID = "ch-gdrive-1"
	row.Secret, err = store.Encrypt(aesKey, target.password)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	// 1. Test connection with valid FolderID
	ctx := context.Background()
	if err := target.test(ctx); err != nil {
		t.Fatalf("gdrive test with folderId failed: %v", err)
	}

	// 2. Test connection with trashed FolderID fails
	badTarget, err := storage.draft(channelInput{
		Name: "Trashed", Protocol: "gdrive", OAuthGrantID: grantID, FolderID: "fld-trashed",
	}, backupChannel{})
	if err != nil {
		t.Fatal(err)
	}
	if err := badTarget.test(ctx); err == nil {
		t.Fatal("expected trashed folder to fail connection test")
	}

	// 3. Multi-chunk resumable upload (621 KiB -> 3 chunks)
	payload := bytes.Repeat([]byte("EZPANEL-GDRIVE-BACKUP-DATA-"), 23000)
	key, err := storage.Upload(ctx, row.ID, "site/demo/backup.tar.gz", bytes.NewReader(payload))
	if err != nil || key != "site/demo/backup.tar.gz" {
		t.Fatalf("upload failed: key=%q err=%v", key, err)
	}
	mu.Lock()
	var totalChunks int
	for _, s := range uploadSessions {
		totalChunks += s.chunks
	}
	mu.Unlock()
	if totalChunks != 3 {
		t.Fatalf("expected 3 resumable chunks for 621 KiB payload, got %d", totalChunks)
	}

	// 4. Duplicate upload rejected
	if _, err := storage.Upload(ctx, row.ID, "site/demo/backup.tar.gz", bytes.NewReader([]byte("dup"))); err == nil {
		t.Fatal("expected duplicate file upload to be rejected")
	}

	// 5. Streaming download matches exact bytes
	rc, err := storage.Open(ctx, row.ID, "site/demo/backup.tar.gz")
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("downloaded content mismatch: len=%d want=%d err=%v", len(got), len(payload), err)
	}

	// 6. Delete + idempotent second delete + Open returns os.ErrNotExist
	if err := storage.Delete(ctx, row.ID, "site/demo/backup.tar.gz"); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if err := storage.Delete(ctx, row.ID, "site/demo/backup.tar.gz"); err != nil {
		t.Fatalf("second idempotent delete failed: %v", err)
	}
	if _, err := storage.Open(ctx, row.ID, "site/demo/backup.tar.gz"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist after delete, got %v", err)
	}

	// 7. Edit preserving saved OAuth credentials without re-authorizing
	edited, err := storage.draft(channelInput{
		Name: "My GDrive Renamed", Protocol: "gdrive", FolderID: "fld-target", Directory: &prefix, Enabled: true,
	}, row)
	if err != nil {
		t.Fatalf("edit preserving secrets failed: %v", err)
	}
	if err := edited.test(ctx); err != nil {
		t.Fatalf("edited channel with preserved secrets failed test: %v", err)
	}
}

func TestGDriveOAuthRelayFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	relaySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/gdrive/claim":
			var body struct {
				Ticket string `json:"ticket"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Ticket != "sealed-ticket-xyz" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_ticket"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"refresh_token": "1//relay-refresh-999",
				"email":         "relay-boss@gmail.com",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/gdrive/refresh":
			var body struct {
				RefreshToken string `json:"refresh_token"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.RefreshToken != "1//relay-refresh-999" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ya29.relay-access"})
		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/about":
			if r.Header.Get("Authorization") != "Bearer ya29.relay-access" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"emailAddress": "relay-boss@gmail.com"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer relaySrv.Close()

	t.Setenv("EZPANEL_GDRIVE_OAUTH_RELAY", relaySrv.URL)
	origAPI := gdriveAPIBaseURL
	gdriveAPIBaseURL = relaySrv.URL
	t.Cleanup(func() { gdriveAPIBaseURL = origAPI })

	db, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	_ = db.AutoMigrate(&backupChannel{})
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(db, cfg, nil, nil, nil)
	m.channels.webDAVClient = relaySrv.Client()

	r := gin.New()
	r.Use(func(c *gin.Context) {
		if c.Request.URL.Path != gdriveOAuthCallbackPath {
			c.Set("panel.session", auth.Session{
				Token: "admin-sess",
				User:  store.User{ID: 1, Username: "admin", Role: "admin", Permissions: "*"},
			})
		}
		c.Next()
	})
	m.Routes(r.Group(""))

	// 1. Start OAuth on a private LAN IP
	startW := httptest.NewRecorder()
	startReq := httptest.NewRequest(http.MethodPost, "http://192.168.10.97:8513/api/backups/channels/gdrive/oauth/start", nil)
	r.ServeHTTP(startW, startReq)
	if startW.Code != http.StatusOK {
		t.Fatalf("relay start failed: %d %s", startW.Code, startW.Body.String())
	}
	var startResp struct {
		Data struct {
			AuthURL string `json:"authUrl"`
		} `json:"data"`
	}
	_ = json.Unmarshal(startW.Body.Bytes(), &startResp)
	parsed, err := url.Parse(startResp.Data.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	state := parsed.Query().Get("state")
	if state == "" || parsed.Query().Get("return_to") != "http://192.168.10.97:8513/api/backups/channels/gdrive/oauth/callback" {
		t.Fatalf("unexpected relay authUrl: %s", startResp.Data.AuthURL)
	}

	// 2. Cross-site 302 callback (WITHOUT session cookie) redeems sealed ticket -> returns grantId + email
	cbW := httptest.NewRecorder()
	r.ServeHTTP(cbW, httptest.NewRequest(http.MethodGet, "http://192.168.10.97:8513/api/backups/channels/gdrive/oauth/callback?ticket=sealed-ticket-xyz&state="+state, nil))
	if cbW.Code != http.StatusOK || !strings.Contains(cbW.Body.String(), `"relay-boss@gmail.com"`) {
		t.Fatalf("relay callback failed: %d %s", cbW.Code, cbW.Body.String())
	}
	gm := regexp.MustCompile(`"grantId":"([0-9a-f]+)"`).FindStringSubmatch(cbW.Body.String())
	if len(gm) != 2 {
		t.Fatalf("grantId missing from relay callback page: %s", cbW.Body.String())
	}

	// 3. Replaying the same state must fail
	cbReplay := httptest.NewRecorder()
	r.ServeHTTP(cbReplay, httptest.NewRequest(http.MethodGet, "http://192.168.10.97:8513/api/backups/channels/gdrive/oauth/callback?ticket=sealed-ticket-xyz&state="+state, nil))
	if !strings.Contains(cbReplay.Body.String(), `"ok":false`) {
		t.Fatalf("replayed state should fail: %s", cbReplay.Body.String())
	}

	// 4. Save channel with oauthGrantId
	saveW := httptest.NewRecorder()
	saveReq := httptest.NewRequest(http.MethodPost, "http://192.168.10.97:8513/api/backups/channels",
		strings.NewReader(`{"name":"Relay GDrive","protocol":"gdrive","oauthGrantId":"`+gm[1]+`","enabled":true}`))
	saveReq.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(saveW, saveReq)
	if saveW.Code != http.StatusOK || !strings.Contains(saveW.Body.String(), `"account":"relay-boss@gmail.com"`) {
		t.Fatalf("relay save failed: %d %s", saveW.Code, saveW.Body.String())
	}
	var saveResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(saveW.Body.Bytes(), &saveResp)

	// 5. Test saved channel refreshes token via relay /gdrive/refresh
	testW := httptest.NewRecorder()
	testReq := httptest.NewRequest(http.MethodPost, "http://192.168.10.97:8513/api/backups/channels/test",
		strings.NewReader(`{"id":"`+saveResp.Data.ID+`"}`))
	testReq.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(testW, testReq)
	if testW.Code != http.StatusOK {
		t.Fatalf("relay test connection failed: %d %s", testW.Code, testW.Body.String())
	}
}
