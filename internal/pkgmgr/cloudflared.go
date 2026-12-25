package pkgmgr

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/localize"
)

func parseAssetSHA256(digest, body, assetName string) string {
	if raw, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(digest)), "sha256:"); ok && sha256HexPattern.MatchString(raw) {
		return raw
	}
	for _, line := range strings.Split(body, "\n") {
		if !strings.Contains(line, assetName) {
			continue
		}
		for _, field := range strings.Fields(line) {
			cand := strings.ToLower(strings.Trim(field, "`*:,"))
			if sha256HexPattern.MatchString(cand) {
				return cand
			}
		}
	}
	return ""
}

func verifyFileSHA256(path, expected string) error {
	expected = strings.ToLower(strings.TrimSpace(expected))
	if !sha256HexPattern.MatchString(expected) {
		return localize.Error("error.checksum_verification_failed")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
		return localize.Error("error.checksum_verification_failed")
	}
	return nil
}

const cloudflaredUnitName = "ezpanel-cloudflared.service"

type cloudflaredRecord struct {
	Version string          `json:"version"`
	Source  SourceSelection `json:"source"`
}

type CloudflaredConfig struct {
	HasToken  bool   `json:"hasToken"`
	ExtraArgs string `json:"extraArgs"`
	LogPath   string `json:"logPath"`
	EnvPath   string `json:"envPath"`
}

func (m *Manager) CloudflaredBinary() string {
	return filepath.Join(m.layout().AppDir("cloudflared"), "bin", "cloudflared")
}

func (m *Manager) CloudflaredEnvPath() string {
	return filepath.Join(m.layout().AppDir("cloudflared"), "cloudflared.env")
}

func (m *Manager) CloudflaredLogPath() string {
	return filepath.Join(m.layout().AppLogDir("cloudflared"), "cloudflared.log")
}

func (m *Manager) cloudflaredRecordPath() string {
	return filepath.Join(m.layout().AppDir("cloudflared"), ".cloudflared.json")
}

func (m *Manager) readCloudflaredRecord() (cloudflaredRecord, error) {
	var rec cloudflaredRecord
	raw, err := os.ReadFile(m.cloudflaredRecordPath())
	if err != nil {
		return rec, err
	}
	err = json.Unmarshal(raw, &rec)
	return rec, err
}

func (m *Manager) writeCloudflaredRecord(rec cloudflaredRecord) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(m.cloudflaredRecordPath(), data, 0600)
}

func cloudflaredAssetName() string {
	arch := "amd64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	return "cloudflared-linux-" + arch
}

func cloudflaredReleases(body []byte) ([]Release, error) {
	var items []struct {
		TagName    string `json:"tag_name"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name               string `json:"name"`
			Digest             string `json:"digest"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, err
	}
	wantAsset := cloudflaredAssetName()
	rows := make([]Release, 0, len(items))
	for _, item := range items {
		if item.Draft || item.Prerelease {
			continue
		}
		ver := strings.TrimPrefix(strings.TrimSpace(item.TagName), "v")
		if ver == "" {
			continue
		}
		for _, asset := range item.Assets {
			if asset.Name == wantAsset && asset.BrowserDownloadURL != "" {
				rows = append(rows, Release{
					Version: ver,
					Source:  localize.Encode(localize.New("software.repository.cloudflared")),
					Method:  "binary",
					URL:     asset.BrowserDownloadURL,
					SHA256:  parseAssetSHA256(asset.Digest, item.Body, wantAsset),
				})
				break
			}
		}
	}
	if len(rows) == 0 {
		return nil, localize.Error("cloudflared.release_missing")
	}
	return rows, nil
}

func cloudflaredUnitContent(binary, envFile, logPath, workDir string) string {
	return fmt.Sprintf(`[Unit]
Description=EzPanel Cloudflare Tunnel (cloudflared)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=%s
EnvironmentFile=-%s
ExecStart=/bin/sh -ec 'if [ -z "$${TUNNEL_TOKEN:-}" ]; then echo "TUNNEL_TOKEN 未配置" >&2; exit 1; fi; exec %s tunnel --no-autoupdate --logfile %s run $${EXTRA_ARGS:-}'
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
`, workDir, envFile, binary, logPath)
}

func (m *Manager) cloudflaredStatus(ctx context.Context) (State, error) {
	a, _ := app("cloudflared")
	state := State{
		ID:             a.id,
		Name:           a.name,
		Category:       a.category,
		Description:    a.description,
		PkgManager:     "Cloudflare 官方源",
		PkgManagerCode: "software.repository.cloudflared",
		InstallDir:     m.layout().AppDir("cloudflared"),
		Unit:           cloudflaredUnitName,
	}
	bin := m.CloudflaredBinary()
	if _, err := os.Stat(bin); err == nil {
		state.Installed = true
		var ver string
		if rec, err := m.readCloudflaredRecord(); err == nil && rec.Version != "" {
			ver = rec.Version
		} else if out, err := m.Run(ctx, 5*time.Second, nil, bin, "--version"); err == nil {
			ver = versionPattern.FindString(out.Stdout + " " + out.Stderr)
		}
		if ver != "" {
			state.Version = &ver
			state.InstalledVersions = []string{ver}
		}
		out, err := m.Run(ctx, 5*time.Second, nil, "systemctl", "is-active", cloudflaredUnitName)
		running := err == nil && strings.TrimSpace(out.Stdout) == "active"
		state.Running = &running
	}
	state.Manageable = state.Installed
	state.Uninstallable = state.Installed
	state.Updateable = state.Installed
	state.Installable = !state.Installed
	info := m.VersionInfo("cloudflared", m.InstalledSource("cloudflared"))
	state.UpdateNotice = info.Notice
	for _, release := range info.List {
		if state.Version != nil && newer(release.Version, *state.Version) &&
			(state.UpdateVersion == "" || newer(release.Version, state.UpdateVersion)) {
			state.UpdateVersion = release.Version
		}
	}
	return state, nil
}

func (m *Manager) installCloudflared(ctx context.Context, version string, log func(string), selected ...SourceSelection) (State, error) {
	if log == nil {
		log = func(string) {}
	}
	err := m.ApplicationChange("cloudflared", func() error {
		choice := m.InstalledSource("cloudflared")
		if len(selected) > 0 && selected[0].Source != "" {
			choice = selected[0]
		}
		if choice.Source == "" {
			choice.Source = "official"
		}
		releases, relErr := m.Releases(ctx, "cloudflared", false, choice)
		var target Release
		if relErr == nil && len(releases) > 0 {
			target = releases[0]
			if strings.TrimSpace(version) != "" {
				for _, r := range releases {
					if r.Version == strings.TrimSpace(version) {
						target = r
						break
					}
				}
			}
		} else {
			// GitHub API 限流时兜底使用 latest 直链。
			target = Release{
				Version: "latest",
				URL:     "https://github.com/cloudflare/cloudflared/releases/latest/download/" + cloudflaredAssetName(),
			}
		}

		dlURL := applyGitHubProxy(target.URL, choice.GitHubProxy)
		localize.Emit(ctx, log, localize.New("cloudflared.log.download", target.Version))
		root := m.layout().AppDir("cloudflared")
		binDir := filepath.Join(root, "bin")
		logDir := m.layout().AppLogDir("cloudflared")
		if err := os.MkdirAll(binDir, 0755); err != nil {
			return err
		}
		if err := os.MkdirAll(logDir, 0755); err != nil {
			return err
		}

		stage, err := os.MkdirTemp(binDir, ".install-")
		if err != nil {
			return err
		}
		keepStage := false
		defer func() {
			if !keepStage {
				_ = os.RemoveAll(stage)
			}
		}()

		tmpPath := filepath.Join(stage, "cloudflared")
		if err := m.downloadFileHTTP(ctx, dlURL, tmpPath, 150<<20); err != nil {
			return localize.Wrap("cloudflared.download_failed", 0, err)
		}
		if err := verifyFileSHA256(tmpPath, target.SHA256); err != nil {
			return localize.Wrap("cloudflared.download_failed", 0, err)
		}
		if err := os.Chmod(tmpPath, 0755); err != nil {
			return err
		}
		target.Version, err = m.verifyTunnelBinary(ctx, tmpPath, "--version", target.Version)
		if err != nil {
			return err
		}
		if _, err := os.Stat(m.CloudflaredEnvPath()); errors.Is(err, os.ErrNotExist) {
			if err := writeFileAtomic(m.CloudflaredEnvPath(), []byte("# Cloudflare Tunnel 配置文件\nTUNNEL_TOKEN=\nEXTRA_ARGS=\n"), 0600); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		binPath := m.CloudflaredBinary()
		unit := cloudflaredUnitContent(binPath, m.CloudflaredEnvPath(), m.CloudflaredLogPath(), root)
		if err := m.installTunnel(ctx, stage, cloudflaredUnitName, unit, []string{binPath}, false, false, log, func() error {
			return m.writeCloudflaredRecord(cloudflaredRecord{Version: target.Version, Source: choice})
		}); err != nil {
			keepStage = errors.Is(err, errTunnelRollbackIncomplete)
			return err
		}
		localize.Emit(ctx, log, localize.New("cloudflared.log.installed", target.Version))
		return nil
	})
	if err != nil {
		return State{}, err
	}
	return m.cloudflaredStatus(ctx)
}

func (m *Manager) removeCloudflared(ctx context.Context) (State, error) {
	err := m.ApplicationChange("cloudflared", func() error {
		root := m.layout().AppDir("cloudflared")
		bin := m.CloudflaredBinary()
		unit := cloudflaredUnitContent(bin, m.CloudflaredEnvPath(), m.CloudflaredLogPath(), root)
		return m.removeTunnel(ctx, cloudflaredUnitName, unit, root, bin)
	})
	if err != nil {
		return State{}, err
	}
	return m.cloudflaredStatus(ctx)
}

func (m *Manager) cloudflaredService(ctx context.Context, action string) (State, error) {
	if !contains([]string{"start", "stop", "restart"}, action) {
		return State{}, ErrUnsupported
	}
	if action != "stop" {
		if cfg, err := m.CloudflaredConfig(); err == nil && !cfg.HasToken {
			return State{}, localize.Error("cloudflared.token_required")
		}
	}
	if action == "start" || action == "restart" {
		_, _ = m.Run(ctx, 15*time.Second, nil, "systemctl", "enable", cloudflaredUnitName)
	}
	if out, err := m.Run(ctx, 20*time.Second, nil, "systemctl", action, cloudflaredUnitName); err != nil {
		msg := strings.TrimSpace(out.Stderr)
		if msg == "" {
			msg = err.Error()
		}
		return State{}, localize.Error("cloudflared.service_action_failed", msg)
	}
	return m.cloudflaredStatus(ctx)
}

func (m *Manager) CloudflaredConfig() (CloudflaredConfig, error) {
	cfg := CloudflaredConfig{
		LogPath: m.CloudflaredLogPath(),
		EnvPath: m.CloudflaredEnvPath(),
	}
	raw, err := os.ReadFile(m.CloudflaredEnvPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "TUNNEL_TOKEN":
			cfg.HasToken = v != ""
		case "EXTRA_ARGS":
			cfg.ExtraArgs = v
		}
	}
	return cfg, nil
}

func (m *Manager) SaveCloudflaredConfig(ctx context.Context, token string, clearToken bool, extraArgs string, restart bool) (CloudflaredConfig, error) {
	token = strings.TrimSpace(token)
	extraArgs = strings.TrimSpace(extraArgs)
	if clearToken && token != "" {
		return CloudflaredConfig{}, localize.Error("cloudflared.clear_token_conflict")
	}
	if strings.IndexFunc(token, unicode.IsControl) >= 0 || strings.ContainsAny(token, " \t'\"`$;|&<>") {
		return CloudflaredConfig{}, localize.Error("cloudflared.token_invalid")
	}
	if strings.IndexFunc(extraArgs, unicode.IsControl) >= 0 || strings.ContainsAny(extraArgs, "`$;|&<>") {
		return CloudflaredConfig{}, localize.Error("cloudflared.args_invalid")
	}

	existingToken := ""
	if raw, err := os.ReadFile(m.CloudflaredEnvPath()); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.TrimSpace(k) == "TUNNEL_TOKEN" {
				existingToken = strings.Trim(strings.TrimSpace(v), `"'`)
			}
		}
	}
	finalToken := existingToken
	if clearToken {
		finalToken = ""
	} else if token != "" {
		finalToken = token
	}

	content := fmt.Sprintf("# Cloudflare Tunnel 配置文件\nTUNNEL_TOKEN=%s\nEXTRA_ARGS=%s\n", finalToken, extraArgs)
	if err := os.MkdirAll(filepath.Dir(m.CloudflaredEnvPath()), 0755); err != nil {
		return CloudflaredConfig{}, err
	}
	if err := writeFileAtomic(m.CloudflaredEnvPath(), []byte(content), 0600); err != nil {
		return CloudflaredConfig{}, err
	}
	if restart && finalToken != "" {
		_, _ = m.Run(ctx, 15*time.Second, nil, "systemctl", "enable", cloudflaredUnitName)
		if out, err := m.Run(ctx, 20*time.Second, nil, "systemctl", "restart", cloudflaredUnitName); err != nil {
			return CloudflaredConfig{}, localize.Error("cloudflared.restart_failed", strings.TrimSpace(out.Stderr))
		}
	}
	return m.CloudflaredConfig()
}

func (m *Manager) downloadFileHTTP(ctx context.Context, rawURL, dstPath string, maxBytes int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	if !strings.EqualFold(req.URL.Scheme, "https") {
		return localize.Error("error.only_supports_https_addresses")
	}
	req.Header.Set("User-Agent", "EzPanel/1.0")
	client := &http.Client{
		Timeout: 5 * time.Minute,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return localize.Error("error.redirecting_more_than_five_times")
			}
			if !strings.EqualFold(r.URL.Scheme, "https") {
				return localize.Error("error.only_supports_https_addresses")
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return localize.Error("error.download_failed_with_status", fmt.Sprintf("%d", resp.StatusCode))
	}
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	written, err := io.Copy(f, io.LimitReader(resp.Body, maxBytes+1))
	closeErr := f.Close()
	if err != nil {
		_ = os.Remove(dstPath)
		return err
	}
	if written > maxBytes {
		_ = os.Remove(dstPath)
		return localize.Error("error.download_file_exceeds_limit")
	}
	if closeErr != nil {
		_ = os.Remove(dstPath)
		return closeErr
	}
	return nil
}

func applyGitHubProxy(rawURL, proxy string) string {
	proxy = strings.TrimRight(strings.TrimSpace(proxy), "/")
	if proxy == "" || !strings.HasPrefix(rawURL, "https://github.com/") {
		return rawURL
	}
	return proxy + "/" + rawURL
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}
