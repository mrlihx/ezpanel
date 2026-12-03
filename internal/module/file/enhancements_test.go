package file

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"ezpanel/internal/auth"
	"ezpanel/internal/store"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDiskUsageEndpoint(t *testing.T) {
	m, root := fixture(t)
	r := fileAdminRouter()
	m.Routes(r.Group(""))

	dir := filepath.Join(root, "usage")
	sub := filepath.Join(dir, "subdir")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "big.bin"), make([]byte, 300), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "small.txt"), make([]byte, 100), 0644); err != nil {
		t.Fatal(err)
	}

	w := fileFeatureRequest(r, "GET", "/api/files/disk-usage?path="+url.QueryEscape(dir), "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			TotalSize int64           `json:"totalSize"`
			Items     []DiskUsageItem `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.TotalSize != 400 || len(resp.Data.Items) != 2 {
		t.Fatalf("unexpected disk usage: %+v", resp.Data)
	}
	if resp.Data.Items[0].Name != "subdir" || resp.Data.Items[0].Size != 300 || resp.Data.Items[0].Percent != 75 {
		t.Fatalf("unexpected first item: %+v", resp.Data.Items[0])
	}
}

func TestDiffFilesEndpoint(t *testing.T) {
	m, root := fixture(t)
	r := fileAdminRouter()
	m.Routes(r.Group(""))

	fileA := filepath.Join(root, "a.txt")
	fileB := filepath.Join(root, "b.txt")
	_ = os.WriteFile(fileA, []byte("line1\nline2\nline3\n"), 0644)
	_ = os.WriteFile(fileB, []byte("line1\nline2-mod\nline3\nline4\n"), 0644)

	body, _ := json.Marshal(map[string]string{"pathA": fileA, "pathB": fileB})
	w := fileFeatureRequest(r, "POST", "/api/files/diff", string(body))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Added   int        `json:"added"`
			Removed int        `json:"removed"`
			Lines   []DiffLine `json:"lines"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.Added != 2 || resp.Data.Removed != 1 {
		t.Fatalf("unexpected diff stats: added=%d removed=%d", resp.Data.Added, resp.Data.Removed)
	}
}

func unlockShareRequest(r http.Handler, token, code string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/share/"+token+"/unlock", strings.NewReader(url.Values{"code": {code}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func shareDownloadRequest(r http.Handler, path string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestFileSharesFlow(t *testing.T) {
	m, root := fixture(t)
	r := fileAdminRouter()
	m.Routes(r.Group(""))
	m.RegisterPublicRoutes(r)

	target := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(target, []byte("hello share"), 0644); err != nil {
		t.Fatal(err)
	}

	createBody, _ := json.Marshal(map[string]any{
		"path":         target,
		"code":         "1234",
		"expireHours":  24,
		"maxDownloads": 1,
	})
	w := fileFeatureRequest(r, "POST", "/api/files/shares", string(createBody))
	if w.Code != http.StatusOK {
		t.Fatalf("create share failed: %d %s", w.Code, w.Body.String())
	}
	var created struct {
		Data FileShare `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.Data.Token == "" {
		t.Fatalf("invalid create response: %s", w.Body.String())
	}
	token := created.Data.Token

	// Without code -> HTML prompt
	w = fileFeatureRequest(r, "GET", "/share/"+token, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "请输入提取码") {
		t.Fatalf("expected code prompt, got %d %s", w.Code, w.Body.String())
	}

	// Wrong code -> error prompt
	w = unlockShareRequest(r, token, "wrong")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "提取码错误") {
		t.Fatalf("expected wrong code message, got %d %s", w.Code, w.Body.String())
	}

	// Valid code -> downloads file
	unlocked := unlockShareRequest(r, token, "1234")
	if unlocked.Code != http.StatusSeeOther || len(unlocked.Result().Cookies()) != 1 {
		t.Fatalf("expected redirect and a session cookie: %d %s", unlocked.Code, unlocked.Body.String())
	}
	w = shareDownloadRequest(r, "/share/"+token, unlocked.Result().Cookies())
	if w.Code != http.StatusOK || w.Body.String() != "hello share" {
		t.Fatalf("expected file download, got %d %q", w.Code, w.Body.String())
	}

	// Second download -> maxDownloads exceeded (410 Gone)
	w = shareDownloadRequest(r, "/share/"+token, unlocked.Result().Cookies())
	if w.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone, got %d", w.Code)
	}

	// List shares
	w = fileFeatureRequest(r, "GET", "/api/files/shares", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), token) {
		t.Fatalf("expected token in list, got %d %s", w.Code, w.Body.String())
	}

	// Delete share
	w = fileFeatureRequest(r, "DELETE", "/api/files/shares/"+token, "")
	if w.Code != http.StatusOK {
		t.Fatalf("delete share failed: %d %s", w.Code, w.Body.String())
	}
}

func TestFolderShareFlow(t *testing.T) {
	m, root := fixture(t)
	r := fileAdminRouter()
	m.Routes(r.Group(""))
	m.RegisterPublicRoutes(r)

	dir := filepath.Join(root, "shared-folder")
	sub := filepath.Join(dir, "nested")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("top file"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "deep.txt"), []byte("nested file"), 0644); err != nil {
		t.Fatal(err)
	}
	// Outside file to test path traversal
	if err := os.WriteFile(filepath.Join(root, "outside.txt"), []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}

	createBody, _ := json.Marshal(map[string]any{
		"path":       dir,
		"name":       "项目资料包",
		"expireDays": 0,
		"code":       "ab12",
	})
	w := fileFeatureRequest(r, "POST", "/api/files/shares", string(createBody))
	if w.Code != http.StatusOK {
		t.Fatalf("create folder share failed: %d %s", w.Code, w.Body.String())
	}
	var created struct {
		Data FileShare `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !created.Data.IsDir || created.Data.Name != "项目资料包" || created.Data.ExpiresAt != nil {
		t.Fatalf("unexpected folder share metadata: %+v", created.Data)
	}
	token := created.Data.Token

	// Without code -> code form
	w = fileFeatureRequest(r, "GET", "/share/"+token, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "请输入提取码") {
		t.Fatalf("expected code prompt for folder, got %d", w.Code)
	}

	unlocked := unlockShareRequest(r, token, "ab12")
	if unlocked.Code != http.StatusSeeOther {
		t.Fatal(unlocked.Body.String())
	}
	cookies := unlocked.Result().Cookies()
	// With code -> HTML directory listing
	w = shareDownloadRequest(r, "/share/"+token, cookies)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "项目资料包") ||
		!strings.Contains(w.Body.String(), "永久有效") ||
		!strings.Contains(w.Body.String(), "一键打包下载") ||
		!strings.Contains(w.Body.String(), "readme.txt") ||
		!strings.Contains(w.Body.String(), "nested/deep.txt") {
		t.Fatalf("unexpected dir page: %d %s", w.Code, w.Body.String())
	}

	// Download single file inside folder
	w = shareDownloadRequest(r, "/share/"+token+"/download?file="+url.QueryEscape("nested/deep.txt"), cookies)
	if w.Code != http.StatusOK || w.Body.String() != "nested file" {
		t.Fatalf("expected nested file download, got %d %q", w.Code, w.Body.String())
	}

	// Path traversal must be rejected
	w = shareDownloadRequest(r, "/share/"+token+"/download?file="+url.QueryEscape("../outside.txt"), cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for path traversal, got %d", w.Code)
	}

	large, err := os.Create(filepath.Join(dir, "large.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := large.Truncate(shareArchiveMaxBytes + 1); err != nil {
		large.Close()
		t.Fatal(err)
	}
	if err := large.Close(); err != nil {
		t.Fatal(err)
	}
	w = shareDownloadRequest(r, "/share/"+token+"/archive", cookies)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 over 500 MiB, got %d", w.Code)
	}
	if err := os.Remove(large.Name()); err != nil {
		t.Fatal(err)
	}
	// Archive download (.zip)
	w = shareDownloadRequest(r, "/share/"+token+"/archive", cookies)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "application/zip") {
		t.Fatalf("expected zip archive, got %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("invalid zip response: %v", err)
	}
	found := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		found[f.Name] = string(b)
	}
	if found["readme.txt"] != "top file" || found["nested/deep.txt"] != "nested file" {
		t.Fatalf("unexpected zip entries: %+v", found)
	}
}

func TestPublicShareRequiresOriginalObject(t *testing.T) {
	m, root := fixture(t)
	r := fileAdminRouter()
	m.Routes(r.Group(""))
	m.RegisterPublicRoutes(r)
	path := filepath.Join(root, "original.txt")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	request, _ := json.Marshal(map[string]string{"path": path})
	w := fileFeatureRequest(r, http.MethodPost, "/api/files/shares", string(request))
	var created struct{ Data FileShare }
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || w.Code != http.StatusOK || created.Data.Token == "" {
		t.Fatalf("share creation failed: %s", w.Body.String())
	}
	if err := os.Rename(path, filepath.Join(root, "original.saved")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if w := shareDownloadRequest(r, "/share/"+created.Data.Token, nil); w.Code != http.StatusGone {
		t.Fatalf("replacement must require a new share, got %d", w.Code)
	}
	if err := m.db.Create(&FileShare{Token: "legacy-share", FilePath: path, FileName: "original.txt"}).Error; err != nil {
		t.Fatal(err)
	}
	if w := shareDownloadRequest(r, "/share/legacy-share", nil); w.Code != http.StatusGone {
		t.Fatalf("legacy path-only share must require a new share, got %d", w.Code)
	}
}

func TestFileOpLogsEndpoint(t *testing.T) {
	m, root := fixture(t)
	cfg := m.cfg
	cfg.JWTSecret = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	authSvc, err := auth.New(m.db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	m.auth = authSvc
	r := fileAdminRouter()
	r.Use(authSvc.Audit("file"))
	m.Routes(r.Group(""))

	targetFile := filepath.Join(root, "audit-demo.txt")
	createBody, _ := json.Marshal(map[string]any{
		"path": targetFile,
		"type": "file",
	})
	w := fileFeatureRequest(r, "POST", "/api/files/create", string(createBody))
	if w.Code != http.StatusOK {
		t.Fatalf("create failed: %d %s", w.Code, w.Body.String())
	}

	saveBody, _ := json.Marshal(map[string]any{
		"path":    targetFile,
		"content": "hello audit",
	})
	w = fileFeatureRequest(r, "PUT", "/api/files/content", string(saveBody))
	if w.Code != http.StatusOK {
		t.Fatalf("save failed: %d %s", w.Code, w.Body.String())
	}

	// Query via /api/files/oplogs with ?page=1&size=20&keyword=
	w = fileFeatureRequest(r, "GET", "/api/files/oplogs?page=1&size=20&keyword="+url.QueryEscape("audit-demo.txt"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("list oplogs failed: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			List  []store.OpLog `json:"list"`
			Total int64         `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.Total != 2 || len(resp.Data.List) != 2 {
		t.Fatalf("expected 2 shared file oplogs (no duplicates), got total=%d list=%+v", resp.Data.Total, resp.Data.List)
	}
	if !strings.Contains(resp.Data.List[0].Target, "保存成功") || !strings.Contains(resp.Data.List[1].Target, "创建文件") {
		t.Fatalf("unexpected oplog targets: [0]=%q [1]=%q", resp.Data.List[0].Target, resp.Data.List[1].Target)
	}
}

func fileAdminRouter() *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/files/") {
			c.Set("panel.session", auth.Session{Token: "test-session", User: store.User{ID: 1, Role: "admin"}})
		}
	})
	return r
}
