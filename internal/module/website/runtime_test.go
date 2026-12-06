package website

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/store"
)

func TestCreatePHPSiteSetsExistingRootOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("修改目录属主需要 root")
	}
	siteRoot := t.TempDir()
	root := filepath.Join(siteRoot, "existing-site")
	if err := os.Mkdir(root, 0750); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(root, "index.html")
	if err := os.WriteFile(index, []byte("existing"), 0640); err != nil {
		t.Fatal(err)
	}
	checkOwner := func(path string, uid, gid uint32, mode os.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		owner := info.Sys().(*syscall.Stat_t)
		if owner.Uid != uid || owner.Gid != gid || info.Mode().Perm() != mode {
			t.Fatalf("%s 属主和权限为 %d:%d %04o，预期 %d:%d %04o",
				path, owner.Uid, owner.Gid, info.Mode().Perm(), uid, gid, mode)
		}
	}

	row := store.Website{Root: root, Type: "static", ProjectType: "php"}
	cleanup, err := prepareRoot(&row, siteRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	checkOwner(root, 33, 33, 0750)
	checkOwner(index, 0, 0, 0640)
	if row.RootCreatedByPanel {
		t.Fatal("已有目录不应标记为面板创建")
	}
	cleanup()
	checkOwner(root, 0, 0, 0750)
	checkOwner(index, 0, 0, 0640)
}

func TestSiteRootCanBeShared(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	siteRoot := filepath.Join(base, "sites")
	m, err := New(db, config.Config{InstallDir: filepath.Join(base, "panel"), SiteRoot: siteRoot}, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	in := input{ProjectType: "go", Type: "proxy", Name: "first", Root: filepath.Join(siteRoot, "shared"), RuntimeEnvironment: "env", Domains: []string{"first.example.test"}}
	first, err := m.validate(in, store.Website{ID: "first"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup, err := prepareRoot(&first, siteRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	in.Name = "second"
	in.Domains = []string{"second.example.test"}
	second, err := m.validate(in, store.Website{ID: "second"})
	if err != nil {
		t.Fatalf("distinct Go sites should be able to reuse one root: %v", err)
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	if allowed, reason := m.canDelete(first); allowed || reason != "website.delete_files.directory_referenced" {
		t.Fatalf("shared files must be protected, got %v: %s", allowed, reason)
	}
	for _, tc := range []struct{ root, domain, want string }{
		{first.Root, "first.example.test", "error.domain_name_and_port_already_used_by"},
		{filepath.Join(first.Root, "nested"), "third.example.test", "error.site_root_directory_cannot_be_the_same"},
		{siteRoot, "third.example.test", "error.site_root_directory_cannot_be_the_same"},
	} {
		in.Name, in.Root, in.Domains = "third", tc.root, []string{tc.domain}
		_, err := m.validate(in, store.Website{ID: "third"})
		event, _ := localize.ErrorEvent(err)
		if event.Code != tc.want {
			t.Errorf("validation for %s %s: want %s, got %v", tc.root, tc.domain, tc.want, err)
		}
	}
}

func TestRandomProjectPortUsesActualMapping(t *testing.T) {
	row := store.Website{
		RuntimePort: 5185, RuntimeExposePort: true,
		Type: "proxy", ProjectType: "go", RuntimeVersion: "1.27.4",
		Enabled: true, Domains: `["example.test"]`,
	}
	if port := projectFirewallPort(row); port != 0 {
		t.Fatalf("unstarted random mapping should not open %d", port)
	}
	row.ProxyTarget = "http://127.0.0.1:46769"
	if port := projectFirewallPort(row); port != 46769 {
		t.Fatalf("firewall should use the actual host port, got %d", port)
	}
	row.Enabled = false
	if port := projectFirewallPort(row); port != 0 {
		t.Fatalf("stopped project should not keep firewall port %d open", port)
	}
	row.Enabled = true
	if projectPortNeedsRemap(row) {
		t.Fatal("a running random mapping should survive a normal restart")
	}
	m := &Module{}
	if output := m.renderWithOptions(row, false, WebsiteExtras{}); !strings.Contains(output, "proxy_pass http://127.0.0.1:46769;") {
		t.Fatalf("OpenResty did not use the mapped host port:\n%s", output)
	}
	row.RuntimeExposePort = false
	if port := projectFirewallPort(row); port != 0 {
		t.Fatalf("loopback-only mapping should not open %d", port)
	}
	row.RuntimePort, row.RuntimeHostPort = 0, 46769
	row.ProxyTarget = "http://172.18.0.2:8000"
	if projectPortNeedsRemap(row) {
		t.Fatal("未配置项目端口时应继续使用自动识别的地址")
	}
}

func TestPythonLaunch(t *testing.T) {
	for _, tc := range []struct {
		mode, entry, command string
		port, wantPort       int
		wantErr              bool
	}{
		{mode: "command", command: "python app.py"},
		{mode: "command", command: "python app.py", port: 8080, wantPort: 8080},
		{mode: "uwsgi", entry: "project.wsgi:application", command: "exec pyuwsgi --ini /tmp/uwsgi.ini", port: 8080, wantPort: 8080},
		{mode: "gunicorn", entry: "app:app", command: "exec gunicorn --config /tmp/gunicorn.conf.py", port: 8080, wantPort: 8080},
		{mode: "gunicorn", entry: "app:app", wantErr: true},
		{mode: "uwsgi", entry: "app:app; echo foo", port: 8000, wantErr: true},
	} {
		in := input{ProjectType: "python", RuntimeLaunch: tc.mode, RuntimeEntry: tc.entry, RuntimePort: tc.port}
		if tc.mode == "command" {
			in.RuntimeCommand = tc.command
		}
		err := in.validateRuntime(store.Website{})
		if tc.wantErr {
			if err == nil {
				t.Fatalf("无效配置通过校验：%+v", tc)
			}
		} else if err != nil || in.RuntimePort != tc.wantPort || !strings.Contains(in.RuntimeCommand, tc.command) {
			t.Fatalf("启动设置错误：%+v，%v", in, err)
		} else if tc.mode != "command" {
			config := wsgiConfig(tc.mode, tc.entry, tc.port, 0, 0, 0)
			if !strings.Contains(config.Content, "0.0.0.0:8080") || !strings.Contains(in.RuntimeCommand, config.Content) {
				t.Fatalf("启动文件与所显示的配置不一致：%s", config.Content)
			}
		}
	}
}

func TestRuntimeProjectDirectoryCanBeCreatedEmpty(t *testing.T) {
	base := t.TempDir()
	policy, err := pathsafe.New(filepath.Join(base, "panel"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	m := Module{db: db, cfg: config.Config{SiteRoot: base}, policy: policy}
	for _, runtime := range []string{"python", "nodejs", "go", "java"} {
		t.Run(runtime, func(t *testing.T) {
			in := input{
				ProjectType: runtime, Type: "proxy", Name: runtime,
				Root:               filepath.Join(base, runtime),
				RuntimeEnvironment: "env",
			}
			row, err := m.validate(in, store.Website{ID: store.ID()})
			if err != nil {
				t.Fatal(err)
			}
			if row.RuntimeHostPort <= 0 || row.RuntimeHostPort > 65535 {
				t.Fatalf("创建项目时应预设本机端口，实际为 %d", row.RuntimeHostPort)
			}
			if err := m.createSiteRecord(&row); err != nil {
				t.Fatal(err)
			}
			var saved store.Website
			if err := db.First(&saved, "id = ?", row.ID).Error; err != nil {
				t.Fatal(err)
			}
			updated, err := m.validate(in, saved)
			if err != nil || saved.RuntimeHostPort != row.RuntimeHostPort || updated.RuntimeHostPort != row.RuntimeHostPort {
				t.Fatalf("读取并保存项目时应沿用本机端口 %d，实际为 %d / %d：%v", row.RuntimeHostPort, saved.RuntimeHostPort, updated.RuntimeHostPort, err)
			}
			if row.RuntimeCommand != "" || row.RuntimePort != 0 || row.RuntimeLaunch != "" {
				t.Fatal("添加项目时应允许稍后配置启动方式")
			}
			if len(siteServers(row)) != 0 {
				t.Fatal("未绑定域名的项目不应生成监听配置")
			}
			cleanup, err := prepareRoot(&row, base, "")
			if err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(row.Root)
			if err != nil || len(entries) != 0 {
				t.Fatalf("项目目录应为空：%v %v", entries, err)
			}
			if runtime == "python" {
				in.RuntimeLaunch, in.RuntimeEntry, in.RuntimePort = "gunicorn", "app:app", 8000
				in.RuntimeAutoStart = true
				if _, err := m.validate(in, row); err == nil {
					t.Fatal("入口文件不存在时应拒绝保存")
				}
				entry := filepath.Join(row.Root, "app.py")
				if err := os.WriteFile(entry, nil, 0644); err != nil {
					t.Fatal(err)
				}
				configured, err := m.validate(in, row)
				if err != nil || configured.RuntimeEntry != in.RuntimeEntry || !strings.Contains(configured.RuntimeCommand, "gunicorn") {
					t.Fatalf("无法配置入口文件：%v", err)
				}
				if !configured.RuntimeAutoStart {
					t.Fatal("Python 项目应保留开机自启动设置")
				}
				if err := os.Remove(entry); err != nil {
					t.Fatal(err)
				}
			} else if runtime == "go" {
				for _, tc := range []struct {
					file, command, want string
					mode                os.FileMode
				}{
					{"main.go", "", goSourceCommand, 0644},
					{"main.go", goBinaryCommand, goSourceCommand, 0644},
					{"main.go", "go run . --config app.yaml", "go run . --config app.yaml", 0644},
					{"app", goSourceCommand, goBinaryCommand, 0755},
					{"app", "", "", 0644},
				} {
					entry := filepath.Join(row.Root, tc.file)
					if err := os.WriteFile(entry, nil, tc.mode); err != nil {
						t.Fatal(err)
					}
					in.RuntimeFile, in.RuntimeCommand, in.RuntimePort = tc.file, tc.command, 8000
					configured, err := m.validate(in, row)
					if tc.want == "" {
						if err == nil {
							t.Fatal("没有执行权限的二进制文件通过校验")
						}
					} else if err != nil || configured.RuntimeCommand != tc.want {
						t.Fatalf("%s 的启动命令为 %q，预期 %q：%v", tc.file, configured.RuntimeCommand, tc.want, err)
					}
					if err := os.Remove(entry); err != nil {
						t.Fatal(err)
					}
				}
			}
			cleanup()
			if _, err := os.Stat(row.Root); !os.IsNotExist(err) {
				t.Fatalf("项目目录应在创建失败时清理：%v", err)
			}
		})
	}
}
