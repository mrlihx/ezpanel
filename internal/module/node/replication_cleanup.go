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
	PublicTLS       bool   `json:"publicTls,omitempty"`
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
	var state mysqlReplResp
	path := "/api/db/instances/mysql/" + url.PathEscape(binding.PrimaryInstance) + "/replication"
	if err := m.callNodeJSON(ctx, binding.PrimaryNode, "GET", path, nil, authHdr, 15*time.Second, &state); err != nil {
		return err
	}
	for _, entry := range state.Primary.Entries {
		if entry.Username == user && (entry.ID == previous.PairRef || strings.HasPrefix(entry.Name, "node-")) {
			binding.PairRef = entry.ID
			return m.saveReplicationBinding(ctx, "mysql", nodeID, instance, channel, binding)
		}
	}
	return nil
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

func (m *Module) deleteReplicationLink(ctx context.Context, engine, nodeID, instance, channel, suggestedPrimary string, authHdr localAuthSnapshot) (bool, error) {
	key := replicationBindingKey(engine, nodeID, instance, channel)
	path := "/api/db/instances/" + engine + "/" + url.PathEscape(instance) + "/replication"
	db := m.db.WithContext(ctx)
	binding, err := m.loadReplicationBinding(ctx, key)
	if err != nil {
		return false, err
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
		if binding.PairRef != "" && (host != binding.PrimaryHost || port != binding.PrimaryPort) {
			return false, errors.New("Redis 复制来源已变更，请核对实例设置中的复制关系")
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
		if binding.PairRef != "" && (binding.PrimaryHost != host || binding.PrimaryPort != port) {
			return false, errors.New("MySQL 复制来源已变更，请核对实例设置中的复制关系")
		}
		if binding.PairRef == "" && suggestedPrimary != "" && user != "" {
			var list dbInstanceListResp
			if err := m.callNodeJSON(ctx, suggestedPrimary, "GET", "/api/software/mysql/instances", nil, authHdr, 10*time.Second, &list); err != nil {
				return false, err
			}
			binding.PrimaryNode = suggestedPrimary
			for _, item := range list.List {
				if item.Port == port {
					binding.PrimaryInstance = item.ID
					break
				}
			}
		}
		if binding.PrimaryInstance == "" {
			skipped = true
		} else {
			primaryPath := "/api/db/instances/mysql/" + url.PathEscape(binding.PrimaryInstance) + "/replication"
			var primary mysqlReplResp
			if err := m.callNodeJSON(ctx, binding.PrimaryNode, "GET", primaryPath, nil, authHdr, 15*time.Second, &primary); err != nil {
				return false, err
			}
			pairID := ""
			for _, entry := range primary.Primary.Entries {
				if entry.Username == user && (binding.PairRef == entry.ID ||
					strings.EqualFold(entry.Host, host) && entry.Port == port && strings.HasPrefix(entry.Name, "node-")) {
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
					if other.PrimaryNode == binding.PrimaryNode && other.PrimaryInstance == binding.PrimaryInstance && other.PairRef == pairID {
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

		if err := m.callNodeJSON(ctx, nodeID, "POST", path+"/action", map[string]string{"action": "reset", "channel": channel}, authHdr, 30*time.Second, nil); err != nil {
			return false, err
		}
	}
	return skipped, db.Delete(&store.Setting{}, "key = ?", key).Error
}
