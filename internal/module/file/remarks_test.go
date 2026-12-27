package file

import (
	"os"
	"path/filepath"
	"testing"

	"ezpanel/internal/localize"
)

func TestPanelInstallRemarks(t *testing.T) {
	m, root := fixture(t)
	install, err := filepath.EvalSymlinks(m.cfg.InstallDir)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "custom-install")
	if err := os.Symlink(install, alias); err != nil {
		t.Fatal(err)
	}
	m.cfg.InstallDir = alias
	trash := filepath.Join(install, "trash")
	config := filepath.Join(install, "data", "config.yaml")
	if err := m.db.Create(&fileNote{Path: config, Remark: "My config note"}).Error; err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		entry  Entry
		zh, en string
	}{
		{Entry{Path: alias, LinkIsDir: true}, "EzPanel 安装目录", "EzPanel installation directory"},
		{Entry{Path: trash, IsDir: true, Protected: true}, "文件回收站存储，请从「文件 → 回收站」管理", "Deleted files. Manage them from Files → Trash."},
		{Entry{Path: config, Protected: true}, "My config note", "My config note"},
		{Entry{Path: filepath.Join(install, "data", "panel.db"), Protected: true}, "EzPanel 自身的数据库", "EzPanel’s internal database"},
		{Entry{Path: filepath.Join(install, "apps", "mysql", "instance", "data"), IsDir: true}, "此数据库实例的原始数据", "Raw data for this database instance"},
		{Entry{Path: filepath.Join(install, "apps", "memcached", "instance", "data"), IsDir: true}, "", ""},
		{Entry{Path: filepath.Join(install, "apps", "mysql", "instance", "data", "extra"), IsDir: true}, "", ""},
		{Entry{Path: filepath.Join(install+"-other", "trash"), IsDir: true}, "", ""},
	}
	rows := make([]Entry, len(cases))
	for i, tc := range cases {
		rows[i] = tc.entry
	}
	for _, locale := range []localize.Locale{localize.Chinese, localize.English} {
		if err := m.loadRemarks(rows, locale); err != nil {
			t.Fatal(err)
		}
		for i, tc := range cases {
			want := tc.zh
			if locale == localize.English {
				want = tc.en
			}
			if rows[i].Remark != want || rows[i].RemarkReadonly || rows[i].Protected != tc.entry.Protected {
				t.Errorf("%s %s: remark=%q, want %q, readonly=%v, protected=%v", locale, rows[i].Path, rows[i].Remark, want, rows[i].RemarkReadonly, rows[i].Protected)
			}
		}
	}
}
