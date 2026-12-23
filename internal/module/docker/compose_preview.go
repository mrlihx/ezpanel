package docker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

type previewService struct {
	Image      string           `json:"image"`
	Platform   string           `json:"platform"`
	PullPolicy string           `json:"pull_policy"`
	Build      *json.RawMessage `json:"build"`
	Scale      *int             `json:"scale"`
	Deploy     struct {
		Replicas *int `json:"replicas"`
	} `json:"deploy"`
	Ports []struct {
		HostIP    string `json:"host_ip"`
		Published string `json:"published"`
		Target    int    `json:"target"`
		Protocol  string `json:"protocol"`
	} `json:"ports"`
	Volumes []struct {
		Source   string `json:"source"`
		Target   string `json:"target"`
		ReadOnly bool   `json:"read_only"`
	} `json:"volumes"`
	DependsOn map[string]struct {
		Restart bool `json:"restart"`
	} `json:"depends_on"`
}

type previewContainer struct {
	ID      string            `json:"Id"`
	ImageID string            `json:"ImageID"`
	State   string            `json:"State"`
	Labels  map[string]string `json:"Labels"`
	Ports   []struct {
		IP          string
		PrivatePort int
		PublicPort  int
		Type        string
	}
	Mounts []struct {
		Name, Source, Destination string
		RW                        bool
	}
}

type composePreviewRow struct {
	Service string                 `json:"service"`
	Image   string                 `json:"image,omitempty"`
	Current []string               `json:"current,omitempty"`
	Target  string                 `json:"target,omitempty"`
	Action  string                 `json:"action"`
	Reasons []string               `json:"reasons,omitempty"`
	Changes []composePreviewChange `json:"changes,omitempty"`
}

type composePreviewChange struct {
	Kind   string   `json:"kind"`
	Before []string `json:"before"`
	After  []string `json:"after"`
}

func previewPort(ip, port string, target int, protocol string) string {
	if ip == "" || ip == "0.0.0.0" || ip == "::" {
		ip = "*"
	}
	if protocol == "" {
		protocol = "tcp"
	}
	return ip + ":" + port + " → " + strconv.Itoa(target) + "/" + protocol
}

func previewMount(source, target string, readOnly bool) string {
	mode := ":rw"
	if readOnly {
		mode = ":ro"
	}
	return source + " → " + target + mode
}

func previewConfigChanges(service previewService, current previewContainer, volumes map[string]string) []composePreviewChange {
	ports, mounts := composePreviewChange{Kind: "ports"}, composePreviewChange{Kind: "mounts"}
	for _, port := range current.Ports {
		if port.PublicPort != 0 {
			ports.Before = append(ports.Before, previewPort(port.IP, strconv.Itoa(port.PublicPort), port.PrivatePort, port.Type))
		}
	}
	for _, port := range service.Ports {
		if port.Published != "" {
			ports.After = append(ports.After, previewPort(port.HostIP, port.Published, port.Target, port.Protocol))
		}
	}
	for _, mount := range current.Mounts {
		source := mount.Source
		if mount.Name != "" {
			source = mount.Name
		}
		mounts.Before = append(mounts.Before, previewMount(source, mount.Destination, !mount.RW))
	}
	for _, mount := range service.Volumes {
		source := mount.Source
		if volumes[source] != "" {
			source = volumes[source]
		}
		mounts.After = append(mounts.After, previewMount(source, mount.Target, mount.ReadOnly))
	}
	var changes []composePreviewChange
	for _, change := range []composePreviewChange{ports, mounts} {
		slices.Sort(change.Before)
		slices.Sort(change.After)
		change.Before = slices.Compact(change.Before)
		change.After = slices.Compact(change.After)
		if !slices.Equal(change.Before, change.After) {
			changes = append(changes, change)
		}
	}
	return changes
}

func (m *Module) composeUpgradePreview(c *gin.Context) {
	name, ok := composeNameParam(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	project, err := m.getComposeProject(ctx, name)
	if err == nil {
		project, err = m.checkComposeFiles(project, true)
	}
	if err != nil {
		fail(c, err)
		return
	}
	cli, err := detectComposeCLI(ctx)
	if err != nil {
		fail(c, err)
		return
	}
	migration, err := m.adminComposeMigration(ctx, cli, project, "")
	if err != nil {
		fail(c, err)
		return
	}
	var adminMigration any
	if migration.app != "" {
		yaml, env, err := m.composeFileState(project)
		if err != nil {
			fail(c, err)
			return
		}
		staged, cleanup, err := stagedComposeFiles(project, composeFileChange{YAML: &migration.yaml, Env: &migration.env}, yaml, env)
		defer cleanup()
		if err != nil {
			fail(c, err)
			return
		}
		if err := cli.checkAdminCompose(ctx, staged, migration.app); err != nil {
			fail(c, err)
			return
		}
		project = staged
		adminMigration = gin.H{"app": migration.app, "revision": migration.revision}
	}
	var model struct {
		Services map[string]previewService        `json:"services"`
		Volumes  map[string]struct{ Name string } `json:"volumes"`
	}
	// Compose 输出可能包含插值后的凭据，只返回预览所需的字段。
	runConfig := func(args ...string) string {
		result, err := executor.RunFixed(ctx, composeConfigTimeout, project.WorkDir, cli.env, cli.binary, cli.args(project, args...)...)
		if err != nil {
			return ""
		}
		return result.Stdout
	}
	if !cli.v2 || json.Unmarshal([]byte(runConfig("config", "--format", "json")), &model) != nil {
		response.OK(c, gin.H{"supported": false, "list": []composePreviewRow{}, "adminMigration": adminMigration})
		return
	}
	hashes := make(map[string]string)
	hashOutput := runConfig("config", "--hash=*")
	if hashOutput == "" {
		hashOutput = runConfig("config", "--hash")
	}
	for _, line := range strings.Split(hashOutput, "\n") {
		if fields := strings.Fields(line); len(fields) == 2 {
			hashes[fields[0]] = fields[1]
		}
	}

	filters, _ := json.Marshal(map[string][]string{"label": {"com.docker.compose.project=" + name}})
	var containers []previewContainer
	if err := m.json(ctx, http.MethodGet, "/containers/json?all=true&filters="+url.QueryEscape(string(filters)), nil, &containers); err != nil {
		fail(c, err)
		return
	}
	actual := make(map[string][]previewContainer)
	for _, container := range containers {
		service := container.Labels["com.docker.compose.service"]
		if service != "" && !strings.EqualFold(container.Labels["com.docker.compose.oneoff"], "true") {
			actual[service] = append(actual[service], container)
		}
	}
	imageCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	targets := make(map[[2]string]string)
	var pendingKeys [][2]string
	for _, service := range model.Services {
		if service.Build != nil || service.Image == "" || service.PullPolicy == "build" || service.PullPolicy == "never" {
			continue
		}
		key := [2]string{service.Image, service.Platform}
		if _, exists := targets[key]; !exists {
			targets[key] = ""
			pendingKeys = append(pendingKeys, key)
		}
	}
	if len(pendingKeys) > 0 {
		var (
			wg  sync.WaitGroup
			mu  sync.Mutex
			sem = make(chan struct{}, 4)
		)
		for _, key := range pendingKeys {
			wg.Add(1)
			go func(k [2]string) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-imageCtx.Done():
					return
				}
				id := previewImageID(imageCtx, cli.binary, cli.env, k[0], k[1])
				mu.Lock()
				targets[k] = id
				mu.Unlock()
			}(key)
		}
		wg.Wait()
	}
	volumeNames := make(map[string]string, len(model.Volumes))
	for name, volume := range model.Volumes {
		volumeNames[name] = volume.Name
	}
	rows := make([]composePreviewRow, 0, len(model.Services)+len(actual))
	for name, service := range model.Services {
		key := [2]string{service.Image, service.Platform}
		target := ""
		if service.Build != nil || service.Image == "" || service.PullPolicy == "build" {
			target = ""
		} else if service.PullPolicy == "never" {
			var image struct{ ID string }
			if m.json(imageCtx, http.MethodGet, "/images/"+url.PathEscape(service.Image)+"/json", nil, &image) == nil {
				target = image.ID
			}
		} else {
			target = targets[key]
		}
		current := actual[name]
		row := compareComposeService(name, service.Image, target, hashes[name], current)
		if len(current) != 0 && slices.Contains(row.Reasons, "config") {
			row.Changes = previewConfigChanges(service, current[0], volumeNames)
		}
		replicas := 1
		if service.Deploy.Replicas != nil {
			replicas = *service.Deploy.Replicas
		}
		if service.Scale != nil {
			replicas = *service.Scale
		}
		if replicas != len(current) {
			row.Changes = append(row.Changes, composePreviewChange{Kind: "replicas", Before: []string{strconv.Itoa(len(current))}, After: []string{strconv.Itoa(replicas)}})
			if replicas == 0 || row.Action == "keep" || row.Action == "start" || row.Action == "unknown" {
				row.Action = "scale"
			}
		} else if replicas == 0 {
			row.Action = "keep"
		}
		rows = append(rows, row)
		delete(actual, name)
	}
	for name, current := range actual {
		row := compareComposeService(name, "", "", "", current)
		row.Action, row.Reasons = "remove", nil
		rows = append(rows, row)
	}
	byService := make(map[string]string, len(rows))
	for _, row := range rows {
		byService[row.Service] = row.Action
	}
	for i := range rows {
		row := &rows[i]
		if row.Action != "keep" {
			continue
		}
		for dependency, options := range model.Services[row.Service].DependsOn {
			if options.Restart && byService[dependency] == "recreate" {
				row.Action = "restart"
				break
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Service < rows[j].Service })
	response.OK(c, gin.H{"supported": true, "list": rows, "adminMigration": adminMigration})
}

func compareComposeService(name, image, target, hash string, actual []previewContainer) composePreviewRow {
	row := composePreviewRow{Service: name, Image: image, Target: target, Action: "keep"}
	if len(actual) == 0 {
		row.Action = "create"
		return row
	}
	var imageChanged, configChanged, stopped bool
	configUnknown := hash == ""
	for _, container := range actual {
		if !slices.Contains(row.Current, container.ImageID) {
			row.Current = append(row.Current, container.ImageID)
		}
		current := container.Labels["com.docker.compose.config-hash"]
		configUnknown = configUnknown || current == ""
		imageChanged = imageChanged || (target != "" && target != container.ImageID)
		configChanged = configChanged || (hash != "" && current != "" && hash != current)
		stopped = stopped || container.State != "running"
	}
	if imageChanged {
		row.Reasons = append(row.Reasons, "image")
	}
	if configChanged {
		row.Reasons = append(row.Reasons, "config")
	}
	switch {
	case imageChanged || configChanged:
		row.Action = "recreate"
	case target == "" || configUnknown:
		row.Action = "unknown"
	case stopped:
		row.Action = "start"
	}
	return row
}

// 仓库 manifest 的 config.digest 与本地容器的 ImageID 使用同一口径。
func previewImageID(ctx context.Context, binary string, env []string, image, platform string) string {
	mirrors, proxyURL := readDockerDaemonPreviewConfig("/etc/docker/daemon.json")
	if id := previewImageIDViaRegistry(ctx, image, platform, mirrors, proxyURL); id != "" {
		return id
	}
	return previewImageIDViaCLI(ctx, binary, env, image, platform)
}

func readDockerDaemonPreviewConfig(path string) (mirrors []string, proxyURL string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, ""
	}
	var daemon struct {
		RegistryMirrors []string `json:"registry-mirrors"`
		Proxies         struct {
			HTTP  string `json:"http-proxy"`
			HTTPS string `json:"https-proxy"`
		} `json:"proxies"`
	}
	if json.Unmarshal(data, &daemon) != nil {
		return nil, ""
	}
	for _, raw := range daemon.RegistryMirrors {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			mirrors = append(mirrors, u)
		}
	}
	proxyURL = strings.TrimSpace(daemon.Proxies.HTTPS)
	if proxyURL == "" {
		proxyURL = strings.TrimSpace(daemon.Proxies.HTTP)
	}
	return mirrors, proxyURL
}

func parseImageReference(raw string) (registry, repo, ref string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", ""
	}
	if base, digest, ok := strings.Cut(s, "@"); ok {
		s, ref = base, digest
		// 同时携带 tag 与 digest（如 nginx:1.25@sha256:...）时，需剥离 repo 末尾的 :tag。
		if lastColon := strings.LastIndexByte(s, ':'); lastColon > strings.LastIndexByte(s, '/') {
			s = s[:lastColon]
		}
	} else {
		lastSlash := strings.LastIndexByte(s, '/')
		lastColon := strings.LastIndexByte(s, ':')
		if lastColon > lastSlash {
			s, ref = s[:lastColon], s[lastColon+1:]
		} else {
			ref = "latest"
		}
	}
	first, rest, hasSlash := strings.Cut(s, "/")
	if hasSlash && (strings.ContainsAny(first, ".:") || first == "localhost") {
		registry = strings.ToLower(first)
		repo = rest
	} else {
		registry = "registry-1.docker.io"
		repo = s
	}
	if registry == "docker.io" || registry == "index.docker.io" || registry == "registry-1.docker.io" {
		registry = "registry-1.docker.io"
		if !strings.Contains(repo, "/") {
			repo = "library/" + repo
		}
	}
	return registry, repo, ref
}

func previewImageIDViaRegistry(ctx context.Context, image, platform string, mirrors []string, proxyRaw string) string {
	registry, repo, ref := parseImageReference(image)
	if registry == "" || repo == "" || ref == "" {
		return ""
	}
	bases := make([]string, 0, len(mirrors)+1)
	if registry == "registry-1.docker.io" {
		bases = append(bases, mirrors...)
		bases = append(bases, "https://registry-1.docker.io")
	} else {
		bases = append(bases, "https://"+registry)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	if proxyRaw != "" {
		if pu, err := url.Parse(proxyRaw); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second}

	for _, base := range bases {
		if ctx.Err() != nil {
			return ""
		}
		if id := fetchManifestConfigDigest(ctx, client, base, repo, ref, platform); id != "" {
			return id
		}
	}
	return ""
}

const ociManifestAccept = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

func fetchManifestConfigDigest(ctx context.Context, client *http.Client, base, repo, ref, platform string) string {
	raw, token := registryGetManifest(ctx, client, base, repo, ref, "")
	if len(raw) == 0 {
		return ""
	}
	var manifest struct {
		Config    struct{ Digest string }
		Manifests []struct {
			Digest   string
			Platform struct{ OS, Architecture, Variant string }
		}
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return ""
	}
	if len(manifest.Manifests) == 0 {
		return manifest.Config.Digest
	}
	digest := matchManifestPlatform(manifest.Manifests, platform)
	if digest == "" {
		return ""
	}
	subRaw, _ := registryGetManifest(ctx, client, base, repo, digest, token)
	if len(subRaw) == 0 {
		return ""
	}
	manifest.Config.Digest = ""
	if json.Unmarshal(subRaw, &manifest) != nil {
		return ""
	}
	return manifest.Config.Digest
}

func registryGetManifest(ctx context.Context, client *http.Client, base, repo, ref, token string) ([]byte, string) {
	endpoint := strings.TrimRight(base, "/") + "/v2/" + repo + "/manifests/" + ref
	doReq := func(bearer string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", ociManifestAccept)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		return client.Do(req)
	}
	resp, err := doReq(token)
	if err != nil {
		return nil, token
	}
	if resp.StatusCode == http.StatusUnauthorized {
		challenge := resp.Header.Get("WWW-Authenticate")
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		newToken := fetchRegistryBearerToken(ctx, client, challenge)
		if newToken == "" {
			return nil, ""
		}
		token = newToken
		resp, err = doReq(token)
		if err != nil {
			return nil, token
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, token
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, token
	}
	return data, token
}

func parseBearerChallenge(header string) map[string]string {
	header = strings.TrimSpace(header)
	if len(header) < 7 || !strings.EqualFold(header[:7], "Bearer ") {
		return nil
	}
	rest := header[7:]
	out := make(map[string]string)
	for len(rest) > 0 {
		rest = strings.TrimLeft(rest, " ,")
		eq := strings.IndexByte(rest, '=')
		if eq <= 0 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(rest[:eq]))
		rest = rest[eq+1:]
		var val string
		if strings.HasPrefix(rest, `"`) {
			rest = rest[1:]
			end := strings.IndexByte(rest, '"')
			if end < 0 {
				break
			}
			val = rest[:end]
			rest = rest[end+1:]
		} else {
			comma := strings.IndexByte(rest, ',')
			if comma < 0 {
				val = strings.TrimSpace(rest)
				rest = ""
			} else {
				val = strings.TrimSpace(rest[:comma])
				rest = rest[comma+1:]
			}
		}
		out[key] = val
	}
	return out
}

func fetchRegistryBearerToken(ctx context.Context, client *http.Client, challenge string) string {
	params := parseBearerChallenge(challenge)
	realm := params["realm"]
	if realm == "" {
		return ""
	}
	u, err := url.Parse(realm)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	q := u.Query()
	if svc := params["service"]; svc != "" {
		q.Set("service", svc)
	}
	if scope := params["scope"]; scope != "" {
		q.Set("scope", scope)
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return ""
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body) != nil {
		return ""
	}
	if body.Token != "" {
		return body.Token
	}
	return body.AccessToken
}

func matchManifestPlatform(manifests []struct {
	Digest   string
	Platform struct{ OS, Architecture, Variant string }
}, platform string) string {
	if platform == "" {
		platform = runtime.GOOS + "/" + runtime.GOARCH
	}
	parts := strings.Split(platform, "/")
	if len(parts) < 2 || len(parts) > 3 {
		return ""
	}
	var candidates []string
	for _, item := range manifests {
		p := item.Platform
		if p.OS != parts[0] || p.Architecture != parts[1] {
			continue
		}
		if len(parts) == 3 && p.Variant != parts[2] {
			continue
		}
		candidates = append(candidates, item.Digest)
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	// 当仅指定 linux/arm64 但存在多个 variant 时，优先匹配空 variant 或 v8。
	if len(parts) == 2 && parts[1] == "arm64" && len(candidates) > 1 {
		for _, item := range manifests {
			if item.Platform.OS == parts[0] && item.Platform.Architecture == parts[1] && (item.Platform.Variant == "" || item.Platform.Variant == "v8") {
				return item.Digest
			}
		}
	}
	return ""
}

func previewImageIDViaCLI(ctx context.Context, binary string, env []string, image, platform string) string {
	if binary == "" {
		binary = "docker"
	}
	read := func(reference string) []byte {
		out, err := executor.RunEnv(ctx, 8*time.Second, env, binary, "manifest", "inspect", reference)
		if err != nil {
			return nil
		}
		return []byte(out.Stdout)
	}
	var manifest struct {
		Config    struct{ Digest string }
		Manifests []struct {
			Digest   string
			Platform struct{ OS, Architecture, Variant string }
		}
	}
	if json.Unmarshal(read(image), &manifest) != nil {
		return ""
	}
	if len(manifest.Manifests) == 0 {
		return manifest.Config.Digest
	}
	digest := matchManifestPlatform(manifest.Manifests, platform)
	if digest == "" {
		return ""
	}
	repo, _, _ := strings.Cut(image, "@")
	if i := strings.LastIndexByte(repo, ':'); i > strings.LastIndexByte(repo, '/') {
		repo = repo[:i]
	}
	if json.Unmarshal(read(repo+"@"+digest), &manifest) != nil {
		return ""
	}
	return manifest.Config.Digest
}
