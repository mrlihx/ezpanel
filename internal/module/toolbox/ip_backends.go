package toolbox

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"

	"gopkg.in/yaml.v3"
)

const netplanBus = "io.netplan.Netplan"

var virtualIfacePrefixes = []string{
	"lo", "docker", "br-", "veth", "virbr", "tailscale", "wg",
	"tun", "tap", "cni", "flannel", "cali", "kube", "podman", "dummy", "zt",
}

func isManagedPhysicalIface(name string, flags net.Flags) bool {
	if flags&net.FlagLoopback != 0 {
		return false
	}
	lower := strings.ToLower(name)
	for _, prefix := range virtualIfacePrefixes {
		if lower == prefix || strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return true
}

func ifaceCurrentAddrs(name string) []string {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return []string{}
	}
	addrs, _ := iface.Addrs()
	out := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		out = append(out, addr.String())
	}
	return out
}

func listSystemIfaces() []net.Interface {
	all, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []net.Interface
	for _, iface := range all {
		if isManagedPhysicalIface(iface.Name, iface.Flags) {
			out = append(out, iface)
		}
	}
	return out
}

func readProcDefaultIPv4Gateways() map[string]string {
	gateways := map[string]string{}
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return gateways
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return gateways
	}
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 3 || fields[1] != "00000000" {
			continue
		}
		raw, err := hex.DecodeString(fields[2])
		if err != nil || len(raw) != 4 {
			continue
		}
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], binary.LittleEndian.Uint32(raw))
		addr := netip.AddrFrom4(b)
		if !addr.IsUnspecified() {
			gateways[fields[0]] = addr.String()
		}
	}
	return gateways
}

func defaultIPv6Enabled() *bool {
	v := true
	return &v
}

func boolPtr(v bool) *bool { return &v }

func detectIPBackend(ctx context.Context) ipBackend {
	if isNetplanActive() {
		return netplanBackend{}
	}
	if isNetworkManagerActive(ctx) {
		return nmcliBackend{}
	}
	if isNetworkdActive(ctx) {
		return networkdBackend{}
	}
	if isIfupdownActive() {
		return ifupdownBackend{}
	}
	return readonlyBackend{}
}

func isNetplanActive() bool {
	if _, err := executor.LookPath("netplan"); err != nil {
		return false
	}
	if _, err := executor.LookPath("busctl"); err != nil {
		return false
	}
	yamlFiles, _ := filepath.Glob("/etc/netplan/*.yaml")
	ymlFiles, _ := filepath.Glob("/etc/netplan/*.yml")
	return len(yamlFiles) > 0 || len(ymlFiles) > 0
}

func isNetworkManagerActive(ctx context.Context) bool {
	if _, err := executor.LookPath("nmcli"); err != nil {
		return false
	}
	out, err := command(ctx, "nmcli", "-t", "-f", "RUNNING", "general")
	return err == nil && strings.EqualFold(strings.TrimSpace(out), "running")
}

func isNetworkdActive(ctx context.Context) bool {
	if _, err := executor.LookPath("networkctl"); err != nil {
		return false
	}
	if out, err := command(ctx, "systemctl", "is-active", "systemd-networkd"); err == nil && strings.TrimSpace(out) == "active" {
		return true
	}
	files, _ := filepath.Glob("/etc/systemd/network/*.network")
	return len(files) > 0
}

func isIfupdownActive() bool {
	_, err := os.Stat("/etc/network/interfaces")
	return err == nil
}

type fileBackup struct {
	path    string
	content []byte
	mode    os.FileMode
}

func captureFileBackup(path string) (fileBackup, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return fileBackup{}, err
	}
	if !info.Mode().IsRegular() {
		return fileBackup{}, errors.New("仅支持修改普通网络配置文件")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fileBackup{}, err
	}
	return fileBackup{path: path, content: data, mode: info.Mode().Perm()}, nil
}

// ---------------------------------------------------------------------------
// 1. Netplan (D-Bus) backend — Ubuntu / Netplan-managed systems
// ---------------------------------------------------------------------------

type netplanBackend struct{}

func (netplanBackend) Name() string   { return "netplan" }
func (netplanBackend) Editable() bool { return true }

type netplanEthernet struct {
	SetName   string           `yaml:"set-name"`
	DHCP4     bool             `yaml:"dhcp4"`
	DHCP6     bool             `yaml:"dhcp6"`
	AcceptRA  *bool            `yaml:"accept-ra"`
	LinkLocal []string         `yaml:"link-local"`
	Addresses []any            `yaml:"addresses"`
	Gateway4  string           `yaml:"gateway4"`
	Gateway6  string           `yaml:"gateway6"`
	Routes    []map[string]any `yaml:"routes"`
}

func netplanCall[T string | bool](ctx context.Context, path, method string, args ...string) (T, error) {
	iface := netplanBus + ".Config"
	if path == "/io/netplan/Netplan" {
		iface = netplanBus
	}
	var result T
	out, err := command(ctx, "busctl", append([]string{"--system", "--json=short", "--timeout=25s", "call", netplanBus, path, iface, method}, args...)...)
	if err != nil {
		return result, err
	}
	var reply struct {
		Data []T `json:"data"`
	}
	if json.Unmarshal([]byte(out), &reply) != nil || len(reply.Data) != 1 || any(reply.Data[0]) == false {
		return result, localize.Error("error.netplan_operation_failed", fmt.Sprintf("%s", method))
	}
	return reply.Data[0], nil
}

func defaultRouteFamily(route map[string]any) int {
	if table, ok := route["table"]; ok && table != 254 {
		return 0
	}
	switch route["to"] {
	case "default", "0.0.0.0/0", "::/0":
		via, _ := route["via"].(string)
		if addr, err := netip.ParseAddr(via); err == nil {
			return addr.BitLen()
		}
	}
	return 0
}

func addressText(value any) string {
	switch addr := value.(type) {
	case string:
		return addr
	case map[string]any:
		for name := range addr {
			return name
		}
	}
	return ""
}

func (n netplanEthernet) family(bits int) ipFamilySettings {
	settings := ipFamilySettings{DHCP: n.DHCP4, Gateway: n.Gateway4, Addresses: []string{}}
	if bits == 128 {
		settings.DHCP, settings.Gateway, settings.AcceptRA = n.DHCP6, n.Gateway6, n.AcceptRA
	}
	for _, value := range n.Addresses {
		if addr, err := netip.ParsePrefix(addressText(value)); err == nil && addr.Addr().BitLen() == bits {
			settings.Addresses = append(settings.Addresses, addr.String())
		}
	}
	for _, route := range n.Routes {
		if settings.Gateway == "" && defaultRouteFamily(route) == bits {
			settings.Gateway, _ = route["via"].(string)
		}
	}
	if gateway, err := netip.ParseAddr(settings.Gateway); err == nil {
		settings.Gateway = gateway.String()
	}
	if bits == 128 {
		enabled := n.LinkLocal == nil || slices.Contains(n.LinkLocal, "ipv6") || n.DHCP6 ||
			n.AcceptRA == nil || *n.AcceptRA || len(settings.Addresses) > 0 || settings.Gateway != ""
		settings.Enabled = &enabled
	}
	return settings
}

func (netplanBackend) List(ctx context.Context) ([]ipDevice, error) {
	out, err := command(ctx, "netplan", "get", "ethernets")
	if err != nil {
		return nil, err
	}
	var ethernets map[string]netplanEthernet
	if err := yaml.Unmarshal([]byte(out), &ethernets); err != nil {
		return nil, err
	}
	list := make([]ipDevice, 0, len(ethernets))
	for id, nic := range ethernets {
		name := id
		if nic.SetName != "" {
			name = nic.SetName
		}
		iface, err := net.InterfaceByName(name)
		if err != nil || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		list = append(list, ipDevice{
			ID:      id,
			Name:    name,
			Current: ifaceCurrentAddrs(name),
			IPv4:    nic.family(32),
			IPv6:    nic.family(128),
		})
	}
	return list, nil
}

func (netplanBackend) Try(ctx context.Context, in ipUpdateRequest, addresses []string) (*ipTrial, error) {
	bits := 32
	if in.Family == 6 {
		bits = 128
	}
	disableIPv6 := bits == 128 && in.Enabled != nil && !*in.Enabled

	path, err := netplanCall[string](ctx, "/io/netplan/Netplan", "Config")
	if err != nil {
		return nil, err
	}
	trialStarted := false
	defer func() {
		if !trialStarted {
			_, _ = netplanCall[bool](ctx, path, "Cancel")
		}
	}()
	out, err := netplanCall[string](ctx, path, "Get")
	if err != nil {
		return nil, err
	}
	var config struct {
		Network struct {
			Ethernets map[string]netplanEthernet
		}
	}
	if err := yaml.Unmarshal([]byte(out), &config); err != nil {
		return nil, err
	}
	nic, ok := config.Network.Ethernets[in.Interface]
	if !ok {
		return nil, localize.Error("api.select_a_cable_card_managed_by_netplan")
	}
	family := fmt.Sprint(in.Family)
	updates := map[string]any{"dhcp" + family: in.DHCP}
	remove := map[string]any{}
	old := nic.family(bits)
	if !slices.Equal(old.Addresses, addresses) {
		var values []any
		for _, value := range nic.Addresses {
			addr, err := netip.ParsePrefix(addressText(value))
			if err != nil || addr.Addr().BitLen() != bits {
				values = append(values, value)
			}
		}
		for _, addr := range addresses {
			index := slices.IndexFunc(nic.Addresses, func(value any) bool { return addressText(value) == addr })
			if index >= 0 {
				values = append(values, nic.Addresses[index])
			} else {
				values = append(values, addr)
			}
		}
		remove["addresses"] = nil
		if len(values) > 0 {
			updates["addresses"] = values
		}
	}
	if old.Gateway != in.Gateway {
		var routes []map[string]any
		for _, route := range nic.Routes {
			if defaultRouteFamily(route) != bits {
				routes = append(routes, route)
			}
		}
		if in.Gateway != "" {
			routes = append(routes, map[string]any{"to": "default", "via": in.Gateway})
		}
		remove["routes"], remove["gateway"+family] = nil, nil
		if len(routes) > 0 {
			updates["routes"] = routes
		}
	}
	if bits == 128 {
		if in.Enabled != nil && (disableIPv6 || !*old.Enabled) {
			linkLocal := []string{}
			for _, f := range nic.LinkLocal {
				if f != "ipv6" {
					linkLocal = append(linkLocal, f)
				}
			}
			if !disableIPv6 {
				linkLocal = append(linkLocal, "ipv6")
			}
			remove["link-local"] = nil
			updates["link-local"] = linkLocal
		}
		if in.AcceptRA == nil && nic.AcceptRA != nil {
			remove["accept-ra"] = nil
		} else if in.AcceptRA != nil {
			updates["accept-ra"] = *in.AcceptRA
		}
	}
	key := "ethernets." + strings.ReplaceAll(in.Interface, ".", "\\.") + "="
	for _, patch := range []map[string]any{remove, updates} {
		if len(patch) == 0 {
			continue
		}
		data, err := json.Marshal(patch)
		if err == nil {
			_, err = netplanCall[bool](ctx, path, "Set", "ss", key+string(data), "")
		}
		if err != nil {
			return nil, err
		}
	}
	deadline := time.Now().Add(ipTrySeconds * time.Second)
	if _, err := netplanCall[bool](ctx, path, "Try", "u", fmt.Sprint(ipTrySeconds)); err != nil {
		return nil, err
	}
	trialStarted = true
	return &ipTrial{
		Deadline: deadline,
		expire:   true,
		confirm: func(c context.Context) error {
			_, err := netplanCall[bool](c, path, "Apply")
			return err
		},
		cancel: func(c context.Context) error {
			_, err := netplanCall[bool](c, path, "Cancel")
			return err
		},
	}, nil
}

// ---------------------------------------------------------------------------
// 2. NetworkManager (nmcli) backend — RHEL / Rocky / Alma / Fedora / Debian NM
// ---------------------------------------------------------------------------

type nmcliBackend struct{}

func (nmcliBackend) Name() string   { return "networkmanager" }
func (nmcliBackend) Editable() bool { return true }

func nmDeviceConnection(ctx context.Context, dev string) string {
	out, err := command(ctx, "nmcli", "-t", "-f", "GENERAL.CONNECTION", "device", "show", dev)
	if err == nil {
		for _, line := range strings.Split(out, "\n") {
			if _, val, ok := strings.Cut(line, ":"); ok {
				val = strings.TrimSpace(val)
				if val != "" && val != "--" {
					return val
				}
			}
		}
	}
	out, err = command(ctx, "nmcli", "-t", "-f", "NAME,DEVICE", "connection", "show")
	if err == nil {
		for _, line := range strings.Split(out, "\n") {
			name, d, ok := strings.Cut(line, ":")
			if ok && strings.TrimSpace(d) == dev && strings.TrimSpace(name) != "" {
				return strings.TrimSpace(name)
			}
		}
	}
	return ""
}

func nmReadConnection(ctx context.Context, conName string) (ipFamilySettings, ipFamilySettings) {
	v4 := ipFamilySettings{Addresses: []string{}}
	v6 := ipFamilySettings{Enabled: defaultIPv6Enabled(), Addresses: []string{}}
	if conName == "" {
		return v4, v6
	}
	out, err := command(ctx, "nmcli", "-t", "-f", "ipv4.method,ipv4.addresses,ipv4.gateway,ipv6.method,ipv6.addresses,ipv6.gateway", "connection", "show", conName)
	if err != nil {
		return v4, v6
	}
	return parseNMConnectionFields(out)
}

func parseNMConnectionFields(out string) (ipFamilySettings, ipFamilySettings) {
	v4 := ipFamilySettings{Addresses: []string{}}
	v6 := ipFamilySettings{Enabled: defaultIPv6Enabled(), Addresses: []string{}}
	for _, line := range strings.Split(out, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if val == "" || val == "--" {
			continue
		}
		switch key {
		case "ipv4.method":
			v4.DHCP = val == "auto"
		case "ipv4.addresses":
			for _, part := range strings.Split(val, ",") {
				if p, err := netip.ParsePrefix(strings.TrimSpace(part)); err == nil && p.Addr().Is4() {
					v4.Addresses = append(v4.Addresses, p.String())
				}
			}
		case "ipv4.gateway":
			if a, err := netip.ParseAddr(val); err == nil && a.Is4() {
				v4.Gateway = a.String()
			}
		case "ipv6.method":
			switch val {
			case "disabled", "ignore":
				v6.Enabled = boolPtr(false)
			case "auto", "dhcp":
				v6.DHCP = true
				v6.Enabled = boolPtr(true)
			default:
				v6.Enabled = boolPtr(true)
			}
		case "ipv6.addresses":
			for _, part := range strings.Split(val, ",") {
				if p, err := netip.ParsePrefix(strings.TrimSpace(part)); err == nil && p.Addr().Is6() {
					v6.Addresses = append(v6.Addresses, p.String())
				}
			}
		case "ipv6.gateway":
			if a, err := netip.ParseAddr(val); err == nil && a.Is6() {
				v6.Gateway = a.String()
			}
		}
	}
	return v4, v6
}

func (nmcliBackend) List(ctx context.Context) ([]ipDevice, error) {
	ifaces := listSystemIfaces()
	list := make([]ipDevice, 0, len(ifaces))
	for _, iface := range ifaces {
		conName := nmDeviceConnection(ctx, iface.Name)
		v4, v6 := nmReadConnection(ctx, conName)
		list = append(list, ipDevice{
			ID:      iface.Name,
			Name:    iface.Name,
			Current: ifaceCurrentAddrs(iface.Name),
			IPv4:    v4,
			IPv6:    v6,
		})
	}
	return list, nil
}

func nmApplyFamily(ctx context.Context, conName string, family int, cfg ipFamilySettings) error {
	prefix := "ipv4"
	if family == 6 {
		prefix = "ipv6"
	}
	args := []string{"connection", "modify", conName}
	if family == 6 && cfg.Enabled != nil && !*cfg.Enabled {
		args = append(args, "ipv6.method", "disabled", "ipv6.addresses", "", "ipv6.gateway", "")
	} else {
		method := "manual"
		if cfg.DHCP {
			method = "auto"
		} else if len(cfg.Addresses) == 0 {
			if family == 6 {
				method = "auto"
			} else {
				method = "disabled"
			}
		}
		args = append(args,
			prefix+".method", method,
			prefix+".addresses", strings.Join(cfg.Addresses, ","),
			prefix+".gateway", cfg.Gateway,
		)
	}
	if _, err := command(ctx, "nmcli", args...); err != nil {
		return err
	}
	_, err := command(ctx, "nmcli", "connection", "up", conName)
	return err
}

func (nmcliBackend) Try(ctx context.Context, in ipUpdateRequest, addresses []string) (*ipTrial, error) {
	iface, err := net.InterfaceByName(in.Interface)
	if err != nil || !isManagedPhysicalIface(iface.Name, iface.Flags) {
		return nil, localize.Error("api.network_interface_not_found")
	}

	const service = "org.freedesktop.NetworkManager"
	call := func(ctx context.Context, method string, args ...string) (string, error) {
		return command(ctx, "busctl", append([]string{"--system", "--timeout=15s", "call",
			service, "/org/freedesktop/NetworkManager", service, method}, args...)...)
	}
	out, err := call(ctx, "GetDeviceByIpIface", "s", in.Interface)
	if err != nil {
		return nil, err
	}
	device, err := nmObjectPath(out)
	if err != nil {
		return nil, err
	}
	out, err = call(ctx, "CheckpointCreate", "aouu", "1", device, fmt.Sprint(ipTrySeconds), "2")
	if err != nil {
		return nil, err
	}
	checkpoint, err := nmObjectPath(out)
	if err != nil {
		return nil, err
	}
	cancel := func(ctx context.Context) error {
		out, err := call(ctx, "CheckpointRollback", "o", checkpoint)
		if err != nil {
			return err
		}
		fields := strings.Fields(out)
		if len(fields) != 4 || fields[0] != "a{su}" || fields[1] != "1" || fields[2] != fmt.Sprintf("%q", device) || fields[3] != "0" {
			return fmt.Errorf("NetworkManager 回滚未成功：%s", strings.TrimSpace(out))
		}
		return nil
	}
	trial := &ipTrial{
		Deadline: time.Now().Add(ipTrySeconds * time.Second),
		expire:   true,
		confirm: func(ctx context.Context) error {
			_, err := call(ctx, "CheckpointDestroy", "o", checkpoint)
			return err
		},
		cancel: cancel,
	}
	conName := nmDeviceConnection(ctx, in.Interface)
	if conName == "" {
		conName = in.Interface
		if _, err := command(ctx, "nmcli", "connection", "add", "type", "ethernet", "ifname", in.Interface, "con-name", conName); err != nil {
			return nil, errors.Join(err, cancel(context.WithoutCancel(ctx)))
		}
	}
	target := in.ipFamilySettings
	target.Addresses = addresses
	if err := nmApplyFamily(ctx, conName, in.Family, target); err != nil {
		return nil, errors.Join(err, cancel(context.WithoutCancel(ctx)))
	}
	return trial, nil
}

func nmObjectPath(out string) (string, error) {
	value, ok := strings.CutPrefix(strings.TrimSpace(out), "o ")
	path, err := strconv.Unquote(value)
	if !ok || err != nil || !strings.HasPrefix(path, "/org/freedesktop/NetworkManager/") {
		return "", fmt.Errorf("NetworkManager 返回无效的对象路径：%s", strings.TrimSpace(out))
	}
	return path, nil
}

// ---------------------------------------------------------------------------
// 3. systemd-networkd backend — /etc/systemd/network/*.network
// ---------------------------------------------------------------------------

type networkdBackend struct{}

func (networkdBackend) Name() string   { return "systemd-networkd" }
func (networkdBackend) Editable() bool { return true }

type networkdConfig struct {
	v4 ipFamilySettings
	v6 ipFamilySettings
}

func parseNetworkdINI(content string) (matchName string, cfg networkdConfig) {
	cfg.v4 = ipFamilySettings{Addresses: []string{}}
	cfg.v6 = ipFamilySettings{Enabled: defaultIPv6Enabled(), Addresses: []string{}}
	section := ""
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		switch section {
		case "Match":
			if key == "Name" {
				matchName = val
			}
		case "Network":
			switch key {
			case "DHCP":
				switch strings.ToLower(val) {
				case "yes", "true", "both", "1":
					cfg.v4.DHCP, cfg.v6.DHCP = true, true
				case "ipv4":
					cfg.v4.DHCP, cfg.v6.DHCP = true, false
				case "ipv6":
					cfg.v4.DHCP, cfg.v6.DHCP = false, true
				default:
					cfg.v4.DHCP, cfg.v6.DHCP = false, false
				}
			case "Address":
				if p, err := netip.ParsePrefix(val); err == nil {
					if p.Addr().Is4() {
						cfg.v4.Addresses = append(cfg.v4.Addresses, p.String())
					} else if p.Addr().Is6() {
						cfg.v6.Addresses = append(cfg.v6.Addresses, p.String())
					}
				}
			case "Gateway":
				if a, err := netip.ParseAddr(val); err == nil {
					if a.Is4() {
						cfg.v4.Gateway = a.String()
					} else if a.Is6() {
						cfg.v6.Gateway = a.String()
					}
				}
			case "IPv6AcceptRA":
				v := strings.EqualFold(val, "yes") || strings.EqualFold(val, "true")
				cfg.v6.AcceptRA = &v
			case "LinkLocalAddressing":
				if strings.EqualFold(val, "no") || strings.EqualFold(val, "ipv4") {
					cfg.v6.Enabled = boolPtr(false)
				}
			}
		case "Address":
			if key == "Address" {
				if p, err := netip.ParsePrefix(val); err == nil {
					if p.Addr().Is4() {
						cfg.v4.Addresses = append(cfg.v4.Addresses, p.String())
					} else if p.Addr().Is6() {
						cfg.v6.Addresses = append(cfg.v6.Addresses, p.String())
					}
				}
			}
		case "Route":
			if key == "Gateway" {
				if a, err := netip.ParseAddr(val); err == nil {
					if a.Is4() && cfg.v4.Gateway == "" {
						cfg.v4.Gateway = a.String()
					} else if a.Is6() && cfg.v6.Gateway == "" {
						cfg.v6.Gateway = a.String()
					}
				}
			}
		}
	}
	return matchName, cfg
}

func networkdFile(ctx context.Context, iface string) (fileBackup, bool) {
	out, err := command(ctx, "env", "LC_ALL=C", "SYSTEMD_COLORS=0", "networkctl", "--no-pager", "status", iface)
	if err != nil {
		return fileBackup{}, false
	}
	for line := range strings.SplitSeq(out, "\n") {
		label, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || label != "Network File" {
			continue
		}
		path := strings.TrimSpace(value)
		backup, err := captureFileBackup(path)
		if err != nil {
			return fileBackup{}, false
		}
		editable := filepath.Dir(path) == "/etc/systemd/network"
		for _, dir := range []string{"/etc/systemd/network", "/run/systemd/network", "/usr/local/lib/systemd/network", "/usr/lib/systemd/network", "/lib/systemd/network"} {
			files, _ := filepath.Glob(filepath.Join(dir, filepath.Base(path)+".d", "*.conf"))
			if len(files) != 0 {
				editable = false
			}
		}
		return backup, editable
	}
	return fileBackup{}, false
}

var errNetworkdReadonly = errors.New("此网卡的 systemd-networkd 配置涉及共享配置、路由段或覆盖文件，请在系统中编辑")

func updateNetworkdINI(content, iface string, family int, target ipFamilySettings) (string, error) {
	_, current := parseNetworkdINI(content)
	var out []string
	var section string
	networkEnd := -1
	matches, networks := 0, 0
	ipv4LinkLocal := false
	for _, raw := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			if section == "[Network]" {
				networkEnd = len(out)
			}
			section = line
			switch section {
			case "[Network]":
				networks++
			case "[Address]", "[Route]":
				return "", errNetworkdReadonly
			}
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if ok && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, ";") {
			if strings.HasSuffix(line, "\\") {
				return "", errNetworkdReadonly
			}
			if section == "[Match]" && key == "Name" {
				matches++
				if value != iface {
					return "", errNetworkdReadonly
				}
			}
			if section == "[Network]" {
				switch key {
				case "DHCP":
					switch strings.ToLower(value) {
					case "1", "0", "yes", "no", "true", "false", "both", "ipv4", "ipv6", "":
					default:
						return "", errNetworkdReadonly
					}
					continue
				case "Address", "Gateway":
					ip := netip.Addr{}
					if key == "Address" {
						prefix, _ := netip.ParsePrefix(value)
						ip = prefix.Addr()
					} else {
						ip, _ = netip.ParseAddr(value)
					}
					if !ip.IsValid() {
						return "", errNetworkdReadonly
					}
					if ip.Is4() == (family == 4) {
						continue
					}
				case "IPv6AcceptRA":
					if family == 6 {
						continue
					}
				case "LinkLocalAddressing":
					if family == 6 {
						switch strings.ToLower(value) {
						case "yes", "true", "1", "ipv4":
							ipv4LinkLocal = true
						case "no", "false", "0", "ipv6", "":
							ipv4LinkLocal = false
						default:
							return "", errNetworkdReadonly
						}
						continue
					}
				}
			}
		}
		out = append(out, raw)
	}
	if matches != 1 || networks != 1 {
		return "", errNetworkdReadonly
	}
	if networkEnd < 0 {
		networkEnd = len(out)
	}
	if family == 4 {
		current.v4.DHCP = target.DHCP
	} else {
		current.v6.DHCP = target.DHCP
	}
	added := []string{"DHCP=no"}
	switch {
	case current.v4.DHCP && current.v6.DHCP:
		added[0] = "DHCP=yes"
	case current.v4.DHCP:
		added[0] = "DHCP=ipv4"
	case current.v6.DHCP:
		added[0] = "DHCP=ipv6"
	}
	if family == 6 {
		ipv6LinkLocal := target.Enabled == nil || *target.Enabled
		value := "no"
		switch {
		case ipv4LinkLocal && ipv6LinkLocal:
			value = "yes"
		case ipv4LinkLocal:
			value = "ipv4"
		case ipv6LinkLocal:
			value = "ipv6"
		}
		added = append(added, "LinkLocalAddressing="+value)
		if target.AcceptRA != nil {
			value := "no"
			if *target.AcceptRA {
				value = "yes"
			}
			added = append(added, "IPv6AcceptRA="+value)
		}
	}
	for _, addr := range target.Addresses {
		added = append(added, "Address="+addr)
	}
	if target.Gateway != "" {
		added = append(added, "Gateway="+target.Gateway)
	}
	return strings.Join(slices.Insert(out, networkEnd, added...), "\n") + "\n", nil
}

func (networkdBackend) List(ctx context.Context) ([]ipDevice, error) {
	list, err := (readonlyBackend{}).List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		iface := &list[i]
		backup, editable := networkdFile(ctx, iface.Name)
		if len(backup.content) > 0 {
			_, cfg := parseNetworkdINI(string(backup.content))
			if _, err := updateNetworkdINI(string(backup.content), iface.Name, 4, cfg.v4); err != nil {
				editable = false
			}
			if _, err := updateNetworkdINI(string(backup.content), iface.Name, 6, cfg.v6); err != nil {
				editable = false
			}
			if editable {
				iface.IPv4, iface.IPv6 = cfg.v4, cfg.v6
			}
		}
		iface.ReadOnly = !editable
	}
	return list, nil
}

func (networkdBackend) Try(ctx context.Context, in ipUpdateRequest, addresses []string) (*ipTrial, error) {
	iface, err := net.InterfaceByName(in.Interface)
	if err != nil || !isManagedPhysicalIface(iface.Name, iface.Flags) {
		return nil, localize.Error("api.network_interface_not_found")
	}
	backup, editable := networkdFile(ctx, iface.Name)
	if !editable {
		return nil, errNetworkdReadonly
	}
	in.Addresses = addresses
	next, err := updateNetworkdINI(string(backup.content), iface.Name, in.Family, in.ipFamilySettings)
	if err != nil {
		return nil, err
	}
	return startIPFileTrial(ctx, backup, []byte(next), "networkd", in, "", "")
}

// ---------------------------------------------------------------------------
// 4. ifupdown backend — Debian classic /etc/network/interfaces & interfaces.d
// ---------------------------------------------------------------------------

type ifupdownBackend struct{}

func (ifupdownBackend) Name() string   { return "ifupdown" }
func (ifupdownBackend) Editable() bool { return true }

type ifupdownIfaceConfig struct {
	v4 ipFamilySettings
	v6 ipFamilySettings
}

func netmaskToPrefixLen(mask string) (int, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(mask))
	if err != nil || !addr.Is4() {
		return 0, false
	}
	b := addr.As4()
	m := net.IPv4Mask(b[0], b[1], b[2], b[3])
	ones, bits := m.Size()
	if bits != 32 {
		return 0, false
	}
	return ones, true
}

var ifupdownSourceName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func collectIfupdownFiles(root string) ([]string, error) {
	var files []string
	active := map[string]bool{}
	var visit func(string) error
	visit = func(file string) error {
		real, err := filepath.EvalSymlinks(file)
		if err != nil {
			return err
		}
		if active[real] {
			return fmt.Errorf("ifupdown 配置循环引用 %s", file)
		}
		active[real] = true
		defer delete(active, real)
		info, err := os.Stat(real)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("无法读取 ifupdown 配置 %s", file)
		}
		raw, err := os.ReadFile(real)
		if err != nil {
			return err
		}
		files = append(files, file)
		for line := range strings.SplitSeq(strings.ReplaceAll(string(raw), "\\\n", ""), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 0 || (fields[0] != "source" && fields[0] != "source-directory") {
				continue
			}
			if len(fields) != 2 || strings.ContainsAny(fields[1], `"'~{}$\`) {
				return fmt.Errorf("无法确认 %s 的 ifupdown 引用配置", file)
			}
			pattern := fields[1]
			if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(filepath.Dir(file), pattern)
			}
			pattern = filepath.Clean(pattern)
			matches, err := filepath.Glob(pattern)
			if err != nil {
				return err
			}
			for _, match := range matches {
				// shell 通配符不匹配隐藏文件，除非模式显式包含点。
				parts, paths := strings.Split(pattern, "/"), strings.Split(match, "/")
				hidden := false
				for i, part := range paths {
					if strings.HasPrefix(part, ".") && !strings.HasPrefix(parts[i], ".") {
						hidden = true
						break
					}
				}
				if hidden {
					continue
				}
				if fields[0] == "source" {
					if err := visit(match); err != nil {
						return err
					}
					continue
				}
				entries, err := os.ReadDir(match)
				if err != nil {
					return err
				}
				for _, entry := range entries {
					if !entry.IsDir() && ifupdownSourceName.MatchString(entry.Name()) {
						if err := visit(filepath.Join(match, entry.Name())); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	}
	err := visit(root)
	return files, err
}

func parseIfupdownFile(content string, out map[string]*ifupdownIfaceConfig) {
	var curIface string
	var curFamily string // "inet" or "inet6"
	var pendingAddr string
	var pendingMask string

	flushAddr := func() {
		if curIface == "" || pendingAddr == "" {
			pendingAddr, pendingMask = "", ""
			return
		}
		cfg := out[curIface]
		if curFamily == "inet" {
			if p, err := netip.ParsePrefix(pendingAddr); err == nil && p.Addr().Is4() {
				cfg.v4.Addresses = append(cfg.v4.Addresses, p.String())
			} else if a, err := netip.ParseAddr(pendingAddr); err == nil && a.Is4() {
				ones := 24
				if pendingMask != "" {
					if n, ok := netmaskToPrefixLen(pendingMask); ok {
						ones = n
					}
				}
				cfg.v4.Addresses = append(cfg.v4.Addresses, netip.PrefixFrom(a, ones).String())
			}
		} else if curFamily == "inet6" {
			if p, err := netip.ParsePrefix(pendingAddr); err == nil && p.Addr().Is6() {
				cfg.v6.Addresses = append(cfg.v6.Addresses, p.String())
			} else if a, err := netip.ParseAddr(pendingAddr); err == nil && a.Is6() {
				ones := 64
				if pendingMask != "" {
					var n int
					if _, err := fmt.Sscanf(pendingMask, "%d", &n); err == nil && n >= 0 && n <= 128 {
						ones = n
					}
				}
				cfg.v6.Addresses = append(cfg.v6.Addresses, netip.PrefixFrom(a, ones).String())
			}
		}
		pendingAddr, pendingMask = "", ""
	}

	for _, rawLine := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		isIndented := len(rawLine) > 0 && (rawLine[0] == ' ' || rawLine[0] == '\t')
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		if !isIndented {
			flushAddr()
			curIface, curFamily = "", ""
			if fields[0] == "iface" && len(fields) >= 4 && (fields[2] == "inet" || fields[2] == "inet6") {
				curIface = fields[1]
				curFamily = fields[2]
				method := fields[3]
				cfg, ok := out[curIface]
				if !ok {
					cfg = &ifupdownIfaceConfig{
						v4: ipFamilySettings{Addresses: []string{}},
						v6: ipFamilySettings{Enabled: defaultIPv6Enabled(), Addresses: []string{}},
					}
					out[curIface] = cfg
				}
				if curFamily == "inet" {
					cfg.v4.DHCP = method == "dhcp"
				} else {
					cfg.v6.DHCP = method == "dhcp"
					if method == "manual" {
						cfg.v6.Enabled = boolPtr(false)
					} else {
						cfg.v6.Enabled = boolPtr(true)
					}
				}
			}
			continue
		}
		if curIface == "" {
			continue
		}
		cfg := out[curIface]
		key := strings.ToLower(fields[0])
		val := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
		switch key {
		case "address":
			if pendingAddr != "" {
				flushAddr()
			}
			pendingAddr = val
		case "netmask":
			pendingMask = val
		case "gateway":
			if a, err := netip.ParseAddr(val); err == nil {
				if curFamily == "inet" && a.Is4() {
					cfg.v4.Gateway = a.String()
				} else if curFamily == "inet6" && a.Is6() {
					cfg.v6.Gateway = a.String()
				}
			}
		case "accept_ra":
			if curFamily == "inet6" {
				v := val != "0" && !strings.EqualFold(val, "no") && !strings.EqualFold(val, "false")
				cfg.v6.AcceptRA = &v
			}
		}
	}
	flushAddr()
}

func renderIfupdownStanza(iface string, family int, cfg ipFamilySettings) string {
	var b strings.Builder
	if family == 4 {
		if cfg.DHCP {
			fmt.Fprintf(&b, "iface %s inet dhcp\n", iface)
		} else if len(cfg.Addresses) > 0 {
			fmt.Fprintf(&b, "iface %s inet static\n", iface)
			for _, addr := range cfg.Addresses {
				fmt.Fprintf(&b, "    address %s\n", addr)
			}
			if cfg.Gateway != "" {
				fmt.Fprintf(&b, "    gateway %s\n", cfg.Gateway)
			}
		} else {
			fmt.Fprintf(&b, "iface %s inet manual\n", iface)
		}
		return b.String()
	}

	// IPv6
	if cfg.Enabled != nil && !*cfg.Enabled {
		fmt.Fprintf(&b, "iface %s inet6 manual\n", iface)
		fmt.Fprintf(&b, "    pre-up sysctl -w net.ipv6.conf.%s.disable_ipv6=1 >/dev/null 2>&1 || true\n", iface)
		return b.String()
	}
	if cfg.DHCP {
		fmt.Fprintf(&b, "iface %s inet6 dhcp\n", iface)
	} else if len(cfg.Addresses) > 0 {
		fmt.Fprintf(&b, "iface %s inet6 static\n", iface)
		for _, addr := range cfg.Addresses {
			fmt.Fprintf(&b, "    address %s\n", addr)
		}
		if cfg.Gateway != "" {
			fmt.Fprintf(&b, "    gateway %s\n", cfg.Gateway)
		}
	} else {
		fmt.Fprintf(&b, "iface %s inet6 auto\n", iface)
	}
	if cfg.AcceptRA != nil {
		if *cfg.AcceptRA {
			b.WriteString("    accept_ra 1\n")
		} else {
			b.WriteString("    accept_ra 0\n")
		}
	}
	return b.String()
}

func updateIfupdownContent(raw, iface string, family int, cfg ipFamilySettings) string {
	targetFamily := "inet"
	if family == 6 {
		targetFamily = "inet6"
	}
	newStanza := strings.TrimRight(renderIfupdownStanza(iface, family, cfg), "\n")
	lines := strings.Split(raw, "\n")
	var out []string
	replaced := false
	hasAuto := false
	inTarget := false
	disableHook := fmt.Sprintf("pre-up sysctl -w net.ipv6.conf.%s.disable_ipv6=1 >/dev/null 2>&1 || true", iface)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			out = append(out, line)
			continue
		}
		key := fields[0]
		if key == "iface" || key == "mapping" || key == "source" || key == "source-directory" ||
			key == "auto" || strings.HasPrefix(key, "allow-") {
			inTarget = key == "iface" && len(fields) >= 4 && fields[1] == iface && fields[2] == targetFamily
			if (key == "auto" || key == "allow-hotplug") && slices.Contains(fields[1:], iface) {
				hasAuto = true
			}
			if inTarget {
				out = append(out, newStanza)
				replaced = true
				continue
			}
		}
		if inTarget && (key == "address" || key == "netmask" || key == "gateway" ||
			(family == 6 && (key == "accept_ra" || trimmed == disableHook))) {
			continue
		}
		out = append(out, line)
	}

	if !replaced {
		if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
			out = append(out, "")
		}
		if !hasAuto {
			out = append(out, "auto "+iface)
		}
		out = append(out, newStanza)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}

func (ifupdownBackend) List(ctx context.Context) ([]ipDevice, error) {
	files, err := collectIfupdownFiles("/etc/network/interfaces")
	if err != nil {
		list, listErr := (readonlyBackend{}).List(ctx)
		for i := range list {
			list[i].ReadOnly = true
		}
		return list, listErr
	}
	parsed := map[string]*ifupdownIfaceConfig{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		parseIfupdownFile(string(raw), parsed)
	}
	ifaces := listSystemIfaces()
	gateways := readProcDefaultIPv4Gateways()
	list := make([]ipDevice, 0, len(ifaces))
	for _, iface := range ifaces {
		var v4, v6 ipFamilySettings
		if cfg, ok := parsed[iface.Name]; ok {
			v4, v6 = cfg.v4, cfg.v6
		} else {
			v4 = ipFamilySettings{Addresses: []string{}, Gateway: gateways[iface.Name]}
			v6 = ipFamilySettings{Enabled: defaultIPv6Enabled(), Addresses: []string{}}
		}
		list = append(list, ipDevice{
			ID:      iface.Name,
			Name:    iface.Name,
			Current: ifaceCurrentAddrs(iface.Name),
			IPv4:    v4,
			IPv6:    v6,
		})
	}
	return list, nil
}

func (ifupdownBackend) Try(ctx context.Context, in ipUpdateRequest, addresses []string) (*ipTrial, error) {
	if _, err := net.InterfaceByName(in.Interface); err != nil {
		return nil, localize.Error("api.network_interface_not_found")
	}
	targetFile := "/etc/network/interfaces"
	targetFamily := "inet"
	if in.Family == 6 {
		targetFamily = "inet6"
	}
	matches := 0
	files, err := collectIfupdownFiles("/etc/network/interfaces")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 0 && fields[0] == "iface" && strings.HasSuffix(strings.TrimSpace(line), "\\") {
				return nil, fmt.Errorf("请先将 %s 中跨行的 iface 声明合并为一行", f)
			}
			if len(fields) >= 4 && fields[0] == "iface" && fields[1] == in.Interface && fields[2] == targetFamily {
				matches++
				targetFile = f
			}
		}
	}
	if matches > 1 {
		return nil, errors.New("网卡在 ifupdown 中有重复的地址族配置，请通过系统配置修改")
	}
	backup, err := captureFileBackup(targetFile)
	if err != nil {
		return nil, err
	}
	updated := in.ipFamilySettings
	updated.Addresses = addresses
	newContent := updateIfupdownContent(string(backup.content), in.Interface, in.Family, updated)
	var previousIPv6, nextIPv6 string
	if in.Family == 6 {
		raw, err := os.ReadFile(filepath.Join("/proc/sys/net/ipv6/conf", in.Interface, "disable_ipv6"))
		if err != nil {
			return nil, err
		}
		previousIPv6, nextIPv6 = strings.TrimSpace(string(raw)), "0"
		if in.Enabled != nil && !*in.Enabled {
			nextIPv6 = "1"
		}
	}
	trial, err := startIPFileTrial(ctx, backup, []byte(newContent), "ifupdown", in, previousIPv6, nextIPv6)
	if err != nil || in.DHCP || len(addresses) == 0 {
		return trial, err
	}
	active := ifaceCurrentAddrs(in.Interface)
	for _, address := range addresses {
		if !slices.Contains(active, address) {
			return nil, errors.Join(fmt.Errorf("网卡未应用地址 %s", address), trial.cancel(ctx))
		}
	}
	if in.Gateway != "" {
		routes, err := command(ctx, "ip", "-"+strconv.Itoa(in.Family), "route", "show", "default", "dev", in.Interface)
		if err != nil || !slices.Contains(strings.Fields(routes), in.Gateway) {
			return nil, errors.Join(fmt.Errorf("网卡未应用默认网关 %s", in.Gateway), err, trial.cancel(ctx))
		}
	}
	return trial, nil
}

// ---------------------------------------------------------------------------
// 5. Read-only fallback backend — always displays system NICs & current IPs
// ---------------------------------------------------------------------------

type readonlyBackend struct{}

func (readonlyBackend) Name() string   { return "readonly" }
func (readonlyBackend) Editable() bool { return false }

func (readonlyBackend) List(_ context.Context) ([]ipDevice, error) {
	ifaces := listSystemIfaces()
	gateways := readProcDefaultIPv4Gateways()
	list := make([]ipDevice, 0, len(ifaces))
	for _, iface := range ifaces {
		current := ifaceCurrentAddrs(iface.Name)
		v4Addrs := []string{}
		v6Addrs := []string{}
		for _, raw := range current {
			if p, err := netip.ParsePrefix(raw); err == nil {
				if p.Addr().Is4() {
					v4Addrs = append(v4Addrs, p.String())
				} else if p.Addr().Is6() && !p.Addr().IsLinkLocalUnicast() {
					v6Addrs = append(v6Addrs, p.String())
				}
			}
		}
		list = append(list, ipDevice{
			ID:      iface.Name,
			Name:    iface.Name,
			Current: current,
			IPv4:    ipFamilySettings{Addresses: v4Addrs, Gateway: gateways[iface.Name]},
			IPv6:    ipFamilySettings{Enabled: defaultIPv6Enabled(), Addresses: v6Addrs},
		})
	}
	return list, nil
}

func (readonlyBackend) Try(_ context.Context, _ ipUpdateRequest, _ []string) (*ipTrial, error) {
	return nil, localize.Error("error.ip_backend_readonly")
}
