package node

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func TestRedisTLSMigrationRetriesReplicaAndKeepsBindingUntilReady(t *testing.T) {
	panel := setupPanelEnv(t, nil)
	manager, err := task.New(t.Context(), panel.db, panel.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	panel.mod.SetTasks(manager)
	const oldHost, newHost, port = "203.0.113.10", "203.0.113.20", 36380
	primaryHost, replicaHost := oldHost, oldHost
	rotations, joins := 0, 0
	panel.mod.SetLocalHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api/db/instances/redis/primary/replication":
			data = redisReplResp{Running: true, StateKnown: true, Role: "master", ReplicationTLSHost: primaryHost, ReplicationTLSPort: port}
		case "/api/db/instances/redis/primary/replication/pair/rotate":
			if primaryHost != newHost {
				rotations++
				primaryHost = newHost
			}
			data = gin.H{"token": "fixture-pair", "port": port}
		case "/api/db/instances/redis/replica/replication":
			data = redisReplResp{Running: true, StateKnown: true, Role: "slave", SlaveReadOnly: true,
				ConfiguredReplicaHost: replicaHost, ConfiguredReplicaPort: port, MasterHost: replicaHost, MasterPort: port, MasterLinkStatus: "up"}
		case "/api/db/instances/redis/replica/replication/check-join":
		case "/api/db/instances/redis/replica/replication/join":
			joins++
			var in struct {
				ReplaceData        bool
				ReadOnly           bool
				ExpectedSourceHost string
				ExpectedSourcePort int
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || !in.ReplaceData || !in.ReadOnly ||
				in.ExpectedSourceHost != oldHost || in.ExpectedSourcePort != port {
				t.Errorf("unexpected join request: %+v, %v", in, err)
			}
			if joins == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(gin.H{"code": 1, "msg": "fixture failed"})
				return
			}
			replicaHost = newHost
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(gin.H{"code": 0, "data": data})
	}))
	binding := replicationBinding{PrimaryNode: localNodeID, PrimaryInstance: "primary", PrimaryHost: oldHost,
		PrimaryPort: port, PairRef: "fixture", PublicTLS: true}
	if err := panel.mod.saveReplicationBinding(t.Context(), "redis", localNodeID, "replica", "", binding); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		current, status, bindingHost string
	}{{oldHost, "failed", oldHost}, {newHost, "success", newHost}} {
		req := gin.H{"nodeId": localNodeID, "instance": "primary", "currentHost": tc.current, "host": newHost, "replaceData": true}
		w := doJSON(t, panel.srv, http.MethodPost, panel.origin+"/api/nodes/replication/redis/migrate-tls", req, panel.cookie, nil)
		var reply struct{ Data struct{ TaskID string } }
		if err := json.Unmarshal(w.Body.Bytes(), &reply); w.Code != http.StatusOK || err != nil || reply.Data.TaskID == "" {
			t.Fatalf("migration submission: %d %s", w.Code, w.Body.String())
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
		if row.Status != tc.status {
			t.Fatalf("task status = %q, want %q: %s", row.Status, tc.status, row.ErrorMsg)
		}
		for {
			release, err := manager.Acquire("node.redis-tls:" + localNodeID + "/primary")
			if err == nil {
				release()
				break
			}
			if !errors.Is(err, task.ErrBusy) || time.Now().After(deadline) {
				t.Fatalf("migration task lock was not released: %v", err)
			}
			time.Sleep(10 * time.Millisecond)
		}
		got, err := panel.mod.loadReplicationBinding(t.Context(), replicationBindingKey("redis", localNodeID, "replica", ""))
		pending := ""
		if tc.status == "failed" {
			pending = newHost
		}
		if err != nil || got.PrimaryHost != tc.bindingHost || got.PairRef != binding.PairRef || got.PendingHost != pending {
			t.Fatalf("binding = %+v, err = %v", got, err)
		}
	}
	if rotations != 1 || joins != 2 {
		t.Fatalf("unexpected number of certificate rotations or join attempts: %d, %d", rotations, joins)
	}
}
