package pkgmgr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/localize"
)

const containerCatalogSource = "docker-hub"

var containerPatchTag = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)$`)
var phpFPMTag = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)-fpm$`)
var openRestyPatchTag = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+)-[0-9]+-alpine$`)
var postgresAlpineTag = regexp.MustCompile(`^([0-9]+\.[0-9]+(?:\.[0-9]+)?)-alpine$`)
var temurinNumericTag = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)+_[0-9]+)-jdk-noble$`)
var temurin8Tag = regexp.MustCompile(`^(8u[0-9]+-b[0-9]+)-jdk-noble$`)

func containerBranch(id, version string) string {
	if id == "java" {
		return strings.SplitN(strings.SplitN(version, "u", 2)[0], ".", 2)[0]
	}
	if id == "postgresql" {
		parts := strings.Split(version, ".")
		if len(parts) >= 2 && parts[0] != "9" {
			return parts[0]
		}
	}
	return series(version)
}

func runtimeTagVersion(id, tag string, candidate Release) string {
	if id == "java" {
		pattern := temurinNumericTag
		if containerBranch(id, candidate.Version) == "8" {
			pattern = temurin8Tag
		}
		if match := pattern.FindStringSubmatch(tag); match != nil {
			return strings.Replace(match[1], "_", "+", 1)
		}
		return ""
	}
	_, currentTag, _ := strings.Cut(candidate.URL, ":")
	suffix := strings.TrimPrefix(currentTag, candidate.Version)
	version, ok := strings.CutSuffix(tag, suffix)
	if ok && containerPatchTag.MatchString(version) {
		return version
	}
	return ""
}

func containerTagPattern(id string) *regexp.Regexp {
	switch {
	case IsPHP(id):
		return phpFPMTag
	case id == "openresty":
		return openRestyPatchTag
	case id == "postgresql":
		return postgresAlpineTag
	default:
		return containerPatchTag
	}
}

func (m *Manager) refreshFromMirrors(ctx context.Context, id, image, namespace, repository string, best map[string]Release) bool {
	mirrors := m.DockerMirrors()
	if len(mirrors) == 0 {
		return false
	}
	pattern := containerTagPattern(id)
	for _, mirror := range mirrors {
		address := strings.TrimRight(mirror, "/") + "/v2/" + namespace + "/" + repository + "/tags/list"
		probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		data, err := m.sourceRequest(probeCtx, address, 8<<20)
		cancel()
		if err != nil {
			continue
		}
		var payload struct {
			Tags []string `json:"tags"`
		}
		if err := json.Unmarshal(data, &payload); err != nil || len(payload.Tags) == 0 {
			continue
		}
		for _, tagName := range payload.Tags {
			match := pattern.FindStringSubmatch(tagName)
			if match == nil {
				continue
			}
			ver := match[1]
			branch := containerBranch(id, ver)
			candidate, exists := best[branch]
			if !exists {
				continue
			}
			if newerContainerRelease(id, ver, candidate.Version) {
				candidate.Version, candidate.URL = ver, image+":"+tagName
				best[branch] = candidate
			}
		}
		return true
	}
	return false
}

func (m *Manager) containerVersionInfo(id string) versionCache {
	key := id + ":" + containerCatalogSource
	m.sourcesMu.Lock()
	defer m.sourcesMu.Unlock()
	cache, loaded := m.sourceCache[key]
	if !loaded {
		if name := m.cachePath(id, repository{key: containerCatalogSource}); name != "" {
			data, _ := os.ReadFile(name)
			_ = json.Unmarshal(data, &cache)
		}
		m.sourceCache[key] = cache
	}
	return cache
}

func (m *Manager) refreshContainerVersions(ctx context.Context, id string, releases []Release) error {
	best := make(map[string]Release, len(releases))
	for _, release := range append(slices.Clone(releases), m.containerVersionInfo(id).List...) {
		branch := containerBranch(id, release.Version)
		if current, exists := best[branch]; !exists || newerContainerRelease(id, release.Version, current.Version) {
			best[branch] = release
		}
	}
	var sampleImage, sampleNS, sampleRepo string
	for _, candidate := range best {
		sampleImage, _, _ = strings.Cut(candidate.URL, ":")
		var hasNS bool
		sampleNS, sampleRepo, hasNS = strings.Cut(sampleImage, "/")
		if !hasNS {
			sampleNS, sampleRepo = "library", sampleImage
		}
		break
	}
	if IsRuntimeEnvironment(id) || sampleRepo == "" || !m.refreshFromMirrors(ctx, id, sampleImage, sampleNS, sampleRepo, best) {
		pattern := containerTagPattern(id)
		for branch, candidate := range best {
			image, _, _ := strings.Cut(candidate.URL, ":")
			if id == "java" && image != "eclipse-temurin" {
				continue // 历史归档和其他 JDK 发行方保留已核对的镜像。
			}
			namespace, repository, hasNamespace := strings.Cut(image, "/")
			if !hasNamespace {
				namespace, repository = "library", image
			}
			prefix := branch + "."
			if id == "java" && branch == "8" {
				prefix = "8u"
			}
			address := "https://hub.docker.com/v2/namespaces/" + namespace + "/repositories/" + repository + "/tags?page_size=100&name=" + url.QueryEscape(prefix)
			data, err := m.sourceRequest(ctx, address, 8<<20)
			if err != nil {
				return err
			}
			var page struct {
				Results []struct {
					Name   string
					Images []struct{ OS, Architecture string }
				}
			}
			if err := json.Unmarshal(data, &page); err != nil {
				return err
			}
			architecture := runtime.GOARCH
			if candidate.Platform != "" {
				_, architecture, _ = strings.Cut(candidate.Platform, "/")
			}
			for _, tag := range page.Results {
				var version string
				if IsRuntimeEnvironment(id) {
					version = runtimeTagVersion(id, tag.Name, candidate)
				} else if match := pattern.FindStringSubmatch(tag.Name); match != nil {
					version = match[1]
				}
				if version == "" || !newerContainerRelease(id, version, candidate.Version) {
					continue
				}
				if slices.ContainsFunc(tag.Images, func(image struct{ OS, Architecture string }) bool {
					return image.OS == "linux" && image.Architecture == architecture
				}) {
					candidate.Version, candidate.URL = version, image+":"+tag.Name
				}
			}
			best[branch] = candidate
		}
	}
	cache := versionCache{SyncedAt: time.Now()}
	for _, release := range releases {
		cache.List = append(cache.List, best[containerBranch(id, release.Version)])
	}

	m.sourcesMu.Lock()
	defer m.sourcesMu.Unlock()
	if name := m.cachePath(id, repository{key: containerCatalogSource}); name != "" {
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		payload, err := json.Marshal(cache)
		if err != nil {
			return err
		}
		if err = os.WriteFile(name, payload, 0600); err != nil {
			return err
		}
	}
	m.sourceCache[id+":"+containerCatalogSource] = cache
	return nil
}

func (m *Manager) refreshLock(id string) *sync.Mutex {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	if m.refreshLocks == nil {
		m.refreshLocks = map[string]*sync.Mutex{}
	}
	lock, ok := m.refreshLocks[id]
	if !ok {
		lock = &sync.Mutex{}
		m.refreshLocks[id] = lock
	}
	return lock
}

// RefreshContainerIfEmpty 在容器应用版本缓存为空时按需静默拉取一次最新补丁版本，
// 避免全新安装时选到内置静态旧版；失败或超时时静默降级，不阻塞安装流程。
func (m *Manager) RefreshContainerIfEmpty(ctx context.Context, id string) {
	if !UsesDocker(id) {
		return
	}
	if !m.containerVersionInfo(id).SyncedAt.IsZero() {
		return
	}
	lock := m.refreshLock(id)
	lock.Lock()
	defer lock.Unlock()
	if !m.containerVersionInfo(id).SyncedAt.IsZero() {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	_ = m.refreshContainerVersions(reqCtx, id, containerReleases(id))
}

func (m *Manager) publishedContainerReleases(ctx context.Context, id string, refresh bool) ([]Release, error) {
	rows := containerReleases(id)
	if refresh {
		lock := m.refreshLock(id)
		lock.Lock()
		err := m.refreshContainerVersions(ctx, id, rows)
		lock.Unlock()
		if err != nil {
			return nil, localize.Wrap("error.query_docker_hub_image_failed", 1, fmt.Sprintf("%s", Name(id)), err)
		}
	}
	cache := m.containerVersionInfo(id).List
	out := make([]Release, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		latest := row
		for _, release := range cache {
			if newerContainerRelease(id, release.Version, latest.Version) {
				latest = release
			}
		}
		if !seen[latest.Version] {
			out = append(out, latest)
			seen[latest.Version] = true
		}
		if IsRuntimeEnvironment(id) && id != "java" && !seen[row.Version] {
			out = append(out, row)
			seen[row.Version] = true
		}
	}
	if id == "postgresql" {
		// 独立安装选项，避免普通 PostgreSQL 实例被当作同分支自动升级。
		out = append(out, Release{Version: "16-pgvector", Source: "Docker Hub", Method: "docker", URL: "pgvector/pgvector:0.8.7-pg16"})
	}
	return out, nil
}

// ContainerUpdateVersion returns a newer patch version within the same branch if cached for id.
func (m *Manager) ContainerUpdateVersion(ctx context.Context, id, installed string) string {
	return m.containerUpdateVersion(ctx, id, installed)
}

func (m *Manager) containerUpdateVersion(ctx context.Context, id, installed string) string {
	releases, _ := m.publishedContainerReleases(ctx, id, false)
	for _, release := range releases {
		if newerContainerRelease(id, release.Version, installed) {
			return release.Version
		}
	}
	return ""
}

// StartDailyUpdateCheck 面板启动后快速预热未缓存的容器应用版本，此后每天定时串行检查更新，避免触发镜像源限流。
func (m *Manager) StartDailyUpdateCheck(ctx context.Context) {
	runOnce := func(interval time.Duration) {
		for _, app := range applications {
			id := app.id
			if !UsesDocker(id) && m.repository(id).index == "" {
				continue
			}
			if ctx.Err() != nil {
				return
			}
			if info := m.VersionInfo(id); !info.SyncedAt.IsZero() && time.Since(info.SyncedAt) < 20*time.Hour {
				continue
			}
			reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, _ = m.Releases(reqCtx, id, true)
			cancel()
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}

	runOnce(2 * time.Second)

	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce(5 * time.Second)
		}
	}
}
