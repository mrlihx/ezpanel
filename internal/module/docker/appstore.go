package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/catalog"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

type AppEnvField = catalog.Field
type DockerAppSpec catalog.App

type DockerAppItem struct {
	DockerAppSpec
	CatalogRevision uint64 `json:"catalogRevision"`
	Installed       bool   `json:"installed"`
	ProjectName     string `json:"projectName,omitempty"`
	Status          string `json:"status,omitempty"`
	CanRetry        bool   `json:"canRetry,omitempty"`
	CanConnect      bool   `json:"canConnect,omitempty"`
	DataDir         string `json:"dataDir,omitempty"`
}

var dockerAppCatalog = catalog.Builtin().Apps

func findDockerApp(id string) (DockerAppSpec, bool) {
	return lookupStoreApp(dockerAppCatalog, id)
}

func lookupStoreApp(apps []catalog.App, id string) (DockerAppSpec, bool) {
	for _, app := range apps {
		if app.ID == id {
			return DockerAppSpec(app), true
		}
	}
	return DockerAppSpec{}, false
}

func formatDotEnvLine(key, value string) string {
	cleaned := strings.ReplaceAll(strings.ReplaceAll(value, "\r", ""), "\n", "")
	if key == "DOZZLE_ADMIN_PASSWORD_HASH" || key == "TRAEFIK_ADMIN_PASSWORD_HASH" {
		return key + "='" + cleaned + "'"
	}
	if strings.ContainsAny(cleaned, " \t#\\\"'$") {
		escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", "$$").Replace(cleaned)
		return key + `="` + escaped + `"`
	}
	return key + "=" + cleaned
}

func (m *Module) upgradeComposeProject(c *gin.Context) {
	name := c.Param("project")
	if name == "" {
		name = c.Param("name")
	}
	if !validExistingComposeName(name) {
		response.FailEvent(c, response.Invalid, "api.invalid_compose_project_name")
		return
	}
	var in struct {
		AdminPassword string `json:"adminPassword"`
		AdminRevision string `json:"adminRevision"`
	}
	if c.Request.ContentLength != 0 && !response.Bind(c, &in) {
		return
	}
	username := auth.Current(c).User.Username
	m.submitComposeTask(c, name, "upgrade", func(ctx context.Context, log *task.Log) error {
		project, err := m.getComposeProject(ctx, name)
		if err != nil {
			return err
		}
		project, err = m.checkComposeFiles(project, true)
		if err != nil {
			return err
		}
		cli, err := detectComposeCLI(ctx)
		if err != nil {
			return err
		}
		migration, err := m.adminComposeMigration(ctx, cli, project, in.AdminPassword)
		if err != nil {
			return err
		}
		if migration.app != "" {
			log.Secrets(in.AdminPassword)
			if strings.TrimSpace(in.AdminPassword) == "" || in.AdminRevision != migration.revision {
				return fmt.Errorf("请先预览 %s 管理入口迁移，并设置管理员密码", migration.app)
			}
			running, err := m.adminComposeRunning(ctx, name)
			if err != nil {
				return err
			}
			change := composeFileChange{YAML: &migration.yaml, Env: &migration.env}
			beforeYAML, beforeEnv, err := m.composeFileState(project)
			if err != nil {
				return err
			}
			change.prepare = func(staged composeProjectView) error {
				if err := cli.checkAdminCompose(ctx, staged, migration.app); err != nil {
					return err
				}
				return cli.run(ctx, staged, log, "pull")
			}
			if err := m.persistComposeFiles(ctx, cli, project, change, username); err != nil {
				return err
			}
			if err := cli.checkAdminCompose(ctx, project, migration.app); err != nil {
				return errors.Join(err, beforeYAML.restore(), beforeEnv.restore())
			}
			if err := m.deployCompose(ctx, cli, project, log, false, true, false); err != nil {
				recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
				defer cancel()
				restoreErr := m.restoreAdminCompose(recovery, cli, project, log, beforeYAML, beforeEnv, running)
				if restoreErr != nil {
					restoreErr = fmt.Errorf("编排升级部分生效，恢复原运行状态失败：%w", restoreErr)
				}
				return errors.Join(err, restoreErr)
			}
			return nil
		}
		if err := cli.run(ctx, project, log, "pull"); err != nil {
			return err
		}
		return m.deployCompose(ctx, cli, project, log, false, true, false)
	})
}

type ContainerFileEntry struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	IsDir       bool   `json:"isDir"`
	IsSymlink   bool   `json:"isSymlink"`
	LinkTarget  string `json:"linkTarget,omitempty"`
	Size        int64  `json:"size"`
	Mode        string `json:"mode"`
	Permissions string `json:"permissions"`
	Owner       string `json:"owner"`
	Group       string `json:"group"`
	ModTime     string `json:"modTime"`
}

const maxContainerTextFileBytes = 512 * 1024

var containerChmodRe = regexp.MustCompile(`^[0-7]{3,4}$`)

func permStringToOctal(perms string) string {
	if len(perms) < 10 {
		return ""
	}
	var special, u, g, o int
	if perms[1] == 'r' {
		u |= 4
	}
	if perms[2] == 'w' {
		u |= 2
	}
	switch perms[3] {
	case 'x':
		u |= 1
	case 's':
		u |= 1
		special |= 4
	case 'S':
		special |= 4
	}
	if perms[4] == 'r' {
		g |= 4
	}
	if perms[5] == 'w' {
		g |= 2
	}
	switch perms[6] {
	case 'x':
		g |= 1
	case 's':
		g |= 1
		special |= 2
	case 'S':
		special |= 2
	}
	if perms[7] == 'r' {
		o |= 4
	}
	if perms[8] == 'w' {
		o |= 2
	}
	switch perms[9] {
	case 'x':
		o |= 1
	case 't':
		o |= 1
		special |= 1
	case 'T':
		special |= 1
	}
	return fmt.Sprintf("%o%o%o%o", special, u, g, o)
}

func sanitizeContainerPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "/", nil
	}
	if strings.ContainsAny(raw, "\x00\r\n") {
		return "", localize.Error("error.path_contains_invalid_characters")
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return path.Clean(raw), nil
}

func (m *Module) execContainerCmd(ctx context.Context, id string, cmd []string) (string, int, error) {
	var out struct {
		ID string `json:"Id"`
	}
	if err := m.json(ctx, "POST", "/containers/"+id+"/exec", gin.H{
		"AttachStdout": true,
		"AttachStderr": true,
		"Cmd":          cmd,
	}, &out); err != nil {
		return "", -1, err
	}
	res, err := m.call(ctx, "POST", "/exec/"+out.ID+"/start", gin.H{"Detach": false, "Tty": false}, "")
	if err != nil {
		return "", -1, err
	}
	defer res.Body.Close()
	text, err := readOutput(ctx, res.Body)
	if err != nil {
		return "", -1, err
	}
	var inspect struct {
		ExitCode int `json:"ExitCode"`
	}
	if err := m.json(ctx, "GET", "/exec/"+out.ID+"/json", nil, &inspect); err != nil {
		return text, -1, err
	}
	return text, inspect.ExitCode, nil
}

var lsFullISORe = regexp.MustCompile(`^([dlcbps-][rwxstST-]{9}[.@+]?)\s+\d+\s+(\S+)\s+(\S+)\s+(\d+)\s+(\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}(?:\.\d+)?\s+[+-]\d{4})\s+(.+)$`)
var lsClassicRe = regexp.MustCompile(`^([dlcbps-][rwxstST-]{9}[.@+]?)\s+\d+\s+(\S+)\s+(\S+)\s+(\d+)\s+(\S+\s+\d+\s+\S+)\s+(.+)$`)

func parseContainerLsOutput(dirPath, output string) []ContainerFileEntry {
	entries := []ContainerFileEntry{}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" || strings.HasPrefix(line, "total ") {
			continue
		}
		var perms, owner, group, sizeStr, modTime, namePart string
		if m := lsFullISORe.FindStringSubmatch(line); m != nil {
			perms, owner, group, sizeStr, modTime, namePart = m[1], m[2], m[3], m[4], m[5], m[6]
			if len(modTime) >= 19 {
				modTime = modTime[:19]
			}
		} else if m := lsClassicRe.FindStringSubmatch(line); m != nil {
			perms, owner, group, sizeStr, modTime, namePart = m[1], m[2], m[3], m[4], m[5], m[6]
		} else {
			continue
		}
		name := namePart
		linkTarget := ""
		isSymlink := strings.HasPrefix(perms, "l")
		if isSymlink {
			if idx := strings.Index(namePart, " -> "); idx >= 0 {
				name = namePart[:idx]
				linkTarget = namePart[idx+4:]
			}
		}
		if name == "." || name == ".." || name == "" {
			continue
		}
		size, _ := strconv.ParseInt(sizeStr, 10, 64)
		fullPath := path.Join(dirPath, name)
		entries = append(entries, ContainerFileEntry{
			Name:        name,
			Path:        fullPath,
			IsDir:       strings.HasPrefix(perms, "d"),
			IsSymlink:   isSymlink,
			LinkTarget:  linkTarget,
			Size:        size,
			Mode:        permStringToOctal(perms),
			Permissions: perms,
			Owner:       owner,
			Group:       group,
			ModTime:     modTime,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries
}

func (m *Module) listContainerFiles(c *gin.Context) {
	page, size, valid := response.Page(c, 100, 50)
	if !valid {
		return
	}
	id, ok := resource(c)
	if !ok {
		return
	}
	dirPath, err := sanitizeContainerPath(c.Query("path"))
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	out, code, err := m.execContainerCmd(ctx, id, []string{"ls", "-la", "--time-style=full-iso", dirPath})
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		// BusyBox / Alpine fallback without --time-style
		out, code, err = m.execContainerCmd(ctx, id, []string{"ls", "-la", dirPath})
		if err != nil {
			fail(c, err)
			return
		}
		if code != 0 {
			msg := strings.TrimSpace(out)
			if msg == "" {
				response.FailEvent(c, response.Invalid, "docker.file.list")
				return
			}
			response.Fail(c, response.Invalid, response.Summary(msg))
			return
		}
	}
	entries := parseContainerLsOutput(dirPath, out)
	if keyword := strings.ToLower(strings.TrimSpace(c.Query("keyword"))); keyword != "" {
		filtered := entries[:0]
		for _, entry := range entries {
			if strings.Contains(strings.ToLower(entry.Name), keyword) {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	}
	total := len(entries)
	if response.PageRequested(c) {
		entries = response.PageSlice(entries, page, size)
	}
	response.OK(c, gin.H{
		"path":    dirPath,
		"entries": entries,
		"total":   total,
	})
}

func (m *Module) downloadContainerFile(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	filePath, err := sanitizeContainerPath(c.Query("path"))
	if err != nil || filePath == "/" {
		response.FailEvent(c, response.Invalid, "api.please_specify_the_file_path_to_download")
		return
	}
	res, err := m.call(c.Request.Context(), "GET", "/containers/"+id+"/archive?path="+url.QueryEscape(filePath), nil, "")
	if err != nil {
		fail(c, err)
		return
	}
	defer res.Body.Close()

	base := path.Base(filePath)
	tr := tar.NewReader(res.Body)
	hdr, err := tr.Next()
	if err != nil {
		fail(c, localize.Wrap("error.failed_to_read_container_file", 0, err))
		return
	}
	if hdr.Typeflag == tar.TypeDir {
		response.FailEvent(c, response.Invalid, "api.direct_downloading_directories_is_not_supported_select")
		return
	}
	filename := base
	if filename == "" || filename == "." || filename == "/" {
		filename = hdr.Name
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, strings.ReplaceAll(filename, `"`, ""), url.PathEscape(filename)))
	if hdr.Size >= 0 {
		c.Header("Content-Length", strconv.FormatInt(hdr.Size, 10))
	}
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, tr)
}

func (m *Module) copyTarToContainer(ctx context.Context, id, destDir string, tarBody io.Reader) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://docker/containers/"+id+"/archive?path="+url.QueryEscape(destDir), tarBody)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-tar")
	res, err := m.client.Do(req)
	if err != nil {
		return localize.Error("error.unable_to_connect_to_this_machine_docker")
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&msg)
		if msg.Message == "" {
			msg.Message = res.Status
		}
		return fmt.Errorf("Docker：%s", msg.Message)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return nil
}

func (m *Module) copyFileToContainer(ctx context.Context, id, filePath string, data []byte, mode int64) error {
	destDir := path.Dir(filePath)
	baseName := path.Base(filePath)
	if baseName == "" || baseName == "." || baseName == "/" {
		return localize.Error("error.file_path_invalid")
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	hdr := &tar.Header{
		Name:     baseName,
		Mode:     mode,
		Size:     int64(len(data)),
		ModTime:  time.Now(),
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if len(data) > 0 {
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return m.copyTarToContainer(ctx, id, destDir, &buf)
}

func (m *Module) readContainerFileContent(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	filePath, err := sanitizeContainerPath(c.Query("path"))
	if err != nil || filePath == "/" {
		response.FailEvent(c, response.Invalid, "api.please_specify_the_path_to_the_file")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	res, err := m.call(ctx, "GET", "/containers/"+id+"/archive?path="+url.QueryEscape(filePath), nil, "")
	if err != nil {
		fail(c, err)
		return
	}
	defer res.Body.Close()

	tr := tar.NewReader(res.Body)
	hdr, err := tr.Next()
	if err != nil {
		fail(c, localize.Wrap("error.failed_to_read_container_file", 0, err))
		return
	}
	if hdr.Typeflag == tar.TypeDir {
		response.FailEvent(c, response.Invalid, "api.cannot_edit_directory_online")
		return
	}

	var data []byte
	if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
		out, code, execErr := m.execContainerCmd(ctx, id, []string{"head", "-c", strconv.Itoa(maxContainerTextFileBytes + 1), "--", filePath})
		if execErr != nil {
			fail(c, execErr)
			return
		}
		if code != 0 {
			msg := strings.TrimSpace(out)
			if msg == "" {
				response.FailEvent(c, response.Invalid, "docker.file.symlink")
				return
			}
			response.Fail(c, response.Invalid, response.Summary(msg))
			return
		}
		data = []byte(out)
	} else {
		if hdr.Size > maxContainerTextFileBytes {
			response.FailEvent(c, response.Invalid, "api.512_kb_more_files_are_not_supported")
			return
		}
		data, err = io.ReadAll(io.LimitReader(tr, maxContainerTextFileBytes+1))
		if err != nil {
			fail(c, localize.Wrap("error.failed_to_read_the_container_file", 0, err))
			return
		}
	}

	if len(data) > maxContainerTextFileBytes {
		response.FailEvent(c, response.Invalid, "api.512_kb_more_files_are_not_supported")
		return
	}
	if bytes.IndexByte(data, 0) >= 0 {
		response.FailEvent(c, response.Invalid, "api.binary_files_detected_and_online_editing_not")
		return
	}
	response.OK(c, gin.H{
		"path":    filePath,
		"content": string(data),
		"size":    len(data),
	})
}

func (m *Module) writeContainerFileContent(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !response.Bind(c, &in) {
		return
	}
	filePath, err := sanitizeContainerPath(in.Path)
	if err != nil || filePath == "/" {
		response.FailEvent(c, response.Invalid, "api.please_specify_a_valid_file_path")
		return
	}
	if len(in.Content) > maxContainerTextFileBytes {
		response.FailEvent(c, response.Invalid, "api.file_content_exceeding_the_512kb_limit")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if err := m.copyFileToContainer(ctx, id, filePath, []byte(in.Content), 0644); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"path": filePath, "size": len(in.Content)})
}

func (m *Module) mkdirContainerPath(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	if !response.Bind(c, &in) {
		return
	}
	dirPath, err := sanitizeContainerPath(in.Path)
	if err != nil || dirPath == "/" {
		response.FailEvent(c, response.Invalid, "api.please_specify_a_valid_directory_path")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	out, code, err := m.execContainerCmd(ctx, id, []string{"mkdir", "-p", "--", dirPath})
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			response.FailEvent(c, response.Invalid, "docker.file.mkdir")
			return
		}
		response.Fail(c, response.Invalid, response.Summary(msg))
		return
	}
	response.OK(c, gin.H{"path": dirPath})
}

func (m *Module) createContainerFile(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !response.Bind(c, &in) {
		return
	}
	filePath, err := sanitizeContainerPath(in.Path)
	if err != nil || filePath == "/" {
		response.FailEvent(c, response.Invalid, "api.please_specify_a_valid_file_path")
		return
	}
	if len(in.Content) > maxContainerTextFileBytes {
		response.FailEvent(c, response.Invalid, "api.file_content_exceeding_the_512kb_limit")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if err := m.copyFileToContainer(ctx, id, filePath, []byte(in.Content), 0644); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"path": filePath, "size": len(in.Content)})
}

func (m *Module) renameContainerPath(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		OldPath string `json:"oldPath"`
		NewPath string `json:"newPath"`
	}
	if !response.Bind(c, &in) {
		return
	}
	oldPath, err := sanitizeContainerPath(in.OldPath)
	if err != nil || oldPath == "/" {
		response.FailEvent(c, response.Invalid, "api.source_path_invalid")
		return
	}
	newPath, err := sanitizeContainerPath(in.NewPath)
	if err != nil || newPath == "/" {
		response.FailEvent(c, response.Invalid, "api.target_path_invalid")
		return
	}
	if oldPath == newPath {
		response.OK(c, gin.H{"oldPath": oldPath, "newPath": newPath})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	out, code, err := m.execContainerCmd(ctx, id, []string{"mv", "--", oldPath, newPath})
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			response.FailEvent(c, response.Invalid, "docker.file.rename")
			return
		}
		response.Fail(c, response.Invalid, response.Summary(msg))
		return
	}
	response.OK(c, gin.H{"oldPath": oldPath, "newPath": newPath})
}

func (m *Module) deleteContainerPaths(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Paths) == 0 {
		response.FailEvent(c, response.Invalid, "api.please_specify_the_path_to_delete")
		return
	}
	cleaned := make([]string, 0, len(in.Paths))
	for _, raw := range in.Paths {
		p, err := sanitizeContainerPath(raw)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		if p == "/" {
			response.FailEvent(c, response.Invalid, "api.disables_the_deletion_of_root")
			return
		}
		cleaned = append(cleaned, p)
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	cmd := append([]string{"rm", "-rf", "--"}, cleaned...)
	out, code, err := m.execContainerCmd(ctx, id, cmd)
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			response.FailEvent(c, response.Invalid, "docker.file.delete")
			return
		}
		response.Fail(c, response.Invalid, response.Summary(msg))
		return
	}
	response.OK(c, gin.H{"deleted": cleaned})
}

func (m *Module) chmodContainerPath(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if !response.Bind(c, &in) {
		return
	}
	targetPath, err := sanitizeContainerPath(in.Path)
	if err != nil || targetPath == "/" {
		response.FailEvent(c, response.Invalid, "api.please_specify_a_valid_file_or_directory")
		return
	}
	mode := strings.TrimSpace(in.Mode)
	if !containerChmodRe.MatchString(mode) {
		response.FailEvent(c, response.Invalid, "api.permission_mode_must_be_3_4_bit")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	out, code, err := m.execContainerCmd(ctx, id, []string{"chmod", mode, "--", targetPath})
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			response.FailEvent(c, response.Invalid, "docker.file.chmod")
			return
		}
		response.Fail(c, response.Invalid, response.Summary(msg))
		return
	}
	response.OK(c, gin.H{"path": targetPath, "mode": mode})
}

func (m *Module) uploadContainerFile(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<30)
	form, err := c.MultipartForm()
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.parameter_error")
		return
	}
	defer form.RemoveAll()
	dirPath, err := sanitizeContainerPath(c.PostForm("dir"))
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.please_select_the_file_to_upload")
		return
	}
	filename := path.Base(strings.ReplaceAll(strings.TrimSpace(fileHeader.Filename), "\\", "/"))
	if filename == "" || filename == "." || filename == ".." || filename == "/" || strings.ContainsAny(filename, "\x00\r\n") {
		response.FailEvent(c, response.Invalid, "api.invalid_upload_file_name")
		return
	}
	src, err := fileHeader.Open()
	if err != nil {
		fail(c, localize.Wrap("error.failed_to_read_the_uploaded_file", 0, err))
		return
	}

	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer src.Close()
		tw := tar.NewWriter(pw)
		hdr := &tar.Header{
			Name:     filename,
			Mode:     0644,
			Size:     fileHeader.Size,
			ModTime:  time.Now(),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if _, err := io.Copy(tw, src); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if err := tw.Close(); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_ = pw.Close()
	}()
	defer func() {
		_ = pr.Close()
		<-done
	}()

	if err := m.copyTarToContainer(c.Request.Context(), id, dirPath, pr); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{
		"path": path.Join(dirPath, filename),
		"name": filename,
		"size": fileHeader.Size,
	})
}
