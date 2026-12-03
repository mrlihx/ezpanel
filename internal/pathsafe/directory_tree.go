package pathsafe

import (
	"io/fs"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// 遍历逐级使用已打开的目录，禁止任何一级路径经符号链接重定向。
type DirectoryTree struct{ Root *os.File }

func (t DirectoryTree) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	parent := t.Root
	parts := strings.Split(name, "/")
	for i, part := range parts {
		flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
		if i < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		}
		fd, err := unix.Openat(int(parent.Fd()), part, flags, 0)
		if parent != t.Root {
			parent.Close()
		}
		if err != nil {
			return nil, &fs.PathError{Op: "open", Path: name, Err: err}
		}
		parent = os.NewFile(uintptr(fd), part)
	}
	return parent, nil
}
