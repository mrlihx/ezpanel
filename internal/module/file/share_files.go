package file

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"ezpanel/internal/pathsafe"
)

func (m *Module) checkSharePath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return pathsafe.ErrProtected
	}
	cfg := m.cfg.Current()
	allowed := cfg.SiteRoot != "" && pathsafe.Contains(cfg.SiteRoot, path)
	for _, root := range cfg.ShareRoots {
		allowed = allowed || pathsafe.Contains(root, path)
	}
	if !allowed {
		return errShareOutsideRoots
	}
	install, err := m.policy.Check(m.cfg.InstallDir, false)
	if err != nil {
		return err
	}
	protected := []string{install, cfg.BackupRoot, "/etc", "/proc", "/sys", "/dev", "/run", "/boot", "/root", "/var/run", "/var/lib/docker", "/var/lib/containerd", "/private/etc", "/private/var/run"}
	for _, root := range protected {
		if root != "" && (pathsafe.Contains(root, path) || pathsafe.Contains(path, root)) {
			return pathsafe.ErrProtected
		}
	}
	for _, name := range strings.Split(path, "/") {
		name = strings.ToLower(name)
		switch name {
		case ".ssh", ".gnupg", ".env", ".aws", ".kube", ".docker", ".git", "config.yaml", "panel.db", "waf.db":
			return pathsafe.ErrProtected
		}
		if strings.HasPrefix(name, ".env.") && name != ".env.example" || strings.HasSuffix(name, ".key") {
			return pathsafe.ErrProtected
		}
	}
	return nil
}

var errShareOutsideRoots = errors.New("只允许分享默认建站目录或 shareRoots 配置的目录中的文件")

func (m *Module) openShareObject(path string) (*os.File, os.FileInfo, error) {
	if err := m.checkSharePath(path); err != nil {
		return nil, nil, err
	}
	root, err := os.Open("/")
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	file, err := (pathsafe.DirectoryTree{Root: root}).Open(strings.TrimPrefix(path, "/"))
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.IsDir() && !info.Mode().IsRegular() {
		err = errors.New("仅支持分享普通文件或目录")
	}
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file.(*os.File), info, nil
}

func shareIdentity(info os.FileInfo) string {
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%x:%x", stat.Dev, stat.Ino)
}
