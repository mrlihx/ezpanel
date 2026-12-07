package pkgmgr

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
)

func TestBuildFPMImageIncludesDefaultExtensions(t *testing.T) {
	m := New()
	m.Configure(config.Config{InstallDir: t.TempDir()})
	m.LookPath = func(string) (string, error) { return "docker", nil }
	var dockerfile string
	m.Stream = func(_ context.Context, _ time.Duration, _ []string, _ func(string), _ string, args ...string) (executor.Result, error) {
		data, err := os.ReadFile(filepath.Join(args[len(args)-1], "Dockerfile"))
		dockerfile = string(data)
		return executor.Result{}, err
	}
	if _, err := m.buildFPMImage(t.Context(), "php-8.5", "php:8.5-fpm", "8.5.0", true, "", nil); err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(dockerfile, "extensions='")
	list, _, _ = strings.Cut(list, "'")
	want := []string{"bcmath", "sysvsem", "sockets", "soap", "shmop", "pcntl", "opcache", "intl", "gettext", "gd", "ftp"}
	if !slices.Equal(strings.Fields(list), want) {
		t.Fatalf("默认扩展为 %q，预期 %v", list, want)
	}
	if strings.Contains(dockerfile, "sed -i") {
		t.Fatal("默认安装不应重写 APT 源")
	}
	const mirror = "https://mirrors.ustc.edu.cn"
	if _, err := m.buildFPMImage(t.Context(), "php-8.5", "php:8.5-fpm", "8.5.0", true, mirror, nil); err != nil {
		t.Fatal(err)
	}
	source := strings.Index(dockerfile, mirror+"/debian")
	update := strings.Index(dockerfile, "apt-get update -o APT::Update::Error-Mode=any")
	if source < 0 || update <= source {
		t.Fatalf("APT 源必须在更新索引前应用：%s", dockerfile)
	}
	if _, err := m.buildFPMImage(t.Context(), "php-8.5", "php:8.5-fpm", "8.5.0", false, "", nil); err != nil {
		t.Fatal(err)
	}
	if want := "FROM php:8.5-fpm\nRUN docker-php-ext-install -j2 mysqli pdo_mysql\n"; dockerfile != want {
		t.Fatalf("升级镜像配置为 %q，预期 %q", dockerfile, want)
	}
}

func TestSelectPHPExtensionMirror(t *testing.T) {
	m := New()
	for _, tc := range []struct {
		id, mirror, want string
		invalid          bool
	}{
		{"php-8.4", "https://mirrors.ustc.edu.cn", "https://mirrors.ustc.edu.cn", false},
		{"php-8.4", "default", "", false},
		{"php-8.4", "", "", false},
		{"php-8.4", "https://other.example", "", true},
		{"mysql", "https://mirrors.ustc.edu.cn", "", true},
	} {
		choice, err := m.SelectSource(tc.id, SourceSelection{ExtensionMirror: tc.mirror})
		if (err != nil) != tc.invalid || !tc.invalid && choice.ExtensionMirror != tc.want {
			t.Errorf("SelectSource(%q, %q) = %+v, %v", tc.id, tc.mirror, choice, err)
		}
	}
}
