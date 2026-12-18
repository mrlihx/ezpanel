package alerts

import (
	"context"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	providers    NotificationProviders
	checks       PluginChecks
	db           *gorm.DB
	cfg          config.Config
	packages     *pkgmgr.Manager
	blockedPorts        func() []int
	publicIP            func(context.Context) string
	certNotifyAfterHour int
	uptimeOnce          sync.Once
	uptimeCancel context.CancelFunc
	uptimeDone   chan struct{}
	uptimeActive sync.Map
}

func New(db *gorm.DB, cfg config.Config, packages *pkgmgr.Manager, blockedPorts func() []int) *Module {
	m := &Module{db: db, cfg: cfg, packages: packages, blockedPorts: blockedPorts, certNotifyAfterHour: 9}
	if db != nil && db.Migrator().HasTable("alert_rules") && !db.Migrator().HasColumn("alert_rules", "threshold") {
		_ = db.Exec("ALTER TABLE alert_rules ADD COLUMN threshold REAL NOT NULL DEFAULT 0").Error
	}
	m.initTemplates()
	m.initUptime()
	return m
}

func (m *Module) SetPublicIP(fn func(context.Context) string) { m.publicIP = fn }

func (m *Module) Name() string { return "alerts" }

func (m *Module) Routes(group *gin.RouterGroup) {
	r := group.Group("/api/settings/alerts")
	m.channelRoutes(r)
	m.templateRoutes(r)
	r.GET("/rules", m.listRules)
	r.POST("/rules", m.saveRule)
	r.PUT("/rules/:id", m.saveRule)
	r.PATCH("/rules/:id", m.setRuleEnabled)
	r.DELETE("/rules/:id", m.removeRule)
	r.GET("/targets", m.targets)
	r.GET("/logs", m.logs)
	m.uptimeRoutes(group)
}

type deliveryLog struct {
	ID          string    `json:"id" gorm:"primaryKey"`
	RuleID      string    `json:"ruleId"`
	Title       string    `json:"title"`
	ChannelName string    `json:"channelName"`
	Kind        string    `json:"kind"`
	Success     bool      `json:"success"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (deliveryLog) TableName() string { return "alert_delivery_logs" }

func (m *Module) writeDelivery(ruleID, title string, item channel, sendErr error) error {
	return m.db.Create(deliveryResult(ruleID, title, item, sendErr)).Error
}

func deliveryResult(ruleID, title string, item channel, sendErr error) *deliveryLog {
	row := deliveryLog{ID: store.ID(), RuleID: ruleID, Title: title, ChannelName: item.Name, Kind: item.Kind, Success: sendErr == nil}
	if sendErr != nil {
		row.Error = localize.StoreError(sendErr)
	}
	return &row
}

func (m *Module) logs(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	query := m.db.WithContext(c.Request.Context()).Model(&deliveryLog{})
	if id := c.Query("ruleId"); id != "" {
		query = query.Where("rule_id = ?", id)
	}
	switch c.Query("status") {
	case "success":
		query = query.Where("success = ?", true)
	case "failed":
		query = query.Where("success = ?", false)
	case "", "all":
	default:
		response.FailEvent(c, response.Invalid, "api.send_status_invalid")
		return
	}
	if term := strings.TrimSpace(c.Query("keyword")); term != "" {
		query = query.Where("instr(lower(title), lower(?)) > 0 OR instr(lower(channel_name), lower(?)) > 0 OR instr(lower(error), lower(?)) > 0", term, term, term)
	}
	var count int64
	rows := []deliveryLog{}
	if err := query.Count(&count).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if int64(page-1) <= count/int64(size) {
		if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
	}
	locale := localize.FromRequest(c.Request)
	for i := range rows {
		rows[i].Title = locale.Record(rows[i].Title)
		rows[i].Error = locale.Record(rows[i].Error)
	}
	response.OK(c, gin.H{"list": rows, "total": count})
}
