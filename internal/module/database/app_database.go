package database

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/executor"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/store"

	"github.com/go-sql-driver/mysql"
)

func ValidateMySQLAppCredentials(name, user, password string) error {
	if !identifier.MatchString(name) || protectedDB(name) {
		return errors.New("数据库名称须为 1 至 64 个字母、数字或下划线，且不能使用系统库")
	}
	if !username.MatchString(user) || protectedUser(user) {
		return errors.New("请输入专用数据库账号，用户名须为 1 至 32 个字母、数字或下划线")
	}
	if password == "" || len(password) > 1024 || strings.IndexFunc(password, unicode.IsControl) >= 0 {
		return errors.New("请输入有效的数据库密码（最多 1024 字节，不能包含控制字符）")
	}
	return nil
}

func (m *Module) CreateMySQLAppDatabase(ctx context.Context, instanceID, name, user, password string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	instance, err := m.packages.DatabaseInstance(ctx, "mysql", instanceID)
	if err != nil || !instance.Running || !instance.NetworkReady {
		return errors.New("MySQL 实例未运行或未连接面板容器网络")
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
		return errors.New("未找到面板中的 MySQL 连接")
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
		return errors.New("数据库连接配置无效")
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return errors.New("无法使用专用账号连接目标库，请检查密码与该账号的容器内网授权")
	}
	return nil
}

func CheckPostgresAppDatabase(ctx context.Context, row pkgmgr.DatabaseInstance, name, user, password string, extensions []string) error {
	if !pgIdent.MatchString(name) || name == "postgres" || name == "template0" || name == "template1" || !pgIdent.MatchString(user) || user == "postgres" {
		return errors.New("请选择专用 PostgreSQL 数据库和非 postgres 账号")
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
		return errors.New("无法使用专用 PostgreSQL 账号连接目标库，请检查库名、账号和密码")
	}
	installed := "\n" + strings.TrimSpace(result.Stdout) + "\n"
	for _, extension := range extensions {
		if !strings.Contains(installed, "\n"+extension+"\n") {
			return errors.New("请先在目标 PostgreSQL 库启用扩展 " + extension)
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
		return errors.New("无法连接所选 Redis 实例或逻辑库，请检查实例状态和逻辑库编号")
	}
	if keys > 0 {
		return errors.New("Redis 逻辑库 " + index + " 已有数据，请为新应用选择空闲逻辑库")
	}
	return nil
}
