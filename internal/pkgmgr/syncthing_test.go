package pkgmgr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
)

func TestSyncthingReleaseCatalog(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("unsupported arch")
	}
	official := fmt.Sprintf(`[
		{"tag_name":"v1.29.2","assets":[{"name":"syncthing-linux-%s-v1.29.2.tar.gz","browser_download_url":"https://github.com/syncthing/syncthing/releases/download/v1.29.2/syncthing-linux-%s-v1.29.2.tar.gz","digest":"sha256:0123456789abcdef"}]},
		{"tag_name":"v2.0.0-rc.1","prerelease":true,"assets":[]},
		{"tag_name":"v1.28.0","draft":true,"assets":[]}
	]`, runtime.GOARCH, runtime.GOARCH)
	rows, err := syncthingReleases([]byte(official), "official", "Syncthing 官方源", "")
	if err != nil || len(rows) != 1 || rows[0].Version != "1.29.2" || rows[0].SHA256 != "0123456789abcdef" {
		t.Fatalf("official catalog=%+v err=%v", rows, err)
	}

	customHTML := fmt.Sprintf(`<a href="syncthing-linux-%s-v2.0.1.tar.gz">v2.0.1</a> <a href="syncthing-linux-%s-v1.29.2.tar.gz">v1.29.2</a>`, runtime.GOARCH, runtime.GOARCH)
	customRows, err := syncthingReleases([]byte(customHTML), "custom-123456", "自定义下载源", "https://mirror.example.com/syncthing")
	if err != nil || len(customRows) != 2 || customRows[0].Version != "2.0.1" {
		t.Fatalf("custom catalog=%+v err=%v", customRows, err)
	}

	// Syncthing & FRP remove custom_directory and support GitHub acceleration presets.
	for _, appID := range []string{"syncthing", "frp"} {
		opts := SourceOptions(appID)
		if len(opts) != 1 || opts[0].Value != "official" {
			t.Fatalf("%s expected only official source, got %+v", appID, opts)
		}
		if !SupportsGitHubProxy(appID) {
			t.Fatalf("expected %s to support GitHub proxy", appID)
		}
	}
	m := New()
	if _, err := m.SelectSource("syncthing", SourceSelection{Source: "custom", Mirror: "https://mirror.example.com/st"}); err == nil {
		t.Fatal("expected syncthing custom source to be rejected")
	}
	for _, preset := range DefaultGitHubMirrors() {
		sel, err := m.SelectSource("syncthing", SourceSelection{Source: "official", GitHubProxy: preset + "/"})
		if err != nil || sel.GitHubProxy != preset {
			t.Fatalf("preset=%s sel=%+v err=%v", preset, sel, err)
		}
		got := m.fileURLWithProxy("https://github.com/syncthing/syncthing/releases/download/v2.1.7/syncthing.tar.gz", sel.GitHubProxy)
		if !strings.HasPrefix(got, preset+"/https://github.com/") {
			t.Fatalf("unexpected proxied URL %q", got)
		}
	}
	if _, err := m.SelectSource("frp", SourceSelection{Source: "official", GitHubProxy: "http://gh-proxy.com"}); err == nil {
		t.Fatal("expected http githubProxy to be rejected")
	}
	if got := m.fileURLWithProxy("https://api.github.com/repos/fatedier/frp/releases", "https://gh-proxy.com"); got != "https://api.github.com/repos/fatedier/frp/releases" {
		t.Fatalf("api.github.com should not be prefixed, got %q", got)
	}
}

func TestSyncthingXMLInitializeAndLoopbackCheck(t *testing.T) {
	m := New()
	dir := t.TempDir()
	m.Configure(config.Config{InstallDir: dir})
	if err := os.MkdirAll(m.SyncthingHome(), 0700); err != nil {
		t.Fatal(err)
	}
	sampleXML := `<configuration version="37">
  <folder id="default" path="/root/Sync"></folder>
  <device id="AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG-HHHHHHH" name="old-host"></device>
  <gui enabled="false" tls="true">
    <address>127.0.0.1:8384</address>
    <apikey>old-key</apikey>
  </gui>
  <options>
    <urAccepted>0</urAccepted>
    <autoUpgradeIntervalH>12</autoUpgradeIntervalH>
  </options>
</configuration>`
	cfgPath := m.SyncthingConfigPath()
	if err := os.WriteFile(cfgPath, []byte(sampleXML), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initializeSyncthingXML(cfgPath, "127.0.0.1:18384", "new-secret-key", "node-alpha"); err != nil {
		t.Fatal(err)
	}
	client, err := m.newSyncthingClient()
	if err != nil {
		t.Fatalf("expected loopback client, got err=%v", err)
	}
	if client.baseURL != "http://127.0.0.1:18384" || client.apiKey != "new-secret-key" || client.localID != "AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG-HHHHHHH" {
		t.Fatalf("unexpected client=%+v", client)
	}
	updatedRaw, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(updatedRaw), `name="node-alpha"`) ||
		!strings.Contains(string(updatedRaw), `<autoUpgradeIntervalH>0</autoUpgradeIntervalH>`) ||
		!strings.Contains(string(updatedRaw), `<globalAnnounceEnabled>false</globalAnnounceEnabled>`) ||
		!strings.Contains(string(updatedRaw), `<localAnnounceEnabled>false</localAnnounceEnabled>`) ||
		!strings.Contains(string(updatedRaw), `<relaysEnabled>false</relaysEnabled>`) ||
		!strings.Contains(string(updatedRaw), `<natEnabled>false</natEnabled>`) ||
		strings.Contains(string(updatedRaw), `id="default"`) {
		t.Fatalf("unexpected xml=%s", string(updatedRaw))
	}

	// Non-loopback GUI address must be rejected to prevent SSRF.
	nonLoopback := strings.ReplaceAll(string(updatedRaw), "127.0.0.1:18384", "192.168.10.2:8384")
	if err := os.WriteFile(cfgPath, []byte(nonLoopback), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.newSyncthingClient(); err == nil {
		t.Fatal("expected error for non-loopback GUI address")
	}
}

func TestSyncthingServiceControlAndStatus(t *testing.T) {
	m := New()
	dir := t.TempDir()
	m.systemdDir = t.TempDir()
	m.Configure(config.Config{InstallDir: dir})
	if err := os.MkdirAll(filepath.Dir(m.SyncthingBinary()), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.SyncthingBinary(), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	rec, _ := json.Marshal(syncthingStateRecord{
		Release: Release{Version: "1.29.2", URL: "https://example.com/st.tar.gz"},
		Source:  SourceSelection{Source: "official"},
	})
	if err := os.WriteFile(m.syncthingRecordPath(), rec, 0600); err != nil {
		t.Fatal(err)
	}
	active := false
	m.ReadFile = func(path string) ([]byte, error) {
		switch path {
		case "/etc/os-release":
			return []byte("ID=debian\n"), nil
		case "/proc/1/comm":
			return []byte("systemd\n"), nil
		default:
			return os.ReadFile(path)
		}
	}
	m.LookPath = func(file string) (string, error) {
		if file == "apt-get" {
			return "/usr/bin/apt-get", nil
		}
		return "/usr/bin/" + file, nil
	}
	m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		joined := strings.Join(args, " ")
		switch joined {
		case "is-active " + syncthingUnit:
			if active {
				return executor.Result{Stdout: "active\n"}, nil
			}
			return executor.Result{Stdout: "inactive\n"}, nil
		case "start " + syncthingUnit, "enable " + syncthingUnit, "is-enabled " + syncthingUnit:
			active = true
			return executor.Result{Stdout: "enabled\n"}, nil
		case "disable --now " + syncthingUnit:
			active = false
			return executor.Result{}, nil
		}
		return executor.Result{}, nil
	}

	st, err := m.Status(context.Background(), "syncthing")
	if err != nil || !st.Installed || st.Running == nil || *st.Running || st.Version == nil || *st.Version != "1.29.2" {
		t.Fatalf("unexpected initial status=%+v err=%v", st, err)
	}
	st, err = m.Service(context.Background(), "syncthing", "start")
	if err != nil || st.Running == nil || !*st.Running {
		t.Fatalf("expected running after start, got=%+v err=%v", st, err)
	}
	st, err = m.Service(context.Background(), "syncthing", "stop")
	if err != nil || st.Running == nil || *st.Running {
		t.Fatalf("expected stopped after stop, got=%+v err=%v", st, err)
	}
	unitText := syncthingUnitContent(m.SyncthingBinary(), m.SyncthingHome(), m.SyncthingLogPath(), m.layout().AppDir("syncthing"))
	if !strings.Contains(unitText, `Environment="HOME=`) || !strings.Contains(unitText, `Environment="STHOMEDIR=`) {
		t.Fatalf("unit missing HOME/STHOMEDIR env: %s", unitText)
	}
}

func TestSyncthingAPIFolderDeviceIgnoresAndConflicts(t *testing.T) {
	const localID = "AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG-HHHHHHH"
	const peerID = "1111111-2222222-3333333-4444444-5555555-6666666-7777777-8888888"

	dir := t.TempDir()
	syncRoot := t.TempDir()
	syncDir := filepath.Join(syncRoot, "www", "site-a")
	if err := os.MkdirAll(syncDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(syncDir, "logo.png"), []byte("old-content"), 0644); err != nil {
		t.Fatal(err)
	}
	conflictName := "logo.sync-conflict-20261207-120000-ABCDEFG.png"
	if err := os.WriteFile(filepath.Join(syncDir, conflictName), []byte("new-content"), 0644); err != nil {
		t.Fatal(err)
	}

	var storedIgnores = []string{"*.log"}
	var savedFolder map[string]any
	var savedDevice map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-api-key" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"myID": localID, "discoveryEnabled": true})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"connections": map[string]any{
					peerID: map[string]any{"connected": true, "paused": false, "address": "10.0.0.2:22000", "inBytesTotal": 100, "outBytesTotal": 200},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/db/completion":
			_ = json.NewEncoder(w).Encode(map[string]any{"completion": 100})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/options":
			_ = json.NewEncoder(w).Encode(map[string]any{"listenAddresses": []string{"default"}, "maxSendKbps": 0, "maxRecvKbps": 0, "globalAnnounceEnabled": true, "localAnnounceEnabled": true, "relaysEnabled": true, "natEnabled": true})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/devices/"+localID:
			_ = json.NewEncoder(w).Encode(map[string]any{"deviceId": localID, "name": "master"})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/restart-required":
			_ = json.NewEncoder(w).Encode(map[string]any{"requiresRestart": false})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/cluster/pending/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/cluster/pending/folders":
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/devices":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"deviceId": localID, "name": "master"},
				{"deviceId": peerID, "name": "slave-1", "addresses": []string{"dynamic"}},
			})
		case (r.Method == http.MethodPut || r.Method == http.MethodPatch) && r.URL.Path == "/rest/config/devices/"+peerID:
			_ = json.NewDecoder(r.Body).Decode(&savedDevice)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/rest/cluster/pending/"):
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "site-a", "label": "Site A", "path": syncDir, "type": "sendreceive", "devices": []map[string]string{{"deviceId": localID}, {"deviceId": peerID}}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders/site-a":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "site-a", "label": "Site A", "path": syncDir, "type": "sendreceive"})
		case (r.Method == http.MethodPut || r.Method == http.MethodPatch) && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			_ = json.NewDecoder(r.Body).Decode(&savedFolder)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/db/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "idle", "globalFiles": 2, "localFiles": 2, "globalBytes": 200, "localBytes": 200})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/db/ignores":
			_ = json.NewEncoder(w).Encode(map[string]any{"ignore": storedIgnores})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/db/ignores":
			var body struct {
				Ignore []string `json:"ignore"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			storedIgnores = body.Ignore
			_ = json.NewEncoder(w).Encode(map[string]any{"ignore": storedIgnores})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/db/scan":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	parsedURL, _ := url.Parse(srv.URL)
	m := New()
	m.Configure(config.Config{InstallDir: dir})
	if err := os.MkdirAll(filepath.Dir(m.SyncthingBinary()), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(m.SyncthingHome(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.SyncthingBinary(), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	rec, _ := json.Marshal(syncthingStateRecord{Release: Release{Version: "1.29.2"}})
	_ = os.WriteFile(m.syncthingRecordPath(), rec, 0600)
	_ = os.WriteFile(m.SyncthingConfigPath(), []byte(fmt.Sprintf(`<configuration><device id=%q name="master"></device><gui enabled="true" tls="false"><address>%s</address><apikey>test-api-key</apikey></gui></configuration>`, localID, parsedURL.Host)), 0600)

	m.ReadFile = func(path string) ([]byte, error) {
		switch path {
		case "/etc/os-release":
			return []byte("ID=debian\n"), nil
		case "/proc/1/comm":
			return []byte("systemd\n"), nil
		default:
			return os.ReadFile(path)
		}
	}
	m.LookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
	m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		if strings.Join(args, " ") == "is-active "+syncthingUnit {
			return executor.Result{Stdout: "active\n"}, nil
		}
		return executor.Result{}, nil
	}

	ctx := context.Background()
	ov, err := m.SyncthingOverview(ctx)
	if err != nil || !ov.Running || ov.ActiveConnections != 1 || ov.TotalConflicts != 1 || ov.DeviceID != localID {
		t.Fatalf("unexpected overview=%+v err=%v", ov, err)
	}

	// Self-device rejection
	if err := m.SaveSyncthingDevice(ctx, SyncthingDevice{DeviceID: localID, Name: "self"}, true); err == nil {
		t.Fatal("expected self-device rejection")
	}
	if err := m.SaveSyncthingDevice(ctx, SyncthingDevice{DeviceID: peerID, Name: "peer-new", Compression: "always"}, false); err != nil {
		t.Fatalf("update device err=%v", err)
	}
	if savedDevice["compression"] != "always" {
		t.Fatalf("unexpected savedDevice=%+v", savedDevice)
	}

	// Folder save + .stignore update
	newDir := filepath.Join(syncRoot, "www", "new-sync")
	if err := m.SaveSyncthingFolder(ctx, SyncthingFolder{
		ID:          "new-sync",
		Path:        newDir,
		Type:        "sendreceive",
		WritePreset: true,
	}, true); err != nil {
		t.Fatalf("create folder err=%v", err)
	}
	if savedFolder["id"] != "new-sync" {
		t.Fatalf("unexpected savedFolder=%+v", savedFolder)
	}
	if _, statErr := os.Stat(newDir); statErr != nil {
		t.Fatalf("expected sync dir to be created: %v", statErr)
	}
	if len(storedIgnores) == 0 {
		t.Fatal("expected preset ignores to be applied")
	}

	// Conflict detection & resolution (apply conflict file over original)
	conflicts, err := m.SyncthingFolderConflicts(ctx, "site-a")
	if err != nil || len(conflicts) != 1 || conflicts[0].RelativePath != conflictName || conflicts[0].OriginalPath != "logo.png" {
		t.Fatalf("unexpected conflicts=%+v err=%v", conflicts, err)
	}
	if err := m.ResolveSyncthingConflict(ctx, "site-a", "../escape.sync-conflict-20261207-120000-ABCDEFG.png", "delete"); err == nil {
		t.Fatal("expected traversal path rejection")
	}
	if err := m.ResolveSyncthingConflict(ctx, "site-a", conflictName, "apply"); err != nil {
		t.Fatalf("resolve conflict err=%v", err)
	}
	gotContent, _ := os.ReadFile(filepath.Join(syncDir, "logo.png"))
	if string(gotContent) != "new-content" {
		t.Fatalf("expected original file replaced by conflict content, got %q", string(gotContent))
	}
	if _, err := os.Stat(filepath.Join(syncDir, conflictName)); !os.IsNotExist(err) {
		t.Fatal("expected conflict file to be removed after apply")
	}
}

func TestSyncthingDeleteDeviceDetachesFoldersAndResolvesMyID(t *testing.T) {
	const localID = "ZZZZZZZ-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG-HHHHHHH"
	const peerID = "AAAAAAA-2222222-3333333-4444444-5555555-6666666-7777777-8888888"

	dir := t.TempDir()
	devices := []map[string]any{
		{"deviceID": peerID, "name": "localhost", "paused": true},
		{"deviceID": localID, "name": "receiver"},
	}
	folderDevices := []map[string]any{
		{"deviceID": localID},
		{"deviceID": peerID},
	}
	deleteEndpointFails := false
	pendingCleared := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"myID": localID})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "site-a", "devices": folderDevices},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/rest/config/folders/site-a":
			var body struct {
				Devices []map[string]any `json:"devices"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			folderDevices = body.Devices
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/defaults/folder":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/devices":
			_ = json.NewEncoder(w).Encode(devices)
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/config/devices/"+peerID:
			if deleteEndpointFails {
				http.Error(w, "method blocked", http.StatusMethodNotAllowed)
				return
			}
			var next []map[string]any
			for _, d := range devices {
				if d["deviceID"] != peerID {
					next = append(next, d)
				}
			}
			devices = next
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"devices": devices,
				"folders": []map[string]any{{"id": "site-a", "devices": folderDevices}},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config":
			var body struct {
				Devices []map[string]any `json:"devices"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			devices = body.Devices
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/cluster/pending/folders":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"site-b": map[string]any{"offeredBy": map[string]any{peerID: map[string]any{"label": "B"}}},
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/rest/cluster/pending/"):
			pendingCleared = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	parsedURL, _ := url.Parse(srv.URL)
	m := New()
	m.Configure(config.Config{InstallDir: dir})
	_ = os.MkdirAll(filepath.Dir(m.SyncthingBinary()), 0755)
	_ = os.MkdirAll(m.SyncthingHome(), 0700)
	_ = os.WriteFile(m.SyncthingBinary(), []byte("#!/bin/sh\n"), 0755)
	rec, _ := json.Marshal(syncthingStateRecord{Release: Release{Version: "2.1.7"}})
	_ = os.WriteFile(m.syncthingRecordPath(), rec, 0600)
	// Intentionally put peerID first in config.xml to verify /rest/system/status myID wins.
	_ = os.WriteFile(m.SyncthingConfigPath(), []byte(fmt.Sprintf(`<configuration><device id=%q name="localhost"></device><device id=%q name="receiver"></device><gui enabled="true" tls="false"><address>%s</address><apikey>k</apikey></gui></configuration>`, peerID, localID, parsedURL.Host)), 0600)
	m.ReadFile = func(path string) ([]byte, error) {
		switch path {
		case "/etc/os-release":
			return []byte("ID=debian\n"), nil
		case "/proc/1/comm":
			return []byte("systemd\n"), nil
		default:
			return os.ReadFile(path)
		}
	}
	m.LookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
	m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		if strings.Join(args, " ") == "is-active "+syncthingUnit {
			return executor.Result{Stdout: "active\n"}, nil
		}
		return executor.Result{}, nil
	}

	ctx := context.Background()
	if err := m.DeleteSyncthingDevice(ctx, localID); err == nil {
		t.Fatal("expected localID deletion to be rejected")
	}
	if err := m.DeleteSyncthingDevice(ctx, peerID); err != nil {
		t.Fatalf("delete peer err=%v", err)
	}
	if len(devices) != 1 || devices[0]["deviceID"] != localID {
		t.Fatalf("expected peer removed from devices, got %+v", devices)
	}
	if len(folderDevices) != 1 || folderDevices[0]["deviceID"] != localID {
		t.Fatalf("expected peer detached from folder, got %+v", folderDevices)
	}
	if !pendingCleared {
		t.Fatal("expected pending device/folder invitations to be cleared")
	}

	// Re-add peer and verify full-config fallback when DELETE endpoint returns error.
	devices = append(devices, map[string]any{"deviceID": peerID, "name": "localhost"})
	deleteEndpointFails = true
	if err := m.DeleteSyncthingDevice(ctx, peerID); err != nil {
		t.Fatalf("fallback delete err=%v", err)
	}
	if len(devices) != 1 || devices[0]["deviceID"] != localID {
		t.Fatalf("expected fallback to remove peer, got %+v", devices)
	}
}

func TestToolsCatalogOrderAndPendingFolderPathHint(t *testing.T) {
	var toolIDs []string
	for _, a := range applications {
		if a.category == "tools" {
			toolIDs = append(toolIDs, a.id)
		}
	}
	if len(toolIDs) == 0 || toolIDs[0] != "phpmyadmin" {
		t.Fatalf("expected phpmyadmin first in tools, got %v", toolIDs)
	}
	rsyncIdx, stIdx := -1, -1
	for i, id := range toolIDs {
		if id == "rsync" {
			rsyncIdx = i
		}
		if id == "syncthing" {
			stIdx = i
		}
	}
	if rsyncIdx < 0 || stIdx != rsyncIdx+1 {
		t.Fatalf("expected syncthing directly below rsync, got %v", toolIDs)
	}

	encoded := encodeSyncthingFolderLabel("test", "/www/wwwroot/aaa")
	if encoded != "test [/www/wwwroot/aaa]" {
		t.Fatalf("encoded=%q", encoded)
	}
	lbl, hinted := decodeSyncthingFolderLabel(encoded)
	if lbl != "test" || hinted != "/www/wwwroot/aaa" {
		t.Fatalf("decoded=(%q, %q)", lbl, hinted)
	}
	if l2, p2 := decodeSyncthingFolderLabel("backup [prod]"); l2 != "backup [prod]" || p2 != "" {
		t.Fatalf("non-path bracket should stay intact, got (%q, %q)", l2, p2)
	}

	const localID = "AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG-HHHHHHH"
	const peerID = "1111111-2222222-3333333-4444444-5555555-6666666-7777777-8888888"
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/system/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"myID": localID})
		case "/rest/cluster/pending/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case "/rest/cluster/pending/folders":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"site-ok":   map[string]any{"offeredBy": map[string]any{peerID: map[string]any{"label": "test [/www/wwwroot/aaa]"}}},
				"site-evil": map[string]any{"offeredBy": map[string]any{peerID: map[string]any{"label": "evil [/etc]"}}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	parsedURL, _ := url.Parse(srv.URL)
	m := New()
	m.Configure(config.Config{InstallDir: dir})
	_ = os.MkdirAll(filepath.Dir(m.SyncthingBinary()), 0755)
	_ = os.MkdirAll(m.SyncthingHome(), 0700)
	_ = os.WriteFile(m.SyncthingBinary(), []byte("#!/bin/sh\n"), 0755)
	rec, _ := json.Marshal(syncthingStateRecord{Release: Release{Version: "2.1.7"}})
	_ = os.WriteFile(m.syncthingRecordPath(), rec, 0600)
	_ = os.WriteFile(m.SyncthingConfigPath(), []byte(fmt.Sprintf(`<configuration><device id=%q name="r"></device><gui enabled="true"><address>%s</address><apikey>k</apikey></gui></configuration>`, localID, parsedURL.Host)), 0600)
	m.ReadFile = func(path string) ([]byte, error) {
		switch path {
		case "/etc/os-release":
			return []byte("ID=debian\n"), nil
		case "/proc/1/comm":
			return []byte("systemd\n"), nil
		default:
			return os.ReadFile(path)
		}
	}
	m.LookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
	m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		if strings.Join(args, " ") == "is-active "+syncthingUnit {
			return executor.Result{Stdout: "active\n"}, nil
		}
		return executor.Result{}, nil
	}

	pending, err := m.SyncthingPending(context.Background())
	if err != nil || len(pending.Folders) != 2 {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	byID := map[string]SyncthingPendingFolder{}
	for _, f := range pending.Folders {
		byID[f.FolderID] = f
	}
	if byID["site-ok"].Label != "test" || byID["site-ok"].Path != "/www/wwwroot/aaa" {
		t.Fatalf("unexpected site-ok=%+v", byID["site-ok"])
	}
	if byID["site-evil"].Label != "evil" || byID["site-evil"].Path != "" {
		t.Fatalf("unsafe hinted path must be stripped, got %+v", byID["site-evil"])
	}
}
