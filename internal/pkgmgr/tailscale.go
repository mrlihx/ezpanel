package pkgmgr

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
)

const (
	tailscaleUnitName   = "ezpanel-tailscaled.service"
	tailscaleSocketPath = "/run/tailscale/tailscaled.sock"
	tailscaleFallbackV  = "1.82.5"
)

type tailscaleRecord struct {
	Version string          `json:"version"`
	Source  SourceSelection `json:"source"`
}

type TailscaleNetStatus struct {
	Installed    bool     `json:"installed"`
	Running      bool     `json:"running"`
	BackendState string   `json:"backendState"`
	HostName     string   `json:"hostName,omitempty"`
	TailnetName  string   `json:"tailnetName,omitempty"`
	TailscaleIPs []string `json:"tailscaleIps,omitempty"`
	AuthURL      string   `json:"authUrl,omitempty"`
	LogPath      string   `json:"logPath"`
}

type TailscaleUpInput struct {
	AuthKey           string `json:"authKey"`
	LoginServer       string `json:"loginServer"`
	Hostname          string `json:"hostname"`
	AcceptRoutes      bool   `json:"acceptRoutes"`
	AdvertiseRoutes   string `json:"advertiseRoutes"`
	AdvertiseExitNode bool   `json:"advertiseExitNode"`
}

func (m *Manager) TailscaleBinary() string {
	return filepath.Join(m.layout().AppDir("tailscale"), "bin", "tailscale")
}

func (m *Manager) TailscaledBinary() string {
	return filepath.Join(m.layout().AppDir("tailscale"), "bin", "tailscaled")
}

func (m *Manager) TailscaleStatePath() string {
	return filepath.Join(m.layout().AppDir("tailscale"), "state", "tailscaled.state")
}

func (m *Manager) TailscaleLogPath() string {
	return filepath.Join(m.layout().AppLogDir("tailscale"), "tailscaled.log")
}

func (m *Manager) tailscaleRecordPath() string {
	return filepath.Join(m.layout().AppDir("tailscale"), ".tailscale.json")
}

func (m *Manager) readTailscaleRecord() (tailscaleRecord, error) {
	var rec tailscaleRecord
	raw, err := os.ReadFile(m.tailscaleRecordPath())
	if err != nil {
		return rec, err
	}
	err = json.Unmarshal(raw, &rec)
	return rec, err
}

func (m *Manager) writeTailscaleRecord(rec tailscaleRecord) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(m.tailscaleRecordPath(), data, 0600)
}

func tailscaleArch() string {
	if runtime.GOARCH == "arm64" {
		return "arm64"
	}
	return "amd64"
}

func tailscaleReleases(body []byte) ([]Release, error) {
	var info struct {
		Version        string            `json:"Version"`
		Tarballs       map[string]string `json:"Tarballs"`
		TarballsSHA256 map[string]string `json:"TarballsSHA256"`
	}
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, err
	}
	arch := tailscaleArch()
	tarball := info.Tarballs[arch]
	ver := strings.TrimSpace(info.Version)
	if ver == "" || tarball == "" {
		return nil, localize.Error("tailscale.release_missing")
	}
	return []Release{
		{
			Version: ver,
			Source:  localize.Encode(localize.New("software.repository.tailscale")),
			Method:  "binary",
			URL:     "https://pkgs.tailscale.com/stable/" + strings.TrimPrefix(tarball, "/"),
			SHA256:  strings.ToLower(strings.TrimSpace(info.TarballsSHA256[arch])),
		},
	}, nil
}

func tailscaleUnitContent(tailscaledBin, statePath, logPath, workDir string) string {
	return fmt.Sprintf(`[Unit]
Description=EzPanel Tailscale node agent (tailscaled)
After=network-pre.target
Wants=network-pre.target

[Service]
Type=simple
WorkingDirectory=%s
RuntimeDirectory=tailscale
ExecStart=/bin/sh -ec 'exec %s --state=%s --socket=%s --port=41641 >> %s 2>&1'
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
`, workDir, tailscaledBin, statePath, tailscaleSocketPath, logPath)
}

func (m *Manager) tailscaleStatus(ctx context.Context) (State, error) {
	a, _ := app("tailscale")
	state := State{
		ID:             a.id,
		Name:           a.name,
		Category:       a.category,
		Description:    a.description,
		PkgManager:     "Tailscale 官方源",
		PkgManagerCode: "software.repository.tailscale",
		InstallDir:     m.layout().AppDir("tailscale"),
		Unit:           tailscaleUnitName,
	}
	bin := m.TailscaleBinary()
	if _, err := os.Stat(bin); err == nil {
		state.Installed = true
		var ver string
		if rec, err := m.readTailscaleRecord(); err == nil && rec.Version != "" {
			ver = rec.Version
		} else if out, err := m.Run(ctx, 5*time.Second, nil, bin, "version"); err == nil {
			ver = versionPattern.FindString(out.Stdout)
		}
		if ver != "" {
			state.Version = &ver
			state.InstalledVersions = []string{ver}
		}
		out, err := m.Run(ctx, 5*time.Second, nil, "systemctl", "is-active", tailscaleUnitName)
		running := err == nil && strings.TrimSpace(out.Stdout) == "active"
		state.Running = &running
	}
	state.Manageable = state.Installed
	state.Uninstallable = state.Installed
	state.Updateable = state.Installed
	state.Installable = !state.Installed
	info := m.VersionInfo("tailscale", m.InstalledSource("tailscale"))
	state.UpdateNotice = info.Notice
	for _, release := range info.List {
		if state.Version != nil && newer(release.Version, *state.Version) &&
			(state.UpdateVersion == "" || newer(release.Version, state.UpdateVersion)) {
			state.UpdateVersion = release.Version
		}
	}
	return state, nil
}

func extractTailscaleTarball(tgzPath, binDir string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	found := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		if base != "tailscale" && base != "tailscaled" {
			continue
		}
		dst := filepath.Join(binDir, "."+base+".next")
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, io.LimitReader(tr, 200<<20)); err != nil {
			_ = out.Close()
			_ = os.Remove(dst)
			return err
		}
		if err := out.Close(); err != nil {
			_ = os.Remove(dst)
			return err
		}
		if err := os.Rename(dst, filepath.Join(binDir, base)); err != nil {
			return err
		}
		found[base] = true
	}
	if !found["tailscale"] || !found["tailscaled"] {
		return localize.Error("tailscale.archive_incomplete")
	}
	return nil
}

func (m *Manager) installTailscale(ctx context.Context, version string, updating bool, log func(string), selected ...SourceSelection) (State, error) {
	if log == nil {
		log = func(string) {}
	}
	err := m.ApplicationChange("tailscale", func() error {
		choice := m.InstalledSource("tailscale")
		if len(selected) > 0 && selected[0].Source != "" {
			choice = selected[0]
		}
		if choice.Source == "" {
			choice.Source = "official"
		}
		releases, relErr := m.Releases(ctx, "tailscale", false, choice)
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
			ver := strings.TrimSpace(version)
			if ver == "" {
				ver = tailscaleFallbackV
			}
			target = Release{
				Version: ver,
				URL:     fmt.Sprintf("https://pkgs.tailscale.com/stable/tailscale_%s_%s.tgz", ver, tailscaleArch()),
			}
		}

		localize.Emit(ctx, log, localize.New("tailscale.log.download", target.Version))
		root := m.layout().AppDir("tailscale")
		binDir := filepath.Join(root, "bin")
		stateDir := filepath.Dir(m.TailscaleStatePath())
		logDir := m.layout().AppLogDir("tailscale")
		for _, dir := range []string{binDir, stateDir, logDir} {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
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

		tmpTar := filepath.Join(stage, "tailscale.tgz")
		if err := m.downloadFileHTTP(ctx, target.URL, tmpTar, 200<<20); err != nil {
			return localize.Wrap("tailscale.download_failed", 0, err)
		}
		expectedSHA := strings.TrimSpace(target.SHA256)
		if expectedSHA == "" {
			if rawSum, sumErr := m.sourceRequest(ctx, target.URL+".sha256", 4<<10, 30*time.Second); sumErr == nil {
				for _, field := range strings.Fields(string(rawSum)) {
					cand := strings.ToLower(strings.TrimSpace(field))
					if sha256HexPattern.MatchString(cand) {
						expectedSHA = cand
						break
					}
				}
			}
		}
		if err := verifyFileSHA256(tmpTar, expectedSHA); err != nil {
			return localize.Wrap("tailscale.download_failed", 0, err)
		}
		localize.Emit(ctx, log, localize.New("tailscale.log.extract"))
		if err := extractTailscaleTarball(tmpTar, stage); err != nil {
			return err
		}
		for _, name := range []string{"tailscale", "tailscaled"} {
			arg := "version"
			if name == "tailscaled" {
				arg = "--version"
			}
			if _, err := m.verifyTunnelBinary(ctx, filepath.Join(stage, name), arg, target.Version); err != nil {
				return err
			}
		}
		unit := tailscaleUnitContent(m.TailscaledBinary(), m.TailscaleStatePath(), m.TailscaleLogPath(), root)
		if err := m.installTunnel(ctx, stage, tailscaleUnitName, unit,
			[]string{m.TailscaleBinary(), m.TailscaledBinary()}, !updating, true, log, func() error {
				return m.writeTailscaleRecord(tailscaleRecord{Version: target.Version, Source: choice})
			}); err != nil {
			keepStage = errors.Is(err, errTunnelRollbackIncomplete)
			return err
		}
		localize.Emit(ctx, log, localize.New("tailscale.log.installed", target.Version))
		return nil
	})
	if err != nil {
		return State{}, err
	}
	return m.tailscaleStatus(ctx)
}

func (m *Manager) removeTailscale(ctx context.Context) (State, error) {
	err := m.ApplicationChange("tailscale", func() error {
		root := m.layout().AppDir("tailscale")
		unit := tailscaleUnitContent(m.TailscaledBinary(), m.TailscaleStatePath(), m.TailscaleLogPath(), root)
		return m.removeTunnel(ctx, tailscaleUnitName, unit, root, m.TailscaleBinary(), m.TailscaledBinary())
	})
	if err != nil {
		return State{}, err
	}
	return m.tailscaleStatus(ctx)
}

func (m *Manager) tailscaleService(ctx context.Context, action string) (State, error) {
	if !contains([]string{"start", "stop", "restart"}, action) {
		return State{}, ErrUnsupported
	}
	if action == "start" || action == "restart" {
		_, _ = m.Run(ctx, 15*time.Second, nil, "systemctl", "enable", tailscaleUnitName)
	}
	if out, err := m.Run(ctx, 20*time.Second, nil, "systemctl", action, tailscaleUnitName); err != nil {
		msg := strings.TrimSpace(out.Stderr)
		if msg == "" {
			msg = err.Error()
		}
		return State{}, localize.Error("tailscale.service_action_failed", msg)
	}
	return m.tailscaleStatus(ctx)
}

func (m *Manager) TailscaleNetStatus(ctx context.Context) (TailscaleNetStatus, error) {
	st, err := m.tailscaleStatus(ctx)
	if err != nil {
		return TailscaleNetStatus{}, err
	}
	running := st.Running != nil && *st.Running
	res := TailscaleNetStatus{
		Installed: st.Installed,
		Running:   running,
		LogPath:   m.TailscaleLogPath(),
	}
	if !st.Installed || !running {
		return res, nil
	}
	out, err := m.Run(ctx, 8*time.Second, nil, m.TailscaleBinary(), "--socket="+tailscaleSocketPath, "status", "--json")
	if err != nil && strings.TrimSpace(out.Stdout) == "" {
		return res, nil
	}
	var parsed struct {
		BackendState string `json:"BackendState"`
		AuthURL      string `json:"AuthURL"`
		Self         struct {
			HostName     string   `json:"HostName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Self"`
		CurrentTailnet *struct {
			Name string `json:"Name"`
		} `json:"CurrentTailnet"`
	}
	if json.Unmarshal([]byte(out.Stdout), &parsed) == nil {
		res.BackendState = parsed.BackendState
		res.AuthURL = parsed.AuthURL
		res.HostName = parsed.Self.HostName
		res.TailscaleIPs = parsed.Self.TailscaleIPs
		if parsed.CurrentTailnet != nil {
			res.TailnetName = parsed.CurrentTailnet.Name
		}
	}
	return res, nil
}

func (m *Manager) TailscaleUp(ctx context.Context, in TailscaleUpInput) (TailscaleNetStatus, error) {
	for _, v := range []string{in.AuthKey, in.LoginServer, in.Hostname, in.AdvertiseRoutes} {
		if strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return TailscaleNetStatus{}, localize.Error("tailscale.args_invalid")
		}
	}
	args := []string{"--socket=" + tailscaleSocketPath, "up", "--reset", "--timeout=15s"}
	if key := strings.TrimSpace(in.AuthKey); key != "" {
		args = append(args, "--auth-key="+key)
	}
	if server := strings.TrimSpace(in.LoginServer); server != "" {
		if !strings.HasPrefix(server, "https://") && !strings.HasPrefix(server, "http://") {
			return TailscaleNetStatus{}, localize.Error("tailscale.server_url_invalid")
		}
		args = append(args, "--login-server="+server)
	}
	if host := strings.TrimSpace(in.Hostname); host != "" {
		args = append(args, "--hostname="+host)
	}
	if in.AcceptRoutes {
		args = append(args, "--accept-routes=true")
	} else {
		args = append(args, "--accept-routes=false")
	}
	if routes := strings.TrimSpace(in.AdvertiseRoutes); routes != "" {
		args = append(args, "--advertise-routes="+routes)
	}
	if in.AdvertiseExitNode {
		args = append(args, "--advertise-exit-node=true")
	}
	out, err := m.Run(ctx, 20*time.Second, nil, m.TailscaleBinary(), args...)
	status, _ := m.TailscaleNetStatus(ctx)
	if err != nil {
		combined := strings.TrimSpace(out.Stderr + "\n" + out.Stdout)
		// 未提供 AuthKey 时 tailscale up 会打印登录链接并超时返回，此时仍返回状态给前端展示 AuthURL。
		if status.AuthURL != "" {
			return status, nil
		}
		if combined == "" {
			combined = err.Error()
		}
		return status, localize.Error("tailscale.connect_failed", combined)
	}
	return status, nil
}

func (m *Manager) TailscaleDown(ctx context.Context) (TailscaleNetStatus, error) {
	if out, err := m.Run(ctx, 15*time.Second, nil, m.TailscaleBinary(), "--socket="+tailscaleSocketPath, "down"); err != nil {
		return TailscaleNetStatus{}, localize.Error("tailscale.disconnect_failed", strings.TrimSpace(out.Stderr))
	}
	return m.TailscaleNetStatus(ctx)
}

func (m *Manager) TailscaleLogout(ctx context.Context) (TailscaleNetStatus, error) {
	if out, err := m.Run(ctx, 15*time.Second, nil, m.TailscaleBinary(), "--socket="+tailscaleSocketPath, "logout"); err != nil {
		return TailscaleNetStatus{}, localize.Error("tailscale.logout_failed", strings.TrimSpace(out.Stderr))
	}
	return m.TailscaleNetStatus(ctx)
}
