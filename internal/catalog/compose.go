package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"ezpanel/internal/localize"
)

// 已有应用的宿主机权限只对面板审核过的原始模板放行。
var trustedCompose = map[string]string{
	"portainer":        "3b949c0800b4ba475e1283990d8d21a7e77c0e0f09d0a992764ad393b07dac05",
	"crossdesk-server": "2e70002952a42d554d23e9b16976992822a2c92ccebc7095b9de89bcdb68e0eb",
	"jsonhero":         "7154f251b1c068156519f6d382e98d86545ddf590bb62c3cd0385035129701f9",
	"openvpn":          "419c31575423a5a8578e4c82b929d727ff52b87ed78d769707b9a660ba210895",
	"dozzle":           "6eea7c2571452ea9f0f565e323bc391113de3beafa5d2fc8dcf4b56873e9d424",
	"wg-easy":          "3df10c3c963493b3ba4fa153e4f20910e02a929f7a5d4205b9b13ff36717c289",
}

var composeVolumeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var composePortVariable = regexp.MustCompile(`^\$\{([A-Z_][A-Z0-9_]*)\}$`)
var serviceKeys = strings.Fields("image restart ports expose environment volumes networks command entrypoint depends_on healthcheck hostname user labels tty stdin_open extra_hosts configs secrets shm_size stop_grace_period cap_drop security_opt read_only init mem_limit cpus profiles")

func validateCompose(id, text string, portEnv map[string]string) error {
	if len(text) > 256<<10 {
		return localize.Error("error.compose_templates_more_than_256_kib")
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
		return localize.Wrap("error.common_yaml_invalid", 0, err)
	}
	if err := d.Decode(new(any)); err != io.EOF || len(mapping(compose["services"])) == 0 {
		return localize.Error("error.compose_must_contain_services_and_have_only")
	}
	for key, section := range compose {
		entries := mapping(section)
		if entries == nil && !strings.HasPrefix(key, "x-") {
			return localize.Error("error.compose_configuration_must_be_a_map", fmt.Sprintf("%s", key))
		}
		switch key {
		case "services":
			for name, value := range entries {
				if err := validateService(value, mapping(compose["volumes"]), portEnv); err != nil {
					return localize.Wrap("error.services", 1, fmt.Sprintf("%s", name), err)
				}
			}
		case "volumes":
			for name, value := range entries {
				if !composeVolumeName.MatchString(name) || value != nil && !emptyMap(value) {
					return localize.Error("error.remote_template_allows_only_the_data_volume")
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
					return localize.Error("error.remote_template_allows_only_the_project_network")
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
					return localize.Error("error.the_configuration_and_key_of_a_remote")
				}
			}
		default:
			if !strings.HasPrefix(key, "x-") {
				return localize.Error("error.remote_templates_do_not_support_compose_configuration", fmt.Sprintf("%s", key))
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
		return localize.Error("error.remote_template_service_must_specify_images")
	}
	for key := range service {
		if !slices.Contains(serviceKeys, key) {
			return localize.Error("error.remote_template_does_not_support_service_configuration", fmt.Sprintf("%s", key))
		}
	}
	if config, exists := service["ports"]; exists {
		ports, ok := config.([]any)
		if !ok {
			return localize.Error("error.ports_must_map_the_list_of_ports")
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
			return localize.Error("error.the_list_of_services_is_invalid")
		}
		for _, mount := range mounts {
			text, ok := mount.(string)
			source, _, hasSource := strings.Cut(text, ":")
			_, named := declaredVolumes[source]
			relative := strings.HasPrefix(source, "./") && filepath.IsLocal(strings.TrimPrefix(source, "./")) && !strings.ContainsAny(source, "$~\\")
			if !ok || !hasSource || (!named && !relative) {
				return localize.Error("error.remote_template_allows_only_the_mount_of")
			}
		}
	}
	if config, exists := service["security_opt"]; exists {
		options, ok := config.([]any)
		if !ok || len(options) != 1 || options[0] != "no-new-privileges:true" {
			return localize.Error("error.remote_templates_only_allow_no_new_privileges")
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
	invalid := localize.Error("error.ports_only_support_host_port_container_port")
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
			return PublishedPort{}, localize.Error("error.port_integer_numbers_to_be_1_to", fmt.Sprintf("%q", field))
		}
		if i == 0 {
			binding.Port = int(port)
		}
	}
	return binding, nil
}
