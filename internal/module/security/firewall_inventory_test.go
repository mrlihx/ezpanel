package security

import (
	"strings"
	"testing"
	"time"
)

func TestParseSSTulpnAndResolveRule(t *testing.T) {
	sample := `Netid State  Recv-Q Send-Q Local Address:Port  Peer Address:Port Process
tcp   LISTEN 0      511    0.0.0.0:80          0.0.0.0:*         users:(("nginx",pid=1234,fd=6),("nginx",pid=1235,fd=6))
tcp   LISTEN 0      4096   *:443               *:*               users:(("docker-proxy",pid=5678,fd=4))
udp   UNCONN 0      0      [::]:53             [::]:*            users:(("systemd-resolve",pid=890,fd=12))
`
	m := parseSSTulpn(sample)
	if got := m["tcp/80"]; got != "nginx (1234), nginx (1235)" {
		t.Fatalf("unexpected tcp/80: %q", got)
	}
	if got := m["tcp/443"]; got != "docker-proxy (5678)" {
		t.Fatalf("unexpected tcp/443: %q", got)
	}
	if got := m["udp/53"]; got != "systemd-resolve (890)" {
		t.Fatalf("unexpected udp/53: %q", got)
	}

	rule := Rule{Kind: "port", Protocol: "tcp", Ports: "443"}
	if got := resolveRuleListeningProcess(rule, m); got != "docker-proxy (5678)" {
		t.Fatalf("unexpected resolved process: %q", got)
	}

	unusedRule := Rule{Kind: "port", Protocol: "tcp", Ports: "9999"}
	if got := resolveRuleListeningProcess(unusedRule, m); got != "" {
		t.Fatalf("expected empty for unused port, got %q", got)
	}
}

func TestRedisSourceGuardsRestrictBothAddressFamilies(t *testing.T) {
	var text strings.Builder
	writeRedisSourceGuards(&text, []Rule{
		{Origin: "database:redis:default", Kind: "port", Protocol: "tcp", Policy: "allow", Direction: "in", Ports: "6379", Peer: "10.2.3.4/32", Enabled: true},
		{Origin: "database:redis:other", Ports: "6380", Peer: "any", Enabled: true},
	}, "meta l4proto tcp ct original proto-dst")
	got := text.String()
	if !strings.Contains(got, "ip saddr != { 10.2.3.4/32 } meta l4proto tcp ct original proto-dst { 6379 } counter drop") ||
		!strings.Contains(got, "meta nfproto ipv6 meta l4proto tcp ct original proto-dst { 6379 } counter drop") ||
		strings.Contains(got, "6380") {
		t.Fatal(got)
	}
}

func TestRedisSourceGuardsRespectRuleExpiry(t *testing.T) {
	var text strings.Builder
	rule := Rule{Origin: "database:redis:default", Kind: "port", Protocol: "tcp", Policy: "allow", Direction: "in", Ports: "6379", Peer: "10.2.3.4/32", Enabled: true}
	expires := time.Now().Add(-time.Minute)
	rule.ExpiresAt = &expires
	writeRedisSourceGuards(&text, []Rule{rule}, "tcp dport")
	if text.Len() != 0 {
		t.Fatal("an expired rule still adds a Redis guard")
	}
	expires = time.Now().Add(time.Hour)
	writeRedisSourceGuards(&text, []Rule{rule}, "tcp dport")
	if strings.Count(text.String(), "meta time < ") != 2 {
		t.Fatalf("guards need an expiry in both address families: %s", text.String())
	}
}
