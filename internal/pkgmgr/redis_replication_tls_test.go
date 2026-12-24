package pkgmgr

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
)

func TestRedisTLSRotationRestoresOldCertificateWhenCommitFails(t *testing.T) {
	const oldHost, newHost, port = "203.0.113.1", "203.0.113.2", 16380
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New()
	m.Configure(cfg)
	m.LookPath = func(string) (string, error) { return "docker", nil }
	restarts := 0
	m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		switch args[0] {
		case "container":
			return executor.Result{Stdout: `[{"Id":"redis-fixture","Config":{"Labels":{"ezpanel.managed":"true"}},"State":{"Running":true,"Status":"running"},"HostConfig":{"PortBindings":{"6380/tcp":[{"HostIP":"0.0.0.0","HostPort":"16380"}]}}}]`}, nil
		case "restart":
			restarts++
		case "exec":
			return executor.Result{Stdout: "PONG"}, nil
		default:
			t.Fatalf("unexpected Docker command: %v", args)
		}
		return executor.Result{}, nil
	}
	dataDir := filepath.Join(m.databaseInstanceRoot("redis", "default"), "data")
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	path := m.databaseConfigPath("redis", "default")
	if err := writeHostConfig(path, []byte(redisManagedServerTLSConfig())); err != nil {
		t.Fatal(err)
	}
	oldServer, oldClient, err := newRedisReplicationTLS(net.ParseIP(oldHost))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeRedisTLSFiles(dataDir, redisServerTLSDir, oldServer); err != nil {
		t.Fatal(err)
	}
	oldBinding, err := json.Marshal(redisTLSBinding{Host: oldHost, Port: port, Client: oldClient})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeHostConfig(m.redisTLSBindingPath("default"), oldBinding); err != nil {
		t.Fatal(err)
	}
	failCommit := errors.New("fixture commit failure")
	err = m.RotateRedisReplicationTLS(t.Context(), "default", oldHost, newHost, func(int, RedisReplicationTLS) error { return failCommit })
	if !errors.Is(err, failCommit) || restarts != 2 {
		t.Fatalf("rotation rollback = %v, restart count = %d", err, restarts)
	}
	certPath := filepath.Join(dataDir, redisServerTLSDir, "cert.pem")
	cert, err := os.ReadFile(certPath)
	if err != nil || string(cert) != oldServer.Cert {
		t.Fatal("original TLS certificate was not restored")
	}
	if host, boundPort := m.RedisReplicationTLSEndpoint("default"); host != oldHost || boundPort != port {
		t.Fatalf("original endpoint was not restored: %s:%d", host, boundPort)
	}
	err = m.RotateRedisReplicationTLS(t.Context(), "default", oldHost, newHost, func(newPort int, client RedisReplicationTLS) error {
		if newPort != port || client.CA == oldClient.CA {
			t.Fatal("rotation should preserve the port and issue new trust material")
		}
		return nil
	})
	if err != nil || restarts != 3 {
		t.Fatalf("rotation = %v, restart count = %d", err, restarts)
	}
	cert, err = os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(cert)
	if block == nil {
		t.Fatal("expected rotated server certificate")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil || leaf.VerifyHostname(newHost) != nil || leaf.VerifyHostname(oldHost) == nil {
		t.Fatalf("unexpected certificate identity: %v", err)
	}
}

func TestRedisReplicationOverMutualTLS(t *testing.T) {
	serverBinary, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server is unavailable")
	}
	version, err := exec.Command(serverBinary, "--version").Output()
	if err != nil || !regexp.MustCompile(`\bv=(?:[7-9]|[1-9][0-9]+)\.`).Match(version) {
		t.Skip("Redis 7+ is needed for multi-setting CONFIG SET")
	}
	cli, err := exec.LookPath("redis-cli")
	if err != nil {
		t.Skip("redis-cli is unavailable")
	}

	// Unix sockets keep both test instances separate from an installed Redis.
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	_ = listener.Close()
	root, err := os.MkdirTemp("/tmp", "ezredis-tls-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	primaryDir, replicaDir := filepath.Join(root, "primary"), filepath.Join(root, "replica")
	for _, dir := range []string{primaryDir, replicaDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	serverCert, clientCert, err := newRedisReplicationTLS(net.ParseIP("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeRedisTLSFiles(primaryDir, "server", serverCert); err != nil {
		t.Fatal(err)
	}
	if err := writeRedisTLSFiles(replicaDir, "client", clientCert); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, cli, append([]string{"-e", "--raw"}, args...)...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	start := func(dir string, options ...string) string {
		t.Helper()
		socket := filepath.Join(dir, "redis.sock")
		logFile := filepath.Join(dir, "redis.log")
		command := exec.Command(serverBinary, append([]string{"--bind", "127.0.0.1", "--port", "0",
			"--save", "", "--appendonly", "no", "--logfile", logFile, "--unixsocket", socket, "--dir", dir}, options...)...)
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = command.Process.Kill()
			_ = command.Wait()
		})
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
			if out, err := run("-s", socket, "PING"); err == nil && out == "PONG" {
				return socket
			}
		}
		log, _ := os.ReadFile(logFile)
		t.Fatalf("Redis failed to start: %s", log)
		return ""
	}

	certDir := filepath.Join(primaryDir, "server")
	primary := start(primaryDir, "--tls-port", port, "--tls-auth-clients", "yes", "--tls-ca-cert-file", filepath.Join(certDir, "ca.pem"),
		"--tls-cert-file", filepath.Join(certDir, "cert.pem"), "--tls-key-file", filepath.Join(certDir, "key.pem"))
	replica := start(replicaDir)
	check := func(socket string, args ...string) {
		t.Helper()
		if out, err := run(append([]string{"-s", socket}, args...)...); err != nil || out != "OK" {
			log, _ := os.ReadFile(filepath.Join(filepath.Dir(socket), "redis.log"))
			t.Fatalf("%s returned %q: %v\n%s", args[0], out, err, log)
		}
	}
	check(primary, "ACL", "SETUSER", "replication-check", "on", ">test-only-password", "-@all", "+ping", "+replconf", "+psync")
	check(primary, "SET", "tls-copy", "confirmed")
	if out, err := run("-h", "127.0.0.1", "-p", port, "--tls", "--cacert", filepath.Join(certDir, "ca.pem"), "PING"); err == nil {
		t.Fatalf("Redis accepted a client without its certificate: %q", out)
	}
	clientDir := filepath.Join(replicaDir, "client")
	check(replica, "CONFIG", "SET",
		"tls-replication", "yes", "tls-ca-cert-file", filepath.Join(clientDir, "ca.pem"),
		"tls-cert-file", filepath.Join(clientDir, "cert.pem"), "tls-key-file", filepath.Join(clientDir, "key.pem"),
		"masteruser", "replication-check", "masterauth", "test-only-password")
	check(replica, "REPLICAOF", "127.0.0.1", port)
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if out, err := run("-s", replica, "GET", "tls-copy"); err == nil && out == "confirmed" {
			check(replica, "REPLICAOF", "NO", "ONE")
			check(replica, "CONFIG", "SET", "tls-replication", "no", "tls-ca-cert-file", "",
				"tls-cert-file", "", "tls-key-file", "")
			return
		}
	}
	log, _ := os.ReadFile(filepath.Join(replicaDir, "redis.log"))
	t.Fatalf("TLS replica never received data: %s", log)
}
