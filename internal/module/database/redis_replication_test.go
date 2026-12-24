package database

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func TestDeleteRedisPairingReplicaRetainsSharedPeer(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager, err := task.New(t.Context(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	var removed []string
	packages := pkgmgr.New()
	packages.LookPath = func(string) (string, error) { return "docker", nil }
	packages.Run = func(context.Context, time.Duration, []string, string, ...string) (executor.Result, error) {
		return executor.Result{Stderr: "No such container"}, errors.New("exit status 1")
	}
	packages.SetDatabaseReplicationPeerRemoval(func(_ context.Context, instance, peers string) error {
		removed = append(removed, instance+":"+peers)
		return nil
	})
	m := &Module{db: db, cfg: cfg, packages: packages, tasks: manager}
	if err := m.saveRedisPairing(t.Context(), "default", "192.0.2.10", 6380, "test-token",
		map[string]string{"first": "192.0.2.42", "second": "192.0.2.42"}, true); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	m.redisReplicationRoutes(router.Group(""))
	for i, ref := range []string{"first", "second"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/instances/redis/default/replication/pair/replicas/"+ref, nil))
		var reply struct {
			Code int
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Code != 0 {
			t.Fatalf("delete %s failed: %d %s", ref, w.Code, w.Body.String())
		}
		if len(removed) != i {
			t.Fatalf("unexpected firewall removals after %s: %v", ref, removed)
		}
	}
	if removed[0] != "default-tls:192.0.2.42" {
		t.Fatalf("wrong firewall rule removed: %v", removed)
	}
	if token, _, _ := m.loadSavedRedisPairing(t.Context(), "default"); token != "" {
		t.Fatal("primary pairing should be removed after the last replica")
	}
}

func TestRedisPairingTokenRoundTrip(t *testing.T) {
	token, err := encodeRedisPairingToken(redisPairingPayload{
		Host:     "10.0.0.5",
		Port:     6379,
		Password: "secret-pass!@#",
	})
	if err != nil {
		t.Fatalf("encode failed: %v", err)
	}
	if !strings.HasPrefix(token, redisPairingPrefix) {
		t.Fatalf("missing prefix: %s", token)
	}
	got, err := decodeRedisPairingToken(token)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if got.Host != "10.0.0.5" || got.Port != 6379 || got.Password != "secret-pass!@#" {
		t.Fatalf("unexpected payload: %+v", got)
	}
}

func TestParseRedisReplicationInfo(t *testing.T) {
	masterInfo := `# Replication
role:master
connected_slaves:1
slave0:ip=192.168.10.98,port=6379,state=online,offset=12345,lag=0
master_repl_offset:12345
`
	m := parseRedisReplicationInfo(masterInfo)
	if m.Role != "master" || m.ConnectedSlaves != 1 || len(m.Slaves) != 1 || m.Slaves[0].IP != "192.168.10.98" || m.Slaves[0].Offset != 12345 {
		t.Fatalf("unexpected master info: %+v", m)
	}

	slaveInfo := `# Replication
role:slave
master_host:192.168.10.97
master_port:6379
master_link_status:up
master_last_io_seconds_ago:2
master_sync_in_progress:0
slave_read_only:1
slave_repl_offset:54321
`
	s := parseRedisReplicationInfo(slaveInfo)
	if s.Role != "slave" || s.MasterHost != "192.168.10.97" || s.MasterPort != 6379 || s.MasterLinkStatus != "up" || !s.SlaveReadOnly || s.SlaveReplOffset != 54321 {
		t.Fatalf("unexpected slave info: %+v", s)
	}
}

func TestUpdateRedisConfReplication(t *testing.T) {
	base := "dir /data\nappendonly yes\nreplicaof 1.2.3.4 6379\nmasterauth \"old\"\n"
	ro := true
	next := updateRedisConfReplication(base, "10.0.0.1", 6380, "replica", "newpass", &ro)
	if strings.Contains(next, "1.2.3.4") || !strings.Contains(next, "replicaof 10.0.0.1 6380") || !strings.Contains(next, "masterauth \"newpass\"") || !strings.Contains(next, "replica-read-only yes") {
		t.Fatalf("unexpected updated conf:\n%s", next)
	}
	cleared := updateRedisConfReplication(next, "", 0, "", "", nil)
	if strings.Contains(cleared, "replicaof") || strings.Contains(cleared, "masterauth") {
		t.Fatalf("expected cleared conf:\n%s", cleared)
	}
}

func TestIsPrivateOrVPNAddr(t *testing.T) {
	for _, tc := range []struct {
		ip   string
		want bool
	}{
		{"10.0.0.1", true},
		{"172.16.1.2", true},
		{"192.168.1.10", true},
		{"100.64.0.1", true},
		{"100.100.100.100", true},
		{"fd7a:115c:a1e0::1", true},
		{"8.8.8.8", false},
		{"198.18.38.113", false},
		{"2001:2::1fd0", false},
		{"100.128.0.1", false},
	} {
		addr := netip.MustParseAddr(tc.ip)
		if got := pkgmgr.IsRedisReplicationAddress(addr); got != tc.want {
			t.Errorf("isPrivateOrVPNAddr(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestRedisPublicPairingDoesNotFallBackToPlaintext(t *testing.T) {
	const host = "203.0.113.10"
	if _, err := redisReplicationHost(t.Context(), host, false); err == nil {
		t.Fatal("public Redis address was accepted without TLS")
	}
	got, err := redisReplicationHost(t.Context(), host, true)
	if err != nil || got != host {
		t.Fatalf("public Redis TLS host = %q, %v", got, err)
	}
	in := redisPairingPayload{
		Host: host, Port: 16380, Username: redisReplicationUser, Password: "test-only",
		TLS: &pkgmgr.RedisReplicationTLS{CA: "fixture CA"},
	}
	token, err := encodeRedisPairingToken(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := decodeRedisPairingToken(token)
	if err != nil || out.Version != 2 || out.TLS == nil || out.TLS.CA != in.TLS.CA {
		t.Fatalf("TLS pairing token was decoded without its TLS settings: %v, %v", out.Version, err)
	}
	if _, err := redisPairingTLSConfig(out); err == nil {
		t.Fatal("invalid CA was accepted")
	}
}

func TestRedisPairingValidatesTransportAndAllowlist(t *testing.T) {
	packages := pkgmgr.New()
	packages.LookPath = func(string) (string, error) { return "docker", nil }
	packages.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		if len(args) < 2 || args[0] != "container" || args[1] != "inspect" {
			t.Fatalf("invalid pairing should not change the container: %v", args)
		}
		return executor.Result{Stdout: `[{"Id":"redis-fixture","Config":{"Labels":{"ezpanel.managed":"true"}},"State":{"Running":true}}]`}, nil
	}
	m := &Module{packages: packages}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{User: store.User{ID: 1, Role: "admin"}, Token: "fixture"})
	})
	m.redisReplicationRoutes(router.Group(""))
	for _, tc := range []struct {
		body string
		want string
	}{
		{`{"host":"192.0.2.10","port":6379}`, "私网或加密 VPN"},
		{`{"host":"10.0.0.10","publicTLS":true}`, "主库公网 IPv4"},
		{`{"host":"192.0.2.10","publicTLS":true}`, "公网出口 IP"},
		{`{"host":"192.0.2.10","publicTLS":true,"replicaIps":["10.0.0.20"]}`, "白名单地址与所选 Redis 复制模式不匹配"},
		{`{"host":"10.0.0.10","port":6379,"replicaIps":["192.0.2.20"]}`, "白名单地址与所选 Redis 复制模式不匹配"},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/instances/redis/default/replication/pair", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("pairing must reject %s with %q, got %d %s", tc.body, tc.want, w.Code, w.Body.String())
		}
	}
}

func TestUpsertRedisReplicationUserPreservesOrderForTLSIdempotency(t *testing.T) {
	userLine := "user ezpanel-replication on #abc -@all +ping +replconf +psync"
	existing := "port 6379\n" + userLine + "\ntls-port 6380\ntls-cert-file /etc/redis/tls/server.crt\n"
	got, err := upsertRedisReplicationUser(existing, userLine)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != existing {
		t.Fatalf("expected identical config when user line unchanged:\ngot:\n%s\nwant:\n%s", got, existing)
	}
}
