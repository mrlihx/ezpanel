package catalog

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ezpanel/internal/version"
)

const (
	maxBundleBytes     = 8 << 20
	githubCatalogRoot  = "https://raw.githubusercontent.com/mrlihx/ezpanel/catalog-data/"
	giteeCatalogRoot   = "https://gitee.com/api/v5/repos/mrlihx/ezpanel/contents/"
	githubCatalogIndex = githubCatalogRoot + "index.json"
	giteeCatalogIndex  = giteeCatalogRoot + "index.json?ref=catalog-data"
)

type envelope struct {
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

type Source struct {
	url string
	key ed25519.PublicKey
}

func ParseSource(rawURL, publicKey string) (Source, error) {
	if rawURL == "" && publicKey == "" {
		return Source{}, nil
	}
	u, err := httpsURL(rawURL, false)
	if err != nil {
		return Source{}, errors.New("应用目录地址必须是 HTTPS 下载链接")
	}
	block, rest := pem.Decode([]byte(publicKey))
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return Source{}, errors.New("应用目录需要 PEM 格式的 Ed25519 公钥")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := pub.(ed25519.PublicKey)
	if err != nil || !ok {
		return Source{}, errors.New("应用目录需要 Ed25519 公钥")
	}
	return Source{url: u.String(), key: key}, nil
}

type Store struct {
	current    atomic.Pointer[Bundle]
	mu         sync.Mutex
	source     Source
	cacheFile  string
	sourceFile string
}

// Open 优先加载最后一份已验签的目录；后台同步无需等待外网即可启动面板。
func Open(source Source, cacheFile, sourceFile string) *Store {
	s := &Store{source: source, cacheFile: cacheFile, sourceFile: sourceFile}
	files := []string{s.customCacheFile(source), cacheFile}
	if source.url == "" {
		files = []string{s.indexCacheFile(), cacheFile}
	}
	for _, file := range files {
		data, err := readLimitedFile(file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			slog.Warn("无法读取应用目录缓存", "error", err)
			continue
		}
		b, err := source.verify(data)
		if err == nil {
			s.current.Store(b)
			break
		}
		slog.Warn("应用目录缓存校验失败", "error", err)
	}
	return s
}

func (s *Store) indexCacheFile() string {
	return filepath.Join(filepath.Dir(s.cacheFile), "index.json")
}

func (s *Store) customCacheFile(source Source) string {
	id := hashFile(append([]byte(source.url+"\x00"), source.key...))
	return filepath.Join(filepath.Dir(s.cacheFile), "custom-"+id+".json")
}

func (s *Store) Snapshot() *Bundle {
	if s != nil {
		if b := s.current.Load(); b != nil {
			return b
		}
	}
	return Builtin()
}

func (s *Store) DefaultURL() string {
	if value, _ := os.ReadFile(s.sourceFile); strings.TrimSpace(string(value)) == "gitee" {
		return giteeCatalogIndex
	}
	return githubCatalogIndex
}

var catalogClient = &http.Client{
	Timeout: 25 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil {
			return errors.New("应用目录下载重定向无效")
		}
		return nil
	},
}

func (s *Store) Run(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		if err := s.refresh(ctx, false); err != nil && ctx.Err() == nil {
			slog.Warn("应用目录同步失败，沿用本地目录", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Store) Configure(ctx context.Context, source Source, save func() error) error {
	s.mu.Lock()
	previous := s.source
	if source.url == previous.url && bytes.Equal(source.key, previous.key) {
		defer s.mu.Unlock()
		return save()
	}
	s.mu.Unlock()

	data, b, err := s.fetchBundle(ctx, source, true)
	if err != nil {
		return err
	}
	if err := s.cacheApps(ctx, b); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if previous.url != s.source.url || !bytes.Equal(previous.key, s.source.key) {
		return errors.New("应用目录地址已更改，请重新打开设置")
	}
	if err := s.saveBundle(source, b, data); err != nil {
		return err
	}
	if err := save(); err != nil {
		return err
	}
	s.source = source
	s.current.Store(b)
	return nil
}

func (s *Store) Refresh(ctx context.Context) error {
	return s.refresh(ctx, true)
}

func (s *Store) refresh(ctx context.Context, manual bool) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	source := s.source
	s.mu.Unlock()
	data, b, err := s.fetchBundle(ctx, source, s.Snapshot().Revision == 0)
	if err != nil {
		return err
	}
	// 新版部署配置完整落盘后才切换清单。手动刷新也会补齐当前版本缺失的文件。
	current := s.Snapshot()
	if manual && b.Revision < current.Revision {
		return s.cacheApps(ctx, current)
	}
	if b.Revision >= current.Revision && (manual || b.Revision > current.Revision || current.Files == nil) {
		if err := s.cacheApps(ctx, b); err != nil {
			return err
		}
	}
	// 手动刷新和后台同步可能同时返回，按版本顺序写入缓存。
	s.mu.Lock()
	defer s.mu.Unlock()
	if source.url != s.source.url || !bytes.Equal(source.key, s.source.key) {
		return errors.New("应用目录配置已更改，请重新刷新")
	}
	current = s.Snapshot()
	if b.Revision < current.Revision || (b.Revision == current.Revision && (current.Files != nil || b.Files == nil)) {
		return nil
	}
	if err := s.saveBundle(source, b, data); err != nil {
		return err
	}
	s.current.Store(b)
	slog.Info("已更新应用目录", "revision", b.Revision, "apps", len(b.Apps))
	return nil
}

func (s *Store) fetchBundle(ctx context.Context, source Source, allowLegacy bool) ([]byte, *Bundle, error) {
	var data []byte
	var err error
	if source.url == "" {
		data, err = s.fetchOfficial(ctx, "index.json", "")
		if err != nil && ctx.Err() == nil && allowLegacy {
			data, err = s.fetchOfficial(ctx, "catalog.json", "")
		}
	} else {
		data, err = fetchCatalog(ctx, source.url)
	}
	if err != nil {
		return nil, nil, err
	}
	b, err := source.verify(data)
	return data, b, err
}

func (s *Store) saveBundle(source Source, b *Bundle, data []byte) error {
	file := s.cacheFile
	if source.url != "" {
		file = s.customCacheFile(source)
	} else if b.Files != nil {
		file = s.indexCacheFile()
	}
	return saveCache(file, data)
}

func fetchCatalog(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	res, err := catalogClient.Do(req)
	if err != nil {
		return nil, errors.New("无法连接远程应用目录")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("目录服务器返回 HTTP %d", res.StatusCode)
	}
	if strings.HasPrefix(url, giteeCatalogRoot) {
		// Gitee 的内容接口将文件字节封装为 Base64。
		var file struct {
			Encoding string `json:"encoding"`
			Content  []byte `json:"content"`
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 2*maxBundleBytes)).Decode(&file); err != nil || file.Encoding != "base64" || len(file.Content) == 0 || len(file.Content) > maxBundleBytes {
			return nil, errors.New("Gitee 目录文件响应无效")
		}
		return file.Content, nil
	}
	return readLimited(res.Body)
}

func (s Source) verify(data []byte) (*Bundle, error) {
	var packed envelope
	if err := decodeJSON(data, &packed); err != nil {
		return nil, err
	}
	if s.url == "" {
		block, _ := pem.Decode([]byte(version.ReleasePublicKeyPEM))
		key, err := x509.ParsePKIXPublicKey(block.Bytes)
		rsaKey, ok := key.(*rsa.PublicKey)
		if err != nil || !ok {
			return nil, errors.New("官方目录公钥无效")
		}
		digest := sha256.Sum256(append([]byte("ezpanel-catalog-v1\x00"), packed.Payload...))
		if rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest[:], packed.Signature) != nil {
			return nil, errors.New("官方应用目录签名无效")
		}
	} else if !ed25519.Verify(s.key, packed.Payload, packed.Signature) {
		return nil, errors.New("应用目录签名无效")
	}
	var bundle Bundle
	if err := decodeJSON(packed.Payload, &bundle); err != nil {
		return nil, err
	}
	if bundle.Revision == 0 {
		return nil, errors.New("远程目录版本必须为正整数")
	}
	if s.url != "" && bundle.Files != nil {
		return nil, errors.New("自定义应用目录需要完整的签名目录文件")
	}
	return &bundle, bundle.validate()
}

func SignOfficial(b *Bundle, privateKey string) ([]byte, error) {
	if b.Revision == 0 {
		return nil, errors.New("请指定正整数目录版本")
	}
	if err := b.validate(); err != nil {
		return nil, err
	}
	block, _ := pem.Decode([]byte(privateKey))
	if block == nil {
		return nil, errors.New("缺少官方发布签名私钥")
	}
	var key *rsa.PrivateKey
	if block.Type == "RSA PRIVATE KEY" {
		key, _ = x509.ParsePKCS1PrivateKey(block.Bytes)
	} else if raw, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		key, _ = raw.(*rsa.PrivateKey)
	}
	if key == nil {
		return nil, errors.New("官方目录需要 RSA 发布私钥")
	}
	payload, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(append([]byte("ezpanel-catalog-v1\x00"), payload...))
	signature, err := rsa.SignPKCS1v15(nil, key, crypto.SHA256, digest[:])
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(envelope{Payload: payload, Signature: signature})
	if err == nil {
		_, err = (Source{}).verify(data)
	}
	return data, err
}

// Sign 生成一个文件，面板可以一次下载并原子替换缓存。
func Sign(b *Bundle, privateKey string) ([]byte, error) {
	if b.Revision == 0 {
		return nil, errors.New("请指定正整数目录版本")
	}
	if err := b.validate(); err != nil {
		return nil, err
	}
	block, rest := pem.Decode([]byte(privateKey))
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("应用目录需要 PEM 格式的 Ed25519 私钥")
	}
	raw, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := raw.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("应用目录需要 Ed25519 私钥")
	}
	payload, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(envelope{Payload: payload, Signature: ed25519.Sign(key, payload)})
	if err == nil && len(data) > maxBundleBytes {
		return nil, errors.New("签名目录超过 8 MiB")
	}
	return data, err
}

func readLimitedFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f)
}

func readLimited(reader io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxBundleBytes+1))
	if err == nil && len(data) > maxBundleBytes {
		return nil, errors.New("应用目录超过 8 MiB")
	}
	return data, err
}

func saveCache(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".catalog-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
