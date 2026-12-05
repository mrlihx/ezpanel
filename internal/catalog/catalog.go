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

	"ezpanel/internal/localize"
)

const Schema = 1

type Field struct {
	LabelCode      string `json:"-" yaml:"-"`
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
	Official      bool                `json:"-" yaml:"-"`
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
			return nil, localize.Error("error.invalid_application_directory", id)
		}
		dir := path.Join("docker", id)
		var app App
		if err := readYAML(files, path.Join(dir, "app.yaml"), &app); err != nil {
			return nil, err
		}
		if app.ID != id {
			return nil, localize.Error("error.applying_id_does_not_match_directory", id)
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
		return localize.Error("error.only_one_yaml_document_is_supported", name)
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
		return localize.Error("error.directory_allows_only_one_json_document")
	}
	return nil
}

func (b *Bundle) validate() error {
	if b.Schema != Schema {
		return localize.Error("error.apply_directory_format_not_compatible_with_this")
	}
	if b.Revision >= 1<<53 {
		return localize.Error("error.apply_directory_version_beyond_support")
	}
	if len(b.Apps) == 0 || len(b.Apps) > 500 || len(b.DockerMirrors) > 32 {
		return localize.Error("error.invalid_number_of_directories_or_mirror_sources")
	}
	if b.Files != nil && (b.Revision == 0 || len(b.Files) != len(b.Apps)) {
		return localize.Error("error.incomplete_list_of_applications_catalogues")
	}
	seen := make(map[string]bool, len(b.Apps))
	for _, app := range b.Apps {
		if seen[app.ID] || !appID.MatchString(app.ID) || strings.TrimSpace(app.Name) == "" || strings.TrimSpace(app.Category) == "" || len([]rune(app.Name)) > 100 || strings.IndexFunc(app.Name, unicode.IsControl) >= 0 {
			return localize.Error("error.invalid_application_of_identification_name_or_classification", app.ID)
		}
		seen[app.ID] = true
		var err error
		if b.Files != nil {
			err = validateAppFiles(b.Revision, app, b.Files[app.ID])
		} else {
			err = app.validate()
		}
		if err != nil {
			return localize.Wrap("error.apply", 1, app.ID, err)
		}
	}
	seenMirrors := make(map[string]bool, len(b.DockerMirrors))
	for i, raw := range b.DockerMirrors {
		mirror, err := NormalizeDockerMirror(raw)
		if err != nil {
			return localize.Wrap("error.i_don_t_think_so_a_mirror", 1, fmt.Sprintf("%d", i+1), err)
		}
		if seenMirrors[mirror] {
			return localize.Error("error.i_don_t_think_so_mirror_source", fmt.Sprintf("%d", i+1), mirror)
		}
		seenMirrors[mirror] = true
		b.DockerMirrors[i] = mirror
	}
	return nil
}

func (a App) validate() error {
	if a.RegistryURL != "" {
		if _, err := httpsURL(a.RegistryURL, true); err != nil {
			return localize.Error("error.image_repository_link_invalid")
		}
	}
	if a.Unavailable == "" && (a.DefaultPort < 1 || a.DefaultPort > 65535 || a.Image == "") || a.StartupTimeout < 0 || a.StartupTimeout > 1200 {
		return localize.Error("error.invalid_image_port_or_startup_timeout")
	}
	for _, arch := range a.Architectures {
		if !slices.Contains([]string{"amd64", "arm64"}, arch) {
			return localize.Error("error.server_structure_is_invalid")
		}
	}
	engines := make(map[string]bool, len(a.Databases))
	for _, db := range a.Databases {
		if !slices.Contains([]string{"mysql", "postgresql", "redis"}, db) || engines[db] {
			return localize.Error("error.database_type_invalid_or_duplicate")
		}
		engines[db] = true
	}
	for _, ext := range a.PostgresExtensions {
		if !engines["postgresql"] || ext != "vector" {
			return localize.Error("error.postgresql_extension_invalid")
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
			return localize.Error("error.deployment_field_is_invalid", field.Key)
		}
		portEnv[field.Key] = "8080"
	}
	if a.PublicURLKey != "" && !validEnvKey(a.PublicURLKey) {
		return localize.Error("error.access_to_address_fields_is_invalid")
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
		return nil, localize.Error("error.require_effective_https_address")
	}
	return u, nil
}

func NormalizeDockerMirror(address string) (string, error) {
	u, err := httpsURL(strings.TrimRight(strings.TrimSpace(address), "/"), false)
	invalid := localize.Error("error.please_enter_a_valid_https_mirror_acceleration")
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
