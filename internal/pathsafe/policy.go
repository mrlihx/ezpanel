package pathsafe

import (
	"os"
	"path/filepath"
	"strings"

	"ezpanel/internal/localize"
)

var ErrProtected = localize.Error("error.protected_path")

type Policy struct {
	install               string
	roots                 []string
	manageInstall         bool
	readInstall           bool
	authorizeInstallWrite func() bool
}

func Contains(root, path string) bool {
	r, e := filepath.Rel(root, path)
	return e == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}
func New(install string) (*Policy, error) {
	if !filepath.IsAbs(install) {
		return nil, localize.Error("error.install_directory_must_be_absolute_path")
	}
	real, e := resolve(install)
	if e != nil {
		return nil, e
	}
	p := &Policy{install: real}
	for _, s := range []string{"/", "/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/proc", "/root", "/sbin", "/sys", "/usr", "/var"} {
		p.roots = append(p.roots, s)
		if r, e := filepath.EvalSymlinks(s); e == nil {
			p.roots = append(p.roots, r)
		}
	}
	return p, nil
}

func NewFileManager(install string) (*Policy, error) {
	p, err := New(install)
	if err != nil {
		return nil, err
	}
	p.manageInstall = true
	return p, nil
}

func (p *Policy) ForInteractiveFiles(authorizeWrite func() bool) *Policy {
	policy := *p
	policy.readInstall = true
	policy.authorizeInstallWrite = authorizeWrite
	return &policy
}

func (p *Policy) InInstall(path string) bool { return Contains(p.install, path) }

func (p *Policy) canWriteInstall() bool {
	return p.manageInstall || p.authorizeInstallWrite != nil && p.authorizeInstallWrite()
}

// 新路径从最近存在的父目录解析，不能经父链接写入面板目录。
func resolve(path string) (string, error) {
	r, e := filepath.EvalSymlinks(path)
	if e == nil {
		return r, nil
	}
	if !os.IsNotExist(e) {
		return "", e
	}
	// ENOENT也可能来自悬空链接，不能把已有链接当成待创建的普通文件。
	if _, err := os.Lstat(path); err == nil {
		return "", e
	} else if !os.IsNotExist(err) {
		return "", err
	}
	parent := filepath.Dir(path)
	if parent == path {
		return "", e
	}
	r, e = resolve(parent)
	if e != nil {
		return "", e
	}
	return filepath.Join(r, filepath.Base(path)), nil
}
func (p *Policy) check(path string, write, follow bool) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "", localize.Error("error.the_path_must_be_absolute")
	}
	path = filepath.Clean(path)
	var real string
	var e error
	if follow {
		real, e = resolve(path)
	} else {
		var parent string
		parent, e = resolve(filepath.Dir(path))
		real = filepath.Join(parent, filepath.Base(path))
	}
	if e != nil {
		return "", e
	}
	if p.InInstall(real) || p.InInstall(path) {
		if p.readInstall {
			if !p.InInstall(real) || write && !p.canWriteInstall() || p.sensitive(real) || (path != real && p.sensitive(path)) {
				return "", ErrProtected
			}
		} else if !p.manageInstall {
			return "", ErrProtected
		}
	}
	if write {
		if real != p.install && Contains(real, p.install) {
			return "", ErrProtected
		}
		for _, r := range p.roots {
			if real == r {
				return "", ErrProtected
			}
		}
	}
	return real, nil
}
func (p *Policy) Check(path string, write bool) (string, error) { return p.check(path, write, true) }
func (p *Policy) CheckLink(path string, write bool) (string, error) {
	return p.check(path, write, false)
}

func (p *Policy) List(path string) (string, error) { return p.Check(path, false) }
func (p *Policy) CheckTree(path string) error {
	real, e := p.Check(path, false)
	if e != nil {
		return e
	}
	if (!p.manageInstall || real != p.install) && Contains(real, p.install) {
		return ErrProtected
	}
	if p.readInstall && p.InInstall(real) {
		if !p.canWriteInstall() || real == p.install {
			return ErrProtected
		}
		return filepath.WalkDir(real, func(path string, _ os.DirEntry, err error) error {
			if path == real && os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if p.sensitive(path) {
				return ErrProtected
			}
			return nil
		})
	}
	for _, r := range []string{"/proc", "/sys", "/dev"} {
		if Contains(real, r) || Contains(r, real) {
			return ErrProtected
		}
	}
	return nil
}
