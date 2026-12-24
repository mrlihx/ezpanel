package database

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
)

var (
	replUsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,32}$`)
	replHostPattern     = regexp.MustCompile(`^[a-zA-Z0-9._:%-]{1,255}$`)
	replSourceHostRegex = regexp.MustCompile(`^[a-zA-Z0-9.-]{1,253}$`)
	replChannelPattern  = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
)

// MySQLReplicationUser describes a replication-privileged MySQL account.
type MySQLReplicationUser struct {
	Username string `json:"username"`
	Host     string `json:"host"`
	SSLType  string `json:"sslType"`
}

// MySQLConnectedReplica represents a replica currently registered with this primary.
type MySQLConnectedReplica struct {
	ServerID int64  `json:"serverId"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	UUID     string `json:"uuid"`
}

// MySQLDatabaseSummary describes an existing user database eligible for replication.
type MySQLDatabaseSummary struct {
	Name      string `json:"name"`
	Tables    int64  `json:"tables"`
	SizeBytes int64  `json:"sizeBytes"`
	Username  string `json:"username,omitempty"`
}

// MySQLPrimaryEntry represents an independent saved primary replication pairing config.
type MySQLPrimaryEntry struct {
	ID          string   `json:"id"`
	Name        string   `json:"name,omitempty"`
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	AllowedHost string   `json:"allowedHost,omitempty"`
	Username    string   `json:"username"`
	Databases   []string `json:"databases,omitempty"`
	Token       string   `json:"token,omitempty"`
	HasToken    bool     `json:"hasToken"`
	Active      bool     `json:"active"`
	CreatedAt   string   `json:"createdAt"`
}

// MySQLSiblingInstance describes another running MySQL container on the same host.
type MySQLSiblingInstance struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Version      string `json:"version"`
	Port         int    `json:"port"`
	NetworkReady bool   `json:"networkReady"`
}

// MySQLPrimaryStatus holds primary binlog coordinates and connected replica summary.
type MySQLPrimaryStatus struct {
	BinlogFile      string                  `json:"binlogFile"`
	BinlogPosition  string                  `json:"binlogPosition"`
	ExecutedGTIDSet string                  `json:"executedGtidSet"`
	Replicas        []MySQLConnectedReplica `json:"replicas"`
	Users           []MySQLReplicationUser  `json:"users"`
	Entries         []MySQLPrimaryEntry     `json:"entries"`
}

// MySQLReplicaStatus holds normalized replication status for a channel across MySQL 5.7 / 8.0 / 8.4+.
type MySQLReplicaStatus struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name,omitempty"`
	Channel             string   `json:"channel"`
	Configured          bool     `json:"configured"`
	Running             bool     `json:"running"`
	SourceHost          string   `json:"sourceHost"`
	SourcePort          int      `json:"sourcePort"`
	SourceUser          string   `json:"sourceUser"`
	SourceUUID          string   `json:"sourceUuid,omitempty"`
	IORunning           string   `json:"ioRunning"`
	SQLRunning          string   `json:"sqlRunning"`
	SecondsBehindSource *int64   `json:"secondsBehindSource"`
	SourceLogFile       string   `json:"sourceLogFile"`
	ReadSourceLogPos    string   `json:"readSourceLogPos"`
	RelaySourceLogFile  string   `json:"relaySourceLogFile"`
	ExecSourceLogPos    string   `json:"execSourceLogPos"`
	RetrievedGTIDSet    string   `json:"retrievedGtidSet"`
	ExecutedGTIDSet     string   `json:"executedGtidSet"`
	AutoPosition        bool     `json:"autoPosition"`
	SSLAllowed          string   `json:"sslAllowed"`
	CAConfigured        bool     `json:"caConfigured"`
	ReplicateDoDBs      []string `json:"replicateDoDbs,omitempty"`
	ReadOnly            bool     `json:"readOnly"`
	SyncPhase           string   `json:"syncPhase,omitempty"`
	SyncError           string   `json:"syncError,omitempty"`
	LastIOError         string   `json:"lastIOError"`
	LastSQLError        string   `json:"lastSQLError"`
	LastErrno           string   `json:"lastErrno"`
	CreatedAt           string   `json:"createdAt,omitempty"`
}

// MySQLReplicationState represents the full replication state of a MySQL instance.
type MySQLReplicationState struct {
	InstanceID             string                 `json:"instanceId"`
	InstanceName           string                 `json:"instanceName"`
	Version                string                 `json:"version"`
	Running                bool                   `json:"running"`
	Port                   int                    `json:"port"`
	RemoteAccess           bool                   `json:"remoteAccess"`
	ConfigRevision         string                 `json:"configRevision"`
	Role                   string                 `json:"role"`
	ServerID               uint32                 `json:"serverId"`
	ServerUUID             string                 `json:"serverUuid"`
	LogBin                 bool                   `json:"logBin"`
	BinlogFormat           string                 `json:"binlogFormat"`
	GTIDMode               string                 `json:"gtidMode"`
	EnforceGTIDConsistency string                 `json:"enforceGtidConsistency"`
	ReadOnly               bool                   `json:"readOnly"`
	SuperReadOnly          bool                   `json:"superReadOnly"`
	HaveSSL                string                 `json:"haveSsl"`
	TLSCACert              string                 `json:"tlsCaCert,omitempty"`
	PublicIP               string                 `json:"publicIp,omitempty"`
	ReplicateDoDBs         []string               `json:"replicateDoDbs,omitempty"`
	Databases              []MySQLDatabaseSummary `json:"databases"`
	SiblingInstances       []MySQLSiblingInstance `json:"siblingInstances"`
	Primary                MySQLPrimaryStatus     `json:"primary"`
	Replicas               []MySQLReplicaStatus   `json:"replicas"`
}

type mysqlReplicationConfigReq struct {
	Revision     string `json:"revision"`
	ServerID     uint32 `json:"serverId"`
	EnableBinlog bool   `json:"enableBinlog"`
	EnableGTID   bool   `json:"enableGtid"`
	ReadOnly     bool   `json:"readOnly"`
	Restart      bool   `json:"restart"`
}

type mysqlReplicationUserReq struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	Host       string `json:"host"`
	RequireSSL bool   `json:"requireSsl"`
}

type mysqlDropReplicationUserReq struct {
	Username string `json:"username"`
	Host     string `json:"host"`
}

type mysqlReplicationSourceReq struct {
	Channel        string `json:"channel"`
	SourceHost     string `json:"sourceHost"`
	SourcePort     int    `json:"sourcePort"`
	SourceUser     string `json:"sourceUser"`
	SourcePassword string `json:"sourcePassword"`
	Mode           string `json:"mode"`
	SourceLogFile  string `json:"sourceLogFile"`
	SourceLogPos   uint64 `json:"sourceLogPos"`
	TLSMode        string `json:"tlsMode"`
	CACert         string `json:"caCert"`
	StartAfter     bool   `json:"startAfter"`
}

type mysqlTestSourceReq struct {
	Channel        string `json:"channel"`
	SourceHost     string `json:"sourceHost"`
	SourcePort     int    `json:"sourcePort"`
	SourceUser     string `json:"sourceUser"`
	SourcePassword string `json:"sourcePassword"`
	TLSMode        string `json:"tlsMode"`
	CACert         string `json:"caCert"`
}

type mysqlReplicationActionReq struct {
	Action             string `json:"action"`
	Channel            string `json:"channel"`
	ExpectedSourceHost string `json:"expectedSourceHost"`
	ExpectedSourcePort int    `json:"expectedSourcePort"`
	ExpectedSourceUser string `json:"expectedSourceUser"`
}

func (m *Module) mysqlReplicationRoutes(r *gin.RouterGroup) {
	g := r.Group("/instances/mysql/:instance/replication")
	g.GET("", m.mysqlReplicationStatus)
	g.PUT("/config", m.saveMySQLReplicationConfig)
	g.POST("/users", m.createMySQLReplicationUser)
	g.DELETE("/users", m.deleteMySQLReplicationUser)
	g.POST("/source/test", m.testMySQLReplicationSource)
	g.POST("/source", m.configureMySQLReplicationSource)
	g.POST("/action", m.mysqlReplicationAction)
	g.POST("/tls/init", m.initMySQLReplicationTLS)
	g.POST("/pair/create", m.createMySQLPairingToken)
	g.POST("/pair/:pairId/reveal", m.revealMySQLPairingToken)
	g.DELETE("/pair/:pairId", m.deleteMySQLPairingEntry)
	g.POST("/pair/inspect", m.inspectMySQLPairingToken)
	g.POST("/pair/apply", m.applyMySQLPairingToken)
	g.POST("/pair/connect-sibling", m.connectSiblingMySQL)
}

func (m *Module) mysqlReplicationInstance(ctx context.Context, instance string) (pkgmgr.DatabaseInstance, error) {
	if instance == "" {
		instance = "default"
	}
	row, err := m.packages.DatabaseInstance(ctx, "mysql", instance)
	if err != nil {
		return row, err
	}
	if row.ContainerID == "" {
		return row, localize.Error("error.database_instance_does_not_exist")
	}
	return row, nil
}

func (m *Module) openMySQLInstance(ctx context.Context, instance string) (pkgmgr.DatabaseInstance, *sql.DB, error) {
	row, err := m.mysqlReplicationInstance(ctx, instance)
	if err != nil {
		return row, nil, err
	}
	if !row.Running {
		return row, nil, localize.Error("error.please_start_the_instance_first")
	}
	entry, err := m.mysqlInstanceServer(ctx, row)
	if err != nil {
		return row, nil, err
	}
	db, err := m.connect(ctx, entry, true)
	if err != nil {
		return row, nil, err
	}
	return row, db, nil
}

// openMySQLInstanceAfterRestart opens a connection to the local MySQL instance, polling for
// readiness when the container was just restarted so mysqld has time to finish booting.
func (m *Module) openMySQLInstanceAfterRestart(ctx context.Context, instance string, restarted bool) (pkgmgr.DatabaseInstance, *sql.DB, error) {
	if !restarted {
		return m.openMySQLInstance(ctx, instance)
	}
	deadline := time.Now().Add(35 * time.Second)
	var (
		row pkgmgr.DatabaseInstance
		db  *sql.DB
		err error
	)
	for {
		attemptCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		row, db, err = m.openMySQLInstance(attemptCtx, instance)
		cancel()
		if err == nil {
			return row, db, nil
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return row, nil, err
		}
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return row, nil, err
		case <-timer.C:
		}
	}
}

func (m *Module) buildMySQLReplicationState(ctx context.Context, row pkgmgr.DatabaseInstance) (MySQLReplicationState, error) {
	return m.buildMySQLReplicationStateWithDB(ctx, row, nil)
}

func (m *Module) buildMySQLReplicationStateWithDB(ctx context.Context, row pkgmgr.DatabaseInstance, existingDB *sql.DB) (MySQLReplicationState, error) {
	state := MySQLReplicationState{
		InstanceID:       row.ID,
		InstanceName:     row.Name,
		Version:          row.Version,
		Running:          row.Running,
		Port:             row.Port,
		RemoteAccess:     row.RemoteAccess,
		Role:             "standalone",
		PublicIP:         m.resolveSuggestedPublicHost(ctx),
		Databases:        []MySQLDatabaseSummary{},
		SiblingInstances: m.querySiblingMySQLInstances(ctx, row.ID),
		Primary: MySQLPrimaryStatus{
			Replicas: []MySQLConnectedReplica{},
			Users:    []MySQLReplicationUser{},
			Entries:  []MySQLPrimaryEntry{},
		},
		Replicas: []MySQLReplicaStatus{},
	}
	if settings, err := m.packages.DatabaseInstanceSettings(ctx, "mysql", row.ID); err == nil {
		state.ConfigRevision = settings.Revision
		parseMySQLReplicationDefaultsFromConfig(settings.Content, &state)
	}
	replicaRecords, _ := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
	if !row.Running {
		caPEM, _ := pkgmgr.ReadMySQLCACert(row, "")
		state.TLSCACert = caPEM
		state.Primary.Entries = m.loadMySQLPrimaryEntries(ctx, row.ID, nil)
		for _, rec := range replicaRecords {
			_, hasCA := pkgmgr.MySQLReplicaCAContainerPath(row, rec.Channel)
			state.Replicas = append(state.Replicas, MySQLReplicaStatus{
				ID:             rec.ID,
				Name:           rec.Name,
				Channel:        rec.Channel,
				Configured:     true,
				Running:        false,
				SourceHost:     rec.SourceHost,
				SourcePort:     rec.SourcePort,
				SourceUser:     rec.SourceUser,
				SourceUUID:     rec.SourceUUID,
				AutoPosition:   rec.AutoPosition,
				CAConfigured:   hasCA,
				ReplicateDoDBs: rec.Databases,
				ReadOnly:       rec.ReadOnly,
				SyncPhase:      rec.SyncPhase,
				SyncError:      rec.SyncError,
				CreatedAt:      rec.CreatedAt,
			})
		}
		hasPrimary := len(state.Primary.Entries) > 0
		hasReplica := len(state.Replicas) > 0
		switch {
		case hasPrimary && hasReplica:
			state.Role = "primary_and_replica"
		case hasPrimary:
			state.Role = "primary"
		case hasReplica:
			state.Role = "replica"
		default:
			state.Role = "standalone"
		}
		return state, nil
	}

	entry, err := m.mysqlInstanceServer(ctx, row)
	if err != nil {
		return state, err
	}
	db := existingDB
	if db == nil {
		var connErr error
		db, connErr = m.connect(ctx, entry, true)
		if connErr != nil {
			return state, connErr
		}
		defer db.Close()
	}

	var version string
	_ = db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)
	if version != "" {
		state.Version = version
	}

	vars, err := mysqlPairs(ctx, db, `SHOW GLOBAL VARIABLES WHERE Variable_name IN (
		'server_id','server_uuid','log_bin','binlog_format','gtid_mode',
		'enforce_gtid_consistency','read_only','super_read_only','have_ssl','ssl_ca','ssl_cert','tls_version'
	)`)
	if err != nil {
		return state, err
	}
	if sid, err := strconv.ParseUint(vars["server_id"], 10, 32); err == nil {
		state.ServerID = uint32(sid)
	}
	state.ServerUUID = vars["server_uuid"]
	state.LogBin = strings.EqualFold(vars["log_bin"], "ON") || vars["log_bin"] == "1"
	state.BinlogFormat = vars["binlog_format"]
	state.GTIDMode = vars["gtid_mode"]
	state.EnforceGTIDConsistency = vars["enforce_gtid_consistency"]
	state.ReadOnly = strings.EqualFold(vars["read_only"], "ON") || vars["read_only"] == "1"
	state.SuperReadOnly = strings.EqualFold(vars["super_read_only"], "ON") || vars["super_read_only"] == "1"
	state.HaveSSL = detectMySQLSSLActive(vars)

	caPEM, _ := pkgmgr.ReadMySQLCACert(row, vars["ssl_ca"])
	state.TLSCACert = caPEM

	if state.LogBin {
		for _, query := range []string{"SHOW BINARY LOG STATUS", "SHOW MASTER STATUS"} {
			rowMap, qErr := mysqlFirstRowMap(ctx, db, query)
			if qErr == nil {
				if rowMap != nil {
					state.Primary.BinlogFile = firstMapValue(rowMap, "File")
					state.Primary.BinlogPosition = firstMapValue(rowMap, "Position")
					state.Primary.ExecutedGTIDSet = firstMapValue(rowMap, "Executed_Gtid_Set")
				}
				break
			}
		}
		state.Primary.Replicas = queryConnectedReplicas(ctx, db)
	}
	state.Databases = m.queryMySQLDatabasesWithServerID(ctx, db, entry.ID)
	state.Primary.Users = queryReplicationUsers(ctx, db)
	state.Primary.Entries = m.loadMySQLPrimaryEntries(ctx, row.ID, state.Primary.Users)
	state.Replicas = queryReplicaChannels(ctx, db, row, replicaRecords)

	isPrimary := state.LogBin && (len(state.Primary.Replicas) > 0 || len(state.Primary.Users) > 0 || len(state.Primary.Entries) > 0)
	isReplica := len(state.Replicas) > 0
	switch {
	case isPrimary && isReplica:
		state.Role = "primary_and_replica"
	case isReplica:
		state.Role = "replica"
	case isPrimary:
		state.Role = "primary"
	default:
		state.Role = "standalone"
	}
	return state, nil
}

func (m *Module) mysqlReplicationStatus(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	row, err := m.mysqlReplicationInstance(ctx, c.Param("instance"))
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
	response.OK(c, state)
}

func (m *Module) saveMySQLReplicationConfig(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlReplicationConfigReq
	if !response.Bind(c, &in) {
		return
	}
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
	var existingDoDBs []string
	if settings, sErr := m.packages.DatabaseInstanceSettings(ctx, "mysql", instance); sErr == nil {
		var tmp MySQLReplicationState
		parseMySQLReplicationDefaultsFromConfig(settings.Content, &tmp)
		existingDoDBs = tmp.ReplicateDoDBs
	}
	replicaRecords, _ := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
	cfg := pkgmgr.MySQLReplicationConfig{
		ServerID:         in.ServerID,
		EnableBinlog:     in.EnableBinlog,
		EnableGTID:       in.EnableGTID,
		ReadOnly:         in.ReadOnly,
		IsMySQL5:         strings.HasPrefix(strings.TrimSpace(row.Version), "5."),
		SkipReplicaStart: hasStoppedReplicaChannel(replicaRecords),
		UseNewSyntax:     mysqlSupportsSkipReplicaStart(row.Version),
		ReplicateDoDBs:   existingDoDBs,
	}
	_, restarted, err := m.packages.UpdateMySQLReplicationConfig(ctx, instance, in.Revision, cfg, in.Restart)
	if err != nil {
		failure(c, err)
		return
	}
	row, err = m.mysqlReplicationInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	var readyDB *sql.DB
	if restarted {
		if rRow, db, waitErr := m.openMySQLInstanceAfterRestart(ctx, instance, true); waitErr == nil {
			row = rRow
			readyDB = db
			defer readyDB.Close()
		}
	}
	// When not restarting and running, apply read_only immediately if safe.
	if !restarted && row.Running {
		if _, db, openErr := m.openMySQLInstance(ctx, instance); openErr == nil {
			roVal := 0
			if in.ReadOnly {
				roVal = 1
			}
			_, _ = db.ExecContext(ctx, fmt.Sprintf("SET GLOBAL read_only = %d", roVal))
			readyDB = db
			defer readyDB.Close()
		}
	}
	state, err := m.buildMySQLReplicationStateWithDB(ctx, row, readyDB)
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"restarted": restarted, "state": state})
}

func (m *Module) createMySQLReplicationUser(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlReplicationUserReq
	if !response.Bind(c, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	in.Host = strings.TrimSpace(in.Host)
	if in.Host == "" {
		in.Host = "%"
	}
	if !replUsernamePattern.MatchString(in.Username) {
		response.FailEvent(c, response.Invalid, "error.mysql_repl_username_invalid")
		return
	}
	if !replHostPattern.MatchString(in.Host) {
		response.FailEvent(c, response.Invalid, "error.mysql_repl_host_invalid")
		return
	}
	if len(in.Password) < 8 || len(in.Password) > 128 || strings.ContainsAny(in.Password, "\r\n\x00") {
		response.FailEvent(c, response.Invalid, "error.mysql_repl_password_invalid")
		return
	}

	release, err := m.tasks.Acquire(LockKey("mysql:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	row, db, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	defer db.Close()

	sslClause := " REQUIRE NONE"
	if in.RequireSSL {
		sslClause = " REQUIRE SSL"
	}
	if _, err := db.ExecContext(ctx, "CREATE USER IF NOT EXISTS ?@? IDENTIFIED BY ?"+sslClause, in.Username, in.Host, in.Password); err != nil {
		// MySQL 5.7 might reject REQUIRE SSL inline when user already exists; try ALTER USER cleanly.
		if _, alterErr := db.ExecContext(ctx, "ALTER USER ?@? IDENTIFIED BY ?"+sslClause, in.Username, in.Host, in.Password); alterErr != nil {
			failure(c, localize.Wrap("error.mysql_repl_user_create_failed", 0, alterErr))
			return
		}
	} else if _, alterErr := db.ExecContext(ctx, "ALTER USER ?@? IDENTIFIED BY ?"+sslClause, in.Username, in.Host, in.Password); alterErr != nil {
		failure(c, localize.Wrap("error.mysql_repl_user_create_failed", 0, alterErr))
		return
	}
	if _, err := db.ExecContext(ctx, "GRANT REPLICATION SLAVE, REPLICATION CLIENT ON *.* TO ?@?", in.Username, in.Host); err != nil {
		failure(c, localize.Wrap("error.mysql_repl_user_grant_failed", 0, err))
		return
	}

	state, err := m.buildMySQLReplicationStateWithDB(ctx, row, db)
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.auditName", in.Username+"@"+in.Host)
	response.OK(c, state)
}

func (m *Module) deleteMySQLReplicationUser(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlDropReplicationUserReq
	if !response.Bind(c, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	in.Host = strings.TrimSpace(in.Host)
	if !replUsernamePattern.MatchString(in.Username) || !replHostPattern.MatchString(in.Host) {
		response.FailEvent(c, response.Invalid, "error.mysql_repl_username_invalid")
		return
	}
	if protectedUser(in.Username) {
		response.FailEvent(c, response.Invalid, "error.mysql_repl_cannot_delete_system_user")
		return
	}

	release, err := m.tasks.Acquire(LockKey("mysql:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	row, db, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, "DROP USER ?@?", in.Username, in.Host); err != nil {
		failure(c, err)
		return
	}
	state, err := m.buildMySQLReplicationStateWithDB(ctx, row, db)
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.auditName", in.Username+"@"+in.Host)
	response.OK(c, state)
}

func (m *Module) testMySQLReplicationSource(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlTestSourceReq
	if !response.Bind(c, &in) {
		return
	}
	row, localDB, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	defer localDB.Close()

	localVars, _ := mysqlPairs(ctx, localDB, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('server_id','server_uuid')")

	channel, chErr := validateChannelName(in.Channel)
	if chErr != nil {
		failure(c, chErr)
		return
	}

	caPEM := strings.TrimSpace(in.CACert)
	if caPEM == "" && (in.TLSMode == "verify_ca" || in.TLSMode == "verify_identity") {
		if caContainer, ok := pkgmgr.MySQLReplicaCAContainerPath(row, channel); ok {
			caPEM, _ = pkgmgr.ReadMySQLCACert(row, caContainer)
		}
	}

	remoteDB, err := connectMySQLSource(ctx, in.SourceHost, in.SourcePort, in.SourceUser, in.SourcePassword, in.TLSMode, caPEM)
	if err != nil {
		failure(c, err)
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

	var binlogFile, binlogPos, gtidSet string
	for _, query := range []string{"SHOW BINARY LOG STATUS", "SHOW MASTER STATUS"} {
		rowMap, qErr := mysqlFirstRowMap(ctx, remoteDB, query)
		if qErr == nil {
			if rowMap != nil {
				binlogFile = firstMapValue(rowMap, "File")
				binlogPos = firstMapValue(rowMap, "Position")
				gtidSet = firstMapValue(rowMap, "Executed_Gtid_Set")
			}
			break
		}
	}

	remoteSID, _ := strconv.ParseUint(remoteVars["server_id"], 10, 32)
	localSID, _ := strconv.ParseUint(localVars["server_id"], 10, 32)
	response.OK(c, gin.H{
		"version":           version,
		"serverId":          remoteSID,
		"serverUuid":        remoteVars["server_uuid"],
		"logBin":            strings.EqualFold(remoteVars["log_bin"], "ON") || remoteVars["log_bin"] == "1",
		"gtidMode":          remoteVars["gtid_mode"],
		"haveSsl":           detectMySQLSSLActive(remoteVars),
		"binlogFile":        binlogFile,
		"binlogPosition":    binlogPos,
		"executedGtidSet":   gtidSet,
		"serverIdCollision": remoteSID > 0 && remoteSID == localSID,
	})
}

func (m *Module) configureMySQLReplicationSource(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlReplicationSourceReq
	if !response.Bind(c, &in) {
		return
	}
	channel, chErr := validateChannelName(in.Channel)
	if chErr != nil {
		failure(c, chErr)
		return
	}
	in.Channel = channel

	release, err := m.tasks.Acquire(LockKey("mysql:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	row, db, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	defer db.Close()

	var version string
	_ = db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)
	major, minor, patch, isMaria := parseMySQLVersion(version)
	useNewSyntax := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 23)))
	supportsGetPublicKey := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 4)))

	var caContainerPath string
	var saveCA bool
	var removeCA bool
	trimmedCA := strings.TrimSpace(in.CACert)
	switch in.TLSMode {
	case "", "disabled":
		in.TLSMode = "disabled"
		removeCA = true
	case "encrypted":
		removeCA = true
	case "verify_ca", "verify_identity":
		if trimmedCA != "" {
			saveCA = true
			caContainerPath = pkgmgr.MySQLReplicaCAContainerPathTarget(channel)
		} else if existingPath, ok := pkgmgr.MySQLReplicaCAContainerPath(row, channel); ok {
			caContainerPath = existingPath
		} else {
			response.FailEvent(c, response.Invalid, "error.mysql_repl_ca_required")
			return
		}
	default:
		response.FailEvent(c, response.Invalid, "error.mysql_repl_tls_mode_invalid")
		return
	}

	// Quick pre-check of local server_id vs source if reachable or self-check skipped when remote unreachable.
	localVars, _ := mysqlPairs(ctx, db, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('server_id','server_uuid','gtid_mode')")
	if in.Mode == "" {
		in.Mode = "gtid"
	}
	if in.Mode == "gtid" && !strings.EqualFold(localVars["gtid_mode"], "ON") {
		response.FailEvent(c, response.Invalid, "error.mysql_repl_local_gtid_required")
		return
	}

	query, args, err := buildReplicationSourceSQL(in, caContainerPath, useNewSyntax, supportsGetPublicKey)
	if err != nil {
		failure(c, err)
		return
	}

	if saveCA {
		caContainerPath, _, err = pkgmgr.SaveMySQLReplicaCACert(row, channel, trimmedCA)
		if err != nil {
			failure(c, err)
			return
		}
		query, args, err = buildReplicationSourceSQL(in, caContainerPath, useNewSyntax, supportsGetPublicKey)
		if err != nil {
			failure(c, err)
			return
		}
	} else if removeCA {
		_ = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
	}

	_ = stopReplica(ctx, db, channel, useNewSyntax)
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		failure(c, localize.Wrap("error.mysql_repl_source_config_failed", 0, err))
		return
	}
	if in.StartAfter {
		if err := startReplica(ctx, db, channel, useNewSyntax); err != nil {
			failure(c, localize.Wrap("error.mysql_repl_start_failed", 0, err))
			return
		}
	}
	state, err := m.buildMySQLReplicationStateWithDB(ctx, row, db)
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.auditName", net.JoinHostPort(strings.TrimSpace(in.SourceHost), strconv.Itoa(in.SourcePort)))
	response.OK(c, state)
}

func mysqlReplicaRecordIndex(records []mysqlReplicaChannelRecord, channel string, exact bool) int {
	idx := slices.IndexFunc(records, func(rec mysqlReplicaChannelRecord) bool { return rec.Channel == channel })
	if idx < 0 && channel != "" && !exact {
		idx = slices.IndexFunc(records, func(rec mysqlReplicaChannelRecord) bool { return rec.ID == channel })
	}
	return idx
}

func (m *Module) mysqlReplicationAction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in mysqlReplicationActionReq
	if !response.Bind(c, &in) {
		return
	}
	switch in.Action {
	case "start", "stop", "reset", "readonly", "readwrite":
	default:
		response.FailEvent(c, response.Invalid, "error.mysql_repl_action_invalid")
		return
	}
	channel, chErr := validateChannelName(in.Channel)
	if chErr != nil {
		failure(c, chErr)
		return
	}

	release, err := m.tasks.Acquire(LockKey("mysql:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	row, db, err := m.openMySQLInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	defer db.Close()

	exactChannel := in.ExpectedSourceHost != ""
	if exactChannel && !slices.ContainsFunc(queryReplicaChannels(ctx, db, row, nil), func(live MySQLReplicaStatus) bool {
		return live.Channel == channel && strings.EqualFold(live.SourceHost, in.ExpectedSourceHost) &&
			live.SourcePort == in.ExpectedSourcePort && live.SourceUser == in.ExpectedSourceUser
	}) {
		failure(c, errors.New("MySQL 复制通道的来源或账号已变更，请刷新后重试"))
		return
	}

	var version string
	_ = db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)
	major, minor, patch, isMaria := parseMySQLVersion(version)
	useNewSyntax := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 23)))

	switch in.Action {
	case "start", "stop":
		m.mysqlReplMetaMu.Lock()
		defer m.mysqlReplMetaMu.Unlock()
		var records []mysqlReplicaChannelRecord
		records, err = m.loadMySQLReplicaChannelRecords(ctx, row.ID)
		if err != nil {
			break
		}
		wasPaused := hasStoppedReplicaChannel(records)
		idx := mysqlReplicaRecordIndex(records, channel, exactChannel)
		if idx >= 0 {
			channel = records[idx].Channel
		}
		if in.Action == "stop" && (idx < 0 || !wasPaused) {
			// 旧通道可能还未登记。先保留其实际配置，才能在重启后区分暂停意图。
			for _, live := range queryReplicaChannels(ctx, db, row, records) {
				if live.Configured && !slices.ContainsFunc(records, func(rec mysqlReplicaChannelRecord) bool { return rec.Channel == live.Channel }) {
					records = append(records, mysqlReplicaChannelRecord{
						ID: store.ID(), Channel: live.Channel, SourceHost: live.SourceHost,
						SourcePort: live.SourcePort, SourceUser: live.SourceUser, SourceUUID: live.SourceUUID,
						Databases: live.ReplicateDoDBs, AutoPosition: live.AutoPosition,
						Stopped: live.IORunning == "No" && live.SQLRunning == "No",
					})
					if live.Channel == channel {
						idx = len(records) - 1
					}
				}
			}
			if idx < 0 {
				err = errors.New("找不到要暂停的 MySQL 复制通道")
				break
			}
		}
		if in.Action == "start" {
			err = startReplica(ctx, db, channel, useNewSyntax)
		} else {
			err = stopReplica(ctx, db, channel, useNewSyntax)
		}
		if err == nil && idx >= 0 {
			records[idx].Stopped = in.Action == "stop"
			err = m.saveMySQLReplicaChannelRecords(ctx, row.ID, records)
		}
		if err == nil && (wasPaused || in.Action == "stop") {
			paused := hasStoppedReplicaChannel(records)
			err = m.packages.UpdateMySQLReplicaStartup(ctx, row.ID, &paused, mysqlSupportsSkipReplicaStart(version), nil)
		}
	case "readonly", "readwrite":
		wantRO := in.Action == "readonly"
		records, recErr := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
		if recErr != nil {
			err = recErr
			break
		}
		idx := mysqlReplicaRecordIndex(records, channel, exactChannel)
		var targetDBs []string
		if idx >= 0 {
			channel = records[idx].Channel
			targetDBs = records[idx].Databases
		}
		if len(targetDBs) == 0 {
			channels := queryReplicaChannels(ctx, db, row, records)
			for _, ch := range channels {
				if ch.Channel == channel {
					targetDBs = ch.ReplicateDoDBs
					break
				}
			}
		}
		if len(targetDBs) == 0 {
			targetDBs = queryRemoteNonSystemDBs(ctx, db)
		}
		if err = m.setChannelDatabasesReadOnly(ctx, db, row, targetDBs, wantRO); err == nil && idx >= 0 {
			m.mysqlReplMetaMu.Lock()
			if fresh, loadErr := m.loadMySQLReplicaChannelRecords(ctx, row.ID); loadErr == nil {
				if freshIdx := slices.IndexFunc(fresh, func(rec mysqlReplicaChannelRecord) bool {
					return rec.Channel == channel
				}); freshIdx >= 0 {
					fresh[freshIdx].ReadOnly = wantRO
					err = m.saveMySQLReplicaChannelRecords(ctx, row.ID, fresh)
				}
			} else {
				err = loadErr
			}
			m.mysqlReplMetaMu.Unlock()
		}
	case "reset":
		m.mysqlReplMetaMu.Lock()
		records, loadErr := m.loadMySQLReplicaChannelRecords(ctx, row.ID)
		m.mysqlReplMetaMu.Unlock()
		if loadErr != nil {
			err = loadErr
			break
		}
		wasPaused := hasStoppedReplicaChannel(records)
		idx := mysqlReplicaRecordIndex(records, channel, exactChannel)
		if idx >= 0 {
			channel = records[idx].Channel
		}
		_ = stopReplica(ctx, db, channel, useNewSyntax)
		err = resetReplicaAll(ctx, db, channel, useNewSyntax)
		if err != nil && idx >= 0 {
			var myErr *mysql.MySQLError
			if errors.As(err, &myErr) && myErr.Number == 3074 {
				// Channel failed during cloning before CHANGE REPLICATION SOURCE ran; still clean up metadata.
				err = nil
			}
		}
		if err == nil {
			var removed mysqlReplicaChannelRecord
			hasRemoved := false
			if idx >= 0 {
				removed = records[idx]
				hasRemoved = true
				if removed.ReadOnly {
					restoreDBs := removed.Databases
					if len(restoreDBs) == 0 {
						restoreDBs = queryRemoteNonSystemDBs(ctx, db)
					}
					if err = m.setChannelDatabasesReadOnly(ctx, db, row, restoreDBs, false); err != nil {
						break
					}
				}
			}
			m.mysqlReplMetaMu.Lock()
			if fresh, fErr := m.loadMySQLReplicaChannelRecords(ctx, row.ID); fErr == nil {
				records = fresh
				if freshIdx := slices.IndexFunc(records, func(rec mysqlReplicaChannelRecord) bool {
					return rec.Channel == channel
				}); freshIdx >= 0 {
					records = slices.Delete(records, freshIdx, freshIdx+1)
					hasRemoved = true
				}
			} else {
				err = fErr
			}
			if err == nil && hasRemoved {
				err = m.saveMySQLReplicaChannelRecords(ctx, row.ID, records)
			}
			m.mysqlReplMetaMu.Unlock()
			if err == nil {
				err = pkgmgr.RemoveMySQLReplicaCACert(row, channel)
			}
			if err == nil {
				supportsChannelFilter := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 1)))
				if !supportsChannelFilter {
					if !isMaria {
						err = applyGlobalFilter57(ctx, db, combinedChannelDBs(records))
					}
					if err == nil {
						err = m.syncReplicaChannelFiltersToConfig(ctx, row, db, records)
					}
				} else {
					var startup *bool
					if wasPaused {
						paused := hasStoppedReplicaChannel(records)
						startup = &paused
					}
					err = m.packages.UpdateMySQLReplicaStartup(ctx, row.ID, startup, mysqlSupportsSkipReplicaStart(version), &channel)
				}
			}
		}
	}
	if err != nil {
		failure(c, err)
		return
	}

	state, err := m.buildMySQLReplicationStateWithDB(ctx, row, db)
	if err != nil {
		failure(c, err)
		return
	}
	auditTarget := instance
	if channel != "" {
		auditTarget += ":" + channel
	}
	c.Set("panel.auditName", auditTarget+":"+in.Action)
	response.OK(c, state)
}

func (m *Module) initMySQLReplicationTLS(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()
	instance := c.Param("instance")
	var in struct {
		Restart bool `json:"restart"`
	}
	if c.Request.ContentLength > 0 {
		if !response.Bind(c, &in) {
			return
		}
	}
	release, err := m.tasks.Acquire(LockKey("mysql:" + instance))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()

	caPEM, _, restarted, err := m.packages.EnsureMySQLServerTLS(ctx, instance, in.Restart)
	if err != nil {
		failure(c, err)
		return
	}
	row, err := m.mysqlReplicationInstance(ctx, instance)
	if err != nil {
		failure(c, err)
		return
	}
	var readyDB *sql.DB
	if restarted {
		if rRow, db, waitErr := m.openMySQLInstanceAfterRestart(ctx, instance, true); waitErr == nil {
			row = rRow
			readyDB = db
			defer readyDB.Close()
		}
	}
	state, err := m.buildMySQLReplicationStateWithDB(ctx, row, readyDB)
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"caCert": caPEM, "restarted": restarted, "state": state})
}

func buildReplicationSourceSQL(in mysqlReplicationSourceReq, caContainerPath string, useNewSyntax, supportsGetPublicKey bool) (string, []any, error) {
	host := strings.TrimSpace(in.SourceHost)
	if !isValidSourceHost(host) {
		return "", nil, localize.Error("error.mysql_repl_source_host_invalid")
	}
	if in.SourcePort < 1 || in.SourcePort > 65535 {
		return "", nil, localize.Error("error.port_must_be_between_1_65535")
	}
	user := strings.TrimSpace(in.SourceUser)
	if !replUsernamePattern.MatchString(user) {
		return "", nil, localize.Error("error.mysql_repl_username_invalid")
	}
	if in.SourcePassword == "" || strings.ContainsRune(in.SourcePassword, 0) {
		return "", nil, localize.Error("error.mysql_repl_password_required")
	}
	channel, err := validateChannelName(in.Channel)
	if err != nil {
		return "", nil, err
	}
	if in.Mode != "gtid" && in.Mode != "binlog" {
		return "", nil, localize.Error("error.mysql_repl_mode_invalid")
	}
	if in.Mode == "binlog" && !binaryLogName.MatchString(strings.TrimSpace(in.SourceLogFile)) {
		return "", nil, localize.Error("error.mysql_repl_binlog_file_invalid")
	}

	verb := "CHANGE MASTER TO "
	prefix := "MASTER_"
	if useNewSyntax {
		verb = "CHANGE REPLICATION SOURCE TO "
		prefix = "SOURCE_"
	}

	clauses := []string{
		prefix + "HOST = ?",
		fmt.Sprintf("%sPORT = %d", prefix, in.SourcePort),
		prefix + "USER = ?",
		prefix + "PASSWORD = ?",
	}
	args := []any{host, user, in.SourcePassword}

	if in.Mode == "gtid" {
		clauses = append(clauses, prefix+"AUTO_POSITION = 1")
	} else {
		clauses = append(clauses,
			prefix+"LOG_FILE = ?",
			fmt.Sprintf("%sLOG_POS = %d", prefix, in.SourceLogPos),
			prefix+"AUTO_POSITION = 0",
		)
		args = append(args, strings.TrimSpace(in.SourceLogFile))
	}

	switch in.TLSMode {
	case "disabled", "":
		clauses = append(clauses, prefix+"SSL = 0", prefix+"SSL_CA = ''", prefix+"SSL_VERIFY_SERVER_CERT = 0")
		if supportsGetPublicKey {
			if useNewSyntax {
				clauses = append(clauses, "GET_SOURCE_PUBLIC_KEY = 1")
			} else {
				clauses = append(clauses, "GET_MASTER_PUBLIC_KEY = 1")
			}
		}
	case "encrypted":
		clauses = append(clauses, prefix+"SSL = 1", prefix+"SSL_CA = ''", prefix+"SSL_VERIFY_SERVER_CERT = 0")
	case "verify_ca":
		if caContainerPath == "" {
			return "", nil, localize.Error("error.mysql_repl_ca_required")
		}
		clauses = append(clauses, prefix+"SSL = 1", prefix+"SSL_CA = ?", prefix+"SSL_VERIFY_SERVER_CERT = 0")
		args = append(args, caContainerPath)
	case "verify_identity":
		if caContainerPath == "" {
			return "", nil, localize.Error("error.mysql_repl_ca_required")
		}
		clauses = append(clauses, prefix+"SSL = 1", prefix+"SSL_CA = ?", prefix+"SSL_VERIFY_SERVER_CERT = 1")
		args = append(args, caContainerPath)
	default:
		return "", nil, localize.Error("error.mysql_repl_tls_mode_invalid")
	}

	suffix := ""
	if channel != "" {
		suffix = channelSQLClause(channel)
	}
	return verb + strings.Join(clauses, ", ") + suffix, args, nil
}

func isValidSourceHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return true
	}
	return replSourceHostRegex.MatchString(host) && !strings.HasPrefix(host, ".") && !strings.HasSuffix(host, ".")
}

func connectMySQLSource(ctx context.Context, host string, port int, user, password, tlsMode, caPEM string) (*sql.DB, error) {
	host = strings.TrimSpace(host)
	user = strings.TrimSpace(user)
	if !isValidSourceHost(host) {
		return nil, localize.Error("error.mysql_repl_source_host_invalid")
	}
	if port < 1 || port > 65535 {
		return nil, localize.Error("error.port_must_be_between_1_65535")
	}
	if !replUsernamePattern.MatchString(user) {
		return nil, localize.Error("error.mysql_repl_username_invalid")
	}
	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(host, strconv.Itoa(port))
	cfg.User = user
	cfg.Passwd = password
	cfg.Timeout = 5 * time.Second
	cfg.ReadTimeout = 10 * time.Second
	cfg.WriteTimeout = 10 * time.Second
	cfg.AllowNativePasswords = true

	switch tlsMode {
	case "", "disabled":
		// Plaintext test allowed.
	case "encrypted":
		cfg.TLS = &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true,
		}
	case "verify_ca", "verify_identity":
		if strings.TrimSpace(caPEM) == "" {
			return nil, localize.Error("error.mysql_repl_ca_required")
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(caPEM)) {
			return nil, localize.Error("error.the_ca_file_is_invalid")
		}
		if tlsMode == "verify_ca" {
			cfg.TLS = &tls.Config{
				MinVersion:         tls.VersionTLS12,
				InsecureSkipVerify: true,
				VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
					if len(rawCerts) == 0 {
						return errors.New("empty server certificate chain")
					}
					certs := make([]*x509.Certificate, 0, len(rawCerts))
					for _, raw := range rawCerts {
						cert, err := x509.ParseCertificate(raw)
						if err != nil {
							return err
						}
						certs = append(certs, cert)
					}
					intermediates := x509.NewCertPool()
					for _, cert := range certs[1:] {
						intermediates.AddCert(cert)
					}
					_, err := certs[0].Verify(x509.VerifyOptions{
						Roots:         roots,
						Intermediates: intermediates,
					})
					return err
				},
			}
		} else {
			cfg.TLS = &tls.Config{
				MinVersion: tls.VersionTLS12,
				RootCAs:    roots,
				ServerName: host,
			}
		}
	default:
		return nil, localize.Error("error.mysql_repl_tls_mode_invalid")
	}

	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		if cfg.TLS != nil && isTLSHandshakeRetryable(err) {
			legacyCfg := cfg.Clone()
			legacyTLS := cfg.TLS.Clone()
			legacyTLS.MinVersion = tls.VersionTLS10
			legacyTLS.CipherSuites = compatibleTLSCipherSuites()
			legacyCfg.TLS = legacyTLS
			if legacyConn, lErr := mysql.NewConnector(legacyCfg); lErr == nil {
				legacyDB := sql.OpenDB(legacyConn)
				legacyDB.SetMaxOpenConns(1)
				if pErr := legacyDB.PingContext(ctx); pErr == nil {
					return legacyDB, nil
				}
				_ = legacyDB.Close()
			}
		}
		return nil, localize.Wrap("error.mysql_repl_test_connection_failed", 0, err)
	}
	return db, nil
}

func detectMySQLSSLActive(vars map[string]string) string {
	if val := strings.TrimSpace(vars["have_ssl"]); val != "" {
		return val
	}
	if strings.TrimSpace(vars["ssl_cert"]) != "" && strings.TrimSpace(vars["tls_version"]) != "" {
		return "YES"
	}
	return "DISABLED"
}

func isTLSHandshakeRetryable(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "handshake failure") ||
		strings.Contains(msg, "protocol version") ||
		strings.Contains(msg, "no cipher suite")
}

func compatibleTLSCipherSuites() []uint16 {
	var ids []uint16
	for _, suite := range tls.CipherSuites() {
		ids = append(ids, suite.ID)
	}
	for _, suite := range tls.InsecureCipherSuites() {
		ids = append(ids, suite.ID)
	}
	return ids
}

func validateChannelName(channel string) (string, error) {
	trimmed := strings.TrimSpace(channel)
	if trimmed != "" && !replChannelPattern.MatchString(trimmed) {
		return "", localize.Error("error.mysql_repl_channel_invalid")
	}
	return trimmed, nil
}

func channelSQLClause(channel string) string {
	return " FOR CHANNEL '" + channel + "'"
}

func applyChannelFilterSQL(ctx context.Context, db *sql.DB, channel string, dbs []string) error {
	wildList := formatWildDoTableList(dbs)
	_, err := db.ExecContext(ctx, "CHANGE REPLICATION FILTER REPLICATE_DO_DB = (), REPLICATE_WILD_DO_TABLE = ("+wildList+")"+channelSQLClause(channel))
	return err
}

func formatWildDoTableList(dbs []string) string {
	if len(dbs) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(dbs))
	for _, dbName := range dbs {
		escaped := escapeMySQLWildPattern(dbName) + ".%"
		quoted = append(quoted, "'"+strings.ReplaceAll(escaped, "'", "''")+"'")
	}
	return strings.Join(quoted, ", ")
}

func escapeMySQLWildPattern(dbName string) string {
	r := strings.NewReplacer(`\`, `\\`, `_`, `\_`, `%`, `\%`)
	return r.Replace(dbName)
}

func parseWildDoTableDB(raw string) string {
	item := strings.TrimSpace(raw)
	if item == "" {
		return ""
	}
	if strings.HasSuffix(item, ".%") {
		item = strings.TrimSuffix(item, ".%")
	}
	r := strings.NewReplacer(`\_`, `_`, `\%`, `%`, `\\`, `\`)
	return r.Replace(item)
}

func combinedChannelDBs(records []mysqlReplicaChannelRecord, extra ...string) []string {
	for _, rec := range records {
		if len(rec.Databases) == 0 {
			// A full-instance channel exists; do not apply a restrictive global REPLICATE_DO_DB filter.
			return nil
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, rec := range records {
		for _, dbName := range rec.Databases {
			if dbName != "" && !seen[dbName] {
				seen[dbName] = true
				out = append(out, dbName)
			}
		}
	}
	for _, dbName := range extra {
		if dbName != "" && !seen[dbName] {
			seen[dbName] = true
			out = append(out, dbName)
		}
	}
	return out
}

// applyGlobalFilter57 applies a global REPLICATE_DO_DB filter on MySQL 5.7 (which lacks FOR CHANNEL
// on CHANGE REPLICATION FILTER), temporarily pausing SQL threads of running channels and only
// resuming those that were running beforehand.
func applyGlobalFilter57(ctx context.Context, db *sql.DB, dbs []string) error {
	runningSQL := map[string]bool{}
	if rows, qErr := db.QueryContext(ctx, "SHOW SLAVE STATUS"); qErr == nil {
		if cols, colErr := rows.Columns(); colErr == nil {
			for rows.Next() {
				if rowMap, scanErr := scanRowMap(rows, cols); scanErr == nil {
					chName := firstMapValue(rowMap, "Channel_Name")
					if strings.EqualFold(firstMapValue(rowMap, "Slave_SQL_Running"), "Yes") {
						runningSQL[chName] = true
					}
				}
			}
		}
		_ = rows.Close()
	}
	stopped := make([]string, 0, len(runningSQL))
	for chName := range runningSQL {
		if sErr := execWithSyntaxFallback(ctx, db, replicaControlSQL("STOP", chName, " SQL_THREAD", false)); sErr == nil {
			stopped = append(stopped, chName)
		}
	}
	_, err := db.ExecContext(ctx, "CHANGE REPLICATION FILTER REPLICATE_DO_DB = (), REPLICATE_WILD_DO_TABLE = ("+formatWildDoTableList(dbs)+")")
	for _, chName := range stopped {
		_ = execWithSyntaxFallback(ctx, db, replicaControlSQL("START", chName, " SQL_THREAD", false))
	}
	return err
}

func mysqlSupportsSkipReplicaStart(version string) bool {
	major, minor, patch, isMaria := parseMySQLVersion(version)
	return !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 26)))
}

func hasStoppedReplicaChannel(records []mysqlReplicaChannelRecord) bool {
	for _, rec := range records {
		if rec.Stopped {
			return true
		}
	}
	return false
}

// resumeActiveMySQLReplicas runs after a MySQL container starts or restarts.
// When any replica channel is explicitly stopped, my.cnf has skip-replica-start / skip-slave-start
// so stopped channels never auto-start; this helper then starts only the non-stopped channels.
func (m *Module) resumeActiveMySQLReplicas(parentCtx context.Context, instanceID string) {
	_ = m.restoreActiveMySQLReplicas(parentCtx, instanceID)
}

func (m *Module) restoreActiveMySQLReplicas(parentCtx context.Context, instanceID string) error {
	ctx, cancel := context.WithTimeout(parentCtx, 45*time.Second)
	defer cancel()
	release, err := m.tasks.Acquire(LockKey("mysql:" + instanceID))
	if err != nil {
		return err
	}
	defer release()
	records, err := m.loadMySQLReplicaChannelRecords(ctx, instanceID)
	if err != nil || !hasStoppedReplicaChannel(records) {
		return err
	}
	row, db, err := m.openMySQLInstanceAfterRestart(ctx, instanceID, true)
	if err != nil {
		return err
	}
	defer db.Close()
	var version string
	_ = db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)
	major, minor, patch, isMaria := parseMySQLVersion(version)
	useNewSyntax := !isMaria && (major > 8 || (major == 8 && (minor > 0 || patch >= 23)))
	var restoreErr error
	for _, live := range queryReplicaChannels(ctx, db, row, records) {
		idx := slices.IndexFunc(records, func(rec mysqlReplicaChannelRecord) bool { return rec.Channel == live.Channel })
		if idx < 0 || live.IORunning == "" || records[idx].SyncPhase == "cloning" {
			continue
		}
		if records[idx].Stopped {
			if live.IORunning != "No" || live.SQLRunning != "No" {
				restoreErr = errors.Join(restoreErr, stopReplica(ctx, db, live.Channel, useNewSyntax))
			}
		} else if live.IORunning == "No" || live.SQLRunning == "No" {
			restoreErr = errors.Join(restoreErr, startReplica(ctx, db, live.Channel, useNewSyntax))
		}
	}
	return restoreErr
}

func startReplica(ctx context.Context, db *sql.DB, channel string, useNewSyntax bool) error {
	return execWithSyntaxFallback(ctx, db, replicaControlSQL("START", channel, "", useNewSyntax))
}

func stopReplica(ctx context.Context, db *sql.DB, channel string, useNewSyntax bool) error {
	return execWithSyntaxFallback(ctx, db, replicaControlSQL("STOP", channel, "", useNewSyntax))
}

func resetReplicaAll(ctx context.Context, db *sql.DB, channel string, useNewSyntax bool) error {
	return execWithSyntaxFallback(ctx, db, replicaControlSQL("RESET", channel, " ALL", useNewSyntax))
}

func replicaControlSQL(action, channel, modifier string, useNewSyntax bool) []string {
	legacy := action + " SLAVE"
	modern := action + " REPLICA"
	suffix := modifier + channelSQLClause(channel)
	// MariaDB 10.7 以前在命令后直接指定连接名。默认通道也必须显式指定。
	queries := []string{legacy + suffix, modern + suffix, legacy + " '" + channel + "'" + modifier}
	if useNewSyntax {
		queries[0], queries[1] = queries[1], queries[0]
	}
	return queries
}

func execWithSyntaxFallback(ctx context.Context, db *sql.DB, queries []string) error {
	var lastErr error
	for _, query := range queries {
		if _, err := db.ExecContext(ctx, query); err == nil {
			return nil
		} else {
			lastErr = err
			var myErr *mysql.MySQLError
			if errors.As(err, &myErr) && myErr.Number == 1064 {
				continue
			}
			return err
		}
	}
	return lastErr
}

func queryConnectedReplicas(ctx context.Context, db *sql.DB) []MySQLConnectedReplica {
	out := []MySQLConnectedReplica{}
	for _, query := range []string{"SHOW REPLICAS", "SHOW SLAVE HOSTS"} {
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			continue
		}
		cols, colErr := rows.Columns()
		if colErr != nil {
			_ = rows.Close()
			continue
		}
		for rows.Next() {
			rowMap, scanErr := scanRowMap(rows, cols)
			if scanErr != nil {
				continue
			}
			sid, _ := strconv.ParseInt(firstMapValue(rowMap, "Server_id"), 10, 64)
			port, _ := strconv.Atoi(firstMapValue(rowMap, "Port"))
			out = append(out, MySQLConnectedReplica{
				ServerID: sid,
				Host:     strings.TrimSpace(firstMapValue(rowMap, "Host")),
				Port:     port,
				UUID:     firstMapValue(rowMap, "Replica_UUID", "Slave_UUID"),
			})
		}
		_ = rows.Close()
		break
	}
	return enrichConnectedReplicaHosts(ctx, db, out)
}

func enrichConnectedReplicaHosts(ctx context.Context, db *sql.DB, replicas []MySQLConnectedReplica) []MySQLConnectedReplica {
	needsHost := len(replicas) == 0
	for _, r := range replicas {
		if !isUsableReplicaHost(r.Host) {
			needsHost = true
			break
		}
	}
	if !needsHost {
		return replicas
	}
	rows, err := db.QueryContext(ctx, "SELECT HOST FROM information_schema.PROCESSLIST WHERE COMMAND LIKE 'Binlog Dump%' ORDER BY ID")
	if err != nil {
		return replicas
	}
	defer rows.Close()
	var dumpHosts []string
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) == nil {
			if host := extractProcesslistHost(raw); host != "" {
				dumpHosts = append(dumpHosts, host)
			}
		}
	}
	if len(dumpHosts) == 0 {
		return replicas
	}
	if len(replicas) == 0 {
		out := make([]MySQLConnectedReplica, 0, len(dumpHosts))
		for _, host := range dumpHosts {
			out = append(out, MySQLConnectedReplica{Host: host})
		}
		return out
	}
	used := make([]bool, len(dumpHosts))
	for _, r := range replicas {
		if !isUsableReplicaHost(r.Host) {
			continue
		}
		for i, dh := range dumpHosts {
			if !used[i] && strings.EqualFold(dh, r.Host) {
				used[i] = true
				break
			}
		}
	}
	for idx := range replicas {
		if isUsableReplicaHost(replicas[idx].Host) {
			continue
		}
		for i, dh := range dumpHosts {
			if !used[i] {
				replicas[idx].Host = dh
				used[i] = true
				break
			}
		}
	}
	return replicas
}

func isUsableReplicaHost(host string) bool {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return false
	}
	if net.ParseIP(trimmed) != nil || strings.EqualFold(trimmed, "localhost") {
		return true
	}
	return strings.Contains(trimmed, ".")
}

func extractProcesslistHost(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		return strings.TrimSpace(host)
	}
	return trimmed
}

func queryReplicationUsers(ctx context.Context, db *sql.DB) []MySQLReplicationUser {
	out := []MySQLReplicationUser{}
	rows, err := db.QueryContext(ctx, "SELECT User, Host, COALESCE(ssl_type, '') FROM mysql.user WHERE Repl_slave_priv = 'Y' AND User <> 'root' AND User NOT LIKE 'mysql.%' ORDER BY User, Host")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var u, h, s string
		if rows.Scan(&u, &h, &s) == nil {
			out = append(out, MySQLReplicationUser{Username: u, Host: h, SSLType: s})
		}
	}
	return out
}

func queryReplicaChannels(ctx context.Context, db *sql.DB, row pkgmgr.DatabaseInstance, records []mysqlReplicaChannelRecord) []MySQLReplicaStatus {
	liveByChannel := map[string]MySQLReplicaStatus{}
	var liveOrder []string
	queries := []string{"SHOW REPLICA STATUS", "SHOW SLAVE STATUS"}
	if strings.Contains(strings.ToLower(row.Version), "mariadb") {
		queries = append([]string{"SHOW ALL SLAVES STATUS"}, queries...)
	}
	for _, query := range queries {
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			continue
		}
		cols, colErr := rows.Columns()
		if colErr != nil {
			_ = rows.Close()
			continue
		}
		for rows.Next() {
			rowMap, scanErr := scanRowMap(rows, cols)
			if scanErr != nil {
				continue
			}
			ch := firstMapValue(rowMap, "Channel_Name", "Connection_name")
			_, hasCA := pkgmgr.MySQLReplicaCAContainerPath(row, ch)
			parsed := parseReplicaRowMap(rowMap, hasCA)
			if parsed.Configured {
				liveByChannel[ch] = parsed
				liveOrder = append(liveOrder, ch)
			}
		}
		_ = rows.Close()
		break
	}

	out := make([]MySQLReplicaStatus, 0, len(records)+len(liveOrder))
	seen := make(map[string]bool, len(records)+len(liveOrder))
	for _, rec := range records {
		if st, ok := liveByChannel[rec.Channel]; ok {
			st.ID = rec.ID
			st.Name = rec.Name
			st.ReadOnly = rec.ReadOnly
			st.CreatedAt = rec.CreatedAt
			st.SyncPhase = rec.SyncPhase
			st.SyncError = rec.SyncError
			if st.SourceUUID == "" {
				st.SourceUUID = rec.SourceUUID
			}
			if len(rec.Databases) > 0 {
				st.ReplicateDoDBs = rec.Databases
			}
			out = append(out, st)
			seen[rec.Channel] = true
			continue
		}
		_, hasCA := pkgmgr.MySQLReplicaCAContainerPath(row, rec.Channel)
		out = append(out, MySQLReplicaStatus{
			ID:             rec.ID,
			Name:           rec.Name,
			Channel:        rec.Channel,
			Configured:     true,
			Running:        false,
			SourceHost:     rec.SourceHost,
			SourcePort:     rec.SourcePort,
			SourceUser:     rec.SourceUser,
			SourceUUID:     rec.SourceUUID,
			AutoPosition:   rec.AutoPosition,
			CAConfigured:   hasCA,
			ReplicateDoDBs: rec.Databases,
			ReadOnly:       rec.ReadOnly,
			SyncPhase:      rec.SyncPhase,
			SyncError:      rec.SyncError,
			CreatedAt:      rec.CreatedAt,
		})
		seen[rec.Channel] = true
	}
	for _, ch := range liveOrder {
		if seen[ch] {
			continue
		}
		st := liveByChannel[ch]
		st.ID = ch
		if st.ID == "" {
			st.ID = "default"
		}
		out = append(out, st)
	}
	return out
}

func parseReplicaRowMap(rowMap map[string]string, caConfigured bool) MySQLReplicaStatus {
	st := MySQLReplicaStatus{
		Channel:      firstMapValue(rowMap, "Channel_Name", "Connection_name"),
		CAConfigured: caConfigured,
	}
	st.SourceHost = firstMapValue(rowMap, "Source_Host", "Master_Host")
	if st.SourceHost == "" {
		return st
	}
	st.Configured = true
	st.SourcePort, _ = strconv.Atoi(firstMapValue(rowMap, "Source_Port", "Master_Port"))
	st.SourceUser = firstMapValue(rowMap, "Source_User", "Master_User")
	st.SourceUUID = firstMapValue(rowMap, "Source_UUID", "Master_UUID")
	st.IORunning = firstMapValue(rowMap, "Replica_IO_Running", "Slave_IO_Running")
	st.SQLRunning = firstMapValue(rowMap, "Replica_SQL_Running", "Slave_SQL_Running")
	st.Running = strings.EqualFold(st.IORunning, "Yes") && strings.EqualFold(st.SQLRunning, "Yes")
	if rawLag := firstMapValue(rowMap, "Seconds_Behind_Source", "Seconds_Behind_Master"); rawLag != "" {
		if lag, err := strconv.ParseInt(rawLag, 10, 64); err == nil {
			st.SecondsBehindSource = &lag
		}
	}
	st.SourceLogFile = firstMapValue(rowMap, "Source_Log_File", "Master_Log_File")
	st.ReadSourceLogPos = firstMapValue(rowMap, "Read_Source_Log_Pos", "Read_Master_Log_Pos")
	st.RelaySourceLogFile = firstMapValue(rowMap, "Relay_Source_Log_File", "Relay_Master_Log_File")
	st.ExecSourceLogPos = firstMapValue(rowMap, "Exec_Source_Log_Pos", "Exec_Master_Log_Pos")
	st.RetrievedGTIDSet = firstMapValue(rowMap, "Retrieved_Gtid_Set")
	st.ExecutedGTIDSet = firstMapValue(rowMap, "Executed_Gtid_Set")
	st.AutoPosition = firstMapValue(rowMap, "Auto_Position") == "1"
	st.SSLAllowed = firstMapValue(rowMap, "Source_SSL_Allowed", "Master_SSL_Allowed")
	seenDoDB := map[string]bool{}
	if wildDBs := firstMapValue(rowMap, "Replicate_Wild_Do_Table"); wildDBs != "" {
		for item := range strings.SplitSeq(wildDBs, ",") {
			if name := parseWildDoTableDB(item); name != "" && !seenDoDB[name] {
				seenDoDB[name] = true
				st.ReplicateDoDBs = append(st.ReplicateDoDBs, name)
			}
		}
	}
	if doDBs := firstMapValue(rowMap, "Replicate_Do_DB"); doDBs != "" {
		for item := range strings.SplitSeq(doDBs, ",") {
			if name := strings.TrimSpace(item); name != "" && !seenDoDB[name] {
				seenDoDB[name] = true
				st.ReplicateDoDBs = append(st.ReplicateDoDBs, name)
			}
		}
	}
	st.LastIOError = firstMapValue(rowMap, "Last_IO_Error")
	st.LastSQLError = firstMapValue(rowMap, "Last_SQL_Error")
	st.LastErrno = firstMapValue(rowMap, "Last_Errno")
	return st
}

func mysqlFirstRowMap(ctx context.Context, db *sql.DB, query string) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if !rows.Next() {
		return nil, rows.Err()
	}
	return scanRowMap(rows, cols)
}

func scanRowMap(rows *sql.Rows, cols []string) (map[string]string, error) {
	raws := make([]sql.NullString, len(cols))
	ptrs := make([]any, len(cols))
	for i := range raws {
		ptrs[i] = &raws[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(cols))
	for i, col := range cols {
		if raws[i].Valid {
			out[strings.ToLower(col)] = raws[i].String
		} else {
			out[strings.ToLower(col)] = ""
		}
	}
	return out, nil
}

func firstMapValue(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[strings.ToLower(k)]; ok && v != "" {
			return v
		}
	}
	return ""
}

func parseMySQLVersion(version string) (major, minor, patch int, isMaria bool) {
	lower := strings.ToLower(version)
	isMaria = strings.Contains(lower, "mariadb")
	clean := version
	if before, _, found := strings.Cut(clean, "-"); found {
		clean = before
	}
	parts := strings.Split(clean, ".")
	if len(parts) > 0 {
		major, _ = strconv.Atoi(parts[0])
	}
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	if len(parts) > 2 {
		patch, _ = strconv.Atoi(parts[2])
	}
	return
}

func parseMySQLReplicationDefaultsFromConfig(content string, state *MySQLReplicationState) {
	server := false
	hasSkipLogBin := false
	hasLogBin := false
	for line := range strings.SplitSeq(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			server = trimmed == "[mysqld]" || trimmed == "[server]"
			continue
		}
		if !server || trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		pos := strings.IndexAny(trimmed, "= \t")
		key, val := trimmed, ""
		if pos >= 0 {
			key = trimmed[:pos]
			val = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(trimmed[pos:]), "="))
		}
		key = strings.ReplaceAll(strings.ToLower(key), "-", "_")
		switch key {
		case "server_id":
			if id, err := strconv.ParseUint(val, 10, 32); err == nil {
				state.ServerID = uint32(id)
			}
		case "log_bin":
			if val != "0" && !strings.EqualFold(val, "off") {
				hasLogBin = true
			} else {
				hasSkipLogBin = true
			}
		case "skip_log_bin", "disable_log_bin":
			hasSkipLogBin = true
		case "gtid_mode":
			state.GTIDMode = strings.ToUpper(val)
		case "enforce_gtid_consistency":
			state.EnforceGTIDConsistency = strings.ToUpper(val)
		case "read_only":
			state.ReadOnly = val == "1" || strings.EqualFold(val, "on") || strings.EqualFold(val, "true")
		case "super_read_only":
			state.SuperReadOnly = val == "1" || strings.EqualFold(val, "on") || strings.EqualFold(val, "true")
		case "replicate_wild_do_table":
			if val != "" {
				if ch, rest, ok := strings.Cut(val, ":"); ok {
					state.ReplicateDoDBs = append(state.ReplicateDoDBs, ch+":"+parseWildDoTableDB(rest))
				} else {
					state.ReplicateDoDBs = append(state.ReplicateDoDBs, parseWildDoTableDB(val))
				}
			}
		case "replicate_do_db":
			if val != "" {
				state.ReplicateDoDBs = append(state.ReplicateDoDBs, val)
			}
		}
	}
	if hasLogBin && !hasSkipLogBin {
		state.LogBin = true
	}
}
