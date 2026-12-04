package docker

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/catalog"
	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

const appStoreRemark = "Docker 应用商店："

var storeUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
var storeImageTag = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

type dockerAppStoreSource struct {
	URL        string `json:"url"`
	PublicKey  string `json:"publicKey"`
	DefaultURL string `json:"defaultUrl"`
}

func (m *Module) getDockerAppStoreSource(c *gin.Context) {
	cfg := m.cfg.Current()
	response.OK(c, dockerAppStoreSource{
		URL: cfg.CatalogURL, PublicKey: cfg.CatalogPublicKey, DefaultURL: m.appCatalog.DefaultURL(),
	})
}

func (m *Module) saveDockerAppStoreSource(c *gin.Context) {
	var in struct {
		URL       string `json:"url"`
		PublicKey string `json:"publicKey"`
	}
	if !response.Bind(c, &in) {
		return
	}
	in.URL = strings.TrimSpace(in.URL)
	in.PublicKey = strings.TrimSpace(in.PublicKey)
	defaultURL := m.appCatalog.DefaultURL()
	if in.URL == "" || in.URL == defaultURL {
		in.URL = ""
		in.PublicKey = ""
	}
	source, err := catalog.ParseSource(in.URL, in.PublicKey)
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	c.Set("panel.auditAction", "修改 Docker 应用目录地址")
	if err := m.appCatalog.Configure(c.Request.Context(), source, func() error {
		_, err := m.cfg.Apply(func(next *config.Config) error {
			next.CatalogURL, next.CatalogPublicKey = in.URL, in.PublicKey
			return nil
		})
		return err
	}); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, dockerAppStoreSource{URL: in.URL, PublicKey: in.PublicKey, DefaultURL: defaultURL})
}

func (m *Module) refreshDockerAppStore(c *gin.Context) {
	c.Set("panel.auditAction", "刷新 Docker 应用目录")
	ctx := c.Request.Context()
	if err := m.appCatalog.Refresh(ctx); err != nil {
		response.Fail(c, response.System, "同步应用目录失败，继续使用当前目录："+response.Summary(err.Error()))
		return
	}
	response.OK(c, nil)
}

func (m *Module) loadStoreApp(c *gin.Context, snapshot *catalog.Bundle, id string) (DockerAppSpec, bool) {
	app, ok := lookupStoreApp(snapshot.Apps, id)
	if !ok {
		response.Fail(c, response.Invalid, "未找到对应的 Docker 应用模板")
		return DockerAppSpec{}, false
	}
	full, err := m.appCatalog.LoadApp(c.Request.Context(), snapshot, catalog.App(app))
	if err != nil {
		response.Fail(c, response.System, "读取应用配置失败："+response.Summary(err.Error()))
		return DockerAppSpec{}, false
	}
	return DockerAppSpec(full), true
}

func (m *Module) getStoreAppConfig(c *gin.Context) {
	snapshot := m.appCatalog.Snapshot()
	if revision := c.Query("revision"); revision != "" && revision != strconv.FormatUint(snapshot.Revision, 10) {
		response.Fail(c, response.Conflict, "应用目录已更新，请刷新列表后重试")
		return
	}
	app, ok := m.loadStoreApp(c, snapshot, c.Param("id"))
	if !ok {
		return
	}
	details := gin.H{"envFields": app.deployFields(), "databases": append([]string{}, app.Databases...),
		"publicUrlKey": app.PublicURLKey, "requirements": app.Requirements}
	var template yaml.Node
	source := strings.NewReplacer("{{PORT}}", strconv.Itoa(app.DefaultPort), "{{PROJECT_NAME}}", "ezapp-"+app.ID).Replace(app.ComposeTemplate)
	if err := yaml.Unmarshal([]byte(source), &template); err != nil {
		response.Fail(c, response.Invalid, "应用部署模板无效")
		return
	}
	if len(template.Content) != 0 {
		targets, err := storeAppImageTargets(storeYAMLKey(template.Content[0], "services"), app.Image, false)
		if err != nil {
			response.Fail(c, response.Invalid, "应用镜像配置无效")
			return
		}
		if len(targets) != 0 {
			repository := storeImageRepository(app.Image)
			details["imageRepository"] = repository
			if m.cfg.Current().CatalogURL == "" && app.Image != repository && app.Image != repository+":latest" {
				details["latestImage"] = app.Image
			}
		}
	}
	response.OK(c, details)
}

func (m *Module) listDockerAppStore(c *gin.Context) {
	ctx := c.Request.Context()
	snapshot := m.appCatalog.Snapshot()
	discovered, discoverErr := m.discoverComposeProjects(ctx)
	byApp := map[string]DockerAppItem{}
	var retired []DockerAppItem
	if m.db != nil {
		var rows []store.DockerComposeProject
		if err := m.db.WithContext(ctx).Order("created_at DESC, name ASC").Find(&rows).Error; err != nil {
			fail(c, err)
			return
		}
		for _, row := range rows {
			app, listed := lookupStoreApp(snapshot.Apps, row.AppStoreID)
			if row.Source != composeManaged {
				continue
			}
			if !listed && row.AppStoreID == "" && strings.HasPrefix(row.Remark, appStoreRemark) {
				for _, candidate := range snapshot.Apps {
					if row.Remark == appStoreRemark+candidate.Name {
						app = DockerAppSpec(candidate)
						_, listed = lookupStoreApp(snapshot.Apps, candidate.ID)
						break
					}
				}
			}
			if !listed && row.AppStoreID != "" {
				app, _ = findDockerApp(row.AppStoreID)
				if app.ID == "" {
					name := strings.TrimPrefix(row.Remark, appStoreRemark)
					if name == "" {
						name = row.AppStoreID
					}
					app = DockerAppSpec{ID: row.AppStoreID, Name: name, Category: "已下架"}
				}
			}
			if app.ID == "" || byApp[app.ID].Installed {
				continue
			}
			status := discovered[row.Name].Status
			if discoverErr != nil {
				status = "unknown"
			} else if status == "" {
				status = "stopped"
			} else if status == "running" && slices.ContainsFunc(discovered[row.Name].Containers, func(container composeContainer) bool {
				return strings.Contains(container.Status, "(health: starting)")
			}) {
				status = "starting"
			}
			var lastTask store.Task
			if err := m.db.WithContext(ctx).Where("module = ? AND resource_id = ? AND action IN ?", "docker", row.Name,
				[]string{"compose-create", "compose-appstore-retry", "compose-up", "compose-pull-up"}).
				Order("started_at DESC").First(&lastTask).Error; err == nil {
				if lastTask.Status == "running" {
					status = "deploying"
				} else if lastTask.Status == "failed" && (status == "stopped" || status == "partial") {
					status = "error"
				}
			}
			item := DockerAppItem{Installed: true, Status: status, ProjectName: row.Name, DataDir: row.WorkDir,
				CanRetry:   row.AppStoreID != "" && (status == "error" || status == "stopped" || status == "partial"),
				CanConnect: row.AppStoreID == "ollama" && status == "running"}
			byApp[app.ID] = item
			if !listed {
				app.Unavailable = "已从应用目录下架，原有项目仍可管理。"
				app.ComposeTemplate = ""
				app.EnvFields = []AppEnvField{}
				item.DockerAppSpec = app
				retired = append(retired, item)
			}
		}
	}

	list := make([]DockerAppItem, 0, len(snapshot.Apps)+len(retired))
	for _, entry := range snapshot.Apps {
		app := DockerAppSpec(entry)
		item := byApp[app.ID]
		if !item.Installed {
			// 兼容早期仅通过 Docker 标签可识别的默认命名项目。
			for _, name := range []string{"ezapp-" + app.ID, app.ID} {
				if project, exists := discovered[name]; exists && slices.ContainsFunc(project.Containers, func(container composeContainer) bool {
					repository := storeImageRepository(app.Image)
					return repository != "" && (container.Image == repository || strings.HasPrefix(container.Image, repository+":"))
				}) {
					item.Installed, item.ProjectName, item.Status = true, name, project.Status
					break
				}
			}
		}
		app.EnvFields = app.deployFields()
		if app.RegistryURL == "" {
			image := storeImageRepository(app.Image)
			if name, ok := strings.CutPrefix(image, "ghcr.io/"); ok {
				owner, project, _ := strings.Cut(name, "/")
				app.RegistryURL = "https://github.com/orgs/" + owner + "/packages/container/package/" + project
			} else if strings.Contains(image, "/") {
				app.RegistryURL = "https://hub.docker.com/r/" + image
			} else {
				app.RegistryURL = "https://hub.docker.com/_/" + image
			}
		}
		app.Unavailable = app.storeUnavailable()
		item.DockerAppSpec = app
		item.CatalogRevision = snapshot.Revision
		list = append(list, item)
	}
	list = append(list, retired...)
	response.OK(c, gin.H{"list": list, "catalogReady": len(snapshot.Apps) > 0})
}

func (app DockerAppSpec) storeUnavailable() string {
	if app.Unavailable != "" {
		return app.Unavailable
	}
	if len(app.Architectures) > 0 && !slices.Contains(app.Architectures, runtime.GOARCH) {
		return "当前服务器架构为 " + runtime.GOARCH + "，该镜像支持 " + strings.Join(app.Architectures, "、")
	}
	return ""
}

func (m *Module) deployDockerApp(c *gin.Context) {
	var in struct {
		AppID             string            `json:"appId"`
		CatalogRevision   *uint64           `json:"catalogRevision"`
		ImageTag          *string           `json:"imageTag"`
		ProjectName       string            `json:"projectName"`
		Port              int               `json:"port"`
		Env               map[string]string `json:"env"`
		Domain            string            `json:"domain"`
		DatabaseInstances map[string]string `json:"databaseInstances"`
		MySQLInstanceID   string            `json:"mysqlInstanceId"`
		CreateDatabase    bool              `json:"createDatabase"`
	}
	if !response.Bind(c, &in) {
		return
	}
	var tag string
	if in.ImageTag != nil {
		tag = strings.TrimSpace(*in.ImageTag)
		if !storeImageTag.MatchString(tag) {
			response.Fail(c, response.Invalid, "请输入有效的 Docker 镜像标签")
			return
		}
	}
	snapshot := m.appCatalog.Snapshot()
	if in.CatalogRevision != nil && *in.CatalogRevision != snapshot.Revision {
		response.Fail(c, response.Conflict, "应用目录已更新，请关闭弹窗后重新选择应用")
		return
	}
	app, ok := m.loadStoreApp(c, snapshot, strings.TrimSpace(in.AppID))
	if !ok {
		return
	}
	if unavailable := app.storeUnavailable(); unavailable != "" {
		response.Fail(c, response.Invalid, unavailable)
		return
	}
	name := strings.TrimSpace(in.ProjectName)
	if name == "" {
		name = "ezapp-" + app.ID
	}
	if !composeProjectName.MatchString(name) {
		response.Fail(c, response.Invalid, "项目名须以小写字母或数字开头，最多 63 个字符，可包含 - 和 _")
		return
	}
	port := in.Port
	if port == 0 {
		port = app.DefaultPort
	}
	if port < 1 || port > 65535 {
		response.Fail(c, response.Invalid, "映射端口须在 1 至 65535 之间")
		return
	}
	timezone := pkgmgr.HostTimezone(m.cfg.Current().Timezone)
	env := map[string]string{"PORT": strconv.Itoa(port), "EZPANEL_STORE_TZ": timezone}
	addresses := m.storeAddresses(c.Request.Context(), app.EnvFields, in.Env)
	for _, field := range app.deployFields() {
		value, present := in.Env[field.Key]
		if !present {
			value = field.DefaultValue
		}
		if field.Address != "" {
			value = strings.TrimSpace(value)
			if value == "" {
				value = addresses[field.Key]
			}
		}
		if len(value) > 4096 || strings.IndexFunc(value, unicode.IsControl) >= 0 || field.Required && strings.TrimSpace(value) == "" {
			response.Fail(c, response.Invalid, "请填写有效的"+field.Label)
			return
		}
		if value != "" && (field.MinLength > 0 || field.MaxLength > 0) {
			length := utf8.RuneCountInString(value)
			if length < field.MinLength {
				response.Fail(c, response.Invalid, fmt.Sprintf("%s至少需要 %d 个字符", field.Label, field.MinLength))
				return
			}
			if field.MaxLength > 0 && length > field.MaxLength {
				response.Fail(c, response.Invalid, fmt.Sprintf("%s最多允许 %d 个字符", field.Label, field.MaxLength))
				return
			}
		}
		switch field.SecretFormat {
		case "base64":
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err != nil || len(decoded) < 32 {
				response.Fail(c, response.Invalid, field.Label+"至少需要 32 字节的 Base64 编码")
				return
			}
		case "base64url":
			decoded, err := base64.RawURLEncoding.DecodeString(value)
			if err != nil || len(decoded) < 64 {
				response.Fail(c, response.Invalid, field.Label+"至少需要 64 字节的无填充 Base64URL 编码")
				return
			}
		case "hex32":
			decoded, err := hex.DecodeString(value)
			if err != nil || len(decoded) != 32 {
				response.Fail(c, response.Invalid, field.Label+"须为 32 字节的十六进制编码（64 个字符）")
				return
			}
		case "uuid":
			if !storeUUID.MatchString(value) {
				response.Fail(c, response.Invalid, field.Label+"须为标准 UUID")
				return
			}
		}
		env[field.Key] = value
	}
	if app.ID == "crossdesk-server" {
		var nonceSecret [32]byte
		rand.Read(nonceSecret[:])
		env["COTURN_STATELESS_NONCE_SECRET"] = hex.EncodeToString(nonceSecret[:])
	}
	if (app.ID == "gitea" && strings.EqualFold(strings.TrimSpace(env["GITEA_ADMIN_USER"]), "admin")) ||
		(app.ID == "gogs" && strings.EqualFold(strings.TrimSpace(env["GOGS_ADMIN_USER"]), "admin")) {
		response.Fail(c, response.Invalid, "admin 是应用保留账号，请使用其他管理员账号")
		return
	}
	if err := prepareToolStoreCredentials(app.ID, env); err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	if in.DatabaseInstances == nil {
		in.DatabaseInstances = map[string]string{}
	}
	if in.DatabaseInstances["mysql"] == "" {
		in.DatabaseInstances["mysql"] = in.MySQLInstanceID // 兼容旧 WordPress 调用方。
	}
	if ((in.CreateDatabase && slices.Contains(app.Databases, "mysql")) || slices.Contains(app.Databases, "redis")) && !auth.RequireModule(c, "database") {
		return
	}
	if app.PublicURLKey != "" {
		origin, err := storeAppOrigin(in.Domain, c.Request.Host, port)
		if err != nil {
			response.Fail(c, response.Invalid, err.Error())
			return
		}
		env[app.PublicURLKey] = origin.String()
		switch app.ID {
		case "bitwarden":
			env[app.PublicURLKey] = origin.Host
		case "maxkey":
			env["MAXKEY_PUBLIC_HOSTNAME"], env["MAXKEY_PUBLIC_SCHEME"] = origin.Hostname(), origin.Scheme
		case "nextcloud":
			env["NEXTCLOUD_TRUSTED_DOMAINS"] = origin.Hostname()
		case "n8n":
			env["N8N_SECURE_COOKIE"] = strconv.FormatBool(origin.Scheme == "https")
		case "onedev":
			env["ONEDEV_SSH_URL"] = "ssh://" + net.JoinHostPort(origin.Hostname(), env["SSH_PORT"])
		case "gogs":
			env["GOGS_HOSTNAME"] = origin.Hostname()
		}
	}
	if app.ID == "open-webui" && env["OLLAMA_BASE_URL"] == "" {
		env["OLLAMA_BASE_URL"] = "http://ezapp-ollama-ollama:11434"
	}

	yamlText := strings.NewReplacer("{{PORT}}", strconv.Itoa(port), "{{PROJECT_NAME}}", name).Replace(app.ComposeTemplate)
	bindings, err := storeAppBindings(app.ID, yamlText, env, port)
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	var zoneFile string
	if runtime.GOOS == "linux" && filepath.IsLocal(timezone) {
		path := filepath.Join("/usr/share/zoneinfo", timezone)
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
			zoneFile = path
		}
	}
	image := storeImageSelection{reference: app.Image, tag: tag, explicit: tag != ""}
	if m.cfg.Current().CatalogURL == "" && (tag == "" || tag == "latest") {
		// 官方目录给出默认镜像，保留依赖特定发行标签的应用配置。
		image.tag, image.explicit = "", false
		if strings.HasSuffix(app.Image, ":latest") {
			image.tag = "latest"
		}
	}
	yamlText, builds, err := storeComposeStorage(yamlText, storeDataPath, zoneFile, image)
	if err != nil {
		if errors.Is(err, errStoreImageTagUnavailable) {
			response.Fail(c, response.Invalid, err.Error())
			return
		}
		response.Fail(c, response.Invalid, "应用存储模板无效")
		return
	}
	env["EZPANEL_STORE_DATA_DIR"] = filepath.Join(m.composeProjectRoot(), name, "volumes")
	prepareDB, err := m.prepareStoreDatabases(c.Request.Context(), app, in.DatabaseInstances, env, in.CreateDatabase)
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	if err := m.checkStorePorts(c.Request.Context(), bindings); err != nil {
		response.Fail(c, response.Conflict, err.Error())
		return
	}

	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var lines []string
	for _, key := range keys {
		lines = append(lines, formatDotEnvLine(key, env[key]))
	}
	envText := strings.Join(lines, "\n") + "\n"
	m.submitComposeCreate(c, composeCreateInput{
		Name: name, Source: composeManaged, YAML: &yamlText, Env: &envText,
		Remark: appStoreRemark + app.Name, Deploy: true, appStoreID: app.ID,
		appStoreRevision: snapshot.Revision, appStoreStartupTimeout: max(180, app.StartupTimeout), storeBuild: builds,
		prepare: func(ctx context.Context, log *task.Log) error {
			if strings.Contains(yamlText, "name: ezpanel-network") && m.packages != nil {
				if err := m.packages.EnsureManagedNetwork(ctx); err != nil {
					return err
				}
			}
			return prepareDB(ctx, log)
		},
	})
}

func storeAppOrigin(raw, requestHost string, port int) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		request, _ := url.Parse("//" + requestHost)
		if request != nil && request.Hostname() != "" {
			return &url.URL{Scheme: "http", Host: net.JoinHostPort(request.Hostname(), strconv.Itoa(port))}, nil
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("外部访问地址须为完整的 HTTP 或 HTTPS 地址，可包含端口")
	}
	u.Path = ""
	return u, nil
}

type storePortBinding struct {
	host  string
	port  int
	proto string
}

func storeAppBindings(appID, text string, env map[string]string, mainPort int) ([]storePortBinding, error) {
	var config struct {
		Services map[string]struct {
			Ports []any `yaml:"ports"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(text), &config); err != nil {
		return nil, errors.New("应用端口模板无效")
	}
	var bindings []storePortBinding
	for name, service := range config.Services {
		for _, raw := range service.Ports {
			binding, err := catalog.ParsePublishedPort(raw, env)
			if err != nil {
				return nil, fmt.Errorf("服务 %s：%w", name, err)
			}
			bindings = append(bindings, storePortBinding{binding.Host, binding.Port, binding.Protocol})
		}
	}
	if appID == "crossdesk-server" {
		for _, field := range []string{"EXTERNAL_IP", "INTERNAL_IP"} {
			addr, err := netip.ParseAddr(env[field])
			if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsMulticast() {
				return nil, errors.New("请填写可用的公网和本机内网 IPv4 地址")
			}
		}
		turn, err := strconv.Atoi(env["COTURN_PORT"])
		low, lowErr := strconv.Atoi(env["MIN_PORT"])
		high, highErr := strconv.Atoi(env["MAX_PORT"])
		if err != nil || lowErr != nil || highErr != nil || turn < 1 || turn > 65535 || low < 1 || high > 65535 || low > high || (turn >= low && turn <= high) {
			return nil, errors.New("Coturn 监听端口或中继端口范围无效")
		}
		bindings = append(bindings, storePortBinding{"", mainPort, "tcp"}, storePortBinding{env["INTERNAL_IP"], turn, "tcp"}, storePortBinding{env["INTERNAL_IP"], turn, "udp"})
	}
	if appID == "rustdesk" {
		natPort, _ := strconv.Atoi(env["RUSTDESK_NAT_PORT"])
		if natPort != mainPort-1 {
			return nil, errors.New("RustDesk NAT 测试端口须比 ID 端口小 1")
		}
	}
	if appID == "nacos" {
		httpPort, _ := strconv.Atoi(env["NACOS_HTTP_PORT"])
		grpcPort, _ := strconv.Atoi(env["NACOS_GRPC_PORT"])
		if grpcPort != httpPort+1000 {
			return nil, errors.New("Nacos gRPC 端口须比客户端 HTTP 端口大 1000")
		}
	}
	return bindings, nil
}

func (m *Module) checkStorePorts(ctx context.Context, bindings []storePortBinding) error {
	var containers []struct {
		Names []string
		Ports []struct {
			IP         string
			PublicPort int
			Type       string
		}
	}
	if err := m.json(ctx, http.MethodGet, "/containers/json", nil, &containers); err != nil {
		return errors.New("无法读取 Docker 端口，请检查 Docker 服务")
	}
	var listen net.ListenConfig
	for i, binding := range bindings {
		if slices.ContainsFunc(bindings[:i], func(other storePortBinding) bool {
			return other.port == binding.port && other.proto == binding.proto && portsOverlap(other.host, binding.host)
		}) {
			return fmt.Errorf("部署配置重复使用端口 %d/%s", binding.port, binding.proto)
		}
		for _, container := range containers {
			for _, port := range container.Ports {
				if port.PublicPort == binding.port && port.Type == binding.proto && portsOverlap(port.IP, binding.host) {
					return fmt.Errorf("端口 %d/%s 已被容器 %s 占用", binding.port, binding.proto, strings.Join(container.Names, "、"))
				}
			}
		}
		address := net.JoinHostPort(binding.host, strconv.Itoa(binding.port))
		if binding.proto == "tcp" {
			conn, err := listen.Listen(ctx, "tcp", address)
			if err != nil {
				return fmt.Errorf("无法监听端口 %d/TCP，请检查占用或本机地址", binding.port)
			}
			conn.Close()
		} else {
			conn, err := listen.ListenPacket(ctx, "udp", address)
			if err != nil {
				return fmt.Errorf("无法监听端口 %d/UDP，请检查占用或本机地址", binding.port)
			}
			conn.Close()
		}
	}
	return nil
}

func portsOverlap(a, b string) bool {
	return a == b || a == "" || b == "" || a == "0.0.0.0" || b == "0.0.0.0" || a == "::" || b == "::"
}

func (m *Module) retryDockerApp(c *gin.Context) {
	var in struct {
		AppID       string `json:"appId"`
		ProjectName string `json:"projectName"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.AppID == "" || !validExistingComposeName(in.ProjectName) {
		response.Fail(c, response.Invalid, "该应用项目无法从商店重试")
		return
	}
	m.submitComposeTask(c, in.ProjectName, "appstore-retry", func(ctx context.Context, log *task.Log) error {
		project, err := m.getComposeProject(ctx, in.ProjectName)
		if err != nil {
			return err
		}
		if project.AppStoreID != in.AppID || !project.Registered || project.Source != composeManaged {
			return errors.New("该项目不是此应用的商店部署")
		}
		project, err = m.checkComposeFiles(project, true)
		if err != nil {
			return err
		}
		cli, err := detectComposeCLI(ctx)
		if err != nil {
			return err
		}
		return m.startStoreProject(ctx, cli, project, log)
	})
}

func (m *Module) startStoreProject(ctx context.Context, cli composeCLI, project composeProjectView, log *task.Log) error {
	content, err := m.readComposeFile(project.ComposeFile)
	if err != nil {
		return err
	}
	if err := prepareStoreStorage(project.WorkDir, content.text); err != nil {
		return err
	}
	if project.AppStoreID == "anythingllm" {
		// 首次准备应用自己写入的配置文件，重试时保留其内容。
		file, err := os.OpenFile(filepath.Join(project.WorkDir, "anythingllm.env"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			chownErr := file.Chown(1000, 1000)
			err = errors.Join(chownErr, file.Close())
			if err != nil {
				_ = os.Remove(file.Name())
				return err
			}
		} else if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return m.runDeployment(ctx, project.Name, log, func() error {
		if cli.v2 {
			help, err := executor.RunEnv(ctx, 5*time.Second, cli.env, cli.binary, "compose", "up", "--help")
			if err == nil && strings.Contains(help.Stdout, "--wait-timeout") {
				timeout := project.AppStoreStartupTimeout
				if timeout == 0 {
					app, _ := findDockerApp(project.AppStoreID)
					timeout = max(180, app.StartupTimeout)
				}
				return cli.run(ctx, project, log, "up", "--detach", "--wait", "--wait-timeout", strconv.Itoa(timeout))
			}
		}
		return cli.up(ctx, project, log, false, false, false)
	})
}
