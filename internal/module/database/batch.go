package database

import (
	"context"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

// 同一服务器的批量操作持有一个任务锁，逐库执行并保留各项失败结果。
func (m *Module) batchDatabases(c *gin.Context) {
	s, ok := m.row(c)
	if !ok {
		return
	}
	var in struct {
		Action       string   `json:"action"`
		Databases    []string `json:"databases"`
		Host         string   `json:"host"`
		Password     string   `json:"password"`
		Confirmation string   `json:"confirmation"`
		Permanent    bool     `json:"permanent"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Databases) < 1 || len(in.Databases) > 100 {
		response.FailEvent(c, response.Invalid, "api.select_1_to_100_business_databases")
		return
	}
	seen := map[string]bool{}
	names := []string{}
	for _, name := range in.Databases {
		if !identifier.MatchString(name) || protectedDB(name) {
			response.FailEvent(c, response.Invalid, "api.database_name_is_invalid_or_system_database")
			return
		}
		if !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	var hosts []string
	switch in.Action {
	case "access":
		var err error
		if hosts, err = normalizeAccessHosts(in.Host); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	case "password":
		if in.Password == "" || len(in.Password) > 1024 || strings.ContainsRune(in.Password, 0) {
			response.FailEvent(c, response.Invalid, "api.please_enter_a_new_password_of_1")
			return
		}
	case "delete":
		if !localize.ValidConfirmation(in.Confirmation, "confirm.database") {
			response.FailEvent(c, response.Invalid, "api.please_enter_to_delete_database_for_second")
			return
		}
		if !in.Permanent {
			if _, err := clientExecutable(s, true); err != nil {
				response.FailEvent(c, response.Invalid, "api.no_backup_client_is_available_recovery_is")
				return
			}
		}
	default:
		response.FailEvent(c, response.Invalid, "api.batch_operations_type_invalid")
		return
	}
	session := auth.Current(c)
	id, err := m.tasks.Submit(task.Meta{Module: "database", Action: in.Action, TargetEvent: localize.New("task.target.batch_database", s.Name), ResourceID: s.ID, Username: session.User.Username, IP: m.auth.ClientIP(c), LockKey: LockKey(s.ID)}, func(ctx context.Context, log *task.Log) (any, error) {
		log.Secrets(in.Password)
		result := task.BatchResult{Results: []task.ItemResult{}}
		for _, name := range names {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			var err error
			if in.Action == "delete" {
				_, err = m.deleteDatabase(ctx, s, name, in.Permanent, log)
			} else {
				itemCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				db, connectErr := m.connect(itemCtx, s, true)
				err = connectErr
				if err == nil {
					if in.Action == "access" {
						err = m.setDatabaseAccess(itemCtx, db, s.ID, name, hosts)
					} else {
						err = m.setDatabasePassword(itemCtx, db, s.ID, name, in.Password)
					}
					db.Close()
				}
				cancel()
			}
			item := task.ItemResult{Target: name, Msg: localize.Encode(localize.New("task.operation_completed"))}
			if err != nil {
				item.Code = response.System
				item.Msg = response.Summary(err.Error())
				result.FailedCount++
			} else {
				result.SuccessCount++
			}
			log.Line(name + "：" + item.Msg)
			result.Results = append(result.Results, item)
		}
		if result.FailedCount > 0 {
			return result, localize.Error("error.partial_database_operation_failed_see_item_by")
		}
		return result, nil
	})
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
