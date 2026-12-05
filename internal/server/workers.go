package server

import (
	"compress/gzip"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"ezpanel/internal/auth"
	"github.com/gin-gonic/gin"
)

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
func servePackedAsset(c *gin.Context, files fs.FS, name string) bool {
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
	if name == "assets/plugin-frame.js" {
		c.Header("Cache-Control", "no-cache")
	}
	c.Writer.Header().Add("Vary", "Accept-Encoding")
	contentType := packedContentType(name)
	if acceptsGzip(c.Request.Header.Values("Accept-Encoding")) {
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
