package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strconv"

	"ezpanel/internal/localize"
)

type SignedFile struct {
	Path string `json:"path"`
	Hash string `json:"sha256"`
}

type AppFiles struct {
	Config  SignedFile  `json:"config"`
	Compose *SignedFile `json:"compose,omitempty"`
}

func appPath(revision uint64, id string) string {
	return path.Join("revisions", strconv.FormatUint(revision, 10), "docker", id)
}

func packedAppPath(revision uint64) string {
	return path.Join("revisions", strconv.FormatUint(revision, 10), "files.json")
}

func validateAppFiles(revision uint64, app App, files AppFiles) error {
	dir := appPath(revision, app.ID)
	valid := func(f SignedFile, name string) bool {
		digest, err := hex.DecodeString(f.Hash)
		return f.Path == path.Join(dir, name) && err == nil && len(digest) == sha256.Size
	}
	if !valid(files.Config, "app.yaml") ||
		(files.Compose == nil && app.Unavailable == "") ||
		(files.Compose != nil && !valid(*files.Compose, "compose.yaml")) {
		return localize.Error("error.invalid_list_of_applications")
	}
	if app.RegistryURL != "" {
		_, err := httpsURL(app.RegistryURL, true)
		return err
	}
	return nil
}

func hashFile(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// WriteOfficialIndex 以原始 YAML 字节生成文件摘要，并将模板独立发布。
func WriteOfficialIndex(b *Bundle, source fs.FS, dir, privateKey string) error {
	index := Bundle{
		Schema: b.Schema, Revision: b.Revision, DockerMirrors: b.DockerMirrors,
		Files: make(map[string]AppFiles, len(b.Apps)),
	}
	packed := make(map[string][]byte, 2*len(b.Apps))
	for _, app := range b.Apps {
		output := appPath(b.Revision, app.ID)
		write := func(name string, data []byte) (SignedFile, error) {
			target := path.Join(output, name)
			packed[target] = data
			err := saveCache(filepath.Join(dir, filepath.FromSlash(target)), data)
			return SignedFile{Path: target, Hash: hashFile(data)}, err
		}
		raw, err := fs.ReadFile(source, path.Join("docker", app.ID, "app.yaml"))
		if err != nil {
			return err
		}
		config, err := write("app.yaml", raw)
		if err != nil {
			return err
		}
		files := AppFiles{Config: config}
		if app.ComposeTemplate != "" {
			compose, err := write("compose.yaml", []byte(app.ComposeTemplate))
			if err != nil {
				return err
			}
			files.Compose = &compose
		}
		index.Files[app.ID] = files
		app.ComposeTemplate, app.PublicURLKey = "", ""
		app.EnvFields, app.PostgresExtensions = nil, nil
		index.Apps = append(index.Apps, app)
	}
	data, err := json.Marshal(packed)
	if err != nil {
		return err
	}
	if err := saveCache(filepath.Join(dir, filepath.FromSlash(packedAppPath(b.Revision))), data); err != nil {
		return err
	}
	signed, err := SignOfficial(&index, privateKey)
	if err != nil {
		return err
	}
	return saveCache(filepath.Join(dir, "index.json"), signed)
}

func (s *Store) fetchOfficial(ctx context.Context, name, expected string) ([]byte, error) {
	urls := [2]string{githubCatalogRoot + name, giteeCatalogRoot + name + "?ref=catalog-data"}
	if s.resolveOfficialSource(ctx) == "gitee" {
		urls[0], urls[1] = urls[1], urls[0]
	}
	var err error
	for _, url := range urls {
		var data []byte
		data, err = fetchCatalog(ctx, url)
		if err == nil {
			if expected != "" && hashFile(data) != expected {
				err = localize.Error("error.application_configuration_sha_256_verification_failed")
				continue
			}
			return data, nil
		}
	}
	return nil, err
}

func (s *Store) appCacheFile(hash string) string {
	return filepath.Join(filepath.Dir(s.cacheFile), "files", hash)
}

// 批量下载配置，全部比对签名清单后再写入按摘要寻址的缓存。
func (s *Store) cacheApps(ctx context.Context, b *Bundle) error {
	if b.Files == nil {
		return nil
	}
	missing := make(map[string]SignedFile)
	for _, app := range b.Files {
		for _, file := range [2]*SignedFile{&app.Config, app.Compose} {
			if file == nil {
				continue
			}
			if raw, err := readLimitedFile(s.appCacheFile(file.Hash)); err != nil || hashFile(raw) != file.Hash {
				missing[file.Hash] = *file
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	data, err := s.fetchOfficial(ctx, packedAppPath(b.Revision), "")
	if err != nil {
		return err
	}
	var packed map[string][]byte
	if err := decodeJSON(data, &packed); err != nil {
		return err
	}
	for _, file := range missing {
		raw, ok := packed[file.Path]
		if !ok || hashFile(raw) != file.Hash {
			return localize.Error("error.application_configuration_sha_256_verification_failed_2", fmt.Sprintf("%s", file.Path))
		}
	}
	for hash, file := range missing {
		if err := saveCache(s.appCacheFile(hash), packed[file.Path]); err != nil {
			return err
		}
	}
	return nil
}

// LoadApp 只从本次验签的目录版本读取应用，防止更新期间混用不同批次的配置。
func (s *Store) LoadApp(ctx context.Context, b *Bundle, app App) (App, error) {
	if b.Files == nil {
		return app, nil
	}
	files := b.Files[app.ID]
	read := func(f SignedFile) ([]byte, error) {
		cache := s.appCacheFile(f.Hash)
		if data, err := readLimitedFile(cache); err == nil && hashFile(data) == f.Hash {
			return data, nil
		}
		data, err := s.fetchOfficial(ctx, f.Path, f.Hash)
		if err != nil {
			return nil, err
		}
		if err := saveCache(cache, data); err != nil {
			return nil, err
		}
		return data, nil
	}
	raw, err := read(files.Config)
	if err != nil {
		return App{}, err
	}
	var full App
	if err := decodeYAML(bytes.NewReader(raw), files.Config.Path, &full); err != nil {
		return App{}, err
	}
	if full.ID != app.ID {
		return App{}, localize.Error("error.application_of_profile_not_consistent_with_directory", fmt.Sprintf("%s", app.ID))
	}
	if files.Compose != nil {
		compose, err := read(*files.Compose)
		if err != nil {
			return App{}, err
		}
		full.ComposeTemplate = string(compose)
	}
	return full, full.validate()
}
