package database

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm/clause"
)

func (m *Module) withDB(c *gin.Context, write bool, fn func(context.Context, *sql.DB) error) {
	m.withDBOptions(c, write, write, fn)
}

func (m *Module) withDBOptions(c *gin.Context, lock, interpolate bool, fn func(context.Context, *sql.DB) error) {
	s, ok := m.row(c)
	if !ok {
		return
	}
	if lock {
		release, e := m.tasks.Acquire(LockKey(s.ID))
		if e != nil {
			failure(c, e)
			return
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	db, e := m.connect(ctx, s, interpolate)
	if e != nil {
		failure(c, e)
		return
	}
	defer db.Close()
	if e = fn(ctx, db); e != nil {
		failure(c, e)
	}
}

type charset struct {
	Charset    string   `json:"charset"`
	Collations []string `json:"collations"`
}

func charsets(ctx context.Context, db *sql.DB) ([]charset, error) {
	rows, e := db.QueryContext(ctx, "SELECT CHARACTER_SET_NAME,COLLATION_NAME FROM information_schema.COLLATIONS ORDER BY CHARACTER_SET_NAME,COLLATION_NAME")
	if e != nil {
		return nil, localize.Error("error.character_set_query_failed_check_database_permissions")
	}
	defer rows.Close()
	out := []charset{}
	for rows.Next() {
		var ch, co string
		if e := rows.Scan(&ch, &co); e != nil {
			return nil, localize.Error("error.character_set_reading_failed")
		}
		if len(out) == 0 || out[len(out)-1].Charset != ch {
			out = append(out, charset{ch, []string{}})
		}
		out[len(out)-1].Collations = append(out[len(out)-1].Collations, co)
	}
	return out, rows.Err()
}
func (m *Module) charsets(c *gin.Context) {
	m.withDB(c, false, func(ctx context.Context, db *sql.DB) error {
		out, e := charsets(ctx, db)
		if e == nil {
			response.OK(c, gin.H{"list": out})
		}
		return e
	})
}
func (m *Module) databases(c *gin.Context) {
	m.withDB(c, false, func(ctx context.Context, db *sql.DB) error {
		rows, _, err := m.mysqlDatabaseRows(ctx, db, c.Param("sid"), nil)
		if err == nil {
			response.OK(c, rows)
		}
		return err
	})
}

func (m *Module) mysqlDatabaseRows(ctx context.Context, db *sql.DB, sid string, window *catalogWindow) ([]gin.H, int, error) {
	where := ""
	var args []any
	total := 0
	if window != nil {
		where = " WHERE LOWER(SCHEMA_NAME) NOT IN ('mysql', 'information_schema', 'performance_schema', 'sys')"
		if window.keyword != "" {
			where += " AND LOCATE(?, LOWER(SCHEMA_NAME)) > 0"
			args = append(args, window.keyword)
		}
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.SCHEMATA"+where, args...).Scan(&total); err != nil {
			return nil, 0, localize.Error("error.database_list_query_failed_please_check_permissions")
		}
		if window.limit == 0 || window.offset >= total {
			return nil, total, nil
		}
	}
	query := "SELECT SCHEMA_NAME,DEFAULT_CHARACTER_SET_NAME,DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA" + where + " ORDER BY SCHEMA_NAME"
	if window != nil {
		query += " LIMIT ? OFFSET ?"
		args = append(args, window.limit, window.offset)
	}
	rows, e := db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, 0, localize.Error("error.database_list_query_failed_please_check_permissions")
	}
	out := []gin.H{}
	for rows.Next() {
		var name, ch, co string
		if e = rows.Scan(&name, &ch, &co); e != nil {
			rows.Close()
			return nil, 0, localize.Error("error.database_list_reading_failed")
		}
		out = append(out, gin.H{"name": name, "charset": ch, "collation": co, "system": protectedDB(name)})
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, 0, localize.Error("error.database_list_reading_failed")
	}
	if window == nil {
		total = len(out)
	}
	if len(out) == 0 {
		return out, total, nil
	}
	names := make([]any, 0, len(out))
	for _, row := range out {
		names = append(names, row["name"])
	}
	statsQuery := "SELECT TABLE_SCHEMA,COALESCE(SUM(DATA_LENGTH+INDEX_LENGTH),0),COUNT(*) FROM information_schema.TABLES"
	var statsArgs []any
	if window != nil {
		statsQuery += " WHERE TABLE_SCHEMA IN (" + strings.TrimSuffix(strings.Repeat("?,", len(names)), ",") + ")"
		statsArgs = names
	}
	stats := map[string]struct{ size, count int64 }{}
	statRows, err := db.QueryContext(ctx, statsQuery+" GROUP BY TABLE_SCHEMA", statsArgs...)
	if err != nil {
		return nil, 0, localize.Error("error.database_statistics_failed_check_permissions")
	}
	for statRows.Next() {
		var name string
		var size, count int64
		if err = statRows.Scan(&name, &size, &count); err != nil {
			break
		}
		stats[name] = struct{ size, count int64 }{size, count}
	}
	if err == nil {
		err = statRows.Err()
	}
	statRows.Close()
	if err != nil {
		return nil, 0, localize.Error("error.database_statistics_reading_failed")
	}
	var metadata []store.DatabaseMetadata
	meta := m.db.WithContext(ctx).Where("server_id = ?", sid)
	backup := m.db.WithContext(ctx).Model(&store.DBBackup{}).Select("\"database\",COUNT(*) AS count").Where("server_id = ? AND id NOT IN (SELECT backup_id FROM database_trash)", sid)
	recordsQuery := m.db.WithContext(ctx).Where("engine = ? AND server_id = ?", "mysql", sid)
	if window != nil {
		meta = meta.Where("name IN ?", names)
		backup = backup.Where("\"database\" IN ?", names)
		recordsQuery = recordsQuery.Where("name IN ?", names)
	}
	if meta.Find(&metadata).Error != nil {
		return nil, 0, localize.Error("error.database_notes_and_account_records_failed_to")
	}
	details := map[string]store.DatabaseMetadata{}
	for _, item := range metadata {
		details[item.Name] = item
	}
	var counts []struct {
		Database string
		Count    int64
	}
	if backup.Group("database").Scan(&counts).Error != nil {
		return nil, 0, localize.Error("error.backup_number_reading_failed")
	}
	backups := map[string]int64{}
	for _, count := range counts {
		backups[count.Database] = count.Count
	}
	var records []databaseRecord
	if err := recordsQuery.Find(&records).Error; err != nil {
		return nil, 0, err
	}
	created := map[string]time.Time{}
	for _, record := range records {
		created[record.Name] = record.CreatedAt
	}
	localSubnet := "localhost"
	isContainer := false
	if server, err := m.server(sid); err == nil {
		if subnet, container, err := m.containerLocalSubnet(ctx, server); err == nil {
			localSubnet, isContainer = subnet, container
		}
	}
	for _, item := range out {
		name := item["name"].(string)
		detail := details[name]
		if stamp, ok := created[name]; ok {
			item["createdAt"] = stamp
		}
		item["size"] = stats[name].size
		item["tableCount"] = stats[name].count
		item["username"] = detail.Username
		item["userHost"] = detail.Host
		item["userHosts"] = metadataHosts(detail)
		item["localAccess"] = detail.AdditionalHosts == "" && (detail.Host == "localhost" || (isContainer && detail.Host == localSubnet))
		item["hasPassword"] = detail.Username != ""
		item["remark"] = detail.Remark
		item["backupCount"] = backups[name]
	}
	return out, total, nil
}

var ErrDatabaseMissing = localize.Error("error.target_database_does_not_exist_or_is")

func databaseExists(ctx context.Context, db *sql.DB, name string) error {
	var n int
	if e := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?", name).Scan(&n); e != nil {
		return localize.Error("error.target_database_status_query_failed")
	}
	if n != 1 {
		return ErrDatabaseMissing
	}
	return nil
}

type mysqlDatabaseInput struct {
	Name      string `json:"name"`
	Charset   string `json:"charset"`
	Collation string `json:"collation"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	Host      string `json:"host"`
	hosts     []string
}

var errInvalidDatabaseCollation = localize.Error("error.invalid_character_set_with_sorting_rules")

func (p *mysqlDatabaseInput) validate() error {
	if !identifier.MatchString(p.Name) || protectedDB(p.Name) {
		return localize.Error("error.database_name_is_invalid_or_belongs_to")
	}
	if p.Charset == "" {
		p.Charset = "utf8mb4"
	}
	if p.Username == "" {
		return nil
	}
	hosts, err := normalizeAccessHosts(p.Host)
	if err != nil {
		return err
	}
	if !username.MatchString(p.Username) || protectedUser(p.Username) || len(p.Password) == 0 || len(p.Password) > 1024 || strings.ContainsRune(p.Password, 0) {
		return localize.Error("error.invalid_username_password_or_access_rights")
	}
	p.hosts = hosts
	return nil
}

func (m *Module) createDatabase(c *gin.Context) {
	var input mysqlDatabaseInput
	if !response.Bind(c, &input) {
		return
	}
	c.Set("panel.auditName", input.Name)
	if err := input.validate(); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	m.withDB(c, true, func(ctx context.Context, db *sql.DB) error {
		server, err := m.server(c.Param("sid"))
		if err != nil {
			return err
		}
		if err := m.createMySQLDatabase(ctx, db, server, input); err != nil {
			if errors.Is(err, errInvalidDatabaseCollation) {
				response.FailError(c, response.Invalid, err)
				return nil
			}
			return err
		}
		response.OK(c, gin.H{"name": input.Name})
		return nil
	})
}

func (m *Module) createMySQLDatabase(ctx context.Context, db *sql.DB, server store.DBServer, p mysqlDatabaseInput) error {
	encrypted := ""
	if p.Username != "" {
		var err error
		encrypted, err = store.Encrypt(m.cfg.AESKey, p.Password)
		if err != nil {
			return err
		}
	}
	if p.Collation == "" {
		if err := db.QueryRowContext(ctx, "SELECT DEFAULT_COLLATE_NAME FROM information_schema.CHARACTER_SETS WHERE CHARACTER_SET_NAME = ?", p.Charset).Scan(&p.Collation); err != nil {
			return localize.Error("error.the_selected_character_set_is_not_available")
		}
	}
	var valid int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.COLLATIONS WHERE CHARACTER_SET_NAME = ? AND COLLATION_NAME = ?", p.Charset, p.Collation).Scan(&valid); err != nil {
		return localize.Error("error.character_set_query_failed")
	}
	if valid != 1 || !identifier.MatchString(p.Charset) || !identifier.MatchString(p.Collation) {
		return errInvalidDatabaseCollation
	}
	grantName := p.Name
	var hosts, accounts []string
	if p.Username != "" {
		primary, companion, subnet, container, err := m.resolveAccessTargets(ctx, server, p.hosts[0])
		if err != nil {
			return err
		}
		hosts = append([]string{primary}, p.hosts[1:]...)
		accounts = slices.Clone(hosts)
		if container && len(hosts) > 1 {
			companion = subnet
		}
		if companion != "" && !slices.Contains(accounts, companion) {
			accounts = append(accounts, companion)
		}
		grantName, err = dbGrantPattern(ctx, db, p.Name)
		if err != nil {
			return localize.Error("error.could_not_confirm_authorization_matching_rule_no")
		}
	}
	if _, err := db.ExecContext(ctx, "CREATE DATABASE `"+p.Name+"` CHARACTER SET "+p.Charset+" COLLATE "+p.Collation); err != nil {
		return localize.Error("error.failed_to_create_database_check_rename_permissions")
	}
	var created []string
	cleanup := func(reason string) error {
		// MySQL DDL会自动提交，只清理本次已成功创建的空库和账号。
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		var userErr error
		for _, host := range created {
			_, err := db.ExecContext(recovery, "DROP USER ?@?", p.Username, host)
			userErr = errors.Join(userErr, err)
		}
		_, dbErr := db.ExecContext(recovery, "DROP DATABASE `"+p.Name+"`")
		if userErr != nil || dbErr != nil {
			return localize.Error("error.database_cleanup_incomplete", reason)
		}
		return localize.Error("error.database_cleanup_done", reason)
	}
	if p.Username != "" {
		for _, host := range accounts {
			if _, err := db.ExecContext(ctx, "CREATE USER ?@? IDENTIFIED BY ?", p.Username, host, p.Password); err != nil {
				return cleanup("创建账号失败，请检查重名、权限与密码策略")
			}
			created = append(created, host)
			if _, err := db.ExecContext(ctx, "GRANT ALL PRIVILEGES ON `"+grantName+"`.* TO ?@?", p.Username, host); err != nil {
				return cleanup("数据库授权失败")
			}
		}
		row := store.DatabaseMetadata{ServerID: server.ID, Name: p.Name, Username: p.Username, Host: hosts[0], AdditionalHosts: strings.Join(hosts[1:], "\n"), PasswordEnc: encrypted}
		if err := m.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "server_id"}, {Name: "name"}}, DoUpdates: clause.AssignmentColumns([]string{"username", "host", "additional_hosts", "password_enc"})}).Create(&row).Error; err != nil {
			return cleanup("面板账号信息保存失败")
		}
	}
	record := databaseRecord{Engine: "mysql", ServerID: server.ID, Name: p.Name, CreatedAt: time.Now().UTC()}
	if err := m.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&record).Error; err != nil {
		return localize.Error("error.database_created_but_creation_time_saved_failed")
	}
	return nil
}

func (m *Module) users(c *gin.Context) {
	m.withDBOptions(c, false, true, func(ctx context.Context, db *sql.DB) error {
		server, e := m.server(c.Param("sid"))
		if e != nil {
			return e
		}
		rows, e := db.QueryContext(ctx, "SELECT User,Host FROM mysql.user ORDER BY User,Host")
		if e != nil {
			return localize.Error("error.account_list_query_failed_to_read_mysql")
		}
		out := []gin.H{}
		for rows.Next() {
			var user, host string
			if e = rows.Scan(&user, &host); e != nil {
				rows.Close()
				return localize.Error("error.account_reading_failed")
			}
			out = append(out, gin.H{"username": user, "host": host, "editable": account(user, host) && !protectedUser(user) && user != server.Username})
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return localize.Error("error.account_reading_failed")
		}
		if len(out) > 1 {
			db.SetMaxOpenConns(min(6, len(out)))
			db.SetMaxIdleConns(min(6, len(out)))
		}
		grantsByIdx := make([][]string, len(out))
		group, gctx := errgroup.WithContext(ctx)
		group.SetLimit(6)
		for idx, item := range out {
			user, _ := item["username"].(string)
			host, _ := item["host"].(string)
			group.Go(func() error {
				grows, qerr := db.QueryContext(gctx, "SHOW GRANTS FOR ?@?", user, host)
				if qerr != nil {
					return localize.Error("error.failed_to_read_account_authorization_check_permissions")
				}
				defer grows.Close()
				grants := []string{}
				for grows.Next() {
					var grant string
					if serr := grows.Scan(&grant); serr != nil {
						return localize.Error("error.authorise_reading_failed")
					}
					upper := strings.ToUpper(grant)
					if at := strings.Index(upper, " IDENTIFIED "); at >= 0 {
						grant = grant[:at]
					}
					grants = append(grants, grant)
				}
				if rerr := grows.Err(); rerr != nil {
					return localize.Error("error.authorise_reading_failed")
				}
				grantsByIdx[idx] = grants
				return nil
			})
		}
		if e = group.Wait(); e != nil {
			return e
		}
		for idx := range out {
			out[idx]["grants"] = grantsByIdx[idx]
		}
		response.OK(c, out)
		return nil
	})
}

type userInput struct {
	Username  string   `json:"username"`
	Host      string   `json:"host"`
	Password  string   `json:"password"`
	Databases []string `json:"databases"`
	Privilege string   `json:"privilege"`
}

func readAccount(c *gin.Context) (userInput, bool) {
	var p userInput
	if !response.Bind(c, &p) {
		return p, false
	}
	if !account(p.Username, p.Host) || protectedUser(p.Username) || len(p.Password) > 1024 || strings.ContainsRune(p.Password, 0) {
		response.FailEvent(c, response.Invalid, "api.account_number_or_host_invalid_internal_account")
		return p, false
	}
	return p, true
}
func (m *Module) createUser(c *gin.Context) {
	p, ok := readAccount(c)
	if !ok {
		return
	}
	c.Set("panel.auditName", p.Username+"@"+p.Host)
	if p.Privilege != "all" && p.Privilege != "readonly" {
		response.FailEvent(c, response.Invalid, "api.invalid_type_of_authorization")
		return
	}
	if len(p.Databases) == 0 {
		response.FailEvent(c, response.Invalid, "api.select_at_least_one_authorized_database")
		return
	}
	for _, name := range p.Databases {
		if !identifier.MatchString(name) || protectedDB(name) {
			response.FailEvent(c, response.Invalid, "api.cannot_authorize_the_database")
			return
		}
	}
	m.withDB(c, true, func(ctx context.Context, db *sql.DB) error {
		for _, name := range p.Databases {
			if e := databaseExists(ctx, db, name); e != nil {
				return e
			}
		}
		var linked int64
		if err := m.db.WithContext(ctx).Model(&store.DatabaseMetadata{}).
			Where("server_id = ? AND name IN ? AND additional_hosts <> ''", c.Param("sid"), p.Databases).Count(&linked).Error; err != nil {
			return err
		}
		if linked != 0 {
			return localize.Error("error.the_selected_database_has_many_ip_accounts")
		}
		// 库级GRANT默认将下划线视为通配符；partial_revokes开启时使用字面库名。
		var variable, partial string
		e := db.QueryRowContext(ctx, "SHOW VARIABLES LIKE 'partial_revokes'").Scan(&variable, &partial)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return localize.Error("error.unable_to_confirm_library_level_authorization_matching_2")
		}
		literal := strings.EqualFold(partial, "ON") || partial == "1"
		if _, e := db.ExecContext(ctx, "CREATE USER ?@? IDENTIFIED BY ?", p.Username, p.Host, p.Password); e != nil {
			return localize.Error("error.failed_to_create_account_check_rename_permissions")
		}
		priv := "ALL PRIVILEGES"
		if p.Privilege == "readonly" {
			priv = "SELECT, SHOW VIEW"
		}
		for _, name := range p.Databases {
			grantName := name
			if !literal {
				grantName = strings.ReplaceAll(name, "_", "\\_")
			}
			if _, e := db.ExecContext(ctx, "GRANT "+priv+" ON `"+grantName+"`.* TO ?@?", p.Username, p.Host); e != nil {
				_, cleanupErr := db.ExecContext(ctx, "DROP USER ?@?", p.Username, p.Host)
				if cleanupErr != nil {
					return localize.Error("error.authorization_failed_and_new_account_cleanup_failed")
				}
				return localize.Error("error.database_authorization_failed_new_account_cleared")
			}
		}
		encrypted := ""
		if p.Password != "" {
			var err error
			encrypted, err = store.Encrypt(m.cfg.AESKey, p.Password)
			if err != nil {
				return localize.Error("error.account_created_but_panel_password_record_failed")
			}
		}
		for _, name := range p.Databases {
			row := store.DatabaseMetadata{ServerID: c.Param("sid"), Name: name, Username: p.Username, Host: p.Host, PasswordEnc: encrypted}
			if m.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "server_id"}, {Name: "name"}}, DoUpdates: clause.AssignmentColumns([]string{"username", "host", "password_enc"})}).Create(&row).Error != nil {
				return localize.Error("error.account_number_and_authorization_created_but_panel")
			}
		}
		response.OK(c, gin.H{"username": p.Username, "host": p.Host})
		return nil
	})
}
func (m *Module) password(c *gin.Context) {
	p, ok := readAccount(c)
	if !ok {
		return
	}
	m.withDB(c, true, func(ctx context.Context, db *sql.DB) error {
		server, err := m.server(c.Param("sid"))
		if err != nil {
			return err
		}
		if p.Username == server.Username {
			return localize.Error("error.the_server_management_account_should_be_modified")
		}
		if err := m.checkSingleAccountChange(ctx, server.ID, p.Username); err != nil {
			return err
		}
		encrypted := ""
		if p.Password != "" {
			encrypted, err = store.Encrypt(m.cfg.AESKey, p.Password)
			if err != nil {
				return localize.Error("error.password_encryption_failed_database_account_unmodified")
			}
		}
		if _, e := db.ExecContext(ctx, "ALTER USER ?@? IDENTIFIED BY ?", p.Username, p.Host, p.Password); e != nil {
			return localize.Error("error.decryption_failed_check_account_numbers_permissions_and")
		}
		if m.db.Model(&store.DatabaseMetadata{}).Where("server_id = ? AND username = ? AND host = ?", c.Param("sid"), p.Username, p.Host).Update("password_enc", encrypted).Error != nil {
			return localize.Error("error.password_changed_but_panel_record_update_failed")
		}
		response.OK(c, nil)
		return nil
	})
}
func (m *Module) dropUser(c *gin.Context) {
	p, ok := readAccount(c)
	if !ok {
		return
	}
	c.Set("panel.auditName", p.Username+"@"+p.Host)
	server, ok := m.row(c)
	if !ok {
		return
	}
	if p.Username == server.Username {
		response.FailEvent(c, response.Invalid, "api.you_cannot_delete_this_server_s_management")
		return
	}
	m.withDB(c, true, func(ctx context.Context, db *sql.DB) error {
		if err := m.checkSingleAccountChange(ctx, server.ID, p.Username); err != nil {
			return err
		}
		if _, e := db.ExecContext(ctx, "DROP USER ?@?", p.Username, p.Host); e != nil {
			return localize.Error("error.deleting_account_failed_check_if_access_and")
		}
		if m.db.Model(&store.DatabaseMetadata{}).Where("server_id = ? AND username = ? AND host = ?", c.Param("sid"), p.Username, p.Host).Updates(map[string]any{"username": "", "host": "", "password_enc": ""}).Error != nil {
			return localize.Error("error.account_deleted_but_panel_record_cleanup_failed")
		}
		response.OK(c, nil)
		return nil
	})
}

// CountDatabases 汇总登记的业务库，跳过已知停止的额外实例。
func (m *Module) CountDatabases(ctx context.Context) (int64, error) {
	servers, instances, err := m.mysqlServers(ctx)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, server := range servers {
		if server.InstanceID != "" && !instances[server.InstanceID].Running {
			continue
		}
		db, e := m.connect(ctx, server, false)
		if e != nil {
			return 0, localize.Error("error.some_database_servers_are_not_accessible_and")
		}
		var count int64
		e = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE LOWER(SCHEMA_NAME) NOT IN ('mysql','information_schema','performance_schema','sys')").Scan(&count)
		db.Close()
		if e != nil {
			return 0, localize.Error("error.the_number_of_operations_libraries_on_some")
		}
		total += count
	}
	return total, nil
}
