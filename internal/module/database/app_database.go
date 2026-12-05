package database

import (
	"context"
	"database/sql"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/store"

	"github.com/go-sql-driver/mysql"
)

func ValidateMySQLAppCredentials(name, user, password string) error {
	if !identifier.MatchString(name) || protectedDB(name) {
		return localize.Error("error.database_names_must_be_1_to_64")
	}
	if !username.MatchString(user) || protectedUser(user) {
		return localize.Error("error.please_enter_a_special_database_account_number")
	}
	if password == "" || len(password) > 1024 || strings.IndexFunc(password, unicode.IsControl) >= 0 {
		return localize.Error("error.enter_a_valid_database_password_up_to")
	}
	return nil
}

func (m *Module) CreateMySQLAppDatabase(ctx context.Context, instanceID, name, user, password string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	instance, err := m.packages.DatabaseInstance(ctx, "mysql", instanceID)
	if err != nil || !instance.Running || !instance.NetworkReady {
		return localize.Error("error.mysql_instance_is_not_running_or_connected")
	}
	servers, _, err := m.mysqlServers(ctx)
	if err != nil {
		return err
	}
	var selected store.DBServer
	for _, server := range servers {
		if server.IsLocal && server.Type == "mysql" &&
			(server.InstanceID == instanceID || (instanceID == "default" && server.InstanceID == "" && server.SocketPath == m.packages.MySQLSocket())) {
			selected = server
			break
		}
	}
	if selected.ID == "" {
		return localize.Error("error.mysql_connection_not_found_in_panel")
	}
	release, err := m.tasks.Acquire(LockKey(selected.ID))
	if err != nil {
		return err
	}
	defer release()
	db, err := m.connect(ctx, selected, true)
	if err != nil {
		return err
	}
	defer db.Close()
	return m.createMySQLDatabase(ctx, db, selected, mysqlDatabaseInput{
		Name: name, Username: user, Password: password, Charset: "utf8mb4", hosts: []string{"localhost"},
	})
}

// CheckMySQLAppConnection 从宿主机经面板网桥用应用账号检查目标库。
func CheckMySQLAppConnection(ctx context.Context, instance pkgmgr.DatabaseInstance, name, user, password string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cfg := mysql.NewConfig()
	cfg.Net, cfg.Addr = "tcp", net.JoinHostPort(instance.ContainerIP, strconv.Itoa(instance.ContainerPort))
	cfg.User, cfg.Passwd, cfg.DBName = user, password, name
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return localize.Error("error.database_connection_configuration_invalid")
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return localize.Error("error.could_not_access_the_target_library_with")
	}
	return nil
}

func CheckPostgresAppDatabase(ctx context.Context, row pkgmgr.DatabaseInstance, name, user, password string, extensions []string) error {
	if !pgIdent.MatchString(name) || name == "postgres" || name == "template0" || name == "template1" || !pgIdent.MatchString(user) || user == "postgres" {
		return localize.Error("error.select_a_special_postgresql_database_and_non")
	}
	docker, err := executor.LookPath("docker")
	if err != nil {
		return err
	}
	// 使用容器网桥地址验证应用账号，避免 Unix socket 免密连接产生误判。
	const connect = `IFS= read -r PGPASSWORD; export PGPASSWORD; exec psql -w -X -At -v ON_ERROR_STOP=1 -h "$1" -p "$2" -d "$3" -U "$4" -c 'SELECT extname FROM pg_extension'`
	result, err := executor.Pipe(ctx, 8*time.Second, nil, strings.NewReader(password+"\n"), nil,
		docker, "exec", "-i", row.ContainerID, "sh", "-c", connect, "sh", row.ContainerHost, strconv.Itoa(row.ContainerPort), name, user)
	if err != nil {
		return localize.Error("error.could_not_use_a_unique_postgresql_account")
	}
	installed := "\n" + strings.TrimSpace(result.Stdout) + "\n"
	for _, extension := range extensions {
		if !strings.Contains(installed, "\n"+extension+"\n") {
			return localize.Error("error.postgres_extension_required", extension)
		}
	}
	return nil
}

func CheckRedisAppConnection(ctx context.Context, row pkgmgr.DatabaseInstance, password, index string) error {
	var keys int64
	if err := withRedisConnection(ctx, noSQLConnection{Host: row.ContainerIP, Port: row.ContainerPort}, password, index, func(conn *redisConnection) error {
		value, err := conn.cmd("DBSIZE")
		keys, _ = value.(int64)
		return err
	}); err != nil {
		return localize.Error("error.could_not_connect_the_selected_redis_instance")
	}
	if keys > 0 {
		return localize.Error("error.redis_database_not_empty", index)
	}
	return nil
}
