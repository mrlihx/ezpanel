package pkgmgr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
)

const softwareUserAgent = "ezpanel-software/1.0"

var (
	semverThreePartPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	sha256HexPattern       = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
)

type Release struct {
	Version           string `json:"version"`
	Source            string `json:"source"`
	Method            string `json:"method"`
	URL               string `json:"url"`
	SHA256            string `json:"sha256,omitempty"`
	Platform          string `json:"platform,omitempty"`
	UnavailableReason string `json:"unavailableReason,omitempty"`
}
type versionCache struct {
	List     []Release `json:"list"`
	SyncedAt time.Time `json:"syncedAt"`
	Notice   string    `json:"notice"`
}
type repository struct {
	key, label, index, base string
	mysqlTags               bool
}

type SourceSelection struct {
	Source          string `json:"source"`
	Mirror          string `json:"mirror,omitempty"`
	ExtensionMirror string `json:"extensionMirror,omitempty"`
	GitHubProxy     string `json:"githubProxy,omitempty"`
}

func DefaultGitHubMirrors() []string {
	return []string{
		"https://gh-proxy.com",
		"https://ghproxy.net",
		"https://ghfast.top",
	}
}

func SupportsGitHubProxy(id string) bool {
	return id == "syncthing" || id == "frp" || id == "cloudflared"
}

func ValidateGitHubProxy(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", nil
	}
	u, e := url.Parse(trimmed)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", localize.Error("error.the_github_acceleration_address_is_a_https")
	}
	return trimmed, nil
}
type SourceOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

func SourceOptions(id string) []SourceOption {
	rows := []SourceOption{{"official", "software.source.official"}}
	if isHostTool(id) {
		return []SourceOption{{"official", "software.source.system"}}
	}
	if UsesDocker(id) {
		return []SourceOption{{"official", "software.source.docker_hub"}, {"custom", "software.source.custom"}, {"registry", "software.source.registry"}}
	}
	if id == "phpmyadmin" || id == "frp" || id == "syncthing" || id == "cloudflared" || id == "tailscale" {
		return rows
	}
	switch id {
	case "nginx", "redis":
		rows = append(rows, SourceOption{"huawei", "software.source.huawei"})
	case "mariadb", "docker":
		rows = append(rows, SourceOption{"aliyun", "software.source.aliyun"})
	}
	return append(rows, SourceOption{"custom", "software.source.custom_directory"})
}
func (m *Manager) InstalledSource(id string) SourceSelection {
	if id == "syncthing" {
		if rec, e := m.readSyncthingRecord(); e == nil && rec.Source.Source != "" {
			if rec.Source.Source == "custom" {
				rec.Source.Source = "official"
				rec.Source.Mirror = ""
			}
			return rec.Source
		}
		return SourceSelection{Source: "official"}
	}
	if id == "cloudflared" {
		if rec, e := m.readCloudflaredRecord(); e == nil && rec.Source.Source != "" {
			return rec.Source
		}
		return SourceSelection{Source: "official"}
	}
	if id == "tailscale" {
		if rec, e := m.readTailscaleRecord(); e == nil && rec.Source.Source != "" {
			return rec.Source
		}
		return SourceSelection{Source: "official"}
	}
	if record, e := m.sourceRecord(id); e == nil && record.DownloadSource.Source != "" {
		return record.DownloadSource
	}
	return SourceSelection{Source: "official"}
}

// 下载源在请求边界校验一次，版本查询与后台安装共用同一份选择。
func (m *Manager) SelectSource(id string, in SourceSelection) (SourceSelection, error) {
	if in.Source == "" {
		installed := m.InstalledSource(id)
		in.Source, in.Mirror = installed.Source, installed.Mirror
		if in.GitHubProxy == "" {
			in.GitHubProxy = installed.GitHubProxy
		}
	}
	if in.GitHubProxy != "" {
		if !SupportsGitHubProxy(id) {
			return in, localize.Error("error.this_software_does_not_support_the_selected")
		}
		normalizedProxy, err := ValidateGitHubProxy(in.GitHubProxy)
		if err != nil {
			return in, err
		}
		in.GitHubProxy = normalizedProxy
	}
	if in.ExtensionMirror != "" {
		if !IsPHP(id) || !slices.ContainsFunc(PHPExtensionMirrors(), func(option SourceOption) bool {
			return option.Value == in.ExtensionMirror
		}) {
			return in, localize.Error("api.invalid_php_extension_mirror")
		}
		if in.ExtensionMirror == "default" {
			in.ExtensionMirror = ""
		}
	}
	found := false
	for _, row := range SourceOptions(id) {
		found = found || row.Value == in.Source
	}
	if !found {
		return in, localize.Error("error.this_software_does_not_support_the_selected")
	}
	if in.Source == "registry" {
		in.Mirror = strings.TrimPrefix(strings.TrimSpace(in.Mirror), "http://")
		if !strings.Contains(in.Mirror, "://") {
			in.Mirror = "https://" + in.Mirror
		}
	} else if in.Source != "custom" {
		in.Mirror = ""
		return in, nil
	}
	if UsesDocker(id) {
		mirror, err := dockerMirror(in.Mirror)
		in.Mirror = mirror
		return in, err
	}
	in.Mirror = strings.TrimRight(strings.TrimSpace(in.Mirror), "/")
	u, e := url.Parse(in.Mirror)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return in, localize.Error("error.custom_download_source_to_be_a_https")
	}
	return in, nil
}

func (m *Manager) repository(id string, selected ...SourceSelection) repository {
	choice := m.InstalledSource(id)
	if len(selected) != 0 {
		choice = selected[0]
	}
	source := choice.Source
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	r := repository{key: source}
	switch id {
	case "frp":
		r.label = "Frp 官方源"
		r.index = "https://api.github.com/repos/fatedier/frp/releases?per_page=30"
	case "syncthing":
		r.label = "Syncthing 官方源"
		r.index = "https://api.github.com/repos/syncthing/syncthing/releases?per_page=30"
	case "cloudflared":
		r.label = "Cloudflare 官方源"
		r.index = "https://api.github.com/repos/cloudflare/cloudflared/releases?per_page=20"
	case "tailscale":
		r.label = "Tailscale 官方源"
		r.index = "https://pkgs.tailscale.com/stable/?mode=json"
	case "phpmyadmin":
		r.label = "phpMyAdmin官方源"
		r.index = "https://www.phpmyadmin.net/home_page/version.json"
	case "mongodb":
		r.label = "MongoDB官方源"
		r.index = "https://downloads.mongodb.org/current.json"
	case "memcached":
		r.label = "Memcached官方源"
		r.index = "https://memcached.org/downloads"
		r.base = "https://memcached.org/files/"
	case "nginx":
		r.label = "Nginx官方源"
		r.index = "https://nginx.org/download/"
		if source == "huawei" {
			r.label = "华为云Nginx镜像"
			r.index = "https://mirrors.huaweicloud.com/repository/toolkit/nginx/"
		}
	case "redis":
		r.label = "Redis官方源"
		r.index = "https://download.redis.io/releases/"
		if source == "huawei" {
			r.label = "华为云Redis镜像"
			r.index = "https://mirrors.huaweicloud.com/redis/"
		}
	case "mariadb":
		r.label = "MariaDB官方源"
		r.index = "https://archive.mariadb.org/"
		if source == "aliyun" {
			r.label = "阿里云MariaDB镜像"
			r.index = "https://mirrors.aliyun.com/mariadb/"
		}
	case "mysql", "mysql-client":
		r.label = "MySQL官方源"
		r.index = "https://api.github.com/repos/mysql/mysql-server/tags?per_page=100"
		r.base = "https://dev.mysql.com/get/Downloads/MySQL-8.4/"
		r.mysqlTags = true

	case "docker":
		r.label = "Docker官方源"
		if arch != "" {
			r.index = "https://download.docker.com/linux/static/stable/" + arch + "/"
			if source == "aliyun" {
				r.label = "阿里云Docker镜像"
				r.index = "https://mirrors.aliyun.com/docker-ce/linux/static/stable/" + arch + "/"
			}
		}
	}
	if branch := phpBranch(id); branch != "" {
		r.label = "PHP官方源"
		r.index = "https://www.php.net/releases/?json&version=" + branch
		r.base = "https://www.php.net/distributions/"
	}
	if source == "custom" {
		r.label = "自定义下载源"
		r.index = choice.Mirror + "/"
		r.base = r.index
		r.mysqlTags = false
		hash := sha256.Sum256([]byte(r.index))
		r.key = "custom-" + hex.EncodeToString(hash[:6])
	}
	if r.base == "" {
		r.base = r.index
	}
	return r
}
func (m *Manager) fileURLWithProxy(address, overrideProxy string) string {
	u, e := url.Parse(address)
	if e != nil {
		return address
	}
	prefix := strings.TrimSpace(overrideProxy)
	if prefix == "" {
		prefix = m.cfg.Current().GitHubProxy
	}
	if prefix != "" && (u.Hostname() == "github.com" || u.Hostname() == "raw.githubusercontent.com") {
		return strings.TrimRight(prefix, "/") + "/" + address
	}
	return address
}
func (m *Manager) fileURL(address string) string {
	return m.fileURLWithProxy(address, "")
}

var sharedSourceTransport = &http.Transport{
	MaxIdleConns:        20,
	MaxIdleConnsPerHost: 5,
	IdleConnTimeout:     60 * time.Second,
}

func (m *Manager) sourceRequest(ctx context.Context, address string, limit int64, downloadTimeout ...time.Duration) ([]byte, error) {
	return m.sourceRequestWithProxy(ctx, address, limit, "", downloadTimeout...)
}

func (m *Manager) sourceRequestWithProxy(ctx context.Context, address string, limit int64, githubProxy string, downloadTimeout ...time.Duration) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", m.fileURLWithProxy(address, githubProxy), nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", softwareUserAgent)
	timeout := 15 * time.Second
	if len(downloadTimeout) > 0 {
		timeout = downloadTimeout[0]
	}
	client := &http.Client{Timeout: timeout, Transport: sharedSourceTransport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || r.URL.Scheme != "https" {
			return localize.Error("error.only_https_is_allowed_to_re_direct")
		}
		return nil
	}}
	res, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, localize.Error("error.download_source_returns_http_2", fmt.Sprintf("%d", res.StatusCode))
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e == nil && int64(len(b)) > limit {
		e = localize.Error("error.download_source_directory_exceeding_size_limit")
	}
	return b, e
}
func series(v string) string {
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "." + parts[1]
}
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	if len(x) == 2 {
		x = append(x, "0")
	}
	if len(y) == 2 {
		y = append(y, "0")
	}
	if len(x) != 3 || len(y) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		left, _ := strconv.Atoi(x[i])
		right, _ := strconv.Atoi(y[i])
		if left != right {
			return left > right
		}
	}
	return false
}
func (m *Manager) cachePath(id string, r repository) string {
	if m.cfg.InstallDir == "" {
		return ""
	}
	return filepath.Join(m.cfg.DataDir(), "source-catalog", id+"-"+r.key+".json")
}
func (m *Manager) VersionInfo(id string, selected ...SourceSelection) versionCache {
	if UsesDocker(id) {
		return m.containerVersionInfo(id)
	}
	r := m.repository(id, selected...)
	if isHostTool(id) {
		r.key = "system"
	}
	m.sourcesMu.Lock()
	defer m.sourcesMu.Unlock()
	return m.sourceCache[id+":"+r.key]
}
func (m *Manager) Releases(ctx context.Context, id string, refresh bool, selected ...SourceSelection) ([]Release, error) {
	if isHostTool(id) {
		sys, err := m.Detect()
		if err != nil {
			return nil, err
		}
		if refresh && sys.Manager == "apt-get" {
			release, err := m.acquirePackageLock(ctx)
			if err != nil {
				return nil, err
			}
			if time.Since(m.lastAptUpdate) >= time.Minute {
				_, err = m.Run(ctx, time.Minute, nil, sys.Command, "update")
				if err == nil {
					m.lastAptUpdate = time.Now()
				}
			}
			release()
			if err != nil {
				return nil, localize.Wrap("error.failed_to_refresh_system_software_source", 0, err)
			}
		}
		a, _ := app(id)
		version, err := m.hostToolVersion(ctx, sys, a.packagesFor(sys)[0])
		if err != nil {
			return nil, err
		}
		rows := []Release{{Version: version, Source: localize.Encode(localize.New("release.source.system_package_repositories")), Method: "package"}}
		m.sourcesMu.Lock()
		m.sourceCache[id+":system"] = versionCache{List: rows, SyncedAt: time.Now()}
		m.sourcesMu.Unlock()
		return rows, nil
	}
	if UsesDocker(id) {
		rows, err := m.publishedContainerReleases(ctx, id, refresh)
		if err != nil {
			return nil, err
		}
		if (id == "mysql" || id == "java") && runtime.GOARCH != "amd64" {
			status, _ := m.ReadFile("/proc/sys/fs/binfmt_misc/qemu-x86_64")
			if !strings.HasPrefix(string(status), "enabled\n") {
				for i := range rows {
					if rows[i].Platform == "linux/amd64" {
						rows[i].UnavailableReason = localize.Encode(localize.New("release.reason.require_host_host_to_enable_x86_64"))
					}
				}
			}
		}
		if len(selected) != 0 && selected[0].Mirror != "" {
			for i := range rows {
				rows[i].Source = strings.TrimPrefix(selected[0].Mirror, "https://")
				if !strings.Contains(rows[i].URL, "/") {
					rows[i].URL = "library/" + rows[i].URL
				}
				rows[i].URL = rows[i].Source + "/" + rows[i].URL
			}
		}
		return rows, nil
	}
	r := m.repository(id, selected...)
	if id == "phpmyadmin" && r.key != "official" {
		return nil, localize.Error("error.phpmyadmin_only_supports_official_sources")
	}
	if r.index == "" {
		return nil, ErrUnsupported
	}
	key := id + ":" + r.key
	m.sourcesMu.Lock()
	cached := m.sourceCache[key]
	if len(cached.List) == 0 {
		if path := m.cachePath(id, r); path != "" {
			b, e := os.ReadFile(path)
			if e == nil {
				_ = json.Unmarshal(b, &cached)
			}
		}
		m.sourceCache[key] = cached
	}
	m.sourcesMu.Unlock()
	if !refresh && len(cached.List) > 0 && time.Since(cached.SyncedAt) < 30*time.Minute {
		return cached.List, nil
	}
	b, e := m.sourceRequest(ctx, r.index, 8<<20)
	text := string(b)
	if e == nil && r.mysqlTags {
		var tags []struct {
			Name string `json:"name"`
		}
		e = json.Unmarshal(b, &tags)
		if e == nil {
			names := []string{}
			for _, t := range tags {
				names = append(names, t.Name)
			}
			text = strings.Join(names, "\n")
		}
	}
	if r.mysqlTags && (e != nil || !strings.Contains(text, "mysql-8.4.")) {
		var fallback string
		fallback, e = m.mysqlFileVersion(ctx)
		if e == nil {
			text = "mysql-" + fallback
			r.mysqlTags = false
			r.base = "https://github.com/mysql/mysql-server/archive/refs/tags/"
		}
	}
	rows := []Release{}
	phpHashes := map[string]string{}
	phpSeries := phpBranch(id)
	if e == nil && phpSeries != "" && r.key == "official" {
		var data struct {
			Version string `json:"version"`
			Museum  bool   `json:"museum"`
			Source  []struct {
				Filename string `json:"filename"`
				SHA256   string `json:"sha256"`
			} `json:"source"`
		}
		e = json.Unmarshal(b, &data)
		if e == nil {
			if series(data.Version) != phpSeries || !semverThreePartPattern.MatchString(data.Version) {
				e = localize.Error("error.no_official_version_of_selected_branch_returned")
			} else {
				text = "php-" + data.Version + ".tar.gz"
				for _, source := range data.Source {
					if source.Filename == text {
						phpHashes[data.Version] = source.SHA256
					}
				}
				if data.Museum {
					r.base = "https://museum.php.net/php" + phpSeries[:1] + "/"
				}
			}
		}
	}
	if e == nil && id == "phpmyadmin" {
		rows, e = phpMyAdminReleases(b)
	}
	if e == nil && id == "frp" {
		rows, e = frpReleases(b)
	}
	if e == nil && id == "syncthing" {
		rows, e = syncthingReleases(b, r.key, r.label, r.base)
	}
	if e == nil && id == "cloudflared" {
		rows, e = cloudflaredReleases(b)
	}
	if e == nil && id == "tailscale" {
		rows, e = tailscaleReleases(b)
	}
	if e == nil && id != "phpmyadmin" && id != "frp" && id != "syncthing" && id != "cloudflared" && id != "tailscale" {
		name := id
		if id == "mysql-client" {
			name = "mysql"
		}
		if phpSeries != "" {
			name = "php"
		}
		pattern := regexp.MustCompile(regexp.QuoteMeta(name+"-") + `([0-9]+\.[0-9]+\.[0-9]+)(?:\.tar\.gz|\.tgz|/|["\s]|$)`)
		latest := map[string]Release{}
		for _, match := range pattern.FindAllStringSubmatch(text, -1) {
			v := match[1]
			if phpSeries != "" && series(v) != phpSeries {
				continue
			}
			parts := strings.Split(v, ".")
			major, _ := strconv.Atoi(parts[0])
			minor, _ := strconv.Atoi(parts[1])
			if (id == "nginx" && (major != 1 || minor < 26)) || (id == "redis" && (major < 7 || major == 7 && minor < 2)) || (id == "mariadb" && (major < 10 || major == 10 && minor < 11)) || ((id == "mysql" || id == "mysql-client") && (major != 8 || minor != 4)) || (id == "docker" && major < 25) {
				continue
			}
			row := Release{Version: v, Source: r.label, Method: "compile", SHA256: phpHashes[v]}
			if phpSeries != "" {
				row.URL = r.base + "php-" + v + ".tar.gz"
			}
			switch id {
			case "nginx", "redis", "mysql", "mysql-client", "memcached":
				row.URL = r.base + name + "-" + v + ".tar.gz"
			case "mongodb":
				row.URL = r.base + "mongodb-" + v + ".tgz"
				row.Method = "binary"
			case "mariadb":
				row.URL = r.base + "mariadb-" + v + "/source/mariadb-" + v + ".tar.gz"
			case "docker":
				row.URL = r.base + "docker-" + v + ".tgz"
				row.Method = "binary"
			}
			branch := series(v)
			if previous, ok := latest[branch]; !ok || newer(v, previous.Version) {
				latest[branch] = row
			}
		}
		for _, row := range latest {
			rows = append(rows, row)
		}
		sort.Slice(rows, func(i, j int) bool { return newer(rows[i].Version, rows[j].Version) })
		if len(rows) == 0 {
			e = localize.Error("error.this_download_source_has_no_stable_release")
		}
	}
	if e != nil {
		if len(cached.List) == 0 {
			return nil, e
		}
		cached.Notice = localize.Encode(localize.New("release.sync_failed", e))
		m.sourcesMu.Lock()
		m.sourceCache[key] = cached
		m.sourcesMu.Unlock()
		return cached.List, nil
	}
	cached = versionCache{List: rows, SyncedAt: time.Now().UTC()}
	path := m.cachePath(id, r)
	if path != "" {
		if e = os.MkdirAll(filepath.Dir(path), 0700); e == nil {
			var out []byte
			out, e = json.Marshal(cached)
			if e == nil {
				var f *os.File
				f, e = os.CreateTemp(filepath.Dir(path), ".catalog-")
				if e == nil {
					_, e = f.Write(out)
					closed := f.Close()
					if e == nil {
						e = closed
					}
					if e == nil {
						e = os.Rename(f.Name(), path)
					}
					os.Remove(f.Name())
				}
			}
		}
		if e != nil {
			return nil, localize.Wrap("error.version_directory_cache_saved", 0, e)
		}
	}
	m.sourcesMu.Lock()
	m.sourceCache[key] = cached
	m.sourcesMu.Unlock()
	return rows, nil
}

// 只读取所选文件的发布方校验清单；缺少清单时明确记录HTTPS来源模式。
func (m *Manager) releaseChecksum(ctx context.Context, r Release) string {
	return m.releaseChecksumWithProxy(ctx, r, "")
}

func (m *Manager) releaseChecksumWithProxy(ctx context.Context, r Release, githubProxy string) string {
	if r.SHA256 != "" {
		return r.SHA256
	}
	u, _ := url.Parse(r.URL)
	base := r.URL[:strings.LastIndex(r.URL, "/")+1]
	filename := filepath.Base(u.Path)
	for _, address := range []string{r.URL + ".sha256", base + "sha256sums.txt", base + "sha256sum.txt", base + "sha256sum.txt.asc"} {
		b, e := m.sourceRequestWithProxy(ctx, address, 2<<20, githubProxy)
		if e != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			if sha256HexPattern.MatchString(fields[0]) && (len(fields) == 1 || filepath.Base(strings.TrimPrefix(fields[len(fields)-1], "*")) == filename) {
				return strings.ToLower(fields[0])
			}
		}
	}
	return ""
}

// API不可达时，通过可加速的官方版本文件寻找已存在的8.4发布标签。
func (m *Manager) mysqlFileVersion(ctx context.Context) (string, error) {
	b, e := m.sourceRequest(ctx, "https://raw.githubusercontent.com/mysql/mysql-server/8.4/MYSQL_VERSION", 64<<10)
	if e != nil {
		return "", e
	}
	patch := -1
	for _, line := range strings.Split(string(b), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "MYSQL_VERSION_PATCH" {
			patch, e = strconv.Atoi(strings.TrimSpace(value))
			if e != nil {
				return "", localize.Error("error.invalid_format_for_official_mysql_patch")
			}
		}
	}
	if patch < 0 {
		return "", localize.Error("error.could_not_read_the_mysql_version_from")
	}
	for tries := 0; tries < 5 && patch >= 0; tries++ {
		v := "8.4." + strconv.Itoa(patch)
		address := "https://github.com/mysql/mysql-server/archive/refs/tags/mysql-" + v + ".tar.gz"
		req, e := http.NewRequestWithContext(ctx, "HEAD", m.fileURL(address), nil)
		if e != nil {
			return "", e
		}
		req.Header.Set("User-Agent", softwareUserAgent)
		client := &http.Client{Timeout: 10 * time.Second, Transport: sharedSourceTransport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 5 || r.URL.Scheme != "https" {
				return localize.Error("error.the_re_direction_of_github_download_is")
			}
			return nil
		}}
		res, e := client.Do(req)
		if e == nil {
			valid := res.StatusCode == 200 && !strings.Contains(res.Header.Get("Content-Type"), "text/html")
			res.Body.Close()
			if valid {
				return v, nil
			}
		}
		patch--
	}
	return "", localize.Error("error.neither_official_mysql_api_nor_an_accelerable")
}
