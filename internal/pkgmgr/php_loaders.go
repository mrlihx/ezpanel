package pkgmgr

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"ezpanel/internal/localize"
)

func (m *Manager) installPHPLoader(ctx context.Context, id, name string, record sourceInstall, log func(string)) error {
	arch := map[string]string{"amd64": "x86-64", "arm64": "aarch64"}[runtime.GOARCH]
	if runtime.GOOS != "linux" || arch == "" {
		return localize.Error("error.vendor_loader_only_supports_linux_amd64arm64")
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
	localize.Emit(ctx, log, localize.New("task.loader_archive_sha256_2", fmt.Sprintf("%x", sha256.Sum256(data))))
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
		return localize.Error("error.the_manufacturer_s_bag_didn_t_fit", fmt.Sprintf("%s", phpBranch(id)))
	}
	dir := filepath.Join(m.phpDirectory(id), "loaders")
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	if err = os.Chmod(dir, 0755); err != nil {
		return err
	}
	target := filepath.Join(dir, filename)
	if err = os.WriteFile(target, loader, 0644); err != nil {
		return err
	}
	if err = os.Chmod(target, 0644); err != nil {
		return err
	}
	result, err := m.Run(ctx, 15*time.Second, nil, record.Prefix+"/bin/php", "-n", "-d", directive+"="+target, "-r", fmt.Sprintf(`exit(extension_loaded(%q)?0:1);`, moduleName))
	if err != nil {
		return localize.Error("error.loader_check_failed_not_enabled", fmt.Sprintf("%s", result.Stdout), fmt.Sprintf("%s", result.Stderr))
	}
	ini := m.phpExtensionINI(id, name)
	if err = writeInitial(ini, directive+"="+target+"\n", 0644); err != nil {
		return err
	}
	localize.Emit(ctx, log, localize.New("task.vendor_loader_installed_view_the_actual_version"))
	return nil
}
