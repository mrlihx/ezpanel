package geoip

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"

	"ezpanel/internal/localize"
)

var xdbOrigins = [...]string{
	"https://raw.githubusercontent.com/lionsoul2014/ip2region/master/data/",
	"https://gitee.com/lionsoul/ip2region/raw/master/data/",
}

type xdbCache struct {
	origin string
	etag   string
}

const xdbRefresh = 7 * 24 * time.Hour
const xdbMaxDownload = 128 << 20

func updateDatabases(ctx context.Context, dir string, updated [2]time.Time) {
	client := &http.Client{
		Timeout: 3 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var caches [2]xdbCache
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		for i, source := range xdbFiles {
			if ctx.Err() != nil {
				return
			}
			if time.Since(updated[i]) < xdbRefresh {
				continue
			}
			cache, err := refreshXDB(ctx, client, dir, i, caches[i])
			caches[i] = cache
			if err != nil {
				if ctx.Err() == nil {
					slog.Warn("runtime.ip_attribute_database_update_failed", "file", source.name, "error", err)
				}
				continue
			}
			updated[i] = time.Now()
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

var xdbRefreshSlot = make(chan struct{}, 1)

// 下载与替换串行，手动同步与后台同步不会将较新的库换成旧库。
func refreshXDB(ctx context.Context, client *http.Client, dir string, index int, cache xdbCache) (xdbCache, error) {
	select {
	case xdbRefreshSlot <- struct{}{}:
		defer func() { <-xdbRefreshSlot }()
	case <-ctx.Done():
		return cache, ctx.Err()
	}
	source := xdbFiles[index]
	databases.RLock()
	var minDate uint32
	if reader := databases.xdb[index]; reader != nil {
		minDate = reader.createdAt
	}
	databases.RUnlock()
	var failures error
	for _, origin := range xdbOrigins {
		etag := ""
		if cache.origin == origin {
			etag = cache.etag
		}
		reader, nextETag, err := downloadXDB(ctx, client, origin, filepath.Join(dir, source.name), source.version, minDate, etag)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && cache.origin == origin {
				cache = xdbCache{}
			}
			failures = errors.Join(failures, err)
			continue
		}
		if reader != nil {
			databases.Lock()
			old := databases.xdb[index]
			databases.xdb[index] = reader
			databases.Unlock()
			if old != nil {
				old.Close()
			}
			notifyRegionChange()
			slog.Info("runtime.ip_place_of_origin_database_updated", "file", source.name)
		}
		return xdbCache{origin, nextETag}, nil
	}
	return cache, failures
}

func downloadXDB(ctx context.Context, client *http.Client, origin, path string, version *xdb.Version, minDate uint32, etag string) (*xdbReader, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+filepath.Base(path), nil)
	if err != nil {
		return nil, "", err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && etag != "" {
		now := time.Now()
		return nil, etag, os.Chtimes(path, now, now)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", localize.Error("error.download_source_returns_http", fmt.Sprintf("%d", resp.StatusCode))
	}
	if resp.ContentLength > xdbMaxDownload {
		return nil, "", localize.Error("error.database_exceeding_download_limit")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return nil, "", err
	}
	tmp, err := os.CreateTemp(dir, ".geoip-*.xdb")
	if err != nil {
		return nil, "", err
	}
	defer os.Remove(tmp.Name())
	size, writeErr := io.Copy(tmp, io.LimitReader(resp.Body, xdbMaxDownload+1))
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return nil, "", err
	}
	if size > xdbMaxDownload || resp.ContentLength >= 0 && size != resp.ContentLength {
		return nil, "", localize.Error("error.database_download_size_abnormal")
	}

	// 校验成功后才替换文件，查询随即切换到已打开的新版。
	reader, err := openXDB(tmp.Name(), version)
	if err != nil {
		return nil, "", err
	}
	if reader.createdAt < minDate {
		reader.Close()
		return nil, "", localize.Error("error.download_source_version_earlier_than_current_database")
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		reader.Close()
		return nil, "", err
	}
	return reader, resp.Header.Get("ETag"), nil
}

// SyncNow immediately downloads the latest GeoIP databases into dir/managed and reloads them.
func SyncNow(ctx context.Context, dir string) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	downloadDir := filepath.Join(dir, "managed")
	client := &http.Client{
		Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var allErrs []error
	databases.RLock()
	sourceEnabled := databases.qqwryEnabled
	databases.RUnlock()
	if sourceEnabled != nil && sourceEnabled() {
		if err := syncQQWry(ctx, downloadDir, true); err != nil {
			allErrs = append(allErrs, localize.Wrap("error.qqwry", 0, err))
		}
	}
	for i, source := range xdbFiles {
		if _, err := refreshXDB(ctx, client, downloadDir, i, xdbCache{}); err != nil {
			allErrs = append(allErrs, fmt.Errorf("%s: %w", source.name, err))
		}
	}
	debug.FreeOSMemory()
	return errors.Join(allErrs...)
}
