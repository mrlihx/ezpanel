package pkgmgr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
)

func TestRedisRDBCutoverUsesFinalSnapshot(t *testing.T) {
	for _, scenario := range []string{"fresh snapshot", "stale snapshot", "legacy include"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			cfg, err := config.New(filepath.Join(dir, "panel"))
			if err != nil {
				t.Fatal(err)
			}
			m := New()
			m.Configure(cfg)
			m.LookPath = func(string) (string, error) { return "docker", nil }
			path := m.databaseConfigPath("redis", "default")
			original, candidate := "dir /data\nappendonly yes\n", "dir /data\nappendonly no\n"
			if scenario == "legacy include" {
				original = "dir /data\ninclude /data/persistence.conf\n"
				candidate = original + "appendonly no\n"
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(original), 0644); err != nil {
				t.Fatal(err)
			}
			snapshot := filepath.Join(dir, "dump.rdb")
			if err := os.WriteFile(snapshot, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			stopped, started := false, false
			m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
				switch args[0] {
				case "container":
					return executor.Result{Stdout: fmt.Sprintf(`[{"Id":"redis-id","Mounts":[{"Source":%q,"Destination":"/data"}],"Config":{"Labels":{"ezpanel.managed":"true","ezpanel.config-revision":%q}},"State":{"Running":%t}}]`, dir, configRevision([]byte(candidate)), !stopped)}, nil
				case "exec":
					if strings.Join(args[6:8], " ") != "CONFIG GET" {
						t.Fatalf("cutover changed Redis before it stopped: %v", args)
					}
					values := map[string]string{"dir": "/data", "dbfilename": "dump.rdb", "save": "3600 1", "shutdown-on-sigterm": "default"}
					return executor.Result{Stdout: args[8] + "\n" + values[args[8]] + "\n"}, nil
				case "stop":
					current, err := os.ReadFile(path)
					if err != nil || string(current) != original || args[1] != "--timeout=-1" {
						t.Fatalf("stop with invalid startup settings: %q %v, %v", current, err, args)
					}
					stopped = true
					if scenario == "fresh snapshot" {
						if err := os.WriteFile(snapshot+".next", []byte("final"), 0600); err != nil {
							t.Fatal(err)
						}
						return executor.Result{}, os.Rename(snapshot+".next", snapshot)
					}
				case "start":
					started = true
				default:
					t.Fatalf("unexpected Docker call: %v", args)
				}
				return executor.Result{}, nil
			}
			err = m.SaveDatabaseInstanceSettings(t.Context(), "redis", "default", candidate, configRevision([]byte(original)))
			final, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			switch scenario {
			case "fresh snapshot":
				if err != nil || !started || string(final) != candidate {
					t.Fatalf("fresh RDB was not activated: %v, %t, %q", err, started, final)
				}
			case "stale snapshot":
				if err == nil || !started || string(final) != original {
					t.Fatalf("stale RDB replaced the original configuration: %v, %t, %q", err, started, final)
				}
			case "legacy include":
				if err == nil || stopped || string(final) != original {
					t.Fatalf("legacy include bypassed cutover checks: %v, %t, %q", err, stopped, final)
				}
			}
		})
	}
}

func TestRedisRoleConfigSurvivesAmbiguousReply(t *testing.T) {
	for _, rejected := range []bool{false, true} {
		t.Run(fmt.Sprint(rejected), func(t *testing.T) {
			cfg, err := config.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			m := New()
			m.Configure(cfg)
			m.LookPath = func(string) (string, error) { return "docker", nil }
			m.Run = func(context.Context, time.Duration, []string, string, ...string) (executor.Result, error) {
				return executor.Result{Stdout: `[{"Id":"redis-id","Config":{"Labels":{"ezpanel.managed":"true"}},"State":{"Running":true}}]`}, nil
			}
			path := m.databaseConfigPath("redis", "default")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			original := "dir /data\nappendonly yes\n"
			next := original + "replicaof 10.0.0.2 6379\n"
			if err := os.WriteFile(path, []byte(original), 0644); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("Redis reply failed")
			err = m.ApplyRedisRoleSettings(t.Context(), "default", next, configRevision([]byte(original)), func(publish func() error) (bool, error) {
				if err := publish(); err != nil {
					t.Fatal(err)
				}
				disk, err := os.ReadFile(path)
				if err != nil || string(disk) != next {
					t.Fatalf("target role was not saved before sending the command: %q, %v", disk, err)
				}
				return rejected, failure
			})
			disk, readErr := os.ReadFile(path)
			want := next
			if rejected {
				want = original
			}
			if !errors.Is(err, failure) || readErr != nil || string(disk) != want {
				t.Fatalf("role restart config = %q, errors %v %v", disk, err, readErr)
			}
		})
	}
}
