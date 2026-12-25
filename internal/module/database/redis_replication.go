package database

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	redisPairingPrefix      = "EZREDIS1:"
	redisPairingMaxDecoded  = 16 * 1024
	redisPairingMaxTokenLen = 32 * 1024
)

type redisPairingPayload struct {
	Version  int                         `json:"v"`
	Host     string                      `json:"h"`
	Port     int                         `json:"p"`
	Password string                      `json:"pw,omitempty"`
	Username string                      `json:"u,omitempty"`
	TLS      *pkgmgr.RedisReplicationTLS `json:"tls,omitempty"`
}

type redisReplicaPeer struct {
	ID     string `json:"id"`
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	State  string `json:"state"`
	Offset int64  `json:"offset"`
	Lag    int    `json:"lag"`
}

type redisReplicationStatusDTO struct {
	Instance              string             `json:"instance"`
	Running               bool               `json:"running"`
	Port                  int                `json:"port"`
	RemoteAccess          bool               `json:"remoteAccess"`
	PasswordConfigured    bool               `json:"passwordConfigured"`
	Role                  string             `json:"role"`
	ConnectedSlaves       int                `json:"connectedSlaves"`
	Slaves                []redisReplicaPeer `json:"slaves"`
	MasterHost            string             `json:"masterHost,omitempty"`
	MasterPort            int                `json:"masterPort,omitempty"`
	MasterLinkStatus      string             `json:"masterLinkStatus,omitempty"`
	MasterLastIOSeconds   int                `json:"masterLastIOSeconds"`
	MasterSyncInProgress  bool               `json:"masterSyncInProgress"`
	MasterReplOffset      int64              `json:"masterReplOffset"`
	SlaveReplOffset       int64              `json:"slaveReplOffset"`
	SlaveReadOnly         bool               `json:"slaveReadOnly"`
	ConfiguredReplicaHost string             `json:"configuredReplicaHost,omitempty"`
	ConfiguredReplicaPort int                `json:"configuredReplicaPort,omitempty"`
	HasSavedPairing       bool               `json:"hasSavedPairing"`
	StateKnown            bool               `json:"stateKnown"`
	StatusError           string             `json:"statusError,omitempty"`
	SavedPairingHost      string             `json:"savedPairingHost,omitempty"`
	SavedPairingPort      int                `json:"savedPairingPort,omitempty"`
	SavedPairingPublicTLS bool               `json:"savedPairingPublicTLS,omitempty"`
	PublicTLSSupported    bool               `json:"publicTLSSupported"`
	ReplicationTLSHost    string             `json:"replicationTlsHost,omitempty"`
	ReplicationTLSPort    int                `json:"replicationTlsPort,omitempty"`
}

type savedRedisPairingRecord struct {
	Host      string                         `json:"host"`
	Port      int                            `json:"port"`
	TokenEnc  string                         `json:"tokenEnc"`
	Replicas  map[string]redisPairingReplica `json:"replicas,omitempty"`
	Unmanaged bool                           `json:"unmanaged,omitempty"`
}

type redisPairingReplica struct {
	Peers string `json:"peers,omitempty"`
	TLS   bool   `json:"tls,omitempty"`
}

func redisPairingSettingKey(instance string) string {
	if instance == "" {
		instance = "default"
	}
	return "redis.replication.pair." + instance
}

func (m *Module) loadSavedRedisPairing(ctx context.Context, instance string) (token, host string, port int) {
	if m.db == nil {
		return "", "", 0
	}
	var setting store.Setting
	if err := m.db.WithContext(ctx).First(&setting, "key = ?", redisPairingSettingKey(instance)).Error; err != nil {
		return "", "", 0
	}
	var rec savedRedisPairingRecord
	if err := json.Unmarshal([]byte(setting.Value), &rec); err != nil || rec.TokenEnc == "" {
		return "", "", 0
	}
	plain, err := store.Decrypt(m.cfg.AESKey, rec.TokenEnc)
	if err != nil {
		return "", "", 0
	}
	return plain, rec.Host, rec.Port
}

func (m *Module) saveRedisPairing(ctx context.Context, instance, host string, port int, token string, replicas map[string]string, publicTLS bool) error {
	enc, err := store.Encrypt(m.cfg.AESKey, token)
	if err != nil {
		return err
	}
	record := savedRedisPairingRecord{}
	var saved store.Setting
	db := m.db.WithContext(ctx)
	if err := db.First(&saved, "key = ?", redisPairingSettingKey(instance)).Error; err == nil {
		if err := json.Unmarshal([]byte(saved.Value), &record); err != nil {
			return err
		}
		record.Unmanaged = record.Unmanaged || len(record.Replicas) == 0
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	record.Host, record.Port, record.TokenEnc = host, port, enc
	record.Unmanaged = record.Unmanaged || len(replicas) == 0
	if record.Replicas == nil {
		record.Replicas = map[string]redisPairingReplica{}
	}
	for ref, peers := range replicas {
		previous := record.Replicas[ref]
		merged := strings.Fields(previous.Peers + " " + peers)
		slices.Sort(merged)
		record.Replicas[ref] = redisPairingReplica{Peers: strings.Join(slices.Compact(merged), " "), TLS: publicTLS}
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return db.Save(&store.Setting{
		Key: redisPairingSettingKey(instance), Value: string(raw),
	}).Error
}

func (m *Module) redisReplicationRoutes(r *gin.RouterGroup) {
	g := r.Group("/instances/redis/:instance/replication")
	g.GET("", m.redisReplicationStatus)
	g.POST("/pair", m.redisCreatePair)
	g.POST("/pair/reveal", m.redisRevealPair)
	g.POST("/pair/rotate", m.redisRotatePair)
	g.DELETE("/pair/replicas/:ref", m.deleteRedisPairingReplica)
	g.POST("/check-join", m.redisCheckJoin)
	g.POST("/inspect", m.redisInspectPair)
	g.POST("/join", m.redisJoinReplica)
	g.POST("/promote", m.redisPromoteToMaster)
	g.PUT("/readonly", m.redisSetReadOnly)
	r.GET("/instances/redis/:instance/password", m.getRedisInstancePassword)
	r.PUT("/instances/redis/:instance/password", m.updateRedisInstancePassword)
}

func (m *Module) getRedisInstancePassword(c *gin.Context) {
	instance := strings.TrimSpace(c.Param("instance"))
	if instance == "" {
		instance = "default"
	}
	ctx := c.Request.Context()
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	_, password, err := m.loadLocalRedisCredentials(ctx, row)
	if err != nil {
		// Fall back to disk password file if SQLite setting is not initialized yet.
		diskPw, dErr := m.packages.DatabaseInstancePassword("redis", row.ID)
		if dErr != nil {
			response.FailError(c, response.System, err)
			return
		}
		password = diskPw
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"password": password})
}

func (m *Module) updateRedisInstancePassword(c *gin.Context) {
	instance := strings.TrimSpace(c.Param("instance"))
	if instance == "" {
		instance = "default"
	}
	var in struct {
		Password string `json:"password"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if strings.ContainsAny(in.Password, "\x00\r\n") {
		response.FailEvent(c, response.Invalid, "api.redis_password_no_newline")
		return
	}
	ctx := c.Request.Context()
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	entry, _, err := m.loadLocalRedisCredentials(ctx, row)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	key := "database.redis.local"
	entry.InstanceID = ""
	if row.ID != "default" {
		key = "database.redis.redis-" + row.ID
		entry.InstanceID = row.ID
	}
	saveSetting := func() error {
		next := entry
		if in.Password == "" {
			next.PasswordEnc = ""
		} else {
			enc, err := store.Encrypt(m.cfg.AESKey, in.Password)
			if err != nil {
				return err
			}
			next.PasswordEnc = enc
		}
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		return m.db.WithContext(ctx).Save(&store.Setting{Key: key, Value: string(raw)}).Error
	}
	if err := m.packages.ApplicationChange("redis", func() error {
		return m.syncLocalRedisPassword(ctx, entry, in.Password, saveSetting)
	}); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"password": in.Password})
}

func encodeRedisPairingToken(p redisPairingPayload) (string, error) {
	p.Version = 1
	if p.TLS != nil {
		p.Version = 2
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return "", err
	}
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return "", err
	}
	if err := gz.Close(); err != nil {
		return "", err
	}
	return redisPairingPrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

func decodeRedisPairingToken(raw string) (redisPairingPayload, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > redisPairingMaxTokenLen || !strings.HasPrefix(trimmed, redisPairingPrefix) {
		return redisPairingPayload{}, errors.New("无效的 Redis 主从配对令牌")
	}
	enc := strings.TrimSpace(strings.TrimPrefix(trimmed, redisPairingPrefix))
	data, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		data, err = base64.URLEncoding.DecodeString(enc)
	}
	if err != nil {
		return redisPairingPayload{}, errors.New("无法解码 Redis 主从配对令牌")
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return redisPairingPayload{}, errors.New("Redis 配对令牌格式损坏")
	}
	defer gz.Close()
	decoded, err := io.ReadAll(io.LimitReader(gz, redisPairingMaxDecoded+1))
	if err != nil || len(decoded) > redisPairingMaxDecoded {
		return redisPairingPayload{}, errors.New("Redis 配对令牌内容超限")
	}
	var p redisPairingPayload
	if err := json.Unmarshal(decoded, &p); err != nil || p.TLS == nil && p.Version != 1 || p.TLS != nil && p.Version != 2 {
		return redisPairingPayload{}, errors.New("不支持的 Redis 配对令牌版本")
	}
	p.Host = strings.TrimSpace(p.Host)
	if p.Host == "" || p.Port <= 0 || p.Port > 65535 || strings.ContainsAny(p.Host, " \t\r\n") {
		return redisPairingPayload{}, errors.New("Redis 配对令牌中的主库地址或端口无效")
	}
	return p, nil
}

func (m *Module) loadLocalRedisCredentials(ctx context.Context, row pkgmgr.DatabaseInstance) (noSQLConnection, string, error) {
	key := "database.redis.local"
	if row.ID != "default" {
		key = "database.redis.redis-" + row.ID
	}
	var setting store.Setting
	db := m.db.WithContext(ctx)
	if err := db.First(&setting, "key = ?", key).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		if row.ID == "default" {
			_, err = m.ensureNoSQLLocal(ctx, "redis")
		} else {
			err = m.syncNoSQLInstances(ctx, "redis", map[string]pkgmgr.DatabaseInstance{row.ID: row})
		}
		if err != nil {
			return noSQLConnection{}, "", err
		}
		if err := db.First(&setting, "key = ?", key).Error; err != nil {
			return noSQLConnection{}, "", err
		}
	} else if err != nil {
		return noSQLConnection{}, "", err
	}
	var entry noSQLConnection
	if err := json.Unmarshal([]byte(setting.Value), &entry); err != nil {
		return noSQLConnection{}, "", err
	}
	var password string
	if entry.PasswordEnc != "" {
		var err error
		password, err = store.Decrypt(m.cfg.AESKey, entry.PasswordEnc)
		if err != nil {
			return noSQLConnection{}, "", err
		}
	}
	entry.Host = "127.0.0.1"
	entry.Port = row.Port
	return entry, password, nil
}

func parseRedisReplicationInfo(raw string) redisReplicationStatusDTO {
	out := redisReplicationStatusDTO{
		MasterLastIOSeconds: -1,
		Slaves:              []redisReplicaPeer{},
	}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case k == "role":
			out.Role = v
		case k == "connected_slaves":
			out.ConnectedSlaves, _ = strconv.Atoi(v)
		case k == "master_host":
			out.MasterHost = v
		case k == "master_port":
			out.MasterPort, _ = strconv.Atoi(v)
		case k == "master_link_status":
			out.MasterLinkStatus = v
		case k == "master_last_io_seconds_ago":
			out.MasterLastIOSeconds, _ = strconv.Atoi(v)
		case k == "master_sync_in_progress":
			out.MasterSyncInProgress = v == "1"
		case k == "master_repl_offset":
			out.MasterReplOffset, _ = strconv.ParseInt(v, 10, 64)
		case k == "slave_repl_offset":
			out.SlaveReplOffset, _ = strconv.ParseInt(v, 10, 64)
		case k == "slave_read_only":
			out.SlaveReadOnly = v == "1"
		case strings.HasPrefix(k, "slave") && len(k) > 5 && k[5] >= '0' && k[5] <= '9':
			peer := redisReplicaPeer{ID: k}
			for _, part := range strings.Split(v, ",") {
				pk, pv, ok := strings.Cut(part, "=")
				if !ok {
					continue
				}
				switch pk {
				case "ip":
					peer.IP = pv
				case "port":
					peer.Port, _ = strconv.Atoi(pv)
				case "state":
					peer.State = pv
				case "offset":
					peer.Offset, _ = strconv.ParseInt(pv, 10, 64)
				case "lag":
					peer.Lag, _ = strconv.Atoi(pv)
				}
			}
			out.Slaves = append(out.Slaves, peer)
		}
	}
	return out
}

func parseRedisConfReplicaOf(content string) (host string, port int, readOnly bool) {
	readOnly = true
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "replica-read-only", "slave-read-only":
			readOnly = strings.EqualFold(fields[1], "yes")
		case "replicaof", "slaveof":
			if len(fields) < 3 {
				continue
			}
			p, err := strconv.Atoi(fields[2])
			if err == nil && p > 0 && p <= 65535 {
				host, port = fields[1], p
			}
		}
	}
	return
}

func updateRedisConfReplication(content, host string, port int, username, password string, readOnly *bool) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines)+4)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			fields := strings.Fields(trimmed)
			if len(fields) > 0 {
				cmd := strings.ToLower(fields[0])
				if cmd == "replicaof" || cmd == "slaveof" || cmd == "masterauth" || cmd == "masteruser" || (readOnly != nil && (cmd == "replica-read-only" || cmd == "slave-read-only")) {
					continue
				}
			}
		}
		out = append(out, line)
	}
	// Trim trailing blank lines cleanly before appending directives.
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if host != "" && port > 0 {
		out = append(out, fmt.Sprintf("replicaof %s %d", host, port))
		if username != "" {
			out = append(out, fmt.Sprintf("masteruser %q", username))
		}
		if password != "" {
			out = append(out, fmt.Sprintf("masterauth %q", password))
		}
		if readOnly != nil {
			if *readOnly {
				out = append(out, "replica-read-only yes")
			} else {
				out = append(out, "replica-read-only no")
			}
		}
	}
	return strings.Join(out, "\n") + "\n"
}

func (m *Module) collectRedisReplicationStatus(ctx context.Context, instance string) (redisReplicationStatusDTO, error) {
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err != nil {
		return redisReplicationStatusDTO{}, err
	}
	out := redisReplicationStatusDTO{
		Instance:            row.ID,
		Running:             row.Running,
		Port:                row.Port,
		RemoteAccess:        row.RemoteAccess,
		Role:                "unknown",
		MasterLastIOSeconds: -1,
		SlaveReadOnly:       true,
		Slaves:              []redisReplicaPeer{},
		PublicTLSSupported:  true,
	}
	out.ReplicationTLSHost, out.ReplicationTLSPort = m.packages.RedisReplicationTLSEndpoint(row.ID)
	checkStartupRole := false
	if settings, err := m.packages.DatabaseInstanceSettings(ctx, "redis", instance); err == nil {
		checkStartupRole = !pkgmgr.RedisConfigHasIncludes(settings.Content)
		out.ConfiguredReplicaHost, out.ConfiguredReplicaPort, out.SlaveReadOnly = parseRedisConfReplicaOf(settings.Content)
	} else {
		out.StatusError = "无法读取 Redis 启动配置"
	}
	token, pairHost, pairPort := m.loadSavedRedisPairing(ctx, row.ID)
	if token != "" {
		out.HasSavedPairing = true
		out.SavedPairingHost, out.SavedPairingPort = pairHost, pairPort
		if payload, err := decodeRedisPairingToken(token); err == nil {
			out.SavedPairingPublicTLS = payload.TLS != nil
		}
	}
	entry, password, credErr := m.loadLocalRedisCredentials(ctx, row)
	if credErr == nil {
		out.PasswordConfigured = password != ""
	}
	if !row.Running {
		return out, nil
	}
	if credErr != nil {
		out.StatusError = "无法读取本机 Redis 凭据"
		return out, nil
	}
	err = withRedisConnection(ctx, entry, password, "0", func(conn *redisConnection) error {
		reply, err := conn.cmd("INFO", "replication")
		if err != nil {
			return err
		}
		parsed := parseRedisReplicationInfo(fmt.Sprint(reply))
		out.Role = parsed.Role
		out.StateKnown = parsed.Role == "master" || parsed.Role == "slave"
		if !out.StateKnown {
			return errors.New("Redis 复制信息缺少有效角色")
		}
		out.ConnectedSlaves = parsed.ConnectedSlaves
		out.Slaves = parsed.Slaves
		out.MasterHost = parsed.MasterHost
		out.MasterPort = parsed.MasterPort
		out.MasterLinkStatus = parsed.MasterLinkStatus
		out.MasterLastIOSeconds = parsed.MasterLastIOSeconds
		out.MasterSyncInProgress = parsed.MasterSyncInProgress
		out.MasterReplOffset = parsed.MasterReplOffset
		out.SlaveReplOffset = parsed.SlaveReplOffset
		out.SlaveReadOnly = parsed.SlaveReadOnly
		return nil
	})
	if err != nil {
		out.StatusError = "无法读取 Redis 复制状态"
	} else if checkStartupRole && (out.MasterHost != out.ConfiguredReplicaHost || out.MasterPort != out.ConfiguredReplicaPort ||
		(out.Role == "slave") != (out.ConfiguredReplicaHost != "")) {
		out.StatusError = "Redis 当前复制角色与启动配置不一致，请检查状态并重试原操作"
	}
	return out, nil
}

func (m *Module) redisReplicationStatus(c *gin.Context) {
	instance := strings.TrimSpace(c.Param("instance"))
	status, err := m.collectRedisReplicationStatus(c.Request.Context(), instance)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, status)
}

// 明文 Redis 复制只接受私网地址，域名在从库侧解析后固定到通过校验的地址。
func redisPrivateHost(ctx context.Context, host string) (string, error) {
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return "", errors.New("无法解析 Redis 主库地址")
	}
	for _, address := range addresses {
		if pkgmgr.IsRedisReplicationAddress(address) {
			return address.Unmap().String(), nil
		}
	}
	return "", errors.New("Redis 主库地址须能从从库解析为私网或加密 VPN 地址，请填写数据库私网地址")
}

func redisReplicationHost(ctx context.Context, host string, publicTLS bool) (string, error) {
	if !publicTLS {
		return redisPrivateHost(ctx, host)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !pkgmgr.IsRedisPublicReplicationIP(ip) {
		return "", errors.New("公网 Redis TLS 复制需要填写主库公网 IPv4")
	}
	return ip.Unmap().String(), nil
}

func redisPairingTLSConfig(payload redisPairingPayload) (*tls.Config, error) {
	if payload.TLS == nil {
		return nil, nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(payload.TLS.CA)) {
		return nil, errors.New("配对码中的 Redis TLS CA 证书无效")
	}
	client, err := tls.X509KeyPair([]byte(payload.TLS.Cert), []byte(payload.TLS.Key))
	if err != nil {
		return nil, errors.New("配对码中的 Redis TLS 客户端证书无效")
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS12, ServerName: payload.Host, RootCAs: pool,
		Certificates: []tls.Certificate{client},
	}, nil
}

// 公网复制使用独立的客户端证书路径，保留旧配对使用的文件直至切换成功。
func redisReplicaTLSSettings(content, directory string) (string, [][2]string, error) {
	const managed = "/data/.ezpanel-replication-client-"
	wasManaged := strings.Contains(content, managed)
	if directory == "" && !wasManaged {
		return content, nil, nil
	}
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 || !strings.HasPrefix(strings.ToLower(fields[0]), "tls-") {
			continue
		}
		switch fields[0] {
		case "tls-replication":
			if wasManaged {
				continue
			}
		case "tls-ca-cert-file", "tls-cert-file", "tls-key-file":
			if len(fields) == 2 && strings.HasPrefix(fields[1], managed) {
				continue
			}
		}
		return "", nil, errors.New("从库已有独立 TLS 配置，请先核对证书和复制设置")
	}
	lines = slices.DeleteFunc(lines, func(line string) bool {
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "tls-")
	})
	next := strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
	directives := [][2]string{{"tls-replication", "no"}, {"tls-ca-cert-file", ""}, {"tls-cert-file", ""}, {"tls-key-file", ""}}
	if directory != "" {
		directives = [][2]string{{"tls-replication", "yes"}, {"tls-ca-cert-file", directory + "/ca.pem"},
			{"tls-cert-file", directory + "/cert.pem"}, {"tls-key-file", directory + "/key.pem"}}
		for _, directive := range directives {
			next += directive[0] + " " + directive[1] + "\n"
		}
	}
	return next, directives, nil
}

const redisReplicationUser = "ezpanel-replication"

// upsertRedisReplicationUser 原地更新复制账号行，避免重复生成配对码时因行序变化触发主库重启。
func upsertRedisReplicationUser(content, userLine string) (string, error) {
	rawLines := strings.Split(content, "\n")
	lines := make([]string, 0, len(rawLines)+1)
	replaced := false
	for _, line := range rawLines {
		fields := strings.Fields(line)
		if len(fields) > 1 && strings.EqualFold(fields[0], "aclfile") {
			return "", errors.New("主库已配置独立 ACL 文件，请在 ACL 文件创建复制账号后手动接入")
		}
		if len(fields) > 1 && strings.EqualFold(fields[0], "user") && fields[1] == redisReplicationUser {
			if !replaced {
				lines = append(lines, userLine)
				replaced = true
			}
			continue
		}
		lines = append(lines, line)
	}
	if replaced {
		return strings.Join(lines, "\n"), nil
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n" + userLine + "\n", nil
}

func (m *Module) redisCreatePair(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	instance := c.Param("instance")
	var in struct {
		Host               string            `json:"host"`
		Port               int               `json:"port"`
		EnableRemoteAccess bool              `json:"enableRemoteAccess"`
		ReplicaIPs         []string          `json:"replicaIps"`
		ReplicaRefs        map[string]string `json:"replicaRefs"`
		PublicTLS          bool              `json:"publicTLS"`
	}
	if !response.Bind(c, &in) {
		return
	}
	ctx := c.Request.Context()
	host := strings.TrimSpace(in.Host)
	host, err := redisReplicationHost(ctx, host, in.PublicTLS)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err != nil || !row.Running {
		response.Fail(c, response.Invalid, "请先启动 Redis 主库")
		return
	}
	port := in.Port
	if port == 0 && !in.PublicTLS {
		port = row.Port
	}
	if port < 0 || port > 65535 || port == 0 && !in.PublicTLS {
		response.Fail(c, response.Invalid, "主库端口无效")
		return
	}
	peers := make([]string, 0, len(in.ReplicaIPs))
	for _, raw := range in.ReplicaIPs {
		ip, err := netip.ParseAddr(raw)
		if err != nil || (in.PublicTLS && !pkgmgr.IsRedisPublicReplicationIP(ip)) ||
			(!in.PublicTLS && !pkgmgr.IsRedisReplicationAddress(ip)) {
			response.Fail(c, response.Invalid, "从库白名单地址与所选 Redis 复制模式不匹配")
			return
		}
		peers = append(peers, ip.Unmap().String())
	}
	for _, refPeers := range in.ReplicaRefs {
		for _, ip := range strings.Fields(refPeers) {
			if !slices.Contains(peers, ip) {
				response.Fail(c, response.Invalid, "从库引用地址不在本次复制白名单内")
				return
			}
		}
	}
	if in.PublicTLS && len(peers) == 0 {
		response.Fail(c, response.Invalid, "公网 TLS 复制须填写从库的公网出口 IP")
		return
	}
	if !in.PublicTLS && in.EnableRemoteAccess && len(peers) == 0 && !row.RemoteAccess {
		response.Fail(c, response.Invalid, "请先为 Redis 配置受限远程访问，或填写从库 IP 白名单")
		return
	}
	release, err := m.tasks.Acquire(LockKey("redis:" + row.ID))
	if err != nil {
		response.FailError(c, response.Conflict, err)
		return
	}
	defer release()
	entry, password, err := m.loadLocalRedisCredentials(ctx, row)
	if err != nil || strings.TrimSpace(password) == "" {
		response.Fail(c, response.Invalid, "Redis 主库需要有效的本机访问密码")
		return
	}
	settings, err := m.packages.DatabaseInstanceSettings(ctx, "redis", row.ID)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	payload := redisPairingPayload{Host: host, Port: port, Username: redisReplicationUser, Password: rand.Text()}
	previous, _, _ := m.loadSavedRedisPairing(ctx, row.ID)
	if old, err := decodeRedisPairingToken(previous); err == nil && old.Username == redisReplicationUser {
		payload.Password = old.Password
	}
	hash := fmt.Sprintf("#%x", sha256.Sum256([]byte(payload.Password)))
	rules := []string{"on", hash, "-@all", "+ping", "+replconf", "+psync"}
	userLine := "user " + redisReplicationUser + " " + strings.Join(rules, " ")
	config, err := upsertRedisReplicationUser(settings.Content, userLine)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if in.PublicTLS {
		port, client, err := m.packages.EnableRedisReplicationTLS(ctx, row.ID, settings.Revision, config, host, port, strings.Join(peers, " "))
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		payload.Port, payload.TLS = port, &client
		token, err := encodeRedisPairingToken(payload)
		if err == nil {
			err = m.saveRedisPairing(ctx, row.ID, host, port, token, in.ReplicaRefs, true)
		}
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		response.OK(c, gin.H{"token": token, "host": host, "port": port, "hasPassword": true, "tracksReplicas": true})
		return
	}
	token, err := encodeRedisPairingToken(payload)
	if err == nil && len(peers) > 0 && row.RemoteAccess {
		_, err = m.packages.RestrictRedisRemoteAccess(ctx, row.ID, true, strings.Join(peers, " "))
	}
	if err == nil {
		err = m.packages.ApplyRedisInstanceSettings(ctx, row.ID, config, settings.Revision, func() error {
			return withRedisConnection(ctx, entry, password, "0", func(conn *redisConnection) error {
				_, err := conn.cmd(append([]string{"ACL", "SETUSER", redisReplicationUser, "reset"}, rules...)...)
				return err
			})
		})
	}
	if err == nil && !row.RemoteAccess && in.EnableRemoteAccess {
		_, err = m.packages.RestrictRedisRemoteAccess(ctx, row.ID, true, strings.Join(peers, " "))
	}
	if err == nil {
		err = m.saveRedisPairing(ctx, row.ID, host, port, token, in.ReplicaRefs, false)
	}
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"token": token, "host": host, "port": port, "hasPassword": true, "tracksReplicas": true})
}

func (m *Module) deleteRedisPairingReplica(c *gin.Context) {
	instance, ref := c.Param("instance"), c.Param("ref")
	release, err := m.tasks.Acquire(LockKey("redis:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	ctx := c.Request.Context()
	db := m.db.WithContext(ctx)
	var setting store.Setting
	err = db.First(&setting, "key = ?", redisPairingSettingKey(instance)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.OK(c, gin.H{"cleanupComplete": true})
		return
	}
	var record savedRedisPairingRecord
	if err == nil {
		err = json.Unmarshal([]byte(setting.Value), &record)
	}
	if err != nil {
		failure(c, err)
		return
	}
	replica, exists := record.Replicas[ref]
	if !exists {
		response.OK(c, gin.H{"cleanupComplete": !record.Unmanaged})
		return
	}
	delete(record.Replicas, ref)
	// 同一出口地址可服务多个从库，直到最后一个引用移除才回收。
	remaining := map[string]bool{}
	hasTLS := false
	for _, other := range record.Replicas {
		hasTLS = hasTLS || other.TLS
		if other.TLS != replica.TLS {
			continue
		}
		for _, peer := range strings.Fields(other.Peers) {
			remaining[peer] = true
		}
	}
	remove := slices.DeleteFunc(strings.Fields(replica.Peers), func(peer string) bool { return remaining[peer] })
	if len(remove) > 0 && !record.Unmanaged {
		firewallID := instance
		if replica.TLS {
			firewallID += "-tls"
		}
		if err := m.packages.RemoveRedisReplicationPeers(ctx, firewallID, strings.Join(remove, " ")); err != nil {
			failure(c, err)
			return
		}
	}
	if len(record.Replicas) == 0 && !record.Unmanaged {
		if err := m.removeRedisReplicationUser(ctx, instance); err != nil {
			failure(c, err)
			return
		}
	}
	if replica.TLS && !hasTLS && !record.Unmanaged {
		if err := m.packages.DisableRedisReplicationTLS(ctx, instance); err != nil {
			failure(c, err)
			return
		}
	}
	if len(record.Replicas) == 0 && !record.Unmanaged {
		err = db.Delete(&setting).Error
	} else {
		var raw []byte
		raw, err = json.Marshal(record)
		if err == nil {
			err = db.Model(&setting).Update("value", string(raw)).Error
		}
	}
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"cleanupComplete": !record.Unmanaged, "cleanupSkipped": record.Unmanaged})
}

func (m *Module) removeRedisReplicationUser(ctx context.Context, instance string) error {
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err != nil || row.ContainerID == "" {
		return err
	}
	settings, err := m.packages.DatabaseInstanceSettings(ctx, "redis", instance)
	if err != nil {
		return err
	}
	lines := strings.Split(settings.Content, "\n")
	lines = slices.DeleteFunc(lines, func(line string) bool {
		fields := strings.Fields(line)
		return len(fields) > 1 && strings.EqualFold(fields[0], "user") && fields[1] == redisReplicationUser
	})
	return m.packages.ApplyRedisInstanceSettings(ctx, instance, strings.Join(lines, "\n"), settings.Revision, func() error {
		if !row.Running {
			return nil
		}
		entry, password, err := m.loadLocalRedisCredentials(ctx, row)
		if err != nil {
			return err
		}
		return withRedisConnection(ctx, entry, password, "0", func(conn *redisConnection) error {
			_, err := conn.cmd("ACL", "DELUSER", redisReplicationUser)
			return err
		})
	})
}

func (m *Module) redisRevealPair(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	instance := c.Param("instance")
	token, host, port := m.loadSavedRedisPairing(c.Request.Context(), instance)
	if token == "" {
		response.Fail(c, response.NotFound, "未生成 Redis 配对码")
		return
	}
	payload, err := decodeRedisPairingToken(token)
	if err != nil {
		failure(c, err)
		return
	}
	publicTLS := payload.TLS != nil
	allowlist := []string{}
	if m.redisAllowlist != nil {
		firewallID := instance
		if publicTLS {
			firewallID += "-tls"
		}
		allowlist, err = m.redisAllowlist(firewallID)
		if err != nil {
			failure(c, err)
			return
		}
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"token": token, "host": host, "port": port, "publicTLS": publicTLS, "allowlist": allowlist})
}

func (m *Module) redisRotatePair(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		CurrentHost string `json:"currentHost"`
		Host        string `json:"host"`
	}
	if !response.Bind(c, &in) {
		return
	}
	ctx, instance := c.Request.Context(), c.Param("instance")
	host, err := redisReplicationHost(ctx, strings.TrimSpace(in.Host), true)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	release, err := m.tasks.Acquire(LockKey("redis:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	state, err := m.collectRedisReplicationStatus(ctx, instance)
	if err != nil || !state.StateKnown || state.Role != "master" || state.ConfiguredReplicaHost != "" {
		response.Fail(c, response.Invalid, "仅运行中的 Redis 主库可以变更公网 TLS 地址")
		return
	}
	var setting store.Setting
	db := m.db.WithContext(ctx)
	if err := db.First(&setting, "key = ?", redisPairingSettingKey(instance)).Error; err != nil {
		failure(c, err)
		return
	}
	var record savedRedisPairingRecord
	if err := json.Unmarshal([]byte(setting.Value), &record); err != nil {
		failure(c, err)
		return
	}
	previous, err := store.Decrypt(m.cfg.AESKey, record.TokenEnc)
	if err != nil {
		failure(c, err)
		return
	}
	payload, err := decodeRedisPairingToken(previous)
	if err != nil || payload.Username != redisReplicationUser || payload.Password == "" {
		response.Fail(c, response.Invalid, "无法读取现有复制账号，请先核对主库配对配置")
		return
	}
	var token string
	err = m.packages.RotateRedisReplicationTLS(ctx, instance, in.CurrentHost, host, func(port int, bundle pkgmgr.RedisReplicationTLS) error {
		payload.Host, payload.Port, payload.TLS = host, port, &bundle
		config, err := redisPairingTLSConfig(payload)
		if err != nil {
			return err
		}
		if err := withRedisConnectionConfig(ctx, noSQLConnection{Host: "127.0.0.1", Port: port, Username: payload.Username}, payload.Password, "", config, func(conn *redisConnection) error {
			_, err := conn.cmd("PING")
			return err
		}); err != nil {
			return fmt.Errorf("新主库证书或复制账号验证失败: %w", err)
		}
		token, err = encodeRedisPairingToken(payload)
		if err != nil {
			return err
		}
		enc, err := store.Encrypt(m.cfg.AESKey, token)
		if err != nil {
			return err
		}
		record.Host, record.Port, record.TokenEnc = host, port, enc
		raw, err := json.Marshal(record)
		if err != nil {
			return err
		}
		return db.Model(&setting).Update("value", string(raw)).Error
	})
	if err != nil {
		failure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"token": token, "host": host, "port": payload.Port, "unmanaged": record.Unmanaged})
}

func (m *Module) redisInspectPair(c *gin.Context) {
	var in struct {
		Token string `json:"token"`
	}
	if !response.Bind(c, &in) {
		return
	}
	payload, err := decodeRedisPairingToken(in.Token)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{
		"host":        payload.Host,
		"port":        payload.Port,
		"hasPassword": payload.Password != "",
	})
}

func requireEmptyReplica(conn *redisConnection) error {
	result, err := conn.cmd("INFO", "keyspace")
	if err != nil {
		return err
	}
	keyspace, ok := result.(string)
	if !ok || !strings.HasPrefix(keyspace, "# Keyspace") {
		return errors.New("无法确认从库是否为空")
	}
	if strings.TrimSpace(keyspace) != "# Keyspace" {
		return errors.New("从库已有数据，全量同步将替换数据，请确认后再接入")
	}
	return nil
}

func (m *Module) redisCheckJoin(c *gin.Context) {
	var in struct {
		ReplaceData bool   `json:"replaceData"`
		ReadOnly    *bool  `json:"readOnly"`
		Host        string `json:"host"`
		Port        int    `json:"port"`
		PublicTLS   bool   `json:"publicTLS"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !in.ReplaceData && in.ReadOnly != nil && !*in.ReadOnly {
		response.Fail(c, response.Invalid, "保留从库数据时请以只读模式接入")
		return
	}
	ctx := c.Request.Context()
	if in.Host != "" {
		host, err := redisReplicationHost(ctx, in.Host, in.PublicTLS)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		in.Host = host
	}
	instance := c.Param("instance")
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err == nil && !row.Running {
		err = errors.New("请先启动从库再执行节点复制编排")
	}
	if err == nil {
		var settings pkgmgr.Settings
		settings, err = m.packages.DatabaseInstanceSettings(ctx, "redis", instance)
		if err == nil && pkgmgr.RedisConfigHasIncludes(settings.Content) {
			err = errors.New("从库使用 include，请通过完整启动配置管理复制角色")
		}
		if err == nil && in.PublicTLS {
			_, _, err = redisReplicaTLSSettings(settings.Content, "/data/.ezpanel-replication-client-preflight")
		}
		if err == nil {
			err = m.preflightRedisReplica(ctx, row, settings, in.ReplaceData, in.Host, in.Port)
		}
	}
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) preflightRedisReplica(ctx context.Context, row pkgmgr.DatabaseInstance, settings pkgmgr.Settings,
	replace bool, host string, port int,
) error {
	entry, password, err := m.loadLocalRedisCredentials(ctx, row)
	if err != nil {
		return err
	}
	return withRedisConnection(ctx, entry, password, "0", func(conn *redisConnection) error {
		reply, err := conn.cmd("ROLE")
		if err != nil {
			return err
		}
		fields, _ := reply.([]any)
		if !replace {
			configuredHost, configuredPort, _ := parseRedisConfReplicaOf(settings.Content)
			if port == 0 {
				port = configuredPort
			}
			same := host != "" && host == configuredHost && port == configuredPort && redisRoleMatches(fields, host, port)
			if !same {
				if len(fields) == 0 || fields[0] != "master" {
					return errors.New("从库已有复制关系，请确认目标或明确允许替换数据")
				}
				if err := requireEmptyReplica(conn); err != nil {
					return err
				}
			}
			// 旧 Redis 或限制了 CLIENT PAUSE 的账号，在主库变更前拒绝。
			if _, err := conn.cmd("CLIENT", "PAUSE", "1", "WRITE"); err != nil {
				return fmt.Errorf("从库不支持安全暂停写入：%w", err)
			}
		}
		for _, key := range []string{"masteruser", "masterauth", "replica-read-only"} {
			if _, err := conn.cmd("CONFIG", "GET", key); err != nil {
				return err
			}
		}
		return nil
	})
}

func (m *Module) redisJoinReplica(c *gin.Context) {
	instance := c.Param("instance")
	var in struct {
		Token              string `json:"token"`
		Host               string `json:"host"`
		Port               int    `json:"port"`
		Username           string `json:"username"`
		Password           string `json:"password"`
		ReadOnly           *bool  `json:"readOnly"`
		ReplaceData        bool   `json:"replaceData"`
		ExpectedSourceHost string `json:"expectedSourceHost"`
		ExpectedSourcePort int    `json:"expectedSourcePort"`
	}
	if !response.Bind(c, &in) {
		return
	}
	payload := redisPairingPayload{Host: strings.TrimSpace(in.Host), Port: in.Port, Username: strings.TrimSpace(in.Username), Password: in.Password}
	if in.Token != "" {
		var err error
		payload, err = decodeRedisPairingToken(in.Token)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	if payload.Port < 1 || payload.Port > 65535 || payload.Username == "" || payload.Username == "default" ||
		strings.TrimSpace(payload.Password) == "" || strings.ContainsAny(payload.Password, "\x00\r\n") {
		response.Fail(c, response.Invalid, "请填写有效端口及专用 Redis 复制账号，旧配对码请重新生成")
		return
	}
	ctx := c.Request.Context()
	host, err := redisReplicationHost(ctx, payload.Host, payload.TLS != nil)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	release, err := m.tasks.Acquire(LockKey("redis:" + row.ID))
	if err != nil {
		response.FailError(c, response.Conflict, err)
		return
	}
	defer release()
	if row.ContainerID == "" || !row.Running && (!in.ReplaceData || in.ExpectedSourceHost != "") {
		response.Fail(c, response.Invalid, "请启动从库以检查现有数据，或明确允许替换数据")
		return
	}
	if row.Port == payload.Port || row.ReplicationTLSPort == payload.Port {
		addresses, _ := net.InterfaceAddrs()
		for _, address := range addresses {
			if ip, _, err := net.ParseCIDR(address.String()); err == nil && ip.String() == host {
				response.Fail(c, response.Invalid, "Redis 实例不能复制自身")
				return
			}
		}
	}
	configTLS, err := redisPairingTLSConfig(payload)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = withRedisConnectionConfig(probeCtx, noSQLConnection{Host: host, Port: payload.Port, Username: payload.Username}, payload.Password, "", configTLS, func(conn *redisConnection) error {
		_, err := conn.cmd("PING")
		return err
	})
	cancel()
	if err != nil {
		if payload.TLS != nil {
			response.FailError(c, response.Invalid, fmt.Errorf("无法连接 Redis 公网 TLS 主库，请检查 TLS 端口和从库白名单：%w", err))
			return
		}
		response.Fail(c, response.Invalid, "无法通过复制账号连接 Redis 主库，请检查防火墙、网络与凭据")
		return
	}
	settings, err := m.packages.DatabaseInstanceSettings(ctx, "redis", row.ID)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	readOnly := in.ReadOnly == nil || *in.ReadOnly
	if !in.ReplaceData && !readOnly {
		response.Fail(c, response.Invalid, "保留从库数据时请先以只读模式接入，完成初始同步后再开放写入")
		return
	}
	ro := "no"
	if readOnly {
		ro = "yes"
	}
	next := updateRedisConfReplication(settings.Content, host, payload.Port, payload.Username, payload.Password, &readOnly)
	var directory string
	if payload.TLS != nil {
		if _, _, err = redisReplicaTLSSettings(next, "/data/.ezpanel-replication-client-preflight"); err == nil {
			directory, err = pkgmgr.RedisReplicationClientPaths(row, *payload.TLS)
		}
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	next, tlsDirectives, err := redisReplicaTLSSettings(next, directory)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if payload.TLS == nil && len(tlsDirectives) != 0 {
		response.Fail(c, response.Invalid, "请先将公网 TLS 从库提升为主库，再通过私网接入")
		return
	}
	err = m.applyRedisRoleChange(ctx, row, settings, next, func(conn *redisConnection, publish func() error) (bool, error) {
		if in.ExpectedSourceHost != "" {
			configuredHost, configuredPort, _ := parseRedisConfReplicaOf(settings.Content)
			role, err := conn.cmd("ROLE")
			fields, _ := role.([]any)
			if err != nil || configuredPort != in.ExpectedSourcePort ||
				(configuredHost != in.ExpectedSourceHost && configuredHost != host) ||
				(!redisRoleMatches(fields, in.ExpectedSourceHost, in.ExpectedSourcePort) && !redisRoleMatches(fields, host, payload.Port)) {
				return false, errors.New("从库复制来源已变更，请核对后再迁移")
			}
		}
		alreadyJoined := false
		if !in.ReplaceData {
			// 保护空库检查和角色切换之间的窗口，避免业务在这期间写入新数据。
			if err := conn.conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				return false, err
			}
			if _, err := conn.cmd("CLIENT", "PAUSE", "6000", "WRITE"); err != nil {
				return false, fmt.Errorf("无法暂停 Redis 写入以安全检查从库：%w", err)
			}
			defer func() { _, _ = conn.cmd("CLIENT", "UNPAUSE") }()
			role, err := conn.cmd("ROLE")
			fields, _ := role.([]any)
			alreadyJoined = settings.Content == next && redisRoleMatches(fields, host, payload.Port)
			if !alreadyJoined {
				if err != nil || len(fields) == 0 || fields[0] != "master" {
					return false, errors.New("已有复制关系的 Redis 实例需明确允许替换数据后才能重新接入")
				}
				if err := requireEmptyReplica(conn); err != nil {
					return false, err
				}
			}
		}
		directives := append([][2]string{{"masteruser", payload.Username}, {"masterauth", payload.Password}, {"replica-read-only", ro}}, tlsDirectives...)
		return applyRedisRoleRuntime(conn, directives, publish, func() error {
			if alreadyJoined {
				return nil
			}
			_, err := conn.cmd("REPLICAOF", host, strconv.Itoa(payload.Port))
			return err
		})
	})
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	m.respondRedisChange(c, row, host, payload.Port)
}

func (m *Module) respondRedisChange(c *gin.Context, row pkgmgr.DatabaseInstance, host string, port int) {
	status, err := m.collectRedisReplicationStatus(c.Request.Context(), row.ID)
	if err != nil {
		status = redisReplicationStatusDTO{
			Instance: row.ID, Running: row.Running, Port: row.Port, RemoteAccess: row.RemoteAccess,
			Role: "unknown", StatusError: "操作已保存，暂时无法读取 Redis 状态", Slaves: []redisReplicaPeer{},
		}
	}
	status.ConfiguredReplicaHost, status.ConfiguredReplicaPort = host, port
	response.OK(c, status)
}

func changeRedisRuntime(conn *redisConnection, directives [][2]string, finish func() error) (err error) {
	if slices.ContainsFunc(directives, func(d [2]string) bool { return strings.HasPrefix(d[0], "tls-") }) {
		// Redis 7+ 将 TLS 设置作为一组校验，避免在证书和密钥切换一半时拒绝配置。
		next, previous := []string{"CONFIG", "SET"}, []string{"CONFIG", "SET"}
		for _, directive := range directives {
			reply, err := conn.cmd("CONFIG", "GET", directive[0])
			if err != nil {
				return err
			}
			values, _ := reply.([]any)
			if len(values) != 2 {
				return errors.New("Redis 不支持配置 " + directive[0])
			}
			value, _ := values[1].(string)
			previous = append(previous, directive[0], value)
			next = append(next, directive[0], directive[1])
		}
		if _, err := conn.cmd(next...); err != nil {
			return err
		}
		if err := finish(); err != nil {
			_, restore := conn.cmd(previous...)
			return errors.Join(err, restore)
		}
		return nil
	}
	previous := make([][2]string, 0, len(directives))
	defer func() {
		if err != nil {
			for i := len(previous) - 1; i >= 0; i-- {
				if _, rollback := conn.cmd("CONFIG", "SET", previous[i][0], previous[i][1]); rollback != nil {
					err = errors.Join(err, fmt.Errorf("无法恢复 Redis %s 配置", previous[i][0]))
				}
			}
		}
	}()
	for _, directive := range directives {
		reply, err := conn.cmd("CONFIG", "GET", directive[0])
		if err != nil {
			return err
		}
		values, _ := reply.([]any)
		if len(values) != 2 {
			return errors.New("Redis 未返回当前的 " + directive[0] + " 配置")
		}
		old, _ := values[1].(string)
		previous = append(previous, [2]string{directive[0], old})
		if _, err := conn.cmd("CONFIG", "SET", directive[0], directive[1]); err != nil {
			return fmt.Errorf("Redis 无法应用 %s 配置", directive[0])
		}
	}
	return finish()
}

func (m *Module) applyRedisReplicationChange(ctx context.Context, row pkgmgr.DatabaseInstance, current pkgmgr.Settings, next string, apply func(*redisConnection) error) error {
	return m.packages.ApplyRedisInstanceSettings(ctx, row.ID, next, current.Revision, func() error {
		live, err := m.packages.DatabaseInstance(ctx, "redis", row.ID)
		if err != nil {
			return err
		}
		if live.ContainerID != row.ContainerID || live.Running != row.Running {
			return errors.New("Redis 实例状态已变化，请刷新后重试")
		}
		if !live.Running {
			return nil
		}
		entry, password, err := m.loadLocalRedisCredentials(ctx, live)
		if err != nil {
			return err
		}
		return withRedisConnection(ctx, entry, password, "0", apply)
	})
}

func redisRoleMatches(fields []any, host string, port int) bool {
	return len(fields) >= 3 && fields[0] == "slave" && fields[1] == host && fields[2] == int64(port)
}

func applyRedisRoleRuntime(conn *redisConnection, directives [][2]string, publish, change func() error) (bool, error) {
	var unresolved error
	rejected := false
	err := changeRedisRuntime(conn, directives, func() error {
		// 通过所有运行时检查后先持久化目标，再发送会改变角色的命令。
		if err := publish(); err != nil {
			return err
		}
		err := change()
		var reply redisReplyError
		if errors.As(err, &reply) {
			rejected = true
			return err
		}
		// 连接中断时命令可能已成功。保留启动配置及复制账号供同目标重试。
		unresolved = err
		return nil
	})
	return rejected, errors.Join(err, unresolved)
}

func (m *Module) applyRedisRoleChange(ctx context.Context, row pkgmgr.DatabaseInstance, current pkgmgr.Settings, next string,
	change func(*redisConnection, func() error) (bool, error),
) error {
	return m.packages.ApplyRedisRoleSettings(ctx, row.ID, next, current.Revision, func(publish func() error) (bool, error) {
		live, err := m.packages.DatabaseInstance(ctx, "redis", row.ID)
		if err != nil {
			return false, err
		}
		if live.ContainerID != row.ContainerID || live.Running != row.Running {
			return false, errors.New("Redis 实例状态已变化，请刷新后重试")
		}
		if !live.Running {
			return false, publish()
		}
		entry, password, err := m.loadLocalRedisCredentials(ctx, live)
		if err != nil {
			return false, err
		}
		rejected := false
		err = withRedisConnection(ctx, entry, password, "0", func(conn *redisConnection) error {
			rejected, err = change(conn, publish)
			return err
		})
		return rejected, err
	})
}

func (m *Module) redisPromoteToMaster(c *gin.Context) {
	instance := c.Param("instance")
	ctx := c.Request.Context()
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err != nil || row.ContainerID == "" {
		response.Fail(c, response.Invalid, "Redis 实例不存在")
		return
	}
	settings, err := m.packages.DatabaseInstanceSettings(ctx, "redis", instance)
	if err == nil {
		next := updateRedisConfReplication(settings.Content, "", 0, "", "", nil)
		next, tlsDirectives, tlsErr := redisReplicaTLSSettings(next, "")
		if tlsErr != nil {
			response.FailError(c, response.Invalid, tlsErr)
			return
		}
		err = m.applyRedisRoleChange(ctx, row, settings, next, func(conn *redisConnection, publish func() error) (bool, error) {
			rejected, err := applyRedisRoleRuntime(conn, [][2]string{{"masteruser", ""}, {"masterauth", ""}}, publish, func() error {
				_, err := conn.cmd("REPLICAOF", "NO", "ONE")
				return err
			})
			if err != nil || len(tlsDirectives) == 0 {
				return rejected, err
			}
			// 先解除公网复制关系，避免降为私网模式时仍连接原公网主库。
			return false, changeRedisRuntime(conn, tlsDirectives, func() error { return nil })
		})
	}
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	m.respondRedisChange(c, row, "", 0)
}

func updateRedisConfReadOnlyOnly(content string, readOnly bool) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines)+2)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			fields := strings.Fields(trimmed)
			if len(fields) > 0 {
				cmd := strings.ToLower(fields[0])
				if cmd == "replica-read-only" || cmd == "slave-read-only" {
					continue
				}
			}
		}
		out = append(out, line)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if readOnly {
		out = append(out, "replica-read-only yes")
	} else {
		out = append(out, "replica-read-only no")
	}
	return strings.Join(out, "\n") + "\n"
}

func (m *Module) redisSetReadOnly(c *gin.Context) {
	instance := strings.TrimSpace(c.Param("instance"))
	var in struct {
		ReadOnly bool `json:"readOnly"`
	}
	if !response.Bind(c, &in) {
		return
	}
	ctx := c.Request.Context()
	row, err := m.packages.DatabaseInstance(ctx, "redis", instance)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	settings, err := m.packages.DatabaseInstanceSettings(ctx, "redis", instance)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	next := updateRedisConfReadOnlyOnly(settings.Content, in.ReadOnly)
	value := "no"
	if in.ReadOnly {
		value = "yes"
	}
	if err := m.applyRedisReplicationChange(ctx, row, settings, next, func(conn *redisConnection) error {
		_, err := conn.cmd("CONFIG", "SET", "replica-read-only", value)
		return err
	}); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	host, port, _ := parseRedisConfReplicaOf(next)
	m.respondRedisChange(c, row, host, port)
}
