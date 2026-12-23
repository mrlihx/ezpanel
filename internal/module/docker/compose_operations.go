package docker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type composeCreateInput struct {
	Name                   string  `json:"name"`
	Source                 string  `json:"source"`
	WorkDir                string  `json:"workDir"`
	ComposeFile            string  `json:"composeFile"`
	YAML                   *string `json:"yaml"`
	Env                    *string `json:"env"`
	Remark                 string  `json:"remark"`
	TemplateID             string  `json:"templateId"`
	Deploy                 bool    `json:"deploy"`
	Pull                   bool    `json:"pull"`
	RemoveOrphans          bool    `json:"removeOrphans"`
	ForceRecreate          bool    `json:"forceRecreate"`
	legacyTemplate         bool
	appStoreID             string
	appStoreRevision       uint64
	appStoreStartupTimeout int
	storeBuild             bool
	prepare                func(context.Context, *task.Log) error
}

func (m *Module) submitComposeTask(c *gin.Context, name, action string, fn func(context.Context, *task.Log) error) {
	m.submitComposeTaskWithResult(c, name, action, func(ctx context.Context, log *task.Log) (any, error) {
		if err := fn(ctx, log); err != nil {
			return nil, err
		}
		return gin.H{"project": name}, nil
	})
}

func (m *Module) submitComposeTaskWithResult(c *gin.Context, name, action string, fn func(context.Context, *task.Log) (any, error)) {
	id, err := m.tasks.Submit(task.Meta{Module: "docker", Action: "compose-" + action, ResourceID: name, Target: name, LockKey: "docker:compose:" + name, Username: auth.Current(c).User.Username, IP: m.auth.ClientIP(c)}, func(ctx context.Context, log *task.Log) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, composeActionTimeout)
		defer cancel()
		result, err := fn(ctx, log)
		if err != nil {
			log.Error(err)
		}
		return result, err
	})
	if errors.Is(err, task.ErrBusy) {
		response.FailEvent(c, response.Conflict, "api.other_tasks_of_the_project_are_ongoing")
	} else if err != nil {
		fail(c, err)
	} else {
		c.Set("panel.taskSubmitted", true)
		response.OK(c, gin.H{"taskId": id})
	}
}

func (m *Module) createComposeProject(c *gin.Context) {
	var in composeCreateInput
	if response.Bind(c, &in) {
		m.submitComposeCreate(c, in)
	}
}

func (m *Module) submitComposeCreate(c *gin.Context, in composeCreateInput) {
	if !composeProjectName.MatchString(in.Name) && !(in.legacyTemplate && validExistingComposeName(in.Name)) {
		response.FailEvent(c, response.Invalid, "api.item_names_shall_start_with_lowercase_letters")
		return
	}
	if in.Source == "" {
		in.Source = composeManaged
	}
	if in.Source != composeManaged && in.Source != composeExternal {
		response.FailEvent(c, response.Invalid, "api.project_source_invalid")
		return
	}
	in.Remark = strings.TrimSpace(in.Remark)
	if utf8.RuneCountInString(in.Remark) > 256 || strings.IndexFunc(in.Remark, unicode.IsControl) >= 0 {
		response.FailEvent(c, response.Invalid, "api.remarks_of_up_to_256_characters_and")
		return
	}
	if in.TemplateID != "" {
		item, err := m.loadComposeTemplate(in.TemplateID)
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.could_not_read_selected_compose_template")
			return
		}
		if in.YAML == nil {
			in.YAML = &item.YAML
		}
	}
	if err := validateComposeText(in.YAML, in.Env); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if (in.Source == composeManaged && in.YAML == nil) || (in.Source == composeExternal && (in.YAML != nil || in.Env != nil)) {
		response.FailEvent(c, response.Invalid, "api.online_creation_requires_filling_in_yaml_and")
		return
	}
	username := auth.Current(c).User.Username
	m.submitComposeTask(c, in.Name, "create", func(ctx context.Context, log *task.Log) error {
		var existing composeProjectView
		if err := m.db.WithContext(ctx).First(&existing.DockerComposeProject, "name = ?", in.Name).Error; err == nil {
			existing = composeView(existing.DockerComposeProject)
			if !in.legacyTemplate || existing.Source != composeManaged || existing.WorkDir != filepath.Join(m.composeProjectRoot(), in.Name) {
				return localize.Error("error.the_project_has_been_registered_on_the")
			}
			existing.TemplateID = in.TemplateID
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if !existing.Registered {
			discovered, err := m.discoverComposeProjects(ctx)
			if err != nil && in.Deploy {
				return err
			}
			existing = discovered[in.Name]
			if existing.Name != "" && in.Source != composeExternal {
				return localize.Error("error.host_already_exists_with_the_same_name")
			}
		}
		project, err := m.composeInputProject(in, existing)
		if err != nil {
			return err
		}
		cli, err := detectComposeCLI(ctx)
		if err != nil {
			return err
		}
		if in.Source == composeExternal {
			project, err = m.checkComposeFiles(project, true)
			if err != nil {
				return err
			}
			log.Event(localize.New("task.verifying_the_configuration_of_import_items"))
			if err := cli.check(ctx, project, project.WorkDir, ""); err != nil {
				return err
			}
			project.ID = store.ID()
			if err := m.db.WithContext(ctx).Create(&project.DockerComposeProject).Error; err != nil {
				return err
			}
		} else {
			release, err := m.tasks.Acquire("docker:compose-dir:" + project.WorkDir)
			if err != nil {
				return err
			}
			defer release()
			if !in.legacyTemplate {
				if _, err := os.Lstat(project.ComposeFile); !errors.Is(err, os.ErrNotExist) {
					return localize.Error("error.target_compose_file_already_exists_please_import")
				}
				if in.Env != nil && *in.Env == "" {
					in.Env = nil
				} else if in.Env != nil {
					if _, err := os.Lstat(project.EnvFile); !errors.Is(err, os.ErrNotExist) {
						return localize.Error("error.target_env_already_exists_please_select_an")
					}
				}
			}
			_, statErr := os.Stat(project.WorkDir)
			project.OwnedDir = project.OwnedDir || errors.Is(statErr, os.ErrNotExist)
			if err := os.MkdirAll(project.WorkDir, 0700); err != nil {
				return err
			}
			log.Event(localize.New("task.verifying_and_saving_the_layout_file"))
			change := composeFileChange{YAML: in.YAML, Env: in.Env}
			if in.appStoreID != "" {
				change.prepare = func(staged composeProjectView) error {
					args := []string{"pull"}
					if in.storeBuild {
						args = append(args, "--ignore-buildable")
					}
					if err := cli.run(ctx, staged, log, args...); err != nil {
						return err
					}
					if in.storeBuild {
						if err := cli.run(ctx, staged, log, "build", "--pull"); err != nil {
							return err
						}
					}
					return in.prepare(ctx, log)
				}
			}
			if err := m.persistComposeFiles(ctx, cli, project, change, username); err != nil {
				if errors.Is(statErr, os.ErrNotExist) {
					_ = os.Remove(project.WorkDir)
				}
				return err
			}
		}
		if in.Deploy {
			if in.appStoreID != "" {
				return m.startStoreProject(ctx, cli, project, log)
			}
			return m.deployCompose(ctx, cli, project, log, in.Pull, in.RemoveOrphans, in.ForceRecreate)
		}
		return nil
	})
}

func (m *Module) composeInputProject(in composeCreateInput, existing composeProjectView) (composeProjectView, error) {
	if existing.Name != "" {
		if in.WorkDir != "" {
			dir, err := m.composePath(in.WorkDir, true)
			actual, actualErr := m.composePath(existing.WorkDir, true)
			if err != nil || actualErr != nil || dir != actual {
				return existing, localize.Error("error.the_selected_work_catalogue_is_not_consistent")
			}
		}
		if in.ComposeFile != "" && existing.ComposeFile != "" {
			file, err := m.composePath(composeAbsolute(existing.WorkDir, in.ComposeFile), true)
			actual, actualErr := m.composePath(existing.ComposeFile, true)
			if err != nil || actualErr != nil || file != actual {
				return existing, localize.Error("error.the_selected_compose_file_is_not_consistent")
			}
		}
		if len(existing.ComposeFiles) != 0 || in.ComposeFile == "" {
			if !existing.Registered {
				existing.Remark = in.Remark
			}
			return existing, nil
		}
		if in.WorkDir == "" {
			in.WorkDir = existing.WorkDir
		}
	}
	if in.WorkDir == "" {
		if in.Source == composeExternal {
			if !filepath.IsAbs(in.ComposeFile) {
				return existing, localize.Error("error.please_select_a_task_directory_of_existing")
			}
			in.WorkDir = filepath.Dir(in.ComposeFile)
		} else {
			in.WorkDir = filepath.Join(m.composeProjectRoot(), in.Name)
		}
	}
	workDir, err := m.composePath(in.WorkDir, true)
	if err != nil {
		return existing, err
	}
	var files []string
	switch {
	case in.Source == composeExternal && in.ComposeFile == "":
		files = defaultComposeFiles(workDir)
	case in.ComposeFile != "":
		files = []string{composeAbsolute(workDir, in.ComposeFile)}
		if in.Source == composeExternal {
			defaults := defaultComposeFiles(workDir)
			if len(defaults) > 0 && defaults[0] == files[0] {
				files = defaults
			}
		}
	default:
		files = []string{filepath.Join(workDir, "compose.yaml")}
	}
	if len(files) == 0 {
		return existing, localize.Error("error.no_compose_files_found_in_selected_directory")
	}
	existing.Name, existing.Source, existing.WorkDir = in.Name, in.Source, workDir
	existing.ComposeFiles, existing.ComposeFile, existing.EnvFile = files, files[0], filepath.Join(workDir, ".env")
	existing.Remark, existing.TemplateID = in.Remark, in.TemplateID
	existing.AppStoreID = in.appStoreID
	existing.AppStoreRevision = in.appStoreRevision
	existing.AppStoreStartupTimeout = in.appStoreStartupTimeout
	return existing, nil
}

func (m *Module) validateComposeProject(c *gin.Context) {
	var in composeCreateInput
	if !response.Bind(c, &in) {
		return
	}
	if !validExistingComposeName(in.Name) {
		response.FailEvent(c, response.Invalid, "api.invalid_compose_project_name")
		return
	}
	if err := validateComposeText(in.YAML, in.Env); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	ctx := c.Request.Context()
	existing, lookupErr := m.getComposeProject(ctx, in.Name)
	// Docker daemon 停止时，Compose 仍可校验新的离线配置。
	if lookupErr != nil && in.YAML == nil && in.WorkDir == "" && in.ComposeFile == "" {
		response.FailEvent(c, response.Invalid, "api.please_select_compose_file_or_fill_in")
		return
	}
	project, err := m.composeInputProject(in, existing)
	if err == nil {
		project, err = m.checkComposeFiles(project, in.YAML == nil)
	}
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	dir, err := os.MkdirTemp("", "ezpanel-compose-*")
	if err != nil {
		fail(c, err)
		return
	}
	defer os.RemoveAll(dir)
	staged, previewOnly, err := prepareComposePreview(project, composeFileChange{YAML: in.YAML, Env: in.Env}, dir)
	if err != nil {
		fail(c, err)
		return
	}
	cli, err := detectComposeCLI(ctx)
	if err == nil {
		newEnv := ""
		if in.Env != nil && !previewOnly {
			if _, statErr := os.Stat(project.EnvFile); errors.Is(statErr, os.ErrNotExist) {
				newEnv = project.EnvFile
			}
		}
		err = cli.check(ctx, staged, staged.WorkDir, newEnv)
	}
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{"valid": true, "previewOnly": previewOnly})
}

func (m *Module) updateComposeFiles(c *gin.Context) {
	name, ok := composeNameParam(c)
	if !ok {
		return
	}
	var change composeFileChange
	if !response.Bind(c, &change) {
		return
	}
	if change.YAML == nil && change.Env == nil {
		response.FailEvent(c, response.Invalid, "api.please_fill_in_compose_yaml_or_env")
		return
	}
	if err := validateComposeText(change.YAML, change.Env); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	username := auth.Current(c).User.Username
	action := "files"
	if change.Env != nil && change.YAML == nil {
		action = "env"
	}
	m.submitComposeTaskWithResult(c, name, action, func(ctx context.Context, log *task.Log) (any, error) {
		project, err := m.getComposeProject(ctx, name)
		if err != nil {
			return nil, err
		}
		saved, err := m.applyComposeChange(ctx, log, project, change, username)
		return gin.H{"project": name, "saved": saved, "applied": change.Apply && err == nil}, err
	})
}

func (m *Module) applyComposeChange(ctx context.Context, log *task.Log, project composeProjectView, change composeFileChange, username string) (bool, error) {
	if change.Apply {
		if err := m.json(ctx, http.MethodGet, "/_ping", nil, nil); err != nil {
			return false, err
		}
	}
	cli, err := detectComposeCLI(ctx)
	if err != nil {
		return false, err
	}
	log.Event(localize.New("task.verifying_and_saving_the_layout_file"))
	if err := m.persistComposeFiles(ctx, cli, project, change, username); err != nil {
		return false, err
	}
	if change.Apply {
		return true, m.deployCompose(ctx, cli, project, log, false, true, false)
	}
	return true, nil
}

func (m *Module) composeProjectAction(c *gin.Context) {
	name, ok := composeNameParam(c)
	if !ok {
		return
	}
	var in struct {
		Action        string `json:"action"`
		RemoveVolumes bool   `json:"removeVolumes"`
		RemoveImages  bool   `json:"removeImages"`
	}
	if !response.Bind(c, &in) {
		return
	}
	switch in.Action {
	case "up", "start", "stop", "restart", "down", "pull", "rebuild", "pull-up":
	default:
		response.FailEvent(c, response.Invalid, "api.unsupported_compose_operation")
		return
	}
	m.submitComposeTask(c, name, in.Action, func(ctx context.Context, log *task.Log) error {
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
		switch in.Action {
		case "up":
			return m.deployCompose(ctx, cli, project, log, false, false, false)
		case "pull-up":
			migration, err := m.adminComposeMigration(ctx, cli, project, "")
			if err != nil {
				return err
			}
			if migration.app != "" {
				return fmt.Errorf("请从升级预览迁移 %s 管理入口后再更新容器", migration.app)
			}
			if err := cli.run(ctx, project, log, "pull"); err != nil {
				return err
			}
			return m.deployCompose(ctx, cli, project, log, false, true, false)
		case "rebuild":
			return m.runDeployment(ctx, project.Name, log, func() error {
				return cli.run(ctx, project, log, "up", "--detach", "--build", "--force-recreate", "--remove-orphans")
			})
		case "down":
			return cli.run(ctx, project, log, composeDownArgs(in.RemoveVolumes, in.RemoveImages)...)
		default:
			return cli.run(ctx, project, log, in.Action)
		}
	})
}

func (m *Module) PluginDeployCompose(ctx context.Context, name string, log *task.Log) error {
	ctx, cancel := context.WithTimeout(ctx, composeActionTimeout)
	defer cancel()
	var row store.DockerComposeProject
	if err := m.db.WithContext(ctx).First(&row, "name = ?", name).Error; err != nil {
		return localize.Error("error.compose_item_removed")
	}
	project, err := m.checkComposeFiles(composeView(row), true)
	if err != nil {
		return err
	}
	cli, err := detectComposeCLI(ctx)
	if err != nil {
		return err
	}
	return m.deployCompose(ctx, cli, project, log, false, false, false)
}

func (m *Module) SetDeploymentHooks(hook func(context.Context, string, string, string, *task.Log) error) {
	m.deploymentHooks = hook
}

func (m *Module) deployCompose(ctx context.Context, cli composeCLI, project composeProjectView, log *task.Log, pull, removeOrphans, recreate bool) error {
	return m.runDeployment(ctx, project.Name, log, func() error {
		return cli.up(ctx, project, log, pull, removeOrphans, recreate)
	})
}

func (m *Module) runDeployment(ctx context.Context, project string, log *task.Log, deploy func() error) error {
	if m.deploymentHooks == nil {
		return deploy()
	}
	if err := m.deploymentHooks(ctx, project, "before", "", log); err != nil {
		log.Error(err)
		return err
	}
	err := deploy()
	status := "success"
	if err != nil {
		status = "failed"
	}
	if hookErr := m.deploymentHooks(ctx, project, "after", status, log); hookErr != nil {
		log.Error(hookErr)
	}
	return err
}

func composeDownArgs(removeVolumes, removeImages bool) []string {
	args := []string{"down", "--remove-orphans"}
	if removeVolumes {
		args = append(args, "--volumes")
	}
	if removeImages {
		args = append(args, "--rmi", "local")
	}
	return args
}

func (m *Module) deleteComposeProject(c *gin.Context) {
	name, ok := composeNameParam(c)
	if !ok {
		return
	}
	removeContainers := c.DefaultQuery("removeContainers", "true") == "true"
	removeVolumes := c.Query("removeVolumes") == "true"
	removeFiles := c.Query("removeFiles") == "true"
	allowMissingConfig := c.Query("allowMissingConfig") == "true"
	confirmName := c.Query("confirmName")
	if removeVolumes && !removeContainers {
		response.FailEvent(c, response.Invalid, "api.removing_data_sheets_requires_removing_both_containers")
		return
	}
	if removeFiles && !removeContainers {
		response.FailEvent(c, response.Invalid, "api.remove_the_work_directory_needs_to_remove")
		return
	}
	if allowMissingConfig && (!removeContainers || removeVolumes || removeFiles || confirmName != name) {
		response.FailEvent(c, response.Invalid, "api.if_the_configuration_is_missing_only_the")
		return
	}
	m.submitComposeTask(c, name, "delete", func(ctx context.Context, log *task.Log) error {
		project, err := m.getComposeProject(ctx, name)
		if err != nil {
			return err
		}
		if !removeContainers && !project.Registered {
			return localize.Error("error.the_project_has_not_yet_contained_the")
		}
		if removeFiles {
			release, err := m.tasks.Acquire("docker:compose-dir:" + project.WorkDir)
			if err != nil {
				return err
			}
			defer release()
			if err := m.checkComposeDeleteDir(ctx, project, confirmName); err != nil {
				return err
			}
		}
		if removeContainers {
			if err := m.removeComposeProjectContainers(ctx, log, project, removeVolumes, allowMissingConfig); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if removeFiles {
			if err := os.RemoveAll(project.WorkDir); err != nil {
				return err
			}
		}
		if project.Registered {
			return m.db.WithContext(ctx).Delete(&project.DockerComposeProject).Error
		}
		return nil
	})
}

func (m *Module) removeComposeProjectContainers(ctx context.Context, log *task.Log, project composeProjectView, removeVolumes, allowMissingConfig bool) error {
	checked, err := m.checkComposeFiles(project, true)
	switch {
	case err == nil && !allowMissingConfig:
		cli, err := detectComposeCLI(ctx)
		if err != nil {
			return err
		}
		if err := cli.run(ctx, checked, log, composeDownArgs(removeVolumes, false)...); err != nil {
			return err
		}
	case errors.Is(err, errComposeConfigMissing) && allowMissingConfig:
		// 配置已丢失时仅移除已核对归属的容器，不触碰卷与网络。
		projects, err := m.discoverComposeProjects(ctx)
		if err != nil {
			return err
		}
		containers := projects[project.Name].Containers
		for _, item := range containers {
			workDir := item.Labels[composeWorkDirLabel]
			if item.Labels[composeProjectLabel] != project.Name || !resourceName.MatchString(item.ID) ||
				(project.WorkDir != "" && filepath.Clean(workDir) != filepath.Clean(project.WorkDir)) {
				return localize.Error("error.packaging_found_with_the_same_name_or")
			}
		}
		for _, item := range containers {
			log.Event(localize.New("task.removing_container", item.ID))
			path := "/containers/" + item.ID
			switch item.State {
			case "running", "paused", "restarting":
				if err := m.json(ctx, http.MethodPost, path+"/stop", nil, nil); err != nil {
					return localize.Wrap("error.stop_the_container_failed", 1, fmt.Sprintf("%s", item.ID), err)
				}
			}
			if err := m.json(ctx, http.MethodDelete, path+"?v=false", nil, nil); err != nil {
				return localize.Wrap("error.remove_container_failed", 1, fmt.Sprintf("%s", item.ID), err)
			}
		}
	case errors.Is(err, errComposeConfigMissing):
		return localize.Error("error.compose_profile_does_not_exist_please_confirm")
	case err != nil:
		return err
	default:
		return localize.Error("error.compose_profile_has_been_restored_please_reconfirm")
	}
	projects, err := m.discoverComposeProjects(ctx)
	if err != nil {
		return err
	}
	if len(projects[project.Name].Containers) != 0 {
		return localize.Error("error.there_are_still_containers_on_the_project")
	}
	return nil
}

func (m *Module) checkComposeDeleteDir(ctx context.Context, project composeProjectView, confirmName string) error {
	if project.Source != composeManaged || !project.OwnedDir {
		return localize.Error("error.allow_only_the_deletion_of_the_project")
	}
	dir, err := m.composePath(project.WorkDir, true)
	if err != nil || dir != project.WorkDir {
		return localize.Error("error.the_work_directory_has_been_changed_or")
	}
	if dir != filepath.Join(m.composeProjectRoot(), project.Name) && confirmName != project.Name {
		return localize.Error("error.the_item_name_must_be_confirmed_before")
	}
	var otherDirs []string
	if err := m.db.WithContext(ctx).Model(&project.DockerComposeProject).Where("name <> ?", project.Name).Pluck("work_dir", &otherDirs).Error; err != nil {
		return err
	}
	discovered, err := m.discoverComposeProjects(ctx)
	if err != nil {
		return err
	}
	for _, other := range discovered {
		if other.Name != project.Name && other.WorkDir != "" {
			otherDirs = append(otherDirs, other.WorkDir)
		}
	}
	for _, other := range otherDirs {
		if real, err := m.composePath(other, true); err == nil {
			other = real
		}
		if pathsafe.Contains(dir, other) || pathsafe.Contains(other, dir) {
			return localize.Error("error.this_working_directory_overlaps_with_other_compoce")
		}
	}
	return nil
}
