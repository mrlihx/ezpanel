package security

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"

	"ezpanel/internal/config"
)

func TestRedisReplicationPeerRemovalPreservesExistingRules(t *testing.T) {
	module := New(config.Config{InstallDir: t.TempDir()}, nil)
	ctx := t.Context()
	const origin = "database:redis:default-tls"
	state := firewallState{Rules: []Rule{
		{Origin: origin, Kind: "port", Direction: "in", Policy: "allow", Enabled: true, Peer: "192.0.2.10/32\n192.0.2.11/32", ReplicationPeers: "192.0.2.11/32"},
		{Origin: "manual", Peer: "192.0.2.11/32"},
		{Origin: "database:redis:other-tls", Peer: "192.0.2.11/32", ReplicationPeers: "192.0.2.11/32"},
	}}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := write(module.firewallPath(), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if peers, err := module.RedisReplicationAllowlist("default-tls"); err != nil || !slices.Equal(peers, []string{"192.0.2.10/32", "192.0.2.11/32"}) {
		t.Fatalf("Redis TLS allowlist = %v, err = %v", peers, err)
	}
	if err := module.RemoveRedisReplicationPeers(ctx, "default-tls", "192.0.2.10 192.0.2.11"); err != nil {
		t.Fatal(err)
	}
	got, err := module.readFirewall()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rules) != 3 || got.Rules[0].Peer != "192.0.2.10/32" ||
		got.Rules[0].ReplicationPeers != "" || got.Rules[1] != state.Rules[1] || got.Rules[2] != state.Rules[2] {
		t.Fatalf("unexpected firewall rules after cleanup: %+v", got.Rules)
	}
	if err := module.RemoveRedisReplicationPeers(ctx, "other-tls", "192.0.2.11"); err != nil {
		t.Fatal(err)
	}
	got, err = module.readFirewall()
	if err != nil || len(got.Rules) != 2 {
		t.Fatalf("the empty managed rule should be removed: %+v, %v", got.Rules, err)
	}
}

func TestWebsitePortsSaveAndReuse(t *testing.T) {
	module := New(config.Config{InstallDir: t.TempDir()}, nil)
	ctx := context.Background()
	if err := module.WithWebsitePorts(ctx, []int{80, 8080}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := module.WithWebsitePorts(ctx, []int{80, 8080}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("website save failed")
	if err := module.WithWebsitePorts(ctx, []int{443}, func() error { return failed }); !errors.Is(err, failed) {
		t.Fatalf("got %v, want %v", err, failed)
	}
	state, err := module.readFirewall()
	if err != nil {
		t.Fatal(err)
	}
	if state.Enabled || len(state.Rules) != 2 || state.Rules[0].Ports != "80" || state.Rules[1].Ports != "8080" {
		t.Fatalf("unexpected saved firewall state: %+v", state)
	}
	if state.Rules[0].Origin != "website" || state.Rules[0].Remark != "" {
		t.Fatalf("自动放行应标记来源，备注默认留空：%+v", state.Rules[0])
	}
}

func TestProjectPortRuleSwitchAndRemove(t *testing.T) {
	module := New(config.Config{InstallDir: t.TempDir()}, nil)
	ctx := context.Background()
	for _, port := range []int{5185, 5186, 5186, 0} {
		if err := module.SyncProjectPort(ctx, "site", port); err != nil {
			t.Fatal(err)
		}
		state, err := module.readFirewall()
		if err != nil {
			t.Fatal(err)
		}
		if port == 0 {
			if len(state.Rules) != 0 {
				t.Fatalf("project rule was not removed: %+v", state.Rules)
			}
		} else if len(state.Rules) != 1 || state.Rules[0].Ports != strconv.Itoa(port) ||
			state.Rules[0].Origin != "project:site" || state.Rules[0].Protocol != "tcp" || state.Rules[0].Policy != "allow" {
			t.Fatalf("unexpected project rule for %d: %+v", port, state.Rules)
		}
	}
}
