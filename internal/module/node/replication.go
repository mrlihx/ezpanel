package node

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/module/database"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

type replicationNodeInstance struct {
	NodeID             string   `json:"nodeId"`
	NodeName           string   `json:"nodeName"`
	Engine             string   `json:"engine"` // "mysql" | "redis"
	InstanceID         string   `json:"instanceId"`
	InstanceName       string   `json:"instanceName"`
	Version            string   `json:"version"`
	Running            bool     `json:"running"`
	Port               int      `json:"port"`
	RemoteAccess       bool     `json:"remoteAccess"`
	SuggestedHost      string   `json:"suggestedHost"`
	PublicHost         string   `json:"publicHost,omitempty"`
	ReplicationTLSPort int      `json:"replicationTlsPort,omitempty"`
	Role               string   `json:"role"` // "primary" | "replica" | "standalone"
	Databases          []string `json:"databases,omitempty"`
	PasswordConfigured *bool    `json:"passwordConfigured,omitempty"`
}

type replicationLinkItem struct {
	Key             string `json:"key"`
	Engine          string `json:"engine"` // "mysql" | "redis"
	ReplicaNodeID   string `json:"replicaNodeId"`
	ReplicaNodeName string `json:"replicaNodeName"`
	ReplicaInstance string `json:"replicaInstance"`
	PrimaryHost     string `json:"primaryHost"`
	PrimaryPort     int    `json:"primaryPort"`
	PrimaryNodeID   string `json:"primaryNodeId,omitempty"`
	PrimaryNodeName string `json:"primaryNodeName,omitempty"`
	Channel         string `json:"channel,omitempty"`
	Healthy         bool   `json:"healthy"`
	Running         bool   `json:"running"`
	LinkStatus      string `json:"linkStatus"`
	Actionable      bool   `json:"actionable"`
	IORunning       string `json:"ioRunning,omitempty"`
	SQLRunning      string `json:"sqlRunning,omitempty"`
	LagSeconds      *int   `json:"lagSeconds,omitempty"`
	LastError       string `json:"lastError,omitempty"`
	LastIOSeconds   *int   `json:"lastIOSeconds,omitempty"`
	sourceUser      string
	createdAt       string
}

type dbInstanceListResp struct {
	List []struct {
		ID                 string `json:"id"`
		Name               string `json:"name"`
		Version            string `json:"version"`
		Running            bool   `json:"running"`
		Port               int    `json:"port"`
		RemoteAccess       bool   `json:"remoteAccess"`
		ReplicationTLSPort int    `json:"replicationTlsPort"`
	} `json:"list"`
}

const replicationOverviewCacheTTL = 30 * time.Second

type replicationStatusIssue struct {
	NodeName string `json:"nodeName"`
	Engine   string `json:"engine"`
	Instance string `json:"instance,omitempty"`
	Message  string `json:"message"`
}

type replicationOverviewCache struct {
	instances  []replicationNodeInstance
	links      []replicationLinkItem
	recoveries []replicationRecovery
	expiresAt  time.Time
}

func (m *Module) invalidateReplicationCache() {
	m.replCacheMu.Lock()
	m.replCache = nil
	m.replCacheMu.Unlock()
}

type mysqlPrimaryPair struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username"`
	CreatedAt string `json:"createdAt"`
}

type mysqlReplResp struct {
	Running   bool   `json:"running"`
	Role      string `json:"role"`
	Databases []struct {
		Name string `json:"name"`
	} `json:"databases"`
	Primary struct {
		Entries  []mysqlPrimaryPair `json:"entries"`
		Replicas []struct {
			Host string `json:"host"`
		} `json:"replicas"`
	} `json:"primary"`
	Replicas []struct {
		ID                  string `json:"id"`
		CreatedAt           string `json:"createdAt"`
		Channel             string `json:"channel"`
		SourceHost          string `json:"sourceHost"`
		SourcePort          int    `json:"sourcePort"`
		SourceUser          string `json:"sourceUser"`
		IORunning           string `json:"ioRunning"`
		SQLRunning          string `json:"sqlRunning"`
		SecondsBehindSource *int   `json:"secondsBehindSource"`
		LastIOError         string `json:"lastIOError"`
		LastSQLError        string `json:"lastSQLError"`
		SyncPhase           string `json:"syncPhase"`
		SyncError           string `json:"syncError"`
	} `json:"replicas"`
}

type redisReplResp struct {
	PasswordConfigured    bool   `json:"passwordConfigured"`
	Running               bool   `json:"running"`
	StateKnown            bool   `json:"stateKnown"`
	StatusError           string `json:"statusError"`
	MasterSyncInProgress  bool   `json:"masterSyncInProgress"`
	Role                  string `json:"role"`
	ConnectedSlaves       int    `json:"connectedSlaves"`
	MasterHost            string `json:"masterHost"`
	MasterPort            int    `json:"masterPort"`
	MasterLinkStatus      string `json:"masterLinkStatus"`
	MasterLastIOSeconds   int    `json:"masterLastIOSeconds"`
	ConfiguredReplicaHost string `json:"configuredReplicaHost"`
	ConfiguredReplicaPort int    `json:"configuredReplicaPort"`
	SlaveReadOnly         bool   `json:"slaveReadOnly"`
	SavedPairingHost      string `json:"savedPairingHost"`
	SavedPairingPort      int    `json:"savedPairingPort"`
	ReplicationTLSHost    string `json:"replicationTlsHost"`
	ReplicationTLSPort    int    `json:"replicationTlsPort"`
}

type replicationTarget struct {
	ID            string
	Name          string
	SuggestedHost string
	Unavailable   string
}

func (m *Module) listTargetNodesForReplication(c *gin.Context) ([]replicationTarget, error) {
	localName := m.suggestedNodeName()
	if localName == "" {
		localName = "本机"
	}
	localHost := strings.TrimSpace(c.Request.Host)
	if h, _, err := net.SplitHostPort(localHost); err == nil && h != "" {
		localHost = h
	}
	out := []replicationTarget{{ID: localNodeID, Name: localName, SuggestedHost: localHost}}

	if m.db == nil {
		return out, nil
	}
	var nodes []Node
	if err := m.db.Order("sort_order ASC, created_at ASC").Find(&nodes).Error; err != nil {
		return nil, err
	}
	for _, n := range nodes {
		unavailable := ""
		if n.LastStatus == statusOffline || n.LastStatus == statusAuthError {
			unavailable = "节点离线或认证失败"
		}
		out = append(out, replicationTarget{
			ID:            n.ID,
			Name:          n.Name,
			SuggestedHost: extractEndpointHost(n.Endpoint),
			Unavailable:   unavailable,
		})
	}
	return out, nil
}

// 节点入口可能经过反代。使用节点自己报告的地址作为复制建议。
func replicationSuggestedIP(engine, endpointHost string, readIPs func() []string) string {
	if addr, err := netip.ParseAddr(endpointHost); err == nil && addr.IsGlobalUnicast() &&
		(engine == "mysql" || pkgmgr.IsRedisReplicationAddress(addr)) {
		return addr.Unmap().String()
	}
	private := map[netip.Addr]bool{}
	for _, raw := range readIPs() {
		addr, err := netip.ParseAddr(raw)
		if err != nil || !addr.IsGlobalUnicast() {
			continue
		}
		addr = addr.Unmap()
		if pkgmgr.IsRedisReplicationAddress(addr) {
			private[addr] = true
		} else if engine == "mysql" {
			// 系统概览把检测到的公网 IP 放在网卡地址之前。
			return addr.String()
		}
	}
	if len(private) == 1 {
		for addr := range private {
			return addr.String()
		}
	}
	return ""
}

func redisSuggestedPublicIP(endpointHost string, readIPs func() []string) string {
	if addr, err := netip.ParseAddr(endpointHost); err == nil && pkgmgr.IsRedisPublicReplicationIP(addr) {
		return addr.Unmap().String()
	}
	for _, raw := range readIPs() {
		if addr, err := netip.ParseAddr(raw); err == nil && pkgmgr.IsRedisPublicReplicationIP(addr) {
			return addr.Unmap().String()
		}
	}
	return ""
}

func (m *Module) replicationNodeIPs(ctx context.Context, nodeID string, authHdr localAuthSnapshot, timeout time.Duration) []string {
	var overview struct {
		IPs []string `json:"ips"`
	}
	if err := m.callNodeJSON(ctx, nodeID, "GET", "/api/sysinfo/overview", nil, authHdr, timeout, &overview); err != nil {
		return nil
	}
	return overview.IPs
}

func (m *Module) redisReplicationPublicHost(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	nodeID := c.DefaultQuery("nodeId", localNodeID)
	if err := m.requireReplicationTransport(nodeID); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	// 手动配对使用节点自报的公网地址，避免把面板反代入口当作主库。
	host := redisSuggestedPublicIP("", func() []string {
		return m.replicationNodeIPs(c.Request.Context(), nodeID, captureLocalAuth(c), 4*time.Second)
	})
	response.OK(c, gin.H{"host": host})
}

func (m *Module) replicationOverview(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	var confirm replicationRecovery
	if c.Request.Method == "POST" {
		if !response.Bind(c, &confirm) {
			return
		}
		if confirm.Key == "" || confirm.TaskID == "" {
			response.FailEvent(c, response.Invalid, "api.replication_select_pending_recovery")
			return
		}
	}
	forceRefresh := c.Request.Method == "POST" || strings.EqualFold(strings.TrimSpace(c.Query("refresh")), "1") ||
		strings.EqualFold(strings.TrimSpace(c.Query("refresh")), "true")
	if !forceRefresh {
		m.replCacheMu.Lock()
		cached := m.replCache
		m.replCacheMu.Unlock()
		if cached != nil && time.Now().Before(cached.expiresAt) {
			response.OK(c, gin.H{
				"instances":  cached.instances,
				"links":      cached.links,
				"issues":     []replicationStatusIssue{},
				"recoveries": cached.recoveries,
			})
			return
		}
	}
	targets, err := m.listTargetNodesForReplication(c)
	if err != nil {
		response.FailError(c, response.Internal, err)
		return
	}
	authHdr := captureLocalAuth(c)
	ctx := c.Request.Context()

	var mu sync.Mutex
	var instances []replicationNodeInstance
	var links []replicationLinkItem
	mysqlPairs := map[[2]string][]mysqlPrimaryPair{}
	redisStates := map[[2]string]redisReplResp{}
	issues := []replicationStatusIssue{}
	addIssue := func(node, engine, instance, message string) {
		mu.Lock()
		issues = append(issues, replicationStatusIssue{NodeName: node, Engine: engine, Instance: instance, Message: message})
		mu.Unlock()
	}

	const perCallTimeout = 4 * time.Second
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for _, target := range targets {
		readIPs := sync.OnceValue(func() []string {
			sem <- struct{}{}
			defer func() { <-sem }()
			return m.replicationNodeIPs(ctx, target.ID, authHdr, perCallTimeout)
		})
		for _, engine := range []string{"mysql", "redis"} {
			wg.Add(1)
			go func(t replicationTarget, engine string) {
				defer wg.Done()
				if t.Unavailable != "" {
					addIssue(t.Name, engine, "", t.Unavailable)
					return
				}
				sem <- struct{}{}
				var list dbInstanceListResp
				err := m.callNodeJSON(ctx, t.ID, "GET", "/api/software/"+engine+"/instances", nil, authHdr, perCallTimeout, &list)
				<-sem
				if err != nil {
					addIssue(t.Name, engine, "", err.Error())
					return
				}
				if len(list.List) == 0 {
					return
				}
				readIPs()
				suggestedIP := replicationSuggestedIP(engine, t.SuggestedHost, readIPs)
				publicIP := ""
				if engine == "redis" {
					publicIP = redisSuggestedPublicIP(t.SuggestedHost, readIPs)
				}
				var instWg sync.WaitGroup
				for _, inst := range list.List {
					instWg.Add(1)
					go func(inst struct {
						ID                 string `json:"id"`
						Name               string `json:"name"`
						Version            string `json:"version"`
						Running            bool   `json:"running"`
						Port               int    `json:"port"`
						RemoteAccess       bool   `json:"remoteAccess"`
						ReplicationTLSPort int    `json:"replicationTlsPort"`
					}) {
						defer instWg.Done()
						sem <- struct{}{}
						defer func() { <-sem }()

						item := replicationNodeInstance{
							NodeID:             t.ID,
							NodeName:           t.Name,
							Engine:             engine,
							InstanceID:         inst.ID,
							InstanceName:       inst.Name,
							Version:            inst.Version,
							Running:            inst.Running,
							Port:               inst.Port,
							RemoteAccess:       inst.RemoteAccess,
							SuggestedHost:      suggestedIP,
							PublicHost:         publicIP,
							ReplicationTLSPort: inst.ReplicationTLSPort,
							Role:               "unknown",
						}
						if engine == "mysql" {
							var st mysqlReplResp
							if err := m.callNodeJSON(ctx, t.ID, "GET", "/api/db/instances/mysql/"+url.PathEscape(inst.ID)+"/replication", nil, authHdr, perCallTimeout, &st); err == nil {
								mu.Lock()
								mysqlPairs[[2]string{t.ID, inst.ID}] = st.Primary.Entries
								mu.Unlock()
								if inst.Running {
									item.Role = "standalone"
								}
								for _, d := range st.Databases {
									if d.Name != "" {
										item.Databases = append(item.Databases, d.Name)
									}
								}
								if len(st.Replicas) > 0 {
									item.Role = "replica"
								} else if len(st.Primary.Replicas) > 0 || st.Role == "primary" || st.Role == "primary_and_replica" || st.Role == "both" {
									item.Role = "primary"
								}
								for _, ch := range st.Replicas {
									if ch.SourceHost == "" {
										continue
									}
									healthy := strings.EqualFold(ch.IORunning, "Yes") && strings.EqualFold(ch.SQLRunning, "Yes")
									running := strings.EqualFold(ch.IORunning, "Yes") || strings.EqualFold(ch.IORunning, "Connecting") || strings.EqualFold(ch.SQLRunning, "Yes")
									linkStatus := "down"
									if healthy {
										linkStatus = "up"
									} else if !inst.Running {
										linkStatus = "stopped"
									} else if !running {
										linkStatus = "paused"
									}
									if ch.SyncPhase == "cloning" {
										linkStatus = "syncing"
										healthy = false
									}
									errMsg := strings.TrimSpace(strings.Join([]string{ch.SyncError, ch.LastIOError}, " "))
									if ch.LastSQLError != "" {
										if errMsg != "" {
											errMsg += " | "
										}
										errMsg += strings.TrimSpace(ch.LastSQLError)
									}
									mu.Lock()
									links = append(links, replicationLinkItem{
										Key:             fmt.Sprintf("mysql:%s:%s:%s", t.ID, inst.ID, ch.Channel),
										Engine:          "mysql",
										ReplicaNodeID:   t.ID,
										ReplicaNodeName: t.Name,
										ReplicaInstance: inst.ID,
										PrimaryHost:     ch.SourceHost,
										PrimaryPort:     ch.SourcePort,
										Channel:         ch.Channel,
										sourceUser:      ch.SourceUser,
										createdAt:       ch.CreatedAt,
										Healthy:         healthy,
										Running:         running,
										LinkStatus:      linkStatus,
										IORunning:       ch.IORunning,
										SQLRunning:      ch.SQLRunning,
										LagSeconds:      ch.SecondsBehindSource,
										LastError:       errMsg,
									})
									mu.Unlock()
								}
							} else {
								addIssue(t.Name, engine, inst.ID, err.Error())
							}
						} else if engine == "redis" {
							var st redisReplResp
							if err := m.callNodeJSON(ctx, t.ID, "GET", "/api/db/instances/redis/"+url.PathEscape(inst.ID)+"/replication", nil, authHdr, perCallTimeout, &st); err == nil {
								mu.Lock()
								redisStates[[2]string{t.ID, inst.ID}] = st
								mu.Unlock()
								pwCfg := st.PasswordConfigured
								item.PasswordConfigured = &pwCfg
								if st.StateKnown {
									item.Role = "standalone"
								}
								if st.StatusError != "" {
									addIssue(t.Name, engine, inst.ID, st.StatusError)
								}
								if st.Role == "slave" || !st.StateKnown && st.ConfiguredReplicaHost != "" {
									item.Role = "replica"
									host, port := st.ConfiguredReplicaHost, st.ConfiguredReplicaPort
									if host == "" {
										host, port = st.MasterHost, st.MasterPort
									}
									healthy := st.StateKnown && st.MasterLinkStatus == "up" && !st.MasterSyncInProgress
									linkStatus := st.MasterLinkStatus
									if !st.Running {
										linkStatus = "stopped"
									} else if !st.StateKnown {
										linkStatus = "unknown"
									} else if st.MasterSyncInProgress {
										linkStatus = "syncing"
									}
									var lastIO *int
									if st.StateKnown && st.MasterLastIOSeconds >= 0 {
										lastIO = &st.MasterLastIOSeconds
									}
									mu.Lock()
									links = append(links, replicationLinkItem{
										Key:             fmt.Sprintf("redis:%s:%s", t.ID, inst.ID),
										Engine:          "redis",
										ReplicaNodeID:   t.ID,
										ReplicaNodeName: t.Name,
										ReplicaInstance: inst.ID,
										PrimaryHost:     host,
										PrimaryPort:     port,
										Healthy:         healthy,
										Running:         inst.Running,
										LinkStatus:      linkStatus,
										LastIOSeconds:   lastIO,
										LastError:       st.StatusError,
									})
									mu.Unlock()
								} else if st.ConnectedSlaves > 0 {
									item.Role = "primary"
								}
							} else {
								addIssue(t.Name, engine, inst.ID, err.Error())
							}
						}
						mu.Lock()
						instances = append(instances, item)
						mu.Unlock()
					}(inst)
				}
				instWg.Wait()
			}(target, engine)
		}
	}
	wg.Wait()

	nodeNames := map[string]string{}
	for _, target := range targets {
		nodeNames[target.ID] = target.Name
	}
	links, recoveries, err := m.reconcileReplicationLinks(ctx, links, nodeNames, mysqlPairs, redisStates, confirm)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if c.Request.Method == "POST" {
		m.invalidateReplicationCache()
		response.OK(c, nil)
		return
	}

	sort.Slice(instances, func(i, j int) bool {
		if instances[i].NodeID != instances[j].NodeID {
			if instances[i].NodeID == localNodeID {
				return true
			}
			if instances[j].NodeID == localNodeID {
				return false
			}
			return instances[i].NodeName < instances[j].NodeName
		}
		if instances[i].Engine != instances[j].Engine {
			return instances[i].Engine < instances[j].Engine
		}
		return instances[i].InstanceID < instances[j].InstanceID
	})
	sort.Slice(links, func(i, j int) bool {
		return links[i].Key < links[j].Key
	})

	if instances == nil {
		instances = []replicationNodeInstance{}
	}
	if links == nil {
		links = []replicationLinkItem{}
	}
	sort.Slice(issues, func(i, j int) bool {
		a, b := issues[i], issues[j]
		return a.NodeName+a.Engine+a.Instance < b.NodeName+b.Engine+b.Instance
	})
	if ctx.Err() == nil {
		m.replCacheMu.Lock()
		m.replCache = nil
		if len(issues) == 0 {
			m.replCache = &replicationOverviewCache{instances: instances, links: links, recoveries: recoveries, expiresAt: time.Now().Add(replicationOverviewCacheTTL)}
		}
		m.replCacheMu.Unlock()
	}
	response.OK(c, gin.H{"instances": instances, "links": links, "issues": issues, "recoveries": recoveries})
}

func (m *Module) replicationSetup(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	if m.tasks == nil {
		response.Fail(c, response.Internal, "task manager unavailable")
		return
	}
	var in struct {
		Engine                string   `json:"engine"`
		Name                  string   `json:"name"`
		PrimaryNodeID         string   `json:"primaryNodeId"`
		PrimaryInstance       string   `json:"primaryInstance"`
		PrimaryHost           string   `json:"primaryHost"`
		PrimaryPort           int      `json:"primaryPort"`
		EnableRemoteAccess    bool     `json:"enableRemoteAccess"`
		AutoFirewallWhitelist bool     `json:"autoFirewallWhitelist"`
		PublicTLS             bool     `json:"publicTLS"`
		Databases             []string `json:"databases"`
		SyncExistingData      *bool    `json:"syncExistingData"`
		ReadOnly              *bool    `json:"readOnly"`
		ReplaceData           bool     `json:"replaceData"`
		Replicas              []struct {
			NodeID   string `json:"nodeId"`
			Instance string `json:"instance"`
			Host     string `json:"host,omitempty"`
		} `json:"replicas"`
	}
	if !response.Bind(c, &in) {
		return
	}
	engine := strings.ToLower(strings.TrimSpace(in.Engine))
	if engine != "mysql" && engine != "redis" {
		response.Fail(c, response.Invalid, "仅支持 mysql 或 redis 主从复制")
		return
	}
	in.PrimaryHost = strings.TrimSpace(in.PrimaryHost)
	if strings.TrimSpace(in.PrimaryNodeID) == "" || strings.TrimSpace(in.PrimaryInstance) == "" || strings.TrimSpace(in.PrimaryHost) == "" {
		response.Fail(c, response.Invalid, "请完整填写主库节点、实例与可达地址")
		return
	}
	if engine == "redis" {
		ip, ipErr := netip.ParseAddr(in.PrimaryHost)
		if in.PublicTLS && (ipErr != nil || !pkgmgr.IsRedisPublicReplicationIP(ip)) {
			response.Fail(c, response.Invalid, "公网 Redis TLS 复制需要填写主库公网 IPv4")
			return
		}
		if !in.PublicTLS && ipErr == nil && !pkgmgr.IsRedisReplicationAddress(ip) {
			response.Fail(c, response.Invalid, "公网 Redis 复制请启用 TLS")
			return
		}
	}
	if len(in.Replicas) == 0 {
		response.Fail(c, response.Invalid, "请至少选择一个从库实例")
		return
	}
	seen := map[[2]string]bool{}
	for _, r := range in.Replicas {
		key := [2]string{r.NodeID, r.Instance}
		if strings.TrimSpace(r.NodeID) == "" || strings.TrimSpace(r.Instance) == "" || seen[key] {
			response.Fail(c, response.Invalid, "从库实例不能为空或重复")
			return
		}
		if r.NodeID == in.PrimaryNodeID && r.Instance == in.PrimaryInstance {
			response.Fail(c, response.Invalid, "主库与从库不能是同一节点的同一实例")
			return
		}
		seen[key] = true
	}

	session := auth.Current(c)
	authHdr := captureLocalAuth(c)
	replicaIDs := make([]string, 0, len(in.Replicas))
	for _, replica := range in.Replicas {
		replicaIDs = append(replicaIDs, replica.NodeID)
	}
	if err := m.requireReplicationTransport(append([]string{in.PrimaryNodeID}, replicaIDs...)...); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if engine == "redis" {
		if in.PublicTLS {
			ids := append([]string{in.PrimaryNodeID}, replicaIDs...)
			if err := m.requireNodeCapabilities(c.Request.Context(), ids, nodeCapabilityRedisPublicTLS, "Redis 公网 TLS 复制", authHdr); err != nil {
				response.FailError(c, response.Invalid, err)
				return
			}
		} else {
			if err := m.requireNodeCapabilities(c.Request.Context(), []string{in.PrimaryNodeID}, nodeCapabilityRedisReplication, "Redis 主库复制", authHdr); err != nil {
				response.FailError(c, response.Invalid, err)
				return
			}
			if err := m.requireNodeCapabilities(c.Request.Context(), replicaIDs, nodeCapabilityRedisJoinPreflight, "Redis 从库预检", authHdr); err != nil {
				response.FailError(c, response.Invalid, err)
				return
			}
		}
	}
	readOnly := true
	if in.ReadOnly != nil {
		readOnly = *in.ReadOnly
	}
	if engine == "mysql" && len(in.Replicas) == 1 &&
		in.Replicas[0].NodeID != in.PrimaryNodeID && strings.TrimSpace(in.Replicas[0].Host) == "" {
		replica := &in.Replicas[0]
		replica.Host = replicationSuggestedIP("mysql", "", func() []string {
			return m.replicationNodeIPs(c.Request.Context(), replica.NodeID, authHdr, 4*time.Second)
		})
		if replica.Host == "" {
			response.Fail(c, response.Invalid, "请填写从库连接主库时使用的出口 IP")
			return
		}
	}
	if engine == "redis" && !in.ReplaceData && !readOnly {
		response.Fail(c, response.Invalid, "保留从库数据时请以只读模式接入，完成初始同步后再开放写入")
		return
	}
	syncExistingData := true
	if in.SyncExistingData != nil {
		syncExistingData = *in.SyncExistingData
	}
	groupName := strings.TrimSpace(in.Name)
	targetDesc := fmt.Sprintf("%s %s/%s -> %d replica(s)", strings.ToUpper(engine), in.PrimaryNodeID, in.PrimaryInstance, len(in.Replicas))
	if groupName != "" {
		targetDesc = fmt.Sprintf("%s [%s] %s/%s -> %d replica(s)", strings.ToUpper(engine), groupName, in.PrimaryNodeID, in.PrimaryInstance, len(in.Replicas))
	}

	taskID, err := m.tasks.Submit(task.Meta{
		Module:   "node",
		Action:   "replication_setup",
		Target:   targetDesc,
		Username: session.User.Username,
		IP:       c.ClientIP(),
	}, func(ctx context.Context, log *task.Log) (_ any, runErr error) {
		defer func() {
			if runErr != nil {
				log.Error(runErr)
			}
		}()
		log.Line(fmt.Sprintf("开始编排 %s 主从复制：主库 [%s/%s] (%s:%d) -> %d 个从库",
			strings.ToUpper(engine), in.PrimaryNodeID, in.PrimaryInstance, in.PrimaryHost, in.PrimaryPort, len(in.Replicas)))

		defer m.invalidateReplicationCache()
		var token string
		var tracksReplicas bool
		var mysqlPairID string
		var mysqlPairUser string
		mysqlPairStillNeeded := false
		var primaryPort int
		var primaryHost string
		var redisRefs []string
		var previousRedisBindings []replicationBinding
		if engine == "redis" {
			var peers []string
			redisRefs = make([]string, len(in.Replicas))
			previousRedisBindings = make([]replicationBinding, len(in.Replicas))
			pairRefs := map[string]string{}
			for i, rep := range in.Replicas {
				first := len(peers)
				if in.PublicTLS {
					peer, err := netip.ParseAddr(strings.TrimSpace(rep.Host))
					if err != nil || !pkgmgr.IsRedisPublicReplicationIP(peer) {
						return nil, fmt.Errorf("请填写从库 %s/%s 的公网出口 IPv4", rep.NodeID, rep.Instance)
					}
					peers = append(peers, peer.Unmap().String())
				} else if in.AutoFirewallWhitelist {
					host := strings.TrimSpace(rep.Host)
					if host == "" && rep.NodeID != localNodeID {
						if row, _, err := m.loadRemoteNode(rep.NodeID); err == nil {
							host = extractEndpointHost(row.Endpoint)
						}
					}
					lookup, cancel := context.WithTimeout(ctx, 4*time.Second)
					addresses, _ := net.DefaultResolver.LookupNetIP(lookup, "ip", host)
					cancel()
					var private []string
					for _, addr := range addresses {
						a := addr.Unmap()
						if pkgmgr.IsRedisReplicationAddress(a) {
							private = append(private, a.String())
						}
					}
					if len(private) == 0 {
						return nil, fmt.Errorf("请为从库 %s/%s 填写可达的私网或 VPN 出口 IP", rep.NodeID, rep.Instance)
					}
					peers = append(peers, private...)
				}
				saved, err := m.loadReplicationBinding(ctx, replicationBindingKey("redis", rep.NodeID, rep.Instance, ""))
				if err != nil {
					return nil, err
				}
				previousRedisBindings[i] = saved
				ref := saved.PairRef
				if ref == "" || saved.PrimaryNode != in.PrimaryNodeID || saved.PrimaryInstance != in.PrimaryInstance || saved.PublicTLS != in.PublicTLS {
					ref = store.ID()
				}
				redisRefs[i] = ref
				pairRefs[ref] = strings.Join(peers[first:], " ")
				log.Line(fmt.Sprintf("检查 Redis 从库 %s/%s 和主库地址", rep.NodeID, rep.Instance))
				if err := m.callNodeJSON(ctx, rep.NodeID, "POST",
					"/api/db/instances/redis/"+url.PathEscape(rep.Instance)+"/replication/check-join",
					map[string]any{"replaceData": in.ReplaceData, "readOnly": readOnly,
						"host": in.PrimaryHost, "port": in.PrimaryPort, "publicTLS": in.PublicTLS}, authHdr, 15*time.Second, nil); err != nil {
					return nil, fmt.Errorf("从库 %s/%s 预检失败: %w", rep.NodeID, rep.Instance, err)
				}
			}
			log.Line("在 Redis 主库配置复制账号和所选白名单")
			var pairRes struct {
				Token          string `json:"token"`
				Host           string `json:"host"`
				Port           int    `json:"port"`
				TracksReplicas bool   `json:"tracksReplicas"`
			}
			err := m.callNodeJSON(ctx, in.PrimaryNodeID, "POST",
				"/api/db/instances/redis/"+url.PathEscape(in.PrimaryInstance)+"/replication/pair",
				map[string]any{"host": in.PrimaryHost, "port": in.PrimaryPort,
					"enableRemoteAccess": in.EnableRemoteAccess && !in.PublicTLS, "replicaIps": peers, "replicaRefs": pairRefs, "publicTLS": in.PublicTLS}, authHdr, 2*time.Minute, &pairRes)
			if err != nil {
				return nil, fmt.Errorf("主库生成配对码失败: %w", err)
			}
			token = pairRes.Token
			primaryHost, primaryPort, tracksReplicas = pairRes.Host, pairRes.Port, pairRes.TracksReplicas
			log.Secrets(token)
			log.Line(fmt.Sprintf("Redis 主库配对码已生成（%s:%d）", pairRes.Host, pairRes.Port))

		} else {
			allowedHost := ""
			if len(in.Replicas) == 1 && in.Replicas[0].NodeID != in.PrimaryNodeID {
				allowedHost = strings.TrimSpace(in.Replicas[0].Host)
			}
			if allowedHost != "" {
				log.Line(fmt.Sprintf("步骤 1/2：在主库生成 MySQL 配对令牌（自动配置 binlog / TLS / 复制账号，并设置从库白名单 IP: %s）...", allowedHost))
			} else {
				log.Line("步骤 1/2：在主库生成 MySQL 配对令牌（自动配置 binlog / TLS / 复制账号）...")
			}
			var pairRes struct {
				Token string `json:"token"`
				Host  string `json:"host"`
				Port  int    `json:"port"`
				Entry struct {
					ID       string `json:"id"`
					Username string `json:"username"`
				} `json:"entry"`
			}
			pairPayload := map[string]any{
				"name":               fmt.Sprintf("node-%s", in.PrimaryNodeID),
				"host":               in.PrimaryHost,
				"port":               in.PrimaryPort,
				"databases":          in.Databases,
				"enableRemoteAccess": in.EnableRemoteAccess,
			}
			if allowedHost != "" {
				pairPayload["allowedHost"] = allowedHost
			}
			err := m.callNodeJSON(ctx, in.PrimaryNodeID, "POST",
				"/api/db/instances/mysql/"+url.PathEscape(in.PrimaryInstance)+"/replication/pair/create",
				pairPayload, authHdr, 60*time.Second, &pairRes)
			if err != nil {
				return nil, fmt.Errorf("主库生成 MySQL 配对令牌失败: %w", err)
			}
			token, err = database.NormalizeMySQLPairingToken(pairRes.Token)
			if err != nil {
				return nil, fmt.Errorf("主库生成的 MySQL 配对令牌无效: %w", err)
			}
			primaryHost, primaryPort, mysqlPairID = pairRes.Host, pairRes.Port, pairRes.Entry.ID
			mysqlPairUser = pairRes.Entry.Username
			log.Secrets(token)
			log.Line(fmt.Sprintf("主库 MySQL 配对令牌生成成功（%s:%d）", pairRes.Host, pairRes.Port))
		}

		log.Line("步骤 2/2：依次将从库接入主从复制...")
		batch := task.BatchResult{}
		for idx, rep := range in.Replicas {
			targetLabel := fmt.Sprintf("%s/%s", rep.NodeID, rep.Instance)
			log.Line(fmt.Sprintf("[%d/%d] 正在接入从库 %s ...", idx+1, len(in.Replicas), targetLabel))
			var joinErr error
			var bindingErr error
			channel := ""
			mysqlMerged := false
			var redisSource redisReplResp
			if engine == "redis" {
				endpoint := "/api/db/instances/redis/" + url.PathEscape(rep.Instance) + "/replication"
				joinErr = m.callNodeJSON(ctx, rep.NodeID, "POST", endpoint+"/join",
					map[string]any{"token": token, "readOnly": readOnly, "replaceData": in.ReplaceData},
					authHdr, 45*time.Second, &redisSource)
				binding := replicationBinding{PrimaryNode: in.PrimaryNodeID, PrimaryInstance: in.PrimaryInstance, PrimaryHost: primaryHost, PrimaryPort: primaryPort, PublicTLS: in.PublicTLS}
				if tracksReplicas {
					binding.PairRef = redisRefs[idx]
				}
				previous := previousRedisBindings[idx]
				configured := joinErr == nil
				if !configured {
					if err := m.callNodeJSON(ctx, rep.NodeID, "GET", endpoint, nil, authHdr, 10*time.Second, &redisSource); err == nil {
						configured = redisSource.ConfiguredReplicaHost == primaryHost && redisSource.ConfiguredReplicaPort == primaryPort
						if !configured && tracksReplicas && previous.PairRef != binding.PairRef {
							_, err = m.removeRedisPrimaryBinding(ctx, binding, authHdr)
							joinErr = errors.Join(joinErr, err)
						}
					}
				}
				if configured {
					saveErr := m.saveReplicationBinding(ctx, engine, rep.NodeID, rep.Instance, "", binding)
					joinErr = errors.Join(joinErr, saveErr)
					if saveErr == nil && tracksReplicas && previous.PairRef != "" && previous.PairRef != binding.PairRef {
						_, cleanupErr := m.removeRedisPrimaryBinding(ctx, previous, authHdr)
						joinErr = errors.Join(joinErr, cleanupErr)
					}
				}
				if joinErr == nil && !redisSource.Running {
					joinErr = errors.New("配置已保存，从库停止中，启动后才会同步")
				}
			} else {
				var applied struct {
					Channel string        `json:"channel"`
					Merged  bool          `json:"merged"`
					State   mysqlReplResp `json:"state"`
				}
				replicaPath := "/api/db/instances/mysql/" + url.PathEscape(rep.Instance) + "/replication"
				joinErr = m.callNodeJSON(ctx, rep.NodeID, "POST",
					replicaPath+"/pair/apply",
					map[string]any{"name": groupName, "token": token, "syncExistingData": syncExistingData, "readOnly": readOnly},
					authHdr, 5*time.Minute, &applied)
				channel = applied.Channel
				mysqlMerged = applied.Merged
				if joinErr == nil && !mysqlMerged {
					if mysqlPairID == "" || mysqlPairUser == "" {
						bindingErr = errors.New("从库已接入，但主库未返回配对记录或复制账号，无法登记编排")
					} else {
						mysqlPairStillNeeded = true
						binding := replicationBinding{PrimaryNode: in.PrimaryNodeID, PrimaryInstance: in.PrimaryInstance, PrimaryHost: primaryHost, PrimaryPort: primaryPort, PairRef: mysqlPairID, SourceUser: mysqlPairUser}
						bindingErr = m.saveReplicationBinding(ctx, engine, rep.NodeID, rep.Instance, channel, binding)
					}
				} else if joinErr == nil && mysqlMerged {
					bindingErr = errors.New("从库已合并配置，但未返回现有通道的复制账号，无法登记编排")
					for _, replica := range applied.State.Replicas {
						if replica.Channel == channel && replica.SourceUser != "" {
							binding := replicationBinding{PrimaryNode: in.PrimaryNodeID, PrimaryInstance: in.PrimaryInstance,
								PrimaryHost: replica.SourceHost, PrimaryPort: replica.SourcePort}
							bindingErr = m.bindMergedMySQLReplica(ctx, rep.NodeID, rep.Instance, channel, replica.SourceUser, binding, authHdr)
							break
						}
					}
				} else if joinErr != nil && mysqlPairID != "" {
					// 接入报错时先确认从库是否已经登记本次账号，避免提前撤销。
					var state mysqlReplResp
					checkErr := m.callNodeJSON(ctx, rep.NodeID, "GET", replicaPath, nil, authHdr, 10*time.Second, &state)
					mysqlPairStillNeeded = mysqlPairStillNeeded || checkErr != nil || mysqlPairUser == ""
					for _, item := range state.Replicas {
						if item.SourceUser == mysqlPairUser && mysqlPairUser != "" {
							mysqlPairStillNeeded = true
							binding := replicationBinding{PrimaryNode: in.PrimaryNodeID, PrimaryInstance: in.PrimaryInstance, PrimaryHost: primaryHost, PrimaryPort: primaryPort, PairRef: mysqlPairID, SourceUser: mysqlPairUser}
							joinErr = errors.Join(joinErr, m.saveReplicationBinding(ctx, engine, rep.NodeID, rep.Instance, item.Channel, binding))
							break
						}
					}
				}
			}
			if joinErr == nil {
				log.Line(fmt.Sprintf("  已提交 %s 的复制配置，等待链路和初始同步", targetLabel))
				joinErr = m.waitReplicationReady(ctx, rep.NodeID, engine, rep.Instance, channel, redisSource, authHdr)
				mysqlPairStillNeeded = mysqlPairStillNeeded || mysqlMerged && errors.Is(joinErr, errReplicationPending)
			}
			joinErr = errors.Join(joinErr, bindingErr)
			if joinErr != nil {
				log.Line(fmt.Sprintf("  ✗ 从库 %s 接入失败: %v", targetLabel, joinErr))
				batch.FailedCount++
				batch.Results = append(batch.Results, task.ItemResult{Target: targetLabel, Code: response.System, Msg: joinErr.Error()})
			} else {
				batch.SuccessCount++
				batch.Results = append(batch.Results, task.ItemResult{Target: targetLabel, Code: 0, Msg: "ok"})
			}
		}
		if mysqlPairID != "" && !mysqlPairStillNeeded {
			endpoint := "/api/db/instances/mysql/" + url.PathEscape(in.PrimaryInstance) + "/replication/pair/" + url.PathEscape(mysqlPairID)
			if err := m.callNodeJSON(ctx, in.PrimaryNodeID, "DELETE", endpoint, nil, authHdr, 60*time.Second, nil); err != nil {
				return batch, fmt.Errorf("未使用的 MySQL 配对回收失败: %w", err)
			}
		}
		log.Line(fmt.Sprintf("主从编排完成：成功 %d 个，失败 %d 个", batch.SuccessCount, batch.FailedCount))
		if batch.FailedCount > 0 {
			return batch, fmt.Errorf("部分从库接入失败（成功 %d / 失败 %d）", batch.SuccessCount, batch.FailedCount)
		}
		return batch, nil
	})
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"taskId": taskID})
}

func (m *Module) requireReplicationTransport(ids ...string) error {
	for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
		if id == localNodeID {
			continue
		}
		target, _, err := m.loadRemoteNode(id)
		if err != nil {
			return err
		}
		if err := validateReplicationTransport(target); err != nil {
			return err
		}
	}
	return nil
}

func validateReplicationTransport(target Node) error {
	endpoint, err := url.Parse(target.Endpoint)
	if err != nil || !strings.EqualFold(endpoint.Scheme, "https") ||
		(target.TLSMode != TLSModeSystem && target.TLSMode != TLSModePin) {
		return fmt.Errorf("节点「%s」须使用校验证书或指纹的 HTTPS 面板连接，才能传输复制凭据", target.Name)
	}
	return nil
}

func replicationRPCRequiresTLS(method, path string) bool {
	return isMySQLReplicationPath(path) ||
		strings.HasPrefix(path, "/api/db/instances/redis/") && strings.Contains(path, "/replication") && method != "GET"
}

func isMySQLReplicationPath(path string) bool {
	return strings.HasPrefix(path, "/api/db/instances/mysql/") && strings.Contains(path, "/replication")
}

var errReplicationPending = errors.New("复制配置已提交，等待链路和初始同步超时，请在复制总览查看实际进度")

func (m *Module) waitReplicationReady(parent context.Context, nodeID, engine, instance, channel string, source redisReplResp, authHdr localAuthSnapshot) error {
	timeout := 5 * time.Minute
	if engine == "mysql" {
		timeout = 31 * time.Minute
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	endpoint := "/api/db/instances/" + engine + "/" + url.PathEscape(instance) + "/replication"
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if engine == "redis" {
			var status redisReplResp
			if err := m.callNodeJSON(ctx, nodeID, "GET", endpoint, nil, authHdr, 10*time.Second, &status); err == nil {
				if status.StateKnown && status.MasterLinkStatus == "up" && !status.MasterSyncInProgress &&
					status.MasterHost == source.ConfiguredReplicaHost && status.MasterPort == source.ConfiguredReplicaPort {
					return nil
				}
			}
		} else {
			var status mysqlReplResp
			if err := m.callNodeJSON(ctx, nodeID, "GET", endpoint, nil, authHdr, 10*time.Second, &status); err == nil {
				for _, replica := range status.Replicas {
					if replica.Channel != channel {
						continue
					}
					if replica.SyncError != "" {
						return errors.New(replica.SyncError)
					}
					if replica.SyncPhase != "cloning" && strings.EqualFold(replica.IORunning, "Yes") && strings.EqualFold(replica.SQLRunning, "Yes") {
						return nil
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return errReplicationPending
		case <-ticker.C:
		}
	}
}

func (m *Module) replicationAction(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	var in struct {
		Engine        string `json:"engine"`
		NodeID        string `json:"nodeId"`
		Instance      string `json:"instance"`
		Action        string `json:"action"`
		Channel       string `json:"channel"`
		PrimaryNodeID string `json:"primaryNodeId"`
		Managed       bool   `json:"managed"`
	}
	if !response.Bind(c, &in) {
		return
	}
	authHdr := captureLocalAuth(c)
	ctx := c.Request.Context()
	engine := strings.ToLower(strings.TrimSpace(in.Engine))
	if engine != "mysql" && engine != "redis" {
		response.Fail(c, response.Invalid, "不支持的数据库引擎")
		return
	}
	if in.NodeID == "" || in.Instance == "" {
		response.Fail(c, response.Invalid, "请选择从库节点和实例")
		return
	}
	if err := m.requireReplicationTransport(in.NodeID); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	managed := in.Managed || in.PrimaryNodeID != ""
	exactMySQLControl := in.NodeID == localNodeID
	if engine == "mysql" && in.NodeID != localNodeID && (in.Channel == "" || managed) {
		var summary SummarySnapshot
		if err := m.callNodeJSON(ctx, in.NodeID, "GET", "/api/node-agent/summary", nil, authHdr, 5*time.Second, &summary); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		if in.Channel == "" && !slices.Contains(summary.Capabilities, nodeCapabilityMySQLScopedControl) {
			response.Fail(c, response.Invalid, "请先升级从库面板，再操作 MySQL 默认复制通道")
			return
		}
		// 旧节点严格校验 JSON，只能接收原有的操作和通道字段。
		exactMySQLControl = slices.Contains(summary.Capabilities, nodeCapabilityMySQLExactControl)
	}
	defer m.invalidateReplicationCache()
	switch {
	case in.Action == "delete", engine == "mysql" && in.Action == "reset", engine == "redis" && in.Action == "promote":
		skipped, err := m.deleteReplicationLink(ctx, engine, in.NodeID, in.Instance, in.Channel, managed, exactMySQLControl, authHdr)
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		response.OK(c, gin.H{"cleanupSkipped": skipped})
	case engine == "mysql" && (in.Action == "start" || in.Action == "stop"):
		payload := map[string]any{"action": in.Action, "channel": in.Channel}
		if managed {
			binding, err := m.loadReplicationBinding(ctx, replicationBindingKey(engine, in.NodeID, in.Instance, in.Channel))
			verified := false
			if err == nil && !binding.Deleted && binding.SourceUser != "" && binding.PrimaryNode != "" {
				var state mysqlReplResp
				path := "/api/db/instances/mysql/" + url.PathEscape(in.Instance) + "/replication"
				err = m.callNodeJSON(ctx, in.NodeID, "GET", path, nil, authHdr, 10*time.Second, &state)
				if err == nil && !exactMySQLControl && state.hasChannelAlias(in.Channel) {
					err = errLegacyMySQLChannelAlias
				}
				if err == nil {
					for _, source := range state.Replicas {
						if state.Running && source.Channel == in.Channel && binding.matchesSource(source.SourceHost, source.SourcePort) &&
							source.SourceUser == binding.SourceUser {
							verified = true
							if exactMySQLControl {
								payload = mysqlReplicationActionPayload(in.Action, in.Channel, source.SourceHost, source.SourcePort, source.SourceUser)
							}
							break
						}
					}
				}
			}
			if err != nil {
				response.FailError(c, response.System, err)
				return
			}
			if !verified {
				response.Fail(c, response.Invalid, "无法确认 MySQL 通道的复制来源和账号，请刷新后核对实例设置")
				return
			}
		}
		var out mysqlReplResp
		if err := m.callNodeJSON(ctx, in.NodeID, "POST",
			"/api/db/instances/mysql/"+url.PathEscape(in.Instance)+"/replication/action",
			payload, authHdr, 30*time.Second, &out); err != nil {
			response.FailError(c, response.System, err)
			return
		}
		response.OK(c, out)
	default:
		response.Fail(c, response.Invalid, "不支持的复制操作")
	}
}

var errLegacyMySQLChannelAlias = errors.New("MySQL 通道名称与另一通道的记录 ID 冲突，请先升级从库面板")

func (state mysqlReplResp) hasChannelAlias(channel string) bool {
	for _, source := range state.Replicas {
		if channel != "" && source.Channel != channel && source.ID == channel {
			return true
		}
	}
	return false
}

func mysqlReplicationActionPayload(action, channel, host string, port int, user string) map[string]any {
	return map[string]any{"action": action, "channel": channel, "expectedSourceHost": host,
		"expectedSourcePort": port, "expectedSourceUser": user}
}
