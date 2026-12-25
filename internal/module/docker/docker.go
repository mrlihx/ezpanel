package docker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/catalog"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	db                *gorm.DB
	cfg               config.Config
	tasks             *task.Manager
	packages          *pkgmgr.Manager
	auth              *auth.Service
	client            *http.Client
	appCatalog        *catalog.Store
	createAppDatabase func(context.Context, string, string, string, string) error
	publicIP          func(context.Context) string
	deploymentHooks   func(context.Context, string, string, string, *task.Log) error
}

func New(db *gorm.DB, cfg config.Config, tasks *task.Manager, packages *pkgmgr.Manager, a *auth.Service) *Module {
	return &Module{db: db, cfg: cfg, tasks: tasks, packages: packages, auth: a, client: engineClient()}
}
func (m *Module) Name() string { return "docker" }

func (m *Module) SetCatalog(source *catalog.Store) { m.appCatalog = source }

func (m *Module) PluginContainerControl(ctx context.Context, id, action string) error {
	return m.json(ctx, "POST", "/containers/"+id+"/"+action, nil, nil)
}

func (m *Module) PluginContainerStats(ctx context.Context, id string) (json.RawMessage, error) {
	var out json.RawMessage
	err := m.json(ctx, "GET", "/containers/"+id+"/stats?stream=false", nil, &out)
	return out, err
}

func (m *Module) PluginContainerLogs(ctx context.Context, id string, lines int, since, until string) (string, error) {
	params := url.Values{"stdout": {"true"}, "stderr": {"true"}, "timestamps": {"true"}, "tail": {strconv.Itoa(lines)}}
	if since != "" {
		params.Set("since", since)
	}
	if until != "" {
		params.Set("until", until)
	}
	res, err := m.call(ctx, "GET", "/containers/"+id+"/logs?"+params.Encode(), nil, "")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	return readOutput(ctx, res.Body)
}

type PluginContainer struct{ ID, Name, Image, Status, Database, Version string }

// 插件只读取容器概要，环境变量、挂载和标签原文不出模块。
func (m *Module) PluginContainers(ctx context.Context) ([]PluginContainer, error) {
	if _, err := m.packages.LookPath("docker"); err != nil {
		return nil, nil
	}
	var rows []struct {
		ID, Image, State string
		Names            []string
		Labels           map[string]string
	}
	if err := m.json(ctx, "GET", "/containers/json?all=true", nil, &rows); err != nil {
		return nil, err
	}
	out := make([]PluginContainer, 0, len(rows))
	for _, row := range rows {
		name := row.ID
		if len(row.Names) > 0 {
			name = strings.TrimPrefix(row.Names[0], "/")
		}
		engine := ""
		if row.Labels["ezpanel.managed"] == "true" {
			engine = row.Labels["ezpanel.database"]
			if engine == "" {
				engine = strings.TrimPrefix(name, "ezpanel-")
			}
			if !pkgmgr.IsDatabaseContainer(engine) {
				engine = ""
			}
			if instance := row.Labels["ezpanel.instance-name"]; engine != "" && instance != "" {
				name = instance
			}
		}
		out = append(out, PluginContainer{ID: row.ID, Name: name, Image: row.Image, Status: row.State, Database: engine, Version: row.Labels["ezpanel.version"]})
	}
	return out, nil
}

var resourceName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,255}$`)

func fail(c *gin.Context, err error) {
	response.FailError(c, response.System, err)
}
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/docker")
	r.Use(func(c *gin.Context) {
		if c.FullPath() != "/api/docker/overview" {
			auth.RequireAdminSession(c)
		}
	})
	r.Use(func(c *gin.Context) {
		switch c.FullPath() {
		case "/api/docker/images/:id/archive", "/api/docker/compose/projects/:name/logs/stream", "/api/docker/containers/:id/files/download", "/api/docker/containers/:id/files/upload":
			c.Next()
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.GET("/overview", m.overview)
	r.GET("/containers", func(c *gin.Context) { m.read(c, "/containers/json?all=true") })
	r.POST("/containers", m.createContainer)
	r.GET("/containers/:id", func(c *gin.Context) {
		suffix := "/json"
		if c.Query("size") == "true" {
			suffix += "?size=true"
		}
		m.readResource(c, "containers", suffix)
	})
	r.GET("/containers/:id/stats", func(c *gin.Context) { m.readResource(c, "containers", "/stats?stream=false") })
	r.GET("/containers/:id/top", func(c *gin.Context) { m.readResource(c, "containers", "/top") })
	r.GET("/containers/:id/logs", m.logs)
	r.POST("/containers/:id/action", m.containerAction)
	r.POST("/containers/:id/exec", m.exec)
	r.POST("/containers/:id/update", m.updateContainer)
	r.POST("/containers/:id/recreate", m.recreateContainer)
	r.POST("/containers/:id/commit", m.commitContainer)
	r.GET("/containers/:id/files", m.listContainerFiles)
	r.GET("/containers/:id/files/content", m.readContainerFileContent)
	r.PUT("/containers/:id/files/content", m.writeContainerFileContent)
	r.POST("/containers/:id/files/mkdir", m.mkdirContainerPath)
	r.POST("/containers/:id/files/create", m.createContainerFile)
	r.POST("/containers/:id/files/rename", m.renameContainerPath)
	r.POST("/containers/:id/files/delete", m.deleteContainerPaths)
	r.POST("/containers/:id/files/chmod", m.chmodContainerPath)
	r.POST("/containers/:id/files/upload", m.uploadContainerFile)
	r.GET("/containers/:id/files/download", m.downloadContainerFile)
	r.DELETE("/containers/:id", m.removeContainer)
	r.GET("/images", func(c *gin.Context) { m.read(c, "/images/json?all=false") })
	r.GET("/images/search", m.search)
	r.GET("/images/:id/archive", m.imageArchive)
	r.POST("/images/pull", m.imageTransfer)
	r.POST("/images/push", m.imageTransfer)
	r.POST("/images/load", m.loadImage)
	r.POST("/images/build", m.buildImage)
	r.POST("/images/:id/tag", m.tag)
	r.DELETE("/images/:id", func(c *gin.Context) { m.remove(c, "images") })
	r.GET("/networks", func(c *gin.Context) { m.read(c, "/networks") })
	r.POST("/networks", m.createNetwork)
	r.GET("/networks/:id", func(c *gin.Context) { m.readResource(c, "networks", "") })
	r.POST("/networks/:id/connect", m.connectNetwork)
	r.DELETE("/networks/:id", func(c *gin.Context) { m.remove(c, "networks") })
	r.GET("/volumes", func(c *gin.Context) { m.read(c, "/volumes") })
	r.POST("/volumes", m.createVolume)
	r.GET("/volumes/:id", func(c *gin.Context) { m.readResource(c, "volumes", "") })
	r.DELETE("/volumes/:id", func(c *gin.Context) { m.remove(c, "volumes") })
	r.POST("/prune/:kind", m.prune)
	r.GET("/appstore", m.listDockerAppStore)
	r.GET("/appstore/apps/:id/config", m.getStoreAppConfig)
	r.POST("/appstore/refresh", m.refreshDockerAppStore)
	r.GET("/appstore/source", m.getDockerAppStoreSource)
	r.PUT("/appstore/source", m.saveDockerAppStoreSource)
	r.GET("/appstore/mysql", m.listDockerAppMySQL)
	r.GET("/appstore/databases", m.listStoreDatabases)
	r.GET("/appstore/addresses", m.listStoreAddresses)
	r.POST("/appstore/deploy", m.deployDockerApp)
	r.POST("/appstore/retry", m.retryDockerApp)
	r.POST("/compose/:project/upgrade", m.upgradeComposeProject)
	r.GET("/compose/projects", m.listComposeProjects)
	r.POST("/compose/projects", m.createComposeProject)
	r.POST("/compose/projects/validate", m.validateComposeProject)
	r.GET("/compose/projects/:name", m.composeProjectDetail)
	r.PUT("/compose/projects/:name/files", m.updateComposeFiles)
	r.POST("/compose/projects/:name/action", m.composeProjectAction)
	r.POST("/compose/projects/:name/upgrade", m.upgradeComposeProject)
	r.GET("/compose/projects/:name/upgrade-preview", m.composeUpgradePreview)
	r.DELETE("/compose/projects/:name", m.deleteComposeProject)
	r.GET("/compose/projects/:name/logs", m.composeProjectLogs)
	r.GET("/compose/projects/:name/logs/stream", m.streamComposeProjectLogs)
	r.GET("/compose/projects/:name/revisions", m.listComposeRevisions)
	r.GET("/compose/projects/:name/revisions/:revision", m.composeRevisionDetail)
	r.POST("/compose/projects/:name/revisions/:revision/rollback", m.rollbackComposeRevision)
	r.GET("/compose/templates", m.composeTemplates)
	r.POST("/compose/templates", m.saveComposeTemplate)
	r.POST("/compose/templates/import", m.importComposeTemplate)
	r.POST("/compose/templates/from-project", m.saveComposeProjectTemplate)
	r.GET("/compose/templates/:id", m.composeTemplate)
	r.PUT("/compose/templates/:id", m.saveComposeTemplate)
	r.DELETE("/compose/templates/:id", m.deleteComposeTemplate)
	r.POST("/compose/templates/:id/deploy", m.deployComposeTemplate)
	r.GET("/compose/templates/:id/export", m.exportComposeTemplate)
	r.GET("/registries", m.registries)
	r.POST("/registries", m.saveRegistry)
	r.DELETE("/registries/:id", m.deleteRegistry)
	r.POST("/registries/:id/test", m.testRegistry)
}
func resource(c *gin.Context) (string, bool) {
	id := c.Param("id")
	if !resourceName.MatchString(id) {
		response.FailEvent(c, response.Invalid, "api.resource_identifier_invalid")
		return "", false
	}
	return url.PathEscape(id), true
}
func (m *Module) read(c *gin.Context, path string) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	var out any
	if err := m.json(ctx, "GET", path, nil, &out); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, out)
}
func (m *Module) readResource(c *gin.Context, kind, suffix string) {
	if id, ok := resource(c); ok {
		m.read(c, "/"+kind+"/"+id+suffix)
	}
}
func (m *Module) overview(c *gin.Context) {
	state, err := m.packages.Status(c.Request.Context(), "docker")
	if err != nil {
		fail(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	var info, version, usage map[string]any
	if err = m.json(ctx, "GET", "/info", nil, &info); err != nil {
		response.OK(c, gin.H{"installed": state.Installed, "running": false, "notice": localize.FromRequest(c.Request).RenderError(err)})
		return
	}
	if err = m.json(ctx, "GET", "/version", nil, &version); err != nil {
		fail(c, err)
		return
	}
	if err = m.json(ctx, "GET", "/system/df", nil, &usage); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"installed": true, "running": true, "info": info, "version": version, "usage": usage})
}

type containerInput struct {
	Name    string   `json:"name"`
	Image   string   `json:"image"`
	Command []string `json:"command"`
	Env     []string `json:"env"`
	Ports   []struct {
		HostIP    string `json:"hostIp"`
		Host      int    `json:"host"`
		Container int    `json:"container"`
		Protocol  string `json:"protocol"`
	} `json:"ports"`
	Mounts    []containerMountInput `json:"mounts"`
	Network   string                `json:"network"`
	Restart   string                `json:"restart"`
	MemoryMB  int64                 `json:"memoryMB"`
	CPUs      float64               `json:"cpus"`
	AutoStart bool                  `json:"autoStart"`
}

func validImage(value string) bool {
	return value != "" && len(value) <= 512 && !strings.ContainsAny(value, " \t\r\n?&#")
}
func (m *Module) createContainer(c *gin.Context) {
	var in containerInput
	if !response.Bind(c, &in) {
		return
	}
	if !resourceName.MatchString(in.Name) || !validImage(in.Image) || in.MemoryMB < 0 || in.MemoryMB > 1048576 || in.CPUs < 0 || in.CPUs > 1024 {
		response.FailEvent(c, response.Invalid, "api.invalid_container_name_image_or_resource_limit")
		return
	}
	switch in.Restart {
	case "no", "always", "unless-stopped", "on-failure":
	default:
		response.FailEvent(c, response.Invalid, "api.restart_policy_invalid")
		return
	}
	ports := map[string]any{}
	exposed := map[string]any{}
	for _, p := range in.Ports {
		if p.Host < 1 || p.Host > 65535 || p.Container < 1 || p.Container > 65535 || (p.Protocol != "tcp" && p.Protocol != "udp") {
			response.FailEvent(c, response.Invalid, "api.port_needs_1_65535_protocol_tcp_udp")
			return
		}
		key := strconv.Itoa(p.Container) + "/" + p.Protocol
		exposed[key] = gin.H{}
		if ports[key] == nil {
			ports[key] = []gin.H{}
		}
		ports[key] = append(ports[key].([]gin.H), gin.H{"HostIp": p.HostIP, "HostPort": strconv.Itoa(p.Host)})
	}
	mounts, err := containerMounts(m.cfg.InstallDir, in.Mounts)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	// 默认同步宿主机时区（若用户未显式配置 TZ 或挂载 /etc/localtime）
	envList := append([]string(nil), in.Env...)
	hasTZ := false
	for _, kv := range envList {
		if strings.HasPrefix(kv, "TZ=") {
			hasTZ = true
			break
		}
	}
	if !hasTZ {
		if tz := pkgmgr.HostTimezone(m.cfg.Current().Timezone); tz != "" {
			envList = append(envList, "TZ="+tz)
		}
	}
	hasLocaltime := false
	for _, mt := range mounts {
		if mt["Target"] == "/etc/localtime" {
			hasLocaltime = true
			break
		}
	}
	if !hasLocaltime && runtime.GOOS == "linux" {
		if resolved, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
			if info, err := os.Stat(resolved); err == nil && !info.IsDir() {
				mounts = append(mounts, map[string]any{
					"Type":     "bind",
					"Source":   resolved,
					"Target":   "/etc/localtime",
					"ReadOnly": true,
				})
			}
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
	defer cancel()
	var out struct {
		ID       string   `json:"Id"`
		Warnings []string `json:"Warnings"`
	}
	body := gin.H{"Image": in.Image, "Cmd": in.Command, "Env": envList, "ExposedPorts": exposed, "Labels": gin.H{"ezpanel.created": "true"}, "HostConfig": gin.H{"PortBindings": ports, "Mounts": mounts, "NetworkMode": in.Network, "RestartPolicy": gin.H{"Name": in.Restart}, "Memory": in.MemoryMB * 1024 * 1024, "NanoCpus": int64(in.CPUs * 1e9)}}
	if err := m.json(ctx, "POST", "/containers/create?name="+url.QueryEscape(in.Name), body, &out); err != nil {
		fail(c, err)
		return
	}
	if in.AutoStart {
		if err := m.json(ctx, "POST", "/containers/"+out.ID+"/start", nil, nil); err != nil {
			response.FailEvent(c, response.System, "api.packagings_have_been_created_but_not_activated", response.Summary(err.Error()))
			return
		}
	}
	response.OK(c, gin.H{"id": out.ID, "warnings": out.Warnings})
}
func (m *Module) containerAction(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Action string `json:"action"`
		Name   string `json:"name"`
	}
	if !response.Bind(c, &in) {
		return
	}
	path := "/containers/" + id + "/" + in.Action
	switch in.Action {
	case "start", "stop", "restart", "pause", "unpause", "kill":
	case "rename":
		if !resourceName.MatchString(in.Name) {
			response.FailEvent(c, response.Invalid, "api.the_name_of_the_container_is_invalid")
			return
		}
		path += "?name=" + url.QueryEscape(in.Name)
	default:
		response.FailEvent(c, response.Invalid, "api.operation_invalid")
		return
	}
	release, err := m.tasks.Acquire("docker:container:" + id)
	if err != nil {
		fail(c, err)
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
	defer cancel()
	if in.Action == "rename" {
		var item struct {
			Config struct{ Labels map[string]string }
		}
		if err := m.json(ctx, "GET", "/containers/"+id+"/json", nil, &item); err != nil {
			fail(c, err)
			return
		}
		if owner := containerConfigOwner(item.Config.Labels); owner != "" {
			response.FailEvent(c, response.Conflict, "api.manage_this_container_s_configuration_in", owner)
			return
		}
	}
	if err = m.json(ctx, "POST", path, nil, nil); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, nil)
}
func (m *Module) updateContainer(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Restart  string   `json:"restart"`
		Retries  int      `json:"retries"`
		MemoryMB *int64   `json:"memoryMB"`
		CPUs     *float64 `json:"cpus"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if (in.MemoryMB != nil && (*in.MemoryMB < 0 || *in.MemoryMB > 1048576)) ||
		(in.CPUs != nil && (*in.CPUs < 0 || *in.CPUs > 1024)) || in.Retries < 0 || in.Retries > 1000 {
		response.FailEvent(c, response.Invalid, "api.resource_limitations_are_not_valid")
		return
	}
	switch in.Restart {
	case "", "no", "always", "unless-stopped", "on-failure":
	default:
		response.FailEvent(c, response.Invalid, "api.restart_policy_invalid")
		return
	}
	release, err := m.tasks.Acquire("docker:container:" + id)
	if err != nil {
		fail(c, err)
		return
	}
	defer release()
	ctx := c.Request.Context()
	body := gin.H{}
	if in.Restart != "" {
		body["RestartPolicy"] = gin.H{"Name": in.Restart, "MaximumRetryCount": in.Retries}
	}
	if in.MemoryMB != nil || in.CPUs != nil {
		var current struct {
			HostConfig struct{ Memory, MemorySwap, NanoCpus, CpuQuota, CpuPeriod int64 }
		}
		if err := m.json(ctx, "GET", "/containers/"+id+"/json", nil, &current); err != nil {
			fail(c, err)
			return
		}
		host := current.HostConfig
		if in.MemoryMB != nil {
			memory := *in.MemoryMB << 20
			if memory == 0 && host.Memory > 0 {
				response.FailEvent(c, response.Invalid, "api.docker_thermal_update_cannot_remove_the_existing")
				return
			}
			if memory > 0 && memory != host.Memory {
				body["Memory"] = memory
				// 保留现有交换空间额度，首次限制内存时使用 Docker 默认比例。
				switch {
				case host.MemorySwap == -1:
					body["MemorySwap"] = int64(-1)
				case host.MemorySwap == 0:
					body["MemorySwap"] = 2 * memory
				case host.MemorySwap < memory:
					body["MemorySwap"] = memory + max(int64(0), host.MemorySwap-host.Memory)
				}
			}
		}
		if in.CPUs != nil {
			cpus := int64(math.Round(*in.CPUs * 1e9))
			if cpus == 0 && (host.NanoCpus > 0 || host.CpuQuota > 0) {
				response.FailEvent(c, response.Invalid, "api.docker_thermal_update_cannot_remove_the_current")
				return
			}
			if cpus > 0 && cpus != host.NanoCpus {
				if host.NanoCpus == 0 && (host.CpuQuota != 0 || host.CpuPeriod > 0) {
					period := host.CpuPeriod
					if period == 0 {
						period = 100000
					}
					body["CpuQuota"] = int64(math.Round(*in.CPUs * float64(period)))
				} else {
					body["NanoCpus"] = cpus
				}
			}
		}
	}
	if len(body) == 0 {
		response.OK(c, gin.H{})
		return
	}
	var out any
	if err := m.json(ctx, "POST", "/containers/"+id+"/update", body, &out); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, out)
}
func (m *Module) removeContainer(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	release, err := m.tasks.Acquire("docker:container:" + id)
	if err != nil {
		fail(c, err)
		return
	}
	defer release()
	var info struct {
		Name   string
		Config struct{ Labels map[string]string }
	}
	if err := m.json(c.Request.Context(), "GET", "/containers/"+id+"/json", nil, &info); err != nil {
		fail(c, err)
		return
	}
	if info.Config.Labels["ezpanel.managed"] == "true" {
		engine := info.Config.Labels["ezpanel.database"]
		if engine == "" {
			engine = strings.TrimPrefix(info.Name, "/ezpanel-")
		}
		if pkgmgr.IsDatabaseContainer(engine) && engine != "memcached" {
			response.FailEvent(c, response.Invalid, "api.please_check_the_database_and_unload_the")
			return
		}
	}
	path := "/containers/" + id + "?v=false&force=" + strconv.FormatBool(c.Query("force") == "true")
	if err := m.json(c.Request.Context(), "DELETE", path, nil, nil); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, nil)
}
func (m *Module) remove(c *gin.Context, kind string) {
	id, ok := resource(c)
	if !ok {
		return
	}
	if kind == "networks" {
		if id == "ezpanel-network" {
			response.FailEvent(c, response.Invalid, "api.ezpanel_network_for_a_panel_with_a")
			return
		}
		var netInfo struct {
			Name string `json:"Name"`
		}
		if err := m.json(c.Request.Context(), "GET", "/networks/"+id, nil, &netInfo); err == nil && netInfo.Name == "ezpanel-network" {
			response.FailEvent(c, response.Invalid, "api.ezpanel_network_for_a_panel_with_a")
			return
		}
	}
	if err := m.json(c.Request.Context(), "DELETE", "/"+kind+"/"+id, nil, nil); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, nil)
}
func readOutput(ctx context.Context, r io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, (2<<20)+1))
	if err != nil {
		return "", err
	}
	truncated := len(b) > 2<<20
	if truncated {
		b = b[:2<<20]
	}
	var text strings.Builder
	if len(b) >= 8 && (b[0] == 1 || b[0] == 2) && b[1] == 0 && b[2] == 0 && b[3] == 0 {
		for len(b) >= 8 {
			n := int(binary.BigEndian.Uint32(b[4:8]))
			b = b[8:]
			if n > len(b) {
				text.Write(b)
				break
			}
			text.Write(b[:n])
			b = b[n:]
		}
	} else {
		text.Write(b)
	}
	if truncated {
		text.WriteByte('\n')
		text.WriteString(localize.InContext(ctx).Render(localize.New("docker.logs.truncated")))
	}
	return text.String(), nil
}
func (m *Module) logs(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	params := url.Values{"stdout": {"true"}, "stderr": {"true"}, "timestamps": {"true"}, "tail": {"500"}}
	for _, key := range []string{"since", "until"} {
		if value := c.Query(key); value != "" {
			if timestamp, err := strconv.ParseInt(value, 10, 64); err != nil || timestamp < 0 {
				response.FailEvent(c, response.Invalid, "api.log_time_range_invalid")
				return
			}
			params.Set(key, value)
		}
	}
	res, err := m.call(ctx, "GET", "/containers/"+id+"/logs?"+params.Encode(), nil, "")
	if err != nil {
		fail(c, err)
		return
	}
	defer res.Body.Close()
	text, err := readOutput(ctx, res.Body)
	if err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"content": text})
}
func (m *Module) exec(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Command []string `json:"command"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Command) == 0 || len(in.Command) > 64 {
		response.FailEvent(c, response.Invalid, "api.please_enter_an_array_of_command_parameters")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
	defer cancel()
	var out struct {
		ID string `json:"Id"`
	}
	if err := m.json(ctx, "POST", "/containers/"+id+"/exec", gin.H{"AttachStdout": true, "AttachStderr": true, "Cmd": in.Command}, &out); err != nil {
		fail(c, err)
		return
	}
	res, err := m.call(ctx, "POST", "/exec/"+out.ID+"/start", gin.H{"Detach": false, "Tty": false}, "")
	if err != nil {
		fail(c, err)
		return
	}
	defer res.Body.Close()
	text, err := readOutput(ctx, res.Body)
	if err != nil {
		fail(c, err)
		return
	}
	var status any
	if err = m.json(ctx, "GET", "/exec/"+out.ID+"/json", nil, &status); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"content": text, "status": status})
}
func (m *Module) search(c *gin.Context) {
	term := strings.TrimSpace(c.Query("term"))
	if term == "" || len(term) > 128 {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_image_name")
		return
	}
	m.read(c, "/images/search?limit=30&term="+url.QueryEscape(term))
}

// Docker Engine 的拉取 API 会把没有标签或摘要的引用视为拉取所有标签。
func imagePullReference(image string) string {
	if !strings.ContainsRune(image, '@') && !strings.ContainsRune(image[strings.LastIndexByte(image, '/')+1:], ':') {
		return image + ":latest"
	}
	return image
}

func (m *Module) imageTransfer(c *gin.Context) {
	var in struct {
		Image      string `json:"image"`
		RegistryID string `json:"registryId"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !validImage(in.Image) {
		response.FailEvent(c, response.Invalid, "api.image_reference_invalid")
		return
	}
	authHeader, err := m.registryAuth(in.RegistryID)
	if err != nil {
		fail(c, err)
		return
	}
	action := "pull"
	var path string
	if strings.HasSuffix(c.FullPath(), "/push") {
		action = "push"
		path = "/images/" + url.PathEscape(in.Image) + "/push"
	} else {
		in.Image = imagePullReference(in.Image)
		path = "/images/create?fromImage=" + url.QueryEscape(in.Image)
	}
	session := auth.Current(c)
	taskID, err := m.tasks.Submit(task.Meta{Module: "docker", Action: action, ResourceID: in.Image, Target: in.Image, LockKey: "docker:image:" + in.Image, Username: session.User.Username, IP: m.auth.ClientIP(c)}, func(ctx context.Context, log *task.Log) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
		defer cancel()
		err := m.stream(ctx, path, authHeader, log.Line)
		return gin.H{"image": in.Image}, err
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": taskID})
}
func (m *Module) tag(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Repository string `json:"repository"`
		Tag        string `json:"tag"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !validImage(in.Repository) || !resourceName.MatchString(in.Tag) {
		response.FailEvent(c, response.Invalid, "api.invalid_image_name_or_label")
		return
	}
	if err := m.json(c.Request.Context(), "POST", "/images/"+id+"/tag?repo="+url.QueryEscape(in.Repository)+"&tag="+url.QueryEscape(in.Tag), nil, nil); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, nil)
}
func (m *Module) createNetwork(c *gin.Context) {
	var in struct {
		Name     string `json:"name"`
		Driver   string `json:"driver"`
		Subnet   string `json:"subnet"`
		Gateway  string `json:"gateway"`
		Internal bool   `json:"internal"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !resourceName.MatchString(in.Name) || (in.Driver != "bridge" && in.Driver != "macvlan") {
		response.FailEvent(c, response.Invalid, "api.invalid_network_name_or_driver")
		return
	}
	body := gin.H{"Name": in.Name, "Driver": in.Driver, "Internal": in.Internal, "CheckDuplicate": true, "Labels": gin.H{"ezpanel.created": "true"}}
	if in.Subnet != "" {
		body["IPAM"] = gin.H{"Config": []gin.H{{"Subnet": in.Subnet, "Gateway": in.Gateway}}}
	}
	var out any
	if err := m.json(c.Request.Context(), "POST", "/networks/create", body, &out); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, out)
}
func (m *Module) connectNetwork(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Container  string `json:"container"`
		Disconnect bool   `json:"disconnect"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !resourceName.MatchString(in.Container) {
		response.FailEvent(c, response.Invalid, "api.the_container_identification_is_invalid")
		return
	}
	action := "connect"
	if in.Disconnect {
		action = "disconnect"
	}
	if err := m.json(c.Request.Context(), "POST", "/networks/"+id+"/"+action, gin.H{"Container": in.Container}, nil); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, nil)
}
func (m *Module) createVolume(c *gin.Context) {
	var in struct {
		Name   string            `json:"name"`
		Labels map[string]string `json:"labels"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !resourceName.MatchString(in.Name) {
		response.FailEvent(c, response.Invalid, "api.invalid_volume_name")
		return
	}
	var out any
	if in.Labels == nil {
		in.Labels = make(map[string]string)
	}
	in.Labels["ezpanel.created"] = "true"
	if err := m.json(c.Request.Context(), "POST", "/volumes/create", gin.H{"Name": in.Name, "Driver": "local", "Labels": in.Labels}, &out); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, out)
}
func (m *Module) prune(c *gin.Context) {
	kind := c.Param("kind")
	path := "/" + kind + "/prune"
	var filters string
	switch kind {
	case "images":
		switch c.Query("scope") {
		case "", "dangling":
			filters = `{"dangling":["true"]}`
		case "unused":
			filters = `{"dangling":["false"]}`
		default:
			response.FailEvent(c, response.Invalid, "api.image_cleanup_range_invalid")
			return
		}
	case "volumes":
		filters = `{"all":["true"]}`
	case "containers":
		m.pruneStandaloneContainers(c)
		return
	case "networks":
	default:
		response.FailEvent(c, response.Invalid, "api.invalid_type_of_cleanup")
		return
	}
	if filters != "" {
		path += "?filters=" + url.QueryEscape(filters)
	}
	var out any
	if err := m.json(c.Request.Context(), "POST", path, nil, &out); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, out)
}
