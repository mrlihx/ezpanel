package pkgmgr

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
)

var (
	syncthingDeviceIDPattern = regexp.MustCompile(`^[A-Z0-9]{5,}(-[A-Z0-9]{5,})+$`)
	syncthingFolderIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	syncthingTLSTransport    = &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	syncthingConflictPattern = regexp.MustCompile(`\.sync-conflict-\d{8}-\d{6}-[A-Z0-9]+`)
)

type syncthingConfigXML struct {
	Devices []struct {
		ID   string `xml:"id,attr"`
		Name string `xml:"name,attr"`
	} `xml:"device"`
	GUI struct {
		Enabled bool   `xml:"enabled,attr"`
		TLS     bool   `xml:"tls,attr"`
		Address string `xml:"address"`
		APIKey  string `xml:"apikey"`
	} `xml:"gui"`
}

type SyncthingOptions struct {
	DeviceName            string   `json:"deviceName"`
	ListenAddresses       []string `json:"listenAddresses"`
	MaxSendKbps           int      `json:"maxSendKbps"`
	MaxRecvKbps           int      `json:"maxRecvKbps"`
	GlobalAnnounceEnabled bool     `json:"globalAnnounceEnabled"`
	LocalAnnounceEnabled  bool     `json:"localAnnounceEnabled"`
	RelaysEnabled         bool     `json:"relaysEnabled"`
	NATEnabled            bool     `json:"natEnabled"`
}

type SyncthingOverview struct {
	Installed           bool              `json:"installed"`
	Running             bool              `json:"running"`
	Version             string            `json:"version"`
	DeviceID            string            `json:"deviceId"`
	DeviceName          string            `json:"deviceName"`
	HomeDir             string            `json:"homeDir"`
	ConfigPath          string            `json:"configPath"`
	LogPath             string            `json:"logPath"`
	GUIAddress          string            `json:"guiAddress"`
	ActiveConnections   int               `json:"activeConnections"`
	TotalConnections    int               `json:"totalConnections"`
	PendingDevices      int               `json:"pendingDevices"`
	PendingFolders      int               `json:"pendingFolders"`
	TotalConflicts      int               `json:"totalConflicts"`
	RestartRequired     bool              `json:"restartRequired"`
	ListenAddresses     []string          `json:"listenAddresses"`
	Options             *SyncthingOptions `json:"options,omitempty"`
	DiscoveryEnabled    bool              `json:"discoveryEnabled"`
	LocalDiscoveryReady bool              `json:"localDiscoveryReady"`
}

type SyncthingDevice struct {
	DeviceID          string   `json:"deviceId"`
	Name              string   `json:"name"`
	Addresses         []string `json:"addresses"`
	Compression       string   `json:"compression"`
	Introducer        bool     `json:"introducer"`
	AutoAcceptFolders bool     `json:"autoAcceptFolders"`
	Paused            bool     `json:"paused"`
	Connected         bool     `json:"connected"`
	RemoteAddress     string   `json:"remoteAddress,omitempty"`
	ClientVersion     string   `json:"clientVersion,omitempty"`
	Completion        float64  `json:"completion"`
	InBytesTotal      int64    `json:"inBytesTotal"`
	OutBytesTotal     int64    `json:"outBytesTotal"`
}

type SyncthingFolderVersioning struct {
	Type   string            `json:"type"`
	Params map[string]string `json:"params,omitempty"`
}

type SyncthingFolderDevice struct {
	DeviceID string `json:"deviceId"`
}

type SyncthingFolder struct {
	ID               string                    `json:"id"`
	Label            string                    `json:"label"`
	Path             string                    `json:"path"`
	Type             string                    `json:"type"`
	Paused           bool                      `json:"paused"`
	RescanIntervalS  int                       `json:"rescanIntervalS"`
	FSWatcherEnabled bool                      `json:"fsWatcherEnabled"`
	FSWatcherDelayS  int                       `json:"fsWatcherDelayS"`
	IgnorePerms      bool                      `json:"ignorePerms"`
	MaxConflicts     int                       `json:"maxConflicts"`
	Devices          []SyncthingFolderDevice   `json:"devices"`
	Versioning       SyncthingFolderVersioning `json:"versioning"`
	State            string                    `json:"state,omitempty"`
	StateChanged     string                    `json:"stateChanged,omitempty"`
	Error            string                    `json:"error,omitempty"`
	GlobalFiles      int64                     `json:"globalFiles"`
	GlobalBytes      int64                     `json:"globalBytes"`
	LocalFiles       int64                     `json:"localFiles"`
	LocalBytes       int64                     `json:"localBytes"`
	NeedFiles        int64                     `json:"needFiles"`
	NeedBytes        int64                     `json:"needBytes"`
	Completion       float64                   `json:"completion"`
	ConflictCount    int                       `json:"conflictCount"`
	WritePreset      bool                      `json:"writePreset,omitempty"`
}

type SyncthingPendingDevice struct {
	DeviceID string `json:"deviceId"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Time     string `json:"time"`
}

type SyncthingPendingFolder struct {
	FolderID  string `json:"folderId"`
	Label     string `json:"label"`
	Path      string `json:"path,omitempty"`
	DeviceID  string `json:"deviceId"`
	ReceiveAt string `json:"receiveAt"`
}

type SyncthingPending struct {
	Devices []SyncthingPendingDevice `json:"devices"`
	Folders []SyncthingPendingFolder `json:"folders"`
}

type SyncthingConflict struct {
	RelativePath string `json:"relativePath"`
	OriginalPath string `json:"originalPath"`
	Size         int64  `json:"size"`
	ModTime      string `json:"modTime"`
}

type SyncthingIgnores struct {
	Ignore   []string `json:"ignore"`
	Expanded []string `json:"expanded,omitempty"`
}

func replaceXMLTagValue(src, tag, value string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(value))
	replacement := "<" + tag + ">" + buf.String() + "</" + tag + ">"
	re := regexp.MustCompile(`(?s)<` + regexp.QuoteMeta(tag) + `>.*?</` + regexp.QuoteMeta(tag) + `>`)
	if re.MatchString(src) {
		return re.ReplaceAllStringFunc(src, func(string) string { return replacement })
	}
	return src
}

func replaceXMLTagValueInSection(src, section, tag, value string) string {
	secRe := regexp.MustCompile(`(?s)<` + regexp.QuoteMeta(section) + `\b[^>]*>.*?</` + regexp.QuoteMeta(section) + `>`)
	loc := secRe.FindStringIndex(src)
	if loc == nil {
		return src
	}
	updated := replaceXMLTagValue(src[loc[0]:loc[1]], tag, value)
	return src[:loc[0]] + updated + src[loc[1]:]
}

func setXMLOptionTagValue(src, tag, value string) string {
	updated := replaceXMLTagValue(src, tag, value)
	if updated != src {
		return updated
	}
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(value))
	escaped := buf.String()
	replacement := "<" + tag + ">" + escaped + "</" + tag + ">"
	re := regexp.MustCompile(`(?s)<\s*` + regexp.QuoteMeta(tag) + `\b[^>]*/>`)
	if re.MatchString(src) {
		return re.ReplaceAllStringFunc(src, func(string) string { return replacement })
	}
	if idx := strings.LastIndex(src, "</options>"); idx >= 0 {
		return src[:idx] + "        " + replacement + "\n    " + src[idx:]
	}
	return src
}

func initializeSyncthingXML(path, guiAddr, apiKey, deviceName string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(raw)
	defaultFolderPattern := regexp.MustCompile(`(?s)\s*<folder\b[^>]*\bid="default"[^>]*>.*?</folder>`)
	text = defaultFolderPattern.ReplaceAllString(text, "")
	guiOpenPattern := regexp.MustCompile(`<gui\b[^>]*>`)
	text = guiOpenPattern.ReplaceAllString(text, `<gui enabled="true" tls="false" debugging="false" sendBasicAuthPrompt="false">`)
	text = replaceXMLTagValueInSection(text, "gui", "address", guiAddr)
	text = replaceXMLTagValueInSection(text, "gui", "apikey", apiKey)
	text = setXMLOptionTagValue(text, "urAccepted", "-1")
	text = setXMLOptionTagValue(text, "autoUpgradeIntervalH", "0")
	text = setXMLOptionTagValue(text, "globalAnnounceEnabled", "false")
	text = setXMLOptionTagValue(text, "localAnnounceEnabled", "false")
	text = setXMLOptionTagValue(text, "relaysEnabled", "false")
	text = setXMLOptionTagValue(text, "natEnabled", "false")
	if deviceName != "" {
		// 仅更新本地设备名称（generate 时配置里只有这一个 <device>）。
		var nameBuf bytes.Buffer
		_ = xml.EscapeText(&nameBuf, []byte(deviceName))
		devAttr := regexp.MustCompile(`(<device\b[^>]*\bname=")[^"]*(")`)
		if loc := devAttr.FindStringSubmatchIndex(text); len(loc) == 6 {
			text = text[:loc[3]] + nameBuf.String() + text[loc[4]:]
		}
	}
	if err = writeHostConfig(path, []byte(text)); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}

type syncthingClient struct {
	baseURL string
	apiKey  string
	http    *http.Client
	localID string
	guiAddr string
}

func (m *Manager) readSyncthingMeta() (syncthingConfigXML, error) {
	var cfg syncthingConfigXML
	raw, err := os.ReadFile(m.SyncthingConfigPath())
	if err != nil {
		return cfg, err
	}
	if err = xml.Unmarshal(raw, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (m *Manager) newSyncthingClient() (*syncthingClient, error) {
	cfg, err := m.readSyncthingMeta()
	if err != nil {
		return nil, err
	}
	addr := strings.TrimSpace(cfg.GUI.Address)
	if addr == "" {
		return nil, localize.Error("error.syncthing_gui_address_missing")
	}
	host, port, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		return nil, localize.Error("error.syncthing_gui_address_invalid")
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		addr = net.JoinHostPort("127.0.0.1", port)
	} else if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		// 仅允许连向本机回环 Syncthing 管理口，杜绝任何 SSRF 跳转。
		return nil, localize.Error("error.syncthing_gui_must_be_loopback")
	}
	scheme := "http"
	client := &http.Client{Timeout: 12 * time.Second}
	if cfg.GUI.TLS {
		scheme = "https"
		client.Transport = syncthingTLSTransport
	}
	localID := ""
	if len(cfg.Devices) > 0 {
		localID = cfg.Devices[0].ID
	}
	return &syncthingClient{
		baseURL: scheme + "://" + addr,
		apiKey:  strings.TrimSpace(cfg.GUI.APIKey),
		http:    client,
		localID: localID,
		guiAddr: addr,
	}, nil
}

func (c *syncthingClient) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	if c.apiKey != "" {
		req.Header.Set("X-API-Key", c.apiKey)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			msg = res.Status
		}
		return localize.Error("error.syncthing_api_failed", msg)
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err = json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

func (c *syncthingClient) resolveLocalID(ctx context.Context) {
	var status struct {
		MyID string `json:"myID"`
	}
	if err := c.do(ctx, http.MethodGet, "/rest/system/status", nil, &status); err == nil {
		if id := strings.ToUpper(strings.TrimSpace(status.MyID)); id != "" {
			c.localID = id
		}
	}
}

func (m *Manager) requireRunningSyncthing(ctx context.Context) (*syncthingClient, State, error) {
	state, err := m.syncthingStatus(ctx)
	if err != nil {
		return nil, state, err
	}
	if !state.Installed {
		return nil, state, localize.Error("error.syncthing_not_installed")
	}
	if state.Running == nil || !*state.Running {
		return nil, state, localize.Error("error.syncthing_service_not_running")
	}
	client, err := m.newSyncthingClient()
	if err != nil {
		return nil, state, err
	}
	client.resolveLocalID(ctx)
	return client, state, nil
}

func (m *Manager) SyncthingOverview(ctx context.Context) (SyncthingOverview, error) {
	state, err := m.syncthingStatus(ctx)
	if err != nil {
		return SyncthingOverview{}, err
	}
	out := SyncthingOverview{
		Installed:  state.Installed,
		Running:    state.Running != nil && *state.Running,
		HomeDir:    m.SyncthingHome(),
		ConfigPath: m.SyncthingConfigPath(),
		LogPath:    m.SyncthingLogPath(),
	}
	if state.Version != nil {
		out.Version = *state.Version
	}
	if !out.Installed {
		return out, nil
	}
	if meta, metaErr := m.readSyncthingMeta(); metaErr == nil {
		out.GUIAddress = meta.GUI.Address
		if len(meta.Devices) > 0 {
			out.DeviceID = meta.Devices[0].ID
			out.DeviceName = meta.Devices[0].Name
		}
	}
	if !out.Running {
		return out, nil
	}
	client, err := m.newSyncthingClient()
	if err != nil {
		return out, err
	}
	var sysStatus struct {
		MyID             string `json:"myID"`
		DiscoveryEnabled bool   `json:"discoveryEnabled"`
	}
	if err = client.do(ctx, http.MethodGet, "/rest/system/status", nil, &sysStatus); err != nil {
		return out, err
	}
	if sysStatus.MyID != "" {
		out.DeviceID = sysStatus.MyID
		out.DiscoveryEnabled = sysStatus.DiscoveryEnabled
	}
	var conns struct {
		Connections map[string]struct {
			Connected bool `json:"connected"`
			Paused    bool `json:"paused"`
		} `json:"connections"`
	}
	if err = client.do(ctx, http.MethodGet, "/rest/system/connections", nil, &conns); err == nil {
		for devID, info := range conns.Connections {
			if devID == out.DeviceID {
				continue
			}
			out.TotalConnections++
			if info.Connected && !info.Paused {
				out.ActiveConnections++
			}
		}
	}
	var rawOpts struct {
		ListenAddresses       []string `json:"listenAddresses"`
		MaxSendKbps           int      `json:"maxSendKbps"`
		MaxRecvKbps           int      `json:"maxRecvKbps"`
		GlobalAnnounceEnabled bool     `json:"globalAnnounceEnabled"`
		LocalAnnounceEnabled  bool     `json:"localAnnounceEnabled"`
		RelaysEnabled         bool     `json:"relaysEnabled"`
		NATEnabled            bool     `json:"natEnabled"`
	}
	if err = client.do(ctx, http.MethodGet, "/rest/config/options", nil, &rawOpts); err == nil {
		var devName string
		if out.DeviceID != "" {
			var selfDev struct {
				Name string `json:"name"`
			}
			if err = client.do(ctx, http.MethodGet, "/rest/config/devices/"+url.PathEscape(out.DeviceID), nil, &selfDev); err == nil && selfDev.Name != "" {
				devName = selfDev.Name
			}
		}
		if devName == "" {
			devName = out.DeviceName
		}
		out.DeviceName = devName
		out.ListenAddresses = rawOpts.ListenAddresses
		out.LocalDiscoveryReady = rawOpts.LocalAnnounceEnabled
		out.Options = &SyncthingOptions{
			DeviceName:            devName,
			ListenAddresses:       rawOpts.ListenAddresses,
			MaxSendKbps:           rawOpts.MaxSendKbps,
			MaxRecvKbps:           rawOpts.MaxRecvKbps,
			GlobalAnnounceEnabled: rawOpts.GlobalAnnounceEnabled,
			LocalAnnounceEnabled:  rawOpts.LocalAnnounceEnabled,
			RelaysEnabled:         rawOpts.RelaysEnabled,
			NATEnabled:            rawOpts.NATEnabled,
		}
	}
	if pending, pErr := m.syncthingPendingWithClient(ctx, client); pErr == nil {
		out.PendingDevices = len(pending.Devices)
		out.PendingFolders = len(pending.Folders)
	}
	var cfgFolders []struct {
		Path string `json:"path"`
	}
	if fErr := client.do(ctx, http.MethodGet, "/rest/config/folders", nil, &cfgFolders); fErr == nil {
		for _, f := range cfgFolders {
			if conflicts, cErr := m.scanSyncthingConflicts(f.Path, 200); cErr == nil {
				out.TotalConflicts += len(conflicts)
			}
		}
	}
	return out, nil
}

func (m *Manager) SyncthingDevices(ctx context.Context) ([]SyncthingDevice, error) {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return nil, err
	}
	var rawDevices []SyncthingDevice
	if err = client.do(ctx, http.MethodGet, "/rest/config/devices", nil, &rawDevices); err != nil {
		return nil, err
	}
	var conns struct {
		Connections map[string]struct {
			Connected     bool   `json:"connected"`
			Paused        bool   `json:"paused"`
			Address       string `json:"address"`
			ClientVersion string `json:"clientVersion"`
			InBytesTotal  int64  `json:"inBytesTotal"`
			OutBytesTotal int64  `json:"outBytesTotal"`
		} `json:"connections"`
	}
	_ = client.do(ctx, http.MethodGet, "/rest/system/connections", nil, &conns)
	out := make([]SyncthingDevice, 0, len(rawDevices))
	for _, dev := range rawDevices {
		if dev.DeviceID == client.localID {
			continue
		}
		if cInfo, ok := conns.Connections[dev.DeviceID]; ok {
			dev.Connected = cInfo.Connected
			dev.RemoteAddress = cInfo.Address
			dev.ClientVersion = cInfo.ClientVersion
			dev.InBytesTotal = cInfo.InBytesTotal
			dev.OutBytesTotal = cInfo.OutBytesTotal
		}
		var comp struct {
			Completion float64 `json:"completion"`
		}
		if dev.Connected {
			if err = client.do(ctx, http.MethodGet, "/rest/db/completion?device="+url.QueryEscape(dev.DeviceID), nil, &comp); err == nil {
				dev.Completion = comp.Completion
			}
		}
		out = append(out, dev)
	}
	return out, nil
}

func normalizeSyncthingDeviceID(raw string) (string, error) {
	id := strings.ToUpper(strings.TrimSpace(raw))
	if !syncthingDeviceIDPattern.MatchString(id) || len(id) > 128 {
		return "", localize.Error("error.syncthing_device_id_invalid")
	}
	return id, nil
}

func (m *Manager) SaveSyncthingDevice(ctx context.Context, input SyncthingDevice, creating bool) error {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return err
	}
	id, err := normalizeSyncthingDeviceID(input.DeviceID)
	if err != nil {
		return err
	}
	if id == client.localID {
		return localize.Error("error.syncthing_cannot_add_self_device")
	}
	name := strings.TrimSpace(input.Name)
	if len(name) > 128 {
		return localize.Error("error.syncthing_device_name_too_long")
	}
	addrs := make([]string, 0, len(input.Addresses))
	for _, a := range input.Addresses {
		a = strings.TrimSpace(a)
		if a != "" {
			addrs = append(addrs, a)
		}
	}
	if len(addrs) == 0 {
		addrs = []string{"dynamic"}
	}
	comp := input.Compression
	if comp == "" {
		comp = "metadata"
	}
	if !slices.Contains([]string{"metadata", "always", "never"}, comp) {
		comp = "metadata"
	}
	payload := map[string]any{
		"deviceID":          id,
		"name":              name,
		"addresses":         addrs,
		"compression":       comp,
		"introducer":        input.Introducer,
		"autoAcceptFolders": input.AutoAcceptFolders,
		"paused":            input.Paused,
	}
	if creating {
		var existing []SyncthingDevice
		if err = client.do(ctx, http.MethodGet, "/rest/config/devices", nil, &existing); err == nil {
			for _, item := range existing {
				if item.DeviceID == id {
					return localize.Error("error.syncthing_device_already_exists")
				}
			}
		}
	}
	method := http.MethodPatch
	if creating {
		method = http.MethodPut
	}
	if err = client.do(ctx, method, "/rest/config/devices/"+url.PathEscape(id), payload, nil); err != nil {
		return err
	}
	// Accept pending device notification automatically if it existed.
	_ = client.do(ctx, http.MethodDelete, "/rest/cluster/pending/devices?device="+url.QueryEscape(id), nil, nil)
	return nil
}

func syncthingRawDeviceID(entry any) string {
	obj, ok := entry.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"deviceID", "deviceId", "id"} {
		if raw, exists := obj[key].(string); exists {
			if trimmed := strings.ToUpper(strings.TrimSpace(raw)); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func filterSyncthingDeviceRefs(raw any, removeID string) ([]any, bool) {
	items, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	filtered := make([]any, 0, len(items))
	changed := false
	for _, item := range items {
		if syncthingRawDeviceID(item) == removeID {
			changed = true
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered, changed
}

func (c *syncthingClient) detachDeviceFromFolders(ctx context.Context, deviceID string) {
	var folders []map[string]any
	if err := c.do(ctx, http.MethodGet, "/rest/config/folders", nil, &folders); err == nil {
		for _, folder := range folders {
			folderID, _ := folder["id"].(string)
			if strings.TrimSpace(folderID) == "" {
				continue
			}
			if filtered, changed := filterSyncthingDeviceRefs(folder["devices"], deviceID); changed {
				_ = c.do(ctx, http.MethodPatch, "/rest/config/folders/"+url.PathEscape(folderID), map[string]any{"devices": filtered}, nil)
			}
		}
	}
	var defaultFolder map[string]any
	if err := c.do(ctx, http.MethodGet, "/rest/config/defaults/folder", nil, &defaultFolder); err == nil {
		if filtered, changed := filterSyncthingDeviceRefs(defaultFolder["devices"], deviceID); changed {
			_ = c.do(ctx, http.MethodPatch, "/rest/config/defaults/folder", map[string]any{"devices": filtered}, nil)
		}
	}
}

func (c *syncthingClient) hasConfiguredDevice(ctx context.Context, deviceID string) (bool, error) {
	var devices []SyncthingDevice
	if err := c.do(ctx, http.MethodGet, "/rest/config/devices", nil, &devices); err != nil {
		return false, err
	}
	for _, dev := range devices {
		if strings.EqualFold(strings.TrimSpace(dev.DeviceID), deviceID) {
			return true, nil
		}
	}
	return false, nil
}

func (c *syncthingClient) removeDeviceViaFullConfig(ctx context.Context, deviceID string) error {
	var cfg map[string]any
	if err := c.do(ctx, http.MethodGet, "/rest/config", nil, &cfg); err != nil {
		return err
	}
	if filtered, changed := filterSyncthingDeviceRefs(cfg["devices"], deviceID); changed {
		cfg["devices"] = filtered
	}
	if folders, ok := cfg["folders"].([]any); ok {
		for _, rawFolder := range folders {
			if folder, ok := rawFolder.(map[string]any); ok {
				if filtered, changed := filterSyncthingDeviceRefs(folder["devices"], deviceID); changed {
					folder["devices"] = filtered
				}
			}
		}
	}
	if defaults, ok := cfg["defaults"].(map[string]any); ok {
		if defaultFolder, ok := defaults["folder"].(map[string]any); ok {
			if filtered, changed := filterSyncthingDeviceRefs(defaultFolder["devices"], deviceID); changed {
				defaultFolder["devices"] = filtered
			}
		}
	}
	return c.do(ctx, http.MethodPut, "/rest/config", cfg, nil)
}

func (c *syncthingClient) clearPendingForDevice(ctx context.Context, deviceID string) {
	_ = c.do(ctx, http.MethodDelete, "/rest/cluster/pending/devices?device="+url.QueryEscape(deviceID), nil, nil)
	var pFolders map[string]struct {
		OfferedBy map[string]json.RawMessage `json:"offeredBy"`
	}
	if err := c.do(ctx, http.MethodGet, "/rest/cluster/pending/folders", nil, &pFolders); err == nil {
		for folderID, item := range pFolders {
			for peerID := range item.OfferedBy {
				if strings.EqualFold(strings.TrimSpace(peerID), deviceID) {
					_ = c.do(ctx, http.MethodDelete, "/rest/cluster/pending/folders?folder="+url.QueryEscape(folderID)+"&device="+url.QueryEscape(deviceID), nil, nil)
				}
			}
		}
	}
}

func (m *Manager) DeleteSyncthingDevice(ctx context.Context, rawID string) error {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return err
	}
	id, err := normalizeSyncthingDeviceID(rawID)
	if err != nil {
		return err
	}
	if id == client.localID {
		return localize.Error("error.syncthing_cannot_delete_self_device")
	}
	// Detach folder and default-folder references before deleting the device so
	// Syncthing does not reject removal when a paired folder still points to it.
	client.detachDeviceFromFolders(ctx, id)
	if delErr := client.do(ctx, http.MethodDelete, "/rest/config/devices/"+url.PathEscape(id), nil, nil); delErr != nil {
		if present, listErr := client.hasConfiguredDevice(ctx, id); listErr == nil && !present {
			client.clearPendingForDevice(ctx, id)
			return nil
		}
		if fallbackErr := client.removeDeviceViaFullConfig(ctx, id); fallbackErr != nil {
			return delErr
		}
	}
	client.clearPendingForDevice(ctx, id)
	if present, listErr := client.hasConfiguredDevice(ctx, id); listErr == nil && present {
		return localize.Error("error.syncthing_device_delete_still_exists")
	}
	return nil
}

func (m *Manager) ToggleSyncthingDevice(ctx context.Context, rawID string, paused bool) error {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return err
	}
	id, err := normalizeSyncthingDeviceID(rawID)
	if err != nil {
		return err
	}
	if id == client.localID {
		return localize.Error("error.syncthing_cannot_delete_self_device")
	}
	return client.do(ctx, http.MethodPatch, "/rest/config/devices/"+url.PathEscape(id), map[string]any{"paused": paused}, nil)
}

func (m *Manager) SyncthingFolders(ctx context.Context) ([]SyncthingFolder, error) {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return nil, err
	}
	var folders []SyncthingFolder
	if err = client.do(ctx, http.MethodGet, "/rest/config/folders", nil, &folders); err != nil {
		return nil, err
	}
	for i := range folders {
		f := &folders[i]
		f.Label, _ = decodeSyncthingFolderLabel(f.Label)
		var filteredDevices []SyncthingFolderDevice
		for _, dev := range f.Devices {
			if dev.DeviceID != client.localID {
				filteredDevices = append(filteredDevices, dev)
			}
		}
		f.Devices = filteredDevices
		if f.Paused {
			f.State = "paused"
		} else {
			var status struct {
				State        string `json:"state"`
				StateChanged string `json:"stateChanged"`
				Error        string `json:"error"`
				GlobalFiles  int64  `json:"globalFiles"`
				GlobalBytes  int64  `json:"globalBytes"`
				LocalFiles   int64  `json:"localFiles"`
				LocalBytes   int64  `json:"localBytes"`
				NeedFiles    int64  `json:"needFiles"`
				NeedBytes    int64  `json:"needBytes"`
			}
			if err = client.do(ctx, http.MethodGet, "/rest/db/status?folder="+url.QueryEscape(f.ID), nil, &status); err == nil {
				f.State = status.State
				f.StateChanged = status.StateChanged
				f.Error = status.Error
				f.GlobalFiles = status.GlobalFiles
				f.GlobalBytes = status.GlobalBytes
				f.LocalFiles = status.LocalFiles
				f.LocalBytes = status.LocalBytes
				f.NeedFiles = status.NeedFiles
				f.NeedBytes = status.NeedBytes
				if status.GlobalBytes > 0 {
					done := float64(status.GlobalBytes-status.NeedBytes) / float64(status.GlobalBytes) * 100
					if done < 0 {
						done = 0
					}
					if done > 100 {
						done = 100
					}
					f.Completion = done
				} else if status.NeedFiles == 0 {
					f.Completion = 100
				}
			}
		}
		if conflicts, cErr := m.scanSyncthingConflicts(f.Path, 200); cErr == nil {
			f.ConflictCount = len(conflicts)
		}
	}
	return folders, nil
}

func (m *Manager) checkSyncthingFolderPath(rawPath string, createIfMissing bool) (string, error) {
	policy, err := pathsafe.New(m.cfg.InstallDir)
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(rawPath)
	if !filepath.IsAbs(trimmed) {
		return "", localize.Error("error.please_select_a_directory_that_allows_synchronization")
	}
	if createIfMissing {
		if _, statErr := os.Stat(trimmed); os.IsNotExist(statErr) {
			clean := filepath.Clean(trimmed)
			if err := policy.CheckTree(clean); err != nil {
				return "", localize.Error("error.please_select_a_directory_that_allows_synchronization")
			}
			if mkErr := os.MkdirAll(clean, 0755); mkErr != nil {
				return "", mkErr
			}
		}
	}
	real, err := policy.Check(trimmed, true)
	if err != nil || policy.CheckTree(real) != nil {
		return "", localize.Error("error.please_select_a_directory_that_allows_synchronization")
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", localize.Error("error.sync_directory_must_already_exist")
	}
	return real, nil
}

func defaultSyncthingIgnores() []string {
	return []string{
		".git",
		"node_modules",
		"vendor",
		"runtime/cache",
		"*.log",
		"*.tmp",
		".DS_Store",
	}
}

func (m *Manager) SaveSyncthingFolder(ctx context.Context, input SyncthingFolder, creating bool) error {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return err
	}
	folderID := strings.TrimSpace(input.ID)
	if !syncthingFolderIDPattern.MatchString(folderID) {
		return localize.Error("error.syncthing_folder_id_invalid")
	}
	folderPath, err := m.checkSyncthingFolderPath(input.Path, true)
	if err != nil {
		return err
	}
	folderType := input.Type
	if folderType == "" {
		folderType = "sendreceive"
	}
	if !slices.Contains([]string{"sendreceive", "sendonly", "receiveonly"}, folderType) {
		return localize.Error("error.syncthing_folder_type_invalid")
	}
	rescan := input.RescanIntervalS
	if rescan <= 0 {
		rescan = 3600
	}
	delay := input.FSWatcherDelayS
	if delay <= 0 {
		delay = 5
	}
	maxConflicts := input.MaxConflicts
	if maxConflicts < -1 {
		maxConflicts = 10
	}
	devEntries := []map[string]string{{"deviceID": client.localID}}
	seenDev := map[string]bool{client.localID: true}
	for _, dev := range input.Devices {
		id, normErr := normalizeSyncthingDeviceID(dev.DeviceID)
		if normErr != nil || seenDev[id] {
			continue
		}
		seenDev[id] = true
		devEntries = append(devEntries, map[string]string{"deviceID": id})
	}
	ver := input.Versioning
	if ver.Type == "" {
		ver.Type = "none"
	}
	if !slices.Contains([]string{"none", "trashcan", "simple", "staggered"}, ver.Type) {
		ver.Type = "none"
	}
	if ver.Type == "none" {
		ver = SyncthingFolderVersioning{Type: ""}
	}
	if creating {
		var existing []SyncthingFolder
		if err = client.do(ctx, http.MethodGet, "/rest/config/folders", nil, &existing); err == nil {
			for _, f := range existing {
				if f.ID == folderID {
					return localize.Error("error.syncthing_folder_already_exists")
				}
			}
		}
	}
	label := strings.TrimSpace(input.Label)
	if clean, _ := decodeSyncthingFolderLabel(label); clean != "" {
		label = clean
	}
	if label == "" {
		label = folderID
	}
	payload := map[string]any{
		"id":               folderID,
		"label":            encodeSyncthingFolderLabel(label, folderPath),
		"path":             folderPath,
		"type":             folderType,
		"paused":           input.Paused,
		"rescanIntervalS":  rescan,
		"fsWatcherEnabled": input.FSWatcherEnabled,
		"fsWatcherDelayS":  delay,
		"ignorePerms":      input.IgnorePerms,
		"maxConflicts":     maxConflicts,
		"devices":          devEntries,
		"versioning":       ver,
	}
	method := http.MethodPatch
	if creating {
		method = http.MethodPut
	}
	if err = client.do(ctx, method, "/rest/config/folders/"+url.PathEscape(folderID), payload, nil); err != nil {
		return err
	}
	if input.WritePreset {
		stignorePath := filepath.Join(folderPath, ".stignore")
		if _, statErr := os.Stat(stignorePath); os.IsNotExist(statErr) {
			_ = client.do(ctx, http.MethodPost, "/rest/db/ignores?folder="+url.QueryEscape(folderID), map[string]any{
				"ignore": defaultSyncthingIgnores(),
			}, nil)
		}
	}
	// Clear matching pending folder invitation if accepted via creation/update.
	for _, entry := range devEntries {
		if devID := entry["deviceID"]; devID != "" && devID != client.localID {
			_ = client.do(ctx, http.MethodDelete, "/rest/cluster/pending/folders?folder="+url.QueryEscape(folderID)+"&device="+url.QueryEscape(devID), nil, nil)
		}
	}
	return nil
}

func (m *Manager) DeleteSyncthingFolder(ctx context.Context, rawID string) error {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(rawID)
	if !syncthingFolderIDPattern.MatchString(id) {
		return localize.Error("error.syncthing_folder_id_invalid")
	}
	return client.do(ctx, http.MethodDelete, "/rest/config/folders/"+url.PathEscape(id), nil, nil)
}

func (m *Manager) SyncthingFolderAction(ctx context.Context, rawID, action string) error {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(rawID)
	if !syncthingFolderIDPattern.MatchString(id) {
		return localize.Error("error.syncthing_folder_id_invalid")
	}
	q := url.QueryEscape(id)
	switch action {
	case "scan":
		return client.do(ctx, http.MethodPost, "/rest/db/scan?folder="+q, nil, nil)
	case "override":
		return client.do(ctx, http.MethodPost, "/rest/db/override?folder="+q, nil, nil)
	case "revert":
		return client.do(ctx, http.MethodPost, "/rest/db/revert?folder="+q, nil, nil)
	case "pause":
		return client.do(ctx, http.MethodPatch, "/rest/config/folders/"+url.PathEscape(id), map[string]any{"paused": true}, nil)
	case "resume":
		return client.do(ctx, http.MethodPatch, "/rest/config/folders/"+url.PathEscape(id), map[string]any{"paused": false}, nil)
	default:
		return ErrUnsupported
	}
}

func (m *Manager) SyncthingFolderIgnores(ctx context.Context, rawID string) (SyncthingIgnores, error) {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return SyncthingIgnores{}, err
	}
	id := strings.TrimSpace(rawID)
	if !syncthingFolderIDPattern.MatchString(id) {
		return SyncthingIgnores{}, localize.Error("error.syncthing_folder_id_invalid")
	}
	var out SyncthingIgnores
	if err = client.do(ctx, http.MethodGet, "/rest/db/ignores?folder="+url.QueryEscape(id), nil, &out); err != nil {
		return SyncthingIgnores{}, err
	}
	return out, nil
}

func (m *Manager) SaveSyncthingFolderIgnores(ctx context.Context, rawID string, ignoreLines []string) (SyncthingIgnores, error) {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return SyncthingIgnores{}, err
	}
	id := strings.TrimSpace(rawID)
	if !syncthingFolderIDPattern.MatchString(id) {
		return SyncthingIgnores{}, localize.Error("error.syncthing_folder_id_invalid")
	}
	if len(ignoreLines) > 1000 {
		return SyncthingIgnores{}, localize.Error("error.syncthing_ignores_too_many")
	}
	cleaned := make([]string, 0, len(ignoreLines))
	for _, line := range ignoreLines {
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	var out SyncthingIgnores
	if err = client.do(ctx, http.MethodPost, "/rest/db/ignores?folder="+url.QueryEscape(id), map[string]any{"ignore": cleaned}, &out); err != nil {
		return SyncthingIgnores{}, err
	}
	return out, nil
}

func (m *Manager) SyncthingPending(ctx context.Context) (SyncthingPending, error) {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return SyncthingPending{}, err
	}
	return m.syncthingPendingWithClient(ctx, client)
}

func (m *Manager) syncthingPendingWithClient(ctx context.Context, client *syncthingClient) (SyncthingPending, error) {
	out := SyncthingPending{
		Devices: []SyncthingPendingDevice{},
		Folders: []SyncthingPendingFolder{},
	}
	var pDevs map[string]struct {
		Name    string `json:"name"`
		Address string `json:"address"`
		Time    string `json:"time"`
	}
	if err := client.do(ctx, http.MethodGet, "/rest/cluster/pending/devices", nil, &pDevs); err != nil {
		return out, err
	}
	for devID, info := range pDevs {
		out.Devices = append(out.Devices, SyncthingPendingDevice{
			DeviceID: devID,
			Name:     info.Name,
			Address:  info.Address,
			Time:     info.Time,
		})
	}
	sort.Slice(out.Devices, func(i, j int) bool { return out.Devices[i].DeviceID < out.Devices[j].DeviceID })
	var pFolders map[string]struct {
		OfferedBy map[string]struct {
			Label     string `json:"label"`
			ReceiveAt string `json:"time"`
		} `json:"offeredBy"`
	}
	if err := client.do(ctx, http.MethodGet, "/rest/cluster/pending/folders", nil, &pFolders); err != nil {
		return out, err
	}
	policy, policyErr := pathsafe.New(m.cfg.InstallDir)
	for folderID, item := range pFolders {
		for devID, offer := range item.OfferedBy {
			cleanLabel, hintedPath := decodeSyncthingFolderLabel(offer.Label)
			if hintedPath != "" {
				if policyErr != nil || policy.CheckTree(hintedPath) != nil {
					hintedPath = ""
				} else if _, checkErr := policy.Check(hintedPath, true); checkErr != nil {
					hintedPath = ""
				}
			}
			out.Folders = append(out.Folders, SyncthingPendingFolder{
				FolderID:  folderID,
				Label:     cleanLabel,
				Path:      hintedPath,
				DeviceID:  devID,
				ReceiveAt: offer.ReceiveAt,
			})
		}
	}
	sort.Slice(out.Folders, func(i, j int) bool {
		if out.Folders[i].FolderID != out.Folders[j].FolderID {
			return out.Folders[i].FolderID < out.Folders[j].FolderID
		}
		return out.Folders[i].DeviceID < out.Folders[j].DeviceID
	})
	return out, nil
}

func (m *Manager) DismissSyncthingPendingDevice(ctx context.Context, rawID string) error {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return err
	}
	id, err := normalizeSyncthingDeviceID(rawID)
	if err != nil {
		return err
	}
	return client.do(ctx, http.MethodDelete, "/rest/cluster/pending/devices?device="+url.QueryEscape(id), nil, nil)
}

func (m *Manager) DismissSyncthingPendingFolder(ctx context.Context, rawFolderID, rawDeviceID string) error {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return err
	}
	folderID := strings.TrimSpace(rawFolderID)
	if !syncthingFolderIDPattern.MatchString(folderID) {
		return localize.Error("error.syncthing_folder_id_invalid")
	}
	path := "/rest/cluster/pending/folders?folder=" + url.QueryEscape(folderID)
	if strings.TrimSpace(rawDeviceID) != "" {
		devID, err := normalizeSyncthingDeviceID(rawDeviceID)
		if err != nil {
			return err
		}
		path += "&device=" + url.QueryEscape(devID)
	}
	return client.do(ctx, http.MethodDelete, path, nil, nil)
}

func (m *Manager) SaveSyncthingOptions(ctx context.Context, input SyncthingOptions) (bool, error) {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return false, err
	}
	if input.MaxSendKbps < 0 || input.MaxRecvKbps < 0 {
		return false, localize.Error("error.syncthing_bandwidth_invalid")
	}
	listen := make([]string, 0, len(input.ListenAddresses))
	for _, a := range input.ListenAddresses {
		a = strings.TrimSpace(a)
		if a != "" {
			listen = append(listen, a)
		}
	}
	if len(listen) == 0 {
		listen = []string{"default"}
	}
	optsPayload := map[string]any{
		"listenAddresses":       listen,
		"maxSendKbps":           input.MaxSendKbps,
		"maxRecvKbps":           input.MaxRecvKbps,
		"globalAnnounceEnabled": input.GlobalAnnounceEnabled,
		"localAnnounceEnabled":  input.LocalAnnounceEnabled,
		"relaysEnabled":         input.RelaysEnabled,
		"natEnabled":            input.NATEnabled,
	}
	if err = client.do(ctx, http.MethodPatch, "/rest/config/options", optsPayload, nil); err != nil {
		return false, err
	}
	if devName := strings.TrimSpace(input.DeviceName); devName != "" && client.localID != "" {
		if err = client.do(ctx, http.MethodPatch, "/rest/config/devices/"+url.PathEscape(client.localID), map[string]any{"name": devName}, nil); err != nil {
			return false, err
		}
	}
	var restartState struct {
		RequiresRestart bool `json:"requiresRestart"`
	}
	if err = client.do(ctx, http.MethodGet, "/rest/config/restart-required", nil, &restartState); err == nil && restartState.RequiresRestart {
		if _, restartErr := m.syncthingService(ctx, "restart"); restartErr != nil {
			return true, restartErr
		}
		return true, nil
	}
	return false, nil
}

func (m *Manager) lookupSyncthingFolderPath(ctx context.Context, rawID string) (*syncthingClient, string, error) {
	client, _, err := m.requireRunningSyncthing(ctx)
	if err != nil {
		return nil, "", err
	}
	id := strings.TrimSpace(rawID)
	if !syncthingFolderIDPattern.MatchString(id) {
		return nil, "", localize.Error("error.syncthing_folder_id_invalid")
	}
	var folder SyncthingFolder
	if err = client.do(ctx, http.MethodGet, "/rest/config/folders/"+url.PathEscape(id), nil, &folder); err != nil {
		return nil, "", err
	}
	root, err := m.checkSyncthingFolderPath(folder.Path, false)
	return client, root, err
}

func syncthingConflictOriginalRel(cleanRel string) string {
	dir := filepath.Dir(cleanRel)
	base := filepath.Base(cleanRel)
	origBase := syncthingConflictPattern.ReplaceAllString(base, "")
	if origBase == "" || origBase == "." || origBase == ".." || origBase == base {
		return ""
	}
	if dir == "." {
		return origBase
	}
	return filepath.Join(dir, origBase)
}

func (m *Manager) scanSyncthingConflicts(rootPath string, limit int) ([]SyncthingConflict, error) {
	realRoot, err := m.checkSyncthingFolderPath(rootPath, false)
	if err != nil {
		return nil, err
	}
	out := []SyncthingConflict{}
	scanned := 0
	const maxEntries = 20000
	errStop := errors.New("limit reached")
	walkErr := filepath.WalkDir(realRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		scanned++
		if scanned > maxEntries {
			return errStop
		}
		if entry.IsDir() {
			if entry.Name() == ".stfolder" || entry.Name() == ".stversions" {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || !strings.Contains(entry.Name(), ".sync-conflict-") {
			return nil
		}
		rel, relErr := filepath.Rel(realRoot, path)
		if relErr != nil {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		orig := filepath.ToSlash(syncthingConflictOriginalRel(rel))
		out = append(out, SyncthingConflict{
			RelativePath: slashRel,
			OriginalPath: orig,
			Size:         info.Size(),
			ModTime:      info.ModTime().UTC().Format(time.RFC3339),
		})
		if limit > 0 && len(out) >= limit {
			return errStop
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, errStop) {
		return nil, walkErr
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModTime > out[j].ModTime })
	return out, nil
}

func (m *Manager) SyncthingFolderConflicts(ctx context.Context, folderID string) ([]SyncthingConflict, error) {
	_, root, err := m.lookupSyncthingFolderPath(ctx, folderID)
	if err != nil {
		return nil, err
	}
	return m.scanSyncthingConflicts(root, 200)
}

func (m *Manager) ResolveSyncthingConflict(ctx context.Context, folderID, relativePath, action string) error {
	if action != "delete" && action != "apply" {
		return ErrUnsupported
	}
	client, root, err := m.lookupSyncthingFolderPath(ctx, folderID)
	if err != nil {
		return err
	}
	cleanRel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(relativePath)))
	if cleanRel == "." || filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") || !strings.Contains(filepath.Base(cleanRel), ".sync-conflict-") {
		return localize.Error("error.syncthing_conflict_file_invalid")
	}
	rawConflictAbs := filepath.Join(root, cleanRel)
	if !pathsafe.Contains(root, rawConflictAbs) || rawConflictAbs == root {
		return localize.Error("error.syncthing_conflict_file_invalid")
	}
	rawInfo, err := os.Lstat(rawConflictAbs)
	if err != nil || !rawInfo.Mode().IsRegular() {
		return localize.Error("error.syncthing_conflict_file_invalid")
	}
	policy, err := pathsafe.New(m.cfg.InstallDir)
	if err != nil {
		return err
	}
	conflictAbs, err := policy.Check(rawConflictAbs, true)
	if err != nil || !pathsafe.Contains(root, conflictAbs) || conflictAbs == root {
		return localize.Error("error.syncthing_conflict_file_invalid")
	}
	if action == "delete" {
		return os.Remove(conflictAbs)
	}
	origRel := syncthingConflictOriginalRel(cleanRel)
	if origRel == "" || origRel == cleanRel || strings.HasPrefix(origRel, "..") {
		return localize.Error("error.syncthing_conflict_file_invalid")
	}
	origAbs := filepath.Join(root, origRel)
	if !pathsafe.Contains(root, origAbs) || origAbs == root {
		return localize.Error("error.syncthing_conflict_file_invalid")
	}
	if linfo, lerr := os.Lstat(origAbs); lerr == nil && (linfo.Mode()&os.ModeSymlink != 0 || linfo.IsDir()) {
		return localize.Error("error.syncthing_conflict_file_invalid")
	}
	if err = os.Rename(conflictAbs, origAbs); err != nil {
		return err
	}
	_ = client.do(ctx, http.MethodPost, "/rest/db/scan?folder="+url.QueryEscape(folderID)+"&sub="+url.QueryEscape(filepath.ToSlash(origRel)), nil, nil)
	return nil
}

func encodeSyncthingFolderLabel(label, folderPath string) string {
	cleanLabel := strings.TrimSpace(label)
	cleanPath := filepath.Clean(strings.TrimSpace(folderPath))
	if !filepath.IsAbs(cleanPath) || strings.ContainsAny(cleanPath, "\r\n\x00[]") {
		return cleanLabel
	}
	if cleanLabel == "" {
		return "[" + cleanPath + "]"
	}
	return cleanLabel + " [" + cleanPath + "]"
}

func decodeSyncthingFolderLabel(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasSuffix(trimmed, "]") {
		return trimmed, ""
	}
	idx := strings.LastIndex(trimmed, "[")
	if idx < 0 {
		return trimmed, ""
	}
	candidate := strings.TrimSpace(trimmed[idx+1 : len(trimmed)-1])
	if !strings.HasPrefix(candidate, "/") || strings.ContainsAny(candidate, "\r\n\x00") {
		return trimmed, ""
	}
	cleanPath := filepath.Clean(candidate)
	if !filepath.IsAbs(cleanPath) || cleanPath != candidate {
		return trimmed, ""
	}
	label := strings.TrimSpace(trimmed[:idx])
	return label, cleanPath
}
