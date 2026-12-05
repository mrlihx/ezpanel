package file

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"ezpanel/internal/auth"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/store"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/net/webdav"
)

func (m *Module) serveWebDAV(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Ezpanel-Dav")), []byte(m.webDAV.proxyKey())) != 1 {
		http.NotFound(w, r)
		return
	}
	id, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/webdav/"), "/")
	var share webDAVShare
	db := m.db.WithContext(r.Context())
	var user store.User
	if !strings.HasPrefix(r.URL.Path, "/webdav/") || id == "" ||
		db.First(&share, "id = ? AND origin = ?", id, r.Header.Get("X-Ezpanel-Dav-Origin")).Error != nil ||
		db.First(&user, share.UserID).Error != nil || !auth.UserHasFilePermission(user) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if share.Auth {
		if user.Role != "" && user.Role != "admin" {
			http.NotFound(w, r)
			return
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != share.Username || bcrypt.CompareHashAndPassword([]byte(share.PasswordHash), []byte(password)) != nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="EzPanel WebDAV"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	} else {
		if m.checkSharePath(share.Directory) != nil {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case "GET", "HEAD", "OPTIONS", "PROPFIND":
		default:
			w.Header().Set("Allow", "GET, HEAD, OPTIONS, PROPFIND")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
	}
	if real, err := m.webDAVDirectory(share.Directory); err != nil || real != share.Directory {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(share.Directory)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil || shareIdentity(info) != share.DirectoryID {
		http.NotFound(w, r)
		return
	}
	prefix := "/webdav/" + id
	if r.URL.Path == prefix {
		http.Redirect(w, r, prefix+"/", http.StatusPermanentRedirect)
		return
	}
	if r.Method == "OPTIONS" && !share.Auth {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS, PROPFIND")
		w.Header().Set("DAV", "1")
		return
	}
	if r.Method == "PROPFIND" && r.Header.Get("Depth") != "0" {
		r.Header.Set("Depth", "1")
	}
	if r.Method == "PUT" {
		limit := share.UploadMiB << 20
		if r.ContentLength > limit {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		// 先接收完整文件，超限或上传中断时保留原文件。
		temp, err := os.CreateTemp(m.cfg.Layout().TempDir(), "ezpanel-webdav-*")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		defer os.Remove(temp.Name())
		defer temp.Close()
		length, err := io.Copy(temp, http.MaxBytesReader(w, r.Body, limit))
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, err := temp.Seek(0, io.SeekStart); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		r.Body, r.ContentLength = temp, length
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	}
	actual, ok := m.webDAV.locks.Load(id)
	if !ok {
		actual, _ = m.webDAV.locks.LoadOrStore(id, webdav.NewMemLS())
	}
	if r.Method == "POST" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	owner := info.Sys().(*syscall.Stat_t)
	handler := webdav.Handler{
		Prefix:     prefix,
		FileSystem: davTree{root: root, public: !share.Auth, device: uint64(owner.Dev)},
		LockSystem: actual.(webdav.LockSystem),
	}
	handler.ServeHTTP(w, r)
}

type davTree struct {
	root   *os.Root
	public bool
	device uint64
}

func (d davTree) permitted(name string) bool {
	return !d.public || (!strings.HasPrefix(name, ".") && !strings.HasSuffix(strings.ToLower(name), ".key") &&
		!strings.EqualFold(name, "config.yaml") && !strings.EqualFold(name, "panel.db") && !strings.EqualFold(name, "waf.db"))
}

func (d davTree) name(path string, mutate bool) (string, error) {
	clean := strings.Trim(path, "/")
	if clean == "" {
		if mutate {
			return "", os.ErrPermission
		}
		return ".", nil
	}
	current := ""
	for _, part := range strings.Split(clean, "/") {
		if part == "" || part == "." || part == ".." || !d.permitted(part) {
			return "", os.ErrPermission
		}
		current = filepath.Join(current, part)
		info, err := d.root.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !d.allowed(info) {
			return "", os.ErrPermission
		}
	}
	return current, nil
}

func (d davTree) allowed(info os.FileInfo) bool {
	stat := info.Sys().(*syscall.Stat_t)
	return uint64(stat.Dev) == d.device && (info.IsDir() || (info.Mode().IsRegular() && stat.Nlink == 1))
}

// 面板的 umask 不应覆盖共享目录自己的属主和访问权限。
func (d davTree) applyParentPermissions(file *os.File, name string, mask os.FileMode) error {
	parent, err := d.root.Stat(filepath.Dir(name))
	if err != nil {
		return err
	}
	owner := parent.Sys().(*syscall.Stat_t)
	if err := file.Chown(int(owner.Uid), int(owner.Gid)); err != nil {
		return err
	}
	return file.Chmod(parent.Mode().Perm() & mask)
}

func (d davTree) OpenFile(_ context.Context, path string, flag int, perm os.FileMode) (webdav.File, error) {
	writing := flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC) != 0
	name, err := d.name(path, writing)
	if err != nil {
		return nil, err
	}
	flags := flag&^os.O_TRUNC | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	var file *os.File
	if d.public {
		if writing {
			return nil, os.ErrPermission
		}
		base, err := d.root.Open(".")
		if err != nil {
			return nil, err
		}
		defer base.Close()
		opened, openErr := (pathsafe.DirectoryTree{Root: base}).Open(name)
		if openErr != nil {
			return nil, openErr
		}
		file = opened.(*os.File)
	} else if flag&os.O_CREATE != 0 {
		file, err = d.root.OpenFile(name, flags|os.O_EXCL, perm)
		if err == nil {
			if err := d.applyParentPermissions(file, name, perm&0666); err != nil {
				file.Close()
				_ = d.root.Remove(name)
				return nil, err
			}
		} else if errors.Is(err, os.ErrExist) && flag&os.O_EXCL == 0 {
			file, err = d.root.OpenFile(name, flags&^os.O_CREATE, perm)
		}
	} else {
		file, err = d.root.OpenFile(name, flags, perm)
	}
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && !d.allowed(info) {
		err = os.ErrPermission
	}
	if err == nil && flag&os.O_TRUNC != 0 {
		err = file.Truncate(0)
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	return davFile{File: file, tree: d}, nil
}

func (d davTree) Stat(ctx context.Context, path string) (os.FileInfo, error) {
	if d.public {
		f, err := d.OpenFile(ctx, path, os.O_RDONLY, 0)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return f.Stat()
	}
	name, err := d.name(path, false)
	if err != nil {
		return nil, err
	}
	return d.root.Lstat(name)
}

func (d davTree) Mkdir(_ context.Context, path string, perm os.FileMode) error {
	name, err := d.name(path, true)
	if err != nil {
		return err
	}
	if err := d.root.Mkdir(name, perm); err != nil {
		return err
	}
	dir, err := d.root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err == nil {
		defer dir.Close()
		err = d.applyParentPermissions(dir, name, perm.Perm())
	}
	if err != nil {
		_ = d.root.Remove(name)
	}
	return err
}

func (d davTree) RemoveAll(ctx context.Context, path string) error {
	name, err := d.name(path, true)
	if err != nil {
		return err
	}
	// 先确认树中没有跨设备目录，再动文件。符号链接只作为链接删除。
	err = fs.WalkDir(d.root.FS(), filepath.ToSlash(name), func(_ string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !d.allowed(info) {
				return os.ErrPermission
			}
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		if _, statErr := d.root.Lstat(name); errors.Is(statErr, fs.ErrNotExist) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	return d.root.RemoveAll(name)
}

func (d davTree) Rename(_ context.Context, oldPath, newPath string) error {
	oldName, err := d.name(oldPath, true)
	if err != nil {
		return err
	}
	newName, err := d.name(newPath, true)
	if err != nil {
		return err
	}
	return d.root.Rename(oldName, newName)
}

type davFile struct {
	*os.File
	tree davTree
}

func (f davFile) Readdir(n int) ([]os.FileInfo, error) {
	entries, err := f.File.Readdir(n)
	kept := entries[:0]
	for _, entry := range entries {
		if f.tree.permitted(entry.Name()) && f.tree.allowed(entry) {
			kept = append(kept, entry)
		}
	}
	return kept, err
}
