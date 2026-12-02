package docker

import (
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAdditionalDockerApps(t *testing.T) {
	tests := []struct {
		id      string
		service string
		port    string
		volumes []string
	}{
		{"freshrss", "freshrss", "{{PORT}}:80", []string{"freshrss_data:/var/www/FreshRSS/data", "freshrss_extensions:/var/www/FreshRSS/extensions"}},
		{"paperless-ngx", "paperless", "{{PORT}}:8000", []string{"paperless_data:/usr/src/paperless/data", "paperless_media:/usr/src/paperless/media", "./consume:/usr/src/paperless/consume", "./export:/usr/src/paperless/export"}},
		{"navidrome", "navidrome", "{{PORT}}:4533", []string{"navidrome_data:/data", "./music:/music:ro"}},
		{"audiobookshelf", "audiobookshelf", "{{PORT}}:80", []string{"audiobookshelf_config:/config", "audiobookshelf_metadata:/metadata", "./audiobooks:/audiobooks", "./podcasts:/podcasts"}},
		{"mealie", "mealie", "{{PORT}}:9000", []string{"mealie_data:/app/data"}},
		{"adguard-home", "adguard-home", "{{PORT}}:3000", []string{"adguard_config:/opt/adguardhome/conf", "adguard_work:/opt/adguardhome/work"}},
		{"lxserver", "lxserver", "{{PORT}}:9527", []string{"lxserver_data:/server/data", "lxserver_cache:/server/cache", "lxserver_music:/server/music"}},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			app, ok := findDockerApp(tt.id)
			if !ok {
				t.Fatalf("application %q is missing", tt.id)
			}
			var compose struct {
				Services map[string]struct {
					Image   string   `yaml:"image"`
					Ports   []string `yaml:"ports"`
					Volumes []string `yaml:"volumes"`
				} `yaml:"services"`
			}
			if err := yaml.Unmarshal([]byte(app.ComposeTemplate), &compose); err != nil {
				t.Fatal(err)
			}
			service := compose.Services[tt.service]
			if service.Image != app.Image || len(service.Ports) == 0 || service.Ports[0] != tt.port {
				t.Fatalf("unexpected service configuration: %+v", service)
			}
			for _, volume := range tt.volumes {
				if !slices.Contains(service.Volumes, volume) {
					t.Errorf("missing persistent mount %q", volume)
				}
			}
			if tt.id == "adguard-home" && (!slices.Contains(service.Ports, "${DNS_PORT}:53/tcp") || !slices.Contains(service.Ports, "${DNS_PORT}:53/udp")) {
				t.Errorf("missing DNS port bindings: %v", service.Ports)
			}
		})
	}
}
