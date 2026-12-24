package node

import (
	"context"
	"net/http"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/module/file"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	db           *gorm.DB
	cfg          config.Config
	auth         *auth.Service
	tasks        *task.Manager
	localHandler http.Handler
	files        *file.Module
	pool         *transportPool
	bufPool      *proxyBufferPool
	agentMu      sync.Mutex
	alertMu      sync.Mutex
	alertSender  AlertSender
	alertWake    chan struct{}
	refreshWake  chan struct{}
	summaryMu    sync.RWMutex
	summaryCache map[string]SummarySnapshot
	lastCycleMu  sync.Mutex
	lastCycleAt  time.Time
	localSummary func(context.Context) SummarySnapshot
	replCacheMu  sync.Mutex
	replCache    *replicationOverviewCache
}

func New(db *gorm.DB, cfg config.Config, a *auth.Service) (*Module, error) {
	if db != nil {
		if err := db.AutoMigrate(&NodeGroup{}, &Node{}, &NodeGrant{}); err != nil {
			return nil, err
		}
	}
	return &Module{
		db:           db,
		cfg:          cfg,
		auth:         a,
		pool:         newTransportPool(),
		bufPool:      newProxyBufferPool(),
		alertWake:    make(chan struct{}, 1),
		refreshWake:  make(chan struct{}, 1),
		summaryCache: make(map[string]SummarySnapshot),
	}, nil
}

func (m *Module) SetAlertSender(sender AlertSender) {
	m.alertSender = sender
}

func (m *Module) SetLocalSummary(fn func(context.Context) SummarySnapshot) {
	m.localSummary = fn
}

func (m *Module) SetTasks(t *task.Manager) {
	m.tasks = t
}

func (m *Module) SetFiles(files *file.Module) {
	m.files = files
}

func (m *Module) SetLocalHandler(h http.Handler) {
	m.localHandler = h
}

func (m *Module) Close() {
	if m.pool != nil {
		m.pool.closeAll()
	}
}

func (m *Module) Name() string { return "node" }

func (m *Module) Routes(g *gin.RouterGroup) {
	agent := g.Group("/api/node-agent")
	agent.GET("/config", m.getAgentConfig)
	agent.PUT("/config", m.updateAgentConfig)
	agent.POST("/token/rotate", m.rotateAgentToken)
	agent.GET("/summary", m.agentSummary)
	agent.POST("/exec", m.agentExec)

	nodes := g.Group("/api/nodes")
	nodes.GET("", m.listNodes)
	nodes.POST("", m.createNode)
	nodes.PUT("/:id", m.updateNode)
	nodes.DELETE("/:id", m.deleteNode)
	nodes.POST("/test", m.testNode)
	nodes.POST("/probe", m.probeNodes)
	nodes.POST("/exec", m.batchExec)
	nodes.GET("/grants", m.listGrants)
	nodes.PUT("/grants/:userId", m.saveUserGrants)
	nodes.GET("/alerts/config", m.getAlertConfig)
	nodes.PUT("/alerts/config", m.saveAlertConfig)
	nodes.POST("/alerts/check", m.triggerAlertCheck)
	nodes.GET("/groups", m.listGroups)
	nodes.POST("/groups", m.createGroup)
	nodes.PUT("/groups/:id", m.updateGroup)
	nodes.DELETE("/groups/:id", m.deleteGroup)
	nodes.GET("/replication/overview", m.replicationOverview)
	nodes.POST("/replication/recover", m.replicationOverview)
	nodes.GET("/replication/redis/public-host", m.redisReplicationPublicHost)
	nodes.POST("/replication/redis/migrate-tls", m.migrateRedisTLS)
	nodes.POST("/replication/setup", m.replicationSetup)
	nodes.POST("/replication/action", m.replicationAction)
	nodes.POST("/file-transfer", m.fileTransfer)
}
