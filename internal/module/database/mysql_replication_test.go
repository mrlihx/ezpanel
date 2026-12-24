package database

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestReplicaControlsScopeDefaultChannelInEveryDialect(t *testing.T) {
	for _, test := range []struct {
		action, modifier, legacy string
	}{
		{"START", "", "START SLAVE ''"},
		{"STOP", "", "STOP SLAVE ''"},
		{"RESET", " ALL", "RESET SLAVE '' ALL"},
		{"STOP", " SQL_THREAD", "STOP SLAVE '' SQL_THREAD"},
	} {
		want := []string{
			test.action + " REPLICA" + test.modifier + " FOR CHANNEL ''",
			test.action + " SLAVE" + test.modifier + " FOR CHANNEL ''",
			test.legacy,
		}
		if got := replicaControlSQL(test.action, "", test.modifier, true); !slices.Equal(got, want) {
			t.Fatalf("MySQL default channel: got %v, want %v", got, want)
		}
		want[0], want[1] = want[1], want[0]
		if got := replicaControlSQL(test.action, "", test.modifier, false); !slices.Equal(got, want) {
			t.Fatalf("legacy default channel: got %v, want %v", got, want)
		}
	}
}

func TestBuildReplicationSourceSQL(t *testing.T) {
	query84, args84, err := buildReplicationSourceSQL(mysqlReplicationSourceReq{
		SourceHost:     "192.168.10.10",
		SourcePort:     3306,
		SourceUser:     "repl_user",
		SourcePassword: "secret'pass",
		Mode:           "gtid",
		TLSMode:        "disabled",
	}, "", true, true)
	if err != nil {
		t.Fatalf("8.4 gtid disabled: %v", err)
	}
	if !strings.HasPrefix(query84, "CHANGE REPLICATION SOURCE TO ") ||
		!strings.Contains(query84, "SOURCE_AUTO_POSITION = 1") ||
		!strings.Contains(query84, "SOURCE_SSL = 0") ||
		!strings.Contains(query84, "GET_SOURCE_PUBLIC_KEY = 1") {
		t.Fatalf("unexpected 8.4 query: %s", query84)
	}
	if len(args84) != 3 || args84[0] != "192.168.10.10" || args84[1] != "repl_user" || args84[2] != "secret'pass" {
		t.Fatalf("unexpected args84: %#v", args84)
	}

	queryBinlog, argsBinlog, err := buildReplicationSourceSQL(mysqlReplicationSourceReq{
		SourceHost:     "db-primary.local",
		SourcePort:     3307,
		SourceUser:     "repl",
		SourcePassword: "pw",
		Mode:           "binlog",
		SourceLogFile:  "mysql-bin.000012",
		SourceLogPos:   45678,
		TLSMode:        "verify_ca",
	}, "/var/lib/mysql/ezpanel-repl-ca.pem", true, true)
	if err != nil {
		t.Fatalf("8.0 verify_ca binlog: %v", err)
	}
	for _, want := range []string{
		"SOURCE_LOG_FILE = ?",
		"SOURCE_LOG_POS = 45678",
		"SOURCE_AUTO_POSITION = 0",
		"SOURCE_SSL = 1",
		"SOURCE_SSL_CA = ?",
		"SOURCE_SSL_VERIFY_SERVER_CERT = 0",
	} {
		if !strings.Contains(queryBinlog, want) {
			t.Fatalf("expected %q in query: %s", want, queryBinlog)
		}
	}
	if len(argsBinlog) != 5 || argsBinlog[3] != "mysql-bin.000012" || argsBinlog[4] != "/var/lib/mysql/ezpanel-repl-ca.pem" {
		t.Fatalf("unexpected argsBinlog: %#v", argsBinlog)
	}

	query57, _, err := buildReplicationSourceSQL(mysqlReplicationSourceReq{
		SourceHost:     "10.0.0.2",
		SourcePort:     3306,
		SourceUser:     "repl",
		SourcePassword: "pw",
		Mode:           "gtid",
		TLSMode:        "verify_identity",
	}, "/var/lib/mysql/ezpanel-repl-ca.pem", false, false)
	if err != nil {
		t.Fatalf("5.7 verify_identity: %v", err)
	}
	if !strings.HasPrefix(query57, "CHANGE MASTER TO ") ||
		!strings.Contains(query57, "MASTER_AUTO_POSITION = 1") ||
		!strings.Contains(query57, "MASTER_SSL_VERIFY_SERVER_CERT = 1") ||
		strings.Contains(query57, "GET_MASTER_PUBLIC_KEY") {
		t.Fatalf("unexpected 5.7 query: %s", query57)
	}

	invalidCases := []struct {
		name string
		req  mysqlReplicationSourceReq
		ca   string
	}{
		{"bad host", mysqlReplicationSourceReq{SourceHost: "bad host; DROP", SourcePort: 3306, SourceUser: "repl", SourcePassword: "pw", Mode: "gtid"}, ""},
		{"bad port", mysqlReplicationSourceReq{SourceHost: "10.0.0.2", SourcePort: 0, SourceUser: "repl", SourcePassword: "pw", Mode: "gtid"}, ""},
		{"bad user", mysqlReplicationSourceReq{SourceHost: "10.0.0.2", SourcePort: 3306, SourceUser: "bad user", SourcePassword: "pw", Mode: "gtid"}, ""},
		{"missing ca", mysqlReplicationSourceReq{SourceHost: "10.0.0.2", SourcePort: 3306, SourceUser: "repl", SourcePassword: "pw", Mode: "gtid", TLSMode: "verify_ca"}, ""},
		{"bad binlog", mysqlReplicationSourceReq{SourceHost: "10.0.0.2", SourcePort: 3306, SourceUser: "repl", SourcePassword: "pw", Mode: "binlog", SourceLogFile: "bad;file"}, ""},
	}
	for _, tc := range invalidCases {
		if _, _, err := buildReplicationSourceSQL(tc.req, tc.ca, true, true); err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
	}
}

func TestParseReplicaRowMapAndVersions(t *testing.T) {
	row84 := parseReplicaRowMap(map[string]string{
		"source_host":           "192.168.10.20",
		"source_port":           "3306",
		"source_user":           "repl",
		"replica_io_running":    "Yes",
		"replica_sql_running":   "Yes",
		"seconds_behind_source": "0",
		"auto_position":         "1",
		"source_ssl_allowed":    "Yes",
	}, true)
	if !row84.Configured || !row84.Running || !row84.AutoPosition || row84.SourcePort != 3306 ||
		row84.SecondsBehindSource == nil || *row84.SecondsBehindSource != 0 || !row84.CAConfigured || row84.SSLAllowed != "Yes" {
		t.Fatalf("unexpected row84: %+v", row84)
	}

	row57 := parseReplicaRowMap(map[string]string{
		"master_host":           "10.1.1.1",
		"master_port":           "3307",
		"master_user":           "repl",
		"slave_io_running":      "Connecting",
		"slave_sql_running":     "Yes",
		"seconds_behind_master": "",
		"last_io_error":         "Authentication error",
	}, false)
	if !row57.Configured || row57.Running || row57.SecondsBehindSource != nil || row57.LastIOError != "Authentication error" {
		t.Fatalf("unexpected row57: %+v", row57)
	}

	maj, min, pat, maria := parseMySQLVersion("8.4.9")
	if maj != 8 || min != 4 || pat != 9 || maria {
		t.Fatalf("unexpected version parse: %d.%d.%d maria=%v", maj, min, pat, maria)
	}
	_, _, _, maria2 := parseMySQLVersion("10.11.6-MariaDB")
	if !maria2 {
		t.Fatal("expected MariaDB flag")
	}

	var st MySQLReplicationState
	parseMySQLReplicationDefaultsFromConfig("[mysqld]\nserver-id = 12\nlog-bin = mysql-bin\ngtid_mode = ON\nread-only = 1\nreplicate-do-db = app_db\n", &st)
	if st.ServerID != 12 || !st.LogBin || st.GTIDMode != "ON" || !st.ReadOnly || len(st.ReplicateDoDBs) != 1 || st.ReplicateDoDBs[0] != "app_db" {
		t.Fatalf("unexpected parsed defaults: %+v", st)
	}
}

func TestMySQLPairingTokenRoundTripAndValidation(t *testing.T) {
	token, err := encodeMySQLPairingToken(mysqlPairingPayload{
		Host:      "192.168.10.97",
		Port:      3306,
		User:      "ezrepl_abc123",
		Password:  "EzP!secret123",
		CACert:    "-----BEGIN CERTIFICATE-----\nMII...\n-----END CERTIFICATE-----\n",
		ServerID:  1,
		Databases: []string{"shop", "blog", "shop"},
	})
	if err != nil {
		t.Fatalf("encodeMySQLPairingToken: %v", err)
	}
	if !strings.HasPrefix(token, mysqlPairingPrefix) {
		t.Fatalf("unexpected token prefix: %s", token)
	}
	decoded, err := decodeMySQLPairingToken(token)
	if err != nil {
		t.Fatalf("decodeMySQLPairingToken: %v", err)
	}
	if decoded.Host != "192.168.10.97" || decoded.Port != 3306 || decoded.User != "ezrepl_abc123" ||
		decoded.ServerID != 1 || len(decoded.Databases) != 2 || decoded.Databases[0] != "shop" || decoded.Databases[1] != "blog" {
		t.Fatalf("unexpected decoded payload: %+v", decoded)
	}

	if _, err := decodeMySQLPairingToken("BAD:" + token); err == nil {
		t.Fatal("expected error for wrong token prefix")
	}
	if _, err := validateReplicationDBList([]string{"mysql"}); err == nil {
		t.Fatal("expected error for system schema")
	}
	if _, err := validateReplicationDBList([]string{"bad;db"}); err == nil {
		t.Fatal("expected error for invalid db name")
	}
	if sid := pickDistinctServerID(1); sid == 1 || sid == 0 {
		t.Fatalf("pickDistinctServerID returned invalid id: %d", sid)
	}
	if h := extractHostFromHTTP("192.168.10.97:8513"); h != "192.168.10.97" {
		t.Fatalf("extractHostFromHTTP = %q", h)
	}
	if h := extractHostFromHTTP("127.0.0.1:8513"); h != "" {
		t.Fatalf("expected loopback host stripped, got %q", h)
	}

	conflicts := findConflictingDatabases([]MySQLDatabaseSummary{
		{Name: "shop", Tables: 12},
		{Name: "empty_db", Tables: 0},
	}, []string{"shop", "empty_db", "new_db"})
	if len(conflicts) != 1 || conflicts[0] != "shop" {
		t.Fatalf("unexpected conflicts: %v", conflicts)
	}
	if warn := checkMajorVersionCompatibility("8.0.39", "8.4.9"); warn == "" {
		t.Fatal("expected version compatibility warning for 8.0 vs 8.4")
	}
	if warn := checkMajorVersionCompatibility("8.0.36", "8.0.39"); warn != "" {
		t.Fatalf("did not expect warning for same major/minor: %s", warn)
	}

	if got := detectMySQLSSLActive(map[string]string{"ssl_cert": "/var/lib/mysql/server-cert.pem", "tls_version": "TLSv1.2,TLSv1.3"}); got != "YES" {
		t.Fatalf("detectMySQLSSLActive 8.4 = %q, want YES", got)
	}
	if got := detectMySQLSSLActive(map[string]string{"have_ssl": "DISABLED"}); got != "DISABLED" {
		t.Fatalf("detectMySQLSSLActive 8.0 = %q, want DISABLED", got)
	}
	if !isTLSHandshakeRetryable(errors.New("remote error: tls: handshake failure")) {
		t.Fatal("expected handshake failure to be retryable")
	}
	if len(compatibleTLSCipherSuites()) == 0 {
		t.Fatal("expected non-empty compatible cipher suites")
	}
}

func TestMySQLReplicationRecordSelectionUsesExactChannel(t *testing.T) {
	records := []mysqlReplicaChannelRecord{{ID: "named", Channel: ""}, {ID: "other", Channel: "named"}}
	if got := mysqlReplicaRecordIndex(records, "named", true); got != 1 {
		t.Fatalf("named channel selected record %d", got)
	}
	if got := mysqlReplicaRecordIndex(records, "", true); got != 0 {
		t.Fatalf("default channel selected record %d", got)
	}
	if got := mysqlReplicaRecordIndex(records[:1], "named", true); got != -1 {
		t.Fatalf("missing channel fell back to record %d", got)
	}
	if got := mysqlReplicaRecordIndex(records[:1], "named", false); got != 0 {
		t.Fatalf("manual lookup lost support for an existing record ID: %d", got)
	}
}

func TestMySQLMultiChannelHelpers(t *testing.T) {
	q, _, err := buildReplicationSourceSQL(mysqlReplicationSourceReq{
		Channel:        "ch_primary1",
		SourceHost:     "10.0.0.10",
		SourcePort:     3306,
		SourceUser:     "ezrepl_1",
		SourcePassword: "secret",
		Mode:           "gtid",
		TLSMode:        "verify_ca",
	}, "/var/lib/mysql/ezpanel-repl-ca-ch_primary1.pem", true, true)
	if err != nil {
		t.Fatalf("channel 8.4 SQL: %v", err)
	}
	if !strings.HasSuffix(q, " FOR CHANNEL 'ch_primary1'") {
		t.Fatalf("expected FOR CHANNEL suffix, got: %s", q)
	}
	if _, _, err := buildReplicationSourceSQL(mysqlReplicationSourceReq{
		Channel:        "bad;channel",
		SourceHost:     "10.0.0.10",
		SourcePort:     3306,
		SourceUser:     "ezrepl_1",
		SourcePassword: "secret",
		Mode:           "gtid",
		TLSMode:        "encrypted",
	}, "", false, false); err == nil {
		t.Fatal("expected invalid channel name error")
	}

	chRow := parseReplicaRowMap(map[string]string{
		"channel_name": "ch_a1",
		"master_host":  "10.1.2.3",
		"master_port":  "3306",
	}, false)
	if chRow.Channel != "ch_a1" || !chRow.Configured {
		t.Fatalf("unexpected channel parse: %+v", chRow)
	}
	mariaRow := parseReplicaRowMap(map[string]string{
		"connection_name": "maria_ch1",
		"master_host":     "10.1.2.4",
		"master_port":     "3306",
	}, false)
	if mariaRow.Channel != "maria_ch1" || !mariaRow.Configured {
		t.Fatalf("unexpected MariaDB connection_name parse: %+v", mariaRow)
	}

	overlaps := findOverlappingChannelDBs([]MySQLReplicaStatus{
		{Channel: "ch_a", ReplicateDoDBs: []string{"shop", "logs"}},
	}, []string{"blog", "shop"})
	if len(overlaps) != 1 || overlaps[0] != "shop" {
		t.Fatalf("unexpected overlaps: %v", overlaps)
	}

	for _, sample := range []string{
		"-- CHANGE MASTER TO MASTER_LOG_FILE='mysql-bin.000004', MASTER_LOG_POS=912;",
		"-- CHANGE REPLICATION SOURCE TO SOURCE_LOG_FILE='binlog.000010', SOURCE_LOG_POS=1024;",
	} {
		m := masterDataLinePattern.FindStringSubmatch(sample)
		if len(m) != 3 || m[1] == "" || m[2] == "" {
			t.Fatalf("failed to parse master-data line: %s", sample)
		}
	}
}

func TestParseMySQLPairingSourceOutput(t *testing.T) {
	data := "version\t5.7.44\nserver_uuid\tprimary-uuid\ngtid_executed\tuuid:1-3,\\nuuid2:1-2\n" +
		"database\tinformation_schema\ndatabase\tshop\ndatabase\tinvalid.name\n"
	version, vars, databases, err := parseMySQLPairingSourceOutput(data)
	if err != nil || version != "5.7.44" || vars["server_uuid"] != "primary-uuid" ||
		vars["gtid_executed"] != "uuid:1-3,\nuuid2:1-2" || len(databases) != 1 || databases[0] != "shop" {
		t.Fatalf("unexpected native client output: %s, %v, %v, %v", version, vars, databases, err)
	}
}
