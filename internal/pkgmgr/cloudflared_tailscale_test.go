package pkgmgr

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ezpanel/internal/config"
)

func TestCloudflaredReleasesAndUnitEscaping(t *testing.T) {
	asset := cloudflaredAssetName()
	raw := `[{"tag_name":"2026.5.0","draft":false,"prerelease":false,"assets":[{"name":"` + asset + `","browser_download_url":"https://github.com/cloudflare/cloudflared/releases/download/2026.5.0/` + asset + `"}]}]`
	rows, err := cloudflaredReleases([]byte(raw))
	if err != nil || len(rows) != 1 || rows[0].Version != "2026.5.0" {
		t.Fatalf("cloudflaredReleases failed: %+v, %v", rows, err)
	}
	unit := cloudflaredUnitContent("/opt/cloudflared", "/opt/cloudflared.env", "/var/log/cf.log", "/opt")
	if !strings.Contains(unit, "$${TUNNEL_TOKEN:-}") || !strings.Contains(unit, "$${EXTRA_ARGS:-}") {
		t.Fatalf("systemd ExecStart must escape $ as $$: %s", unit)
	}
}

func TestCloudflaredConfigSaveAndClear(t *testing.T) {
	dir := t.TempDir()
	m := New()
	m.Configure(config.Config{InstallDir: dir})

	cfg, err := m.SaveCloudflaredConfig(context.Background(), "eyJtoken123", false, "--protocol http2", false)
	if err != nil || !cfg.HasToken || cfg.ExtraArgs != "--protocol http2" {
		t.Fatalf("initial save failed: %+v, %v", cfg, err)
	}
	// Blank token preserves existing token
	cfg, err = m.SaveCloudflaredConfig(context.Background(), "", false, "--protocol quic", false)
	if err != nil || !cfg.HasToken || cfg.ExtraArgs != "--protocol quic" {
		t.Fatalf("blank edit should preserve token: %+v, %v", cfg, err)
	}
	// Conflict rejected
	if _, err := m.SaveCloudflaredConfig(context.Background(), "newtok", true, "", false); err == nil {
		t.Fatal("expected error when clearToken and token both set")
	}
	// Clear token
	cfg, err = m.SaveCloudflaredConfig(context.Background(), "", true, "", false)
	if err != nil || cfg.HasToken {
		t.Fatalf("clear token failed: %+v, %v", cfg, err)
	}
}

func TestTailscaleReleasesAndTarballExtract(t *testing.T) {
	arch := "amd64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	raw := `{"Version":"1.82.5","Tarballs":{"` + arch + `":"tailscale_1.82.5_` + arch + `.tgz"}}`
	rows, err := tailscaleReleases([]byte(raw))
	if err != nil || len(rows) != 1 || rows[0].Version != "1.82.5" || !strings.HasSuffix(rows[0].URL, ".tgz") {
		t.Fatalf("tailscaleReleases failed: %+v, %v", rows, err)
	}

	tmpDir := t.TempDir()
	tgzPath := filepath.Join(tmpDir, "ts.tgz")
	f, err := os.Create(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"tailscale_1.82.5/tailscale", "tailscale_1.82.5/tailscaled"} {
		body := []byte("#!/bin/sh\necho ok\n")
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()

	binDir := filepath.Join(tmpDir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := extractTailscaleTarball(tgzPath, binDir); err != nil {
		t.Fatalf("extractTailscaleTarball failed: %v", err)
	}
	for _, bin := range []string{"tailscale", "tailscaled"} {
		if st, err := os.Stat(filepath.Join(binDir, bin)); err != nil || st.Mode().Perm()&0111 == 0 {
			t.Fatalf("expected executable %s: %v", bin, err)
		}
	}
}

func TestRuntimeTagVersionBunDotnet(t *testing.T) {
	if got := runtimeTagVersion("bun", "1.2.18-slim", Release{Version: "1.2.15", URL: "oven/bun:1.2.15-slim"}); got != "1.2.18" {
		t.Fatalf("bun tag parse got %q, want 1.2.18", got)
	}
	if got := runtimeTagVersion("dotnet", "10.0.16", Release{Version: "10.0.5", URL: "mcr.microsoft.com/dotnet/aspnet:10.0.5"}); got != "10.0.16" {
		t.Fatalf("dotnet tag parse got %q, want 10.0.16", got)
	}
	if got := runtimeTagVersion("dotnet", "10.0.16-alpine", Release{Version: "10.0.5", URL: "mcr.microsoft.com/dotnet/aspnet:10.0.5"}); got != "" {
		t.Fatalf("dotnet non-exact tag should be ignored, got %q", got)
	}
}
