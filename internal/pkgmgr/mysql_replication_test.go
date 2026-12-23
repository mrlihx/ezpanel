package pkgmgr

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditMySQLReplicationConfig(t *testing.T) {
	original := `[client]
port = 3306

[mysqld]
max_connections = 200
server-id = 99
log-bin = /var/lib/mysql/custom-bin
skip-log-bin
`
	primaryCfg := editMySQLReplicationConfig(original, MySQLReplicationConfig{
		ServerID:     1,
		EnableBinlog: true,
		EnableGTID:   true,
		ReadOnly:     false,
	})
	for _, want := range []string{
		"[client]\nport = 3306",
		"max_connections = 200",
		"server-id = 1",
		"log-bin = /var/lib/mysql/custom-bin",
		"gtid-mode = ON",
		"enforce-gtid-consistency = ON",
	} {
		if !strings.Contains(primaryCfg, want) {
			t.Fatalf("expected %q in config:\n%s", want, primaryCfg)
		}
	}
	if strings.Contains(primaryCfg, "skip-log-bin") || strings.Contains(primaryCfg, "server-id = 99") || strings.Contains(primaryCfg, "read-only") {
		t.Fatalf("unexpected stale directive in primary config:\n%s", primaryCfg)
	}

	replicaCfg := editMySQLReplicationConfig(primaryCfg, MySQLReplicationConfig{
		ServerID:       2,
		EnableBinlog:   false,
		EnableGTID:     false,
		ReadOnly:       true,
		ReplicateDoDBs: []string{"shop", "blog"},
	})
	for _, want := range []string{
		"server-id = 2",
		"skip-log-bin",
		"gtid-mode = OFF",
		"enforce-gtid-consistency = OFF",
		"read-only = 1",
		"replicate-wild-do-table = shop.%",
		"replicate-wild-do-table = blog.%",
	} {
		if !strings.Contains(replicaCfg, want) {
			t.Fatalf("expected %q in replica config:\n%s", want, replicaCfg)
		}
	}
	clearedCfg := editMySQLReplicationConfig(replicaCfg, MySQLReplicationConfig{
		ServerID:     2,
		EnableBinlog: true,
		EnableGTID:   true,
	})
	if strings.Contains(clearedCfg, "replicate-do-db") || strings.Contains(clearedCfg, "replicate-wild-do-table") {
		t.Fatalf("expected replicate filters to be cleared:\n%s", clearedCfg)
	}
	if strings.Contains(replicaCfg, "log-bin = /var/lib/mysql/custom-bin") {
		t.Fatalf("did not expect active log-bin when disabled:\n%s", replicaCfg)
	}

	cfg57 := editMySQLReplicationConfig(original, MySQLReplicationConfig{
		ServerID:         3,
		EnableBinlog:     true,
		EnableGTID:       true,
		IsMySQL5:         true,
		SkipReplicaStart: true,
		ReplicateDoDBs:   []string{"ch_a:shop"},
	})
	for _, want := range []string{
		"binlog-format = ROW",
		"log-slave-updates = ON",
		"master-info-repository = TABLE",
		"relay-log-info-repository = TABLE",
		"skip-slave-start",
		"replicate-wild-do-table = ch_a:shop.%",
	} {
		if !strings.Contains(cfg57, want) {
			t.Fatalf("expected %q in 5.7 config:\n%s", want, cfg57)
		}
	}
	cfg84 := editMySQLReplicationConfig(cfg57, MySQLReplicationConfig{
		ServerID:         3,
		EnableBinlog:     true,
		EnableGTID:       true,
		IsMySQL5:         false,
		SkipReplicaStart: true,
		UseNewSyntax:     true,
	})
	if strings.Contains(cfg84, "master-info-repository") || strings.Contains(cfg84, "relay-log-info-repository") {
		t.Fatalf("did not expect 5.7 repository directives in 8.x config:\n%s", cfg84)
	}
	if !strings.Contains(cfg84, "skip-replica-start") || strings.Contains(cfg84, "skip-slave-start") {
		t.Fatalf("expected skip-replica-start only in 8.4 config:\n%s", cfg84)
	}
	cfgResumed := editMySQLReplicationConfig(cfg84, MySQLReplicationConfig{
		ServerID:     3,
		EnableBinlog: true,
		EnableGTID:   true,
	})
	if strings.Contains(cfgResumed, "skip-replica-start") || strings.Contains(cfgResumed, "skip-slave-start") {
		t.Fatalf("expected skip-*-start to be removed when no channels are stopped:\n%s", cfgResumed)
	}

	fromEmpty := editMySQLReplicationConfig("", MySQLReplicationConfig{
		ServerID:     7,
		EnableBinlog: true,
		EnableGTID:   true,
	})
	if !strings.Contains(fromEmpty, "[mysqld]\nserver-id = 7\nlog-bin = mysql-bin\ngtid-mode = ON") {
		t.Fatalf("unexpected config from empty input:\n%s", fromEmpty)
	}
}

func TestResetDefaultMySQLChannelPreservesLegacyAndNamedFilters(t *testing.T) {
	content := "[mysqld]\nskip-slave-start\nreplicate-do-db = legacy\nreplicate-wild-do-table = :default_db.%\nreplicate-wild-do-table = other:other_db.%\n"
	channel := ""
	paused := false
	got := editMySQLReplicaStartup(content, &paused, true, &channel)
	if !strings.Contains(got, "replicate-do-db = legacy") || !strings.Contains(got, "other:other_db.%") ||
		strings.Contains(got, ":default_db.%") || strings.Contains(got, "skip-slave-start") {
		t.Fatalf("default reset changed unrelated directives or retained its scoped settings: %s", got)
	}
}

func TestEnsureMySQLServerCertFilesAndCAHelpers(t *testing.T) {
	dataDir := t.TempDir()
	caPEM, updated, err := ensureMySQLServerCertFiles(dataDir)
	if err != nil || !updated {
		t.Fatalf("ensureMySQLServerCertFiles: updated=%v err=%v", updated, err)
	}
	if !strings.Contains(caPEM, "BEGIN CERTIFICATE") {
		t.Fatalf("unexpected caPEM: %q", caPEM)
	}

	srvBytes, err := os.ReadFile(filepath.Join(dataDir, "server-cert.pem"))
	if err != nil {
		t.Fatalf("read server-cert.pem: %v", err)
	}
	srvBlock, _ := pem.Decode(srvBytes)
	if srvBlock == nil {
		t.Fatal("failed to decode server-cert.pem")
	}
	srvCert, err := x509.ParseCertificate(srvBlock.Bytes)
	if err != nil {
		t.Fatalf("parse server cert: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(caPEM)) {
		t.Fatal("failed to append generated CA cert")
	}
	if _, err := srvCert.Verify(x509.VerifyOptions{Roots: pool, DNSName: "localhost"}); err != nil {
		t.Fatalf("server cert failed CA verification: %v", err)
	}

	for _, keyFile := range []string{"ca-key.pem", "server-key.pem"} {
		st, err := os.Stat(filepath.Join(dataDir, keyFile))
		if err != nil {
			t.Fatalf("stat %s: %v", keyFile, err)
		}
		if st.Mode().Perm() != 0600 {
			t.Fatalf("%s perm = %o, want 0600", keyFile, st.Mode().Perm())
		}
	}

	// Ensure calling again reuses the existing CA instead of regenerating.
	caPEM2, updated2, err := ensureMySQLServerCertFiles(dataDir)
	if err != nil || updated2 || caPEM2 != caPEM {
		t.Fatalf("expected existing CA reuse, got updated=%v err=%v", updated2, err)
	}

	row := DatabaseInstance{ID: "default", DataDir: dataDir}
	readCA, err := ReadMySQLCACert(row, "/var/lib/mysql/ca.pem")
	if err != nil || readCA != caPEM {
		t.Fatalf("ReadMySQLCACert(/var/lib/mysql/ca.pem) failed: err=%v", err)
	}
	traversal, err := ReadMySQLCACert(row, "../outside.pem")
	if err != nil || traversal != "" {
		t.Fatalf("expected empty result for traversal path, got %q err=%v", traversal, err)
	}

	// Test SaveMySQLReplicaCACert & RemoveMySQLReplicaCACert (default and named channels)
	if _, _, err := SaveMySQLReplicaCACert(row, "ch_1", "not-a-cert"); err == nil {
		t.Fatal("expected error for invalid CA PEM")
	}
	containerPath, hostPath, err := SaveMySQLReplicaCACert(row, "", caPEM)
	if err != nil {
		t.Fatalf("SaveMySQLReplicaCACert default: %v", err)
	}
	if containerPath != "/var/lib/mysql/ezpanel-repl-ca.pem" {
		t.Fatalf("unexpected containerPath: %s", containerPath)
	}
	containerPathCh, hostPathCh, err := SaveMySQLReplicaCACert(row, "ch_1", caPEM)
	if err != nil {
		t.Fatalf("SaveMySQLReplicaCACert ch_1: %v", err)
	}
	if containerPathCh != "/var/lib/mysql/ezpanel-repl-ca-ch_1.pem" {
		t.Fatalf("unexpected named channel containerPath: %s", containerPathCh)
	}
	if _, err := os.Stat(hostPath); err != nil {
		t.Fatalf("saved default CA missing at %s: %v", hostPath, err)
	}
	if _, err := os.Stat(hostPathCh); err != nil {
		t.Fatalf("saved ch_1 CA missing at %s: %v", hostPathCh, err)
	}
	if err := RemoveMySQLReplicaCACert(row, ""); err != nil {
		t.Fatalf("RemoveMySQLReplicaCACert default: %v", err)
	}
	if _, err := os.Stat(hostPath); !os.IsNotExist(err) {
		t.Fatalf("expected default CA to be removed, err=%v", err)
	}
	if _, err := os.Stat(hostPathCh); err != nil {
		t.Fatalf("expected ch_1 CA to remain untouched, err=%v", err)
	}
	if err := RemoveMySQLReplicaCACert(row, "ch_1"); err != nil {
		t.Fatalf("RemoveMySQLReplicaCACert ch_1: %v", err)
	}
}

func TestMySQLDefaultCommandEnablesBinlogWhenConfigMissing(t *testing.T) {
	m := New()
	m.cfg.InstallDir = t.TempDir()
	cmdNoConf := strings.Join(m.databaseConfigCommand("mysql", "default"), " ")
	if !strings.Contains(cmdNoConf, "--log-bin=mysql-bin") || !strings.Contains(cmdNoConf, "--server-id=1") {
		t.Fatalf("expected default binlog args when my.cnf missing, got: %s", cmdNoConf)
	}
}
