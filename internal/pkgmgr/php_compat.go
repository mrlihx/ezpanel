package pkgmgr

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (m *Manager) compatSource(ctx context.Context, work, name, address, expected string, log func(string), pecl ...bool) (string, error) {
	localize.Emit(ctx, log, localize.New("task.download_php_build_source", name))
	if expected == "" {
		expected = m.releaseChecksum(ctx, Release{URL: address})
	}
	req, e := http.NewRequestWithContext(ctx, "GET", m.fileURL(address), nil)
	if e != nil {
		return "", e
	}
	req.Header.Set("User-Agent", softwareUserAgent)
	client := http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || r.URL.Scheme != "https" {
			return localize.Error("error.compatibility_dependency_allows_only_https_downloads")
		}
		return nil
	}}
	res, e := client.Do(req)
	if e != nil {
		return "", e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", localize.Error("error.php_compatibility_dependence_failed_to_download_http", fmt.Sprintf("%s", name), fmt.Sprintf("%d", res.StatusCode))
	}
	archive := filepath.Join(work, name+".archive")
	f, e := os.Create(archive)
	if e != nil {
		return "", e
	}
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash), io.LimitReader(res.Body, (128<<20)+1))
	closeErr := f.Close()
	if e != nil {
		return "", e
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > 128<<20 {
		return "", localize.Error("error.php_compatible_archives_over_128mib")
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if expected != "" && digest != expected {
		return "", localize.Error("error.php_compatibility_depends_on_sha256")
	}
	localize.Emit(ctx, log, localize.New("task.archive_sha_256", name, digest))
	if strings.HasSuffix(address, ".xz") {
		input, e := os.Open(archive)
		if e != nil {
			return "", e
		}
		defer input.Close()
		converted, e := os.Create(archive + ".gz")
		if e != nil {
			return "", e
		}
		writer := gzip.NewWriter(converted)
		bin, e := m.LookPath("xz")
		if e == nil {
			_, e = executor.Pipe(ctx, 5*time.Minute, nil, input, writer, bin, "-dc")
		}
		zipErr := writer.Close()
		fileErr := converted.Close()
		if e != nil {
			return "", e
		}
		if zipErr != nil {
			return "", zipErr
		}
		if fileErr != nil {
			return "", fileErr
		}
		archive += ".gz"
	}
	src := filepath.Join(work, "compat-"+name)
	if e = os.MkdirAll(src, 0700); e != nil {
		return "", e
	}
	if e = extractSource(archive, src, pecl...); e != nil {
		return "", e
	}
	return src, nil
}
