package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// 已有应用的宿主机权限只对面板审核过的原始模板放行。
var trustedCompose = map[string]string{
	"portainer":        "3b949c0800b4ba475e1283990d8d21a7e77c0e0f09d0a992764ad393b07dac05",
	"crossdesk-server": "38f10ac262e1922db2c80eace18c52cdbbee692a3fae7e1a52c2136bec078e06",
	"jsonhero":         "7154f251b1c068156519f6d382e98d86545ddf590bb62c3cd0385035129701f9",
	"openvpn":          "419c31575423a5a8578e4c82b929d727ff52b87ed78d769707b9a660ba210895",
}

var composeVolumeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var composePortVariable = regexp.MustCompile(`^\$\{([A-Z_][A-Z0-9_]*)\}$`)
var serviceKeys = strings.Fields("image restart ports expose environment volumes networks command entrypoint depends_on healthcheck hostname user labels tty stdin_open extra_hosts configs secrets shm_size stop_grace_period cap_drop security_opt read_only init mem_limit cpus profiles")

func validateCompose(id, text string, portEnv map[string]string) error {
	if len(text) > 256<<10 {
		return errors.New("Compose 模板超过 256 KiB")
	}
	digest := sha256.Sum256([]byte(text))
	if trustedCompose[id] == hex.EncodeToString(digest[:]) {
		return nil
	}
	// 用合法占位值校验原始文件，运行时仍由面板写入实际端口和项目名。
	source := strings.NewReplacer("{{PORT}}", "8080", "{{PROJECT_NAME}}", "ezpanel").Replace(text)
	d := yaml.NewDecoder(strings.NewReader(source))
	var compose map[string]any
	if err := d.Decode(&compose); err != nil {
		return fmt.Errorf("Compose YAML 无效：%w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF || len(mapping(compose["services"])) == 0 {
		return errors.New("Compose 必须包含服务且只有一份 YAML 文档")
	}
	for key, section := range compose {
		entries := mapping(section)
		if entries == nil && !strings.HasPrefix(key, "x-") {
			return fmt.Errorf("Compose 配置 %s 必须是映射", key)
		}
		switch key {
		case "services":
			for name, value := range entries {
				if err := validateService(value, mapping(compose["volumes"]), portEnv); err != nil {
					return fmt.Errorf("服务 %s：%w", name, err)
				}
			}
		case "volumes":
			for name, value := range entries {
				if !composeVolumeName.MatchString(name) || value != nil && !emptyMap(value) {
					return errors.New("远程模板仅允许使用面板管理的数据卷")
				}
			}
		case "networks":
			for _, value := range entries {
				if value == nil || emptyMap(value) {
					continue
				}
				network, _ := value.(map[string]any)
				if !(len(network) == 1 && network["internal"] == true ||
					len(network) == 2 && network["external"] == true && network["name"] == "ezpanel-network") {
					return errors.New("远程模板仅允许项目网络或面板管理的网络")
				}
			}
		case "configs", "secrets":
			contentKey := "content"
			if key == "secrets" {
				contentKey = "environment"
			}
			for _, value := range entries {
				entry, _ := value.(map[string]any)
				content, ok := entry[contentKey].(string)
				if len(entry) != 1 || !ok || key == "secrets" && !validEnvKey(content) {
					return errors.New("远程模板的配置和密钥仅允许内联内容或表单环境变量")
				}
			}
		default:
			if !strings.HasPrefix(key, "x-") {
				return fmt.Errorf("远程模板不支持 Compose 配置 %s", key)
			}
		}
	}
	return nil
}

func mapping(value any) map[string]any {
	m, _ := value.(map[string]any)
	return m
}

func emptyMap(value any) bool {
	m, ok := value.(map[string]any)
	return ok && len(m) == 0
}

func validateService(value any, declaredVolumes map[string]any, portEnv map[string]string) error {
	service, ok := value.(map[string]any)
	if !ok || service["image"] == nil {
		return errors.New("远程模板服务必须指定镜像")
	}
	for key := range service {
		if !slices.Contains(serviceKeys, key) {
			return fmt.Errorf("远程模板不支持服务配置 %s", key)
		}
	}
	if config, exists := service["ports"]; exists {
		ports, ok := config.([]any)
		if !ok {
			return errors.New("ports 必须为端口映射列表")
		}
		for _, port := range ports {
			if _, err := ParsePublishedPort(port, portEnv); err != nil {
				return err
			}
		}
	}
	if config, exists := service["volumes"]; exists {
		mounts, ok := config.([]any)
		if !ok {
			return errors.New("服务挂载列表无效")
		}
		for _, mount := range mounts {
			text, ok := mount.(string)
			source, _, hasSource := strings.Cut(text, ":")
			_, named := declaredVolumes[source]
			relative := strings.HasPrefix(source, "./") && filepath.IsLocal(strings.TrimPrefix(source, "./")) && !strings.ContainsAny(source, "$~\\")
			if !ok || !hasSource || (!named && !relative) {
				return errors.New("远程模板仅允许挂载声明的数据卷和项目内的相对路径")
			}
		}
	}
	if config, exists := service["security_opt"]; exists {
		options, ok := config.([]any)
		if !ok || len(options) != 1 || options[0] != "no-new-privileges:true" {
			return errors.New("远程模板仅允许 no-new-privileges 安全选项")
		}
	}
	return nil
}

type PublishedPort struct {
	Host     string
	Port     int
	Protocol string
}

func ParsePublishedPort(value any, env map[string]string) (PublishedPort, error) {
	text, ok := value.(string)
	invalid := errors.New(`ports 仅支持 "宿主端口:容器端口" 或 "宿主 IPv4:宿主端口:容器端口"，可附加 /tcp 或 /udp`)
	if !ok {
		return PublishedPort{}, invalid
	}
	address, protocol, hasProtocol := strings.Cut(text, "/")
	if !hasProtocol {
		protocol = "tcp"
	}
	parts := strings.Split(address, ":")
	if len(parts) < 2 || len(parts) > 3 || (protocol != "tcp" && protocol != "udp") {
		return PublishedPort{}, invalid
	}
	binding := PublishedPort{Protocol: protocol}
	if len(parts) == 3 {
		binding.Host = parts[0]
		if net.ParseIP(binding.Host).To4() == nil {
			return PublishedPort{}, invalid
		}
	}
	for i, field := range parts[len(parts)-2:] {
		number := field
		if match := composePortVariable.FindStringSubmatch(field); match != nil {
			number = env[match[1]]
		}
		port, err := strconv.ParseUint(number, 10, 16)
		if err != nil || port == 0 {
			return PublishedPort{}, fmt.Errorf("端口 %q 须为 1 至 65535 的整数", field)
		}
		if i == 0 {
			binding.Port = int(port)
		}
	}
	return binding, nil
}
