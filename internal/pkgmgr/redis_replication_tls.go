package pkgmgr

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const redisTLSContainerPort = "6380"
const redisServerTLSDir = ".ezpanel-replication-server"
const redisClientTLSDirPrefix = ".ezpanel-replication-client-"

type RedisReplicationTLS struct {
	CA   string `json:"ca"`
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

type redisTLSBinding struct {
	Host   string
	Port   int
	Client RedisReplicationTLS
}

var redisBenchmarkPrefix = netip.MustParsePrefix("198.18.0.0/15")

func IsRedisPublicReplicationIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.Is4() && addr.IsGlobalUnicast() && !IsRedisReplicationAddress(addr) &&
		!redisBenchmarkPrefix.Contains(addr) && addr.As4()[0] < 224
}

func (m *Manager) redisTLSBindingPath(instance string) string {
	return filepath.Join(m.databaseInstanceRoot("redis", instance), ".state", "replication-tls.json")
}

func (m *Manager) redisReplicationTLSPort(instance string) int {
	_, port := m.RedisReplicationTLSEndpoint(instance)
	return port
}

// RedisReplicationTLSEndpoint 返回绑定地址和端口，不返回客户端证书。
func (m *Manager) RedisReplicationTLSEndpoint(instance string) (host string, port int) {
	var binding redisTLSBinding
	raw, err := os.ReadFile(m.redisTLSBindingPath(instance))
	if err == nil && json.Unmarshal(raw, &binding) == nil && binding.Port > 0 && binding.Port <= 65535 {
		return binding.Host, binding.Port
	}
	return "", 0
}

func (info containerInfo) redisReplicationTLSPort() int {
	for _, binding := range info.HostConfig.PortBindings[redisTLSContainerPort+"/tcp"] {
		if binding.HostIP == "0.0.0.0" {
			port, _ := strconv.Atoi(binding.HostPort)
			return port
		}
	}
	return 0
}

func (m *Manager) EnableRedisReplicationTLS(ctx context.Context, instance, revision, config, host string, port int, peers string) (int, RedisReplicationTLS, error) {
	var binding redisTLSBinding
	err := m.ApplicationChange("redis", func() error {
		row, err := m.DatabaseInstance(ctx, "redis", instance)
		if err != nil {
			return err
		}
		if !row.Running || m.syncDBPort == nil || peers == "" {
			return errors.New("公网 Redis TLS 复制需要运行中的主库和从库防火墙白名单")
		}
		current, err := m.DatabaseInstanceSettings(ctx, "redis", instance)
		if err != nil {
			return err
		}
		if current.Revision != revision {
			return errors.New("Redis 配置已改变，请刷新后重试")
		}
		if RedisConfigHasIncludes(current.Content) {
			return errors.New("Redis 使用 include，请通过完整配置管理公网 TLS")
		}
		bindingPath := m.redisTLSBindingPath(instance)
		raw, err := os.ReadFile(bindingPath)
		fresh := errors.Is(err, os.ErrNotExist)
		serverConfig := redisManagedServerTLSConfig()
		if fresh {
			if redisConfigHasTLS(current.Content) {
				return errors.New("主库已有 TLS 配置，请先核对监听端口与证书")
			}
			if port != 0 {
				return errors.New("首次启用公网 Redis TLS 时端口由面板自动分配")
			}
			listener, err := net.Listen("tcp4", "0.0.0.0:0")
			if err != nil {
				return err
			}
			port = listener.Addr().(*net.TCPAddr).Port
			_ = listener.Close()
			if port == row.Port {
				return errors.New("公网 TLS 端口须与 Redis 普通端口不同")
			}
			server, client, err := newRedisReplicationTLS(net.ParseIP(host))
			if err != nil {
				return err
			}
			if err := writeRedisTLSFiles(row.DataDir, redisServerTLSDir, server); err != nil {
				return err
			}
			binding = redisTLSBinding{Host: host, Port: port, Client: client}
			raw, err = json.Marshal(binding)
			if err != nil {
				return err
			}
		} else {
			if err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &binding); err != nil {
				return err
			}
			if binding.Host != host || port != 0 && binding.Port != port {
				return fmt.Errorf("此实例的公网 TLS 已使用 %s:%d，请继续使用该地址或端口", binding.Host, binding.Port)
			}
			if !redisHasManagedServerTLS(current.Content) && (row.ReplicationTLSPort != 0 || redisConfigHasTLS(current.Content)) {
				return errors.New("公网 Redis TLS 监听配置已被修改，请先恢复原配置")
			}
		}

		info, exists, err := m.inspectContainer(ctx, row.ContainerID)
		if err != nil || !exists {
			return errors.Join(err, errors.New("无法确认 Redis 主库容器状态"))
		}
		firewallID := instance + "-tls"
		if err := m.syncDBPort(ctx, "redis", firewallID, binding.Port, true, peers, info.redisReplicationTLSPort() != 0); err != nil {
			return err
		}
		rollback := func(cause error) error {
			if fresh {
				cause = errors.Join(cause, writeHostConfig(bindingPath, nil),
					m.syncDBPort(context.WithoutCancel(ctx), "redis", firewallID, 0, false, "", false))
			}
			return cause
		}
		if !redisHasManagedServerTLS(current.Content) {
			config = strings.TrimRight(config, "\n") + "\n" + serverConfig
		}
		if fresh {
			if err := writeHostConfig(bindingPath, raw); err != nil {
				return rollback(err)
			}
		}
		if config != current.Content {
			if err := writeAtomicOwnedFile(current.Path, []byte(config), 0644, ""); err != nil {
				return rollback(err)
			}
		}
		if _, err := m.applyLegacyDatabaseConfig(ctx, "redis", instance, row.ContainerHost, info); err != nil {
			return rollback(errors.Join(err, writeAtomicOwnedFile(current.Path, []byte(current.Content), 0644, "")))
		}
		return nil
	})
	return binding.Port, binding.Client, err
}

// RotateRedisReplicationTLS keeps the published port and firewall unchanged.
func (m *Manager) RotateRedisReplicationTLS(ctx context.Context, instance, currentHost, host string, commit func(int, RedisReplicationTLS) error) error {
	return m.ApplicationChange("redis", func() error {
		row, err := m.DatabaseInstance(ctx, "redis", instance)
		if err != nil {
			return err
		}
		bindingPath := m.redisTLSBindingPath(instance)
		raw, err := os.ReadFile(bindingPath)
		if err != nil {
			return err
		}
		var binding redisTLSBinding
		if err := json.Unmarshal(raw, &binding); err != nil {
			return err
		}
		if !row.Running || binding.Port <= 0 || row.ReplicationTLSPort != binding.Port {
			return errors.New("请先启动主库并确认已发布原公网 TLS 端口")
		}
		if binding.Host == host {
			return commit(binding.Port, binding.Client)
		}
		if binding.Host != currentHost {
			return errors.New("公网 TLS 地址已改变，请刷新后重试")
		}
		settings, err := m.DatabaseInstanceSettings(ctx, "redis", instance)
		if err != nil {
			return err
		}
		if !redisHasManagedServerTLS(settings.Content) {
			return errors.New("公网 Redis TLS 配置已被修改，请先核对监听配置")
		}
		dir, err := resolveInsideDir(row.DataDir, redisServerTLSDir)
		if err != nil {
			return err
		}
		var previous RedisReplicationTLS
		for name, value := range map[string]*string{"ca.pem": &previous.CA, "cert.pem": &previous.Cert, "key.pem": &previous.Key} {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return err
			}
			*value = string(data)
		}
		server, client, err := newRedisReplicationTLS(net.ParseIP(host))
		if err != nil {
			return err
		}
		binding.Host, binding.Client = host, client
		next, err := json.Marshal(binding)
		if err != nil {
			return err
		}
		if err := writeRedisTLSFiles(row.DataDir, redisServerTLSDir, server); err != nil {
			return errors.Join(err, writeRedisTLSFiles(row.DataDir, redisServerTLSDir, previous))
		}
		_, err = m.docker(ctx, 60*time.Second, "restart", row.ContainerID)
		if err == nil {
			err = m.waitDatabaseAfterConfig(ctx, "redis", row.ID, row.ContainerHost)
		}
		if err == nil {
			err = writeHostConfig(bindingPath, next)
		}
		if err == nil {
			err = commit(binding.Port, client)
		}
		if err != nil {
			restore := errors.Join(writeRedisTLSFiles(row.DataDir, redisServerTLSDir, previous), writeHostConfig(bindingPath, raw))
			if restore == nil {
				_, restore = m.docker(context.WithoutCancel(ctx), 60*time.Second, "restart", row.ContainerID)
			}
			return errors.Join(err, restore)
		}
		return nil
	})
}

func redisManagedServerTLSConfig() string {
	dir := "/data/" + redisServerTLSDir
	return "tls-port " + redisTLSContainerPort + "\ntls-cert-file " + dir + "/cert.pem\ntls-key-file " + dir +
		"/key.pem\ntls-ca-cert-file " + dir + "/ca.pem\ntls-auth-clients yes\ntls-protocols \"TLSv1.2 TLSv1.3\"\n"
}

func redisTLSConfigLines(content string) []string {
	var lines []string
	for line := range strings.SplitSeq(content, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(strings.ToLower(line), "tls-") {
			lines = append(lines, line)
		}
	}
	return lines
}

func redisConfigHasTLS(content string) bool {
	return len(redisTLSConfigLines(content)) != 0
}

func redisHasManagedServerTLS(content string) bool {
	return !RedisConfigHasIncludes(content) && slices.Equal(redisTLSConfigLines(content), redisTLSConfigLines(redisManagedServerTLSConfig()))
}

func (m *Manager) removeRedisReplicationTLSPort(ctx context.Context, instance string) error {
	if m.redisReplicationTLSPort(instance) == 0 {
		return nil
	}
	if err := writeHostConfig(m.redisTLSBindingPath(instance), nil); err != nil {
		return err
	}
	path := m.databaseConfigPath("redis", instance)
	data, err := os.ReadFile(path)
	if err == nil && strings.Contains(string(data), redisManagedServerTLSConfig()) {
		err = writeAtomicOwnedFile(path, []byte(strings.Replace(string(data), redisManagedServerTLSConfig(), "", 1)), 0644, "")
	}
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if m.syncDBPort != nil {
		err = errors.Join(err, m.syncDBPort(ctx, "redis", instance+"-tls", 0, false, "", false))
	}
	return err
}

func (m *Manager) DisableRedisReplicationTLS(ctx context.Context, instance string) error {
	return m.ApplicationChange("redis", func() error {
		bindingPath := m.redisTLSBindingPath(instance)
		binding, err := os.ReadFile(bindingPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		row, err := m.DatabaseInstance(ctx, "redis", instance)
		if err != nil {
			return err
		}
		if row.ContainerID == "" {
			return m.removeRedisReplicationTLSPort(ctx, instance)
		}
		current, err := m.DatabaseInstanceSettings(ctx, "redis", instance)
		if err != nil {
			return err
		}
		managed := redisManagedServerTLSConfig()
		if !redisHasManagedServerTLS(current.Content) || !strings.Contains(current.Content, managed) {
			return errors.New("公网 Redis TLS 配置已被修改，请先核对监听配置")
		}
		info, exists, err := m.inspectContainer(ctx, row.ContainerID)
		if err != nil || !exists {
			return errors.Join(err, errors.New("无法确认 Redis 主库容器状态"))
		}
		if m.syncDBPort != nil {
			if err := m.syncDBPort(ctx, "redis", instance+"-tls", 0, false, "", false); err != nil {
				return err
			}
		}
		if err := writeHostConfig(bindingPath, nil); err != nil {
			return err
		}
		updated := strings.Replace(current.Content, managed, "", 1)
		if err := writeAtomicOwnedFile(current.Path, []byte(updated), 0644, ""); err != nil {
			return errors.Join(err, writeHostConfig(bindingPath, binding))
		}
		if row.Running {
			if _, err := m.applyLegacyDatabaseConfig(ctx, "redis", instance, row.ContainerHost, info); err != nil {
				return errors.Join(err, writeHostConfig(bindingPath, binding), writeAtomicOwnedFile(current.Path, []byte(current.Content), 0644, ""))
			}
		}
		return nil
	})
}

// RedisReplicationClientPaths 为每套证书使用独立路径，避免接入失败时覆盖现有从库的凭据。
func RedisReplicationClientPaths(row DatabaseInstance, bundle RedisReplicationTLS) (string, error) {
	digest := sha256.Sum256([]byte(bundle.Cert))
	dir := fmt.Sprintf("%s%x", redisClientTLSDirPrefix, digest[:])
	if err := writeRedisTLSFiles(row.DataDir, dir, bundle); err != nil {
		return "", err
	}
	return "/data/" + dir, nil
}

func writeRedisTLSFiles(dataDir, name string, bundle RedisReplicationTLS) error {
	dir, err := resolveInsideDir(dataDir, name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		info, err := os.Stat(dataDir)
		if err != nil {
			return err
		}
		if owner, ok := info.Sys().(*syscall.Stat_t); ok {
			if err := os.Chown(dir, int(owner.Uid), int(owner.Gid)); err != nil {
				return err
			}
		}
	}
	for file, value := range map[string]string{"ca.pem": bundle.CA, "cert.pem": bundle.Cert, "key.pem": bundle.Key} {
		if err := writeAtomicOwnedFile(filepath.Join(dir, file), []byte(value), 0600, dataDir); err != nil {
			return err
		}
	}
	return nil
}

func newRedisReplicationTLS(host net.IP) (server, client RedisReplicationTLS, err error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return server, client, err
	}
	serial, err := randSerialNumber()
	if err != nil {
		return server, client, err
	}
	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "EzPanel Redis Replication CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(5, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caBytes, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return server, client, err
	}
	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caBytes}))
	issue := func(name string, ip net.IP, usage x509.ExtKeyUsage) (RedisReplicationTLS, error) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return RedisReplicationTLS{}, err
		}
		id, err := randSerialNumber()
		if err != nil {
			return RedisReplicationTLS{}, err
		}
		leaf := &x509.Certificate{
			SerialNumber: id, Subject: pkix.Name{CommonName: name},
			NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage},
		}
		if ip != nil {
			leaf.IPAddresses = []net.IP{ip}
		}
		cert, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
		if err != nil {
			return RedisReplicationTLS{}, err
		}
		keyDER, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return RedisReplicationTLS{}, err
		}
		return RedisReplicationTLS{
			CA: caPEM, Cert: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})),
			Key: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
		}, nil
	}
	server, err = issue("EzPanel Redis Primary", host, x509.ExtKeyUsageServerAuth)
	if err != nil {
		return server, client, err
	}
	client, err = issue("EzPanel Redis Replica", nil, x509.ExtKeyUsageClientAuth)
	return server, client, err
}
