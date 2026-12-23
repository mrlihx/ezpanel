package docker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ezpanel/internal/store"

	"gopkg.in/yaml.v3"
)

func TestAdminComposeMigrationKeepsExistingProjectSettings(t *testing.T) {
	for _, tc := range []struct {
		app, source  string
		keep, remove []string
	}{
		{"dozzle", `services:
  dozzle:
    image: amir20/dozzle:8
    ports:
      - 19080:8080
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
      - dozzle_data:/data
    environment:
      TZ: Asia/Shanghai
    networks:
      - storage
networks:
  storage: {}
volumes:
  dozzle_data: {}
`, []string{"127.0.0.1:19080:8080", "dozzle_data:/data", "TZ: Asia/Shanghai", "storage", "DOZZLE_AUTH_PROVIDER: simple", "socket-proxy:"}, nil},
		{"traefik", `services:
  traefik:
    image: traefik:v3.2
    command:
      - --api.insecure=true
      - --entrypoints.web.address=:80
      - --log.level=INFO
    ports:
      - 19081:8080
      - 8180:80
    volumes:
      - traefik_data:/etc/traefik
volumes:
  traefik_data: {}
`, []string{"127.0.0.1:19081:8080", "8180:80", "traefik_data:/etc/traefik", "--log.level=INFO", "basicAuth:"}, []string{"--api.insecure=true"}},
	} {
		t.Run(tc.app, func(t *testing.T) {
			out, err := migrateAdminCompose(tc.app, tc.source)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range tc.keep {
				if !strings.Contains(out, value) {
					t.Fatalf("missing %s in:\n%s", value, out)
				}
			}
			for _, value := range tc.remove {
				if strings.Contains(out, value) {
					t.Fatalf("unexpected %s in:\n%s", value, out)
				}
			}
			if next, err := migrateAdminCompose(tc.app, out); err != nil || next != "" {
				t.Fatalf("migration should be idempotent: %q, %v", next, err)
			}
		})
	}
}

func TestNormalizedManagementChecksOverrideAndPortBinding(t *testing.T) {
	const source = `services:
  traefik:
    image: traefik:v3.2
    command:
      - --api.insecure=true
    ports:
      - 8080
      - "${HTTP_PORT:-8180}:80"
`
	migrated, err := migrateAdminCompose("traefik", source)
	if err != nil || !strings.Contains(migrated, "host_ip: 127.0.0.1") || !strings.Contains(migrated, "${HTTP_PORT:-8180}:80") {
		t.Fatalf("migration did not preserve the custom HTTP port and isolate the management port: %v\n%s", err, migrated)
	}

	// Compose resolves short ports, overrides and environment variables before this check.
	input := `{
		"services":{"traefik":{
			"ports":[{"target":8080,"host_ip":"127.0.0.1"},{"target":80,"published":"8180"}],
			"command":["--api.dashboard=true","--entrypoints.admin.address=:8080","--providers.file.filename=/run/ezpanel-dashboard.yml"],
			"configs":[{"source":"traefik_dashboard","target":"/run/ezpanel-dashboard.yml"}]
		}}
	}`
	var model adminComposeModel
	if err := json.Unmarshal([]byte(input), &model); err != nil {
		t.Fatal(err)
	}
	var template struct {
		Configs map[string]struct{ Content string }
	}
	if err := yaml.Unmarshal([]byte(migrated), &template); err != nil {
		t.Fatal(err)
	}
	auth := template.Configs["traefik_dashboard"]
	auth.Content = strings.ReplaceAll(auth.Content, "${TRAEFIK_ADMIN_PASSWORD_HASH:?Traefik password hash is required}", "$2a$10$example")
	template.Configs["traefik_dashboard"] = auth
	model.Configs = template.Configs
	if !model.managementProtected("traefik") {
		t.Fatal("authenticated loopback binding was rejected")
	}
	service := model.Services["traefik"]
	service.Ports[0].HostIP = "0.0.0.0"
	model.Services["traefik"] = service
	if model.managementProtected("traefik") {
		t.Fatal("override exposed the management port")
	}
	service.Ports[0].HostIP = "127.0.0.1"
	service.Environment = map[string]string{"TRAEFIK_API_INSECURE": "true"}
	model.Services["traefik"] = service
	if model.managementProtected("traefik") {
		t.Fatal("interpolated insecure API setting escaped validation")
	}
}

func TestComposeCLIValidatesInstalledManagementTemplates(t *testing.T) {
	ctx := t.Context()
	cli, err := detectComposeCLI(ctx)
	if err != nil || !cli.v2 {
		t.Skip("Docker Compose V2 is unavailable")
	}
	for _, name := range []string{"dozzle", "traefik"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			yamlPath, envPath := filepath.Join(dir, "compose.yaml"), filepath.Join(dir, ".env")
			app, ok := findDockerApp(name)
			if !ok {
				t.Fatal("missing app template")
			}
			compose := strings.ReplaceAll(app.ComposeTemplate, "{{PORT}}", "19080")
			hash := strings.ToUpper(name) + "_ADMIN_PASSWORD_HASH"
			env := formatDotEnvLine(hash, "$2a$10$example") + "\nTRAEFIK_HTTP_PORT=8180\n"
			for file, content := range map[string]string{yamlPath: compose, envPath: env} {
				if err := os.WriteFile(file, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			project := composeProjectView{DockerComposeProject: store.DockerComposeProject{
				Name: "ezpanel-compat", WorkDir: dir, ComposeFiles: []string{yamlPath}, EnvFile: envPath,
			}}
			if err := cli.checkAdminCompose(ctx, project, name); err != nil {
				t.Fatal(err)
			}
			override := filepath.Join(dir, "override.yaml")
			body := "services:\n  " + name + ":\n    ports:\n      - 19081:8080\n"
			if err := os.WriteFile(override, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			project.ComposeFiles = append(project.ComposeFiles, override)
			if err := cli.checkAdminCompose(ctx, project, name); err == nil {
				t.Fatal("publishing port 8080 from an override escaped the management checks")
			}
		})
	}
}
