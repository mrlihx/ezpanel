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
	"ezpanel/internal/localize"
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
		response.FailError(c, response.Invalid, err)
		return
	}
	c.Set("panel.auditAction", "audit.change_docker_catalog_url")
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
	c.Set("panel.auditAction", "audit.refresh_docker_catalog")
	ctx := c.Request.Context()
	if err := m.appCatalog.Refresh(ctx); err != nil {
		response.FailEvent(c, response.System, "api.synchronization_of_directory_failed_continuing_with_current", response.Summary(err.Error()))
		return
	}
	response.OK(c, nil)
}

func (m *Module) loadStoreApp(c *gin.Context, snapshot *catalog.Bundle, id string) (DockerAppSpec, bool) {
	app, ok := lookupStoreApp(snapshot.Apps, id)
	if !ok {
		response.FailEvent(c, response.Invalid, "api.no_corresponding_docker_application_template_found")
		return DockerAppSpec{}, false
	}
	full, err := m.appCatalog.LoadApp(c.Request.Context(), snapshot, catalog.App(app))
	if snapshot.Official && (id == "dozzle" || id == "traefik") {
		// 新目录可直接使用，旧目录缓存保底采用当前面板随附的安全配置。
		adminKey := strings.ToUpper(id) + "_ADMIN_PASSWORD"
		if err != nil || !slices.ContainsFunc(full.EnvFields, func(field catalog.Field) bool {
			return field.Key == adminKey && field.Required && field.Secret
		}) {
			if builtin, ok := findDockerApp(id); ok {
				return builtin, true
			}
		}
	}
	if err != nil {
		response.FailEvent(c, response.System, "api.reading_application_configuration_failed", response.Summary(err.Error()))
		return DockerAppSpec{}, false
	}
	return DockerAppSpec(full), true
}

func (m *Module) getStoreAppConfig(c *gin.Context) {
	snapshot := m.appCatalog.Snapshot()
	if revision := c.Query("revision"); revision != "" && revision != strconv.FormatUint(snapshot.Revision, 10) {
		response.FailEvent(c, response.Conflict, "api.apply_directory_updated_please_try_again_after")
		return
	}
	app, ok := m.loadStoreApp(c, snapshot, c.Param("id"))
	if !ok {
		return
	}
	app.EnvFields = app.deployFields()
	app = app.presentation(localize.FromRequest(c.Request), snapshot.Official)
	details := gin.H{"envFields": app.EnvFields, "databases": append([]string{}, app.Databases...),
		"publicUrlKey": app.PublicURLKey, "requirements": app.Requirements}
	var template yaml.Node
	source := strings.NewReplacer("{{PORT}}", strconv.Itoa(app.DefaultPort), "{{PROJECT_NAME}}", "ezapp-"+app.ID).Replace(app.ComposeTemplate)
	if err := yaml.Unmarshal([]byte(source), &template); err != nil {
		response.FailEvent(c, response.Invalid, "api.invalid_application_of_deployment_template")
		return
	}
	if len(template.Content) != 0 {
		targets, err := storeAppImageTargets(storeYAMLKey(template.Content[0], "services"), app.Image, false)
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.applying_image_configuration_is_invalid")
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
		if err := m.db.WithContext(ctx).Where("source = ?", composeManaged).Order("created_at DESC, name ASC").Find(&rows).Error; err != nil {
			fail(c, err)
			return
		}
		lastStatuses := make(map[string]string, len(rows))
		if len(rows) > 0 {
			var tasks []struct {
				ResourceID string
				Status     string
			}
			err := m.db.WithContext(ctx).Raw(`
				SELECT project.name AS resource_id, task.status
				FROM docker_compose_projects AS project
				JOIN tasks AS task ON task.id = (
					SELECT id FROM tasks
					WHERE module = 'docker' AND resource_id = project.name
						AND action IN ('compose-create', 'compose-appstore-retry', 'compose-up', 'compose-pull-up')
					ORDER BY started_at DESC, id DESC LIMIT 1
				)
				WHERE project.source = ?`, composeManaged).Scan(&tasks).Error
			if err == nil {
				for _, task := range tasks {
					lastStatuses[task.ResourceID] = task.Status
				}
			}
		}
		for _, row := range rows {
			app, listed := lookupStoreApp(snapshot.Apps, row.AppStoreID)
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
			if lastStatuses[row.Name] == "running" {
				status = "deploying"
			} else if lastStatuses[row.Name] == "failed" && (status == "stopped" || status == "partial") {
				status = "error"
			}
			item := DockerAppItem{Installed: true, Status: status, ProjectName: row.Name, DataDir: row.WorkDir,
				CanRetry:   row.AppStoreID != "" && (status == "error" || status == "stopped" || status == "partial"),
				CanConnect: row.AppStoreID == "ollama" && status == "running"}
			byApp[app.ID] = item
			if !listed {
				app.Unavailable = localize.Encode(localize.New("catalog.app_retired"))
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
	locale := localize.FromRequest(c.Request)
	for i := range list {
		list[i].DockerAppSpec = list[i].DockerAppSpec.presentation(locale, snapshot.Official)
	}
	response.OK(c, gin.H{"list": list, "catalogReady": len(snapshot.Apps) > 0})
}

func (app DockerAppSpec) presentation(locale localize.Locale, official bool) DockerAppSpec {
	if official {
		code := "catalog.app." + app.ID
		app.Name = locale.Label(code+".name", app.Name)
		app.Description = locale.Label(code+".description", app.Description)
		app.Requirements = locale.Label(code+".requirements", app.Requirements)
		app.Unavailable = locale.Label(code+".unavailable", app.Unavailable)
	}
	app.EnvFields = slices.Clone(app.EnvFields)
	for i := range app.EnvFields {
		field := &app.EnvFields[i]
		if field.LabelCode != "" {
			field.Label = locale.Render(localize.New(field.LabelCode))
		} else if official {
			field.Label = locale.Label("catalog.app."+app.ID+".env."+field.Key+".label", field.Label)
		}
	}
	app.Unavailable = locale.Record(app.Unavailable)
	return app
}

func (app DockerAppSpec) storeUnavailable() string {
	if app.Unavailable != "" {
		return app.Unavailable
	}
	if len(app.Architectures) > 0 && !slices.Contains(app.Architectures, runtime.GOARCH) {
		return localize.Encode(localize.New("catalog.architecture_unavailable", runtime.GOARCH, strings.Join(app.Architectures, ", ")))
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
			response.FailEvent(c, response.Invalid, "api.please_enter_a_valid_docker_image_tab")
			return
		}
	}
	snapshot := m.appCatalog.Snapshot()
	if in.CatalogRevision != nil && *in.CatalogRevision != snapshot.Revision {
		response.FailEvent(c, response.Conflict, "api.application_directory_updated_please_re_select_application")
		return
	}
	app, ok := m.loadStoreApp(c, snapshot, strings.TrimSpace(in.AppID))
	if !ok {
		return
	}
	if unavailable := app.storeUnavailable(); unavailable != "" {
		response.Fail(c, response.Invalid, localize.FromRequest(c.Request).Record(unavailable))
		return
	}
	name := strings.TrimSpace(in.ProjectName)
	if name == "" {
		name = "ezapp-" + app.ID
	}
	if !composeProjectName.MatchString(name) {
		response.FailEvent(c, response.Invalid, "api.item_names_shall_start_with_lowercase_letters")
		return
	}
	port := in.Port
	if port == 0 {
		port = app.DefaultPort
	}
	if port < 1 || port > 65535 {
		response.FailEvent(c, response.Invalid, "api.map_port_must_be_between_1_and")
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
			response.FailEvent(c, response.Invalid, "api.please_fill_in_a_valid_one", field.Label)
			return
		}
		if value != "" && (field.MinLength > 0 || field.MaxLength > 0) {
			length := utf8.RuneCountInString(value)
			if length < field.MinLength {
				response.FailEvent(c, response.Invalid, "api.at_least_characters", fmt.Sprintf("%s", field.Label), fmt.Sprintf("%d", field.MinLength))
				return
			}
			if field.MaxLength > 0 && length > field.MaxLength {
				response.FailEvent(c, response.Invalid, "api.maximum_allowed_characters", fmt.Sprintf("%s", field.Label), fmt.Sprintf("%d", field.MaxLength))
				return
			}
		}
		switch field.SecretFormat {
		case "base64":
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err != nil || len(decoded) < 32 {
				response.FailEvent(c, response.Invalid, "api.must_encode_at_least_32_bytes_in", field.Label)
				return
			}
		case "base64url":
			decoded, err := base64.RawURLEncoding.DecodeString(value)
			if err != nil || len(decoded) < 64 {
				response.FailEvent(c, response.Invalid, "api.must_encode_at_least_64_bytes_in", field.Label)
				return
			}
		case "hex32":
			decoded, err := hex.DecodeString(value)
			if err != nil || len(decoded) != 32 {
				response.FailEvent(c, response.Invalid, "api.must_contain_32_bytes_encoded_as_64", field.Label)
				return
			}
		case "uuid":
			if !storeUUID.MatchString(value) {
				response.FailEvent(c, response.Invalid, "api.must_be_a_valid_uuid", field.Label)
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
		response.FailEvent(c, response.Invalid, "api.ardmin_is_an_application_to_keep_an")
		return
	}
	if err := prepareToolStoreCredentials(app.ID, env); err != nil {
		response.FailError(c, response.Invalid, err)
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
			response.FailError(c, response.Invalid, err)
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
		response.FailError(c, response.Invalid, err)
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
			response.FailError(c, response.Invalid, err)
			return
		}
		response.FailEvent(c, response.Invalid, "api.invalid_application_memory_template")
		return
	}
	env["EZPANEL_STORE_DATA_DIR"] = filepath.Join(m.composeProjectRoot(), name, "volumes")
	prepareDB, err := m.prepareStoreDatabases(c.Request.Context(), app, in.DatabaseInstances, env, in.CreateDatabase)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if err := m.checkStorePorts(c.Request.Context(), bindings); err != nil {
		response.FailError(c, response.Conflict, err)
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
		return nil, localize.Error("error.external_access_addresses_must_be_full_http")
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
		return nil, localize.Error("error.invalid_application_port_template")
	}
	var bindings []storePortBinding
	for name, service := range config.Services {
		for _, raw := range service.Ports {
			binding, err := catalog.ParsePublishedPort(raw, env)
			if err != nil {
				return nil, localize.Wrap("error.services", 1, fmt.Sprintf("%s", name), err)
			}
			bindings = append(bindings, storePortBinding{binding.Host, binding.Port, binding.Protocol})
		}
	}
	if appID == "crossdesk-server" {
		for _, field := range []string{"EXTERNAL_IP", "INTERNAL_IP"} {
			addr, err := netip.ParseAddr(env[field])
			if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsMulticast() {
				return nil, localize.Error("error.please_complete_the_ipv4_address_of_the")
			}
		}
		turn, err := strconv.Atoi(env["COTURN_PORT"])
		low, lowErr := strconv.Atoi(env["MIN_PORT"])
		high, highErr := strconv.Atoi(env["MAX_PORT"])
		if err != nil || lowErr != nil || highErr != nil || turn < 1 || turn > 65535 || low < 1 || high > 65535 || low > high || (turn >= low && turn <= high) {
			return nil, localize.Error("error.invalid_listening_port_or_relay_port_range")
		}
		bindings = append(bindings, storePortBinding{"", mainPort, "tcp"}, storePortBinding{env["INTERNAL_IP"], turn, "tcp"}, storePortBinding{env["INTERNAL_IP"], turn, "udp"})
	}
	if appID == "rustdesk" {
		natPort, _ := strconv.Atoi(env["RUSTDESK_NAT_PORT"])
		if natPort != mainPort-1 {
			return nil, localize.Error("error.rustdesk_nat_test_port_must_be_smaller")
		}
	}
	if appID == "nacos" {
		httpPort, _ := strconv.Atoi(env["NACOS_HTTP_PORT"])
		grpcPort, _ := strconv.Atoi(env["NACOS_GRPC_PORT"])
		if grpcPort != httpPort+1000 {
			return nil, localize.Error("error.nacos_grpc_port_must_be_1000_larger")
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
		return localize.Error("error.could_not_read_docker_port_check_docker")
	}
	var listen net.ListenConfig
	for i, binding := range bindings {
		if slices.ContainsFunc(bindings[:i], func(other storePortBinding) bool {
			return other.port == binding.port && other.proto == binding.proto && portsOverlap(other.host, binding.host)
		}) {
			return localize.Error("error.deployment_configuration_duplicate_port", fmt.Sprintf("%d", binding.port), fmt.Sprintf("%s", binding.proto))
		}
		for _, container := range containers {
			for _, port := range container.Ports {
				if port.PublicPort == binding.port && port.Type == binding.proto && portsOverlap(port.IP, binding.host) {
					return localize.Error("error.port_it_s_already_in_the_container", fmt.Sprintf("%d", binding.port), fmt.Sprintf("%s", binding.proto), fmt.Sprintf("%s", strings.Join(container.Names, "、")))
				}
			}
		}
		address := net.JoinHostPort(binding.host, strconv.Itoa(binding.port))
		if binding.proto == "tcp" {
			conn, err := listen.Listen(ctx, "tcp", address)
			if err != nil {
				return localize.Error("error.could_not_listen_to_port_tcp_check", fmt.Sprintf("%d", binding.port))
			}
			conn.Close()
		} else {
			conn, err := listen.ListenPacket(ctx, "udp", address)
			if err != nil {
				return localize.Error("error.could_not_listen_to_port_udp_check", fmt.Sprintf("%d", binding.port))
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
		response.FailEvent(c, response.Invalid, "api.the_application_could_not_be_retried_from")
		return
	}
	m.submitComposeTask(c, in.ProjectName, "appstore-retry", func(ctx context.Context, log *task.Log) error {
		project, err := m.getComposeProject(ctx, in.ProjectName)
		if err != nil {
			return err
		}
		if project.AppStoreID != in.AppID || !project.Registered || project.Source != composeManaged {
			return localize.Error("error.this_project_is_not_a_store_deployment")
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
