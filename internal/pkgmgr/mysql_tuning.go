package pkgmgr

import (
	"fmt"

	"github.com/shirou/gopsutil/v3/mem"
)

type MySQLTuningProfile struct {
	Key                   string
	TableOpenCache        int
	ThreadCacheSize       int
	KeyBufferSizeMB       int
	TmpTableSizeMB        int
	InnoDBBufferPoolMB    int
	InnoDBLogBufferSizeMB int
	MaxConnections        int
	SortBufferSizeKB      int
	ReadBufferSizeKB      int
	ReadRndBufferSizeKB   int
	JoinBufferSizeKB      int
	ThreadStackKB         int
	BinlogCacheSizeKB     int
}

// DefaultMySQLTuningProfile selects a balanced MySQL performance profile based on host RAM in bytes.
func DefaultMySQLTuningProfile(totalBytes uint64) MySQLTuningProfile {
	gb := float64(totalBytes) / (1024 * 1024 * 1024)
	switch {
	case gb >= 120:
		return MySQLTuningProfile{"128-256g", 4096, 512, 1024, 2048, 32768, 256, 3000, 4096, 2048, 2048, 2048, 256, 256}
	case gb >= 90:
		return MySQLTuningProfile{"96-128g", 4096, 512, 512, 1024, 24576, 128, 2500, 4096, 2048, 1024, 2048, 256, 128}
	case gb >= 60:
		return MySQLTuningProfile{"64-96g", 4096, 512, 512, 1024, 16384, 128, 2000, 2048, 2048, 1024, 1024, 256, 128}
	case gb >= 44:
		return MySQLTuningProfile{"48-64g", 4096, 256, 512, 512, 12288, 64, 1500, 2048, 2048, 1024, 1024, 256, 128}
	case gb >= 28:
		return MySQLTuningProfile{"32-48g", 2048, 256, 256, 512, 8192, 64, 1000, 2048, 2048, 1024, 1024, 256, 128}
	case gb >= 14:
		return MySQLTuningProfile{"16-32g", 2048, 256, 256, 256, 4096, 64, 800, 2048, 2048, 1024, 1024, 256, 64}
	case gb >= 7:
		return MySQLTuningProfile{"8-16g", 1024, 128, 128, 256, 2048, 32, 500, 1024, 1024, 512, 512, 256, 64}
	case gb >= 3.5:
		return MySQLTuningProfile{"4-8g", 512, 64, 64, 128, 512, 16, 300, 1024, 1024, 256, 256, 256, 32}
	case gb >= 1.7:
		return MySQLTuningProfile{"2-4g", 256, 32, 32, 64, 256, 16, 200, 512, 512, 256, 256, 256, 32}
	default:
		return MySQLTuningProfile{"1-2g", 128, 16, 16, 32, 128, 8, 100, 256, 256, 256, 256, 256, 32}
	}
}

func HostMySQLTuningProfile() MySQLTuningProfile {
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil && vm.Total > 0 {
		return DefaultMySQLTuningProfile(vm.Total)
	}
	return DefaultMySQLTuningProfile(2 * 1024 * 1024 * 1024)
}

func renderDefaultMySQLConfig(p MySQLTuningProfile) string {
	return fmt.Sprintf(`[mysqld]
log-bin = mysql-bin
server-id = 1
table_open_cache = %d
thread_cache_size = %d
key_buffer_size = %d
tmp_table_size = %d
innodb_buffer_pool_size = %d
innodb_log_buffer_size = %d
max_connections = %d
sort_buffer_size = %d
read_buffer_size = %d
read_rnd_buffer_size = %d
join_buffer_size = %d
thread_stack = %d
binlog_cache_size = %d
`,
		p.TableOpenCache,
		p.ThreadCacheSize,
		int64(p.KeyBufferSizeMB)<<20,
		int64(p.TmpTableSizeMB)<<20,
		int64(p.InnoDBBufferPoolMB)<<20,
		int64(p.InnoDBLogBufferSizeMB)<<20,
		p.MaxConnections,
		int64(p.SortBufferSizeKB)<<10,
		int64(p.ReadBufferSizeKB)<<10,
		int64(p.ReadRndBufferSizeKB)<<10,
		int64(p.JoinBufferSizeKB)<<10,
		int64(p.ThreadStackKB)<<10,
		int64(p.BinlogCacheSizeKB)<<10,
	)
}
