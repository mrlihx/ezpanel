package pkgmgr

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
)

func TestMySQLMainConfigReadsSelectedContainer(t *testing.T) {
	m := New()
	m.LookPath = func(string) (string, error) { return "/usr/bin/docker", nil }
	const config = "[mysqld]\nmax_connections=151\n!includedir /etc/mysql/conf.d/\n"
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	if err := writer.WriteHeader(&tar.Header{Name: "my.cnf", Mode: 0644, Size: int64(len(config))}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(config)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	m.Run = func(_ context.Context, _ time.Duration, _ []string, name string, args ...string) (executor.Result, error) {
		if name != "/usr/bin/docker" || strings.Join(args, " ") != "cp -L selected:/etc/my.cnf -" {
			t.Fatalf("unexpected command: %s %v", name, args)
		}
		return executor.Result{Stdout: archive.String()}, nil
	}
	got, err := m.mysqlMainConfig(context.Background(), "selected")
	if err != nil || string(got) != config {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestMySQLOptionsPreserveClientSectionAndBinlogPath(t *testing.T) {
	const old = "[client]\nmax_connections=12\n[mysqld]\nmax-connections=80\nlog-bin=/var/lib/mysql/custom\n"
	disabled, err := editDatabaseOptions("mysql", old, map[string]string{"max_connections": "150", "binlog": "0"})
	if err != nil || !strings.Contains(disabled, "[client]\nmax_connections=12\n") ||
		!strings.Contains(disabled, "log-bin = /var/lib/mysql/custom\nskip-log-bin\n") ||
		strings.Contains(disabled, "max-connections=80") {
		t.Fatalf("disabled = %q, %v", disabled, err)
	}
	enabled, err := editDatabaseOptions("mysql", disabled, map[string]string{"binlog": "1"})
	if err != nil || strings.Contains(enabled, "skip-log-bin") ||
		strings.Count(enabled, "[mysqld]") != 1 || strings.Count(enabled, "log-bin = /var/lib/mysql/custom") != 1 {
		t.Fatalf("enabled = %q, %v", enabled, err)
	}
}

func TestMongoOptionsPreserveUnrelatedSettings(t *testing.T) {
	const original = "storage:\n  dbPath: /data/db\nnet:\n  bindIpAll: true\n"
	got, err := editDatabaseOptions("mongodb", original, map[string]string{
		"authorization":     "disabled",
		"cacheSizeGB":       "1.5",
		"profilingMode":     "slowOp",
		"slowOpThresholdMs": "150",
	})
	if err != nil {
		t.Fatal(err)
	}
	values := mongoOptionValues(got)
	if values["authorization"] != "disabled" || values["cacheSizeGB"] != "1.5" ||
		values["profilingMode"] != "slowOp" || values["slowOpThresholdMs"] != "150" ||
		values["dbPath"] != "/data/db" || !strings.Contains(got, "bindIpAll: true") {
		t.Fatalf("config = %s", got)
	}
}

func TestRedisAOFMigrationBeforeSavingOptions(t *testing.T) {
	for _, rewriteOK := range []bool{true, false} {
		t.Run(strconv.FormatBool(rewriteOK), func(t *testing.T) {
			ctx := context.Background()
			cfg, err := config.New(filepath.Join(t.TempDir(), "panel"))
			if err != nil {
				t.Fatal(err)
			}
			m := New()
			m.Configure(cfg)
			m.LookPath = func(string) (string, error) { return "docker", nil }
			path := m.databaseConfigPath("redis", "default")
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			current := []byte("dir /data\nappendonly no\n")
			if err := os.WriteFile(path, current, 0644); err != nil {
				t.Fatal(err)
			}
			calls := []string{}
			m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
				if args[0] == "container" {
					return executor.Result{Stdout: "[{\"Id\":\"redis-id\",\"Config\":{\"Labels\":{\"ezpanel.managed\":\"true\"}},\"State\":{\"Running\":true}}]"}, nil
				}
				actual, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(actual, current) {
					t.Fatalf("configuration committed before AOF completed: %q, %v", actual, err)
				}
				command := strings.Join(args[6:], " ")
				calls = append(calls, command)
				switch command {
				case "CONFIG GET appendonly":
					return executor.Result{Stdout: "appendonly\nno\n"}, nil
				case "CONFIG SET appendonly yes", "CONFIG SET appendonly no":
					return executor.Result{}, nil
				case "INFO persistence":
					status := "err"
					if rewriteOK {
						status = "ok"
					}
					return executor.Result{Stdout: "aof_rewrite_in_progress:0\naof_rewrite_scheduled:0\naof_last_bgrewrite_status:" + status + "\n"}, nil
				default:
					t.Fatalf("unexpected Redis command: %v", args)
					return executor.Result{}, nil
				}
			}
			err = m.SaveDatabaseInstanceOptions(ctx, "redis", "default", configRevision(current), map[string]string{"appendonly": "yes"})
			actual, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if rewriteOK && (err != nil || !redisAOFEnabled(string(actual))) {
				t.Fatalf("AOF success was not committed: %q, %v", actual, err)
			}
			if !rewriteOK && (err == nil || !bytes.Equal(actual, current) || !slices.Contains(calls, "CONFIG SET appendonly no")) {
				t.Fatalf("AOF failure was not rolled back: %q, calls %v, error %v", actual, calls, err)
			}
			info, err := os.Stat(filepath.Dir(path))
			if err != nil || info.Mode().Perm() != 0700 {
				t.Fatalf("Redis configuration directory is not private: %v, %v", info, err)
			}
			if rewriteOK {
				liveErr := errors.New("Redis did not apply configuration")
				next := string(actual) + "replicaof 10.1.2.3 6379\n"
				err := m.ApplyRedisInstanceSettings(ctx, "default", next, configRevision(actual), func() error {
					return liveErr
				})
				restored, readErr := os.ReadFile(path)
				if !errors.Is(err, liveErr) || readErr != nil || !bytes.Equal(restored, actual) {
					t.Fatalf("failed live change left staged configuration: %q, %v, %v", restored, err, readErr)
				}
			}
		})
	}
}

func TestRedisStartupChecksPendingRemoteAccessPassword(t *testing.T) {
	cfg, err := config.New(filepath.Join(t.TempDir(), "panel"))
	if err != nil {
		t.Fatal(err)
	}
	m := New()
	m.Configure(cfg)
	m.LookPath = func(string) (string, error) { return "docker", nil }
	m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		if args[0] != "container" || args[1] != "inspect" {
			t.Fatalf("startup attempted before checking Redis password: %v", args)
		}
		return executor.Result{Stdout: "[{\"Id\":\"redis-id\",\"Config\":{\"Labels\":{\"ezpanel.managed\":\"true\"}},\"State\":{\"Status\":\"exited\"}}]"}, nil
	}
	if err := m.SetDatabaseInstancePassword("redis", "default", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.databaseRemoteFile("redis", "default"), []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err = m.DatabaseInstanceAction(context.Background(), "redis", "default", "start")
	if err == nil || !strings.Contains(err.Error(), "请先设置访问密码") {
		t.Fatalf("expected startup to refuse passwordless remote access, got %v", err)
	}
}
