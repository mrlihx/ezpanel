package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

type redisTLSReplica struct {
	nodeID   string
	instance string
	binding  replicationBinding
	state    redisReplResp
}

func (m *Module) migrateRedisTLS(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	if m.tasks == nil {
		response.Fail(c, response.Internal, "task manager unavailable")
		return
	}
	var in struct {
		NodeID      string `json:"nodeId"`
		Instance    string `json:"instance"`
		CurrentHost string `json:"currentHost"`
		Host        string `json:"host"`
		ReplaceData bool   `json:"replaceData"`
	}
	if !response.Bind(c, &in) {
		return
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(in.Host))
	if err != nil || !pkgmgr.IsRedisPublicReplicationIP(addr) || in.NodeID == "" || in.Instance == "" || in.CurrentHost == "" || !in.ReplaceData {
		response.FailEvent(c, response.Invalid, "api.redis_tls_migration_invalid_input")
		return
	}
	host := addr.Unmap().String()
	authHdr := captureLocalAuth(c)
	target := in.NodeID + "/" + in.Instance
	id, err := m.tasks.Submit(task.Meta{
		Module: "node", Action: "redis_tls_migration", Target: target, LockKey: "node.redis-tls:" + target,
		Username: auth.Current(c).User.Username, IP: c.ClientIP(),
	}, func(ctx context.Context, log *task.Log) (any, error) {
		return m.runRedisTLSMigration(ctx, log, in.NodeID, in.Instance, in.CurrentHost, host, authHdr)
	})
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"taskId": id})
}

func (m *Module) runRedisTLSMigration(ctx context.Context, log *task.Log, nodeID, instance, currentHost, host string, authHdr localAuthSnapshot) (any, error) {
	defer m.invalidateReplicationCache()
	prefix := replicationBindingPrefix + "redis:"
	var saved []store.Setting
	if err := m.db.WithContext(ctx).Where("key LIKE ?", prefix+"%").Order("key").Find(&saved).Error; err != nil {
		return nil, err
	}
	ids := []string{nodeID}
	var replicas []redisTLSReplica
	for _, row := range saved {
		var binding replicationBinding
		if err := json.Unmarshal([]byte(row.Value), &binding); err != nil {
			return nil, err
		}
		if binding.Deleted || !binding.PublicTLS || binding.PrimaryNode != nodeID || binding.PrimaryInstance != instance {
			continue
		}
		replicaNode, rest, _ := strings.Cut(strings.TrimPrefix(row.Key, prefix), ":")
		replicaInstance := strings.TrimSuffix(rest, ":")
		ids = append(ids, replicaNode)
		replicas = append(replicas, redisTLSReplica{nodeID: replicaNode, instance: replicaInstance, binding: binding})
	}
	if err := m.requireReplicationTransport(ids...); err != nil {
		return nil, err
	}
	if err := m.requireNodeCapabilities(ctx, ids, nodeCapabilityRedisTLSMigration, "Redis 公网 TLS 地址迁移", authHdr); err != nil {
		return nil, err
	}
	primaryPath := "/api/db/instances/redis/" + url.PathEscape(instance) + "/replication"
	var primary redisReplResp
	if err := m.callNodeJSON(ctx, nodeID, "GET", primaryPath, nil, authHdr, 10*time.Second, &primary); err != nil {
		return nil, err
	}
	if !primary.Running || !primary.StateKnown || primary.Role != "master" || primary.ConfiguredReplicaHost != "" || primary.ReplicationTLSPort <= 0 ||
		(primary.ReplicationTLSHost != currentHost && primary.ReplicationTLSHost != host) {
		return nil, errors.New("主库状态或公网 TLS 绑定已变更，请刷新后重试")
	}

	// 首次切换之前确认每台受管从库仍指向原复制关系。
	for i := range replicas {
		rep := &replicas[i]
		path := "/api/db/instances/redis/" + url.PathEscape(rep.instance) + "/replication"
		if err := m.callNodeJSON(ctx, rep.nodeID, "GET", path, nil, authHdr, 10*time.Second, &rep.state); err != nil {
			return nil, fmt.Errorf("从库 %s/%s 预检失败: %w", rep.nodeID, rep.instance, err)
		}
		state := rep.state
		if !state.StateKnown || state.Role != "slave" || state.ConfiguredReplicaPort != primary.ReplicationTLSPort ||
			state.MasterPort != state.ConfiguredReplicaPort ||
			(state.MasterHost != rep.binding.PrimaryHost && state.MasterHost != primary.ReplicationTLSHost) ||
			(state.ConfiguredReplicaHost != rep.binding.PrimaryHost && state.ConfiguredReplicaHost != primary.ReplicationTLSHost) {
			return nil, fmt.Errorf("从库 %s/%s 的复制来源或运行状态已变更，请核对后重试", rep.nodeID, rep.instance)
		}
		if err := m.callNodeJSON(ctx, rep.nodeID, "POST", path+"/check-join",
			gin.H{"host": host, "port": primary.ReplicationTLSPort, "publicTLS": true, "replaceData": true},
			authHdr, 15*time.Second, nil); err != nil {
			return nil, fmt.Errorf("从库 %s/%s 预检失败: %w", rep.nodeID, rep.instance, err)
		}
	}
	log.Line(fmt.Sprintf("切换主库 TLS 地址 %s → %s，继续使用端口 %d", primary.ReplicationTLSHost, host, primary.ReplicationTLSPort))
	var pair struct {
		Token     string `json:"token"`
		Port      int    `json:"port"`
		Unmanaged bool   `json:"unmanaged"`
	}
	if err := m.callNodeJSON(ctx, nodeID, "POST", primaryPath+"/pair/rotate",
		gin.H{"currentHost": primary.ReplicationTLSHost, "host": host}, authHdr, 210*time.Second, &pair); err != nil {
		return nil, fmt.Errorf("主库 TLS 地址变更失败: %w", err)
	}
	if pair.Token == "" || pair.Port != primary.ReplicationTLSPort {
		return nil, errors.New("主库未返回有效的新配对信息，请核对后重试")
	}
	log.Secrets(pair.Token)
	if pair.Unmanaged || len(replicas) == 0 {
		log.Line("未登记在本控制端的从库请在实例设置查看新配对码后重新接入。")
	}

	result := task.BatchResult{}
	joining := make([]redisTLSReplica, 0, len(replicas))
	for _, rep := range replicas {
		target := rep.nodeID + "/" + rep.instance
		if rep.binding.PrimaryHost != host {
			rep.binding.PendingHost = host
			if err := m.saveReplicationBinding(ctx, "redis", rep.nodeID, rep.instance, "", rep.binding); err != nil {
				log.Line(fmt.Sprintf("%s 无法登记迁移状态：%v", target, err))
				result.FailedCount++
				result.Results = append(result.Results, task.ItemResult{Target: target, Code: response.System, Msg: err.Error()})
				continue
			}
		}
		if rep.state.ConfiguredReplicaHost == host && rep.state.MasterHost == host && rep.state.MasterLinkStatus == "up" && !rep.state.MasterSyncInProgress {
			joining = append(joining, rep)
			continue
		}
		endpoint := "/api/db/instances/redis/" + url.PathEscape(rep.instance) + "/replication/join"
		if err := m.callNodeJSON(ctx, rep.nodeID, "POST", endpoint, gin.H{
			"token": pair.Token, "readOnly": rep.state.SlaveReadOnly, "replaceData": true,
			"expectedSourceHost": rep.state.ConfiguredReplicaHost, "expectedSourcePort": rep.state.ConfiguredReplicaPort,
		}, authHdr, 45*time.Second, nil); err != nil {
			log.Line(fmt.Sprintf("%s 接入失败：%v", target, err))
			result.FailedCount++
			result.Results = append(result.Results, task.ItemResult{Target: target, Code: response.System, Msg: err.Error()})
			continue
		}
		log.Line(target + " 已更新配置，等待复制恢复")
		joining = append(joining, rep)
	}
	for _, rep := range joining {
		target := rep.nodeID + "/" + rep.instance
		err := m.waitReplicationReady(ctx, rep.nodeID, "redis", rep.instance, "", redisReplResp{
			ConfiguredReplicaHost: host, ConfiguredReplicaPort: pair.Port,
		}, authHdr)
		if err == nil {
			rep.binding.PrimaryHost, rep.binding.PrimaryPort = host, pair.Port
			rep.binding.PendingHost = ""
			err = m.saveReplicationBinding(ctx, "redis", rep.nodeID, rep.instance, "", rep.binding)
		}
		if err != nil {
			log.Line(fmt.Sprintf("%s 未完成：%v", target, err))
			result.FailedCount++
			result.Results = append(result.Results, task.ItemResult{Target: target, Code: response.System, Msg: err.Error()})
			continue
		}
		result.SuccessCount++
		result.Results = append(result.Results, task.ItemResult{Target: target, Msg: "复制已恢复"})
		log.Line(target + " 复制已恢复")
	}
	if result.FailedCount > 0 {
		return result, errors.New("部分从库未完成，可使用同一公网 IP 重新提交迁移")
	}
	return result, nil
}
