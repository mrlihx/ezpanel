package pkgmgr

import (
	"strings"
	"testing"
)

func TestDefaultPHPFPMProfile(t *testing.T) {
	const gb = 1024 * 1024 * 1024
	tiers := []struct {
		bytes       uint64
		wantPM      string
		wantMax     int
		wantStart   int
		wantMin     int
		wantMaxSpar int
	}{
		{512 * 1024 * 1024, "ondemand", 15, 5, 3, 10},
		{1 * gb, "dynamic", 25, 6, 4, 15},
		{2 * gb, "dynamic", 50, 12, 8, 30},
		{4 * gb, "dynamic", 100, 25, 15, 60},
		{8 * gb, "dynamic", 180, 40, 25, 100},
		{16 * gb, "dynamic", 300, 60, 40, 160},
		{32 * gb, "dynamic", 500, 100, 60, 260},
		{48 * gb, "dynamic", 700, 140, 80, 360},
		{64 * gb, "dynamic", 900, 180, 100, 460},
		{96 * gb, "dynamic", 1200, 240, 140, 600},
		{128 * gb, "dynamic", 1600, 320, 180, 800},
	}
	for _, tc := range tiers {
		p := DefaultPHPFPMProfile(tc.bytes)
		if p.PM != tc.wantPM || p.MaxChildren != tc.wantMax || p.StartServers != tc.wantStart || p.MinSpareServers != tc.wantMin || p.MaxSpareServers != tc.wantMaxSpar {
			t.Errorf("bytes=%d: got %+v", tc.bytes, p)
		}
		if p.MinSpareServers < 1 || p.MinSpareServers > p.StartServers || p.StartServers > p.MaxSpareServers || p.MaxSpareServers > p.MaxChildren {
			t.Errorf("invalid dynamic invariants for %+v", p)
		}
	}
}

func TestRenderPHPInfoHTML(t *testing.T) {
	raw := "phpinfo()\nPHP Version => 8.5.12\n\nSystem => Linux host 6.8\nBuild Date => Oct 21 2026\n\nCore\nDirective => Local Value => Master Value\nmemory_limit => 128M => 128M\n"
	out := renderPHPInfoHTML("8.5.12", raw)
	for _, want := range []string{"PHP Version 8.5.12", "System", "Linux host 6.8", "<h2>Core</h2>", "memory_limit", "128M"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered HTML missing %q", want)
		}
	}
}
