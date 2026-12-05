package docker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"ezpanel/internal/localize"
)

const (
	storeDataPath  = "${EZPANEL_STORE_DATA_DIR}/"
	storeInitLabel = "ezpanel.appstore.init"
)

var storeVolumeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
var errStoreImageTagUnavailable = localize.Error("error.this_application_template_does_not_support_custom")

type storeImageSelection struct {
	reference string
	tag       string
	explicit  bool
}

type storeImageTarget struct {
	service   *yaml.Node
	reference string
}

func storeImageRepository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if colon := strings.LastIndexByte(image, ':'); colon > strings.LastIndexByte(image, '/') {
		return image[:colon]
	}
	return image
}

func storeAppImageTargets(services *yaml.Node, reference string, includeBuild bool) ([]storeImageTarget, error) {
	if services == nil || services.Kind != yaml.MappingNode || reference == "" {
		return nil, nil
	}
	primary := storeImageRepository(reference)
	var targets []storeImageTarget
	matched := false
	for i := 1; i < len(services.Content); i += 2 {
		service := services.Content[i]
		var definition struct {
			Image string    `yaml:"image"`
			Build yaml.Node `yaml:"build"`
		}
		if err := service.Decode(&definition); err != nil {
			return nil, err
		}
		if !includeBuild && definition.Build.Kind != 0 {
			continue
		}
		repo := storeImageRepository(definition.Image)
		if repo == primary {
			matched = true
		} else if !(primary == "langgenius/dify-web" && repo == "langgenius/dify-api" ||
			primary == "maxkeytop/maxkey" && slices.Contains([]string{"maxkeytop/maxkey-mgt", "maxkeytop/maxkey-frontend", "maxkeytop/maxkey-mgt-frontend"}, repo) ||
			primary == "teslamate/teslamate" && repo == "teslamate/grafana" ||
			primary == "ghcr.io/immich-app/immich-server" && repo == "ghcr.io/immich-app/immich-machine-learning") {
			continue
		}
		targets = append(targets, storeImageTarget{service: service, reference: definition.Image})
	}
	if !matched {
		return nil, nil
	}
	return targets, nil
}

func storeComposeStorage(source, volumeDir, zoneFile string, selection storeImageSelection) (text string, builds bool, err error) {
	var doc yaml.Node
	if err = yaml.Unmarshal([]byte(source), &doc); err != nil {
		return "", false, err
	}
	root := doc.Content[0]
	services := storeYAMLKey(root, "services")
	if selection.tag != "" {
		targets, err := storeAppImageTargets(services, selection.reference, !selection.explicit)
		if err != nil {
			return "", false, err
		}
		if len(targets) == 0 && selection.explicit {
			return "", false, errStoreImageTagUnavailable
		}
		for _, target := range targets {
			image := storeImageRepository(target.reference) + ":" + selection.tag
			// 给继承 YAML 锚点的服务单独写入镜像，避免修改共享配置。
			node := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: image}
			if current := storeYAMLKey(target.service, "image"); current != nil {
				if current.Kind == yaml.ScalarNode {
					current.Value = image
				} else {
					*current = *node
				}
			} else {
				target.service.Content = append(target.service.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "image"}, node)
			}
		}
	}
	changed := false
	if services != nil && services.Kind == yaml.MappingNode {
		initServices := map[string]bool{}
		for i := 1; i < len(services.Content); i += 2 {
			service := services.Content[i]
			env := storeYAMLKey(service, "environment")
			if env == nil {
				env = &yaml.Node{Kind: yaml.MappingNode}
				service.Content = append(service.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "environment"}, env)
			}
			if env.Kind == yaml.SequenceNode {
				env.Content = append(env.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "TZ=${EZPANEL_STORE_TZ}"})
			} else if storeYAMLKey(env, "TZ") == nil {
				env.Content = append(env.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "TZ"}, &yaml.Node{Kind: yaml.ScalarNode, Value: "${EZPANEL_STORE_TZ}"})
			}
			if zoneFile != "" {
				mounts := storeYAMLKey(service, "volumes")
				if mounts == nil {
					mounts = &yaml.Node{Kind: yaml.SequenceNode}
					service.Content = append(service.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "volumes"}, mounts)
				}
				// 仅补充当前时区的规则文件，保留镜像初始化 /etc/localtime 的能力。
				mounts.Content = append(mounts.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: zoneFile + ":" + zoneFile + ":ro"})
			}
			changed = true
			builds = builds || storeYAMLKey(service, "build") != nil
			deps := storeYAMLKey(service, "depends_on")
			if deps == nil || deps.Kind != yaml.MappingNode {
				continue
			}
			for j := 0; j < len(deps.Content); j += 2 {
				condition := storeYAMLKey(deps.Content[j+1], "condition")
				if condition != nil && condition.Value == "service_completed_successfully" {
					initServices[deps.Content[j].Value] = true
				}
			}
		}
		for name := range initServices {
			def := storeYAMLKey(services, name)
			if def == nil || def.Kind != yaml.MappingNode {
				continue
			}
			labels := storeYAMLKey(def, "labels")
			if labels == nil {
				labels = &yaml.Node{Kind: yaml.MappingNode}
				def.Content = append(def.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "labels"}, labels)
			}
			if labels.Kind == yaml.MappingNode {
				labels.Content = append(labels.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: storeInitLabel}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "true"})
			} else if labels.Kind == yaml.SequenceNode {
				labels.Content = append(labels.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: storeInitLabel + "=true"})
			}
			changed = true
		}
	}
	volumes := storeYAMLKey(root, "volumes")
	if volumes == nil {
		volumes = &yaml.Node{}
	}
	for i := 0; i < len(volumes.Content); i += 2 {
		name, def := volumes.Content[i].Value, volumes.Content[i+1]
		if def.Tag != "!!null" && (def.Kind != yaml.MappingNode || len(def.Content) != 0) {
			continue
		}
		if !storeVolumeName.MatchString(name) {
			return "", false, localize.Error("error.application_volume_name_invalid", fmt.Sprintf("%s", name))
		}
		// 保留 Docker 数据卷的镜像初始化行为，实际文件落在宿主机项目目录。
		mount := struct {
			Driver string            `yaml:"driver"`
			Opts   map[string]string `yaml:"driver_opts"`
		}{"local", map[string]string{"type": "none", "o": "bind", "device": volumeDir + name}}
		if err = def.Encode(mount); err != nil {
			return "", false, err
		}
		changed = true
	}
	if !changed {
		return source, builds, nil
	}
	var out strings.Builder
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err = enc.Encode(&doc); err != nil {
		return "", false, err
	}
	return out.String(), builds, nil
}

func storeYAMLKey(node *yaml.Node, key string) *yaml.Node {
	if node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

func prepareStoreStorage(workDir, text string) error {
	var compose struct {
		Volumes map[string]struct {
			Options map[string]string `yaml:"driver_opts"`
		}
	}
	if err := yaml.Unmarshal([]byte(text), &compose); err != nil {
		return err
	}
	for name, volume := range compose.Volumes {
		device := volume.Options["device"]
		if device == storeDataPath+name && storeVolumeName.MatchString(name) {
			for _, dir := range []string{filepath.Join(workDir, "volumes"), filepath.Join(workDir, "volumes", name)} {
				if err := os.Mkdir(dir, 0750); err != nil && !errors.Is(err, os.ErrExist) {
					return err
				}
				st, err := os.Lstat(dir)
				if err != nil || !st.IsDir() {
					return localize.Error("error.the_application_path_shall_be_a_true", fmt.Sprintf("%s", dir))
				}
			}
		}
	}
	return nil
}
