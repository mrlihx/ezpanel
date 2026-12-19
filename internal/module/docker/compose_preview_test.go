package docker

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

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

func TestParseImageReference(t *testing.T) {
	cases := []struct {
		in, reg, repo, ref string
	}{
		{"nginx", "registry-1.docker.io", "library/nginx", "latest"},
		{"coturn/coturn:4.17.2-r0-debian", "registry-1.docker.io", "coturn/coturn", "4.17.2-r0-debian"},
		{"docker.io/library/redis:7", "registry-1.docker.io", "library/redis", "7"},
		{"ghcr.io/owner/app:v1.2", "ghcr.io", "owner/app", "v1.2"},
		{"localhost:5000/my/app@sha256:abc", "localhost:5000", "my/app", "sha256:abc"},
		{"nginx:1.25@sha256:def456", "registry-1.docker.io", "library/nginx", "sha256:def456"},
	}
	for _, tc := range cases {
		reg, repo, ref := parseImageReference(tc.in)
		if reg != tc.reg || repo != tc.repo || ref != tc.ref {
			t.Errorf("parseImageReference(%q) = (%q,%q,%q), want (%q,%q,%q)", tc.in, reg, repo, ref, tc.reg, tc.repo, tc.ref)
		}
	}
}

func TestPreviewImageIDViaRegistryMirrorAndBearerAuth(t *testing.T) {
	var mirrorURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"tok-123"}`))
		case "/v2/coturn/coturn/manifests/4.17.2-r0-debian":
			if r.Header.Get("Authorization") != "Bearer tok-123" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="`+mirrorURL+`/token",service="registry.docker.io",scope="repository:coturn/coturn:pull"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
			_, _ = w.Write([]byte(`{"manifests":[{"digest":"sha256:amd64idx","platform":{"os":"linux","architecture":"amd64"}},{"digest":"sha256:arm64idx","platform":{"os":"linux","architecture":"arm64","variant":"v8"}}]}`))
		case "/v2/coturn/coturn/manifests/sha256:arm64idx":
			if r.Header.Get("Authorization") != "Bearer tok-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			_, _ = w.Write([]byte(`{"config":{"digest":"sha256:e24c689704fb"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	mirrorURL = srv.URL

	got := previewImageIDViaRegistry(t.Context(), "coturn/coturn:4.17.2-r0-debian", "linux/arm64", []string{srv.URL}, "")
	if got != "sha256:e24c689704fb" {
		t.Fatalf("got %q, want sha256:e24c689704fb", got)
	}
}
