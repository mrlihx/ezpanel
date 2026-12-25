package file

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

var ErrTransferSkipped = errors.New("transfer skipped")

func (m *Module) nodeTransferRoutes(r *gin.RouterGroup) {
	g := r.Group("/transfer", func(c *gin.Context) { auth.RequireAdminSession(c) })
	g.POST("/staging", func(c *gin.Context) {
		dir, err := m.NewTransferStaging()
		if err != nil {
			fail(c, err)
			return
		}
		response.OK(c, gin.H{"dir": dir})
	})
	for _, method := range []string{"PATCH", "DELETE"} {
		g.Handle(method, "/staging/:id", func(c *gin.Context) {
			id := c.Param("id")
			if !strings.HasPrefix(id, "transfer-") || !nameValid(id) {
				response.FailEvent(c, response.Invalid, "api.invalid_transfer_staging_dir")
				return
			}
			dir := filepath.Join(m.transferRoot(), id)
			var err error
			if method == "PATCH" {
				err = m.RenewTransferStaging(dir)
			} else {
				err = os.RemoveAll(dir)
			}
			if err != nil {
				fail(c, err)
				return
			}
			response.OK(c, nil)
		})
	}
	g.POST("/destination", func(c *gin.Context) {
		var in struct {
			Dir string `json:"dir"`
		}
		if !response.Bind(c, &in) {
			return
		}
		if err := m.PrepareTransferDir(in.Dir); err != nil {
			fail(c, err)
			return
		}
		response.OK(c, nil)
	})
	g.POST("/empty-file", func(c *gin.Context) {
		var in struct {
			Path      string `json:"path"`
			Overwrite bool   `json:"overwrite"`
		}
		if !response.Bind(c, &in) {
			return
		}
		err := m.atomic(c.Request.Context(), in.Path, strings.NewReader(""), in.Overwrite, 0, 0755)
		if err != nil && (in.Overwrite || !errors.Is(err, errConflict)) {
			fail(c, err)
			return
		}
		response.OK(c, gin.H{"skipped": errors.Is(err, errConflict)})
	})
}

func (m *Module) transferRoot() string {
	return filepath.Join(m.cfg.DataDir(), "node-transfers")
}

func (m *Module) NewTransferStaging() (string, error) {
	root := m.transferRoot()
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, "transfer-")
}

func (m *Module) RenewTransferStaging(dir string) error {
	m.transferMu.Lock()
	defer m.transferMu.Unlock()
	now := time.Now()
	return os.Chtimes(dir, now, now)
}

func (m *Module) RunTransferCleanup(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		m.cleanupTransferStaging(time.Now().Add(-24 * time.Hour))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Module) cleanupTransferStaging(cutoff time.Time) {
	root := m.transferRoot()
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		slog.Warn("node transfer staging scan", "error", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "transfer-") {
			continue
		}
		m.transferMu.Lock()
		dir := filepath.Join(root, entry.Name())
		if info, err := os.Stat(dir); err == nil && info.ModTime().Before(cutoff) {
			if err := os.RemoveAll(dir); err != nil {
				slog.Warn("node transfer staging cleanup", "directory", entry.Name(), "error", err)
			}
		}
		m.transferMu.Unlock()
	}
}

func (m *Module) PrepareTransferDir(dir string) error {
	resolved, err := m.policy.Check(dir, true)
	if err != nil {
		return err
	}
	return os.MkdirAll(resolved, 0755)
}

func (m *Module) TransferSource(path string) (string, os.FileInfo, error) {
	source, err := m.policy.Check(path, false)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(source)
	if err != nil {
		return "", nil, err
	}
	if info.IsDir() {
		if err := m.policy.CheckTree(source); err != nil {
			return "", nil, err
		}
	} else if !info.Mode().IsRegular() {
		return "", nil, errArchiveSpecial
	}
	return source, info, nil
}

func (m *Module) PackTransfer(ctx context.Context, source, name, archive string) error {
	root, err := filepath.EvalSymlinks(m.transferRoot())
	if err != nil {
		root = filepath.Clean(m.transferRoot())
	}
	out, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(writeArchive(ctx, out, []string{source}, "tar.gz", "", root, name), out.Close())
}

func (m *Module) DeliverTransfer(ctx context.Context, source, dest string, extract, overwrite bool) error {
	if extract {
		return m.extractWithOptions(ctx, source, dest, extraction{
			Encoding: "UTF-8", DirMode: 0755, UID: -1, GID: -1,
			Overwrite: overwrite, SkipExisting: !overwrite, transfer: true,
		})
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	err = m.atomic(ctx, dest, in, overwrite, info.Size(), 0755)
	if !overwrite && errors.Is(err, errConflict) {
		return ErrTransferSkipped
	}
	return err
}
