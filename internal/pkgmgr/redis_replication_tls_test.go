package pkgmgr

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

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
