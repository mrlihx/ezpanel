package node

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"ezpanel/internal/store"
	"gorm.io/gorm"
)

const replicationBindingPrefix = "node.replication.link."

type replicationBinding struct {
	PrimaryNode     string `json:"primaryNode"`
	PrimaryInstance string `json:"primaryInstance"`
	PrimaryHost     string `json:"primaryHost"`
	PrimaryPort     int    `json:"primaryPort"`
	PairRef         string `json:"pairRef"`
	SourceUser      string `json:"sourceUser,omitempty"`
	PublicTLS       bool   `json:"publicTls,omitempty"`
	PendingHost     string `json:"pendingHost,omitempty"`
	Deleted         bool   `json:"deleted,omitempty"`
}

func replicationBindingKey(engine, nodeID, instance, channel string) string {
	return replicationBindingPrefix + engine + ":" + nodeID + ":" + instance + ":" + channel
}

func (m *Module) saveReplicationBinding(ctx context.Context, engine, nodeID, instance, channel string, binding replicationBinding) error {
	raw, err := json.Marshal(binding)
	if err != nil {
		return err
	}
	return m.db.WithContext(ctx).Save(&store.Setting{Key: replicationBindingKey(engine, nodeID, instance, channel), Value: string(raw)}).Error
}

func (m *Module) loadReplicationBinding(ctx context.Context, key string) (binding replicationBinding, err error) {
	var saved store.Setting
	err = m.db.WithContext(ctx).First(&saved, "key = ?", key).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return binding, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(saved.Value), &binding)
	}
	return binding, err
}

func (m *Module) bindMergedMySQLReplica(ctx context.Context, nodeID, instance, channel, user string, binding replicationBinding, authHdr localAuthSnapshot) error {
	key := replicationBindingKey("mysql", nodeID, instance, channel)
	previous, err := m.loadReplicationBinding(ctx, key)
	if err != nil {
		return err
	}
	if previous.Deleted || previous.PairRef == "" || previous.PrimaryNode != binding.PrimaryNode ||
		previous.PrimaryInstance != binding.PrimaryInstance || !previous.matchesSource(binding.PrimaryHost, binding.PrimaryPort) {
		return errors.New("数据库已合并到现有 MySQL 通道，但本控制端未登记该通道，请在实例设置核对")
	}
	if previous.SourceUser != "" && previous.SourceUser != user {
		return errors.New("现有 MySQL 通道的复制账号已变更，请在实例设置核对")
	}
	var state mysqlReplResp
	path := "/api/db/instances/mysql/" + url.PathEscape(binding.PrimaryInstance) + "/replication"
	if err := m.callNodeJSON(ctx, binding.PrimaryNode, "GET", path, nil, authHdr, 15*time.Second, &state); err != nil {
		return err
	}
	for _, entry := range state.Primary.Entries {
		if entry.Username == user && entry.ID == previous.PairRef {
			binding.PairRef = entry.ID
			binding.SourceUser = user
			return m.saveReplicationBinding(ctx, "mysql", nodeID, instance, channel, binding)
		}
	}
	return errors.New("数据库已合并，但无法确认现有 MySQL 通道的主库配对记录")
}

func (binding replicationBinding) matchesSource(host string, port int) bool {
	return host != "" && strings.EqualFold(binding.PrimaryHost, host) && binding.PrimaryPort == port
}

func (m *Module) removeRedisPrimaryBinding(ctx context.Context, binding replicationBinding, authHdr localAuthSnapshot) (bool, error) {
	path := "/api/db/instances/redis/" + url.PathEscape(binding.PrimaryInstance) + "/replication/pair/replicas/" + url.PathEscape(binding.PairRef)
	var result struct {
		CleanupComplete bool `json:"cleanupComplete"`
		CleanupSkipped  bool `json:"cleanupSkipped"`
	}
	err := m.callNodeJSON(ctx, binding.PrimaryNode, "DELETE", path, nil, authHdr, 90*time.Second, &result)
	return !result.CleanupComplete || result.CleanupSkipped, err
}

func (m *Module) deleteReplicationLink(ctx context.Context, engine, nodeID, instance, channel string, managed, exactMySQLControl bool, authHdr localAuthSnapshot) (bool, error) {
	key := replicationBindingKey(engine, nodeID, instance, channel)
	path := "/api/db/instances/" + engine + "/" + url.PathEscape(instance) + "/replication"
	db := m.db.WithContext(ctx)
	binding, err := m.loadReplicationBinding(ctx, key)
	if err != nil {
		return false, err
	}
	if binding.Deleted {
		binding = replicationBinding{}
	}
	if managed && (binding.PrimaryNode == "" || binding.PendingHost != "") {
		return false, errors.New("复制关系未登记或正在迁移，请刷新后重试")
	}
	skipped := false
	// 先回收主库配置。失败时从库的复制记录仍可用于重试。
	if engine == "redis" {
		var state redisReplResp
		if err := m.callNodeJSON(ctx, nodeID, "GET", path, nil, authHdr, 10*time.Second, &state); err != nil {
			return false, err
		}
		host, port := state.ConfiguredReplicaHost, state.ConfiguredReplicaPort
		if host == "" {
			host, port = state.MasterHost, state.MasterPort
		}
		if binding.PrimaryNode != "" && !binding.matchesSource(host, port) {
			if managed {
				return false, errors.New("Redis 复制来源已变更，请核对实例设置中的复制关系")
			}
			binding.PairRef = ""
		}
		if binding.PairRef == "" {
			skipped = true
		} else {
			skipped, err = m.removeRedisPrimaryBinding(ctx, binding, authHdr)
			if err != nil {
				return false, err
			}
		}
		if err := m.callNodeJSON(ctx, nodeID, "POST", path+"/promote", nil, authHdr, 30*time.Second, nil); err != nil {
			return false, err
		}
	} else {
		var state mysqlReplResp
		if err := m.callNodeJSON(ctx, nodeID, "GET", path, nil, authHdr, 10*time.Second, &state); err != nil {
			return false, err
		}
		if !state.Running {
			return false, errors.New("请先启动 MySQL 从库实例，再删除复制通道")
		}
		var host, user string
		var port int
		for _, item := range state.Replicas {
			if item.Channel == channel {
				host, port, user = item.SourceHost, item.SourcePort, item.SourceUser
				break
			}
		}
		if host == "" {
			return false, errors.New("找不到该 MySQL 复制通道，请刷新列表")
		}
		if !exactMySQLControl && state.hasChannelAlias(channel) {
			if managed {
				return false, errLegacyMySQLChannelAlias
			}
			if err := m.requireNodeCapabilities(ctx, []string{nodeID}, nodeCapabilityMySQLExactControl, "MySQL 同名记录与通道控制", authHdr); err != nil {
				return false, err
			}
		}
		if managed && (!binding.matchesSource(host, port) || binding.SourceUser == "" || binding.SourceUser != user) {
			return false, errors.New("无法确认 MySQL 通道的复制来源和账号，请刷新后核对实例设置")
		}
		if binding.PrimaryNode != "" && (!binding.matchesSource(host, port) || binding.SourceUser != "" && binding.SourceUser != user) {
			binding = replicationBinding{}
		}
		sharedOnReplica := false
		for _, item := range state.Replicas {
			if item.Channel != channel && item.SourceUser == user && item.SourcePort == port && strings.EqualFold(item.SourceHost, host) {
				sharedOnReplica = true
				break
			}
		}
		if binding.PrimaryInstance == "" || binding.PairRef == "" || sharedOnReplica {
			skipped = true
		} else {
			primaryPath := "/api/db/instances/mysql/" + url.PathEscape(binding.PrimaryInstance) + "/replication"
			var primary mysqlReplResp
			if err := m.callNodeJSON(ctx, binding.PrimaryNode, "GET", primaryPath, nil, authHdr, 15*time.Second, &primary); err != nil {
				return false, err
			}
			pairID := ""
			for _, entry := range primary.Primary.Entries {
				if entry.Username == user && binding.PairRef == entry.ID {
					pairID = entry.ID
					break
				}
			}
			if pairID != "" {
				var rows []store.Setting
				if err := db.Where("key LIKE ? AND key <> ?", replicationBindingPrefix+"mysql:%", key).Find(&rows).Error; err != nil {
					return false, err
				}
				shared := false
				for _, row := range rows {
					var other replicationBinding
					if err := json.Unmarshal([]byte(row.Value), &other); err != nil {
						return false, err
					}
					if !other.Deleted && other.PrimaryNode == binding.PrimaryNode && other.PrimaryInstance == binding.PrimaryInstance &&
						(other.PairRef == pairID || other.SourceUser == user) {
						shared = true
						break
					}
				}
				if !shared {
					if err := m.callNodeJSON(ctx, binding.PrimaryNode, "DELETE", primaryPath+"/pair/"+url.PathEscape(pairID), nil, authHdr, 60*time.Second, nil); err != nil {
						return false, err
					}
				}
			} else {
				skipped = true
			}
		}

		payload := map[string]any{"action": "reset", "channel": channel}
		if managed && exactMySQLControl {
			payload = mysqlReplicationActionPayload("reset", channel, host, port, user)
		}
		if err := m.callNodeJSON(ctx, nodeID, "POST", path+"/action", payload, authHdr, 30*time.Second, nil); err != nil {
			return false, err
		}
	}
	// 保留删除标记，避免旧任务在后续扫描中重新登记这条关系。
	return skipped, m.saveReplicationBinding(ctx, engine, nodeID, instance, channel, replicationBinding{Deleted: true})
}
