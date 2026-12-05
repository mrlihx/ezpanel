package pkgmgr

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ezpanel/internal/localize"
)

func dockerPHPExtensionINI(name string) string {
	order := "50"
	if name == "ioncube" {
		order = "00"
	}
	return "/usr/local/etc/php/conf.d/" + order + "-panel-" + name + ".ini"
}

func (m *Manager) changeDockerPHPExtension(ctx context.Context, id, requested, name, source, version, action string, log func(string)) error {
	containerName := "ezpanel-" + id
	info, exists, err := m.inspectContainer(ctx, containerName)
	if err != nil {
		return err
	}
	if !exists {
		return localize.Error("error.current_php_container_is_not_installed")
	}
	if !info.State.Running {
		return localize.Error("error.please_start_the_current_php_container_and")
	}
	rows, err := m.PHPExtensions(ctx, id)
	if err != nil {
		return err
	}
	loaded := false
	for _, r := range rows {
		if PHPExtensionModule(r.Name) == name {
			loaded = true
			if action == "uninstall" && (r.Builtin || !r.Managed) {
				return localize.Error("error.this_extension_is_built_in_or_loaded")
			}
		}
	}
	iniPath := dockerPHPExtensionINI(name)
	hostINI := m.phpExtensionINI(id, name)
	if action == "uninstall" {
		localize.Emit(ctx, log, localize.New("task.removing_extension_configuration_from_container", containerName, name))
		if _, err := m.docker(ctx, 20*time.Second, "exec", containerName, "rm", "-f", iniPath); err != nil {
			return localize.Wrap("error.failed_to_remove_the_extension_configuration_in", 0, err)
		}
		if err := os.Remove(hostINI); err != nil && !errors.Is(err, os.ErrNotExist) {
			return localize.Wrap("error.failed_to_remove_the_host_extension_marker", 0, err)
		}
		if err := m.applyPHPConfig(ctx, id, true); err != nil {
			localize.Emit(ctx, log, localize.New("task.remove_extended_configuration_successfully_reload_php_tips", err.Error()))
		} else {
			localize.Emit(ctx, log, localize.New("task.removed_extended_loading_configuration_and_automatically_reloaded"))
		}
		return nil
	}
	if loaded {
		return localize.Error("error.current_php_has_loaded_this_extension_2")
	}
	if name == "phalcon" {
		psr := false
		for _, row := range rows {
			psr = psr || row.Module == "psr"
		}
		if !psr {
			localize.Emit(ctx, log, localize.New("task.first_install_phalcon_dependent_extension_psr"))
			if err = m.changeDockerPHPExtension(ctx, id, "psr", "psr", "pecl", "", "install", log); err != nil {
				return err
			}
		}
	}
	if source == "loader" {
		return m.installDockerPHPLoader(ctx, id, containerName, name, log)
	}
	phpVer := info.phpVersion()
	dockerPath, err := m.LookPath("docker")
	if err != nil {
		return err
	}
	aptDeps := phpExtensionDependencies(name, true)
	// 部分扩展在 Debian PHP 镜像下需要额外运行/构建依赖
	if name == "gd" {
		aptDeps = append(aptDeps, "libfreetype6-dev", "libjpeg62-turbo-dev", "libpng-dev", "libwebp-dev")
	}
	if len(aptDeps) > 0 {
		localize.Emit(ctx, log, localize.New("task.installation_of_compiler_dependency_in_containers_is", strings.Join(aptDeps, " ")))
		installDepsCmd := "export DEBIAN_FRONTEND=noninteractive && apt-get update && apt-get install -y --no-install-recommends " + strings.Join(aptDeps, " ")
		if _, err = m.Stream(ctx, 20*time.Minute, nil, log, dockerPath, "exec", containerName, "sh", "-c", installDepsCmd); err != nil {
			return localize.Wrap("error.installing_extension_compilation_dependence_failed", 0, err)
		}
	}

	directive := "extension"
	if name == "xdebug" || name == "opcache" {
		directive = "zend_extension"
	}
	if source == "php" {
		localize.Emit(ctx, log, localize.New("task.php_is_being_compiled_and_installed_in", name))
		var cmdParts []string
		if name == "imap" {
			cmdParts = append(cmdParts, "docker-php-ext-configure imap --with-kerberos --with-imap-ssl")
		} else if name == "ldap" {
			cmdParts = append(cmdParts, "docker-php-ext-configure ldap --with-libdir=lib/$(dpkg-architecture -qDEB_HOST_MULTIARCH)/")
		} else if name == "gd" {
			cmdParts = append(cmdParts, "docker-php-ext-configure gd --with-freetype --with-jpeg --with-webp")
		}
		cmdParts = append(cmdParts, "docker-php-ext-install -j2 "+name)
		if _, err = m.Stream(ctx, 30*time.Minute, nil, log, dockerPath, "exec", containerName, "sh", "-c", strings.Join(cmdParts, " && ")); err != nil {
			return localize.Wrap("error.compile_installation_extension_failed", 1, fmt.Sprintf("%s", name), err)
		}
		// 统一移交给面板管理的 ini 文件，方便后续识别与卸载
		_, _ = m.docker(ctx, 15*time.Second, "exec", containerName, "rm", "-f", "/usr/local/etc/php/conf.d/docker-php-ext-"+name+".ini")
	} else {
		if version == "" {
			if resolved, e := m.peclVersion(ctx, name, "", phpVer, strings.EqualFold(requested, "swoole4")); e == nil && resolved != "" {
				version = resolved
			}
		}
		pkgSpec := name
		if version != "" {
			pkgSpec = name + "-" + version
		}
		localize.Emit(ctx, log, localize.New("task.in_the_container_through_pcl_compilation_and", pkgSpec))
		peclCmd := fmt.Sprintf("yes '' | pecl install --force %s", pkgSpec)
		if _, err = m.Stream(ctx, 30*time.Minute, nil, log, dockerPath, "exec", containerName, "sh", "-c", peclCmd); err != nil {
			return localize.Wrap("error.pecl_installation_extension_failed", 1, fmt.Sprintf("%s", pkgSpec), err)
		}
	}

	moduleName := name
	if name == "opcache" {
		moduleName = "Zend OPcache"
	}
	localize.Emit(ctx, log, localize.New("task.verifying_extension_loading_state", name))
	check, err := m.docker(ctx, 20*time.Second, "exec", containerName, "php", "-c", m.phpDirectory(id)+"/php.ini", "-d", directive+"="+name+".so", "-r", fmt.Sprintf(`exit(extension_loaded(%q)?0:1);`, moduleName))
	if err != nil {
		return localize.Error("error.extended_load_check_failed", fmt.Sprintf("%s", strings.TrimSpace(check.Stdout)), fmt.Sprintf("%s", strings.TrimSpace(check.Stderr)))
	}
	iniValue := directive + "=" + name + ".so"
	writeCmd := fmt.Sprintf("printf '%%s\\n' %q > %s && chmod 644 %s", iniValue, iniPath, iniPath)
	if _, err = m.docker(ctx, 15*time.Second, "exec", containerName, "sh", "-c", writeCmd); err != nil {
		return localize.Wrap("error.writing_to_container_extension_configuration_failed", 0, err)
	}
	// 同时在宿主机 conf.d 目录留存标记，使 PHPExtensions() 识别 Managed=true
	if err = os.MkdirAll(filepath.Dir(hostINI), 0755); err == nil {
		_ = os.WriteFile(hostINI, []byte(iniValue+"\n"), 0644)
	}
	if err := m.applyPHPConfig(ctx, id, true); err != nil {
		localize.Emit(ctx, log, localize.New("task.extension_installed_but_reloading_of_php_failed", err.Error()))
	} else {
		localize.Emit(ctx, log, localize.New("task.installed_extension_and_reloaded_php", name))
	}
	return nil
}

func (m *Manager) installDockerPHPLoader(ctx context.Context, id, containerName, name string, log func(string)) error {
	arch := map[string]string{"amd64": "x86-64", "arm64": "aarch64"}[runtime.GOARCH]
	if runtime.GOOS != "linux" || arch == "" {
		return localize.Error("error.the_manufacturer_s_loader_only_supports_linux")
	}
	address := "https://downloads.ioncube.com/loader_downloads/ioncube_loaders_lin_" + arch + ".tar.gz"
	filename := "ioncube_loader_lin_" + phpBranch(id) + ".so"
	directive, moduleName := "zend_extension", "ionCube Loader"
	if name == "sourceguardian" {
		if arch == "x86-64" {
			arch = "x86_64"
		}
		address = "https://www.sourceguardian.com/loaders/download/loaders.linux-" + arch + ".tar.gz"
		filename = "ixed." + phpBranch(id) + ".lin"
		directive, moduleName = "extension", "SourceGuardian"
	}
	localize.Emit(ctx, log, localize.New("task.download_loaders_from_the_manufacturer_s_official", address))
	data, err := m.sourceRequest(ctx, address, 128<<20, 5*time.Minute)
	if err != nil {
		return err
	}
	localize.Emit(ctx, log, localize.New("task.loader_archive_sha256", fmt.Sprintf("%x", sha256.Sum256(data))))
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer reader.Close()
	archive := tar.NewReader(reader)
	var loader []byte
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		header, e := archive.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if filepath.Base(header.Name) != filename || header.Typeflag != tar.TypeReg {
			continue
		}
		if header.Size < 1 || header.Size > 32<<20 {
			return localize.Error("error.loader_file_size_invalid")
		}
		loader, err = io.ReadAll(io.LimitReader(archive, (32<<20)+1))
		if err != nil {
			return err
		}
		break
	}
	if len(loader) == 0 {
		return localize.Error("error.the_manufacturer_s_package_is_not_suitable", fmt.Sprintf("%s", phpBranch(id)))
	}
	dir := filepath.Join(m.phpDirectory(id), "loaders")
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0755)
	target := filepath.Join(dir, filename)
	if err = os.WriteFile(target, loader, 0644); err != nil {
		return err
	}
	if err = os.Chmod(target, 0644); err != nil {
		return err
	}
	result, err := m.docker(ctx, 20*time.Second, "exec", containerName, "php", "-n", "-d", directive+"="+target, "-r", fmt.Sprintf(`exit(extension_loaded(%q)?0:1);`, moduleName))
	if err != nil {
		return localize.Error("error.loader_check_failed_not_enabled", fmt.Sprintf("%s", strings.TrimSpace(result.Stdout)), fmt.Sprintf("%s", strings.TrimSpace(result.Stderr)))
	}
	iniValue := directive + "=" + target
	iniPath := dockerPHPExtensionINI(name)
	writeCmd := fmt.Sprintf("printf '%%s\\n' %q > %s && chmod 644 %s", iniValue, iniPath, iniPath)
	if _, err = m.docker(ctx, 15*time.Second, "exec", containerName, "sh", "-c", writeCmd); err != nil {
		return localize.Wrap("error.writing_to_container_loader_configuration_failed", 0, err)
	}
	hostINI := m.phpExtensionINI(id, name)
	if err = os.MkdirAll(filepath.Dir(hostINI), 0755); err == nil {
		_ = os.WriteFile(hostINI, []byte(iniValue+"\n"), 0644)
	}
	if err := m.applyPHPConfig(ctx, id, true); err != nil {
		localize.Emit(ctx, log, localize.New("task.vendor_loader_installed_reload_php_services_manually", err.Error()))
	} else {
		localize.Emit(ctx, log, localize.New("task.vendor_loader_installed_and_automatically_reloaded_php"))
	}
	return nil
}
