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

	"ezpanel/internal/localize"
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
		return Source{}, localize.Error("error.apply_directory_address_must_be_https_download")
	}
	block, rest := pem.Decode([]byte(publicKey))
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return Source{}, localize.Error("error.apply_directory_requires_the_ed25519_public_key")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := pub.(ed25519.PublicKey)
	if err != nil || !ok {
		return Source{}, localize.Error("error.apply_directory_requires_ed25519_public_key")
	}
	return Source{url: u.String(), key: key}, nil
}

type Store struct {
	current     atomic.Pointer[Bundle]
	mu          sync.Mutex
	source      Source
	cacheFile   string
	sourceFile  string
	preferGitee func(context.Context) bool
}

func (s *Store) SetPreferGitee(fn func(context.Context) bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.preferGitee = fn
	s.mu.Unlock()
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
			slog.Warn("runtime.could_not_read_application_directory_cache", "error", err)
			continue
		}
		b, err := source.verify(data)
		if err == nil {
			s.current.Store(b)
			break
		}
		slog.Warn("runtime.application_of_directory_cache_verification_failed", "error", err)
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

func (s *Store) resolveOfficialSource(ctx context.Context) string {
	raw, _ := os.ReadFile(s.sourceFile)
	switch strings.TrimSpace(string(raw)) {
	case "gitee":
		return "gitee"
	case "github":
		return "github"
	}
	s.mu.Lock()
	fn := s.preferGitee
	s.mu.Unlock()
	if fn != nil && fn(ctx) {
		return "gitee"
	}
	return "github"
}

func (s *Store) DefaultURL() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if s.resolveOfficialSource(ctx) == "gitee" {
		return giteeCatalogIndex
	}
	return githubCatalogIndex
}

var catalogClient = &http.Client{
	Timeout: 25 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil {
			return localize.Error("error.applying_directory_download_redirective_invalid")
		}
		return nil
	},
}

func (s *Store) Run(ctx context.Context) {
	ticker := time.NewTicker(4 * time.Hour)
	defer ticker.Stop()
	lastFailed := false
	for {
		if err := s.refresh(ctx, false); err != nil && ctx.Err() == nil {
			if !lastFailed {
				slog.Warn("runtime.applying_directory_synchronisation_failed_following_local_directory", "error", err)
			}
			lastFailed = true
		} else if err == nil {
			lastFailed = false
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
		return localize.Error("error.apply_directory_address_changed_reopen_settings")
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
		return localize.Error("error.apply_directory_configuration_changed_please_refresh")
	}
	current = s.Snapshot()
	if b.Revision < current.Revision || (b.Revision == current.Revision && (current.Files != nil || b.Files == nil)) {
		return nil
	}
	if err := s.saveBundle(source, b, data); err != nil {
		return err
	}
	s.current.Store(b)
	slog.Info("runtime.updated_application_directory", "revision", b.Revision, "apps", len(b.Apps))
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
		return nil, localize.Error("error.could_not_connect_remote_application_directory")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, localize.Error("error.directory_server_returns_http", fmt.Sprintf("%d", res.StatusCode))
	}
	if strings.HasPrefix(url, giteeCatalogRoot) {
		// Gitee 的内容接口将文件字节封装为 Base64。
		var file struct {
			Encoding string `json:"encoding"`
			Content  []byte `json:"content"`
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 2*maxBundleBytes)).Decode(&file); err != nil || file.Encoding != "base64" || len(file.Content) == 0 || len(file.Content) > maxBundleBytes {
			return nil, localize.Error("error.gitee_directory_file_response_invalid")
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
			return nil, localize.Error("error.invalid_public_key_for_official_directory")
		}
		digest := sha256.Sum256(append([]byte("ezpanel-catalog-v1\x00"), packed.Payload...))
		if rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest[:], packed.Signature) != nil {
			return nil, localize.Error("error.invalid_signature_of_official_directory")
		}
	} else if !ed25519.Verify(s.key, packed.Payload, packed.Signature) {
		return nil, localize.Error("error.invalid_application_directory_signature")
	}
	var bundle Bundle
	if err := decodeJSON(packed.Payload, &bundle); err != nil {
		return nil, err
	}
	if bundle.Revision == 0 {
		return nil, localize.Error("error.remote_directory_version_must_be_positive_integer")
	}
	if s.url != "" && bundle.Files != nil {
		return nil, localize.Error("error.custom_application_directory_requires_a_complete_signing")
	}
	bundle.Official = s.url == ""
	return &bundle, bundle.validate()
}

func SignOfficial(b *Bundle, privateKey string) ([]byte, error) {
	if b.Revision == 0 {
		return nil, localize.Error("error.please_specify_a_positive_integer_version_of")
	}
	if err := b.validate(); err != nil {
		return nil, err
	}
	block, _ := pem.Decode([]byte(privateKey))
	if block == nil {
		return nil, localize.Error("error.missing_private_key_for_official_release_signature")
	}
	var key *rsa.PrivateKey
	if block.Type == "RSA PRIVATE KEY" {
		key, _ = x509.ParsePKCS1PrivateKey(block.Bytes)
	} else if raw, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		key, _ = raw.(*rsa.PrivateKey)
	}
	if key == nil {
		return nil, localize.Error("error.official_directory_requires_rsa_to_publish_a")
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
		return nil, localize.Error("error.please_specify_a_positive_integer_version_of")
	}
	if err := b.validate(); err != nil {
		return nil, err
	}
	block, rest := pem.Decode([]byte(privateKey))
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, localize.Error("error.apply_directory_requires_a_private_key_in")
	}
	raw, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := raw.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, localize.Error("error.apply_directory_requires_ed25519_private_key")
	}
	payload, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(envelope{Payload: payload, Signature: ed25519.Sign(key, payload)})
	if err == nil && len(data) > maxBundleBytes {
		return nil, localize.Error("error.sign_directory_exceeding_8_mib")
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
		return nil, localize.Error("error.apply_directory_exceeding_8_mib")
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
