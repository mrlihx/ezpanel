package database

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func (m *Module) databaseAccess(c *gin.Context) {
	var in struct {
		Host string `json:"host"`
	}
	if !response.Bind(c, &in) {
		return
	}
	hosts, err := normalizeAccessHosts(in.Host)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	m.withDB(c, true, func(ctx context.Context, db *sql.DB) error {
		if err := m.setDatabaseAccess(ctx, db, c.Param("sid"), c.Param("name"), hosts); err != nil {
			return err
		}
		response.OK(c, nil)
		return nil
	})
}

func (m *Module) setDatabaseAccess(ctx context.Context, db *sql.DB, sid, name string, hosts []string) error {
	row, err := m.boundAccount(ctx, db, sid, name)
	if err != nil {
		return err
	}
	server, err := m.server(row.ServerID)
	if err != nil {
		return err
	}
	targetHost, companionHost, localSubnet, isContainer, err := m.resolveAccessTargets(ctx, server, hosts[0])
	if err != nil {
		return err
	}
	grantName, err := dbGrantPattern(ctx, db, row.Name)
	if err != nil {
		return localize.Error("error.could_not_confirm_library_level_authorization_matching")
	}
	if len(hosts) > 1 || row.AdditionalHosts != "" {
		requested := append([]string{targetHost}, hosts[1:]...)
		if isContainer && len(hosts) > 1 {
			companionHost = localSubnet
		}
		return m.changeAccessHosts(ctx, db, row, requested, companionHost, localSubnet, isContainer, grantName)
	}
	plainPassword := ""
	if row.PasswordEnc != "" {
		if plain, decErr := store.Decrypt(m.cfg.AESKey, row.PasswordEnc); decErr == nil {
			plainPassword = plain
		}
	}
	if targetHost == row.Host {
		if companionHost != "" {
			return ensureCompanionUser(ctx, db, row.Username, companionHost, plainPassword, grantName)
		}
		return nil
	}
	var shared int64
	if err = m.db.Model(&store.DatabaseMetadata{}).Where("server_id = ? AND username = ? AND host = ? AND name <> ?", row.ServerID, row.Username, row.Host, row.Name).Count(&shared).Error; err != nil {
		return localize.Error("error.account_related_database_read_failed_access_rights")
	}
	if shared != 0 {
		return localize.Error("error.this_account_is_linked_to_multiple_databases")
	}
	if _, err = accessGrants(ctx, db, row, row.Host, grantName); err != nil {
		return err
	}
	if err = checkAccessDefiners(ctx, db, row.Username, row.Host); err != nil {
		return err
	}

	// 容器化 MySQL 的权限切换：确保同机容器与宿主机始终通过 localSubnet 保持可连。
	if isContainer && targetHost == localSubnet {
		if exists, err := mysqlUserExists(ctx, db, row.Username, localSubnet); err == nil && exists {
			if err := ensureCompanionUser(ctx, db, row.Username, localSubnet, plainPassword, grantName); err != nil {
				return err
			}
			if _, err = db.ExecContext(ctx, "DROP USER ?@?", row.Username, row.Host); err != nil {
				return localize.Error("error.original_external_access_account_cleanup_failed_check")
			}
			if err = m.db.Model(&store.DatabaseMetadata{}).Where("server_id = ? AND name = ?", row.ServerID, row.Name).Update("host", targetHost).Error; err != nil {
				return localize.Error("error.account_access_permissions_modified_but_panel_records")
			}
			return nil
		}
	}

	if isContainer && row.Host == localSubnet && companionHost == localSubnet {
		// 从「本地服务器」切换到「指定IP」：保留原容器内网账号不动，新增指定 IP 账号并授予同库权限。
		if plainPassword == "" {
			return localize.Error("error.panel_does_not_save_the_account_password")
		}
		if _, err = db.ExecContext(ctx, "CREATE USER ?@? IDENTIFIED BY ?", row.Username, targetHost, plainPassword); err != nil {
			return localize.Error("error.failed_to_create_specified_ip_access_account")
		}
		if _, err = db.ExecContext(ctx, "GRANT ALL PRIVILEGES ON `"+grantName+"`.* TO ?@?", row.Username, targetHost); err != nil {
			_, _ = db.ExecContext(ctx, "DROP USER IF EXISTS ?@?", row.Username, targetHost)
			return localize.Error("error.could_not_grant_access_from_the_specified")
		}
		if err = m.db.Model(&store.DatabaseMetadata{}).Where("server_id = ? AND name = ?", row.ServerID, row.Name).Update("host", targetHost).Error; err != nil {
			_, _ = db.ExecContext(ctx, "DROP USER IF EXISTS ?@?", row.Username, targetHost)
			return localize.Error("error.panel_account_log_failed_to_be_saved")
		}
		return nil
	}

	if _, err = db.ExecContext(ctx, "RENAME USER ?@? TO ?@?", row.Username, row.Host, row.Username, targetHost); err != nil {
		return localize.Error("error.access_to_permission_changes_failed_check_if")
	}
	if companionHost != "" {
		if err = ensureCompanionUser(ctx, db, row.Username, companionHost, plainPassword, grantName); err != nil {
			_, _ = db.ExecContext(ctx, "RENAME USER ?@? TO ?@?", row.Username, targetHost, row.Username, row.Host)
			return err
		}
	} else if isContainer && targetHost == "%" {
		m.dropCompanionIfExclusive(ctx, db, row.ServerID, row.Name, row.Username, localSubnet, grantName)
	}
	if err = m.db.Model(&store.DatabaseMetadata{}).Where("server_id = ? AND name = ?", row.ServerID, row.Name).Update("host", targetHost).Error; err != nil {
		if _, rollbackErr := db.ExecContext(ctx, "RENAME USER ?@? TO ?@?", row.Username, targetHost, row.Username, row.Host); rollbackErr != nil {
			return localize.Error("error.account_access_rights_modified_but_panel_record")
		}
		return localize.Error("error.panel_account_log_failed_to_be_saved")
	}
	return nil
}

func (m *Module) databasePassword(c *gin.Context) {
	var in struct {
		Password string `json:"password"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Password == "" || len(in.Password) > 1024 || strings.ContainsRune(in.Password, 0) {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_new_password_of_1")
		return
	}
	m.withDB(c, true, func(ctx context.Context, db *sql.DB) error {
		if err := m.setDatabasePassword(ctx, db, c.Param("sid"), c.Param("name"), in.Password); err != nil {
			return err
		}
		response.OK(c, nil)
		return nil
	})
}

func (m *Module) setDatabasePassword(ctx context.Context, db *sql.DB, sid, name, password string) error {
	encrypted, err := store.Encrypt(m.cfg.AESKey, password)
	if err != nil {
		return err
	}
	row, err := m.boundAccount(ctx, db, sid, name)
	if err != nil {
		return err
	}
	hosts := metadataHosts(row)
	if server, err := m.server(row.ServerID); err == nil {
		if localSubnet, isContainer, err := m.containerLocalSubnet(ctx, server); err == nil && isContainer && row.Host != "%" && !slices.Contains(hosts, localSubnet) {
			if exists, err := mysqlUserExists(ctx, db, row.Username, localSubnet); err == nil && exists {
				hosts = append(hosts, localSubnet)
			}
		}
	}
	clauses, args := make([]string, 0, len(hosts)), make([]any, 0, 3*len(hosts))
	for _, host := range hosts {
		clauses = append(clauses, "?@? IDENTIFIED BY ?")
		args = append(args, row.Username, host, password)
	}
	if _, err = db.ExecContext(ctx, "ALTER USER "+strings.Join(clauses, ", "), args...); err != nil {
		return localize.Error("error.decryption_failed_check_associated_account_numbers_database")
	}
	if err = m.db.Model(&store.DatabaseMetadata{}).Where("server_id = ? AND username = ? AND host = ?", row.ServerID, row.Username, row.Host).Update("password_enc", encrypted).Error; err != nil {
		return localize.Error("error.database_account_password_changed_but_panel_password")
	}
	return nil
}

// 数据库操作只使用面板记录的关联账号，不接收前端传入的用户名。
func (m *Module) boundAccount(ctx context.Context, db *sql.DB, sid, name string) (store.DatabaseMetadata, error) {
	var row store.DatabaseMetadata
	if !identifier.MatchString(name) || protectedDB(name) {
		return row, localize.Error("error.unable_to_modify_account_number_of_the")
	}
	if err := databaseExists(ctx, db, name); err != nil {
		return row, err
	}
	if err := m.db.First(&row, "server_id = ? AND name = ?", sid, name).Error; err != nil {
		return row, localize.Error("error.no_associated_account_in_this_library_is")
	}
	server, err := m.server(row.ServerID)
	if err != nil {
		return row, err
	}
	if !account(row.Username, row.Host) || protectedUser(row.Username) || row.Username == server.Username {
		return row, localize.Error("error.unrecorded_proprietary_account_or_associated_account_which")
	}
	return row, nil
}
