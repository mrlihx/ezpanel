//go:build linux || darwin

package plugin

import (
	"os"
	"path/filepath"
	"syscall"

	"ezpanel/internal/localize"
)

// 从文件直至根目录检查所有权，避免插件替换父目录中的可执行文件。
func protectedExecutable(p string) error {
	for {
		info, e := os.Stat(p)
		if e != nil {
			return e
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 || info.Mode().Perm()&0022 != 0 {
			return localize.Error("error.commands_and_parent_directories_must_be_held")
		}
		if p == "/" {
			return nil
		}
		p = filepath.Dir(p)
	}
}
