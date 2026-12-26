package deploy

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func TestVerifyWebhookSignature(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main"}`)
	secret := "super-secret-token"
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	// GitHub HMAC
	h := http.Header{"X-Hub-Signature-256": {sig}}
	if !verifyWebhookSignature(h, body, secret) {
		t.Fatal("expected GitHub HMAC signature to pass")
	}
	// Gitee token
	if !verifyWebhookSignature(http.Header{"X-Gitee-Token": {secret}}, body, secret) {
		t.Fatal("expected Gitee token to pass")
	}
	// GitLab token
	if !verifyWebhookSignature(http.Header{"X-Gitlab-Token": {secret}}, body, secret) {
		t.Fatal("expected GitLab token to pass")
	}
	// Bearer token
	if !verifyWebhookSignature(http.Header{"Authorization": {"Bearer " + secret}}, body, secret) {
		t.Fatal("expected Bearer token to pass")
	}
	// Invalid signature rejected
	if verifyWebhookSignature(http.Header{"X-Hub-Signature-256": {"sha256=deadbeef"}}, body, secret) {
		t.Fatal("expected bad signature to fail")
	}
	if verifyWebhookSignature(http.Header{}, body, secret) {
		t.Fatal("expected missing signature to fail")
	}
}

func TestDeployAndRollbackEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	gin.SetMode(gin.TestMode)

	tmp := t.TempDir()
	db, err := store.Open(filepath.Join(tmp, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	_ = db.AutoMigrate(&store.Website{}, &store.Task{})

	cfg, err := config.New(tmp)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tasks, err := task.New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tasks.Close)

	// Create target website directory & DB record
	siteRoot := filepath.Join(tmp, "site-root")
	if err := os.MkdirAll(siteRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&store.Website{ID: "site-1", Name: "demo.example.com", Root: siteRoot, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}

	// Create local git repo with v1 commit
	repoDir := filepath.Join(tmp, "repo")
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main", repoDir)
	_ = os.WriteFile(filepath.Join(repoDir, "index.html"), []byte("<h1>v1</h1>"), 0o644)
	runGit("-C", repoDir, "add", ".")
	runGit("-C", repoDir, "commit", "-m", "release v1")

	mod, err := New(db, cfg, tasks, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if !strings.HasPrefix(c.Request.URL.Path, "/api/deploy/webhooks/") {
			c.Set("panel.session", auth.Session{
				Token: "admin-sess",
				User:  store.User{ID: 1, Username: "admin", Role: "admin", Permissions: "*"},
			})
		}
		c.Next()
	})
	mod.Routes(r.Group(""))

	// Create pipeline directly (bypassing URL scheme check for local temp repo test)
	tokEnc, _ := store.Encrypt(cfg.Current().AESKey, "hook-secret-123")
	p := Pipeline{
		ID:              "pipe-1",
		Name:            "Demo CI",
		TargetType:      "website",
		TargetID:        "site-1",
		TargetName:      "demo.example.com",
		TargetPath:      siteRoot,
		RepoURL:         repoDir,
		Branch:          "main",
		AuthType:        "none",
		KeepReleases:    3,
		WebhookTokenEnc: tokEnc,
		Enabled:         true,
	}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}

	waitSuccess := func(releaseID string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var rel Release
			if db.First(&rel, "id = ?", releaseID).Error == nil && rel.Status != "running" {
				if rel.Status != "success" {
					t.Fatalf("release %s failed: %s", releaseID, rel.ErrorMsg)
				}
				var tr store.Task
				if rel.TaskID == "" || (db.First(&tr, "id = ?", rel.TaskID).Error == nil && tr.Status != "running") {
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("release %s timed out", releaseID)
	}

	// 1. Trigger v1 via Webhook (wrong branch ignored)
	ignW := httptest.NewRecorder()
	ignReq := httptest.NewRequest(http.MethodPost, "/api/deploy/webhooks/pipe-1", bytes.NewReader([]byte(`{"ref":"refs/heads/dev"}`)))
	ignReq.Header.Set("X-Gitee-Token", "hook-secret-123")
	r.ServeHTTP(ignW, ignReq)
	if ignW.Code != http.StatusOK || !strings.Contains(ignW.Body.String(), `"ignored":true`) {
		t.Fatalf("expected branch mismatch ignored, got %d %s", ignW.Code, ignW.Body.String())
	}

	// 2. Trigger v1 via Webhook (matching main branch)
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/api/deploy/webhooks/pipe-1", bytes.NewReader([]byte(`{"ref":"refs/heads/main"}`)))
	req1.Header.Set("X-Gitee-Token", "hook-secret-123")
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("webhook v1 failed: %d %s", w1.Code, w1.Body.String())
	}
	var resp1 struct {
		Data struct {
			ReleaseID string `json:"releaseId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)
	waitSuccess(resp1.Data.ReleaseID)
	got1, _ := os.ReadFile(filepath.Join(siteRoot, "index.html"))
	if string(got1) != "<h1>v1</h1>" {
		t.Fatalf("expected v1 content, got %q", got1)
	}

	// 3. Push v2 commit (including a nested file) and trigger manual deploy
	_ = os.WriteFile(filepath.Join(repoDir, "index.html"), []byte("<h1>v2</h1>"), 0o644)
	_ = os.MkdirAll(filepath.Join(repoDir, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(repoDir, "assets", "v2.js"), []byte("console.log('v2')"), 0o644)
	runGit("-C", repoDir, "add", ".")
	runGit("-C", repoDir, "commit", "-m", "release v2")

	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/api/deploy/pipelines/pipe-1/trigger", nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("manual v2 failed: %d %s", w2.Code, w2.Body.String())
	}
	var resp2 struct {
		Data struct {
			ReleaseID string `json:"releaseId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	waitSuccess(resp2.Data.ReleaseID)
	got2, _ := os.ReadFile(filepath.Join(siteRoot, "index.html"))
	if string(got2) != "<h1>v2</h1>" {
		t.Fatalf("expected v2 content, got %q", got2)
	}

	// 4. One-click rollback to v1!
	rbW := httptest.NewRecorder()
	r.ServeHTTP(rbW, httptest.NewRequest(http.MethodPost, "/api/deploy/pipelines/pipe-1/releases/"+resp1.Data.ReleaseID+"/rollback", nil))
	if rbW.Code != http.StatusOK {
		t.Fatalf("rollback failed: %d %s", rbW.Code, rbW.Body.String())
	}
	var rbResp struct {
		Data struct {
			ReleaseID string `json:"releaseId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rbW.Body.Bytes(), &rbResp)
	waitSuccess(rbResp.Data.ReleaseID)
	gotRB, _ := os.ReadFile(filepath.Join(siteRoot, "index.html"))
	if string(gotRB) != "<h1>v1</h1>" {
		t.Fatalf("expected rolled-back v1 content, got %q", gotRB)
	}
	if _, err := os.Stat(filepath.Join(siteRoot, "assets", "v2.js")); !os.IsNotExist(err) {
		t.Fatalf("expected nested v2.js to be removed after rollback, got err=%v", err)
	}
}
