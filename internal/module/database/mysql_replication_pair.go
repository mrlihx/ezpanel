package database

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/netip"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	mysqlPairingPrefix      = "EZREPL1:"
	mysqlPairingMaxDecoded  = 64 * 1024
	mysqlPairingMaxTokenLen = 128 * 1024
)

var replDBNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type mysqlPairingDBAccount struct {
	Name            string `json:"n"`
	Username        string `json:"u,omitempty"`
	Password        string `json:"p,omitempty"`
	Host            string `json:"h,omitempty"`
	AdditionalHosts string `json:"ah,omitempty"`
	Remark          string `json:"r,omitempty"`
}

type mysqlPairingPayload struct {
	Version   int                     `json:"v"`
	Host      string                  `json:"h"`
	Port      int                     `json:"p"`
	User      string                  `json:"u"`
	Password  string                  `json:"pw"`
	CACert    string                  `json:"ca"`
	ServerID  uint32                  `json:"sid"`
	Databases []string                `json:"dbs,omitempty"`
	Accounts  []mysqlPairingDBAccount `json:"ac,omitempty"`
}

type mysqlPrimaryEntryRecord struct {
	ID          string   `json:"id"`
	Name        string   `json:"name,omitempty"`
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	AllowedHost string   `json:"allowedHost,omitempty"`
	Username    string   `json:"username"`
	Databases   []string `json:"databases,omitempty"`
	TokenEnc    string   `json:"tokenEnc"`
	CreatedAt   string   `json:"createdAt"`
}

type mysqlCreatePairReq struct {
	Name               string   `json:"name"`
	Host               string   `json:"host"`
	Port               int      `json:"port"`
	AllowedHost        string   `json:"allowedHost"`
	Databases          []string `json:"databases"`
	EnableRemoteAccess bool     `json:"enableRemoteAccess"`
}

type mysqlInspectPairReq struct {
	Token string `json:"token"`
}

type mysqlApplyPairReq struct {
	Name             string `json:"name"`
	Token            string `json:"token"`
	SyncExistingData bool   `json:"syncExistingData"`
	ReadOnly         bool   `json:"readOnly"`
}

type mysqlConnectSiblingReq struct {
	Name             string   `json:"name"`
	SourceInstanceID string   `json:"sourceInstanceId"`
	Databases        []string `json:"databases"`
	SyncExistingData bool     `json:"syncExistingData"`
	ReadOnly         bool     `json:"readOnly"`
}

type mysqlReplicaChannelRecord struct {
	ID           string   `json:"id"`
	Name         string   `json:"name,omitempty"`
	Channel      string   `json:"channel"`
	SourceHost   string   `json:"sourceHost"`
	SourcePort   int      `json:"sourcePort"`
	SourceUser   string   `json:"sourceUser"`
	SourceUUID   string   `json:"sourceUuid,omitempty"`
	Databases    []string `json:"databases,omitempty"`
	ReadOnly     bool     `json:"readOnly"`
	Stopped      bool     `json:"stopped,omitempty"`
	AutoPosition bool     `json:"autoPosition"`
	SyncPhase    string   `json:"syncPhase,omitempty"`
	SyncError    string   `json:"syncError,omitempty"`
	CreatedAt    string   `json:"createdAt"`
}

func primaryEntriesSettingKey(instance string) string {
	if instance == "" {
		instance = "default"
	}
	return "mysql.replication.primaries." + instance
}

func replicaChannelsSettingKey(instance string) string {
	if instance == "" {
		instance = "default"
	}
	return "mysql.replication.replicas." + instance
}

func (m *Module) loadMySQLReplicaChannelRecords(ctx context.Context, instance string) ([]mysqlReplicaChannelRecord, error) {
	var row store.Setting
	err := m.db.WithContext(ctx).First(&row, "key = ?", replicaChannelsSettingKey(instance)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(row.Value) == "" {
		return nil, nil
	}
	var records []mysqlReplicaChannelRecord
	if err := json.Unmarshal([]byte(row.Value), &records); err != nil {
		return nil, nil
	}
	return records, nil
}

func (m *Module) saveMySQLReplicaChannelRecords(ctx context.Context, instance string, records []mysqlReplicaChannelRecord) error {
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return m.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&store.Setting{
		Key:   replicaChannelsSettingKey(instance),
		Value: string(raw),
	}).Error
}

func randomReplicaChannelName(existing []mysqlReplicaChannelRecord, live []MySQLReplicaStatus) string {
	used := map[string]bool{}
	for _, rec := range existing {
		used[rec.Channel] = true
	}
	for _, ch := range live {
		used[ch.Channel] = true
	}
	for range 8 {
		var raw [4]byte
		if _, err := rand.Read(raw[:]); err == nil {
			cand := "ch_" + hex.EncodeToString(raw[:])
			if !used[cand] {
				return cand
			}
		}
	}
	return "ch_" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

func (m *Module) loadMySQLPrimaryEntryRecords(ctx context.Context, instance string) ([]mysqlPrimaryEntryRecord, error) {
	var row store.Setting
	err := m.db.WithContext(ctx).First(&row, "key = ?", primaryEntriesSettingKey(instance)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(row.Value) == "" {
		return nil, nil
	}
	var records []mysqlPrimaryEntryRecord
	if err := json.Unmarshal([]byte(row.Value), &records); err != nil {
		return nil, nil
	}
	return records, nil
}

func (m *Module) saveMySQLPrimaryEntryRecords(ctx context.Context, instance string, records []mysqlPrimaryEntryRecord) error {
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return m.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&store.Setting{
		Key:   primaryEntriesSettingKey(instance),
		Value: string(raw),
	}).Error
}

func (m *Module) loadMySQLPrimaryEntries(ctx context.Context, instance string, users []MySQLReplicationUser) []MySQLPrimaryEntry {
	records, err := m.loadMySQLPrimaryEntryRecords(ctx, instance)
	if err != nil || len(records) == 0 {
		return []MySQLPrimaryEntry{}
	}
	activeUsers := make(map[string]bool, len(users))
	for _, u := range users {
		activeUsers[u.Username] = true
	}
	out := make([]MySQLPrimaryEntry, 0, len(records))
	for _, rec := range records {
		token := ""
		if rec.TokenEnc != "" {
			if dec, decErr := store.Decrypt(m.cfg.AESKey, rec.TokenEnc); decErr == nil {
				token = dec
			}
		}
		out = append(out, MySQLPrimaryEntry{
			ID:          rec.ID,
			Name:        rec.Name,
			Host:        rec.Host,
			Port:        rec.Port,
			AllowedHost: rec.AllowedHost,
			Username:    rec.Username,
			Databases:   rec.Databases,
			Token:       token,
			Active:      activeUsers[rec.Username],
			CreatedAt:   rec.CreatedAt,
		})
	}
	return out
}

func (m *Module) syncReplicaChannelFiltersToConfig(ctx context.Context, row pkgmgr.DatabaseInstance, db *sql.DB, records []mysqlReplicaChannelRecord) error {
	vars, err := mysqlPairs(ctx, db, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('server_id','log_bin','gtid_mode','read_only')")
	if err != nil {
		return err
	}
	var version string
	_ = db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)
	major, minor, patch, isMaria := parseMySQLVersion(version)

	curSID, _ := strconv.ParseUint(vars["server_id"], 10, 32)
	if curSID == 0 {
		curSID = 1
	}
	curLogBin := strings.EqualFold(vars["log_bin"], "ON") || vars["log_bin"] == "1"
	curGTID := strings.EqualFold(vars["gtid_mode"], "ON")
	curReadOnly := strings.EqualFold(vars["read_only"], "ON") || vars["read_only"] == "1"

	supportsChannelFilter := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 1)))
	var filters []string
	for _, rec := range records {
		for _, dbName := range rec.Databases {
			if supportsChannelFilter && rec.Channel != "" {
				filters = append(filters, rec.Channel+":"+dbName)
			} else if !slices.Contains(filters, dbName) {
				filters = append(filters, dbName)
			}
		}
	}
	_, _, err = m.packages.UpdateMySQLReplicationConfig(ctx, row.ID, "", pkgmgr.MySQLReplicationConfig{
		ServerID:         uint32(curSID),
		EnableBinlog:     curLogBin || curGTID,
		EnableGTID:       curGTID,
		ReadOnly:         curReadOnly,
		IsMySQL5:         !isMaria && major == 5,
		SkipReplicaStart: hasStoppedReplicaChannel(records),
		UseNewSyntax:     mysqlSupportsSkipReplicaStart(version),
		ReplicateDoDBs:   filters,
	}, false)
	return err
}

func (m *Module) setChannelDatabasesReadOnly(ctx context.Context, db *sql.DB, row pkgmgr.DatabaseInstance, targetDBs []string, readOnly bool) error {
	if len(targetDBs) == 0 {
		return nil
	}
	srv, err := m.mysqlInstanceServer(ctx, row)
	if err != nil {
		return err
	}
	type dbAccountRef struct {
		dbName    string
		grantName string
		user      string
		host      string
	}
	var refs []dbAccountRef
	seen := map[string]bool{}
	addRef := func(dbName, grantName, user, host string) {
		key := dbName + "\x00" + user + "\x00" + host
		if user == "" || user == "root" || strings.HasPrefix(user, "mysql.") || strings.HasPrefix(user, "ezrepl_") || seen[key] {
			return
		}
		seen[key] = true
		refs = append(refs, dbAccountRef{dbName: dbName, grantName: grantName, user: user, host: host})
	}

	grantNames := make(map[string]string, len(targetDBs))
	for _, dbName := range targetDBs {
		gn, gErr := dbGrantPattern(ctx, db, dbName)
		if gErr != nil {
			gn = dbName
		}
		grantNames[dbName] = gn
	}

	var metas []store.DatabaseMetadata
	if m.db.WithContext(ctx).Where("server_id = ? AND name IN ?", srv.ID, targetDBs).Find(&metas).Error == nil {
		for _, meta := range metas {
			if meta.Username == "" {
				continue
			}
			gn := grantNames[meta.Name]
			for _, h := range metadataHosts(meta) {
				if h != "" {
					addRef(meta.Name, gn, meta.Username, h)
				}
			}
			if _, companion, _, _, tErr := m.resolveAccessTargets(ctx, srv, meta.Host); tErr == nil && companion != "" {
				addRef(meta.Name, gn, meta.Username, companion)
			}
		}
	}

	for _, dbName := range targetDBs {
		gn := grantNames[dbName]
		rows, qErr := db.QueryContext(ctx, "SELECT DISTINCT User, Host FROM mysql.db WHERE Db IN (?, ?) AND User <> 'root' AND User NOT LIKE 'mysql.%' AND User NOT LIKE 'ezrepl_%'", dbName, gn)
		if qErr != nil {
			continue
		}
		for rows.Next() {
			var u, h string
			if rows.Scan(&u, &h) == nil {
				addRef(dbName, gn, u, h)
			}
		}
		_ = rows.Close()
	}

	if len(refs) == 0 {
		return nil
	}

	existingUsers := map[string]bool{}
	if uRows, uErr := db.QueryContext(ctx, "SELECT User, Host FROM mysql.user"); uErr == nil {
		for uRows.Next() {
			var u, h string
			if uRows.Scan(&u, &h) == nil {
				existingUsers[u+"\x00"+h] = true
			}
		}
		_ = uRows.Close()
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	_, sqlLogBinErr := conn.ExecContext(ctx, "SET SESSION sql_log_bin = 0")
	defer func() {
		if sqlLogBinErr == nil {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SET SESSION sql_log_bin = 1")
		}
		_ = conn.Close()
	}()

	for _, ref := range refs {
		if len(existingUsers) > 0 && !existingUsers[ref.user+"\x00"+ref.host] {
			continue
		}
		if readOnly {
			if _, err := conn.ExecContext(ctx, "REVOKE ALL PRIVILEGES ON `"+ref.grantName+"`.* FROM ?@?", ref.user, ref.host); err != nil {
				var myErr *mysql.MySQLError
				if !errors.As(err, &myErr) || myErr.Number != 1141 {
					return localize.Wrap("error.mysql_repl_user_grant_failed", 0, err)
				}
			}
			if _, err := conn.ExecContext(ctx, "GRANT SELECT, SHOW VIEW ON `"+ref.grantName+"`.* TO ?@?", ref.user, ref.host); err != nil {
				return localize.Wrap("error.mysql_repl_user_grant_failed", 0, err)
			}
		} else {
			if _, err := conn.ExecContext(ctx, "GRANT ALL PRIVILEGES ON `"+ref.grantName+"`.* TO ?@?", ref.user, ref.host); err != nil {
				return localize.Wrap("error.mysql_repl_user_grant_failed", 0, err)
			}
		}
	}
	return nil
}

func (m *Module) resolveSuggestedPublicHost(ctx context.Context) string {
	if m.publicIP != nil {
		if ip := strings.TrimSpace(m.publicIP(ctx)); isValidSourceHost(ip) {
			return ip
		}
	}
	return firstNonLoopbackIPv4()
}

func firstNonLoopbackIPv4() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil {
			continue
		}
		if parsed, parseErr := netip.ParseAddr(ip4.String()); parseErr == nil && parsed.Is4() && !parsed.IsLinkLocalUnicast() {
			return ip4.String()
		}
	}
	return ""
}

func (m *Module) querySiblingMySQLInstances(ctx context.Context, currentID string) []MySQLSiblingInstance {
	rows, err := m.packages.DatabaseInstanceSummaries(ctx, "mysql")
	if err != nil {
		return []MySQLSiblingInstance{}
	}
	out := make([]MySQLSiblingInstance, 0, len(rows))
	for _, row := range rows {
		if row.ID == currentID || !row.Running || row.ContainerID == "" {
			continue
		}
		out = append(out, MySQLSiblingInstance{
			ID:           row.ID,
			Name:         row.Name,
			Version:      row.Version,
			Port:         row.Port,
			NetworkReady: row.NetworkReady,
		})
	}
	return out
}

func encodeMySQLPairingToken(p mysqlPairingPayload) (string, error) {
	p.Version = 1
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
	return mysqlPairingPrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

func decodeMySQLPairingToken(token string) (mysqlPairingPayload, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" || len(trimmed) > mysqlPairingMaxTokenLen || !strings.HasPrefix(trimmed, mysqlPairingPrefix) {
		return mysqlPairingPayload{}, localize.Error("error.mysql_repl_pairing_token_invalid")
	}
	encoded := strings.TrimPrefix(trimmed, mysqlPairingPrefix)
	compressed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(compressed) == 0 {
		return mysqlPairingPayload{}, localize.Error("error.mysql_repl_pairing_token_invalid")
	}
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return mysqlPairingPayload{}, localize.Error("error.mysql_repl_pairing_token_invalid")
	}
	defer gz.Close()
	raw, err := io.ReadAll(io.LimitReader(gz, mysqlPairingMaxDecoded+1))
	if err != nil || len(raw) == 0 || len(raw) > mysqlPairingMaxDecoded {
		return mysqlPairingPayload{}, localize.Error("error.mysql_repl_pairing_token_invalid")
	}
	var payload mysqlPairingPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return mysqlPairingPayload{}, localize.Error("error.mysql_repl_pairing_token_invalid")
	}
	if payload.Version != 1 ||
		!isValidSourceHost(payload.Host) ||
		payload.Port < 1 || payload.Port > 65535 ||
		!replUsernamePattern.MatchString(payload.User) ||
		payload.Password == "" || strings.ContainsRune(payload.Password, 0) ||
		strings.TrimSpace(payload.CACert) == "" {
		return mysqlPairingPayload{}, localize.Error("error.mysql_repl_pairing_token_invalid")
	}
	dbs, err := validateReplicationDBList(payload.Databases)
	if err != nil {
		return mysqlPairingPayload{}, err
	}
	payload.Databases = dbs
	if len(payload.Accounts) > 0 {
		cleanAccounts := make([]mysqlPairingDBAccount, 0, len(payload.Accounts))
		seenDB := make(map[string]bool, len(payload.Accounts))
		for _, acc := range payload.Accounts {
			acc.Name = strings.TrimSpace(acc.Name)
			acc.Username = strings.TrimSpace(acc.Username)
			acc.Host = strings.TrimSpace(acc.Host)
			if acc.Name == "" || !replDBNamePattern.MatchString(acc.Name) || isSystemMySQLSchema(acc.Name) || seenDB[acc.Name] {
				continue
			}
			if acc.Username != "" && !replUsernamePattern.MatchString(acc.Username) {
				acc.Username = ""
				acc.Password = ""
			}
			if strings.ContainsRune(acc.Password, 0) {
				acc.Password = ""
			}
			seenDB[acc.Name] = true
			cleanAccounts = append(cleanAccounts, acc)
		}
		payload.Accounts = cleanAccounts
	}
	return payload, nil
}

func validateReplicationDBList(dbs []string) ([]string, error) {
	if len(dbs) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(dbs))
	out := make([]string, 0, len(dbs))
	for _, raw := range dbs {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if !replDBNamePattern.MatchString(name) || isSystemMySQLSchema(name) {
			return nil, localize.Error("error.mysql_repl_database_name_invalid")
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out, nil
}

func isSystemMySQLSchema(name string) bool {
	switch strings.ToLower(name) {
	case "mysql", "information_schema", "performance_schema", "sys":
		return true
	default:
		return false
	}
}

func randomPairingCredentials() (user string, password string, err error) {
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", err
	}
	user = "ezrepl_" + hex.EncodeToString(raw[:])
	var pwRaw [14]byte
	if _, err := rand.Read(pwRaw[:]); err != nil {
		return "", "", err
	}
	password = "EzP!" + hex.EncodeToString(pwRaw[:])
	return user, password, nil
}

func pickDistinctServerID(primaryID uint32) uint32 {
	if n, err := rand.Int(rand.Reader, big.NewInt(8900)); err == nil {
		cand := uint32(100 + n.Int64())
		if cand != primaryID {
			return cand
		}
	}
	if primaryID == 2 {
		return 3
	}
	return 2
}

func extractHostFromHTTP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	if raw == "localhost" || raw == "127.0.0.1" || raw == "::1" {
		return ""
	}
	if isValidSourceHost(raw) {
		return raw
	}
	return ""
}

func (m *Module) lockMySQLClone(instance string) func() {
	m.mysqlCloneMu.Lock()
	if m.mysqlCloneLocks == nil {
		m.mysqlCloneLocks = map[string]*sync.Mutex{}
	}
	mu := m.mysqlCloneLocks[instance]
	if mu == nil {
		mu = &sync.Mutex{}
		m.mysqlCloneLocks[instance] = mu
	}
	m.mysqlCloneMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func (m *Module) queryMySQLDatabases(ctx context.Context, db *sql.DB, row pkgmgr.DatabaseInstance) []MySQLDatabaseSummary {
	srvID := ""
	if srv, srvErr := m.mysqlInstanceServer(ctx, row); srvErr == nil {
		srvID = srv.ID
	}
	return m.queryMySQLDatabasesWithServerID(ctx, db, srvID)
}

func (m *Module) queryMySQLDatabasesWithServerID(ctx context.Context, db *sql.DB, srvID string) []MySQLDatabaseSummary {
	out := []MySQLDatabaseSummary{}
	rows, err := db.QueryContext(ctx, `
		SELECT s.SCHEMA_NAME,
		       COALESCE(COUNT(t.TABLE_NAME), 0) AS table_count,
		       COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0) AS size_bytes
		FROM information_schema.SCHEMATA s
		LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
		WHERE s.SCHEMA_NAME NOT IN ('mysql','information_schema','performance_schema','sys')
		GROUP BY s.SCHEMA_NAME
		ORDER BY s.SCHEMA_NAME`)
	if err != nil {
		return out
	}
	defer rows.Close()

	metaUsers := map[string]string{}
	if srvID != "" {
		var metas []struct {
			Name     string
			Username string
		}
		if m.db.WithContext(ctx).Table("db_metadata").Select("name, username").Where("server_id = ?", srvID).Find(&metas).Error == nil {
			for _, item := range metas {
				metaUsers[item.Name] = item.Username
			}
		}
	}

	for rows.Next() {
		var name string
		var tables, sizeBytes int64
		if rows.Scan(&name, &tables, &sizeBytes) == nil {
			out = append(out, MySQLDatabaseSummary{
				Name:      name,
				Tables:    tables,
				SizeBytes: sizeBytes,
				Username:  metaUsers[name],
			})
		}
	}
	return out
}

func (m *Module) collectPrimaryPairingDBAccounts(ctx context.Context, row pkgmgr.DatabaseInstance, targetDBs []string) []mysqlPairingDBAccount {
	srv, err := m.mysqlInstanceServer(ctx, row)
	if err != nil {
		return nil
	}
	var metas []store.DatabaseMetadata
	q := m.db.WithContext(ctx).Where("server_id = ?", srv.ID)
	if len(targetDBs) > 0 {
		q = q.Where("name IN ?", targetDBs)
	}
	if err := q.Order("name ASC").Find(&metas).Error; err != nil || len(metas) == 0 {
		return nil
	}
	out := make([]mysqlPairingDBAccount, 0, len(metas))
	for _, meta := range metas {
		if !replDBNamePattern.MatchString(meta.Name) || isSystemMySQLSchema(meta.Name) {
			continue
		}
		if meta.Username == "" && meta.Remark == "" {
			continue
		}
		pw := ""
		if meta.Username != "" && meta.PasswordEnc != "" {
			if dec, decErr := store.Decrypt(m.cfg.AESKey, meta.PasswordEnc); decErr == nil {
				pw = dec
			}
		}
		out = append(out, mysqlPairingDBAccount{
			Name:            meta.Name,
			Username:        meta.Username,
			Password:        pw,
			Host:            meta.Host,
			AdditionalHosts: meta.AdditionalHosts,
			Remark:          meta.Remark,
		})
	}
	return out
}

func (m *Module) syncReplicatedDatabaseAccounts(ctx context.Context, db *sql.DB, row pkgmgr.DatabaseInstance, accounts []mysqlPairingDBAccount) error {
	if len(accounts) == 0 {
		return nil
	}
	replicaSrv, err := m.mysqlInstanceServer(ctx, row)
	if err != nil {
		return err
	}
	// Resolve grant patterns before acquiring the single pooled connection (db uses MaxOpenConns=1).
	grantNames := make(map[string]string, len(accounts))
	for _, acc := range accounts {
		if !replDBNamePattern.MatchString(acc.Name) || isSystemMySQLSchema(acc.Name) || acc.Username == "" {
			continue
		}
		gn, gErr := dbGrantPattern(ctx, db, acc.Name)
		if gErr != nil {
			return gErr
		}
		grantNames[acc.Name] = gn
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	_, sqlLogBinErr := conn.ExecContext(ctx, "SET SESSION sql_log_bin = 0")
	defer func() {
		if sqlLogBinErr == nil {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SET SESSION sql_log_bin = 1")
		}
		_ = conn.Close()
	}()

	now := time.Now().UTC()
	for _, acc := range accounts {
		if !replDBNamePattern.MatchString(acc.Name) || isSystemMySQLSchema(acc.Name) {
			continue
		}
		_ = m.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&databaseRecord{
			Engine:    "mysql",
			ServerID:  replicaSrv.ID,
			Name:      acc.Name,
			CreatedAt: now,
		}).Error

		if acc.Username != "" && replUsernamePattern.MatchString(acc.Username) {
			rawHosts := metadataHosts(store.DatabaseMetadata{Host: acc.Host, AdditionalHosts: acc.AdditionalHosts})
			reqHost := "localhost"
			if len(rawHosts) > 0 && strings.TrimSpace(rawHosts[0]) != "" {
				reqHost = strings.TrimSpace(rawHosts[0])
			}
			// A container subnet CIDR from the primary only makes sense on that primary's Docker bridge;
			// map it to "localhost" so resolveAccessTargets binds the replica's own managed subnet.
			if strings.Contains(reqHost, "/") {
				reqHost = "localhost"
			}
			primaryHost, companionHost, _, _, err := m.resolveAccessTargets(ctx, replicaSrv, reqHost)
			if err != nil {
				return err
			}
			metaHosts := []string{primaryHost}
			for _, h := range rawHosts[1:] {
				h = strings.TrimSpace(h)
				if h != "" && !strings.Contains(h, "/") && replHostPattern.MatchString(h) && !slices.Contains(metaHosts, h) {
					metaHosts = append(metaHosts, h)
				}
			}
			grantHosts := slices.Clone(metaHosts)
			if companionHost != "" && !slices.Contains(grantHosts, companionHost) {
				grantHosts = append(grantHosts, companionHost)
			}

			grantName := grantNames[acc.Name]
			if grantName == "" {
				grantName = acc.Name
			}
			for _, host := range grantHosts {
				var count int
				if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM mysql.user WHERE User = ? AND Host = ?", acc.Username, host).Scan(&count); err != nil {
					return localize.Error("error.failed_to_check_account_number_of_the")
				}
				if count == 0 {
					if acc.Password == "" {
						continue
					}
					if _, err := conn.ExecContext(ctx, "CREATE USER ?@? IDENTIFIED BY ?", acc.Username, host, acc.Password); err != nil {
						return localize.Wrap("error.mysql_repl_user_create_failed", 0, err)
					}
				} else if acc.Password != "" {
					if _, err := conn.ExecContext(ctx, "ALTER USER ?@? IDENTIFIED BY ?", acc.Username, host, acc.Password); err != nil {
						return localize.Wrap("error.mysql_repl_user_create_failed", 0, err)
					}
				}
				if _, err := conn.ExecContext(ctx, "GRANT ALL PRIVILEGES ON `"+grantName+"`.* TO ?@?", acc.Username, host); err != nil {
					return localize.Wrap("error.mysql_repl_user_grant_failed", 0, err)
				}
			}

			encrypted := ""
			if acc.Password != "" {
				encrypted, err = store.Encrypt(m.cfg.AESKey, acc.Password)
				if err != nil {
					return err
				}
			}
			meta := store.DatabaseMetadata{
				ServerID:        replicaSrv.ID,
				Name:            acc.Name,
				Username:        acc.Username,
				Host:            metaHosts[0],
				AdditionalHosts: strings.Join(metaHosts[1:], "\n"),
				PasswordEnc:     encrypted,
				Remark:          acc.Remark,
			}
			updateCols := []string{"username", "host", "additional_hosts", "remark"}
			if acc.Password != "" {
				updateCols = append(updateCols, "password_enc")
			}
			if err := m.db.WithContext(ctx).Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "server_id"}, {Name: "name"}},
				DoUpdates: clause.AssignmentColumns(updateCols),
			}).Create(&meta).Error; err != nil {
				return err
			}
		} else if acc.Remark != "" {
			meta := store.DatabaseMetadata{
				ServerID: replicaSrv.ID,
				Name:     acc.Name,
				Remark:   acc.Remark,
			}
			if err := m.db.WithContext(ctx).Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "server_id"}, {Name: "name"}},
				DoUpdates: clause.AssignmentColumns([]string{"remark"}),
			}).Create(&meta).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func parseAllowedReplicaHosts(raw string) ([]string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{"%"}, "%", nil
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	})
	var hosts []string
	for _, part := range parts {
		h := strings.TrimSpace(part)
		if h == "" {
			continue
		}
		if !replHostPattern.MatchString(h) {
			return nil, "", localize.Error("error.mysql_repl_host_invalid")
		}
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return []string{"%"}, "%", nil
	}
	return hosts, strings.Join(hosts, ","), nil
}

func (m *Module) createPairingOnPrimary(ctx context.Context, instance, name, host string, port int, allowedHostRaw string, dbs []string, enableRemoteAccess bool) (entry MySQLPrimaryEntry, payload mysqlPairingPayload, restarted bool, err error) {
	dbs, err = validateReplicationDBList(dbs)
	if err != nil {
		return entry, payload, false, err
	}
	allowedHosts, allowedHostStr, err := parseAllowedReplicaHosts(allowedHostRaw)
	if err != nil {
		return entry, payload, false, err
	}
	host = strings.TrimSpace(host)
	if !isValidSourceHost(host) {
		return entry, payload, false, localize.Error("error.mysql_repl_source_host_invalid")
	}

	row, db, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		return entry, payload, false, err
	}
	var version string
	_ = db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)
	vars, err := mysqlPairs(ctx, db, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('server_id','log_bin','gtid_mode','read_only','have_ssl','ssl_cert','tls_version','binlog_format','log_slave_updates')")
	_ = db.Close()
	if err != nil {
		return entry, payload, false, err
	}

	if port == 0 {
		port = row.Port
	}
	if port < 1 || port > 65535 {
		return entry, payload, false, localize.Error("error.port_must_be_between_1_65535")
	}

	pMajor, pMinor, _, pMaria := parseMySQLVersion(version)
	isMySQL5 := !pMaria && pMajor == 5

	curSID, _ := strconv.ParseUint(vars["server_id"], 10, 32)
	if curSID == 0 {
		curSID = 1
	}
	curLogBin := strings.EqualFold(vars["log_bin"], "ON") || vars["log_bin"] == "1"
	curGTID := strings.EqualFold(vars["gtid_mode"], "ON")
	curReadOnly := strings.EqualFold(vars["read_only"], "ON") || vars["read_only"] == "1"
	curSSL := strings.EqualFold(detectMySQLSSLActive(vars), "YES")

	var existingDoDBs []string
	if settings, sErr := m.packages.DatabaseInstanceSettings(ctx, "mysql", row.ID); sErr == nil {
		var tmp MySQLReplicationState
		parseMySQLReplicationDefaultsFromConfig(settings.Content, &tmp)
		existingDoDBs = tmp.ReplicateDoDBs
	}

	primaryReplicaRecords, _ := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
	needMySQL5Restart := isMySQL5 && (!strings.EqualFold(vars["binlog_format"], "ROW") || (!strings.EqualFold(vars["log_slave_updates"], "ON") && vars["log_slave_updates"] != "1"))
	needRestart := !curLogBin || !curGTID || !curSSL || needMySQL5Restart
	cfgChanged, _, err := m.packages.UpdateMySQLReplicationConfig(ctx, row.ID, "", pkgmgr.MySQLReplicationConfig{
		ServerID:         uint32(curSID),
		EnableBinlog:     true,
		EnableGTID:       true,
		ReadOnly:         curReadOnly,
		IsMySQL5:         isMySQL5,
		SkipReplicaStart: hasStoppedReplicaChannel(primaryReplicaRecords),
		UseNewSyntax:     mysqlSupportsSkipReplicaStart(version),
		ReplicateDoDBs:   existingDoDBs,
	}, false)
	if err != nil {
		return entry, payload, false, err
	}
	caPEM, tlsChanged, _, err := m.packages.EnsureMySQLServerTLS(ctx, row.ID, false)
	if err != nil {
		return entry, payload, false, err
	}

	if enableRemoteAccess && !row.RemoteAccess {
		updatedRow, remErr := m.packages.SaveDatabaseInstanceRemoteAccess(ctx, "mysql", row.ID, true)
		if remErr != nil {
			return entry, payload, false, remErr
		}
		row = updatedRow
		restarted = true
	} else if needRestart || cfgChanged || tlsChanged {
		if err := m.packages.DatabaseInstanceAction(ctx, "mysql", row.ID, "restart"); err != nil {
			return entry, payload, false, err
		}
		restarted = true
	}

	row, db, err = m.openMySQLInstanceAfterRestart(ctx, row.ID, restarted)
	if err != nil {
		return entry, payload, restarted, err
	}
	defer db.Close()

	if len(dbs) > 0 {
		existing := map[string]bool{}
		for _, item := range m.queryMySQLDatabases(ctx, db, row) {
			existing[item.Name] = true
		}
		for _, dbName := range dbs {
			if !existing[dbName] {
				return entry, payload, restarted, localize.Error("error.mysql_repl_database_not_found")
			}
		}
	}

	user, password, err := randomPairingCredentials()
	if err != nil {
		return entry, payload, restarted, err
	}
	dropAllPairingHosts := func() {
		for _, h := range allowedHosts {
			_, _ = db.ExecContext(ctx, "DROP USER IF EXISTS ?@?", user, h)
		}
	}
	for _, allowedHost := range allowedHosts {
		// On MySQL 8.0, prefer mysql_native_password when available so MySQL 5.7 replicas
		// can authenticate cleanly without caching_sha2_password mismatches; fall back cleanly on 8.4+.
		createdUser := false
		if !pMaria && pMajor == 8 && pMinor < 4 {
			if _, err := db.ExecContext(ctx, "CREATE USER ?@? IDENTIFIED WITH mysql_native_password BY ? REQUIRE SSL", user, allowedHost, password); err == nil {
				createdUser = true
			}
		}
		if !createdUser {
			if _, err := db.ExecContext(ctx, "CREATE USER ?@? IDENTIFIED BY ? REQUIRE SSL", user, allowedHost, password); err != nil {
				dropAllPairingHosts()
				return entry, payload, restarted, localize.Wrap("error.mysql_repl_user_create_failed", 0, err)
			}
		}
		if _, err := db.ExecContext(ctx, "GRANT REPLICATION SLAVE, REPLICATION CLIENT, RELOAD ON *.* TO ?@?", user, allowedHost); err != nil {
			dropAllPairingHosts()
			return entry, payload, restarted, localize.Wrap("error.mysql_repl_user_grant_failed", 0, err)
		}
		if len(dbs) == 0 {
			if _, err := db.ExecContext(ctx, "GRANT SELECT, SHOW VIEW, TRIGGER, EVENT ON *.* TO ?@?", user, allowedHost); err != nil {
				dropAllPairingHosts()
				return entry, payload, restarted, localize.Wrap("error.mysql_repl_user_grant_failed", 0, err)
			}
		} else {
			for _, dbName := range dbs {
				grantName, gErr := dbGrantPattern(ctx, db, dbName)
				if gErr != nil {
					grantName = dbName
				}
				if _, err := db.ExecContext(ctx, "GRANT SELECT, SHOW VIEW, TRIGGER, EVENT ON `"+grantName+"`.* TO ?@?", user, allowedHost); err != nil {
					dropAllPairingHosts()
					return entry, payload, restarted, localize.Wrap("error.mysql_repl_user_grant_failed", 0, err)
				}
			}
			// Allow mysqldump --routines on DB-scoped pairing (mysql.proc on 5.7, SHOW_ROUTINE on 8.0.20+).
			if isMySQL5 {
				_, _ = db.ExecContext(ctx, "GRANT SELECT ON mysql.proc TO ?@?", user, allowedHost)
			} else {
				_, _ = db.ExecContext(ctx, "GRANT SHOW_ROUTINE ON *.* TO ?@?", user, allowedHost)
			}
		}
	}

	payload = mysqlPairingPayload{
		Version:   1,
		Host:      host,
		Port:      port,
		User:      user,
		Password:  password,
		CACert:    caPEM,
		ServerID:  uint32(curSID),
		Databases: dbs,
		Accounts:  m.collectPrimaryPairingDBAccounts(ctx, row, dbs),
	}
	token, err := encodeMySQLPairingToken(payload)
	if err != nil {
		dropAllPairingHosts()
		return entry, payload, restarted, err
	}
	encToken, err := store.Encrypt(m.cfg.AESKey, token)
	if err != nil {
		dropAllPairingHosts()
		return entry, payload, restarted, err
	}

	rec := mysqlPrimaryEntryRecord{
		ID:          store.ID(),
		Name:        strings.TrimSpace(name),
		Host:        host,
		Port:        port,
		AllowedHost: allowedHostStr,
		Username:    user,
		Databases:   dbs,
		TokenEnc:    encToken,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	records, err := m.loadMySQLPrimaryEntryRecords(ctx, row.ID)
	if err != nil {
		dropAllPairingHosts()
		return entry, payload, restarted, err
	}
	records = append([]mysqlPrimaryEntryRecord{rec}, records...)
	if err := m.saveMySQLPrimaryEntryRecords(ctx, row.ID, records); err != nil {
		dropAllPairingHosts()
		return entry, payload, restarted, err
	}

	entry = MySQLPrimaryEntry{
		ID:          rec.ID,
		Name:        rec.Name,
		Host:        rec.Host,
		Port:        rec.Port,
		AllowedHost: rec.AllowedHost,
		Username:    rec.Username,
		Databases:   rec.Databases,
		Token:       token,
		Active:      true,
		CreatedAt:   rec.CreatedAt,
	}
	return entry, payload, restarted, nil
}

func (m *Module) createMySQLPairingToken(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 120*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlCreatePairReq
	if !response.Bind(c, &in) {
		return
	}
	host := strings.TrimSpace(in.Host)
	if host == "" {
		host = m.resolveSuggestedPublicHost(ctx)
	}
	if host == "" {
		host = extractHostFromHTTP(c.Request.Host)
	}

	release, err := m.tasks.Acquire(LockKey("mysql:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	entry, _, restarted, err := m.createPairingOnPrimary(ctx, instance, in.Name, host, in.Port, in.AllowedHost, in.Databases, in.EnableRemoteAccess)
	if err != nil {
		failure(c, err)
		return
	}

	row, err := m.mysqlReplicationInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	state, err := m.buildMySQLReplicationState(ctx, row)
	if err != nil {
		failure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Set("panel.auditName", net.JoinHostPort(entry.Host, strconv.Itoa(entry.Port)))
	response.OK(c, gin.H{
		"entry":     entry,
		"token":     entry.Token,
		"restarted": restarted,
		"databases": entry.Databases,
		"host":      entry.Host,
		"port":      entry.Port,
		"state":     state,
	})
}

func (m *Module) deleteMySQLPairingEntry(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	instance, pairID := c.Param("instance"), c.Param("pairId")
	release, err := m.tasks.Acquire(LockKey("mysql:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	row, err := m.mysqlReplicationInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	records, err := m.loadMySQLPrimaryEntryRecords(ctx, row.ID)
	if err != nil {
		failure(c, err)
		return
	}
	index := slices.IndexFunc(records, func(rec mysqlPrimaryEntryRecord) bool { return rec.ID == pairID })
	if index < 0 {
		response.FailEvent(c, response.NotFound, "error.mysql_repl_entry_not_found")
		return
	}
	removed := records[index]
	records = slices.Delete(records, index, index+1)
	if err := m.saveMySQLPrimaryEntryRecords(ctx, row.ID, records); err != nil {
		failure(c, err)
		return
	}

	if row.Running && replUsernamePattern.MatchString(removed.Username) {
		if _, db, openErr := m.openMySQLInstance(ctx, row.ID); openErr == nil {
			hosts, _, _ := parseAllowedReplicaHosts(removed.AllowedHost)
			for _, h := range hosts {
				_, _ = db.ExecContext(ctx, "DROP USER IF EXISTS ?@?", removed.Username, h)
			}
			_ = db.Close()
		}
	}

	state, err := m.buildMySQLReplicationState(ctx, row)
	if err != nil {
		failure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Set("panel.auditName", removed.Username)
	response.OK(c, state)
}

func (m *Module) inspectMySQLPairingToken(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlInspectPairReq
	if !response.Bind(c, &in) {
		return
	}
	payload, err := decodeMySQLPairingToken(in.Token)
	if err != nil {
		failure(c, err)
		return
	}
	row, localDB, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	var localVersion string
	_ = localDB.QueryRowContext(ctx, "SELECT VERSION()").Scan(&localVersion)
	localVars, _ := mysqlPairs(ctx, localDB, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('server_id','server_uuid')")
	localDBs := m.queryMySQLDatabases(ctx, localDB, row)
	existingRecords, _ := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
	existingChannels := queryReplicaChannels(ctx, localDB, row, existingRecords)
	_ = localDB.Close()

	remoteDB, err := connectMySQLSource(ctx, payload.Host, payload.Port, payload.User, payload.Password, "verify_ca", payload.CACert)
	if err != nil {
		failure(c, classifyReplicationConnectError(err))
		return
	}
	defer remoteDB.Close()

	var version string
	_ = remoteDB.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)
	remoteVars, err := mysqlPairs(ctx, remoteDB, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('server_id','server_uuid','log_bin','gtid_mode','have_ssl','ssl_cert','tls_version')")
	if err != nil {
		failure(c, err)
		return
	}
	if localVars["server_uuid"] != "" && remoteVars["server_uuid"] == localVars["server_uuid"] {
		response.FailEvent(c, response.Invalid, "error.mysql_repl_cannot_replicate_from_self")
		return
	}
	remoteDBs := queryRemoteNonSystemDBs(ctx, remoteDB)
	targetDBs := payload.Databases
	if len(targetDBs) == 0 {
		targetDBs = remoteDBs
	}
	mergeChannel := ""
	mergeChannelName := ""
	var otherChannels []MySQLReplicaStatus
	for _, ch := range existingChannels {
		samePrimary := (remoteVars["server_uuid"] != "" && ch.SourceUUID == remoteVars["server_uuid"]) ||
			(ch.SourceUUID == "" && ch.SourceHost == payload.Host && ch.SourcePort == payload.Port)
		if samePrimary && mergeChannel == "" {
			mergeChannel = ch.Channel
			mergeChannelName = ch.Name
		} else {
			otherChannels = append(otherChannels, ch)
		}
	}
	conflicts := findConflictingDatabases(localDBs, targetDBs)
	channelConflicts := findOverlappingChannelDBs(otherChannels, targetDBs)
	versionWarning := checkMajorVersionCompatibility(localVersion, version)

	response.OK(c, gin.H{
		"host":                 payload.Host,
		"port":                 payload.Port,
		"serverId":             payload.ServerID,
		"version":              version,
		"localVersion":         localVersion,
		"versionWarning":       versionWarning,
		"gtidMode":             remoteVars["gtid_mode"],
		"haveSsl":              detectMySQLSSLActive(remoteVars),
		"databases":            payload.Databases,
		"remoteDatabases":      remoteDBs,
		"conflictingDatabases": conflicts,
		"conflictingChannels":  channelConflicts,
		"mergeChannel":         mergeChannel,
		"mergeChannelName":     mergeChannelName,
	})
}

func (m *Module) applyMySQLPairingToken(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlApplyPairReq
	if !response.Bind(c, &in) {
		return
	}
	payload, err := decodeMySQLPairingToken(in.Token)
	if err != nil {
		failure(c, err)
		return
	}

	release, err := m.tasks.Acquire(LockKey("mysql:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	result, state, err := m.applyPairingPayload(ctx, instance, in.Name, payload, in.SyncExistingData, in.ReadOnly, "", 0)
	if err != nil {
		failure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Set("panel.auditName", net.JoinHostPort(payload.Host, strconv.Itoa(payload.Port)))
	response.OK(c, gin.H{
		"restarted":       result.restarted,
		"async":           result.async,
		"merged":          result.merged,
		"channel":         result.channel,
		"clonedDatabases": result.clonedDBs,
		"state":           state,
	})
}

func (m *Module) connectSiblingMySQL(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlConnectSiblingReq
	if !response.Bind(c, &in) {
		return
	}
	if in.SourceInstanceID == "" {
		in.SourceInstanceID = "default"
	}
	if in.SourceInstanceID == instance {
		response.FailEvent(c, response.Invalid, "error.mysql_repl_cannot_replicate_from_self")
		return
	}

	// Lock instances in deterministic order to avoid deadlocks.
	first, second := instance, in.SourceInstanceID
	if second < first {
		first, second = second, first
	}
	rel1, err := m.tasks.Acquire(LockKey("mysql:" + first))
	if err != nil {
		failure(c, err)
		return
	}
	defer rel1()
	rel2, err := m.tasks.Acquire(LockKey("mysql:" + second))
	if err != nil {
		failure(c, err)
		return
	}
	defer rel2()

	targetRow, err := m.mysqlReplicationInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	sourceRow, err := m.mysqlReplicationInstance(ctx, in.SourceInstanceID)
	if err != nil {
		failure(c, err)
		return
	}
	if !sourceRow.Running || !targetRow.Running {
		response.FailEvent(c, response.Invalid, "error.please_start_the_instance_first")
		return
	}

	sourceHost := ""
	sourcePort := sourceRow.Port
	dialHost := ""
	dialPort := 0
	enableRemote := false

	if targetRow.NetworkReady && sourceRow.NetworkReady && sourceRow.ContainerHost != "" {
		sourceHost = sourceRow.ContainerHost
		sourcePort = 3306
		dialHost = "127.0.0.1"
		dialPort = sourceRow.Port
	} else {
		sourceHost = m.resolveSuggestedPublicHost(ctx)
		if sourceHost == "" {
			sourceHost = extractHostFromHTTP(c.Request.Host)
		}
		if sourceHost == "" {
			sourceHost = "127.0.0.1"
		}
		enableRemote = true
	}

	createdEntry, payload, primaryRestarted, err := m.createPairingOnPrimary(
		ctx,
		sourceRow.ID,
		targetRow.Name,
		sourceHost,
		sourcePort,
		"%",
		in.Databases,
		enableRemote,
	)
	if err != nil {
		failure(c, err)
		return
	}

	// After primary restart, refresh sibling port for host dial if applicable.
	if dialHost == "127.0.0.1" {
		if refreshed, rErr := m.mysqlReplicationInstance(ctx, sourceRow.ID); rErr == nil && refreshed.Port > 0 {
			dialPort = refreshed.Port
		}
	}

	replicaName := strings.TrimSpace(in.Name)
	if replicaName == "" {
		replicaName = sourceRow.Name
	}
	result, state, err := m.applyPairingPayload(ctx, targetRow.ID, replicaName, payload, in.SyncExistingData, in.ReadOnly, dialHost, dialPort)
	if err != nil {
		// Roll back the pairing entry & replication user just created on the primary.
		if records, loadErr := m.loadMySQLPrimaryEntryRecords(ctx, sourceRow.ID); loadErr == nil {
			if idx := slices.IndexFunc(records, func(rec mysqlPrimaryEntryRecord) bool { return rec.ID == createdEntry.ID }); idx >= 0 {
				removed := records[idx]
				_ = m.saveMySQLPrimaryEntryRecords(ctx, sourceRow.ID, slices.Delete(records, idx, idx+1))
				if replUsernamePattern.MatchString(removed.Username) {
					if _, srcDB, openErr := m.openMySQLInstance(ctx, sourceRow.ID); openErr == nil {
						hosts, _, _ := parseAllowedReplicaHosts(removed.AllowedHost)
						for _, h := range hosts {
							_, _ = srcDB.ExecContext(ctx, "DROP USER IF EXISTS ?@?", removed.Username, h)
						}
						_ = srcDB.Close()
					}
				}
			}
		}
		failure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Set("panel.auditName", sourceRow.ID+"->"+targetRow.ID)
	response.OK(c, gin.H{
		"restarted":       primaryRestarted || result.restarted,
		"async":           result.async,
		"merged":          result.merged,
		"channel":         result.channel,
		"clonedDatabases": result.clonedDBs,
		"state":           state,
	})
}

type applyPairingResult struct {
	restarted bool
	async     bool
	merged    bool
	channel   string
	clonedDBs []string
}

func preCreateReplicatedDatabases(ctx context.Context, db *sql.DB, targetDBs []string) error {
	if len(targetDBs) == 0 {
		return nil
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	_, sqlLogBinErr := conn.ExecContext(ctx, "SET SESSION sql_log_bin = 0")
	defer func() {
		if sqlLogBinErr == nil {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SET SESSION sql_log_bin = 1")
		}
		_ = conn.Close()
	}()
	for _, dbName := range targetDBs {
		if !replDBNamePattern.MatchString(dbName) || isSystemMySQLSchema(dbName) {
			continue
		}
		if _, err := conn.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS `"+dbName+"` DEFAULT CHARACTER SET utf8mb4"); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) applyPairingPayload(
	ctx context.Context,
	instance string,
	name string,
	payload mysqlPairingPayload,
	syncExistingData bool,
	readOnly bool,
	dialHostOverride string,
	dialPortOverride int,
) (res applyPairingResult, state MySQLReplicationState, err error) {
	row, localDB, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		return res, state, err
	}
	var localVersion string
	_ = localDB.QueryRowContext(ctx, "SELECT VERSION()").Scan(&localVersion)
	localVars, err := mysqlPairs(ctx, localDB, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('server_id','server_uuid','log_bin','gtid_mode','read_only','gtid_executed','master_info_repository','relay_log_info_repository')")
	localUsers := queryReplicationUsers(ctx, localDB)
	localReplicas := queryConnectedReplicas(ctx, localDB)
	existingRecords, _ := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
	existingChannels := queryReplicaChannels(ctx, localDB, row, existingRecords)
	_ = localDB.Close()
	if err != nil {
		return res, state, err
	}

	dialHost, dialPort := payload.Host, payload.Port
	if dialHostOverride != "" {
		dialHost = dialHostOverride
	}
	if dialPortOverride > 0 {
		dialPort = dialPortOverride
	}

	remoteDB, err := connectMySQLSource(ctx, dialHost, dialPort, payload.User, payload.Password, "verify_ca", payload.CACert)
	if err != nil {
		return res, state, classifyReplicationConnectError(err)
	}
	remoteVars, rErr := mysqlPairs(ctx, remoteDB, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('server_uuid','log_bin','gtid_mode','gtid_executed')")
	remoteDBs := queryRemoteNonSystemDBs(ctx, remoteDB)
	_ = remoteDB.Close()
	if rErr != nil {
		return res, state, rErr
	}
	remoteUUID := strings.TrimSpace(remoteVars["server_uuid"])
	if localVars["server_uuid"] != "" && remoteUUID == localVars["server_uuid"] {
		return res, state, localize.Error("error.mysql_repl_cannot_replicate_from_self")
	}

	targetDBs := payload.Databases
	if len(targetDBs) == 0 {
		targetDBs = remoteDBs
	}

	// Check whether this primary (by server_uuid or host:port) is already connected on an existing channel.
	// MySQL forbids two channels from the same replica connecting to the same primary (fatal error 1236),
	// so we merge newly requested databases into the existing channel instead.
	mergeIdx := -1
	for i, rec := range existingRecords {
		if (remoteUUID != "" && rec.SourceUUID == remoteUUID) ||
			(rec.SourceUUID == "" && rec.SourceHost == payload.Host && rec.SourcePort == payload.Port) {
			mergeIdx = i
			break
		}
	}
	var otherChannels []MySQLReplicaStatus
	for _, ch := range existingChannels {
		if mergeIdx >= 0 && ch.Channel == existingRecords[mergeIdx].Channel {
			continue
		}
		otherChannels = append(otherChannels, ch)
	}
	if overlapping := findOverlappingChannelDBs(otherChannels, targetDBs); len(overlapping) > 0 {
		return res, state, localize.Error("error.mysql_repl_channel_db_conflict", strings.Join(overlapping, ", "))
	}

	major, minor, patch, isMaria := parseMySQLVersion(localVersion)
	isMySQL5 := !isMaria && major == 5
	useNewSyntax := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 23)))
	supportsAppendGTID := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 17)))
	supportsChannelFilter := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 1)))
	supportsGetPublicKey := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 4)))

	// Merge path: append new databases into an existing channel for the same primary.
	if mergeIdx >= 0 {
		existingRec := existingRecords[mergeIdx]
		if existingRec.SyncPhase == "cloning" {
			return res, state, localize.Error("error.mysql_repl_channel_cloning_busy")
		}
		if len(existingRec.Databases) == 0 {
			// Existing channel already replicates all databases from this primary; do not narrow it.
			return res, state, localize.Error("error.mysql_repl_channel_db_conflict", strings.Join(targetDBs, ", "))
		}
		var newDBs []string
		for _, dbName := range targetDBs {
			if !slices.Contains(existingRec.Databases, dbName) {
				newDBs = append(newDBs, dbName)
			}
		}
		if len(newDBs) == 0 {
			return res, state, localize.Error("error.mysql_repl_channel_db_conflict", strings.Join(targetDBs, ", "))
		}

		row, db, openErr := m.openMySQLInstance(ctx, row.ID)
		if openErr != nil {
			return res, state, openErr
		}
		defer db.Close()

		// Pre-create databases and configure username/password/permissions immediately before cloning.
		if err := preCreateReplicatedDatabases(ctx, db, newDBs); err != nil {
			return res, state, err
		}
		if err := m.syncReplicatedDatabaseAccounts(ctx, db, row, payload.Accounts); err != nil {
			return res, state, err
		}
		if readOnly || existingRec.ReadOnly {
			if err := m.setChannelDatabasesReadOnly(ctx, db, row, newDBs, true); err != nil {
				return res, state, err
			}
		}

		mergedDBs := append(slices.Clone(existingRec.Databases), newDBs...)
		if existingRecords[mergeIdx].SourceUUID == "" && remoteUUID != "" {
			existingRecords[mergeIdx].SourceUUID = remoteUUID
		}
		if readOnly {
			existingRecords[mergeIdx].ReadOnly = true
		}

		res.merged = true
		res.channel = existingRec.Channel
		res.clonedDBs = newDBs

		if syncExistingData {
			caContainerPath, _, caErr := pkgmgr.SaveMySQLReplicaCACert(row, existingRec.Channel+"_merge", payload.CACert)
			if caErr != nil {
				return res, state, caErr
			}
			existingRecords[mergeIdx].SyncPhase = "cloning"
			existingRecords[mergeIdx].SyncError = ""
			if err := m.saveMySQLReplicaChannelRecords(ctx, row.ID, existingRecords); err != nil {
				_ = pkgmgr.RemoveMySQLReplicaCACert(row, existingRec.Channel+"_merge")
				return res, state, err
			}
			res.async = true
			go m.runReplicaAsyncMerge(row, existingRec.Channel, payload, caContainerPath, newDBs, useNewSyntax, supportsChannelFilter)
		} else {
			existingRecords[mergeIdx].Databases = mergedDBs
			_ = stopReplica(ctx, db, existingRec.Channel, useNewSyntax)
			if supportsChannelFilter {
				err = applyChannelFilterSQL(ctx, db, existingRec.Channel, mergedDBs)
			} else {
				err = applyGlobalFilter57(ctx, db, combinedChannelDBs(existingRecords), existingRecords)
			}
			if err != nil {
				return res, state, localize.Wrap("error.mysql_repl_source_config_failed", 0, err)
			}
			if err := startReplica(ctx, db, existingRec.Channel, useNewSyntax); err != nil {
				return res, state, localize.Wrap("error.mysql_repl_start_failed", 0, err)
			}
			existingRecords[mergeIdx].SyncPhase = "ready"
			existingRecords[mergeIdx].SyncError = ""
			if err := m.saveMySQLReplicaChannelRecords(ctx, row.ID, existingRecords); err != nil {
				return res, state, err
			}
			_ = m.syncReplicaChannelFiltersToConfig(ctx, row, db, existingRecords)
		}

		state, err = m.buildMySQLReplicationState(ctx, row)
		return res, state, err
	}

	// New channel path: prepare local MySQL config first.
	curSID, _ := strconv.ParseUint(localVars["server_id"], 10, 32)
	targetSID := uint32(curSID)
	if targetSID == 0 || targetSID == payload.ServerID {
		targetSID = pickDistinctServerID(payload.ServerID)
	}
	curLogBin := strings.EqualFold(localVars["log_bin"], "ON") || localVars["log_bin"] == "1"
	curGTID := strings.EqualFold(localVars["gtid_mode"], "ON")
	curReadOnly := strings.EqualFold(localVars["read_only"], "ON") || localVars["read_only"] == "1"

	var currentDoDBs []string
	if settings, sErr := m.packages.DatabaseInstanceSettings(ctx, "mysql", row.ID); sErr == nil {
		var tmp MySQLReplicationState
		parseMySQLReplicationDefaultsFromConfig(settings.Content, &tmp)
		currentDoDBs = tmp.ReplicateDoDBs
	}

	needTableRepoRestart := isMySQL5 && (!strings.EqualFold(localVars["master_info_repository"], "TABLE") || !strings.EqualFold(localVars["relay_log_info_repository"], "TABLE"))
	needRestart := targetSID != uint32(curSID) || !curLogBin || !curGTID || needTableRepoRestart
	cfgChanged, _, err := m.packages.UpdateMySQLReplicationConfig(ctx, row.ID, "", pkgmgr.MySQLReplicationConfig{
		ServerID:         targetSID,
		EnableBinlog:     true,
		EnableGTID:       true,
		ReadOnly:         curReadOnly,
		IsMySQL5:         isMySQL5,
		SkipReplicaStart: hasStoppedReplicaChannel(existingRecords),
		UseNewSyntax:     mysqlSupportsSkipReplicaStart(localVersion),
		ReplicateDoDBs:   currentDoDBs,
	}, false)
	if err != nil {
		return res, state, err
	}
	if needRestart || cfgChanged {
		if err := m.packages.DatabaseInstanceAction(ctx, "mysql", row.ID, "restart"); err != nil {
			return res, state, err
		}
		res.restarted = true
	}

	channel := randomReplicaChannelName(existingRecords, existingChannels)
	caContainerPath, _, err := pkgmgr.SaveMySQLReplicaCACert(row, channel, payload.CACert)
	if err != nil {
		return res, state, err
	}

	row, db, err := m.openMySQLInstanceAfterRestart(ctx, row.ID, res.restarted)
	if err != nil {
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
		return res, state, err
	}
	defer db.Close()

	// Pre-create databases and configure username/password/permissions immediately so they are visible right away.
	if err := preCreateReplicatedDatabases(ctx, db, targetDBs); err != nil {
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
		return res, state, err
	}
	if err := m.syncReplicatedDatabaseAccounts(ctx, db, row, payload.Accounts); err != nil {
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
		return res, state, err
	}
	if readOnly {
		if err := m.setChannelDatabasesReadOnly(ctx, db, row, targetDBs, true); err != nil {
			_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
			return res, state, err
		}
	}

	primaryEntries := m.loadMySQLPrimaryEntries(ctx, row.ID, localUsers)
	hasExistingGTIDState := len(existingChannels) > 0 || len(primaryEntries) > 0 || len(localReplicas) > 0 || len(localUsers) > 0 || strings.TrimSpace(localVars["gtid_executed"]) != ""
	remoteHasGTID := strings.TrimSpace(remoteVars["gtid_executed"]) != ""

	res.channel = channel
	rec := mysqlReplicaChannelRecord{
		ID:           store.ID(),
		Name:         strings.TrimSpace(name),
		Channel:      channel,
		SourceHost:   payload.Host,
		SourcePort:   payload.Port,
		SourceUser:   payload.User,
		SourceUUID:   remoteUUID,
		Databases:    payload.Databases,
		ReadOnly:     readOnly,
		AutoPosition: true,
		SyncPhase:    "ready",
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
	}

	if syncExistingData && len(targetDBs) > 0 {
		rec.SyncPhase = "cloning"
		records := append([]mysqlReplicaChannelRecord{rec}, existingRecords...)
		if err := m.saveMySQLReplicaChannelRecords(ctx, row.ID, records); err != nil {
			_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
			return res, state, err
		}
		res.async = true
		res.clonedDBs = targetDBs
		go m.runReplicaAsyncSetup(
			row.ID,
			channel,
			payload,
			caContainerPath,
			targetDBs,
			hasExistingGTIDState,
			remoteHasGTID,
			major,
			minor,
			isMaria,
			useNewSyntax,
			supportsAppendGTID,
			supportsChannelFilter,
			supportsGetPublicKey,
		)
		state, err = m.buildMySQLReplicationState(ctx, row)
		return res, state, err
	}

	// Fast path without initial data clone: configure and start synchronously.
	sourceQuery, sourceArgs, err := buildReplicationSourceSQL(mysqlReplicationSourceReq{
		Channel:        channel,
		SourceHost:     payload.Host,
		SourcePort:     payload.Port,
		SourceUser:     payload.User,
		SourcePassword: payload.Password,
		Mode:           "gtid",
		TLSMode:        "verify_ca",
	}, caContainerPath, useNewSyntax, supportsGetPublicKey)
	if err != nil {
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
		return res, state, err
	}
	if _, err := db.ExecContext(ctx, sourceQuery, sourceArgs...); err != nil {
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
		return res, state, localize.Wrap("error.mysql_repl_source_config_failed", 0, err)
	}
	if supportsChannelFilter {
		err = applyChannelFilterSQL(ctx, db, channel, payload.Databases)
	} else {
		err = applyGlobalFilter57(ctx, db, combinedChannelDBs(existingRecords, payload.Databases...), existingRecords)
	}
	if err != nil {
		_ = resetReplicaAll(ctx, db, channel, useNewSyntax)
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
		return res, state, localize.Wrap("error.mysql_repl_source_config_failed", 0, err)
	}
	if err := startReplica(ctx, db, channel, useNewSyntax); err != nil {
		_ = resetReplicaAll(ctx, db, channel, useNewSyntax)
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
		return res, state, localize.Wrap("error.mysql_repl_start_failed", 0, err)
	}

	records := append([]mysqlReplicaChannelRecord{rec}, existingRecords...)
	if err := m.saveMySQLReplicaChannelRecords(ctx, row.ID, records); err != nil {
		_ = stopReplica(ctx, db, channel, useNewSyntax)
		_ = resetReplicaAll(ctx, db, channel, useNewSyntax)
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
		return res, state, err
	}
	_ = m.syncReplicaChannelFiltersToConfig(ctx, row, db, records)

	state, err = m.buildMySQLReplicationState(ctx, row)
	return res, state, err
}

func (m *Module) updateReplicaChannelSyncState(ctx context.Context, instance, channel, phase, syncErr string, autoPosition *bool) {
	m.mysqlReplMetaMu.Lock()
	defer m.mysqlReplMetaMu.Unlock()
	records, err := m.loadMySQLReplicaChannelRecords(ctx, instance)
	if err != nil {
		return
	}
	idx := slices.IndexFunc(records, func(rec mysqlReplicaChannelRecord) bool {
		return rec.Channel == channel
	})
	if idx < 0 {
		return
	}
	records[idx].SyncPhase = phase
	records[idx].SyncError = syncErr
	if autoPosition != nil {
		records[idx].AutoPosition = *autoPosition
	}
	_ = m.saveMySQLReplicaChannelRecords(ctx, instance, records)
}

func (m *Module) runReplicaAsyncSetup(
	instance string,
	channel string,
	payload mysqlPairingPayload,
	caContainerPath string,
	targetDBs []string,
	hasExistingGTIDState bool,
	remoteHasGTID bool,
	major, minor int,
	isMaria bool,
	useNewSyntax bool,
	supportsAppendGTID bool,
	supportsChannelFilter bool,
	supportsGetPublicKey bool,
) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	unlockClone := m.lockMySQLClone(instance)
	defer unlockClone()

	row, db, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}
	defer db.Close()

	strategy := "no_gtid"
	if !hasExistingGTIDState {
		if err := resetBinaryLogsAndGTIDs(ctx, db, major, minor, isMaria); err != nil {
			m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
			return
		}
		if remoteHasGTID {
			strategy = "gtid_reset"
		}
	} else if supportsAppendGTID {
		if remoteHasGTID {
			strategy = "gtid_append"
		}
	} else {
		strategy = "binlog_snapshot"
	}

	snapFile, snapPos, err := m.clonePrimaryDatabasesOverTLS(ctx, row, payload, caContainerPath, targetDBs, strategy)
	if err != nil {
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}

	// Abort cleanly if the user deleted this channel while cloning was running.
	currentRecords, _ := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
	if !slices.ContainsFunc(currentRecords, func(rec mysqlReplicaChannelRecord) bool { return rec.Channel == channel }) {
		return
	}

	replMode := "gtid"
	if strategy == "binlog_snapshot" {
		replMode = "binlog"
	}

	sourceQuery, sourceArgs, err := buildReplicationSourceSQL(mysqlReplicationSourceReq{
		Channel:        channel,
		SourceHost:     payload.Host,
		SourcePort:     payload.Port,
		SourceUser:     payload.User,
		SourcePassword: payload.Password,
		Mode:           replMode,
		SourceLogFile:  snapFile,
		SourceLogPos:   snapPos,
		TLSMode:        "verify_ca",
	}, caContainerPath, useNewSyntax, supportsGetPublicKey)
	if err != nil {
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}
	if _, err := db.ExecContext(ctx, sourceQuery, sourceArgs...); err != nil {
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}

	var otherRecords []mysqlReplicaChannelRecord
	for _, rec := range currentRecords {
		if rec.Channel != channel {
			otherRecords = append(otherRecords, rec)
		}
	}
	if supportsChannelFilter {
		err = applyChannelFilterSQL(ctx, db, channel, payload.Databases)
	} else {
		err = applyGlobalFilter57(ctx, db, combinedChannelDBs(currentRecords), otherRecords)
	}
	if err != nil {
		_ = resetReplicaAll(ctx, db, channel, useNewSyntax)
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}
	if err := startReplica(ctx, db, channel, useNewSyntax); err != nil {
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}

	autoPos := replMode == "gtid"
	m.updateReplicaChannelSyncState(ctx, instance, channel, "ready", "", &autoPos)
	if refreshedRecords, rErr := m.loadMySQLReplicaChannelRecords(ctx, row.ID); rErr == nil {
		_ = m.syncReplicaChannelFiltersToConfig(ctx, row, db, refreshedRecords)
	}
}

func (m *Module) runReplicaAsyncMerge(
	initialRow pkgmgr.DatabaseInstance,
	channel string,
	payload mysqlPairingPayload,
	tempCAContainerPath string,
	newDBs []string,
	useNewSyntax bool,
	supportsChannelFilter bool,
) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	defer func() {
		_ = pkgmgr.RemoveMySQLReplicaCACert(initialRow, channel+"_merge")
	}()

	instance := initialRow.ID
	unlockClone := m.lockMySQLClone(instance)
	defer unlockClone()

	row, db, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}
	defer db.Close()

	_ = stopReplica(ctx, db, channel, useNewSyntax)

	// Clone only the newly appended databases with --set-gtid-purged=OFF so we do not collide
	// with GTIDs already executed by this channel from the same primary.
	if _, _, err := m.clonePrimaryDatabasesOverTLS(ctx, row, payload, tempCAContainerPath, newDBs, "no_gtid"); err != nil {
		_ = startReplica(ctx, db, channel, useNewSyntax)
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}

	currentRecords, _ := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
	idx := slices.IndexFunc(currentRecords, func(rec mysqlReplicaChannelRecord) bool { return rec.Channel == channel })
	if idx < 0 {
		return
	}
	mergedDBs := slices.Clone(currentRecords[idx].Databases)
	for _, dbName := range newDBs {
		if !slices.Contains(mergedDBs, dbName) {
			mergedDBs = append(mergedDBs, dbName)
		}
	}
	currentRecords[idx].Databases = mergedDBs

	var otherRecords []mysqlReplicaChannelRecord
	for _, rec := range currentRecords {
		if rec.Channel != channel {
			otherRecords = append(otherRecords, rec)
		}
	}
	if supportsChannelFilter {
		err = applyChannelFilterSQL(ctx, db, channel, currentRecords[idx].Databases)
	} else {
		err = applyGlobalFilter57(ctx, db, combinedChannelDBs(currentRecords), otherRecords)
	}
	if err != nil {
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}
	if err := startReplica(ctx, db, channel, useNewSyntax); err != nil {
		m.updateReplicaChannelSyncState(ctx, instance, channel, "failed", err.Error(), nil)
		return
	}

	m.mysqlReplMetaMu.Lock()
	currentRecords, _ = m.loadMySQLReplicaChannelRecords(ctx, row.ID)
	if idx := slices.IndexFunc(currentRecords, func(rec mysqlReplicaChannelRecord) bool { return rec.Channel == channel }); idx >= 0 {
		merged := slices.Clone(currentRecords[idx].Databases)
		for _, dbName := range newDBs {
			if !slices.Contains(merged, dbName) {
				merged = append(merged, dbName)
			}
		}
		currentRecords[idx].Databases = merged
		currentRecords[idx].SyncPhase = "ready"
		currentRecords[idx].SyncError = ""
		_ = m.saveMySQLReplicaChannelRecords(ctx, row.ID, currentRecords)
	}
	_ = m.syncReplicaChannelFiltersToConfig(ctx, row, db, currentRecords)
	m.mysqlReplMetaMu.Unlock()
}

func findOverlappingChannelDBs(existing []MySQLReplicaStatus, targets []string) []string {
	if len(existing) == 0 || len(targets) == 0 {
		return nil
	}
	targetSet := make(map[string]bool, len(targets))
	for _, dbName := range targets {
		targetSet[dbName] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, ch := range existing {
		if len(ch.ReplicateDoDBs) == 0 {
			for _, dbName := range targets {
				if !seen[dbName] {
					seen[dbName] = true
					out = append(out, dbName)
				}
			}
			continue
		}
		for _, dbName := range ch.ReplicateDoDBs {
			if targetSet[dbName] && !seen[dbName] {
				seen[dbName] = true
				out = append(out, dbName)
			}
		}
	}
	return out
}

func findConflictingDatabases(localDBs []MySQLDatabaseSummary, targets []string) []string {
	existing := make(map[string]int64, len(localDBs))
	for _, item := range localDBs {
		existing[item.Name] = item.Tables
	}
	var out []string
	for _, target := range targets {
		if tables, ok := existing[target]; ok && tables > 0 {
			out = append(out, target)
		}
	}
	return out
}

func checkMajorVersionCompatibility(localVer, remoteVer string) string {
	lMaj, lMin, _, lMaria := parseMySQLVersion(localVer)
	rMaj, rMin, _, rMaria := parseMySQLVersion(remoteVer)
	if lMaj == 0 || rMaj == 0 {
		return ""
	}
	if lMaria != rMaria || lMaj != rMaj || (lMaj == 8 && lMin != rMin && (lMin == 4 || rMin == 4)) {
		return fmt.Sprintf("MySQL %s vs %s", remoteVer, localVer)
	}
	return ""
}

func classifyReplicationConnectError(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "connection refused") || strings.Contains(msg, "i/o timeout") || strings.Contains(msg, "no route to host"):
		return localize.Wrap("error.mysql_repl_network_unreachable", 0, err)
	case strings.Contains(msg, "x509:") || strings.Contains(msg, "tls:") || strings.Contains(msg, "certificate"):
		return localize.Wrap("error.mysql_repl_tls_handshake_failed", 0, err)
	case strings.Contains(msg, "access denied"):
		return localize.Wrap("error.mysql_repl_auth_failed", 0, err)
	default:
		return err
	}
}

func queryRemoteNonSystemDBs(ctx context.Context, db *sql.DB) []string {
	out := []string{}
	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil && !isSystemMySQLSchema(name) && replDBNamePattern.MatchString(name) {
			out = append(out, name)
		}
	}
	return out
}

func resetBinaryLogsAndGTIDs(ctx context.Context, db *sql.DB, major, minor int, isMaria bool) error {
	queries := []string{"RESET MASTER", "RESET BINARY LOGS AND GTIDS"}
	if !isMaria && (major > 8 || (major == 8 && minor >= 2)) {
		queries = []string{"RESET BINARY LOGS AND GTIDS", "RESET MASTER"}
	}
	return execWithSyntaxFallback(ctx, db, queries)
}

var masterDataLinePattern = regexp.MustCompile(`CHANGE (?:MASTER|REPLICATION SOURCE) TO (?:MASTER|SOURCE)_LOG_FILE='([^']+)', (?:MASTER|SOURCE)_LOG_POS=(\d+)`)

func (m *Module) clonePrimaryDatabasesOverTLS(ctx context.Context, row pkgmgr.DatabaseInstance, payload mysqlPairingPayload, caContainerPath string, databases []string, strategy string) (snapFile string, snapPos uint64, err error) {
	dockerPath, err := executor.LookPath("docker")
	if err != nil {
		return "", 0, localize.Error("error.docker_not_found_unable_to_run_database")
	}
	rootPassword, err := m.packages.DatabaseInstancePassword("mysql", row.ID)
	if err != nil {
		return "", 0, err
	}
	socket := "/var/run/mysqld/mysqld.sock"
	if row.ID == "default" {
		socket = m.packages.MySQLSocket()
	}

	isMaria := strings.Contains(strings.ToLower(row.Version), "mariadb")
	gtidPurgedFlag := "--set-gtid-purged=OFF"
	if strategy == "gtid_reset" || strategy == "gtid_append" {
		gtidPurgedFlag = "--set-gtid-purged=ON"
	}

	dumpArgs := []string{
		"exec", "-i", "-e", "MYSQL_PWD", row.ContainerID,
		"mysqldump", "--no-defaults",
		"--protocol=TCP",
		"--host=" + payload.Host,
		"--port=" + strconv.Itoa(payload.Port),
		"--user=" + payload.User,
	}
	if isMaria {
		dumpArgs = append(dumpArgs, "--ssl", "--ssl-ca="+caContainerPath)
	} else {
		dumpArgs = append(dumpArgs, "--ssl-mode=VERIFY_CA", "--ssl-ca="+caContainerPath)
	}
	dumpArgs = append(dumpArgs,
		"--single-transaction",
		"--no-tablespaces",
		"--quick",
		"--routines",
		"--triggers",
		"--events",
	)
	if !isMaria {
		dumpArgs = append(dumpArgs, gtidPurgedFlag)
	}
	dumpArgs = append(dumpArgs, "--default-character-set=utf8mb4")
	if strategy == "binlog_snapshot" {
		dumpArgs = append(dumpArgs, "--master-data=2")
	}
	dumpArgs = append(dumpArgs, "--add-drop-database", "--databases")
	dumpArgs = append(dumpArgs, databases...)

	importArgs := []string{
		"exec", "-i", "-e", "MYSQL_PWD", row.ContainerID,
		"mysql", "--no-defaults",
		"--protocol=SOCKET",
		"--socket=" + socket,
		"--user=root",
		"--default-character-set=utf8mb4",
	}

	pipeCtx, pipeCancel := context.WithCancel(ctx)
	defer pipeCancel()

	dumpCmd := exec.CommandContext(pipeCtx, dockerPath, dumpArgs...)
	dumpCmd.Env = append(executor.DefaultEnv(), "MYSQL_PWD="+payload.Password)
	var dumpErrBuf bytes.Buffer
	dumpCmd.Stderr = &dumpErrBuf

	importCmd := exec.CommandContext(pipeCtx, dockerPath, importArgs...)
	importCmd.Env = append(executor.DefaultEnv(), "MYSQL_PWD="+rootPassword)
	var importErrBuf bytes.Buffer
	importCmd.Stderr = &importErrBuf

	dumpStdout, err := dumpCmd.StdoutPipe()
	if err != nil {
		return "", 0, err
	}
	importStdin, err := importCmd.StdinPipe()
	if err != nil {
		return "", 0, err
	}

	if err := importCmd.Start(); err != nil {
		return "", 0, err
	}
	if err := dumpCmd.Start(); err != nil {
		_ = importStdin.Close()
		pipeCancel()
		_ = importCmd.Wait()
		return "", 0, err
	}

	streamDone := make(chan error, 1)
	go func() {
		defer importStdin.Close()
		if strategy == "no_gtid" {
			if _, wErr := importStdin.Write([]byte("SET SESSION sql_log_bin = 0;\n")); wErr != nil {
				streamDone <- wErr
				return
			}
		}
		reader := bufio.NewReaderSize(dumpStdout, 64*1024)
		for {
			line, readErr := reader.ReadBytes('\n')
			if len(line) > 0 {
				if strategy == "binlog_snapshot" && snapFile == "" {
					if matches := masterDataLinePattern.FindSubmatch(line); len(matches) == 3 {
						snapFile = string(matches[1])
						snapPos, _ = strconv.ParseUint(string(matches[2]), 10, 64)
					}
				} else if strategy == "gtid_append" && bytes.HasPrefix(line, []byte("SET @@GLOBAL.GTID_PURGED='")) {
					line = bytes.Replace(line, []byte("SET @@GLOBAL.GTID_PURGED='"), []byte("SET @@GLOBAL.GTID_PURGED='+"), 1)
				}
				if _, wErr := importStdin.Write(line); wErr != nil {
					streamDone <- wErr
					return
				}
			}
			if readErr != nil {
				if errors.Is(readErr, io.EOF) {
					streamDone <- nil
				} else {
					streamDone <- readErr
				}
				return
			}
		}
	}()

	streamErr := <-streamDone
	if streamErr != nil {
		_ = dumpStdout.Close()
		pipeCancel()
	}
	dumpWaitErr := dumpCmd.Wait()
	importWaitErr := importCmd.Wait()

	if dumpWaitErr != nil || importWaitErr != nil || streamErr != nil {
		msg := strings.TrimSpace(dumpErrBuf.String())
		if imp := strings.TrimSpace(importErrBuf.String()); imp != "" {
			if msg != "" {
				msg += "; "
			}
			msg += imp
		}
		if msg == "" {
			err = errors.Join(dumpWaitErr, streamErr, importWaitErr)
			msg = err.Error()
		}
		return "", 0, errors.New(msg)
	}
	if strategy == "binlog_snapshot" && snapFile == "" {
		return "", 0, localize.Error("error.mysql_repl_snapshot_coords_missing")
	}
	return snapFile, snapPos, nil
}
