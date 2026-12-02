package docker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	storeDataPath  = "${EZPANEL_STORE_DATA_DIR}/"
	storeInitLabel = "ezpanel.appstore.init"
)

var storeVolumeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func storeComposeStorage(source, volumeDir, zoneFile string) (text string, builds bool, err error) {
	var doc yaml.Node
	if err = yaml.Unmarshal([]byte(source), &doc); err != nil {
		return "", false, err
	}
	root := doc.Content[0]
	services := storeYAMLKey(root, "services")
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
			return "", false, fmt.Errorf("应用卷名称无效：%s", name)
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
					return fmt.Errorf("应用数据路径须为真实目录：%s", dir)
				}
			}
		}
	}
	return nil
}
