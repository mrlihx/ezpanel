package docker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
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
		response.OK(c, gin.H{"supported": false, "list": []composePreviewRow{}})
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
	response.OK(c, gin.H{"supported": true, "list": rows})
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
	if platform == "" {
		platform = runtime.GOOS + "/" + runtime.GOARCH
	}
	parts := strings.Split(platform, "/")
	if len(parts) < 2 || len(parts) > 3 {
		return ""
	}
	digest := ""
	for _, item := range manifest.Manifests {
		p := item.Platform
		if p.OS != parts[0] || p.Architecture != parts[1] || (len(parts) == 3 && p.Variant != parts[2]) {
			continue
		}
		if digest != "" {
			return ""
		}
		digest = item.Digest
	}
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
