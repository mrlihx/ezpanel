package toolbox

import (
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
	parseIfupdownFile("/etc/network/interfaces", raw, parsed)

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
	updated := updateIfupdownContent(raw, "ens18", 4, ipFamilySettings{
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
	rendered := renderNetworkdINI("eth0", v4, v6)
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

func TestTrialAutoRollbackTimer(t *testing.T) {
	var rolledBack atomic.Bool
	m := &Module{}
	trial := &ipTrial{
		Deadline: time.Now().Add(40 * time.Millisecond),
		cancel: func(context.Context) error {
			rolledBack.Store(true)
			return nil
		},
	}
	m.ipMu.Lock()
	m.ipTry = trial
	m.armTrialRollbackLocked(trial)
	m.ipMu.Unlock()

	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		if rolledBack.Load() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !rolledBack.Load() {
		t.Fatalf("expected trial auto-rollback to fire after deadline")
	}
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	if m.ipTry != nil {
		t.Errorf("expected m.ipTry to be cleared after rollback")
	}
}
