package database

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/store"
)

func TestResolveMySQLInstanceServer(t *testing.T) {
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
	packages := pkgmgr.New()
	packages.Configure(cfg)
	packages.LookPath = func(name string) (string, error) { return name, nil }
	ports := map[string]string{"ezpanel-mysql": "3306", "ezpanel-mysql-aaaaaa": "33060", "ezpanel-mysql-bbbbbb": "33061"}
	packages.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		switch args[0] {
		case "ps":
			return executor.Result{Stdout: "ezpanel-mysql-aaaaaa\t8.4\trunning\nezpanel-mysql-bbbbbb\t8.4\trunning\n"}, nil
		case "container":
			name := args[2]
			port, ok := ports[name]
			if !ok {
				return executor.Result{Stderr: "No such container"}, fmt.Errorf("unknown container %s", name)
			}
			data, err := json.Marshal([]any{map[string]any{
				"Id": name,
				"Config": map[string]any{"Labels": map[string]string{
					"ezpanel.managed": "true", "ezpanel.database": "mysql", "ezpanel.instance-name": "MySQL",
				}},
				"HostConfig": map[string]any{"PortBindings": map[string]any{
					"3306/tcp": []map[string]string{{"HostIP": "127.0.0.1", "HostPort": port}},
				}},
				"State": map[string]bool{"Running": true},
			}})
			return executor.Result{Stdout: string(data)}, err
		default:
			t.Fatalf("unexpected docker command %v", args)
			return executor.Result{}, nil
		}
	}
	saved := []store.DBServer{
		{ID: "legacy", IsLocal: true, Type: "mysql", Network: "unix", SocketPath: packages.MySQLSocket(), Username: "admin"},
		{ID: "saved", InstanceID: "aaaaaa", IsLocal: true, Type: "mysql", Network: "tcp", Port: 33059, Username: "root"},
		{ID: "remote", Type: "mysql", Network: "tcp", Host: "192.0.2.1", Port: 3306},
	}
	if err := db.Create(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if err := packages.SetDatabaseInstancePassword("mysql", "bbbbbb", "initial-password"); err != nil {
		t.Fatal(err)
	}
	m := &Module{db: db, cfg: cfg, packages: packages}
	for _, tc := range []struct {
		id, server, host, socket string
		port                     int
	}{
		{id: "mysql:default", server: "legacy", socket: packages.MySQLSocket()},
		{id: "mysql:aaaaaa", server: "saved", host: "127.0.0.1", port: 33060},
		{id: "mysql:bbbbbb", server: "mysql-bbbbbb", host: "127.0.0.1", port: 33061},
		{id: "remote", server: "remote", host: "192.0.2.1", port: 3306},
	} {
		t.Run(tc.id, func(t *testing.T) {
			server, pgID, err := m.resolveServerOrPG(t.Context(), tc.id)
			if err != nil || pgID != "" || server == nil || server.ID != tc.server || server.Host != tc.host || server.Port != tc.port || server.SocketPath != tc.socket {
				t.Fatalf("resolved server %+v, PostgreSQL ID %q, error %v", server, pgID, err)
			}
		})
	}
}
