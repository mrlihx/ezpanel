package database

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
)

func accessGrants(ctx context.Context, db *sql.DB, row store.DatabaseMetadata, host, grantName string) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SHOW GRANTS FOR ?@?", row.Username, host)
	if err != nil {
		return nil, localize.Error("error.account_authorized_to_read_failed_access_rights")
	}
	defer rows.Close()
	var grants []string
	for rows.Next() {
		var grant string
		if err := rows.Scan(&grant); err != nil {
			return nil, err
		}
		upper := strings.ToUpper(grant)
		if strings.HasPrefix(upper, "GRANT USAGE ON *.* TO ") {
			continue
		}
		start, end := strings.Index(upper, " ON "), strings.LastIndex(upper, " TO ")
		if !strings.HasPrefix(upper, "GRANT ") || start < 0 || end <= start+4 {
			return nil, localize.Error("error.this_account_contains_global_privileges_or_role")
		}
		scope := strings.TrimPrefix(strings.TrimPrefix(grant[start+4:end], "PROCEDURE "), "FUNCTION ")
		if scope != "`"+grantName+"`.*" && !strings.HasPrefix(scope, "`"+row.Name+"`.`") {
			return nil, localize.Error("error.this_account_also_has_other_library_or")
		}
		statement := grant[:end] + " TO ?@?"
		if strings.HasSuffix(upper, " WITH GRANT OPTION") {
			statement += " WITH GRANT OPTION"
		}
		grants = append(grants, statement)
	}
	return grants, rows.Err()
}

func checkAccessDefiners(ctx context.Context, db *sql.DB, user, host string) error {
	account := user + "@" + host
	var count int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM information_schema.VIEWS WHERE DEFINER = ?) +
		(SELECT COUNT(*) FROM information_schema.ROUTINES WHERE DEFINER = ?) +
		(SELECT COUNT(*) FROM information_schema.TRIGGERS WHERE DEFINER = ?) +
		(SELECT COUNT(*) FROM information_schema.EVENTS WHERE DEFINER = ?)`, account, account, account, account).Scan(&count); err != nil {
		return localize.Error("error.could_not_check_account_definitionist_dependent_no")
	}
	if count != 0 {
		return localize.Error("error.this_account_is_the_definitionator_of_the")
	}
	return nil
}

func (m *Module) checkSingleAccountChange(ctx context.Context, sid, user string) error {
	var linked int64
	if err := m.db.WithContext(ctx).Model(&store.DatabaseMetadata{}).
		Where("server_id = ? AND username = ? AND additional_hosts <> ''", sid, user).Count(&linked).Error; err != nil {
		return err
	}
	if linked != 0 {
		return localize.Error("error.this_account_has_multiple_access_ips_configured")
	}
	return nil
}

func (m *Module) changeAccessHosts(ctx context.Context, db *sql.DB, row store.DatabaseMetadata, requested []string, companion, subnet string, container bool, grantName string) error {
	current := metadataHosts(row)
	if container && row.Host != "%" && !slices.Contains(current, subnet) {
		exists, err := mysqlUserExists(ctx, db, row.Username, subnet)
		if err != nil {
			return err
		}
		if exists {
			current = append(current, subnet)
		}
	}
	desired := slices.Clone(requested)
	if companion != "" && !slices.Contains(desired, companion) {
		desired = append(desired, companion)
	}
	var added, retired []string
	for _, host := range desired {
		if !slices.Contains(current, host) {
			added = append(added, host)
		}
	}
	for _, host := range current {
		if !slices.Contains(desired, host) {
			retired = append(retired, host)
		}
	}
	record := m.db.WithContext(ctx).Model(&store.DatabaseMetadata{}).
		Where("server_id = ? AND name = ?", row.ServerID, row.Name)
	update := map[string]any{"host": requested[0], "additional_hosts": strings.Join(requested[1:], "\n")}
	if len(added)+len(retired) == 0 {
		return record.Updates(update).Error
	}
	var shared int64
	if err := m.db.WithContext(ctx).Model(&store.DatabaseMetadata{}).
		Where("server_id = ? AND username = ? AND name <> ?", row.ServerID, row.Username, row.Name).Count(&shared).Error; err != nil {
		return err
	}
	if shared != 0 {
		return localize.Error("error.this_username_is_associated_with_multiple_databases")
	}
	grants, err := accessGrants(ctx, db, row, row.Host, grantName)
	if err != nil {
		return err
	}
	for _, host := range retired {
		if host != row.Host {
			if _, err := accessGrants(ctx, db, row, host, grantName); err != nil {
				return err
			}
		}
		if err := checkAccessDefiners(ctx, db, row.Username, host); err != nil {
			return err
		}
	}
	var accountOptions string
	if len(added) != 0 {
		// 只替换主机名，沿用源账号的认证方式和 TLS、锁定等限制。
		var definition string
		if err := db.QueryRowContext(ctx, "SHOW CREATE USER ?@?", row.Username, row.Host).Scan(&definition); err != nil {
			return localize.Error("error.could_not_read_original_account_configuration_access")
		}
		var found bool
		for _, quote := range []string{"'", "`", `"`} {
			prefix := "CREATE USER " + quote + row.Username + quote + "@" + quote + row.Host + quote
			if accountOptions, found = strings.CutPrefix(definition, prefix); found {
				break
			}
		}
		if !found {
			return localize.Error("error.unable_to_recognize_the_original_account_configuration")
		}
	}

	// 先建立新账号，再暂存待删除账号，以便面板保存失败时恢复原权限。
	var created, staged []string
	temporary := "ezp_" + store.ID()[:20]
	rollback := func(cause error) error {
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		var rollbackErr error
		for _, host := range staged {
			_, err := db.ExecContext(recovery, "RENAME USER ?@? TO ?@?", temporary, host, row.Username, host)
			rollbackErr = errors.Join(rollbackErr, err)
		}
		for _, host := range created {
			_, err := db.ExecContext(recovery, "DROP USER IF EXISTS ?@?", row.Username, host)
			rollbackErr = errors.Join(rollbackErr, err)
		}
		if rollbackErr != nil {
			return errors.Join(cause, localize.Error("error.partial_logback_failed_check_database_account_numbers"))
		}
		return cause
	}
	for _, host := range added {
		// 用户名和主机已通过账号校验，认证选项来自服务器生成的单条 DDL。
		if _, err := db.ExecContext(ctx, "CREATE USER '"+row.Username+"'@'"+host+"'"+accountOptions); err != nil {
			return rollback(localize.Error("error.failed_to_create_specified_ip_account_check"))
		}
		created = append(created, host)
		for _, grant := range grants {
			if _, err := db.ExecContext(ctx, grant, row.Username, host); err != nil {
				return rollback(localize.Error("error.failed_to_grant_access_to_the_account"))
			}
		}
	}
	for _, host := range retired {
		if _, err := db.ExecContext(ctx, "RENAME USER ?@? TO ?@?", row.Username, host, temporary, host); err != nil {
			return rollback(localize.Error("error.undoing_ip_access_failed"))
		}
		staged = append(staged, host)
	}
	if err := record.Updates(update).Error; err != nil {
		return rollback(localize.Error("error.failed_to_save_database_permissions_records"))
	}
	recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var cleanupErr error
	for _, host := range staged {
		_, err := db.ExecContext(recovery, "DROP USER IF EXISTS ?@?", temporary, host)
		cleanupErr = errors.Join(cleanupErr, err)
	}
	if cleanupErr != nil {
		return localize.Error("error.access_rights_modified_some_temporary_account_clean")
	}
	return nil
}
