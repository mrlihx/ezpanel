package pkgmgr

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
)

const syncthingUnit = "ezpanel-syncthing.service"

type syncthingStateRecord struct {
	Release Release         `json:"release"`
	Source  SourceSelection `json:"source"`
}

func (m *Manager) SyncthingBinary() string {
	return filepath.Join(m.layout().AppDir("syncthing"), "bin", "syncthing")
}

func (m *Manager) SyncthingHome() string {
	return filepath.Join(m.layout().AppDir("syncthing"), "config")
}

func (m *Manager) SyncthingConfigPath() string {
	return filepath.Join(m.SyncthingHome(), "config.xml")
}

func (m *Manager) SyncthingLogPath() string {
	return filepath.Join(m.layout().AppLogDir("syncthing"), "syncthing.log")
}

func (m *Manager) syncthingRecordPath() string {
	return filepath.Join(m.layout().AppDir("syncthing"), ".syncthing.json")
}

func (m *Manager) readSyncthingRecord() (syncthingStateRecord, error) {
	var rec syncthingStateRecord
	b, err := os.ReadFile(m.syncthingRecordPath())
	if err != nil {
		return rec, err
	}
	if err = json.Unmarshal(b, &rec); err != nil {
		return rec, err
	}
	return rec, nil
}

func syncthingReleases(data []byte, sourceKey, sourceLabel, base string) ([]Release, error) {
	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		return nil, localize.Error("error.syncthing_architecture_not_supported")
	}
	rows := []Release{}
	seen := map[string]bool{}
	if sourceKey == "official" {
		var releases []struct {
			Tag        string `json:"tag_name"`
			Draft      bool   `json:"draft"`
			Prerelease bool   `json:"prerelease"`
			Assets     []struct {
				Name   string `json:"name"`
				URL    string `json:"browser_download_url"`
				Digest string `json:"digest"`
			} `json:"assets"`
		}
		if err := json.Unmarshal(data, &releases); err != nil {
			return nil, err
		}
		versionPattern := regexp.MustCompile(`^\d+\.\d+\.\d+$`)
		for _, item := range releases {
			version := strings.TrimPrefix(item.Tag, "v")
			if item.Draft || item.Prerelease || !versionPattern.MatchString(version) || seen[version] {
				continue
			}
			expectedName := "syncthing-linux-" + arch + "-v" + version + ".tar.gz"
			for _, asset := range item.Assets {
				if asset.Name == expectedName && strings.HasPrefix(asset.URL, "https://github.com/syncthing/syncthing/releases/download/") {
					seen[version] = true
					rows = append(rows, Release{
						Version:  version,
						Source:   localize.Encode(localize.New("release.source.syncthing_official_repository")),
						Method:   "binary",
						URL:      asset.URL,
						SHA256:   strings.TrimPrefix(asset.Digest, "sha256:"),
						Platform: "linux/" + arch,
					})
					break
				}
			}
		}
	} else {
		baseURL := strings.TrimRight(base, "/") + "/"
		pattern := regexp.MustCompile(`syncthing-linux-` + regexp.QuoteMeta(arch) + `-v([0-9]+\.[0-9]+\.[0-9]+)\.tar\.gz`)
		for _, match := range pattern.FindAllStringSubmatch(string(data), -1) {
			version := match[1]
			if seen[version] {
				continue
			}
			seen[version] = true
			rows = append(rows, Release{
				Version:  version,
				Source:   sourceLabel,
				Method:   "binary",
				URL:      baseURL + "syncthing-linux-" + arch + "-v" + version + ".tar.gz",
				Platform: "linux/" + arch,
			})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return newer(rows[i].Version, rows[j].Version) })
	if len(rows) == 0 {
		return nil, localize.Error("error.this_download_source_has_no_stable_release")
	}
	return rows, nil
}

func (m *Manager) syncthingStatus(ctx context.Context) (State, error) {
	a, _ := app("syncthing")
	state := State{
		ID:             a.id,
		Name:           a.name,
		Category:       a.category,
		Description:    a.description,
		PkgManager:     "Syncthing 官方源",
		PkgManagerCode: "software.repository.syncthing",
		InstallDir:     m.layout().AppDir("syncthing"),
		Unit:           syncthingUnit,
	}
	rec, err := m.readSyncthingRecord()
	if err != nil && !os.IsNotExist(err) {
		return state, err
	}
	if err == nil {
		if _, statErr := os.Stat(m.SyncthingBinary()); statErr == nil {
			state.Installed = true
			if rec.Release.Version != "" {
				v := rec.Release.Version
				state.Version = &v
				state.InstalledVersions = []string{v}
			}
			if rec.Source.Source == "custom" {
				state.PkgManager = "自定义下载源"
				state.PkgManagerCode = "software.source.custom_directory"
			}
			result, _ := m.Run(ctx, 10*time.Second, nil, systemctlPath, "is-active", syncthingUnit)
			running := strings.TrimSpace(result.Stdout) == "active"
			state.Running = &running
		}
	}
	state.Manageable = state.Installed
	state.Uninstallable = state.Installed
	state.Updateable = state.Installed
	if _, err = m.Detect(); err != nil {
		state.Reason = localize.StoreError(err)
		state.Manageable = false
		return state, err
	}
	state.Installable = !state.Installed
	info := m.VersionInfo("syncthing", m.InstalledSource("syncthing"))
	state.UpdateNotice = info.Notice
	for _, release := range info.List {
		if state.Version != nil && newer(release.Version, *state.Version) &&
			(state.UpdateVersion == "" || newer(release.Version, state.UpdateVersion)) {
			state.UpdateVersion = release.Version
		}
	}
	return state, nil
}

func syncthingUnitContent(binary, home, logfile, directory string) string {
	quote := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(s) + `"`
	}
	return "[Unit]\nDescription=EzPanel Syncthing\nWants=network-online.target\nAfter=network-online.target\n\n[Service]\nType=simple\nEnvironment=" + quote("HOME="+home) + "\nEnvironment=" + quote("STHOMEDIR="+home) + "\nWorkingDirectory=" + strings.ReplaceAll(directory, "%", "%%") + "\nExecStart=" + quote(binary) + " serve --no-browser --no-restart --home=" + quote(home) + " --logfile=" + quote(logfile) + "\nRestart=on-failure\nRestartSec=5\nTimeoutStopSec=30\nSuccessExitStatus=3 4\nRestartForceExitStatus=3 4\nLimitNOFILE=65535\n\n[Install]\nWantedBy=multi-user.target\n"
}

func pickLoopbackAddr(preferred string) string {
	ln, err := net.Listen("tcp", preferred)
	if err == nil {
		addr := ln.Addr().String()
		_ = ln.Close()
		return addr
	}
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		addr := ln.Addr().String()
		_ = ln.Close()
		return addr
	}
	return preferred
}

func randomSyncthingAPIKey() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err == nil {
		return hex.EncodeToString(buf)
	}
	return strings.ReplaceAll(rand.Text(), "=", "")
}

func (m *Manager) installSyncthing(ctx context.Context, version string, updating bool, log func(string), selected ...SourceSelection) (state State, err error) {
	if log == nil {
		log = func(string) {}
	}
	err = m.ApplicationChange("syncthing", func() (err error) {
		if _, err = m.Detect(); err != nil {
			return err
		}
		cur, err := m.syncthingStatus(ctx)
		if err != nil {
			return err
		}
		choice := m.InstalledSource("syncthing")
		if len(selected) > 0 && selected[0].Source != "" {
			choice = selected[0]
		}
		if updating {
			if !cur.Installed || cur.Version == nil {
				return localize.Error("error.syncthing_not_installed")
			}
			if version != "" && newer(*cur.Version, version) {
				return localize.Error("error.cannot_downgrade_installed_syncthing")
			}
			if version != "" && !newer(version, *cur.Version) {
				return localize.Error("error.syncthing_already_latest_version")
			}
		} else if cur.Installed {
			return localize.Error("error.syncthing_already_installed")
		}
		releases, releaseErr := m.Releases(ctx, "syncthing", false, choice)
		if releaseErr != nil && version == "" {
			return releaseErr
		}
		if version == "" && len(releases) > 0 {
			version = releases[0].Version
		}
		var release Release
		for _, r := range releases {
			if r.Version == version {
				release = r
				break
			}
		}
		if release.URL == "" {
			if releaseErr != nil {
				return releaseErr
			}
			return localize.Error("error.the_selected_version_is_not_in_the")
		}
		localize.Emit(ctx, log, localize.New("task.downloading_syncthing_package", version))
		data, err := m.sourceRequestWithProxy(ctx, release.URL, 256<<20, choice.GitHubProxy, 10*time.Minute)
		if err != nil {
			return err
		}
		release.SHA256 = m.releaseChecksumWithProxy(ctx, release, choice.GitHubProxy)
		if release.SHA256 == "" {
			return localize.Error("error.syncthing_archive_checksum_missing")
		}
		checksum := sha256.Sum256(data)
		if !strings.EqualFold(hex.EncodeToString(checksum[:]), release.SHA256) {
			return localize.Error("error.syncthing_archive_sha256_failed")
		}
		root := m.layout().AppDir("syncthing")
		home := m.SyncthingHome()
		logDir := m.layout().AppLogDir("syncthing")
		if err = os.MkdirAll(filepath.Join(root, "bin"), 0755); err != nil {
			return err
		}
		if err = os.MkdirAll(home, 0700); err != nil {
			return err
		}
		if err = os.MkdirAll(logDir, 0750); err != nil {
			return err
		}
		work, err := os.MkdirTemp(root, ".install-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(work)
		archive := filepath.Join(work, "syncthing.tar.gz")
		if err = os.WriteFile(archive, data, 0600); err != nil {
			return err
		}
		data = nil
		src := filepath.Join(work, "source")
		if err = extractSource(archive, src); err != nil {
			return err
		}
		candidate := filepath.Join(src, "syncthing")
		if err = os.Chmod(candidate, 0755); err != nil {
			return err
		}
		stEnv := append(executor.DefaultEnv(), "HOME="+home, "STHOMEDIR="+home)
		if res, runErr := m.Run(ctx, 15*time.Second, stEnv, candidate, "--version"); runErr != nil {
			return localize.Error("error.syncthing_binary_verification_failed", strings.TrimSpace(res.Stderr+" "+res.Stdout))
		}
		configPath := m.SyncthingConfigPath()
		if _, statErr := os.Stat(configPath); os.IsNotExist(statErr) {
			if res, genErr := m.Run(ctx, 30*time.Second, stEnv, candidate, "generate", "--home", home); genErr != nil {
				return localize.Error("error.syncthing_init_config_failed", strings.TrimSpace(res.Stderr+" "+res.Stdout))
			}
			hostname, _ := os.Hostname()
			if err = initializeSyncthingXML(configPath, pickLoopbackAddr("127.0.0.1:8384"), randomSyncthingAPIKey(), strings.TrimSpace(hostname)); err != nil {
				return err
			}
		} else if statErr != nil {
			return statErr
		}

		binary := m.SyncthingBinary()
		unitPath := filepath.Join(m.systemdUnitDir(), syncthingUnit)
		var oldBinary bool
		var oldUnit, oldRecord []byte
		wasRunning := cur.Running != nil && *cur.Running
		oldUnit, err = os.ReadFile(unitPath)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		oldRecord, err = os.ReadFile(m.syncthingRecordPath())
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if b, readErr := os.ReadFile(binary); readErr == nil {
			if err = os.WriteFile(binary+".previous", b, 0755); err != nil {
				return err
			}
			oldBinary = true
		} else if !os.IsNotExist(readErr) {
			return readErr
		}

		defer func() {
			if err == nil {
				return
			}
			rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			_, _ = m.Run(rollbackCtx, 30*time.Second, nil, systemctlPath, "stop", syncthingUnit)
			if oldBinary {
				err = errors.Join(err, os.Rename(binary+".previous", binary))
			} else {
				err = errors.Join(err, writeHostConfig(binary, nil))
			}
			err = errors.Join(err, writeHostConfig(unitPath, oldUnit), writeHostConfig(m.syncthingRecordPath(), oldRecord))
			if len(oldUnit) > 0 {
				err = errors.Join(err, os.Chmod(unitPath, 0644))
			}
			_, e := m.Run(rollbackCtx, 30*time.Second, nil, systemctlPath, "daemon-reload")
			err = errors.Join(err, e)
			if wasRunning {
				_, e = m.Run(rollbackCtx, 30*time.Second, nil, systemctlPath, "start", syncthingUnit)
				err = errors.Join(err, e)
			}
			localize.Emit(ctx, log, localize.New("task.toggle_failed_implemented_original_service_restoration"))
		}()

		if wasRunning {
			if _, err = m.Run(ctx, 30*time.Second, nil, systemctlPath, "stop", syncthingUnit); err != nil {
				return err
			}
		}
		if err = os.Rename(candidate, binary); err != nil {
			return err
		}
		unit := syncthingUnitContent(binary, home, m.SyncthingLogPath(), root)
		if err = writeHostConfig(unitPath, []byte(unit)); err != nil {
			return err
		}
		if err = os.Chmod(unitPath, 0644); err != nil {
			return err
		}
		recordBytes, _ := json.Marshal(syncthingStateRecord{Release: release, Source: choice})
		if err = writeHostConfig(m.syncthingRecordPath(), recordBytes); err != nil {
			return err
		}
		if _, err = m.Run(ctx, 30*time.Second, nil, systemctlPath, "daemon-reload"); err != nil {
			return err
		}
		if !updating || wasRunning {
			if _, err = m.Run(ctx, 40*time.Second, nil, systemctlPath, "enable", "--now", syncthingUnit); err != nil {
				return err
			}
		}
		_ = os.Remove(binary + ".previous")
		localize.Emit(ctx, log, localize.New("task.syncthing_installation_complete", version))
		return nil
	})
	if err != nil {
		return state, err
	}
	return m.syncthingStatus(ctx)
}

func (m *Manager) syncthingService(ctx context.Context, action string) (State, error) {
	if !contains([]string{"start", "stop", "restart"}, action) {
		return State{}, ErrUnsupported
	}
	m.mu.Lock()
	if m.installing[resourceKey("syncthing")] || m.services[resourceKey("syncthing")] {
		m.mu.Unlock()
		return State{}, ErrBusy
	}
	m.services[resourceKey("syncthing")] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.services, resourceKey("syncthing"))
		m.mu.Unlock()
	}()

	state, err := m.syncthingStatus(ctx)
	if err != nil {
		return state, err
	}
	if !state.Installed || !state.Manageable {
		return state, ErrUnsupported
	}
	if action != "stop" && m.upgradeBusy(ctx, "syncthing") {
		return state, localize.Error("error.the_segregation_upgrade_process_is_still_operational")
	}
	if action == "start" || action == "restart" {
		unitPath := filepath.Join(m.systemdUnitDir(), syncthingUnit)
		unit := syncthingUnitContent(m.SyncthingBinary(), m.SyncthingHome(), m.SyncthingLogPath(), m.layout().AppDir("syncthing"))
		if current, readErr := os.ReadFile(unitPath); readErr == nil && string(current) != unit {
			if err = writeHostConfig(unitPath, []byte(unit)); err != nil {
				return state, err
			}
			_ = os.Chmod(unitPath, 0644)
			if _, err = m.Run(ctx, 30*time.Second, nil, systemctlPath, "daemon-reload"); err != nil {
				return state, err
			}
		}
		if err = m.ensureGuard(ctx, syncthingUnit); err != nil {
			return state, err
		}
	}
	args := []string{action, syncthingUnit}
	if action == "stop" {
		args = []string{"disable", "--now", syncthingUnit}
	}
	res, err := m.Run(ctx, 40*time.Second, nil, systemctlPath, args...)
	if err != nil {
		return state, localize.Error("error.service_operation_failed", strings.TrimSpace(res.Stderr+" "+res.Stdout))
	}
	if action == "start" {
		if err = m.enableSystemdStartup(ctx, 40*time.Second, syncthingUnit); err != nil {
			return state, err
		}
	}
	actual, err := m.syncthingStatus(ctx)
	if err != nil {
		return actual, err
	}
	expected := action != "stop"
	if actual.Running == nil || *actual.Running != expected {
		return actual, localize.Error("error.the_service_order_has_been_executed_but")
	}
	return actual, nil
}

func (m *Manager) removeSyncthing(ctx context.Context) (State, error) {
	err := m.ApplicationChange("syncthing", func() error {
		_, _ = m.Run(ctx, 40*time.Second, nil, systemctlPath, "disable", "--now", syncthingUnit)
		if err := writeHostConfig(filepath.Join(m.systemdUnitDir(), syncthingUnit), nil); err != nil {
			return err
		}
		if _, err := m.Run(ctx, 30*time.Second, nil, systemctlPath, "daemon-reload"); err != nil {
			return err
		}
		for _, p := range []string{m.SyncthingBinary(), m.SyncthingBinary() + ".previous", m.syncthingRecordPath()} {
			if err := writeHostConfig(p, nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return State{}, err
	}
	return m.syncthingStatus(ctx)
}
