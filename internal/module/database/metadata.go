package database

import (
	"strings"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

func (m *Module) databaseMetadata(c *gin.Context) {
	if _, ok := m.row(c); !ok {
		return
	}
	name := c.Param("name")
	if !identifier.MatchString(name) || protectedDB(name) {
		response.FailEvent(c, response.Invalid, "api.database_name_is_invalid")
		return
	}
	var in struct {
		Remark string `json:"remark"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len([]rune(in.Remark)) > 512 || strings.ContainsRune(in.Remark, 0) {
		response.FailEvent(c, response.Invalid, "api.remarks_maximum_512_words")
		return
	}
	release, err := m.tasks.Acquire(LockKey(c.Param("sid")))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	row := store.DatabaseMetadata{ServerID: c.Param("sid"), Name: name, Remark: in.Remark}
	if err = m.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "server_id"}, {Name: "name"}}, DoUpdates: clause.AssignmentColumns([]string{"remark"})}).Create(&row).Error; err != nil {
		failure(c, err)
		return
	}
	response.OK(c, nil)
}
func (m *Module) revealPassword(c *gin.Context) {
	if _, ok := m.row(c); !ok {
		return
	}
	var row store.DatabaseMetadata
	if err := m.db.First(&row, "server_id = ? AND name = ?", c.Param("sid"), c.Param("name")).Error; err != nil {
		failure(c, localize.Error("error.unrecorded_unique_account_code_for_this_library"))
		return
	}
	if row.Username == "" {
		failure(c, localize.Error("error.unrecorded_unique_account_code_for_this_library"))
		return
	}
	value := ""
	if row.PasswordEnc != "" {
		var err error
		value, err = store.Decrypt(m.cfg.AESKey, row.PasswordEnc)
		if err != nil {
			failure(c, err)
			return
		}
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"password": value})
}
