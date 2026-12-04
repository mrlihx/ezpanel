package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

func TestDockerRoutesRegistration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := &Module{client: &http.Client{}}
	router := gin.New()
	m.Routes(router.Group(""))
	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/api/docker/prune", nil))
	if res.Code != http.StatusNotFound {
		t.Fatalf("retired global prune HTTP status = %d, want 404", res.Code)
	}
}

func TestDockerAppStoreCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := &Module{
		client: &http.Client{Transport: composeLogTestTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(`[
					{"Id":"c1","Names":["/ezapp-halo-1"],"Image":"halohub/halo:2.20","State":"running","Labels":{"com.docker.compose.project":"ezapp-halo"}}
				]`)),
			}, nil
		})},
	}
	router := gin.New()
	router.GET("/api/docker/appstore", m.listDockerAppStore)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/docker/appstore", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", res.Code, res.Body.String())
	}
	var payload struct {
		Code int `json:"code"`
		Data struct {
			List []DockerAppItem `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(payload.Data.List) < 28 {
		t.Fatalf("expected >= 28 apps, got %d", len(payload.Data.List))
	}
	byID := make(map[string]DockerAppItem, len(payload.Data.List))
	aiCount := 0
	for _, app := range payload.Data.List {
		if _, dup := byID[app.ID]; dup {
			t.Fatalf("duplicate app id %q", app.ID)
		}
		if app.ComposeTemplate == "" && app.Unavailable == "" || app.Image == "" || app.DefaultPort <= 0 {
			t.Fatalf("incomplete app spec for %q: %+v", app.ID, app)
		}
		if !strings.HasPrefix(app.RegistryURL, "https://") {
			t.Errorf("%s: invalid image repository link %q", app.ID, app.RegistryURL)
		}
		for _, field := range app.EnvFields {
			switch field.Key {
			case "TZ", "TIMEZONE", "GENERIC_TIMEZONE", "PAPERLESS_TIME_ZONE":
				t.Errorf("%s exposes a timezone field: %s", app.ID, field.Key)
			}
		}
		byID[app.ID] = app
		if app.Category == "AI/大模型" {
			aiCount++
		}
	}
	halo, ok := byID["halo"]
	if !ok {
		t.Fatalf("halo not found in catalog")
	}
	if !halo.Installed || halo.ProjectName != "ezapp-halo" {
		t.Fatalf("expected halo to be marked installed, got %+v", halo)
	}
	if aiCount < 7 {
		t.Fatalf("expected >= 7 AI/大模型 apps, got %d", aiCount)
	}
	requiredIDs := []string{
		"ollama", "open-webui", "one-api", "lobechat", "dify", "fastgpt", "anythingllm",
		"crossdesk-server",
		"immich", "jellyfin", "n8n", "grafana", "nginx-proxy-manager", "syncthing", "drawio",
	}
	for _, id := range requiredIDs {
		if _, exists := byID[id]; !exists {
			t.Fatalf("expected app %q in catalog", id)
		}
	}
	requestedApps := map[string]string{
		"建站/博客":  "flarum maxkey typecho",
		"网盘/文件":  "openlist cloudreve rustfs",
		"效率/工具":  "qinglong pagespy domain-admin rustdesk uptime-kuma adminer showdoc qbittorrent home-assistant jsonhero bitwarden code-server openvpn bind-webadmin teslamate bark-server gatus myip",
		"中间件":    "rabbitmq emqx keydb kafka nacos consul sentinel-dashboard apollo",
		"DevOps": "gitea gitlab onedev jenkins bytebase verdaccio registry nexus focalboard gogs goploy",
		"邮局":     "mailserver maddy axigen roundcube",
	}
	for category, ids := range requestedApps {
		for _, id := range strings.Fields(ids) {
			if app := byID[id]; app.Category != category {
				t.Errorf("%s: category = %q, want %q", id, app.Category, category)
			}
		}
	}
	cdServer := byID["crossdesk-server"]
	if cdServer.DefaultPort != 9099 || !strings.Contains(cdServer.ComposeTemplate, "coturn/coturn:4.17.2-r0-debian") || !strings.Contains(cdServer.ComposeTemplate, "network_mode: host") {
		t.Fatalf("unexpected crossdesk-server spec: %+v", cdServer)
	}
	for _, id := range []string{"crossdesk-web-client", "minio", "billionmail"} {
		if _, ok := byID[id]; ok {
			t.Errorf("removed app %q is still in the catalog", id)
		}
	}
}

func TestStoreVolumeHostMapping(t *testing.T) {
	const template = `services:
  setup:
    image: alpine
  app:
    image: alpine
    depends_on:
      setup:
        condition: service_completed_successfully
    volumes:
      - data:/app/data
      - ./config:/app/config
      - shared:/shared:ro
volumes:
  data:
  shared:
    external: true
`
	zoneFile := "/usr/share/zoneinfo/Asia/Shanghai"
	rendered, builds, err := storeComposeStorage(template, storeDataPath, zoneFile, storeImageSelection{})
	if err != nil || builds || !strings.Contains(rendered, "device: "+storeDataPath+"data") ||
		!strings.Contains(rendered, "./config:/app/config") || !strings.Contains(rendered, "external: true") ||
		strings.Count(rendered, "TZ: ${EZPANEL_STORE_TZ}") != 2 || !strings.Contains(rendered, zoneFile+":"+zoneFile+":ro") ||
		!strings.Contains(rendered, storeInitLabel+`: "true"`) {
		t.Fatalf("unexpected storage rendering: %v\n%s", err, rendered)
	}
	workDir := t.TempDir()
	if err := prepareStoreStorage(workDir, rendered); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(workDir, "volumes", "data")
	if st, err := os.Stat(data); err != nil || !st.IsDir() {
		t.Fatalf("application data directory missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, "volumes", "shared")); !os.IsNotExist(err) {
		t.Fatalf("external volume changed: %v", err)
	}
	seed := filepath.Join(data, "existing.txt")
	if err := os.WriteFile(seed, []byte("existing data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareStoreStorage(workDir, rendered); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(seed); err != nil || string(got) != "existing data" {
		t.Fatalf("retry changed existing data: %v", err)
	}
}

func TestRetiredStoreAppCannotDeploy(t *testing.T) {
	router := gin.New()
	router.POST("/deploy", (&Module{}).deployDockerApp)
	for _, app := range []string{"crossdesk-web-client", "minio", "bind-webadmin", "billionmail"} {
		req := httptest.NewRequest(http.MethodPost, "/deploy", strings.NewReader(`{"appId":"`+app+`"}`))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("%s: HTTP %d %s", app, res.Code, res.Body.String())
		}
	}
}

func TestStoreAddressAndCredentialDefaults(t *testing.T) {
	m := &Module{}
	lookupCount := 0
	m.SetPublicIP(func(context.Context) string {
		lookupCount++
		return "203.0.113.20"
	})
	fields := []AppEnvField{{Key: "EXTERNAL_IP", Address: "public"}}
	got := m.storeAddresses(context.Background(), fields, nil)
	if got["EXTERNAL_IP"] != "203.0.113.20" || lookupCount != 1 {
		t.Fatalf("public address was not resolved: %v, lookups: %d", got, lookupCount)
	}
	got = m.storeAddresses(context.Background(), fields, map[string]string{"EXTERNAL_IP": "198.51.100.42"})
	if len(got) != 0 || lookupCount != 1 {
		t.Fatalf("explicit override triggered detection: %v, lookups: %d", got, lookupCount)
	}
	for _, id := range []string{"crossdesk-server", "fastgpt", "nginx-proxy-manager", "vaultwarden"} {
		app, _ := findDockerApp(id)
		for _, field := range app.deployFields() {
			switch field.Key {
			case "COTURN_STATELESS_NONCE_SECRET":
				t.Error("the CrossDesk nonce key must be generated internally")
			case "COTURN_AUTH_SECRET":
				if !field.AutoGenerate || field.SecretFormat != "hex32" {
					t.Error("Coturn secret should default to 32 random bytes encoded in hex")
				}
			case "ADMIN_PASSWORD", "FASTGPT_INITIAL_PASSWORD", "INITIAL_ADMIN_PASSWORD", "ADMIN_TOKEN":
				if field.AutoGenerate || field.DefaultValue != "" {
					t.Errorf("%s %s must start blank", id, field.Key)
				}
			}
		}
	}
}

func TestStoreDatabaseAdminPasswordHash(t *testing.T) {
	const password = "setup-Passw0rd!"
	for _, tc := range []struct{ appID, key, prefix string }{
		{"maxkey", "MAXKEY_ADMIN_PASSWORD", "{bcrypt}"},
		{"apollo", "APOLLO_ADMIN_PASSWORD", ""},
	} {
		t.Run(tc.appID, func(t *testing.T) {
			env := map[string]string{tc.key: password}
			if err := prepareToolStoreCredentials(tc.appID, env); err != nil {
				t.Fatal(err)
			}
			if _, ok := env[tc.key]; ok {
				t.Fatal("plaintext bootstrap password retained")
			}
			hash, err := hex.DecodeString(env[tc.key+"_HEX"])
			if err != nil || !strings.HasPrefix(string(hash), tc.prefix) {
				t.Fatalf("invalid encoded bootstrap password: %v", err)
			}
			if err := bcrypt.CompareHashAndPassword(hash[len(tc.prefix):], []byte(password)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStoreDatabaseTemplatesUsePanelServices(t *testing.T) {
	for _, app := range dockerAppCatalog {
		if len(app.Databases) == 0 {
			continue
		}
		var compose struct {
			Services map[string]struct {
				Image      string
				Entrypoint []string
				Ports      []string
			} `yaml:"services"`
			Networks map[string]struct {
				Name     string
				External bool
			}
		}
		if err := yaml.Unmarshal([]byte(app.ComposeTemplate), &compose); err != nil {
			t.Fatalf("%s: %v", app.ID, err)
		}
		var managed bool
		for _, n := range compose.Networks {
			managed = managed || (n.External && n.Name == "ezpanel-network")
		}
		if !managed {
			t.Fatalf("%s does not join the panel network", app.ID)
		}
		for name, service := range compose.Services {
			if (app.ID == "maxkey" || app.ID == "apollo") && name == "db-init" &&
				len(service.Entrypoint) > 0 && service.Entrypoint[0] == "/bin/sh" && len(service.Ports) == 0 {
				continue
			}
			for _, engine := range []string{"mysql:", "redis:", "postgres:", "mongo:", "valkey/", "pgvector/"} {
				if strings.HasPrefix(service.Image, engine) {
					t.Fatalf("%s deploys a bundled database %s", app.ID, service.Image)
				}
			}
		}
	}
}

func TestStoreSecondaryPortPreflight(t *testing.T) {
	app, _ := findDockerApp("adguard-home")
	if _, err := storeAppBindings(app.ID, strings.ReplaceAll(app.ComposeTemplate, "{{PORT}}", "3090"), map[string]string{"DNS_PORT": "127.0.0.1:1053"}, 3090); err == nil {
		t.Fatal("DNS port accepted a bind address")
	}
	m := &Module{client: &http.Client{Transport: composeLogTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[]`))}, nil
	})}}
	packet, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer packet.Close()
	port := packet.LocalAddr().(*net.UDPAddr).Port
	if err := m.checkStorePorts(context.Background(), []storePortBinding{{"127.0.0.1", port, "udp"}}); err == nil || !strings.Contains(err.Error(), "/UDP") {
		t.Fatalf("occupied UDP port was not detected: %v", err)
	}
}

func TestStoreRegisteredFailedProjectKeepsAppIdentity(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	row := store.DockerComposeProject{ID: "project-id", Name: "custom-site", Source: composeManaged, AppStoreID: "wordpress", ComposeFiles: []string{"compose.yaml"}}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&store.Task{ID: "task-id", Module: "docker", ResourceID: row.Name, Action: "compose-create", Status: "failed"}).Error; err != nil {
		t.Fatal(err)
	}
	m := &Module{db: db, client: &http.Client{Transport: composeLogTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[]`))}, nil
	})}}
	engine := gin.New()
	engine.GET("/store", m.listDockerAppStore)
	res := httptest.NewRecorder()
	engine.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/store", nil))
	var result struct {
		Data struct{ List []DockerAppItem }
	}
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	for _, app := range result.Data.List {
		if app.ID == row.AppStoreID && app.ProjectName == row.Name && app.Status == "error" && app.CanRetry {
			return
		}
	}
	t.Fatal("failed store project was not linked to the installed app and exposed for retry")
}

func TestParseContainerLsOutput(t *testing.T) {
	fullISO := `total 12
drwxr-xr-x 2 root root 4096 2026-01-02 03:04:05.000000000 +0000 .
drwxr-xr-x 2 root root 4096 2026-01-02 03:04:05.000000000 +0000 ..
drwxr-xr-x 2 root root 4096 2026-01-02 03:04:05.000000000 +0000 etc
-rw-r--r-- 1 root root 1234 2026-01-02 03:04:05.000000000 +0000 app.conf
lrwxrwxrwx 1 root root   10 2026-01-02 03:04:05.000000000 +0000 link -> /tmp/target
`
	entries := parseContainerLsOutput("/", fullISO)
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d: %+v", len(entries), entries)
	}
	if !entries[0].IsDir || entries[0].Name != "etc" || entries[0].Path != "/etc" || entries[0].Mode != "0755" {
		t.Fatalf("unexpected first entry: %+v", entries[0])
	}
	if entries[1].Name != "app.conf" || entries[1].Size != 1234 || entries[1].Mode != "0644" {
		t.Fatalf("unexpected second entry: %+v", entries[1])
	}
	if !entries[2].IsSymlink || entries[2].LinkTarget != "/tmp/target" || entries[2].Mode != "0777" {
		t.Fatalf("unexpected third entry: %+v", entries[2])
	}
}

func TestDownloadContainerFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	content := []byte("hello container file")
	_ = tw.WriteHeader(&tar.Header{Name: "test.txt", Mode: 0644, Size: int64(len(content))})
	_, _ = tw.Write(content)
	_ = tw.Close()

	m := &Module{
		client: &http.Client{Transport: composeLogTestTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != "/containers/abc123456789/archive" {
				t.Fatalf("unexpected path %s", req.URL.Path)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(buf.Bytes()))}, nil
		})},
	}
	router := gin.New()
	router.GET("/api/docker/containers/:id/files/download", m.downloadContainerFile)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/docker/containers/abc123456789/files/download?path=/etc/test.txt", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", res.Code, res.Body.String())
	}
	if res.Body.String() != "hello container file" {
		t.Fatalf("unexpected body %q", res.Body.String())
	}
}

func TestContainerFileContentReadWriteAndCreate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var savedTar bytes.Buffer
	var savedPathQuery string

	var getTar bytes.Buffer
	tw := tar.NewWriter(&getTar)
	initial := []byte("port=8080\n")
	_ = tw.WriteHeader(&tar.Header{Name: "app.conf", Mode: 0644, Size: int64(len(initial))})
	_, _ = tw.Write(initial)
	_ = tw.Close()

	m := &Module{
		client: &http.Client{Transport: composeLogTestTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodGet && req.URL.Path == "/containers/abc123456789/archive" {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(getTar.Bytes()))}, nil
			}
			if req.Method == http.MethodPut && req.URL.Path == "/containers/abc123456789/archive" {
				savedPathQuery = req.URL.Query().Get("path")
				savedTar.Reset()
				_, _ = io.Copy(&savedTar, req.Body)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			t.Fatalf("unexpected request %s %s", req.Method, req.URL.String())
			return nil, nil
		})},
	}

	router := gin.New()
	router.GET("/api/docker/containers/:id/files/content", m.readContainerFileContent)
	router.PUT("/api/docker/containers/:id/files/content", m.writeContainerFileContent)
	router.POST("/api/docker/containers/:id/files/create", m.createContainerFile)

	// Read
	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/docker/containers/abc123456789/files/content?path=/etc/app.conf", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("read status %d: %s", res.Code, res.Body.String())
	}
	var readResp struct {
		Code int `json:"code"`
		Data struct {
			Content string `json:"content"`
		} `json:"data"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &readResp)
	if readResp.Code != 0 || readResp.Data.Content != "port=8080\n" {
		t.Fatalf("unexpected read response: %+v", readResp)
	}

	// Write
	req := httptest.NewRequest(http.MethodPut, "/api/docker/containers/abc123456789/files/content", strings.NewReader(`{"path":"/etc/app.conf","content":"port=9090\n"}`))
	req.Header.Set("Content-Type", "application/json")
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || savedPathQuery != "/etc" {
		t.Fatalf("write failed status=%d dest=%q body=%s", res.Code, savedPathQuery, res.Body.String())
	}
	tr := tar.NewReader(bytes.NewReader(savedTar.Bytes()))
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "app.conf" {
		t.Fatalf("unexpected tar header: %v %+v", err, hdr)
	}
	got, _ := io.ReadAll(tr)
	if string(got) != "port=9090\n" {
		t.Fatalf("unexpected written content: %q", string(got))
	}

	// Create
	req = httptest.NewRequest(http.MethodPost, "/api/docker/containers/abc123456789/files/create", strings.NewReader(`{"path":"/tmp/new.txt","content":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || savedPathQuery != "/tmp" {
		t.Fatalf("create failed status=%d dest=%q body=%s", res.Code, savedPathQuery, res.Body.String())
	}
}

func TestContainerFileExecOpsAndGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var lastCmd []string
	m := &Module{
		client: &http.Client{Transport: composeLogTestTransport(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodPost && req.URL.Path == "/containers/abc123456789/exec":
				var body struct {
					Cmd []string `json:"Cmd"`
				}
				_ = json.NewDecoder(req.Body).Decode(&body)
				lastCmd = body.Cmd
				return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{"Id":"exec1"}`))}, nil
			case req.Method == http.MethodPost && req.URL.Path == "/exec/exec1/start":
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
			case req.Method == http.MethodGet && req.URL.Path == "/exec/exec1/json":
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ExitCode":0}`))}, nil
			default:
				t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
				return nil, nil
			}
		})},
	}

	router := gin.New()
	router.POST("/api/docker/containers/:id/files/mkdir", m.mkdirContainerPath)
	router.POST("/api/docker/containers/:id/files/rename", m.renameContainerPath)
	router.POST("/api/docker/containers/:id/files/delete", m.deleteContainerPaths)
	router.POST("/api/docker/containers/:id/files/chmod", m.chmodContainerPath)

	postJSON := func(urlPath, body string) (int, int) {
		req := httptest.NewRequest(http.MethodPost, urlPath, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		var out struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return res.Code, out.Code
	}

	// mkdir
	if _, code := postJSON("/api/docker/containers/abc123456789/files/mkdir", `{"path":"/data/sub"}`); code != 0 {
		t.Fatalf("mkdir failed with code %d", code)
	}
	if strings.Join(lastCmd, " ") != "mkdir -p -- /data/sub" {
		t.Fatalf("unexpected mkdir cmd: %v", lastCmd)
	}

	// rename
	if _, code := postJSON("/api/docker/containers/abc123456789/files/rename", `{"oldPath":"/data/a","newPath":"/data/b"}`); code != 0 {
		t.Fatalf("rename failed with code %d", code)
	}
	if strings.Join(lastCmd, " ") != "mv -- /data/a /data/b" {
		t.Fatalf("unexpected rename cmd: %v", lastCmd)
	}

	// delete root must be rejected
	if _, code := postJSON("/api/docker/containers/abc123456789/files/delete", `{"paths":["/"]}`); code == 0 {
		t.Fatalf("expected delete / to fail")
	}

	// delete normal paths
	if _, code := postJSON("/api/docker/containers/abc123456789/files/delete", `{"paths":["/tmp/a","/tmp/b"]}`); code != 0 {
		t.Fatalf("delete failed with code %d", code)
	}
	if strings.Join(lastCmd, " ") != "rm -rf -- /tmp/a /tmp/b" {
		t.Fatalf("unexpected delete cmd: %v", lastCmd)
	}

	// chmod invalid mode rejected
	if _, code := postJSON("/api/docker/containers/abc123456789/files/chmod", `{"path":"/tmp/a","mode":"999"}`); code == 0 {
		t.Fatalf("expected invalid chmod mode to fail")
	}

	// chmod valid mode
	if _, code := postJSON("/api/docker/containers/abc123456789/files/chmod", `{"path":"/tmp/a","mode":"0755"}`); code != 0 {
		t.Fatalf("chmod failed with code %d", code)
	}
	if strings.Join(lastCmd, " ") != "chmod 0755 -- /tmp/a" {
		t.Fatalf("unexpected chmod cmd: %v", lastCmd)
	}
}

func TestUploadContainerFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var savedTar bytes.Buffer
	var destDir string
	m := &Module{
		client: &http.Client{Transport: composeLogTestTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodPut || req.URL.Path != "/containers/abc123456789/archive" {
				t.Fatalf("unexpected request %s %s", req.Method, req.URL.String())
			}
			destDir = req.URL.Query().Get("path")
			_, _ = io.Copy(&savedTar, req.Body)
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
		})},
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("dir", "/var/www")
	fw, _ := mw.CreateFormFile("file", "index.html")
	_, _ = fw.Write([]byte("<h1>hi</h1>"))
	_ = mw.Close()

	router := gin.New()
	router.POST("/api/docker/containers/:id/files/upload", m.uploadContainerFile)
	req := httptest.NewRequest(http.MethodPost, "/api/docker/containers/abc123456789/files/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || destDir != "/var/www" {
		t.Fatalf("upload failed status=%d dest=%q body=%s", res.Code, destDir, res.Body.String())
	}
	tr := tar.NewReader(bytes.NewReader(savedTar.Bytes()))
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "index.html" {
		t.Fatalf("unexpected uploaded tar header: %v %+v", err, hdr)
	}
	got, _ := io.ReadAll(tr)
	if string(got) != "<h1>hi</h1>" {
		t.Fatalf("unexpected uploaded content: %q", string(got))
	}
}
