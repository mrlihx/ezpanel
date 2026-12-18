package docker

import "testing"

func TestCompareComposeService(t *testing.T) {
	actual := []previewContainer{{ImageID: "sha256:old", State: "running", Labels: map[string]string{"com.docker.compose.config-hash": "old"}}}
	for _, tc := range []struct{ target, hash, action string }{
		{"sha256:old", "old", "keep"},
		{"sha256:new", "old", "recreate"},
		{"sha256:old", "edited", "recreate"},
		{"", "old", "unknown"},
		{"sha256:old", "", "unknown"},
	} {
		row := compareComposeService("web", "example:latest", tc.target, tc.hash, actual)
		if row.Action != tc.action {
			t.Errorf("target %q, hash %q: got %q, want %q", tc.target, tc.hash, row.Action, tc.action)
		}
	}
}
