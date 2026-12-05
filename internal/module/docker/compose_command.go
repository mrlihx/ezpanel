package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/task"
)

const composeConfigTimeout = 15 * time.Second
const composeActionTimeout = 30 * time.Minute

type composeCLI struct {
	binary string
	env    []string
	v2     bool
}

func detectComposeCLI(ctx context.Context) (composeCLI, error) {
	env := append(executor.DefaultEnv(), "DOCKER_HOST=unix:///var/run/docker.sock", "HOME=/root")
	// 镜像加速由本机 Docker daemon 处理，命令继承其代理配置。
	var daemon struct {
		Proxies struct {
			HTTP  string `json:"http-proxy"`
			HTTPS string `json:"https-proxy"`
			No    string `json:"no-proxy"`
		} `json:"proxies"`
	}
	if data, err := os.ReadFile("/etc/docker/daemon.json"); err == nil {
		_ = json.Unmarshal(data, &daemon)
	}
	for _, proxy := range []struct{ name, value string }{{"HTTP_PROXY", daemon.Proxies.HTTP}, {"HTTPS_PROXY", daemon.Proxies.HTTPS}, {"NO_PROXY", daemon.Proxies.No}} {
		value := proxy.value
		if value == "" {
			value = os.Getenv(proxy.name)
		}
		if value == "" {
			value = os.Getenv(strings.ToLower(proxy.name))
		}
		if value != "" {
			env = append(env, proxy.name+"="+value, strings.ToLower(proxy.name)+"="+value)
		}
	}
	if binary, err := executor.LookPath("docker"); err == nil {
		if _, err := executor.RunEnv(ctx, 5*time.Second, env, binary, "compose", "version"); err == nil {
			return composeCLI{binary: binary, env: env, v2: true}, nil
		}
	}
	if binary, err := executor.LookPath("docker-compose"); err == nil {
		if _, err := executor.RunEnv(ctx, 5*time.Second, env, binary, "version"); err == nil {
			return composeCLI{binary: binary, env: env}, nil
		}
	}
	return composeCLI{}, localize.Error("error.docker_compose_not_available_please_install_docker")
}

func (cli composeCLI) args(project composeProjectView, command ...string) []string {
	var args []string
	if cli.v2 {
		args = []string{"compose", "--ansi", "never"}
	} else {
		args = []string{"--no-ansi"}
	}
	args = append(args, "--project-name", project.Name, "--project-directory", project.WorkDir)
	for _, file := range project.ComposeFiles {
		args = append(args, "--file", file)
	}
	if _, err := os.Stat(project.EnvFile); !errors.Is(err, os.ErrNotExist) {
		args = append(args, "--env-file", project.EnvFile)
	}
	return append(args, command...)
}

var composeYAMLLine = regexp.MustCompile(`(?i)\bline\s+(\d+)\b`)

func (cli composeCLI) check(ctx context.Context, project composeProjectView, cwd, newEnvFile string) error {
	ctx, cancel := context.WithTimeout(ctx, composeConfigTimeout)
	defer cancel()
	args := []string{"config", "--quiet"}
	out, err := executor.RunFixed(ctx, composeConfigTimeout, cwd, cli.env, cli.binary, cli.args(project, args...)...)
	if cli.v2 && err != nil && newEnvFile != "" && strings.Contains(out.Stderr, "env file "+newEnvFile+" not found") {
		// 服务引用的新 .env 尚未替换到目标位置，Compose 已用暂存文件完成全局插值。
		args = append(args, "--no-env-resolution")
		out, err = executor.RunFixed(ctx, composeConfigTimeout, cwd, cli.env, cli.binary, cli.args(project, args...)...)
	}
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	// Compose 的原始诊断可能带入插值后的配置值。
	message := strings.ToLower(out.Stderr)
	switch {
	case strings.Contains(message, "yaml:") || strings.Contains(message, "while parsing"):
		if line := composeYAMLLine.FindStringSubmatch(message); len(line) > 0 {
			return localize.Error("error.compose_yaml_the_syntax_is_invalid", fmt.Sprintf("%s", line[1]))
		}
		return localize.Error("error.common_yaml_is_invalid")
	case strings.Contains(message, "dotenv") || strings.Contains(message, "env file") || strings.Contains(message, "env_file"):
		return localize.Error("error.environment_variable_file_is_invalid_or_non")
	case strings.Contains(message, "required variable") || strings.Contains(message, "missing mandatory value"):
		return localize.Error("error.compose_configuration_missing_required_environmental_variables")
	case strings.Contains(message, "undefined"):
		return localize.Error("error.compose_configuration_refers_to_undefined_services_networks")
	case strings.Contains(message, "additional property") || strings.Contains(message, "extra fields"):
		return localize.Error("error.compose_configuration_contains_fields_that_are_not")
	default:
		return localize.Error("error.compose_configuration_failed_check_service_file_path")
	}
}

func (cli composeCLI) run(ctx context.Context, project composeProjectView, log *task.Log, command ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if file, err := os.Open(project.EnvFile); err == nil {
		env, err := io.ReadAll(io.LimitReader(file, composeTextMax+1))
		file.Close()
		if err == nil && len(env) <= composeTextMax {
			log.Secrets(composeEnvValues(string(env))...)
		}
	}
	for _, entry := range cli.env {
		key, value, _ := strings.Cut(entry, "=")
		if key == "HTTP_PROXY" || key == "HTTPS_PROXY" {
			log.Secrets(value)
		}
	}
	log.Event(localize.New("task.execute_compose", strings.Join(command, " ")))
	result, err := executor.StreamFixed(ctx, composeActionTimeout, project.WorkDir, cli.env, log.Line, cli.binary, cli.args(project, command...)...)
	log.ExitCode(result.ExitCode)
	if err != nil {
		return localize.Wrap("error.compose_implementation_failed", 1, fmt.Sprintf("%s", command[0]), err)
	}
	return nil
}

func (cli composeCLI) up(ctx context.Context, project composeProjectView, log *task.Log, pull, removeOrphans, forceRecreate bool) error {
	args := []string{"up", "--detach"}
	if pull {
		if cli.v2 {
			args = append(args, "--pull", "always")
		} else if err := cli.run(ctx, project, log, "pull"); err != nil {
			return err
		}
	}
	if removeOrphans {
		args = append(args, "--remove-orphans")
	}
	if forceRecreate {
		args = append(args, "--force-recreate")
	}
	return cli.run(ctx, project, log, args...)
}
