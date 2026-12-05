package geoip

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/localize"
)

const qqwryReleaseAPI = "https://api.github.com/repos/metowolf/qqwry.dat/releases/latest"
const qqwryDownloadBase = "https://github.com/metowolf/qqwry.dat/releases/download/"
const qqwryMaxSize = 64 << 20

var qqwryWake = make(chan struct{}, 1)
var qqwryUpdateMu sync.Mutex

func RefreshQQWry() {
	databases.Lock()
	enabled := databases.qqwryEnabled != nil && databases.qqwryEnabled()
	if !enabled && databases.qqwry != nil {
		_ = databases.qqwry.Close()
		databases.qqwry = nil
	}
	databases.Unlock()
	notifyRegionChange()
	if enabled {
		select {
		case qqwryWake <- struct{}{}:
		default:
		}
	}
}

func updateQQWry(ctx context.Context, dir string, enabled func() bool) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if enabled() {
			if err := syncQQWry(ctx, dir, false); err != nil && ctx.Err() == nil {
				slog.Warn("runtime.pure_qqwry_update_failed", "error", err)
			}
		}
		select {
		case <-qqwryWake:
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

func syncQQWry(ctx context.Context, dir string, force bool) error {
	qqwryUpdateMu.Lock()
	defer qqwryUpdateMu.Unlock()
	path := filepath.Join(dir, "qqwry.dat")
	info, statErr := os.Stat(path)
	databases.RLock()
	current := databases.qqwry
	databases.RUnlock()
	if current == nil && statErr == nil {
		if cached, err := openQQWry(path); err == nil {
			current = cached
			databases.Lock()
			databases.qqwry = cached
			databases.Unlock()
			notifyRegionChange()
		}
	}
	sameFile := false
	if current != nil && statErr == nil {
		if opened, err := current.file.Stat(); err == nil {
			sameFile = os.SameFile(opened, info)
		}
	}
	if !force && sameFile && time.Since(info.ModTime()) < xdbRefresh {
		return nil
	}
	client := &http.Client{
		Timeout: 2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme == "https" && len(via) < 5 {
				switch req.URL.Hostname() {
				case "api.github.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
					return nil
				}
			}
			return http.ErrUseLastResponse
		},
	}
	meta, err := fetchQQWry(ctx, client, qqwryReleaseAPI, 256<<10)
	if err != nil {
		return err
	}
	var release struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(meta, &release); err != nil {
		return err
	}
	if _, err := time.Parse("20060102", release.Tag); err != nil {
		return localize.Error("error.invalid_qqwry_release")
	}
	for _, asset := range release.Assets {
		if asset.Name != "qqwry.dat" {
			continue
		}
		digest, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if !ok || len(digest) != 64 || asset.Size <= 0 || asset.Size > qqwryMaxSize {
			return localize.Error("error.validation_information_for_qqwry_published_files_is")
		}
		if sameFile && hex.EncodeToString(current.digest[:]) == digest {
			now := time.Now()
			return os.Chtimes(path, now, now)
		}
		if err := os.MkdirAll(dir, 0750); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(dir, ".geoip-*.dat")
		if err != nil {
			return err
		}
		tmpName := tmp.Name()
		defer os.Remove(tmpName)
		downloadedSize, actualDigest, err := downloadQQWryToFile(ctx, client, qqwryDownloadBase+release.Tag+"/qqwry.dat", asset.Size, tmp)
		if err != nil {
			_ = tmp.Close()
			return err
		}
		if downloadedSize != asset.Size || hex.EncodeToString(actualDigest[:]) != digest {
			_ = tmp.Close()
			return localize.Error("error.qqwry_downloading_file_verification_failed")
		}
		db, err := openQQWryFile(tmp, downloadedSize, &actualDigest)
		if err != nil {
			_ = tmp.Close()
			return err
		}
		if err := os.Rename(tmpName, path); err != nil {
			_ = db.Close()
			return err
		}
		databases.Lock()
		previous := databases.qqwry
		databases.qqwry = db
		databases.Unlock()
		notifyRegionChange()
		if previous != nil {
			_ = previous.Close()
		}
		slog.Info("runtime.pure_qqwry_updated", "version", release.Tag)
		return nil
	}
	return localize.Error("error.qqwry_dat")
}

func fetchQQWry(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, localize.Error("error.github_returns_http", fmt.Sprintf("%d", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, localize.Error("error.github_responded_beyond_the_size_limit")
	}
	return data, err
}

func downloadQQWryToFile(ctx context.Context, client *http.Client, url string, limit int64, dst *os.File) (int64, [sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, digest, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, digest, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, digest, localize.Error("error.github_returns_http", fmt.Sprintf("%d", resp.StatusCode))
	}
	hasher := sha256.New()
	buf := make([]byte, 32<<10)
	written, err := io.CopyBuffer(io.MultiWriter(dst, hasher), io.LimitReader(resp.Body, limit+1), buf)
	if err != nil {
		return 0, digest, err
	}
	if written > limit {
		return 0, digest, localize.Error("error.github_responded_beyond_the_size_limit")
	}
	copy(digest[:], hasher.Sum(nil))
	return written, digest, nil
}
