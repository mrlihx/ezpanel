package toolbox

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIsManagedPhysicalIface(t *testing.T) {
	cases := []struct {
		name  string
		flags net.Flags
		want  bool
	}{
		{"ens18", net.FlagUp, true},
		{"eth0", net.FlagUp, true},
		{"enp3s0", net.FlagUp, true},
		{"lo", net.FlagLoopback | net.FlagUp, false},
		{"docker0", net.FlagUp, false},
		{"br-1234567890ab", net.FlagUp, false},
		{"veth1234", net.FlagUp, false},
		{"virbr0", net.FlagUp, false},
		{"wg0", net.FlagUp, false},
		{"tailscale0", net.FlagUp, false},
	}
	for _, tc := range cases {
		if got := isManagedPhysicalIface(tc.name, tc.flags); got != tc.want {
			t.Errorf("isManagedPhysicalIface(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestIfupdownParseAndUpdate(t *testing.T) {
	raw := `# interfaces(5) file used by ifup(8) and ifdown(8)
auto lo
iface lo inet loopback

allow-hotplug ens18
iface ens18 inet static
    address 192.168.10.97
    netmask 255.255.255.0
    gateway 192.168.10.1

iface ens18 inet6 static
    address 2001:db8::10/64
    gateway 2001:db8::1
    accept_ra 0
`
	parsed := map[string]*ifupdownIfaceConfig{}
	parseIfupdownFile(raw, parsed)

	cfg, ok := parsed["ens18"]
	if !ok {
		t.Fatalf("expected ens18 to be parsed")
	}
	if cfg.v4.DHCP {
		t.Errorf("expected ipv4 dhcp=false")
	}
	if len(cfg.v4.Addresses) != 1 || cfg.v4.Addresses[0] != "192.168.10.97/24" {
		t.Errorf("unexpected ipv4 addresses: %v", cfg.v4.Addresses)
	}
	if cfg.v4.Gateway != "192.168.10.1" {
		t.Errorf("unexpected ipv4 gateway: %q", cfg.v4.Gateway)
	}
	if len(cfg.v6.Addresses) != 1 || cfg.v6.Addresses[0] != "2001:db8::10/64" {
		t.Errorf("unexpected ipv6 addresses: %v", cfg.v6.Addresses)
	}
	if cfg.v6.AcceptRA == nil || *cfg.v6.AcceptRA {
		t.Errorf("expected ipv6 acceptRA=false")
	}

	// Update IPv4 in-place to a new static IP, verify lo and inet6 are untouched
	old := strings.Replace(raw, "    gateway 192.168.10.1", "    gateway 192.168.10.1\n    dns-nameservers 9.9.9.9\n    mtu 1400\n    post-up /usr/local/bin/site-hook", 1)
	updated := updateIfupdownContent(old, "ens18", 4, ipFamilySettings{
		DHCP:      false,
		Addresses: []string{"192.168.10.98/24"},
		Gateway:   "192.168.10.1",
	})
	if !strings.Contains(updated, "iface lo inet loopback") {
		t.Errorf("loopback stanza lost:\n%s", updated)
	}
	if !strings.Contains(updated, "address 192.168.10.98/24") {
		t.Errorf("updated ipv4 address missing:\n%s", updated)
	}
	if strings.Contains(updated, "192.168.10.97") {
		t.Errorf("old ipv4 address still present:\n%s", updated)
	}
	if !strings.Contains(updated, "iface ens18 inet6 static") {
		t.Errorf("ipv6 stanza lost:\n%s", updated)
	}

	for _, option := range []string{"dns-nameservers 9.9.9.9", "mtu 1400", "post-up /usr/local/bin/site-hook"} {
		if !strings.Contains(updated, option) {
			t.Fatalf("ifupdown removed unrelated option %q", option)
		}
	}
	// Append a brand new interface
	appended := updateIfupdownContent(raw, "eth1", 4, ipFamilySettings{DHCP: true})
	if !strings.Contains(appended, "auto eth1\niface eth1 inet dhcp\n") {
		t.Errorf("expected appended eth1 dhcp stanza:\n%s", appended)
	}
}

func TestNetworkdParseAndRender(t *testing.T) {
	v4 := ipFamilySettings{
		DHCP:      false,
		Addresses: []string{"10.0.0.10/24"},
		Gateway:   "10.0.0.1",
	}
	v6 := ipFamilySettings{
		Enabled:   boolPtr(true),
		DHCP:      false,
		Addresses: []string{"fd00::10/64"},
		Gateway:   "fd00::1",
		AcceptRA:  boolPtr(false),
	}
	raw := "[Match]\nName=eth0\n\n[Network]\nDNS=1.1.1.1\nDomains=example.com\n\n[DHCPv4]\nRouteMetric=100\n"
	rendered, err := updateNetworkdINI(raw, "eth0", 4, v4)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err = updateNetworkdINI(rendered, "eth0", 6, v6)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"DNS=1.1.1.1", "Domains=example.com", "[DHCPv4]\nRouteMetric=100"} {
		if !strings.Contains(rendered, line) {
			t.Fatalf("lost %q: %s", line, rendered)
		}
	}
	if _, err := updateNetworkdINI(raw+"[Route]\nGateway=10.0.0.1\n", "eth0", 4, v4); err == nil {
		t.Fatal("editing a file with explicit routes should fail")
	}
	name, parsed := parseNetworkdINI(rendered)
	if name != "eth0" {
		t.Fatalf("got name %q, want eth0", name)
	}
	if parsed.v4.DHCP || len(parsed.v4.Addresses) != 1 || parsed.v4.Addresses[0] != "10.0.0.10/24" || parsed.v4.Gateway != "10.0.0.1" {
		t.Errorf("unexpected parsed v4: %+v", parsed.v4)
	}
	if parsed.v6.Enabled == nil || !*parsed.v6.Enabled || len(parsed.v6.Addresses) != 1 || parsed.v6.Addresses[0] != "fd00::10/64" || parsed.v6.Gateway != "fd00::1" {
		t.Errorf("unexpected parsed v6: %+v", parsed.v6)
	}
	if parsed.v6.AcceptRA == nil || *parsed.v6.AcceptRA {
		t.Errorf("expected AcceptRA=false, got %v", parsed.v6.AcceptRA)
	}
}

func TestParseNMConnectionFields(t *testing.T) {
	out := `ipv4.method:manual
ipv4.addresses:192.168.1.50/24, 192.168.1.51/24
ipv4.gateway:192.168.1.1
ipv6.method:disabled
ipv6.addresses:
ipv6.gateway:--
`
	v4, v6 := parseNMConnectionFields(out)
	if v4.DHCP || len(v4.Addresses) != 2 || v4.Gateway != "192.168.1.1" {
		t.Errorf("unexpected v4: %+v", v4)
	}
	if v6.Enabled == nil || *v6.Enabled {
		t.Errorf("expected ipv6 disabled, got %+v", v6)
	}
}

func TestNetworkManagerCheckpointObject(t *testing.T) {
	const path = "/org/freedesktop/NetworkManager/Checkpoint/1"
	if got, err := nmObjectPath(`o "` + path + `"`); err != nil || got != path {
		t.Fatalf("checkpoint path = %q, %v", got, err)
	}
	if _, err := nmObjectPath(`o "/"`); err == nil {
		t.Fatal("a wildcard checkpoint path must not be accepted")
	}
}

func TestIfupdownIncludesFollowActiveFiles(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "interfaces")
	dir := filepath.Join(base, "interfaces.d")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		root:                              "source-directory interfaces.d\n",
		filepath.Join(dir, "uplink"):      "source ../nested-*\n",
		filepath.Join(dir, "uplink.bak"):  "iface eth0 inet dhcp\n",
		filepath.Join(base, "nested-net"): "iface eth0 inet static\n",
	} {
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := collectIfupdownFiles(root)
	if want := []string{root, filepath.Join(dir, "uplink"), filepath.Join(base, "nested-net")}; err != nil || !slices.Equal(files, want) {
		t.Fatalf("effective ifupdown files = %v, %v; want %v", files, err, want)
	}
}

func TestIPFileTrialRollbackIgnoresUnloadedTimer(t *testing.T) {
	if !strings.Contains(ipFileTrialScript, "systemctl stop ezpanel-ip-rollback.timer || true") {
		t.Fatalf("rollback script must tolerate an already-unloaded transient timer")
	}
}
