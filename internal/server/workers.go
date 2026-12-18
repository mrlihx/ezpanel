package server

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"ezpanel/internal/auth"
	"github.com/gin-gonic/gin"
)

var hashedAsset = regexp.MustCompile(`^assets/[^/]+-[A-Za-z0-9_-]{8}\.[a-z0-9]+$`)

type assetETagCache struct {
	files fs.FS
	mu    sync.RWMutex
	tags  map[string]string
}

func newAssetETagCache(files fs.FS) *assetETagCache {
	return &assetETagCache{files: files, tags: make(map[string]string)}
}

// 按需计算并缓存静态资源 ETag，避免启动时把全部嵌入前端资源提前读入常驻内存。
func (c *assetETagCache) get(name string) string {
	if c == nil || name == "" || strings.HasSuffix(name, ".html") {
		return ""
	}
	c.mu.RLock()
	tag, ok := c.tags[name]
	c.mu.RUnlock()
	if ok {
		return tag
	}
	file, err := c.files.Open(name)
	if err != nil {
		return ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return ""
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return ""
	}
	tag = hex.EncodeToString(digest.Sum(nil))
	c.mu.Lock()
	c.tags[name] = tag
	c.mu.Unlock()
	return tag
}

func assetNotModified(c *gin.Context, name, digest string) bool {
	if digest == "" {
		c.Header("Cache-Control", "private, no-store")
		return false
	}
	if name != "assets/plugin-frame.js" && hashedAsset.MatchString(name) {
		c.Header("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		c.Header("Cache-Control", "private, no-cache")
	}
	tag := `"` + digest + `"`
	c.Header("ETag", tag)
	for _, value := range c.Request.Header.Values("If-None-Match") {
		for item := range strings.SplitSeq(value, ",") {
			item = strings.TrimSpace(item)
			if item == "*" || strings.TrimPrefix(item, "W/") == tag {
				c.Status(http.StatusNotModified)
				return true
			}
		}
	}
	return false
}

func assetOrigin(c *gin.Context) {
	c.Writer.Header().Add("Vary", "Origin")
	if auth.PluginFrameAssetRequest(c) {
		c.Header("Access-Control-Allow-Origin", "null")
	}
}

func packedContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".ttf":
		return "font/ttf"
	case ".wasm":
		return "application/wasm"
	case ".txt", ".map":
		return "text/plain; charset=utf-8"
	default:
		if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}

// 构建时预压缩静态资源，浏览器继续使用原来的脚本和样式 URL。
func servePackedAsset(c *gin.Context, files fs.FS, etags *assetETagCache, name string, cacheable bool) bool {
	if strings.HasSuffix(name, ".gz") {
		return false
	}
	file, err := files.Open(name + ".gz")
	if err != nil {
		return false
	}
	defer file.Close()
	if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "shared/v1/") {
		assetOrigin(c)
	}
	c.Writer.Header().Add("Vary", "Accept-Encoding")
	contentType := packedContentType(name)
	compressed := acceptsGzip(c.Request.Header.Values("Accept-Encoding"))
	if !cacheable {
		c.Header("Cache-Control", "no-store")
	} else {
		// 两种编码不能共用强 ETag，同一个压缩文件可同时派生这两个验证值。
		digest := etags.get(name + ".gz")
		if compressed {
			digest += "-gzip"
		}
		if assetNotModified(c, name, digest) {
			return true
		}
	}
	if compressed {
		length := int64(-1)
		if info, err := file.Stat(); err == nil {
			length = info.Size()
		}
		c.Header("Content-Encoding", "gzip")
		c.DataFromReader(http.StatusOK, length, contentType, file, nil)
		return true
	}
	reader, err := gzip.NewReader(file)
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return true
	}
	defer reader.Close()
	c.DataFromReader(http.StatusOK, -1, contentType, reader, nil)
	return true
}

func acceptsGzip(values []string) bool {
	wildcard := false
	for _, value := range values {
		for token := range strings.SplitSeq(value, ",") {
			encoding, params, err := mime.ParseMediaType(strings.TrimSpace(token))
			if err != nil || encoding != "gzip" && encoding != "*" {
				continue
			}
			accepted := true
			if value, ok := params["q"]; ok {
				quality, err := strconv.ParseFloat(value, 64)
				accepted = err == nil && quality > 0 && quality <= 1
			}
			if encoding == "gzip" {
				return accepted
			}
			wildcard = accepted
		}
	}
	return wildcard
}
