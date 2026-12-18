package geoip

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"

	"ezpanel/internal/localize"
)

const xdbRawGitHubBase = "https://raw.githubusercontent.com/lionsoul2014/ip2region/master/data/"

var githubAccelerators = [...]string{
	"https://gh-proxy.com",
	"https://ghproxy.net",
	"https://ghfast.top",
	"https://gh-proxy.org",
}

var (
	serverPublicIPMu sync.RWMutex
	serverPublicIPFn func(context.Context) string
	errorURLQueryRe  = regexp.MustCompile(`(https?://[^\s"'?]+)\?[^\s"']+`)
)

// SetServerPublicIP 注入获取本机公网 IP 的回调，用于按服务器所在地区选择下载源。
func SetServerPublicIP(fn func(context.Context) string) {
	serverPublicIPMu.Lock()
	serverPublicIPFn = fn
	serverPublicIPMu.Unlock()
}

// IsServerMainland 判断当前服务器公网 IP 是否位于中国大陆（不含港澳台）。
func IsServerMainland(ctx context.Context) bool {
	serverPublicIPMu.RLock()
	fn := serverPublicIPFn
	serverPublicIPMu.RUnlock()
	if fn == nil {
		return false
	}
	subCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ip := strings.TrimSpace(fn(subCtx))
	if ip == "" {
		return false
	}
	if RegionOf(ip) == RegionMainland {
		return true
	}
	detail := LookupDefault(ip)
	if detail.Country == "中国" || detail.Country == "China" || detail.Country == "中国大陆" {
		switch detail.Province {
		case "香港", "澳门", "台湾", "Hong Kong", "Macau", "Taiwan":
			return false
		default:
			return true
		}
	}
	return false
}

// buildGitHubDownloadURLs 根据服务器地理位置生成下载候选 URL：
// 中国大陆以外服务器直连下载并重试；中国大陆服务器直连失败后依次轮询多个 GitHub 加速地址。
func buildGitHubDownloadURLs(ctx context.Context, directURL string) []string {
	if !IsServerMainland(ctx) {
		return []string{directURL, directURL}
	}
	urls := make([]string, 0, 1+len(githubAccelerators))
	urls = append(urls, directURL)
	for _, proxy := range githubAccelerators {
		urls = append(urls, strings.TrimRight(proxy, "/")+"/"+directURL)
	}
	return urls
}

func sanitizeDownloadError(err error) string {
	if err == nil {
		return ""
	}
	return errorURLQueryRe.ReplaceAllString(err.Error(), "$1")
}

func retryBackoff(failures int) time.Duration {
	switch {
	case failures <= 1:
		return time.Hour
	case failures == 2:
		return 3 * time.Hour
	case failures == 3:
		return 6 * time.Hour
	default:
		return 24 * time.Hour
	}
}

func geoDownloadClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

type xdbCache struct {
	origin string
	etag   string
}

const xdbRefresh = 7 * 24 * time.Hour
const xdbMaxDownload = 128 << 20

func updateDatabases(ctx context.Context, dir string, updated [2]time.Time) {
	client := geoDownloadClient(90 * time.Second)
	var caches [2]xdbCache
	var nextRetry [2]time.Time
	var failCount [2]int
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		now := time.Now()
		for i, source := range xdbFiles {
			if ctx.Err() != nil {
				return
			}
			if time.Since(updated[i]) < xdbRefresh {
				continue
			}
			if !nextRetry[i].IsZero() && now.Before(nextRetry[i]) {
				continue
			}
			cache, err := refreshXDB(ctx, client, dir, i, caches[i])
			caches[i] = cache
			if err != nil {
				failCount[i]++
				nextRetry[i] = now.Add(retryBackoff(failCount[i]))
				if ctx.Err() == nil {
					slog.Warn("runtime.ip_attribute_database_update_failed", "file", source.name, "error", sanitizeDownloadError(err))
				}
				continue
			}
			failCount[i] = 0
			nextRetry[i] = time.Time{}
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
	var lastErr error
	candidates := buildGitHubDownloadURLs(ctx, xdbRawGitHubBase+source.name)
	for _, targetURL := range candidates {
		if ctx.Err() != nil {
			return cache, ctx.Err()
		}
		etag := ""
		if cache.origin == targetURL {
			etag = cache.etag
		}
		reader, nextETag, err := downloadXDB(ctx, client, targetURL, filepath.Join(dir, source.name), source.version, minDate, etag)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && cache.origin == targetURL {
				cache = xdbCache{}
			}
			lastErr = err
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
		return xdbCache{targetURL, nextETag}, nil
	}
	return cache, lastErr
}

func downloadXDB(ctx context.Context, client *http.Client, targetURL, path string, version *xdb.Version, minDate uint32, etag string) (*xdbReader, string, error) {
	if _, err := url.Parse(targetURL); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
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
	client := geoDownloadClient(90 * time.Second)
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
