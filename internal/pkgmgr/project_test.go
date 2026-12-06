package pkgmgr

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
)

func TestProjectHostPortConflict(t *testing.T) {
	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	conflict := CheckProjectPort(port)
	event, ok := localize.ErrorEvent(conflict)
	if !ok || event.Code != "error.project_host_port_in_use" {
		t.Fatalf("expected a localized conflict for occupied port %d, got %v", port, conflict)
	}
}

func TestProjectPublishesConfiguredPort(t *testing.T) {
	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	portText := strconv.Itoa(port)
	m := New()
	m.cfg = config.Config{InstallDir: t.TempDir()}
	m.LookPath = func(string) (string, error) { return "/usr/bin/docker", nil }
	stop := errors.New("stop after checking create arguments")
	for _, kind := range []string{"go", "python", "nodejs", "java", "tomcat"} {
		for _, bind := range []string{"127.0.0.1", "0.0.0.0"} {
			for _, hostPort := range []int{port, 0} {
				containerPort := port
				if bind == "0.0.0.0" || hostPort == 0 {
					containerPort = 5185
				}
				containerPortText := strconv.Itoa(containerPort)
				m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
					switch args[0] {
					case "network":
						return executor.Result{Stdout: ManagedNetwork + " bridge local"}, nil
					case "ps":
						return executor.Result{}, nil
					case "create":
						published := args[slices.Index(args, "-p")+1]
						if hostPort == 0 {
							host := strings.TrimPrefix(published, bind+":")
							number := strings.TrimSuffix(host, ":"+containerPortText+"/tcp")
							if actual, err := strconv.Atoi(number); err != nil || actual < 1 || actual > 65535 || actual == containerPort {
								t.Fatalf("%s: expected an allocated host port, got %q", kind, published)
							}
						} else if published != bind+":"+portText+":"+containerPortText+"/tcp" {
							t.Fatalf("%s: wrong fixed port mapping: %s", kind, published)
						}
						if !slices.Contains(args, "PORT="+containerPortText) {
							t.Fatalf("%s: wrong Docker arguments for %s: %v", kind, bind, args)
						}
						return executor.Result{}, stop
					default:
						t.Fatalf("unexpected Docker operation: %v", args)
						return executor.Result{}, nil
					}
				}
				if _, err := m.StartProject(context.Background(), "site", kind, RuntimeEnvironment{ID: kind}, t.TempDir(), "start", "", "", containerPort, hostPort, bind == "0.0.0.0"); !errors.Is(err, stop) {
					t.Fatalf("%s: Docker create was not reached: %v", kind, err)
				}
			}
		}
	}
}

func TestListeningProjectPorts(t *testing.T) {
	table := `  sl  local_address rem_address   st
   0: 00000000:1F90 00000000:0000 0A
   1: 0100007F:ABCD 0100007F:0050 01
   2: 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A
   3: 00000000000000000000000000000000:1388 00000000000000000000000000000000:0000 0A
   4: 0100007F:0BB8 00000000:0000 0A
`
	if got := listeningProjectPorts(table, false); !slices.Equal(got, []string{"8080", "5000", "3000"}) {
		t.Fatalf("监听端口识别错误：%v", got)
	}
	if got := listeningProjectPorts(table, true); !slices.Equal(got, []string{"8080", "5000"}) {
		t.Fatalf("对外监听端口识别错误：%v", got)
	}
}

func TestProjectTimeoutReportsActualListener(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer app.Close()
	actualPort := app.Listener.Addr().(*net.TCPAddr).Port
	for _, tc := range []struct {
		address string
		port    int
		want    string
	}{
		{"00000000", actualPort, "error.project_listening_on_different_port"},
		{"0100007F", 5185, "error.project_port_loopback_only"},
		{"00000000", 5185, "error.the_project_did_not_respond_to_http"},
	} {
		m := New()
		m.LookPath = func(string) (string, error) { return "/usr/bin/docker", nil }
		m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
			if args[0] == "exec" {
				return executor.Result{Stdout: fmt.Sprintf("0: %s:%04X 00000000:0000 0A\n", tc.address, tc.port)}, nil
			}
			return executor.Result{Stdout: `[{"Config":{"Labels":{"ezpanel.managed":"true"}},"State":{"Running":true},"NetworkSettings":{"Networks":{"bridge":{"IPAddress":"127.0.0.1"}}}}]`}, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		_, err := m.waitProject(ctx, "project-test", 5185)
		cancel()
		event, _ := localize.ErrorEvent(err)
		if event.Code != tc.want {
			t.Errorf("expected %s for %s:%d, got %v", tc.want, tc.address, tc.port, err)
		}
	}
}

func TestProjectLogsMergeStreamsByTime(t *testing.T) {
	m := New()
	m.LookPath = func(string) (string, error) { return "/usr/bin/docker", nil }
	m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		if args[0] == "ps" {
			return executor.Result{}, nil
		}
		if !slices.Contains(args, "--timestamps") {
			t.Fatalf("日志命令缺少时间戳：%v", args)
		}
		return executor.Result{
			Stdout: "2026-11-19T00:00:01.000000000Z 启动\n2026-11-19T00:00:03.000000000Z 新请求\n",
			Stderr: "2026-11-19T00:00:02.000000000Z 警告",
		}, nil
	}
	got, err := m.ProjectAction(context.Background(), "example", "logs")
	if err != nil || got != "启动\n警告\n新请求\n" {
		t.Fatalf("合并日志得到 %q，错误 %v", got, err)
	}
}

func TestProjectContainerNameAndRollback(t *testing.T) {
	m := New()
	m.LookPath = func(string) (string, error) { return "/usr/bin/docker", nil }
	m.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		switch {
		case args[0] == "ps":
			if slices.Contains(args, "label=ezpanel.project-id=website") {
				return executor.Result{Stdout: "python-z2z2z2-failed\npython-y2y2y2-previous\npython-x2x2x2\n"}, nil
			}
			return executor.Result{}, nil
		case slices.Equal(args, []string{"rename", "python-y2y2y2-previous", "python-y2y2y2"}):
			return executor.Result{}, nil
		default:
			return executor.Result{}, errors.New("意外的 Docker 命令")
		}
	}
	for id, want := range map[string]string{
		"website":        "python-x2x2x2",
		"website-failed": "python-z2z2z2-failed",
		"legacy":         "ezpanel-site-legacy",
	} {
		if got, err := m.projectContainerName(context.Background(), id); err != nil || got != want {
			t.Fatalf("项目 %s 容器 = %q，期望 %q，错误 %v", id, got, want, err)
		}
	}
	if err := m.RenameProject(context.Background(), "website-previous", "website"); err != nil {
		t.Fatal(err)
	}
}

func TestProjectContainerStatesIncludesLegacyAndShortNames(t *testing.T) {
	m := New()
	m.LookPath = func(string) (string, error) { return "/usr/bin/docker", nil }
	m.Run = func(context.Context, time.Duration, []string, string, ...string) (executor.Result, error) {
		return executor.Result{Stdout: "go-abcd23\tgo-site\trunning\t\nezpanel-site-legacy\t\trunning\t\npython-bcde34-previous\told-site\trunning\t\n"}, nil
	}
	rows := m.ProjectContainerStates(context.Background())
	if len(rows) != 2 || !rows["go-site"].Running || !rows["legacy"].Running {
		t.Fatalf("运行中项目归属错误：%v", rows)
	}
}
