package file

import (
	"context"
	"ezpanel/internal/response"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	diskUsageTimeout  = 8 * time.Second
	diskUsageMaxDepth = 16
)

type DiskUsageItem struct {
	Name    string  `json:"name"`
	Path    string  `json:"path"`
	IsDir   bool    `json:"isDir"`
	Size    int64   `json:"size"`
	Percent float64 `json:"percent"`
}

func (m *Module) diskUsage(c *gin.Context) {
	dirPath, err := m.policy.List(c.Query("path"))
	if err != nil {
		fail(c, err)
		return
	}
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		fail(c, err)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), diskUsageTimeout)
	defer cancel()

	items := make([]DiskUsageItem, 0, len(entries))
	var totalSize int64
	truncated := false

	for _, entry := range entries {
		if ctx.Err() != nil {
			truncated = true
			break
		}
		fullPath := filepath.Join(dirPath, entry.Name())
		if isVirtualFSPath(fullPath) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		isDir := info.IsDir()
		var size int64
		if isDir {
			dirDev, hasDev := fileDevice(info)
			var subTrunc bool
			size, subTrunc = walkDirSize(ctx, fullPath, 1, dirDev, hasDev)
			if subTrunc {
				truncated = true
			}
		} else if info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			size = info.Size()
		}
		totalSize += size
		items = append(items, DiskUsageItem{
			Name:  entry.Name(),
			Path:  fullPath,
			IsDir: isDir,
			Size:  size,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Size != items[j].Size {
			return items[i].Size > items[j].Size
		}
		return items[i].Name < items[j].Name
	})

	if totalSize > 0 {
		for i := range items {
			pct := float64(items[i].Size) / float64(totalSize) * 100
			items[i].Percent = math.Round(pct*100) / 100
		}
	}

	response.OK(c, gin.H{
		"path":      dirPath,
		"totalSize": totalSize,
		"truncated": truncated,
		"items":     items,
	})
}

func isVirtualFSPath(path string) bool {
	cleaned := filepath.Clean(path)
	for _, prefix := range []string{"/proc", "/sys", "/dev"} {
		if cleaned == prefix || strings.HasPrefix(cleaned, prefix+"/") {
			return true
		}
	}
	return false
}

func fileDevice(info os.FileInfo) (uint64, bool) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), true
	}
	return 0, false
}

func walkDirSize(ctx context.Context, dir string, depth int, expectedDev uint64, hasDev bool) (int64, bool) {
	if ctx.Err() != nil {
		return 0, true
	}
	if isVirtualFSPath(dir) {
		return 0, false
	}
	if depth > diskUsageMaxDepth {
		return 0, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, false
	}
	var total int64
	truncated := false
	for _, entry := range entries {
		if ctx.Err() != nil {
			return total, true
		}
		fullPath := filepath.Join(dir, entry.Name())
		if isVirtualFSPath(fullPath) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			total += info.Size()
			continue
		}
		if info.IsDir() {
			if hasDev {
				if subDev, ok := fileDevice(info); ok && subDev != expectedDev {
					continue
				}
			}
			sub, subTrunc := walkDirSize(ctx, fullPath, depth+1, expectedDev, hasDev)
			total += sub
			if subTrunc {
				truncated = true
			}
		} else if info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	return total, truncated
}
