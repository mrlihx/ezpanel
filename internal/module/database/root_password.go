package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func (m *Module) rootPassword(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	if row.Username != "root" {
		response.FailEvent(c, response.Invalid, "api.the_connection_is_currently_not_using_root")
		return
	}
	password := ""
	var err error
	if row.PasswordEnc != "" {
		password, err = store.Decrypt(m.cfg.AESKey, row.PasswordEnc)
		if err != nil {
			failure(c, err)
			return
		}
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"password": password})
}
func (m *Module) setRootPassword(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	if row.Username != "root" {
		response.FailEvent(c, response.Invalid, "api.use_root_connection_to_change_the_account")
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Password == "" || len(in.Password) > 1024 || strings.ContainsRune(in.Password, 0) {
		response.FailEvent(c, response.Invalid, "api.enter_the_password_maximum_1024_bytes_and")
		return
	}
	encrypted, err := store.Encrypt(m.cfg.AESKey, in.Password)
	if err != nil {
		failure(c, err)
		return
	}
	release, err := m.tasks.Acquire(LockKey(row.ID))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	db, err := m.connect(ctx, row, true)
	if err != nil {
		failure(c, err)
		return
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, "ALTER USER CURRENT_USER() IDENTIFIED BY ?", in.Password); err != nil {
		failure(c, localize.Error("error.failed_to_change_the_root_password_check"))
		return
	}
	if err = m.db.Model(&row).Update("password_enc", encrypted).Error; err != nil {
		failure(c, localize.Error("error.the_root_password_has_been_modified_but"))
		return
	}
	if row.IsLocal && row.InstanceID == "" {
		state, err := m.packages.Status(ctx, row.Type)
		if err == nil && state.InitialPasswordPath != "" {
			path := state.InitialPasswordPath
			file, err := os.CreateTemp(filepath.Dir(path), ".root-password-")
			if err == nil {
				defer os.Remove(file.Name())
				err = file.Chmod(0600)
				if err == nil {
					_, err = file.WriteString(in.Password)
				}
				closeErr := file.Close()
				if err == nil {
					err = closeErr
				}
				if err == nil {
					err = os.Rename(file.Name(), path)
				}
			}
			if err != nil {
				failure(c, localize.Error("error.the_root_and_panel_password_were_updated"))
				return
			}
		}
	}
	response.OK(c, nil)
}

func (m *Module) resetRootPassword(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	if !row.IsLocal || row.Type != "mysql" || row.InstanceID != "" {
		response.FailEvent(c, response.Invalid, "api.force_recovery_only_supports_default_homeline_mysql")
		return
	}
	var in struct {
		Password     string `json:"password"`
		Confirmation string `json:"confirmation"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !localize.ValidConfirmation(in.Confirmation, "confirm.rootPassword") || in.Password == "" || len(in.Password) > 1024 || strings.ContainsAny(in.Password, "\x00\r\n") {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_new_password_to_confirm")
		return
	}
	encrypted, err := store.Encrypt(m.cfg.AESKey, in.Password)
	if err != nil {
		failure(c, err)
		return
	}
	id, err := m.tasks.Submit(task.Meta{Module: "database", Action: "reset_root", TargetEvent: localize.New("task.target.local_mysql_root"), ResourceID: row.ID, Username: auth.Current(c).User.Username, IP: m.auth.ClientIP(c), LockKey: LockKey(row.ID)}, func(ctx context.Context, log *task.Log) (any, error) {
		log.Secrets(in.Password)
		row.Username = "root"
		row.PasswordEnc = encrypted
		err := m.packages.ResetMySQLRoot(ctx, in.Password, func(ctx context.Context) error {
			db, err := m.connect(ctx, row, false)
			if err != nil {
				return localize.Error("error.could_not_connect_to_the_root_account")
			}
			db.Close()
			if err = m.db.Model(&row).Select("username", "password_enc").Updates(&row).Error; err != nil {
				return localize.Error("error.root_has_been_updated_but_panel_proofs")
			}
			state, err := m.packages.Status(ctx, "mysql")
			if err != nil {
				return err
			}
			if state.InitialPasswordPath != "" {
				if err = os.WriteFile(state.InitialPasswordPath, []byte(in.Password), 0600); err != nil {
					return localize.Error("error.root_and_panel_password_updated_and_synchronisation")
				}
			}
			return nil
		}, log.Line)
		return nil, err
	})
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
