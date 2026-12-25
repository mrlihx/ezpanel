package docker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/task"

	"gopkg.in/yaml.v3"
)

type adminComposeMigration struct {
	app, revision, yaml, env string
}

func (m *Module) adminComposeMigration(ctx context.Context, cli composeCLI, project composeProjectView, password string) (adminComposeMigration, error) {
	app := project.AppStoreID
	if app == "" && project.Registered && project.Source == composeManaged {
		switch project.Remark {
		case appStoreRemark + "Dozzle":
			app = "dozzle"
		case appStoreRemark + "Traefik":
			app = "traefik"
		}
	}
	if project.Source != composeManaged || (app != "dozzle" && app != "traefik") {
		return adminComposeMigration{}, nil
	}
	model, err := cli.adminComposeConfig(ctx, project)
	if err != nil {
		return adminComposeMigration{}, err
	}
	if model.managementProtected(app) {
		return adminComposeMigration{}, nil
	}
	if len(project.ComposeFiles) != 1 {
		return adminComposeMigration{}, localize.Error("error.compose_admin_multi_files")
	}
	source, env, err := m.readComposeProjectFiles(project)
	if err != nil {
		return adminComposeMigration{}, err
	}
	revised, err := migrateAdminCompose(app, source)
	if err != nil {
		return adminComposeMigration{}, err
	}
	if revised == "" {
		return adminComposeMigration{}, localize.Error("error.compose_admin_unverified")
	}
	revision := fmt.Sprintf("%x", sha256.Sum256([]byte(source+"\x00"+env)))
	key := strings.ToUpper(app) + "_ADMIN_PASSWORD"
	env = strings.TrimRight(env, "\r\n") + "\n"
	var lines []string
	for _, line := range strings.Split(env, "\n") {
		name, _, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export ")), "=")
		if strings.TrimSpace(name) != key && strings.TrimSpace(name) != key+"_HASH" {
			lines = append(lines, line)
		}
	}
	env = strings.TrimRight(strings.Join(lines, "\n"), "\r\n") + "\n"
	hash := "$2a$10$preview"
	if password != "" {
		fields := map[string]string{key: password}
		if err := prepareToolStoreCredentials(app, fields); err != nil {
			return adminComposeMigration{}, err
		}
		hash = fields[key+"_HASH"]
	}
	return adminComposeMigration{
		app: app, revision: revision,
		yaml: revised, env: env + formatDotEnvLine(key+"_HASH", hash) + "\n",
	}, nil
}

type adminComposeService struct {
	previewService
	NetworkMode string            `json:"network_mode"`
	Privileged  bool              `json:"privileged"`
	Command     []string          `json:"command"`
	Entrypoint  []string          `json:"entrypoint"`
	Environment map[string]string `json:"environment"`
	Configs     []struct{ Source, Target string }
}

type adminComposeModel struct {
	Services map[string]adminComposeService
	Configs  map[string]struct{ Content string }
}

func (cli composeCLI) adminComposeConfig(ctx context.Context, project composeProjectView) (adminComposeModel, error) {
	var model adminComposeModel
	if !cli.v2 {
		return model, localize.Error("error.compose_admin_requires_v2")
	}
	result, err := executor.RunFixed(ctx, composeConfigTimeout, project.WorkDir, cli.env, cli.binary,
		cli.args(project, "config", "--format", "json")...)
	if err != nil || result.Truncated || json.Unmarshal([]byte(result.Stdout), &model) != nil {
		return model, localize.Error("error.compose_admin_config_parse_failed")
	}
	return model, nil
}

func (cli composeCLI) checkAdminCompose(ctx context.Context, project composeProjectView, app string) error {
	model, err := cli.adminComposeConfig(ctx, project)
	if err != nil {
		return err
	}
	if !model.managementProtected(app) {
		return localize.Error("error.compose_admin_not_protected", app)
	}
	return nil
}

func (model adminComposeModel) managementProtected(app string) bool {
	service, ok := model.Services[app]
	if !ok || service.NetworkMode != "" || service.Privileged || len(service.Entrypoint) > 0 {
		return false
	}
	for _, port := range service.Ports {
		if (app == "dozzle" || port.Target == 8080) && port.HostIP != "127.0.0.1" && port.HostIP != "::1" {
			return false
		}
	}

	source, target := "dozzle_users", "/data/users.yml"
	passwordExpr := "${DOZZLE_ADMIN_PASSWORD_HASH:?Dozzle password hash is required}"
	if app == "dozzle" {
		env := service.Environment
		if env["DOZZLE_AUTH_PROVIDER"] != "simple" || env["DOZZLE_REMOTE_HOST"] != "tcp://socket-proxy:2375" || len(service.Command) > 0 {
			return false
		}
		for _, mount := range service.Volumes {
			if strings.HasSuffix(mount.Source, "/docker.sock") || strings.HasSuffix(mount.Target, "/docker.sock") {
				return false
			}
		}
		proxy, ok := model.Services["socket-proxy"]
		if !ok || proxy.NetworkMode != "" || proxy.Privileged || len(proxy.Ports) != 0 || proxy.Environment["POST"] != "0" {
			return false
		}
	} else {
		source, target = "traefik_dashboard", "/run/ezpanel-dashboard.yml"
		passwordExpr = "${TRAEFIK_ADMIN_PASSWORD_HASH:?Traefik password hash is required}"
		expected := map[string]string{
			"--api.dashboard": "true", "--entrypoints.admin.address": ":8080", "--providers.file.filename": target,
		}
		for _, arg := range service.Command {
			key, value, _ := strings.Cut(arg, "=")
			key = strings.ToLower(key)
			switch key {
			case "--api.insecure", "--configfile", "--providers.file.directory":
				return false
			case "--api.dashboard", "--entrypoints.admin.address", "--providers.file.filename":
				if expected[key] != value || value == "" {
					return false
				}
				delete(expected, key)
			}
		}
		if len(expected) != 0 {
			return false
		}
		for key := range service.Environment {
			if key == "TRAEFIK_CONFIGFILE" || strings.HasPrefix(key, "TRAEFIK_API_") ||
				strings.HasPrefix(key, "TRAEFIK_ENTRYPOINTS_ADMIN_") || strings.HasPrefix(key, "TRAEFIK_PROVIDERS_FILE_") {
				return false
			}
		}
	}
	if !slices.ContainsFunc(service.Configs, func(config struct{ Source, Target string }) bool {
		return config.Source == source && config.Target == target
	}) {
		return false
	}
	// 直接复用商店的认证配置，只允许其中的管理员凭据被插值替换。
	builtin, _ := findDockerApp(app)
	var template struct {
		Configs map[string]struct{ Content string }
	}
	if err := yaml.Unmarshal([]byte(builtin.ComposeTemplate), &template); err != nil {
		return false
	}
	prefix, suffix, ok := strings.Cut(template.Configs[source].Content, passwordExpr)
	content := model.Configs[source].Content
	hash := strings.TrimSuffix(strings.TrimPrefix(content, prefix), suffix)
	return ok && strings.HasPrefix(content, prefix) && strings.HasSuffix(content, suffix) &&
		hash != "" && !strings.ContainsAny(hash, "'\r\n") && !strings.HasPrefix(hash, "$"+"{")
}

type adminComposeRunningService struct {
	Image string
	IDs   []string
}

func (m *Module) adminComposeRunning(ctx context.Context, name string) (map[string]adminComposeRunningService, error) {
	filters, _ := json.Marshal(map[string][]string{"label": {"com.docker.compose.project=" + name}})
	var containers []previewContainer
	if err := m.json(ctx, http.MethodGet, "/containers/json?filters="+url.QueryEscape(string(filters)), nil, &containers); err != nil {
		return nil, err
	}
	running := make(map[string]adminComposeRunningService)
	for _, container := range containers {
		service := container.Labels["com.docker.compose.service"]
		if container.State != "running" || service == "" || strings.EqualFold(container.Labels["com.docker.compose.oneoff"], "true") {
			continue
		}
		row := running[service]
		if row.Image != "" && row.Image != container.ImageID {
			return nil, localize.Error("error.compose_admin_mixed_images", service)
		}
		row.Image, row.IDs = container.ImageID, append(row.IDs, container.ID)
		slices.Sort(row.IDs)
		running[service] = row
	}
	return running, nil
}

func (m *Module) restoreAdminCompose(ctx context.Context, cli composeCLI, project composeProjectView, log *task.Log,
	yamlFile, envFile composeFileText, previous map[string]adminComposeRunningService,
) error {
	actual, inspectErr := m.adminComposeRunning(ctx, project.Name)
	if inspectErr == nil && maps.EqualFunc(actual, previous, func(a, b adminComposeRunningService) bool {
		return a.Image == b.Image && slices.Equal(a.IDs, b.IDs)
	}) {
		return errors.Join(yamlFile.restore(), envFile.restore())
	}

	stopErr := cli.run(ctx, project, log, "stop")
	if err := errors.Join(stopErr, yamlFile.restore(), envFile.restore()); err != nil {
		return err
	}
	if len(previous) == 0 {
		actual, err := m.adminComposeRunning(ctx, project.Name)
		if err == nil && len(actual) != 0 {
			err = localize.Error("error.compose_admin_containers_still_running")
		}
		return err
	}

	// 拉取后标签可能已更新，用部署前实际运行的镜像 ID 恢复。
	type imageOverride struct {
		Image      string `json:"image"`
		PullPolicy string `json:"pull_policy"`
	}
	overrides := make(map[string]imageOverride, len(previous))
	args := []string{"up", "--detach", "--no-deps", "--no-build", "--pull", "never"}
	services := slices.Sorted(maps.Keys(previous))
	for _, name := range services {
		row := previous[name]
		overrides[name] = imageOverride{Image: row.Image, PullPolicy: "never"}
		args = append(args, "--scale", name+"="+strconv.Itoa(len(row.IDs)))
	}
	data, err := json.Marshal(map[string]any{"services": overrides})
	if err != nil {
		return err
	}
	file, err := stageComposeFile(filepath.Dir(yamlFile.path), ".rollback.json", string(data), nil)
	if err != nil {
		return err
	}
	defer os.Remove(file)
	project.ComposeFiles = append(slices.Clone(project.ComposeFiles), file)
	if err := cli.run(ctx, project, log, append(args, services...)...); err != nil {
		return err
	}
	actual, err = m.adminComposeRunning(ctx, project.Name)
	if err == nil && !maps.EqualFunc(actual, previous, func(a, b adminComposeRunningService) bool {
		return a.Image == b.Image && len(a.IDs) == len(b.IDs)
	}) {
		err = localize.Error("error.compose_admin_rollback_mismatch")
	}
	return err
}

func migrateAdminCompose(app, source string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(source), &doc); err != nil {
		return "", err
	}
	if len(doc.Content) != 1 {
		return "", errors.New("无法识别已有 Compose 配置")
	}
	root := doc.Content[0]
	services := storeYAMLKey(root, "services")
	if services == nil {
		return "", errors.New("无法识别已有 Compose 服务")
	}
	service := storeYAMLKey(services, app)
	if service == nil || service.Kind != yaml.MappingNode {
		return "", errors.New("无法识别应用服务，请在编排编辑器中迁移管理入口")
	}
	legacy := false
	mounts, command := storeYAMLKey(service, "volumes"), storeYAMLKey(service, "command")
	if app == "dozzle" && mounts != nil {
		if mounts.Kind != yaml.SequenceNode {
			return "", errors.New("无法安全迁移 Dozzle 的自定义挂载")
		}
		mounts.Content = slices.DeleteFunc(mounts.Content, func(mount *yaml.Node) bool {
			if mount.Kind == yaml.ScalarNode {
				host, _, _ := strings.Cut(mount.Value, ":")
				legacy = legacy || host == "/var/run/docker.sock"
				return host == "/var/run/docker.sock"
			}
			if path := storeYAMLKey(mount, "source"); path != nil && path.Value == "/var/run/docker.sock" {
				legacy = true
				return true
			}
			return false
		})
	}
	if app == "traefik" && command != nil {
		if command.Kind != yaml.SequenceNode {
			return "", errors.New("请在编排编辑器中迁移 Traefik 的自定义启动命令")
		}
		command.Content = slices.DeleteFunc(command.Content, func(arg *yaml.Node) bool {
			value := strings.ToLower(arg.Value)
			if value == "--api.insecure" || value == "--api.insecure=true" {
				legacy = true
				return true
			}
			return false
		})
	}
	if !legacy {
		return "", nil
	}

	builtin, _ := findDockerApp(app)
	var defaults yaml.Node
	if err := yaml.Unmarshal([]byte(builtin.ComposeTemplate), &defaults); err != nil {
		return "", err
	}
	template := defaults.Content[0]
	newServices := storeYAMLKey(template, "services")
	newService := storeYAMLKey(newServices, app)
	appendList := func(target *yaml.Node, key string, items ...*yaml.Node) error {
		current := storeYAMLKey(target, key)
		if current == nil {
			current = &yaml.Node{Kind: yaml.SequenceNode}
			putComposeKey(target, key, current)
		}
		if current.Kind != yaml.SequenceNode {
			return fmt.Errorf("请在编排编辑器中迁移自定义的 %s", key)
		}
		current.Content = append(current.Content, items...)
		return nil
	}
	addMapping := func(target *yaml.Node, key string, additions *yaml.Node) error {
		current := storeYAMLKey(target, key)
		if current == nil {
			current = &yaml.Node{Kind: yaml.MappingNode}
			putComposeKey(target, key, current)
		}
		if current.Kind != yaml.MappingNode {
			return fmt.Errorf("请在编排编辑器中迁移自定义的 %s", key)
		}
		for i := 0; i < len(additions.Content); i += 2 {
			k := additions.Content[i].Value
			if storeYAMLKey(current, k) != nil {
				return fmt.Errorf("请先处理编排中的同名配置 %s", k)
			}
			putComposeKey(current, k, additions.Content[i+1])
		}
		return nil
	}

	if ports := storeYAMLKey(service, "ports"); ports != nil {
		if ports.Kind != yaml.SequenceNode {
			return "", errors.New("无法安全迁移自定义端口")
		}
		for _, port := range ports.Content {
			if port.Kind == yaml.MappingNode {
				if target := storeYAMLKey(port, "target"); target != nil && target.Value == "8080" {
					putComposeKey(port, "host_ip", composeString("127.0.0.1"))
				}
				continue
			}
			binding, protocol, _ := strings.Cut(port.Value, "/")
			index := strings.LastIndexByte(binding, ':')
			if index < 0 && binding == "8080" {
				*port = yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
					composeString("target"), {Kind: yaml.ScalarNode, Tag: "!!int", Value: "8080"},
					composeString("host_ip"), composeString("127.0.0.1"),
				}}
				if protocol != "" {
					putComposeKey(port, "protocol", composeString(protocol))
				}
				continue
			}
			if index < 0 || binding[index+1:] != "8080" {
				continue
			}
			last := binding[:index]
			published := last
			// 端口插值的默认值也可能含冒号，不能当作监听地址分隔符。
			if split := strings.LastIndexByte(last, ':'); split >= 0 && !strings.Contains(last[split+1:], "}") {
				published = last[split+1:]
			} else if variable := strings.Index(last, "$"+"{"); variable > 0 {
				published = last[variable:]
			}
			if published == "" {
				return "", errors.New("无法识别已有管理端口")
			}
			port.Value = "127.0.0.1:" + published + ":8080"
			if protocol != "" {
				port.Value += "/" + protocol
			}
		}
	}
	if err := addMapping(root, "configs", storeYAMLKey(template, "configs")); err != nil {
		return "", err
	}
	if err := appendList(service, "configs", storeYAMLKey(newService, "configs").Content...); err != nil {
		return "", err
	}
	if app == "traefik" {
		for _, arg := range command.Content {
			switch {
			case strings.HasPrefix(arg.Value, "--providers.file."), strings.HasPrefix(arg.Value, "--entrypoints.admin."):
				return "", errors.New("请在编排编辑器中合并 Traefik 的现有文件提供器或管理入口")
			}
		}
		for _, arg := range storeYAMLKey(newService, "command").Content {
			key, _, _ := strings.Cut(arg.Value, "=")
			if !slices.ContainsFunc(command.Content, func(old *yaml.Node) bool {
				actual, _, _ := strings.Cut(old.Value, "=")
				return actual == key
			}) {
				command.Content = append(command.Content, arg)
			}
		}
	} else {
		if storeYAMLKey(service, "network_mode") != nil || storeYAMLKey(services, "socket-proxy") != nil {
			return "", errors.New("请在编排编辑器中合并 Dozzle 的现有网络或代理")
		}
		if err := addMapping(root, "networks", storeYAMLKey(template, "networks")); err != nil {
			return "", err
		}
		if err := addMapping(service, "environment", storeYAMLKey(newService, "environment")); err != nil {
			return "", err
		}
		networks := storeYAMLKey(service, "networks")
		switch {
		case networks == nil:
			putComposeKey(service, "networks", storeYAMLKey(newService, "networks"))
		case networks.Kind == yaml.SequenceNode:
			networks.Content = append(networks.Content, composeString("docker_api"))
		case networks.Kind == yaml.MappingNode:
			putComposeKey(networks, "docker_api", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"})
		default:
			return "", errors.New("无法解析 Dozzle 的网络配置")
		}
		dep := storeYAMLKey(service, "depends_on")
		if dep != nil && dep.Kind == yaml.MappingNode {
			putComposeKey(dep, "socket-proxy", &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
				composeString("condition"), composeString("service_started"),
			}})
		} else if err := appendList(service, "depends_on", composeString("socket-proxy")); err != nil {
			return "", err
		}
		putComposeKey(services, "socket-proxy", storeYAMLKey(newServices, "socket-proxy"))
	}

	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&doc); err != nil {
		return "", err
	}
	return out.String(), encoder.Close()
}

func putComposeKey(target *yaml.Node, key string, value *yaml.Node) {
	if old := storeYAMLKey(target, key); old != nil {
		*old = *value
		return
	}
	target.Content = append(target.Content, composeString(key), value)
}

func composeString(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}
