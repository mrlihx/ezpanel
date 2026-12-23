package database

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"ezpanel/internal/store"
)

// Docker 或宿主机自行重启时也会走恢复逻辑，按通道保留暂停意图。
func (m *Module) WatchMySQLReplicaRestarts(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var restored map[string]string
	for {
		restored = m.checkMySQLReplicaRestarts(ctx, restored)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Module) checkMySQLReplicaRestarts(ctx context.Context, restored map[string]string) map[string]string {
	var settings []store.Setting
	if err := m.db.WithContext(ctx).Where("key LIKE ?", mysqlReplicaChannelsPrefix+"%").Find(&settings).Error; err != nil {
		return restored
	}
	watched := map[string]bool{}
	for _, setting := range settings {
		var channels []mysqlReplicaChannelRecord
		if json.Unmarshal([]byte(setting.Value), &channels) == nil && hasStoppedReplicaChannel(channels) {
			watched[strings.TrimPrefix(setting.Key, mysqlReplicaChannelsPrefix)] = true
		}
	}
	if len(watched) == 0 {
		return nil
	}
	instances, err := m.packages.DatabaseInstanceSummaries(ctx, "mysql")
	if err != nil {
		return restored
	}
	next := map[string]string{}
	for _, instance := range instances {
		if !watched[instance.ID] || !instance.Running || instance.StartedAt == "" {
			continue
		}
		boot := instance.ContainerID + "/" + instance.StartedAt
		if restored[instance.ID] == boot || m.restoreActiveMySQLReplicas(ctx, instance.ID) == nil {
			next[instance.ID] = boot
		}
	}
	return next
}
