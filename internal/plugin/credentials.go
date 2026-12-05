package plugin

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type vaultCredential struct {
	ID        string    `json:"id" gorm:"primaryKey"`
	Name      string    `json:"name"`
	Secret    string    `json:"-"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (vaultCredential) TableName() string { return "plugin_credentials" }

type credentialBinding struct {
	PluginID     string `gorm:"primaryKey"`
	Slot         string `gorm:"primaryKey"`
	CredentialID string
}

func (credentialBinding) TableName() string { return "plugin_credential_bindings" }

func (m *Module) listCredentials(c *gin.Context) {
	rows := []vaultCredential{}
	if err := m.db.WithContext(c.Request.Context()).Select("id, name, updated_at").Order("name, id").Find(&rows).Error; err != nil {
		response.FailEvent(c, response.System, "api.cannot_read_credential_list")
		return
	}
	response.OK(c, rows)
}

func (m *Module) saveCredential(c *gin.Context) {
	var in struct{ Name, Value string }
	if !response.Bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	id := c.Param("credential")
	if name == "" || len([]rune(name)) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 || len(in.Value) > 8192 || strings.ContainsRune(in.Value, 0) || (id == "" && in.Value == "") {
		response.FailEvent(c, response.Invalid, "api.invalid_credential_name_or_content")
		return
	}
	row := vaultCredential{ID: id, Name: name}
	if in.Value != "" {
		secret, err := store.Encrypt(m.cfg.AESKey, in.Value)
		if err != nil {
			response.FailEvent(c, response.System, "api.can_not_encrypt_this_document")
			return
		}
		row.Secret = secret
	}
	db := m.db.WithContext(c.Request.Context())
	var err error
	if id == "" {
		row.ID = store.ID()
		err = db.Create(&row).Error
	} else {
		result := db.Model(&row).Updates(row)
		err = result.Error
		if err == nil && result.RowsAffected == 0 {
			response.FailEvent(c, response.NotFound, "api.there_s_no_evidence")
			return
		}
	}
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_save_the_credentials")
		return
	}
	c.Set("panel.auditName", name)
	response.OK(c, row)
}

func (m *Module) deleteCredential(c *gin.Context) {
	result := m.db.WithContext(c.Request.Context()).Delete(&vaultCredential{}, "id = ?", c.Param("credential"))
	if result.Error != nil {
		if strings.Contains(result.Error.Error(), "FOREIGN KEY constraint") {
			response.FailEvent(c, response.Conflict, "api.please_untie_the_credential_if_it_s")
		} else {
			response.FailEvent(c, response.System, "api.failed_to_delete_the_credential")
		}
		return
	}
	if result.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "api.there_s_no_evidence")
		return
	}
	response.OK(c, nil)
}

func (m *Module) saveGrants(id string, manifest Manifest, grant capabilityGrant) error {
	bindings := []credentialBinding{}
	for slot, credentialID := range grant.Credentials {
		if credentialID == "" {
			continue
		}
		if !slices.ContainsFunc(manifest.CredentialSlots, func(item CredentialSlot) bool { return item.ID == slot }) {
			return localize.Error("error.the_credential_bind_contains_unknown_location")
		}
		bindings = append(bindings, credentialBinding{PluginID: id, Slot: slot, CredentialID: credentialID})
	}
	grant.Credentials = nil
	data, _ := json.Marshal(grant)
	return m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&store.Setting{Key: grantPrefix + id, Value: string(data)}).Error; err != nil {
			return localize.Error("error.failed_to_save_plugin_authorization")
		}
		if err := tx.Delete(&credentialBinding{}, "plugin_id = ?", id).Error; err != nil {
			return localize.Error("error.could_not_update_plugin_bind_by_credential")
		}
		if len(bindings) > 0 && tx.Create(&bindings).Error != nil {
			return localize.Error("error.could_not_bind_the_document_please_refresh")
		}
		return nil
	})
}

func removeRetiredCredentialSlots(tx *gorm.DB, id string, manifest Manifest) error {
	query := tx.Where("plugin_id = ?", id)
	if len(manifest.CredentialSlots) > 0 {
		slots := make([]string, 0, len(manifest.CredentialSlots))
		for _, slot := range manifest.CredentialSlots {
			slots = append(slots, slot.ID)
		}
		query = query.Where("slot NOT IN ?", slots)
	}
	return query.Delete(&credentialBinding{}).Error
}

func (m *Module) hostCredential(c *gin.Context) {
	i := identity(c)
	slot := c.Param("slot")
	defer func() { m.hostAudit(c, "credentials.read", slot, c.Writer.Status() < 400) }()
	var row vaultCredential
	if !slices.ContainsFunc(i.manifest.CredentialSlots, func(item CredentialSlot) bool { return item.ID == slot }) ||
		m.db.WithContext(c.Request.Context()).Model(&row).
			Joins("JOIN plugin_credential_bindings AS b ON b.credential_id = plugin_credentials.id").
			Where("b.plugin_id = ? AND b.slot = ?", i.id, slot).Take(&row).Error != nil {
		response.FailEvent(c, response.Forbidden, "api.this_plugin_has_not_been_authorized")
		return
	}
	value, err := store.Decrypt(m.cfg.AESKey, row.Secret)
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_read_this_plugin_document")
		return
	}
	i.run.log.addSecret(value)
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"value": value})
}
