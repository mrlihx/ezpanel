package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"gorm.io/gorm/clause"
)

type replicationRecovery struct {
	Key    string              `json:"key"`
	TaskID string              `json:"taskId"`
	Link   replicationLinkItem `json:"link"`
}

func (m *Module) reconcileReplicationLinks(ctx context.Context, observed []replicationLinkItem, names map[string]string,
	mysqlPairs map[[2]string][]mysqlPrimaryPair, redisStates map[[2]string]redisReplResp, confirm replicationRecovery,
) ([]replicationLinkItem, []replicationRecovery, error) {
	managed := []replicationLinkItem{}
	recoveries := []replicationRecovery{}
	if m.db == nil {
		return managed, recoveries, nil
	}
	db := m.db.WithContext(ctx)
	var rows []store.Setting
	if err := db.Where("key LIKE ?", replicationBindingPrefix+"%").Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	saved := map[string]store.Setting{}
	bindings := map[string]replicationBinding{}
	for _, row := range rows {
		var binding replicationBinding
		if json.Unmarshal([]byte(row.Value), &binding) == nil {
			saved[row.Key], bindings[row.Key] = row, binding
		}
	}
	saveUpgrade := func(key string, binding replicationBinding) (bool, error) {
		value, err := json.Marshal(binding)
		if err != nil {
			return false, err
		}
		previous, exists := saved[key]
		if exists {
			result := db.Model(&store.Setting{}).Where("key = ? AND value = ?", key, previous.Value).Update("value", string(value))
			return result.RowsAffected == 1, result.Error
		}
		result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&store.Setting{Key: key, Value: string(value)})
		return result.RowsAffected == 1, result.Error
	}

	live := map[string]replicationLinkItem{}
	recoverable := map[[2]string][]string{}
	for _, link := range observed {
		key := replicationBindingKey(link.Engine, link.ReplicaNodeID, link.ReplicaInstance, link.Channel)
		live[key] = link
		binding := bindings[key]
		if binding.Deleted || binding.PendingHost != "" {
			continue
		}
		if link.Engine == "mysql" && binding.PrimaryNode != "" && binding.SourceUser == "" && binding.matchesSource(link.PrimaryHost, link.PrimaryPort) {
			pairs := mysqlPairs[[2]string{binding.PrimaryNode, binding.PrimaryInstance}]
			if i := slices.IndexFunc(pairs, func(pair mysqlPrimaryPair) bool {
				return pair.ID != "" && pair.ID == binding.PairRef && pair.Username != "" && pair.Username == link.sourceUser
			}); i >= 0 {
				binding.SourceUser = pairs[i].Username
				ok, err := saveUpgrade(key, binding)
				if err != nil {
					return nil, nil, err
				}
				if ok {
					bindings[key] = binding
				}
				continue
			}
		}
		if binding.PrimaryNode == "" || link.Engine == "mysql" && binding.SourceUser == "" && binding.matchesSource(link.PrimaryHost, link.PrimaryPort) {
			target := [2]string{link.Engine, link.ReplicaNodeID + "/" + link.ReplicaInstance}
			recoverable[target] = append(recoverable[target], key)
		}
	}

	confirmed := false
	if len(recoverable) > 0 {
		var history []store.Task
		if err := db.Select("id", "target", "result", "started_at", "finished_at", "log_path").
			Where("module = ? AND action = ? AND result IS NOT NULL AND finished_at IS NOT NULL", "node", "replication_setup").
			Order("started_at DESC").Find(&history).Error; err != nil {
			return nil, nil, err
		}
		type candidate struct {
			replicationRecovery
			binding replicationBinding
			proven  bool
		}
		candidates := map[string][]candidate{}
		for _, row := range history {
			// 编排名称允许包含箭头，末尾的固定字段才是任务的主库标识。
			i := strings.LastIndex(row.Target, " -> ")
			if i < 0 {
				continue
			}
			fields := strings.Fields(row.Target[:i])
			if len(fields) < 2 {
				continue
			}
			primaryNode, primaryInstance, ok := strings.Cut(fields[len(fields)-1], "/")
			engine := strings.ToLower(fields[0])
			if !ok || primaryInstance == "" || names[primaryNode] == "" {
				continue
			}
			var result task.BatchResult
			if json.Unmarshal([]byte(*row.Result), &result) != nil {
				continue
			}
			redisLog := sync.OnceValue(func() []string {
				if m.tasks == nil || row.LogPath == "" {
					return nil
				}
				lines, _, _ := m.tasks.ReadLogs(row, 0, len(result.Results)+8)
				return lines
			})
			for _, item := range result.Results {
				if item.Code != 0 || item.Skipped {
					continue
				}
				var matches []candidate
				for _, key := range recoverable[[2]string{engine, item.Target}] {
					link, previous := live[key], bindings[key]
					if previous.PrimaryNode != "" && (previous.PrimaryNode != primaryNode || previous.PrimaryInstance != primaryInstance) {
						continue
					}
					binding := replicationBinding{PrimaryNode: primaryNode, PrimaryInstance: primaryInstance, PrimaryHost: link.PrimaryHost, PrimaryPort: link.PrimaryPort}
					primary := [2]string{primaryNode, primaryInstance}
					proven := false
					if engine == "mysql" {
						if created, err := time.Parse(time.RFC3339, link.createdAt); err == nil && created.After(*row.FinishedAt) {
							continue
						}
						for _, pair := range mysqlPairs[primary] {
							if pair.ID == "" || pair.Name != "node-"+primaryNode || pair.Username == "" || pair.Username != link.sourceUser ||
								!binding.matchesSource(pair.Host, pair.Port) {
								continue
							}
							if binding.PairRef != "" {
								binding.PairRef = ""
								break
							}
							binding.PairRef, binding.SourceUser = pair.ID, pair.Username
							proven = taskIncludesTime(row, pair.CreatedAt) && taskIncludesTime(row, link.createdAt)
						}
						if binding.PairRef == "" {
							continue
						}
					} else {
						state := redisStates[primary]
						binding.PublicTLS = binding.matchesSource(state.ReplicationTLSHost, state.ReplicationTLSPort)
						if !binding.PublicTLS && !binding.matchesSource(state.SavedPairingHost, state.SavedPairingPort) &&
							!slices.Contains(redisLog(), fmt.Sprintf("Redis 主库配对码已生成（%s:%d）", link.PrimaryHost, link.PrimaryPort)) {
							continue
						}
					}
					link.PrimaryNodeID, link.PrimaryNodeName = primaryNode, names[primaryNode]
					matches = append(matches, candidate{replicationRecovery{Key: key, TaskID: row.ID, Link: link}, binding, proven})
				}
				for _, match := range matches {
					match.proven = match.proven && len(matches) == 1
					current := candidates[match.Key]
					if !slices.ContainsFunc(current, func(other candidate) bool {
						return other.binding == match.binding
					}) {
						candidates[match.Key] = append(current, match)
					} else if match.proven {
						for i := range current {
							if current[i].binding == match.binding {
								current[i].proven = true
							}
						}
					}
				}
			}
		}
		for key, matches := range candidates {
			for _, match := range matches {
				selected := confirm.Key == key && confirm.TaskID == match.TaskID
				if selected || (len(matches) == 1 && match.proven) {
					ok, err := saveUpgrade(key, match.binding)
					if err != nil {
						return nil, nil, err
					}
					if ok {
						bindings[key], confirmed = match.binding, confirmed || selected
						break
					}
				}
				recoveries = append(recoveries, match.replicationRecovery)
			}
		}
	}
	if confirm.Key != "" && !confirmed {
		return nil, nil, errors.New("历史编排已变更或无法确认，请刷新后重试")
	}

	// 以本控制端的登记为准，节点离线或迁移未完成时仍保留关系。
	for key, binding := range bindings {
		if binding.Deleted || binding.PrimaryNode == "" {
			continue
		}
		parts := strings.SplitN(strings.TrimPrefix(key, replicationBindingPrefix), ":", 4)
		if len(parts) != 4 || names[parts[1]] == "" || names[binding.PrimaryNode] == "" {
			continue
		}
		link, reported := live[key]
		if reported {
			if !binding.matchesSource(link.PrimaryHost, link.PrimaryPort) &&
				(binding.PendingHost == "" || !strings.EqualFold(binding.PendingHost, link.PrimaryHost) || binding.PrimaryPort != link.PrimaryPort) {
				continue
			}
			if link.Engine == "mysql" {
				user := binding.SourceUser
				if user == "" {
					for _, pair := range mysqlPairs[[2]string{binding.PrimaryNode, binding.PrimaryInstance}] {
						if pair.ID == binding.PairRef {
							user = pair.Username
							break
						}
					}
				}
				if user != "" && link.sourceUser != "" && user != link.sourceUser {
					continue
				}
				link.Actionable = binding.SourceUser != "" && binding.SourceUser == link.sourceUser
				if !link.Actionable {
					link.LinkStatus, link.Healthy = "unverified", false
				}
			} else {
				link.Actionable = link.LinkStatus != "unknown"
			}
		} else {
			link = replicationLinkItem{
				Key: strings.TrimPrefix(key, replicationBindingPrefix), Engine: parts[0], ReplicaNodeID: parts[1],
				ReplicaNodeName: names[parts[1]], ReplicaInstance: parts[2], Channel: parts[3],
				PrimaryHost: binding.PrimaryHost, PrimaryPort: binding.PrimaryPort, LinkStatus: "unknown",
			}
			if link.Engine == "redis" {
				link.Key = strings.TrimSuffix(link.Key, ":")
			}
		}
		if binding.PendingHost != "" {
			link.LinkStatus, link.Healthy, link.Actionable = "migrating", false, false
		}
		link.PrimaryNodeID, link.PrimaryNodeName = binding.PrimaryNode, names[binding.PrimaryNode]
		managed = append(managed, link)
	}
	slices.SortFunc(recoveries, func(a, b replicationRecovery) int {
		return strings.Compare(a.Key+":"+a.TaskID, b.Key+":"+b.TaskID)
	})
	return managed, recoveries, nil
}

func taskIncludesTime(row store.Task, timestamp string) bool {
	at, err := time.Parse(time.RFC3339, timestamp)
	return err == nil && row.FinishedAt != nil &&
		!at.Before(row.StartedAt.Truncate(time.Second)) && !at.After(*row.FinishedAt)
}
