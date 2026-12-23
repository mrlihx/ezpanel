package pkgmgr

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
)

const (
	mysqlReplicaCAFilePrefix   = "ezpanel-repl-ca"
	mysqlReplicaCAContainerDir = "/var/lib/mysql"
	mysqlReplMaxCACertBytes    = 64 * 1024
)

var safeChannelFilePattern = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// MySQLReplicationConfig describes MySQL my.cnf directives managed for replication.
type MySQLReplicationConfig struct {
	ServerID         uint32   `json:"serverId"`
	EnableBinlog     bool     `json:"enableBinlog"`
	EnableGTID       bool     `json:"enableGtid"`
	ReadOnly         bool     `json:"readOnly"`
	IsMySQL5         bool     `json:"isMySQL5"`
	SkipReplicaStart bool     `json:"skipReplicaStart,omitempty"`
	UseNewSyntax     bool     `json:"useNewSyntax,omitempty"`
	ReplicateDoDBs   []string `json:"replicateDoDbs,omitempty"`
}

// UpdateMySQLReplicationConfig updates replication directives in my.cnf and optionally restarts the running container.
func (m *Manager) UpdateMySQLReplicationConfig(ctx context.Context, instance, revision string, cfg MySQLReplicationConfig, restart bool) (changed bool, restarted bool, err error) {
	if instance == "" {
		instance = "default"
	}
	if cfg.ServerID == 0 {
		return false, false, localize.Error("error.mysql_server_id_invalid")
	}
	if cfg.EnableGTID {
		cfg.EnableBinlog = true
	}
	row, err := m.DatabaseInstance(ctx, "mysql", instance)
	if err != nil {
		return false, false, err
	}
	if !cfg.IsMySQL5 && strings.HasPrefix(strings.TrimSpace(row.Version), "5.") {
		cfg.IsMySQL5 = true
	}
	current, err := m.DatabaseInstanceSettings(ctx, "mysql", instance)
	if err != nil {
		return false, false, err
	}
	if revision == "" {
		revision = current.Revision
	}
	updated := editMySQLReplicationConfig(current.Content, cfg)
	if updated == current.Content && !current.Missing {
		return false, false, nil
	}
	if err := m.changeDatabaseInstanceSettings(ctx, "mysql", instance, revision, func(content string) (string, error) {
		return editMySQLReplicationConfig(content, cfg), nil
	}); err != nil {
		return false, false, err
	}
	changed = true
	if !restart {
		return changed, false, nil
	}
	row, err = m.DatabaseInstance(ctx, "mysql", instance)
	if err != nil || !row.Running {
		return changed, false, err
	}
	if err := m.DatabaseInstanceAction(ctx, "mysql", instance, "restart"); err != nil {
		return changed, false, err
	}
	return changed, true, nil
}

func editMySQLReplicationConfig(content string, cfg MySQLReplicationConfig) string {
	return editMySQLSectionKeys(content, map[string]bool{
		"server_id":                 true,
		"log_bin":                   true,
		"skip_log_bin":              true,
		"disable_log_bin":           true,
		"binlog_format":             true,
		"log_slave_updates":         true,
		"master_info_repository":    true,
		"relay_log_info_repository": true,
		"gtid_mode":                 true,
		"enforce_gtid_consistency":  true,
		"read_only":                 true,
		"super_read_only":           true,
		"skip_slave_start":          true,
		"skip_replica_start":        true,
		"replicate_do_db":           true,
		"replicate_wild_do_table":   true,
	}, func(binlogPath string) []string {
		out := []string{"server-id = " + strconv.FormatUint(uint64(cfg.ServerID), 10)}
		if cfg.EnableBinlog {
			if binlogPath != "" && binlogPath != "0" && !strings.EqualFold(binlogPath, "off") {
				out = append(out, "log-bin = "+binlogPath)
			} else {
				out = append(out, "log-bin = mysql-bin")
			}
			if cfg.IsMySQL5 {
				out = append(out, "binlog-format = ROW", "log-slave-updates = ON")
			}
		} else {
			out = append(out, "skip-log-bin")
		}
		if cfg.EnableGTID {
			out = append(out, "gtid-mode = ON", "enforce-gtid-consistency = ON")
		} else {
			out = append(out, "gtid-mode = OFF", "enforce-gtid-consistency = OFF")
		}
		if cfg.IsMySQL5 {
			// MySQL 5.7 requires TABLE repositories for multi-source replication (FOR CHANNEL);
			// MySQL 8.0+ uses TABLE by default and MySQL 8.3/8.4 removes these directives.
			out = append(out, "master-info-repository = TABLE", "relay-log-info-repository = TABLE")
		}
		if cfg.ReadOnly {
			out = append(out, "read-only = 1")
		}
		if cfg.SkipReplicaStart {
			if cfg.UseNewSyntax {
				out = append(out, "skip-replica-start")
			} else {
				out = append(out, "skip-slave-start")
			}
		}
		for _, dbSpec := range cfg.ReplicateDoDBs {
			if dbSpec == "" {
				continue
			}
			out = append(out, "replicate-wild-do-table = "+formatMySQLWildDoTableDirective(dbSpec))
		}
		return out
	})
}

// UpdateMySQLReplicaStartup 保留已有的全局和其他通道过滤规则。
func (m *Manager) UpdateMySQLReplicaStartup(ctx context.Context, instance string, paused *bool, modern bool, removedChannel *string) error {
	current, err := m.DatabaseInstanceSettings(ctx, "mysql", instance)
	if err != nil {
		return err
	}
	updated := editMySQLReplicaStartup(current.Content, paused, modern, removedChannel)
	if updated == current.Content {
		return nil
	}
	return m.SaveDatabaseInstanceSettings(ctx, "mysql", instance, updated, current.Revision)
}

func editMySQLReplicaStartup(content string, paused *bool, modern bool, removedChannel *string) string {
	updated := content
	if paused != nil {
		updated = editMySQLSectionKeys(content, map[string]bool{"skip_slave_start": true, "skip_replica_start": true}, func(string) []string {
			if !*paused {
				return nil
			}
			if modern {
				return []string{"skip-replica-start"}
			}
			return []string{"skip-slave-start"}
		})
	}
	if removedChannel != nil {
		var lines []string
		inServer := false
		for line := range strings.SplitSeq(updated, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "[") {
				inServer = trimmed == "[mysqld]" || trimmed == "[server]"
			}
			key, value := databaseDirective("mysql", trimmed)
			channel, _, scoped := strings.Cut(value, ":")
			if inServer && scoped && channel == *removedChannel && (key == "replicate_do_db" || key == "replicate_wild_do_table") {
				continue
			}
			lines = append(lines, line)
		}
		updated = strings.Join(lines, "\n")
	}
	return updated
}

func formatMySQLWildDoTableDirective(spec string) string {
	esc := func(dbName string) string {
		r := strings.NewReplacer(`\`, `\\`, `_`, `\_`, `%`, `\%`)
		return r.Replace(dbName) + ".%"
	}
	if ch, dbName, ok := strings.Cut(spec, ":"); ok {
		return ch + ":" + esc(dbName)
	}
	return esc(spec)
}

func editMySQLSectionKeys(content string, managed map[string]bool, render func(binlogPath string) []string) string {
	var lines []string
	var binlogPath string
	server := false
	rawLines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	for _, raw := range rawLines {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "[") {
			server = trimmed == "[mysqld]" || trimmed == "[server]"
		} else if server && trimmed != "" && !strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, ";") {
			key, value := databaseDirective("mysql", trimmed)
			if key == "log_bin" {
				binlogPath = value
			}
			if managed[key] {
				continue
			}
		}
		lines = append(lines, raw)
	}
	if !server {
		hasSection := false
		for _, line := range lines {
			t := strings.TrimSpace(line)
			if t == "[mysqld]" || t == "[server]" {
				hasSection = true
				break
			}
		}
		if !hasSection {
			lines = append(lines, "", "[mysqld]")
		}
	}
	lines = insertIntoMySQLServerSection(lines, render(binlogPath))
	return strings.TrimLeft(strings.Join(lines, "\n"), "\n") + "\n"
}

func insertIntoMySQLServerSection(lines, additions []string) []string {
	if len(additions) == 0 {
		return lines
	}
	sectionStart := -1
	sectionEnd := len(lines)
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			if sectionStart >= 0 {
				sectionEnd = i
				break
			}
			if t == "[mysqld]" || t == "[server]" {
				sectionStart = i
			}
		}
	}
	if sectionStart < 0 {
		return append(lines, additions...)
	}
	for sectionEnd > sectionStart+1 && strings.TrimSpace(lines[sectionEnd-1]) == "" {
		sectionEnd--
	}
	out := make([]string, 0, len(lines)+len(additions))
	out = append(out, lines[:sectionEnd]...)
	out = append(out, additions...)
	out = append(out, lines[sectionEnd:]...)
	return out
}

// ReadMySQLCACert safely reads the public CA certificate configured for a local MySQL instance.
func ReadMySQLCACert(row DatabaseInstance, sslCAPath string) (string, error) {
	if row.DataDir == "" {
		return "", nil
	}
	candidate := strings.TrimSpace(sslCAPath)
	if candidate == "" {
		candidate = "ca.pem"
	}
	var rel string
	switch {
	case strings.HasPrefix(candidate, "/var/lib/mysql/"):
		rel = strings.TrimPrefix(candidate, "/var/lib/mysql/")
	case !filepath.IsAbs(candidate):
		rel = candidate
	default:
		cleanDir := filepath.Clean(row.DataDir) + string(filepath.Separator)
		if !strings.HasPrefix(filepath.Clean(candidate), cleanDir) {
			return "", nil
		}
		rel = strings.TrimPrefix(filepath.Clean(candidate), cleanDir)
	}
	hostPath, err := resolveInsideDir(row.DataDir, rel)
	if err != nil {
		return "", nil
	}
	data, err := os.ReadFile(hostPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if len(data) == 0 || len(data) > mysqlReplMaxCACertBytes {
		return "", nil
	}
	if block, _ := pem.Decode(data); block == nil {
		return "", nil
	}
	return strings.TrimSpace(string(data)) + "\n", nil
}

func mysqlReplicaCAFileNameForChannel(channel string) string {
	trimmed := strings.TrimSpace(channel)
	if trimmed == "" {
		return mysqlReplicaCAFilePrefix + ".pem"
	}
	clean := safeChannelFilePattern.ReplaceAllString(trimmed, "_")
	return mysqlReplicaCAFilePrefix + "-" + clean + ".pem"
}

// MySQLReplicaCAContainerPath returns the expected CA cert path inside the MySQL container for a channel.
func MySQLReplicaCAContainerPath(row DatabaseInstance, channel string) (string, bool) {
	if row.DataDir == "" {
		return "", false
	}
	fileName := mysqlReplicaCAFileNameForChannel(channel)
	target, err := resolveInsideDir(row.DataDir, fileName)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(target)
	if err != nil || info.Size() == 0 {
		return "", false
	}
	return mysqlReplicaCAContainerDir + "/" + fileName, true
}

// MySQLReplicaCAContainerPathTarget returns the container-side path where a channel's CA cert will be stored.
func MySQLReplicaCAContainerPathTarget(channel string) string {
	return mysqlReplicaCAContainerDir + "/" + mysqlReplicaCAFileNameForChannel(channel)
}

// SaveMySQLReplicaCACert validates and writes a master CA certificate into the replica data directory.
func SaveMySQLReplicaCACert(row DatabaseInstance, channel, caPEM string) (containerPath string, hostPath string, err error) {
	if row.DataDir == "" {
		return "", "", localize.Error("error.database_instance_does_not_exist")
	}
	trimmed := strings.TrimSpace(caPEM)
	if trimmed == "" || len(trimmed) > mysqlReplMaxCACertBytes {
		return "", "", localize.Error("error.the_ca_file_is_invalid")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(trimmed)) {
		return "", "", localize.Error("error.the_ca_file_is_invalid")
	}
	fileName := mysqlReplicaCAFileNameForChannel(channel)
	target, err := resolveInsideDir(row.DataDir, fileName)
	if err != nil {
		return "", "", err
	}
	if err := writeAtomicOwnedFile(target, []byte(trimmed+"\n"), 0644, row.DataDir); err != nil {
		return "", "", err
	}
	return mysqlReplicaCAContainerDir + "/" + fileName, target, nil
}

// RemoveMySQLReplicaCACert cleans up any previously saved replica CA certificate file for a channel.
func RemoveMySQLReplicaCACert(row DatabaseInstance, channel string) error {
	if row.DataDir == "" {
		return nil
	}
	target, err := resolveInsideDir(row.DataDir, mysqlReplicaCAFileNameForChannel(channel))
	if err != nil {
		return nil
	}
	err = os.Remove(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func resolveInsideDir(baseDir, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.ContainsRune(rel, 0) {
		return "", pathsafe.ErrProtected
	}
	cleanBase := filepath.Clean(baseDir)
	realBase, err := filepath.EvalSymlinks(cleanBase)
	if err != nil {
		realBase = cleanBase
	}
	joined := filepath.Clean(filepath.Join(cleanBase, rel))
	if !pathsafe.Contains(cleanBase, joined) || joined == cleanBase {
		return "", pathsafe.ErrProtected
	}
	parentReal, err := filepath.EvalSymlinks(filepath.Dir(joined))
	if err == nil {
		candidate := filepath.Join(parentReal, filepath.Base(joined))
		if !pathsafe.Contains(realBase, candidate) {
			return "", pathsafe.ErrProtected
		}
		if resolved, err := filepath.EvalSymlinks(joined); err == nil && !pathsafe.Contains(realBase, resolved) {
			return "", pathsafe.ErrProtected
		}
		return candidate, nil
	}
	return joined, nil
}

// EnsureMySQLServerTLS ensures ca.pem / server-cert.pem / server-key.pem exist and are configured in my.cnf
// without enabling global require_secure_transport so existing plaintext clients keep working.
func (m *Manager) EnsureMySQLServerTLS(ctx context.Context, instance string, restart bool) (caPEM string, changed bool, restarted bool, err error) {
	if instance == "" {
		instance = "default"
	}
	row, err := m.DatabaseInstance(ctx, "mysql", instance)
	if err != nil {
		return "", false, false, err
	}
	if row.ContainerID == "" || row.DataDir == "" {
		return "", false, false, localize.Error("error.database_instance_does_not_exist")
	}
	caPEM, filesUpdated, err := ensureMySQLServerCertFiles(row.DataDir)
	if err != nil {
		return "", false, false, err
	}
	settings, err := m.DatabaseInstanceSettings(ctx, "mysql", instance)
	if err != nil {
		return "", false, false, err
	}
	updatedContent := editMySQLSectionKeys(settings.Content, map[string]bool{
		"ssl_ca":   true,
		"ssl_cert": true,
		"ssl_key":  true,
	}, func(string) []string {
		return []string{
			"ssl-ca = /var/lib/mysql/ca.pem",
			"ssl-cert = /var/lib/mysql/server-cert.pem",
			"ssl-key = /var/lib/mysql/server-key.pem",
		}
	})
	if updatedContent != settings.Content || settings.Missing {
		if err := m.changeDatabaseInstanceSettings(ctx, "mysql", instance, settings.Revision, func(string) (string, error) {
			return updatedContent, nil
		}); err != nil {
			return "", false, false, err
		}
		filesUpdated = true
	}
	changed = filesUpdated
	if filesUpdated && restart && row.Running {
		if err := m.DatabaseInstanceAction(ctx, "mysql", instance, "restart"); err != nil {
			return "", changed, false, err
		}
		restarted = true
	}
	return caPEM, changed, restarted, nil
}

func ensureMySQLServerCertFiles(dataDir string) (string, bool, error) {
	caPath, err := resolveInsideDir(dataDir, "ca.pem")
	if err != nil {
		return "", false, err
	}
	certPath, err := resolveInsideDir(dataDir, "server-cert.pem")
	if err != nil {
		return "", false, err
	}
	keyPath, err := resolveInsideDir(dataDir, "server-key.pem")
	if err != nil {
		return "", false, err
	}
	caKeyPath, err := resolveInsideDir(dataDir, "ca-key.pem")
	if err != nil {
		return "", false, err
	}
	if caBytes, err := os.ReadFile(caPath); err == nil {
		pool := x509.NewCertPool()
		srvBytes, certErr := os.ReadFile(certPath)
		_, keyErr := os.Stat(keyPath)
		if pool.AppendCertsFromPEM(caBytes) && certErr == nil && keyErr == nil {
			if block, _ := pem.Decode(srvBytes); block != nil {
				if parsed, pErr := x509.ParseCertificate(block.Bytes); pErr == nil {
					if parsed.Issuer.CommonName != "EzPanel-MySQL-CA" || parsed.PublicKeyAlgorithm == x509.RSA {
						return strings.TrimSpace(string(caBytes)) + "\n", false, nil
					}
				}
			}
		}
	}

	caPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", false, err
	}
	now := time.Now().UTC()
	caSerial, err := randSerialNumber()
	if err != nil {
		return "", false, err
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          caSerial,
		Subject:               pkix.Name{CommonName: "EzPanel-MySQL-CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caPriv.PublicKey, caPriv)
	if err != nil {
		return "", false, err
	}
	caKeyDER := x509.MarshalPKCS1PrivateKey(caPriv)

	srvPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", false, err
	}
	srvSerial, err := randSerialNumber()
	if err != nil {
		return "", false, err
	}
	srvTmpl := &x509.Certificate{
		SerialNumber:          srvSerial,
		Subject:               pkix.Name{CommonName: "EzPanel-MySQL-Server"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caTmpl, &srvPriv.PublicKey, caPriv)
	if err != nil {
		return "", false, err
	}
	srvKeyDER := x509.MarshalPKCS1PrivateKey(srvPriv)

	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: caKeyDER})
	srvPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER})
	srvKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: srvKeyDER})

	if err := writeAtomicOwnedFile(caPath, caPEM, 0644, dataDir); err != nil {
		return "", false, err
	}
	if err := writeAtomicOwnedFile(caKeyPath, caKeyPEM, 0600, dataDir); err != nil {
		return "", false, err
	}
	if err := writeAtomicOwnedFile(certPath, srvPEM, 0644, dataDir); err != nil {
		return "", false, err
	}
	if err := writeAtomicOwnedFile(keyPath, srvKeyPEM, 0600, dataDir); err != nil {
		return "", false, err
	}
	return strings.TrimSpace(string(caPEM)) + "\n", true, nil
}

func randSerialNumber() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

func writeAtomicOwnedFile(path string, data []byte, mode os.FileMode, ownerSource string) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".ezpanel-tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if os.Geteuid() == 0 && ownerSource != "" {
		if info, statErr := os.Stat(ownerSource); statErr == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok {
				if err := tmp.Chown(int(st.Uid), int(st.Gid)); err != nil {
					_ = tmp.Close()
					return err
				}
			}
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
