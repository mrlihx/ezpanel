package docker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func (m *Module) loadImage(c *gin.Context) {
	var in struct {
		Path string `json:"path"`
	}
	if !response.Bind(c, &in) {
		return
	}
	policy, err := pathsafe.New(m.cfg.InstallDir)
	if err != nil {
		fail(c, err)
		return
	}
	path, err := policy.Check(in.Path, false)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.please_enter_an_absolute_path_to_the")
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		response.FailEvent(c, response.Invalid, "api.image_archive_does_not_exist_or_is")
		return
	}
	binary, err := executor.LookPath("docker")
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.the_docker_command_line_is_missing_please")
		return
	}
	id, err := m.tasks.Submit(task.Meta{Module: "docker", Action: "load", Target: filepath.Base(path), ResourceID: path, LockKey: "docker:image-load", Username: auth.Current(c).User.Username, IP: m.auth.ClientIP(c)}, func(ctx context.Context, log *task.Log) (any, error) {
		log.Event(localize.New("task.start_importing_images_from_server_archive_and"))
		result, err := executor.Stream(ctx, 2*time.Hour, append(executor.DefaultEnv(), "DOCKER_HOST=unix:///var/run/docker.sock"), log.Line, binary, "load", "--input", path)
		log.ExitCode(result.ExitCode)
		return nil, err
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
func (m *Module) buildImage(c *gin.Context) {
	var in struct {
		Tag         string `json:"tag"`
		Dockerfile  string `json:"dockerfile"`
		FilePath    string `json:"filePath"`
		ContextPath string `json:"contextPath"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !validImage(in.Tag) || strings.HasPrefix(in.Tag, "-") || strings.Contains(in.Tag, "@") || (in.Dockerfile == "") == (in.FilePath == "") {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_valid_image_name_and")
		return
	}
	policy, err := pathsafe.New(m.cfg.InstallDir)
	if err != nil {
		fail(c, err)
		return
	}
	if in.FilePath != "" {
		path, err := policy.Check(in.FilePath, false)
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.dockerfile_path_not_readable")
			return
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			response.FailEvent(c, response.Invalid, "api.dockerfile_must_be_a_normal_file_in")
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			fail(c, err)
			return
		}
		in.Dockerfile = string(data)
		if in.ContextPath == "" {
			in.ContextPath = filepath.Dir(path)
		}
	}
	if len(in.Dockerfile) > 1<<20 || !utf8.ValidString(in.Dockerfile) || strings.ContainsRune(in.Dockerfile, 0) {
		response.FailEvent(c, response.Invalid, "api.dockerfile_shall_be_utf_8_text_in")
		return
	}
	if in.ContextPath != "" {
		path, err := policy.Check(in.ContextPath, false)
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.build_directory_not_readable")
			return
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			response.FailEvent(c, response.Invalid, "api.build_directory_does_not_exist")
			return
		}
		if err = policy.CheckTree(path); err != nil {
			response.FailEvent(c, response.Invalid, "api.build_directory_contains_a_system_or_panel")
			return
		}
		in.ContextPath = path
	}
	binary, err := executor.LookPath("docker")
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.the_docker_command_line_is_missing_please")
		return
	}
	id, err := m.tasks.Submit(task.Meta{Module: "docker", Action: "build", Target: in.Tag, ResourceID: in.Tag, LockKey: "docker:image:" + in.Tag, Username: auth.Current(c).User.Username, IP: m.auth.ClientIP(c)}, func(ctx context.Context, log *task.Log) (any, error) {
		root := filepath.Join(m.cfg.Layout().TempDir(), "docker-build")
		if err := os.MkdirAll(root, 0700); err != nil {
			return nil, err
		}
		work, err := os.MkdirTemp(root, "image-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(work)
		file := filepath.Join(work, "Dockerfile")
		if err = os.WriteFile(file, []byte(in.Dockerfile), 0600); err != nil {
			return nil, err
		}
		contextPath := in.ContextPath
		if contextPath == "" {
			contextPath = work
		}
		// 交由Docker处理构建上下文及.dockerignore，不自行打包或执行Dockerfile指令。
		log.Event(localize.New("task.building_the_task_continues_if_this_window", in.Tag))
		result, err := executor.Stream(ctx, 2*time.Hour, append(executor.DefaultEnv(), "DOCKER_HOST=unix:///var/run/docker.sock"), log.Line, binary, "build", "--tag", in.Tag, "--file", file, contextPath)
		log.ExitCode(result.ExitCode)
		if err != nil {
			return nil, localize.Error("error.the_image_construction_failed_see_the_task")
		}
		return gin.H{"image": in.Tag}, nil
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
