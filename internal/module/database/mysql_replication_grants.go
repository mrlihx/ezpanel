package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/store"
	"gorm.io/gorm"
)

type mysqlReplicaGrant struct {
	Database string   `json:"database"`
	Scope    string   `json:"scope"`
	User     string   `json:"user"`
	Host     string   `json:"host"`
	Revoked  []string `json:"revoked,omitempty"`
	Grant    bool     `json:"grant,omitempty"`
}

func (g mysqlReplicaGrant) key() string {
	return g.Scope + "\x00" + g.User + "\x00" + g.Host
}

var mysqlSchemaWritePrivileges = []string{
	"INSERT", "UPDATE", "DELETE", "CREATE", "DROP", "REFERENCES", "INDEX",
	"ALTER", "CREATE TEMPORARY TABLES", "LOCK TABLES", "EXECUTE", "CREATE VIEW",
	"CREATE ROUTINE", "ALTER ROUTINE", "EVENT", "TRIGGER", "DELETE HISTORY",
}

func (m *Module) setChannelDatabasesReadOnly(ctx context.Context, db *sql.DB, row pkgmgr.DatabaseInstance, targetDBs []string, readOnly bool) error {
	if len(targetDBs) == 0 {
		return nil
	}
	settings := m.db.WithContext(ctx)
	key := "mysql.replication.grants." + row.ID
	snapshots := make(map[string]mysqlReplicaGrant)
	var saved store.Setting
	if err := settings.First(&saved, "key = ?", key).Error; err == nil {
		if err := json.Unmarshal([]byte(saved.Value), &snapshots); err != nil {
			return err
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	save := func() error {
		if len(snapshots) == 0 {
			return settings.Delete(&store.Setting{}, "key = ?", key).Error
		}
		raw, err := json.Marshal(snapshots)
		if err != nil {
			return err
		}
		return settings.Save(&store.Setting{Key: key, Value: string(raw)}).Error
	}

	var changes []mysqlReplicaGrant
	if readOnly {
		for _, database := range targetDBs {
			scope, err := dbGrantPattern(ctx, db, database)
			if err != nil {
				return err
			}
			rows, err := db.QueryContext(ctx, `SELECT d.Db, d.User, d.Host, p.PRIVILEGE_TYPE, p.IS_GRANTABLE
				FROM mysql.db d JOIN information_schema.SCHEMA_PRIVILEGES p
				ON p.TABLE_SCHEMA = d.Db AND p.GRANTEE = CONCAT(QUOTE(d.User), '@', QUOTE(d.Host))
				WHERE d.Db IN (?, ?) AND d.User <> 'root' AND d.User NOT LIKE 'mysql.%' AND d.User NOT LIKE 'ezrepl!_%' ESCAPE '!'`, database, scope)
			if err != nil {
				return err
			}
			byAccount := make(map[string]mysqlReplicaGrant)
			for rows.Next() {
				grant := mysqlReplicaGrant{Database: database}
				var privilege, grantable string
				if err := rows.Scan(&grant.Scope, &grant.User, &grant.Host, &privilege, &grantable); err != nil {
					_ = rows.Close()
					return err
				}
				id := grant.key()
				if current, ok := byAccount[id]; ok {
					grant = current
				}
				if slices.Contains(mysqlSchemaWritePrivileges, privilege) {
					grant.Revoked = append(grant.Revoked, privilege)
				}
				grant.Grant = grant.Grant || grantable == "YES"
				byAccount[id] = grant
			}
			err = rows.Err()
			_ = rows.Close()
			if err != nil {
				return err
			}
			for id, grant := range byAccount {
				if len(grant.Revoked) == 0 && !grant.Grant {
					continue
				}
				changes = append(changes, grant)
				previous := snapshots[id]
				merged := append(previous.Revoked, grant.Revoked...)
				slices.Sort(merged)
				snapshots[id] = mysqlReplicaGrant{
					Database: database, Scope: grant.Scope, User: grant.User, Host: grant.Host,
					Revoked: slices.Compact(merged), Grant: previous.Grant || grant.Grant,
				}
			}
		}
		// 先保存撤销清单。中途失败时仍可重试或按原授权恢复。
		if len(changes) > 0 {
			if err := save(); err != nil {
				return err
			}
		}
	} else {
		for _, grant := range snapshots {
			if slices.Contains(targetDBs, grant.Database) {
				changes = append(changes, grant)
			}
		}
	}
	if len(changes) == 0 {
		return nil
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SET SESSION sql_log_bin = 0"); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SET SESSION sql_log_bin = 1")
	}()

	for _, grant := range changes {
		on := " ON `" + strings.ReplaceAll(grant.Scope, "`", "``") + "`.*"
		privileges := strings.Join(grant.Revoked, ", ")
		if readOnly {
			if grant.Grant {
				if _, err := conn.ExecContext(ctx, "REVOKE GRANT OPTION"+on+" FROM ?@?", grant.User, grant.Host); err != nil {
					return err
				}
			}
			if privileges != "" {
				if _, err := conn.ExecContext(ctx, "REVOKE "+privileges+on+" FROM ?@?", grant.User, grant.Host); err != nil {
					return err
				}
			}
			continue
		}
		var exists bool
		if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM mysql.user WHERE User = ? AND Host = ?)", grant.User, grant.Host).Scan(&exists); err != nil {
			return err
		}
		if exists {
			if privileges != "" {
				for _, privilege := range grant.Revoked {
					if !slices.Contains(mysqlSchemaWritePrivileges, privilege) {
						return errors.New("复制通道授权快照包含未知权限")
					}
				}
				if _, err := conn.ExecContext(ctx, "GRANT "+privileges+on+" TO ?@?", grant.User, grant.Host); err != nil {
					return err
				}
			}
			if grant.Grant {
				if _, err := conn.ExecContext(ctx, "GRANT USAGE"+on+" TO ?@? WITH GRANT OPTION", grant.User, grant.Host); err != nil {
					return err
				}
			}
		}
		delete(snapshots, grant.key())
	}
	if !readOnly {
		return save()
	}
	return nil
}
