package node

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type userNodeGrantDTO struct {
	UserID   uint     `json:"userId"`
	Username string   `json:"username"`
	Enabled  bool     `json:"enabled"`
	NodeIDs  []string `json:"nodeIds"`
}

func (m *Module) listGrants(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	var users []store.User
	if err := m.db.Where("role <> ?", "admin").Order("id ASC").Find(&users).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	var validNodeIDs []string
	if err := m.db.Model(&Node{}).Pluck("id", &validNodeIDs).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	validSet := make(map[string]bool, len(validNodeIDs))
	for _, id := range validNodeIDs {
		validSet[id] = true
	}

	var grants []NodeGrant
	if err := m.db.Find(&grants).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	grantMap := make(map[uint][]string)
	for _, g := range grants {
		if validSet[g.NodeID] {
			grantMap[g.UserID] = append(grantMap[g.UserID], g.NodeID)
		}
	}

	out := make([]userNodeGrantDTO, 0, len(users))
	for _, u := range users {
		ids := grantMap[u.ID]
		if ids == nil {
			ids = []string{}
		}
		out = append(out, userNodeGrantDTO{
			UserID:   u.ID,
			Username: u.Username,
			Enabled:  !u.Disabled,
			NodeIDs:  ids,
		})
	}
	response.OK(c, gin.H{"users": out})
}

func (m *Module) saveUserGrants(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	uidVal, err := strconv.ParseUint(strings.TrimSpace(c.Param("userId")), 10, 64)
	if err != nil || uidVal == 0 {
		response.FailEvent(c, response.Invalid, "api.user_id_invalid")
		return
	}
	userID := uint(uidVal)
	var user store.User
	if err := m.db.First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.user_does_not_exist")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	if user.Role == "admin" || user.Role == "" {
		response.FailEvent(c, response.Invalid, "error.node_grant_admin_implicit")
		return
	}

	var in struct {
		NodeIDs []string `json:"nodeIds"`
	}
	if !response.Bind(c, &in) {
		return
	}

	cleaned := make([]string, 0, len(in.NodeIDs))
	for _, id := range in.NodeIDs {
		id = strings.TrimSpace(id)
		if id == "" || id == localNodeID || slices.Contains(cleaned, id) {
			continue
		}
		cleaned = append(cleaned, id)
	}

	if len(cleaned) > 0 {
		var existingCount int64
		if err := m.db.Model(&Node{}).Where("id IN ?", cleaned).Count(&existingCount).Error; err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		if int(existingCount) != len(cleaned) {
			response.FailEvent(c, response.NotFound, "api.node_not_found")
			return
		}
	}

	if err := m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userID).Delete(&NodeGrant{}).Error; err != nil {
			return err
		}
		for _, nid := range cleaned {
			if err := tx.Create(&NodeGrant{UserID: userID, NodeID: nid}).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		response.Fail(c, response.Internal, "")
		return
	}

	c.Set("panel.auditName", user.Username)
	c.Set("panel.auditResource", strconv.FormatUint(uint64(userID), 10))
	response.OK(c, gin.H{"userId": userID, "nodeIds": cleaned})
}
