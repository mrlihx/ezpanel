package main

import "ezpanel/internal/localize"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/pathsafe"
)

type purgeDocker struct {
	binary                      string
	containers, volumes, images []string
	networks, foreign, mounts   []string
	dataRoot                    string
}

func (d *purgeDocker) run(ctx context.Context, args ...string) (string, error) {
	result, err := executor.Run(ctx, time.Minute, d.binary, append([]string{"--host", "unix:///var/run/docker.sock"}, args...)...)
	if err != nil {
		return "", fmt.Errorf("Docker %s: %w %s", args[0], err, strings.TrimSpace(result.Stderr))
	}
	if result.Truncated {
		return "", localize.Error("error.docker_s_list_of_resources_is_incomplete")
	}
	return strings.TrimSpace(result.Stdout), nil
}

func readPurgeDocker(ctx context.Context, cfg config.Config, projects map[string]string, dryRun bool) (purgeDocker, error) {
	var d purgeDocker
	var err error
	d.binary, err = executor.LookPath("docker")
	if errors.Is(err, exec.ErrNotFound) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	d.dataRoot, err = d.run(ctx, "info", "--format", "{{.DockerRootDir}}")
	if err != nil {
		if dryRun {
			d.foreign = append(d.foreign, cliText("cli.purge.retained.docker_not_running"))
			return d, nil
		}
		return d, localize.Wrap("error.unable_to_read_docker_resource_please_start", 0, err)
	}
	if real, err := filepath.EvalSymlinks(d.dataRoot); err == nil {
		d.dataRoot = real
	}
	output, err := d.run(ctx, "container", "ls", "--all", "--quiet", "--no-trunc")
	if err != nil {
		return d, err
	}
	externalVolumes := map[string]bool{}
	externalNetworks := map[string]bool{}
	managedVolumes := map[string]bool{}
	ownedProjects := map[string]bool{}
	ownedImages := map[string]bool{}
	sharedImages := map[string]bool{}
	ids := strings.Fields(output)
	for start := 0; start < len(ids); start += 64 {
		chunk := ids[start:min(len(ids), start+64)]
		raw, err := d.run(ctx, append([]string{"container", "inspect", "--format", "{{json .}}", "--"}, chunk...)...)
		if err != nil {
			return d, err
		}
		for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var row struct {
				ID, Name, Image string
				Config          struct{ Labels map[string]string }
				Mounts          []struct{ Type, Name, Source string }
				NetworkSettings struct{ Networks map[string]json.RawMessage }
			}
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				return d, err
			}
			id := row.ID
			name, workDir := row.Config.Labels["com.docker.compose.project"], row.Config.Labels["com.docker.compose.project.working_dir"]
			managed := row.Config.Labels["ezpanel.managed"] == "true" || row.Config.Labels["ezpanel.created"] == "true"
			if name != "" && workDir != "" {
				root := filepath.Join(cfg.DataDir(), "docker-compose")
				if projects[name] == workDir || pathsafe.Contains(root, workDir) && workDir != root {
					managed = true
					ownedProjects[name] = true
				}
			}
			if managed {
				d.containers = append(d.containers, id)
				ownedImages[row.Image] = true
				for _, mount := range row.Mounts {
					if mount.Type == "volume" && mount.Name != "" {
						managedVolumes[mount.Name] = true
					}
				}
				continue
			}
			d.foreign = append(d.foreign, cliText("cli.purge.retained.foreign_container", strings.TrimPrefix(row.Name, "/")))
			sharedImages[row.Image] = true
			for network := range row.NetworkSettings.Networks {
				externalNetworks[network] = true
			}
			for _, mount := range row.Mounts {
				if mount.Type == "bind" {
					if real, err := filepath.EvalSymlinks(mount.Source); err == nil {
						mount.Source = real
					}
					d.mounts = append(d.mounts, mount.Source)
				}
				if mount.Type == "volume" {
					externalVolumes[mount.Name] = true
				}
			}
		}
	}
	for name := range projects {
		ownedProjects[name] = true
	}
	for _, kind := range []string{"volume", "network"} {
		output, err = d.run(ctx, kind, "ls", "--format", "{{.Name}}")
		if err != nil {
			return d, err
		}
		var names []string
		for _, name := range strings.Fields(output) {
			if kind == "network" && (name == "bridge" || name == "host" || name == "none") {
				continue
			}
			names = append(names, name)
		}
		for start := 0; start < len(names); start += 64 {
			chunk := names[start:min(len(names), start+64)]
			raw, err := d.run(ctx, append([]string{kind, "inspect", "--format", "{{json .Name}}\t{{json .Labels}}", "--"}, chunk...)...)
			if err != nil {
				return d, err
			}
			for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				nameRaw, labelsRaw, ok := strings.Cut(line, "\t")
				if !ok {
					continue
				}
				var name string
				if err := json.Unmarshal([]byte(nameRaw), &name); err != nil {
					return d, err
				}
				var labels map[string]string
				if err := json.Unmarshal([]byte(labelsRaw), &labels); err != nil {
					return d, err
				}
				if kind == "volume" && externalVolumes[name] || kind == "network" && externalNetworks[name] {
					d.foreign = append(d.foreign, cliText("cli.purge.retained.foreign_resource", kind, name))
					continue
				}
				_, anonymous := labels["com.docker.volume.anonymous"]
				owned := ownedProjects[labels["com.docker.compose.project"]] || labels["ezpanel.managed"] == "true" || labels["ezpanel.created"] == "true"
			if owned || kind == "volume" && anonymous && managedVolumes[name] || kind == "network" && name == "ezpanel-network" {
				if kind == "volume" {
					d.volumes = append(d.volumes, name)
				} else {
					d.networks = append(d.networks, name)
				}
			} else {
				d.foreign = append(d.foreign, "Docker "+kind+" "+name)
			}
		}
		}
	}
	output, err = d.run(ctx, "image", "ls", "--all", "--no-trunc", "--format", "{{json .}}")
	if err != nil {
		return d, err
	}
	if output != "" {
		for line := range strings.SplitSeq(output, "\n") {
			var image struct{ ID, Repository, Tag string }
			if err := json.Unmarshal([]byte(line), &image); err != nil {
				return d, err
			}
			ref := image.ID
			if image.Repository != "<none>" && image.Tag != "<none>" {
				ref = image.Repository + ":" + image.Tag
			}
			generated := strings.HasPrefix(image.Repository, "ezpanel/") || strings.HasPrefix(image.Repository, "ezpanel-store/")
			switch {
			case sharedImages[image.ID]:
				d.foreign = append(d.foreign, cliText("cli.purge.retained.foreign_image", ref))
			case ownedImages[image.ID] || generated:
				d.images = append(d.images, ref)
			default:
				d.foreign = append(d.foreign, cliText("cli.purge.retained.unverified_image", ref))
			}
		}
	}
	for _, values := range [][]string{d.containers, d.volumes, d.networks, d.images, d.foreign, d.mounts} {
		slices.Sort(values)
	}
	d.images = slices.Compact(d.images)
	return d, nil
}

func (d purgeDocker) remove(ctx context.Context) error {
	for _, id := range d.containers {
		// 卷只按确认时的清单单独删除，Docker 不再隐式清理匿名卷。
		if _, err := d.run(ctx, "container", "rm", "--force", "--", id); err != nil {
			return err
		}
	}
	for _, volume := range d.volumes {
		if _, err := d.run(ctx, "volume", "rm", "--", volume); err != nil {
			return err
		}
	}
	for _, network := range d.networks {
		if _, err := d.run(ctx, "network", "rm", "--", network); err != nil {
			return err
		}
	}
	for _, image := range d.images {
		if _, err := d.run(ctx, "image", "rm", "--no-prune", "--", image); err != nil {
			return err
		}
	}
	return nil
}
