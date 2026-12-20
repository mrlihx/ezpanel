package pkgmgr

import (
	"strings"
	"testing"
)

func TestDefaultMySQLTuningProfile(t *testing.T) {
	const gb = 1024 * 1024 * 1024
	tiers := []struct {
		bytes      uint64
		wantKey    string
		wantPoolMB int
		wantConn   int
	}{
		{1 * gb, "1-2g", 128, 100},
		{2 * gb, "2-4g", 256, 200},
		{4 * gb, "4-8g", 512, 300},
		{8 * gb, "8-16g", 2048, 500},
		{16 * gb, "16-32g", 4096, 800},
		{32 * gb, "32-48g", 8192, 1000},
		{48 * gb, "48-64g", 12288, 1500},
		{64 * gb, "64-96g", 16384, 2000},
		{96 * gb, "96-128g", 24576, 2500},
		{128 * gb, "128-256g", 32768, 3000},
	}
	for _, tc := range tiers {
		p := DefaultMySQLTuningProfile(tc.bytes)
		if p.Key != tc.wantKey || p.InnoDBBufferPoolMB != tc.wantPoolMB || p.MaxConnections != tc.wantConn {
			t.Errorf("bytes=%d: got %+v", tc.bytes, p)
		}
		if (int64(p.BinlogCacheSizeKB)<<10)%4096 != 0 {
			t.Errorf("binlog_cache_size must be a multiple of 4096 bytes: %+v", p)
		}
		cfg := renderDefaultMySQLConfig(p)
		for _, want := range []string{"[mysqld]", "log-bin = mysql-bin", "innodb_buffer_pool_size =", "max_connections ="} {
			if !strings.Contains(cfg, want) {
				t.Errorf("rendered my.cnf missing %q", want)
			}
		}
	}
}
