package database

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func TestRedisConnectionsIgnoreLegacyPairingAndRestoreDefault(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	password, err := store.Encrypt(cfg.AESKey, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	local := store.Setting{
		Key:   "database.redis.local",
		Value: fmt.Sprintf(`{"id":"local","instanceId":"default","local":true,"host":"127.0.0.1","port":6379,"passwordEnc":%q}`, password),
	}
	pairing := store.Setting{Key: "database.redis.repl_pair.default", Value: `{"host":"192.0.2.10","port":6379,"tokenEnc":"saved-pairing"}`}
	remote := store.Setting{Key: "database.redis.remote", Value: `{"id":"remote","name":"Remote","host":"192.0.2.20","port":6379}`}
	if err := db.Create(&[]store.Setting{local, pairing, remote}).Error; err != nil {
		t.Fatal(err)
	}
	packages := pkgmgr.New()
	packages.Configure(cfg)
	packages.LookPath = func(name string) (string, error) { return name, nil }
	packages.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		switch {
		case args[0] == "ps":
			return executor.Result{}, nil
		case slices.Equal(args, []string{"container", "inspect", "ezpanel-redis"}):
			return executor.Result{Stdout: `[{
				"Id":"default-redis",
				"Config":{"Labels":{"ezpanel.managed":"true","ezpanel.version":"8.10.5"}},
				"HostConfig":{"PortBindings":{"6379/tcp":[{"HostIP":"127.0.0.1","HostPort":"6380"}]}},
				"State":{"Running":true,"Status":"running"}
			}]`}, nil
		default:
			t.Fatalf("unexpected docker command %v", args)
			return executor.Result{}, nil
		}
	}
	m := &Module{db: db, cfg: cfg, packages: packages}
	router := gin.New()
	m.noSQLRoutes(router.Group(""))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nosql/redis/connections", nil))
	var reply struct {
		Code int
		Data []noSQLConnection
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Code != 0 {
		t.Fatalf("list Redis connections: %d %s", w.Code, w.Body.String())
	}
	if len(reply.Data) != 2 || reply.Data[0].ID != "local" || reply.Data[1].ID != "remote" {
		t.Fatalf("unexpected Redis connections: %s", w.Body.String())
	}
	conn, plain, err := m.readNoSQLConnection(t.Context(), "redis", "local")
	if err != nil || conn.InstanceID != "" || conn.Port != 6380 || plain != "test-password" {
		t.Fatalf("default Redis connection was not restored: %v", err)
	}
	var saved store.Setting
	if err := db.First(&saved, "key = ?", pairing.Key).Error; err != nil || saved.Value != pairing.Value {
		t.Fatalf("legacy pairing record changed: %v", err)
	}
}
