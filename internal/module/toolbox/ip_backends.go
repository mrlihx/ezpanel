package toolbox

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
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
	existed bool
	content []byte
	mode    os.FileMode
}

func captureFileBackup(path string) (fileBackup, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return fileBackup{path: path, existed: false, mode: 0o644}, nil
	}
	if err != nil {
		return fileBackup{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fileBackup{}, err
	}
	return fileBackup{path: path, existed: true, content: data, mode: info.Mode().Perm()}, nil
}

func (b fileBackup) restore() error {
	if !b.existed {
		if err := os.Remove(b.path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return os.WriteFile(b.path, b.content, b.mode)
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

type nmSnapshot struct {
	conName string
	v4      ipFamilySettings
	v6      ipFamilySettings
}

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
	if _, err := net.InterfaceByName(in.Interface); err != nil {
		return nil, localize.Error("api.network_interface_not_found")
	}
	conName := nmDeviceConnection(ctx, in.Interface)
	created := false
	if conName == "" {
		conName = in.Interface
		if _, err := command(ctx, "nmcli", "connection", "add", "type", "ethernet", "ifname", in.Interface, "con-name", conName); err != nil {
			return nil, err
		}
		created = true
	}
	oldV4, oldV6 := nmReadConnection(ctx, conName)
	snap := nmSnapshot{conName: conName, v4: oldV4, v6: oldV6}

	target := in.ipFamilySettings
	target.Addresses = addresses
	if err := nmApplyFamily(ctx, conName, in.Family, target); err != nil {
		return nil, err
	}
	return &ipTrial{
		Deadline: time.Now().Add(ipTrySeconds * time.Second),
		confirm:  func(context.Context) error { return nil },
		cancel: func(c context.Context) error {
			if created {
				_, err := command(c, "nmcli", "connection", "delete", snap.conName)
				return err
			}
			if in.Family == 4 {
				return nmApplyFamily(c, snap.conName, 4, snap.v4)
			}
			return nmApplyFamily(c, snap.conName, 6, snap.v6)
		},
	}, nil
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
				case "yes", "true", "both":
					cfg.v4.DHCP, cfg.v6.DHCP = true, true
				case "ipv4":
					cfg.v4.DHCP = true
				case "ipv6":
					cfg.v6.DHCP = true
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

func renderNetworkdINI(iface string, v4, v6 ipFamilySettings) string {
	var b strings.Builder
	b.WriteString("# Managed by EzPanel\n[Match]\n")
	fmt.Fprintf(&b, "Name=%s\n\n[Network]\n", iface)

	v6Disabled := v6.Enabled != nil && !*v6.Enabled
	switch {
	case v4.DHCP && !v6Disabled && v6.DHCP:
		b.WriteString("DHCP=yes\n")
	case v4.DHCP:
		b.WriteString("DHCP=ipv4\n")
	case !v6Disabled && v6.DHCP:
		b.WriteString("DHCP=ipv6\n")
	default:
		b.WriteString("DHCP=no\n")
	}

	if v6Disabled {
		b.WriteString("LinkLocalAddressing=ipv4\nIPv6AcceptRA=no\n")
	} else if v6.AcceptRA != nil {
		if *v6.AcceptRA {
			b.WriteString("IPv6AcceptRA=yes\n")
		} else {
			b.WriteString("IPv6AcceptRA=no\n")
		}
	}

	for _, addr := range v4.Addresses {
		fmt.Fprintf(&b, "Address=%s\n", addr)
	}
	if !v6Disabled {
		for _, addr := range v6.Addresses {
			fmt.Fprintf(&b, "Address=%s\n", addr)
		}
	}
	if v4.Gateway != "" {
		fmt.Fprintf(&b, "Gateway=%s\n", v4.Gateway)
	}
	if !v6Disabled && v6.Gateway != "" {
		fmt.Fprintf(&b, "Gateway=%s\n", v6.Gateway)
	}
	return b.String()
}

func loadAllNetworkdConfigs() map[string]networkdConfig {
	configs := map[string]networkdConfig{}
	files, _ := filepath.Glob("/etc/systemd/network/*.network")
	slices.Sort(files)
	// systemd-networkd matches lexicographically first; earlier files take precedence.
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		name, cfg := parseNetworkdINI(string(raw))
		if name == "" || strings.ContainsAny(name, "*?") {
			continue
		}
		if _, exists := configs[name]; !exists {
			configs[name] = cfg
		}
	}
	return configs
}

func (networkdBackend) List(_ context.Context) ([]ipDevice, error) {
	configs := loadAllNetworkdConfigs()
	ifaces := listSystemIfaces()
	list := make([]ipDevice, 0, len(ifaces))
	for _, iface := range ifaces {
		cfg, ok := configs[iface.Name]
		if !ok {
			cfg = networkdConfig{
				v4: ipFamilySettings{Addresses: []string{}},
				v6: ipFamilySettings{Enabled: defaultIPv6Enabled(), Addresses: []string{}},
			}
		}
		list = append(list, ipDevice{
			ID:      iface.Name,
			Name:    iface.Name,
			Current: ifaceCurrentAddrs(iface.Name),
			IPv4:    cfg.v4,
			IPv6:    cfg.v6,
		})
	}
	return list, nil
}

func (networkdBackend) Try(ctx context.Context, in ipUpdateRequest, addresses []string) (*ipTrial, error) {
	if _, err := net.InterfaceByName(in.Interface); err != nil {
		return nil, localize.Error("api.network_interface_not_found")
	}
	configs := loadAllNetworkdConfigs()
	cfg := configs[in.Interface]
	if cfg.v4.Addresses == nil {
		cfg.v4.Addresses = []string{}
	}
	if cfg.v6.Addresses == nil {
		cfg.v6.Addresses = []string{}
		cfg.v6.Enabled = defaultIPv6Enabled()
	}
	updated := in.ipFamilySettings
	updated.Addresses = addresses
	if in.Family == 4 {
		cfg.v4 = updated
	} else {
		cfg.v6 = updated
	}

	targetPath := filepath.Join("/etc/systemd/network", "10-ezpanel-"+in.Interface+".network")
	backup, err := captureFileBackup(targetPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll("/etc/systemd/network", 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(targetPath, []byte(renderNetworkdINI(in.Interface, cfg.v4, cfg.v6)), 0o644); err != nil {
		return nil, err
	}
	apply := func(c context.Context) error {
		if _, err := command(c, "networkctl", "reload"); err != nil {
			return err
		}
		_, err := command(c, "networkctl", "reconfigure", in.Interface)
		return err
	}
	if err := apply(ctx); err != nil {
		_ = backup.restore()
		_ = apply(ctx)
		return nil, err
	}
	return &ipTrial{
		Deadline: time.Now().Add(ipTrySeconds * time.Second),
		confirm:  func(context.Context) error { return nil },
		cancel: func(c context.Context) error {
			if err := backup.restore(); err != nil {
				return err
			}
			return apply(c)
		},
	}, nil
}

// ---------------------------------------------------------------------------
// 4. ifupdown backend — Debian classic /etc/network/interfaces & interfaces.d
// ---------------------------------------------------------------------------

type ifupdownBackend struct{}

func (ifupdownBackend) Name() string   { return "ifupdown" }
func (ifupdownBackend) Editable() bool { return true }

type ifupdownIfaceConfig struct {
	v4     ipFamilySettings
	v6     ipFamilySettings
	fileV4 string
	fileV6 string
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

func collectIfupdownFiles(root string) []string {
	files := []string{root}
	raw, err := os.ReadFile(root)
	if err != nil {
		return files
	}
	seen := map[string]bool{root: true}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "source":
			pattern := fields[1]
			if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(filepath.Dir(root), pattern)
			}
			matches, _ := filepath.Glob(pattern)
			slices.Sort(matches)
			for _, m := range matches {
				if !seen[m] {
					seen[m] = true
					files = append(files, m)
				}
			}
		case "source-directory":
			dir := fields[1]
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(filepath.Dir(root), dir)
			}
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				p := filepath.Join(dir, e.Name())
				if !seen[p] {
					seen[p] = true
					files = append(files, p)
				}
			}
		}
	}
	return files
}

func parseIfupdownFile(path, content string, out map[string]*ifupdownIfaceConfig) {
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
					cfg.fileV4 = path
					cfg.v4.DHCP = method == "dhcp"
				} else {
					cfg.fileV6 = path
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
	skipping := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		isIndented := len(line) > 0 && (line[0] == ' ' || line[0] == '\t')

		if skipping {
			if isIndented || trimmed == "" {
				continue
			}
			skipping = false
		}

		if !isIndented && trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			fields := strings.Fields(trimmed)
			if len(fields) >= 2 && (fields[0] == "auto" || fields[0] == "allow-hotplug") {
				if slices.Contains(fields[1:], iface) {
					hasAuto = true
				}
			}
			if len(fields) >= 4 && fields[0] == "iface" && fields[1] == iface && fields[2] == targetFamily {
				if !replaced {
					out = append(out, newStanza)
					replaced = true
				}
				skipping = true
				continue
			}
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

func (ifupdownBackend) List(_ context.Context) ([]ipDevice, error) {
	parsed := map[string]*ifupdownIfaceConfig{}
	for _, f := range collectIfupdownFiles("/etc/network/interfaces") {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		parseIfupdownFile(f, string(raw), parsed)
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

func applyIfupdownInterface(ctx context.Context, iface string, family int, disableIPv6 bool) error {
	if family == 6 {
		val := "0"
		if disableIPv6 {
			val = "1"
		}
		_, _ = command(ctx, "sysctl", "-w", fmt.Sprintf("net.ipv6.conf.%s.disable_ipv6=%s", iface, val))
	}
	if _, err := executor.LookPath("ifreload"); err == nil {
		_, err = command(ctx, "ifreload", "-a")
		return err
	}
	if _, err := executor.LookPath("ifup"); err == nil {
		_, _ = command(ctx, "ifdown", "--force", iface)
		if _, err := command(ctx, "ifup", iface); err == nil {
			return nil
		}
	}
	_, err := command(ctx, "systemctl", "restart", "networking")
	return err
}

func (ifupdownBackend) Try(ctx context.Context, in ipUpdateRequest, addresses []string) (*ipTrial, error) {
	if _, err := net.InterfaceByName(in.Interface); err != nil {
		return nil, localize.Error("api.network_interface_not_found")
	}
	parsed := map[string]*ifupdownIfaceConfig{}
	for _, f := range collectIfupdownFiles("/etc/network/interfaces") {
		if raw, err := os.ReadFile(f); err == nil {
			parseIfupdownFile(f, string(raw), parsed)
		}
	}
	targetFile := "/etc/network/interfaces"
	if cfg, ok := parsed[in.Interface]; ok {
		if in.Family == 4 && cfg.fileV4 != "" {
			targetFile = cfg.fileV4
		} else if in.Family == 6 && cfg.fileV6 != "" {
			targetFile = cfg.fileV6
		}
	}
	backup, err := captureFileBackup(targetFile)
	if err != nil {
		return nil, err
	}
	updated := in.ipFamilySettings
	updated.Addresses = addresses
	newContent := updateIfupdownContent(string(backup.content), in.Interface, in.Family, updated)
	if err := os.WriteFile(targetFile, []byte(newContent), backup.mode); err != nil {
		return nil, err
	}
	disableIPv6 := in.Family == 6 && in.Enabled != nil && !*in.Enabled
	if err := applyIfupdownInterface(ctx, in.Interface, in.Family, disableIPv6); err != nil {
		_ = backup.restore()
		_ = applyIfupdownInterface(ctx, in.Interface, in.Family, false)
		return nil, err
	}
	return &ipTrial{
		Deadline: time.Now().Add(ipTrySeconds * time.Second),
		confirm:  func(context.Context) error { return nil },
		cancel: func(c context.Context) error {
			if err := backup.restore(); err != nil {
				return err
			}
			return applyIfupdownInterface(c, in.Interface, in.Family, false)
		},
	}, nil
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
