package node

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func TestRedisReplicationSetupStoresBindingWithoutPrimaryTracking(t *testing.T) {
	panel := setupPanelEnv(t, nil)
	manager, err := task.New(t.Context(), panel.db, panel.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	panel.mod.SetTasks(manager)
	const host = "10.1.2.3"
	panel.mod.SetLocalHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api/db/instances/redis/primary/replication/pair":
			data = gin.H{"host": host, "port": 6379, "token": "legacy-fixture"}
		case "/api/db/instances/redis/replica/replication/check-join":
		case "/api/db/instances/redis/replica/replication/join", "/api/db/instances/redis/replica/replication":
			data = redisReplResp{Running: true, StateKnown: true, Role: "slave", MasterHost: host, MasterPort: 6379,
				ConfiguredReplicaHost: host, ConfiguredReplicaPort: 6379, MasterLinkStatus: "up"}
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(gin.H{"code": 0, "data": data})
	}))
	req := gin.H{"engine": "redis", "primaryNodeId": localNodeID, "primaryInstance": "primary", "primaryHost": host, "primaryPort": 6379,
		"replicas": []gin.H{{"nodeId": localNodeID, "instance": "replica"}}}
	w := doJSON(t, panel.srv, http.MethodPost, panel.origin+"/api/nodes/replication/setup", req, panel.cookie, nil)
	var reply struct{ Data struct{ TaskID string } }
	if err := json.Unmarshal(w.Body.Bytes(), &reply); w.Code != http.StatusOK || err != nil || reply.Data.TaskID == "" {
		t.Fatalf("setup submission: %d %s", w.Code, w.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	var row store.Task
	for {
		if err := panel.db.First(&row, "id = ?", reply.Data.TaskID).Error; err != nil {
			t.Fatal(err)
		}
		if row.FinishedAt != nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if row.Status != "success" {
		t.Fatalf("legacy setup status = %q: %s", row.Status, row.ErrorMsg)
	}
	binding, err := panel.mod.loadReplicationBinding(t.Context(), replicationBindingKey("redis", localNodeID, "replica", ""))
	if err != nil || binding.PrimaryNode != localNodeID || binding.PrimaryHost != host || binding.PairRef != "" {
		t.Fatalf("untracked primary did not leave a controller binding: %+v %v", binding, err)
	}
}

func TestReplicationUpgradeRecoversOnlyProvenControllerLinks(t *testing.T) {
	panel := setupPanelEnv(t, nil)
	ctx := t.Context()
	start := time.Now().UTC().Truncate(time.Second)
	end := start.Add(time.Minute)
	for _, item := range []struct{ id, target, result string }{
		{"mysql-task", "MYSQL [legacy -> group] local/primary -> 1 replica(s)", `{"results":[{"target":"worker/mysql","code":0}]}`},
		{"redis-task", "REDIS local/primary -> 1 replica(s)", `{"results":[{"target":"worker/redis","code":0},{"target":"worker/manual","code":2001}]}`},
		{"merged-task", "MYSQL local/primary -> 1 replica(s)", `{"results":[{"target":"worker/merged","code":0}]}`},
	} {
		row := store.Task{ID: item.id, Module: "node", Action: "replication_setup",
			Target: item.target, Result: &item.result, StartedAt: start, FinishedAt: &end}
		if err := panel.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	binding := replicationBinding{PrimaryNode: localNodeID, PrimaryInstance: "primary", PrimaryHost: "10.0.0.1", PrimaryPort: 3306, PairRef: "unused"}
	if err := panel.mod.saveReplicationBinding(ctx, "mysql", "worker", "merged", "", binding); err != nil {
		t.Fatal(err)
	}
	when := start.Add(time.Second).Format(time.RFC3339)
	live := []replicationLinkItem{
		{Key: "managed-mysql", Engine: "mysql", ReplicaNodeID: "worker", ReplicaInstance: "mysql", PrimaryHost: "10.0.0.1", PrimaryPort: 3306, sourceUser: "mysql-managed", createdAt: when},
		{Key: "manual-mysql", Engine: "mysql", ReplicaNodeID: "worker", ReplicaInstance: "mysql", Channel: "manual", PrimaryHost: "10.0.0.1", PrimaryPort: 3306, sourceUser: "manual", createdAt: when},
		{Key: "merged-mysql", Engine: "mysql", ReplicaNodeID: "worker", ReplicaInstance: "merged", PrimaryHost: "10.0.0.1", PrimaryPort: 3306, sourceUser: "mysql-merged", createdAt: start.Add(-time.Hour).Format(time.RFC3339)},
		{Key: "managed-redis", Engine: "redis", ReplicaNodeID: "worker", ReplicaInstance: "redis", PrimaryHost: "10.0.0.1", PrimaryPort: 6379, LinkStatus: "up"},
		{Key: "manual-redis", Engine: "redis", ReplicaNodeID: "worker", ReplicaInstance: "manual", PrimaryHost: "10.0.0.1", PrimaryPort: 6379},
	}
	names := map[string]string{localNodeID: "Controller", "worker": "Worker"}
	mysql := map[[2]string][]mysqlPrimaryPair{{localNodeID, "primary"}: {
		{ID: "current", Name: "node-local", Host: "10.0.0.1", Port: 3306, Username: "mysql-managed", CreatedAt: when},
		{ID: "merged-current", Name: "node-local", Host: "10.0.0.1", Port: 3306, Username: "mysql-merged"},
		{ID: "unused", Username: "temporary"},
	}}
	redis := map[[2]string]redisReplResp{{localNodeID, "primary"}: {SavedPairingHost: "10.0.0.1", SavedPairingPort: 6379}}
	scan := func(links []replicationLinkItem, confirmation replicationRecovery) ([]replicationLinkItem, []replicationRecovery) {
		t.Helper()
		managed, pending, err := panel.mod.reconcileReplicationLinks(ctx, links, names, mysql, redis, confirmation)
		if err != nil {
			t.Fatal(err)
		}
		return managed, pending
	}
	managed, pending := scan(live, replicationRecovery{})
	if len(managed) != 1 || managed[0].Key != "managed-mysql" || !managed[0].Actionable || len(pending) != 2 {
		t.Fatalf("upgrade returned %+v, pending %+v", managed, pending)
	}
	for _, match := range pending {
		scan(live, match)
	}
	managed, pending = scan(live, replicationRecovery{})
	if len(managed) != 3 || len(pending) != 0 {
		t.Fatalf("confirmed links = %+v, pending %+v", managed, pending)
	}
	for _, link := range managed {
		if !link.Actionable {
			t.Fatalf("confirmed link is not actionable: %+v", link)
		}
	}
	if err := panel.mod.saveReplicationBinding(ctx, "mysql", "worker", "mysql", "", replicationBinding{Deleted: true}); err != nil {
		t.Fatal(err)
	}
	binding.PrimaryPort, binding.PairRef, binding.PendingHost = 6379, "redis-pair", "10.0.0.2"
	if err := panel.mod.saveReplicationBinding(ctx, "redis", "worker", "redis", "", binding); err != nil {
		t.Fatal(err)
	}
	live[3].PrimaryHost = binding.PendingHost
	managed, pending = scan(live, replicationRecovery{})
	if len(managed) != 2 || len(pending) != 0 {
		t.Fatalf("deleted link returned, or migration disappeared: %+v, pending %+v", managed, pending)
	}
	for _, link := range managed {
		if link.Engine == "redis" && (link.LinkStatus != "migrating" || link.Actionable) {
			t.Fatalf("migrating link must be visible and read-only: %+v", link)
		}
	}
	managed, _ = scan(nil, replicationRecovery{})
	if len(managed) != 2 {
		t.Fatalf("offline links disappeared: %+v", managed)
	}
	for _, link := range managed {
		if link.Actionable {
			t.Fatalf("offline link is actionable: %+v", link)
		}
	}
}

func TestManagedMySQLReplicationActionsVerifyExactChannelAndAccount(t *testing.T) {
	panel := setupPanelEnv(t, nil)
	var calls []map[string]any
	channelUser := "new-manual-user"
	panel.mod.SetLocalHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/db/instances/mysql/replica/replication" {
			state := gin.H{"running": true, "replicas": []gin.H{
				{"id": "named", "channel": "", "sourceHost": "10.0.0.1", "sourcePort": 3306, "sourceUser": channelUser},
				{"id": "other", "channel": "named", "sourceHost": "10.0.0.1", "sourcePort": 3306, "sourceUser": "sibling"},
			}}
			_ = json.NewEncoder(w).Encode(gin.H{"code": 0, "data": state})
			return
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("unexpected call: %s %s: %v", r.Method, r.URL.Path, err)
		}
		calls = append(calls, payload)
		_ = json.NewEncoder(w).Encode(gin.H{"code": 0, "data": nil})
	}))
	binding := replicationBinding{PrimaryNode: localNodeID, PrimaryInstance: "primary", PrimaryHost: "10.0.0.1", PrimaryPort: 3306, SourceUser: "expected"}
	if err := panel.mod.saveReplicationBinding(t.Context(), "mysql", localNodeID, "replica", "", binding); err != nil {
		t.Fatal(err)
	}
	send := func(channel, action string, managed bool) int {
		t.Helper()
		req := gin.H{"engine": "mysql", "nodeId": localNodeID, "instance": "replica", "channel": channel, "action": action, "managed": managed}
		return doJSON(t, panel.srv, http.MethodPost, panel.origin+"/api/nodes/replication/action", req, panel.cookie, nil).Code
	}
	for _, action := range []string{"stop", "start", "delete"} {
		if status := send("", action, true); status == http.StatusOK || len(calls) != 0 {
			t.Fatalf("stale %s reached replication action: %d %+v", action, status, calls)
		}
	}
	if status := send("named", "stop", true); status == http.StatusOK || len(calls) != 0 {
		t.Fatalf("unmanaged channel reached managed control: %d %+v", status, calls)
	}
	channelUser = "expected"
	for _, action := range []string{"start", "stop", "delete"} {
		if status := send("", action, true); status != http.StatusOK {
			t.Fatalf("%s of the default channel failed: %d", action, status)
		}
	}
	for idx, action := range []string{"start", "stop", "reset"} {
		if calls[idx]["action"] != action || calls[idx]["channel"] != "" || calls[idx]["expectedSourceUser"] != "expected" {
			t.Fatalf("wrong default channel payload: %+v", calls[idx])
		}
	}
	if status := send("named", "stop", false); status != http.StatusOK {
		t.Fatalf("instance settings cannot stop a manual channel: %d", status)
	}
	if calls[len(calls)-1]["channel"] != "named" {
		t.Fatalf("manual action selected another channel: %+v", calls)
	}
}
