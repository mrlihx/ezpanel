package node

import "time"

type NodeGroup struct {
	ID        string    `gorm:"primaryKey;size:32" json:"id"`
	Name      string    `gorm:"uniqueIndex;size:64;not null" json:"name"`
	SortOrder int       `gorm:"default:0" json:"sortOrder"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (NodeGroup) TableName() string { return "panel_node_groups" }

type Node struct {
	ID              string     `gorm:"primaryKey;size:32" json:"id"`
	Name            string     `gorm:"uniqueIndex;size:64;not null" json:"name"`
	GroupID         string     `gorm:"index;size:32" json:"groupId"`
	EnvTag          string     `gorm:"size:16;default:'prod'" json:"envTag"` // prod / staging / dev / custom
	Endpoint        string     `gorm:"size:255;not null" json:"endpoint"`   // e.g. https://10.0.0.2:8080
	TokenEnc        string     `gorm:"type:text;not null" json:"-"`         // AES-GCM 加密的 eznode_xxx
	TLSMode         string     `gorm:"size:16;default:'system'" json:"tlsMode"` // system / pin / insecure
	CertFingerprint string     `gorm:"size:128" json:"certFingerprint"`     // sha256:...
	Remark          string     `gorm:"size:255" json:"remark"`
	Pinned          bool       `gorm:"default:false;index" json:"pinned"`
	Provider        string     `gorm:"size:64" json:"provider"`
	Region          string     `gorm:"size:64" json:"region"`
	ExpiresAt       *time.Time `json:"expiresAt"`
	SortOrder       int        `gorm:"default:0" json:"sortOrder"`
	LastStatus      string     `gorm:"size:16;default:'unknown'" json:"lastStatus"` // online / offline / auth_error / unknown
	LastVersion     string     `gorm:"size:32" json:"lastVersion"`
	LastOS          string     `gorm:"size:64" json:"lastOS"`
	LastLatencyMs   int64      `json:"lastLatencyMs"`
	LastError       string     `gorm:"size:255" json:"lastError"`
	LastSeenAt      *time.Time `json:"lastSeenAt"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

func (Node) TableName() string { return "panel_nodes" }

type NodeGrant struct {
	ID        uint      `gorm:"primaryKey"`
	UserID    uint      `gorm:"uniqueIndex:idx_user_node;not null"`
	NodeID    string    `gorm:"uniqueIndex:idx_user_node;size:32;not null"`
	CreatedAt time.Time
}

func (NodeGrant) TableName() string { return "panel_node_grants" }
