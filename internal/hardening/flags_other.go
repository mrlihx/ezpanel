//go:build !linux

package hardening

import (
	"fmt"
	"os"
	"syscall"

	"ezpanel/internal/localize"
)

func identity(fi os.FileInfo) (uint32, uint32, string) {
	s, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, ""
	}
	return s.Uid, s.Gid, fmt.Sprintf("%d:%d", s.Dev, s.Ino)
}
func fileFlags(string, *uint32) (uint32, string, error) {
	return 0, "", localize.Error("error.file_properties_protection_only_supports_linux")
}
