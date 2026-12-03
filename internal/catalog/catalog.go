package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

const Schema = 1

type Field struct {
	Label          string `json:"label" yaml:"label"`
	Key            string `json:"key" yaml:"key"`
	DefaultValue   string `json:"defaultValue" yaml:"defaultValue"`
	Secret         bool   `json:"secret" yaml:"secret"`
	ExternalSecret bool   `json:"externalSecret,omitempty" yaml:"externalSecret"`
	AutoGenerate   bool   `json:"autoGenerate,omitempty" yaml:"autoGenerate"`
	SecretFormat   string `json:"secretFormat,omitempty" yaml:"secretFormat"`
	Address        string `json:"address,omitempty" yaml:"address"`
	Required       bool   `json:"required,omitempty" yaml:"required"`
	MinLength      int    `json:"minLength,omitempty" yaml:"minLength"`
	MaxLength      int    `json:"maxLength,omitempty" yaml:"maxLength"`
}

type App struct {
	ID                 string   `json:"id" yaml:"id"`
	Name               string   `json:"name" yaml:"name"`
	Category           string   `json:"category" yaml:"category"`
	Description        string   `json:"description" yaml:"description"`
	Image              string   `json:"image" yaml:"image"`
	RegistryURL        string   `json:"registryUrl" yaml:"registryUrl"`
	DefaultPort        int      `json:"defaultPort" yaml:"defaultPort"`
	EnvFields          []Field  `json:"envFields" yaml:"envFields"`
	Databases          []string `json:"databases,omitempty" yaml:"databases"`
	PostgresExtensions []string `json:"postgresExtensions,omitempty" yaml:"postgresExtensions"`
	Requirements       string   `json:"requirements,omitempty" yaml:"requirements"`
	Architectures      []string `json:"architectures,omitempty" yaml:"architectures"`
	StartupTimeout     int      `json:"startupTimeout,omitempty" yaml:"startupTimeout"`
	PublicURLKey       string   `json:"publicUrlKey,omitempty" yaml:"publicUrlKey"`
	Unavailable        string   `json:"unavailable,omitempty" yaml:"unavailable"`
	ComposeTemplate    string   `json:"composeTemplate" yaml:"-"`
}

type Bundle struct {
	Schema        int                 `json:"schema"`
	Revision      uint64              `json:"revision"`
	Apps          []App               `json:"apps"`
	DockerMirrors []string            `json:"dockerMirrors"`
	Files         map[string]AppFiles `json:"files,omitempty"`
}

var appID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,56}$`)
var envKey = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
var registryHost = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)*[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`)
var registryPrefix = regexp.MustCompile(`^(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*$`)

func ReadSource(files fs.FS) (*Bundle, error) {
	b := &Bundle{Schema: Schema}
	var ids []string
	if err := readYAML(files, "docker/index.yaml", &ids); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if !appID.MatchString(id) {
			return nil, fmt.Errorf("无效的应用目录：%s", id)
		}
		dir := path.Join("docker", id)
		var app App
		if err := readYAML(files, path.Join(dir, "app.yaml"), &app); err != nil {
			return nil, err
		}
		if app.ID != id {
			return nil, fmt.Errorf("应用 ID 与目录不一致：%s", id)
		}
		compose, err := fs.ReadFile(files, path.Join(dir, "compose.yaml"))
		if err != nil && !(app.Unavailable != "" && errors.Is(err, fs.ErrNotExist)) {
			return nil, err
		}
		app.ComposeTemplate = string(compose)
		b.Apps = append(b.Apps, app)
	}
	if err := readYAML(files, "sources/docker-mirrors.yaml", &b.DockerMirrors); err != nil {
		return nil, err
	}
	return b, b.validate()
}

func readYAML(files fs.FS, name string, target any) error {
	f, err := files.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return decodeYAML(f, name, target)
}

func decodeYAML(reader io.Reader, name string, target any) error {
	decoder := yaml.NewDecoder(reader)
	decoder.KnownFields(true)
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("%s: 仅支持一份 YAML 文档", name)
	}
	return nil
}

func decodeJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("目录只允许一个 JSON 文档")
	}
	return nil
}

func (b *Bundle) validate() error {
	if b.Schema != Schema {
		return errors.New("应用目录格式与此面板版本不兼容")
	}
	if b.Revision >= 1<<53 {
		return errors.New("应用目录版本超过支持范围")
	}
	if len(b.Apps) == 0 || len(b.Apps) > 500 || len(b.DockerMirrors) > 32 {
		return errors.New("应用目录或镜像源数量无效")
	}
	if b.Files != nil && (b.Revision == 0 || len(b.Files) != len(b.Apps)) {
		return errors.New("应用目录文件清单不完整")
	}
	seen := make(map[string]bool, len(b.Apps))
	for _, app := range b.Apps {
		if seen[app.ID] || !appID.MatchString(app.ID) || strings.TrimSpace(app.Name) == "" || strings.TrimSpace(app.Category) == "" || len([]rune(app.Name)) > 100 || strings.IndexFunc(app.Name, unicode.IsControl) >= 0 {
			return fmt.Errorf("应用标识、名称或分类无效：%s", app.ID)
		}
		seen[app.ID] = true
		var err error
		if b.Files != nil {
			err = validateAppFiles(b.Revision, app, b.Files[app.ID])
		} else {
			err = app.validate()
		}
		if err != nil {
			return fmt.Errorf("应用 %s：%w", app.ID, err)
		}
	}
	seenMirrors := make(map[string]bool, len(b.DockerMirrors))
	for i, raw := range b.DockerMirrors {
		mirror, err := NormalizeDockerMirror(raw)
		if err != nil {
			return fmt.Errorf("第 %d 个镜像源无效：%w", i+1, err)
		}
		if seenMirrors[mirror] {
			return fmt.Errorf("第 %d 个镜像源重复：%s", i+1, mirror)
		}
		seenMirrors[mirror] = true
		b.DockerMirrors[i] = mirror
	}
	return nil
}

func (a App) validate() error {
	if a.RegistryURL != "" {
		if _, err := httpsURL(a.RegistryURL, true); err != nil {
			return errors.New("镜像仓库链接无效")
		}
	}
	if a.Unavailable == "" && (a.DefaultPort < 1 || a.DefaultPort > 65535 || a.Image == "") || a.StartupTimeout < 0 || a.StartupTimeout > 1200 {
		return errors.New("镜像、端口或启动超时无效")
	}
	for _, arch := range a.Architectures {
		if !slices.Contains([]string{"amd64", "arm64"}, arch) {
			return errors.New("服务器架构无效")
		}
	}
	engines := make(map[string]bool, len(a.Databases))
	for _, db := range a.Databases {
		if !slices.Contains([]string{"mysql", "postgresql", "redis"}, db) || engines[db] {
			return errors.New("数据库类型无效或重复")
		}
		engines[db] = true
	}
	for _, ext := range a.PostgresExtensions {
		if !engines["postgresql"] || ext != "vector" {
			return errors.New("PostgreSQL 扩展无效")
		}
	}
	// 发布时用占位值检查表单变量，部署时由同一套规则校验用户填写的端口。
	portEnv := make(map[string]string, len(a.EnvFields)+1)
	for _, field := range a.EnvFields {
		if !validEnvKey(field.Key) || portEnv[field.Key] != "" || field.Label == "" ||
			field.MinLength < 0 || field.MaxLength < 0 || field.MaxLength > 4096 || field.MinLength > 4096 ||
			field.MaxLength > 0 && field.MinLength > field.MaxLength ||
			!slices.Contains([]string{"", "public", "local", "host"}, field.Address) ||
			!slices.Contains([]string{"", "base64", "base64url", "hex32", "uuid"}, field.SecretFormat) {
			return fmt.Errorf("部署字段无效：%s", field.Key)
		}
		portEnv[field.Key] = "8080"
	}
	if a.PublicURLKey != "" && !validEnvKey(a.PublicURLKey) {
		return errors.New("访问地址字段无效")
	}
	if a.Unavailable != "" && a.ComposeTemplate == "" {
		return nil
	}
	portEnv["PORT"] = "8080"
	return validateCompose(a.ID, a.ComposeTemplate, portEnv)
}

func validEnvKey(key string) bool {
	return envKey.MatchString(key) && !strings.HasPrefix(key, "COMPOSE_") && !strings.HasPrefix(key, "DOCKER_") && !strings.HasPrefix(key, "EZPANEL_")
}

func httpsURL(raw string, query bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (!query && (u.RawQuery != "" || u.ForceQuery || u.Fragment != "")) {
		return nil, errors.New("需要有效的 HTTPS 地址")
	}
	return u, nil
}

func NormalizeDockerMirror(address string) (string, error) {
	u, err := httpsURL(strings.TrimRight(strings.TrimSpace(address), "/"), false)
	invalid := errors.New("请输入有效的 HTTPS 镜像加速地址，可带端口和仓库前缀")
	if err != nil || u.RawPath != "" || !registryPrefix.MatchString(u.Path) {
		return "", invalid
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if net.ParseIP(host) == nil && !registryHost.MatchString(host) || (host != "localhost" && !strings.ContainsAny(host, ".:") && port == "") {
		return "", invalid
	}
	if port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return "", invalid
		}
	}
	return "https://" + strings.ToLower(strings.TrimSuffix(u.Host, ":")) + u.Path, nil
}
