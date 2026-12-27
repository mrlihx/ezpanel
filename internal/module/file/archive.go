package file

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"ezpanel/internal/auth"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	securezip "github.com/yeka/zip"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func archiveWrite(ctx context.Context, w io.Writer, paths []string, format, password string) error {
	return writeArchive(ctx, w, paths, format, password, "", "")
}

func writeArchive(ctx context.Context, w io.Writer, paths []string, format, password, stagingRoot, rootName string) error {
	var zw *zip.Writer
	var szw *securezip.Writer
	var tw *tar.Writer
	var gz *gzip.Writer
	if format == "zip" {
		if password != "" {
			szw = securezip.NewWriter(w)
		} else {
			zw = zip.NewWriter(w)
		}
	} else {
		gz = gzip.NewWriter(w)
		tw = tar.NewWriter(gz)
	}
	for _, source := range paths {
		name := filepath.Base(source)
		if stagingRoot != "" {
			if rootName != "" {
				name = rootName
			}
			resolved, err := filepath.EvalSymlinks(source)
			if err != nil {
				return err
			}
			source = resolved
		}
		e := filepath.Walk(source, func(p string, info os.FileInfo, e error) error {
			if e != nil {
				return e
			}
			if e = ctx.Err(); e != nil {
				return e
			}
			if stagingRoot != "" && info.IsDir() && p == stagingRoot {
				return filepath.SkipDir
			}
			if !info.Mode().IsRegular() && !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				return localize.Error("error.unsupported_special_files")
			}
			relative, e := filepath.Rel(source, p)
			if e != nil {
				return e
			}
			name := filepath.ToSlash(filepath.Join(name, relative))
			link := ""
			if info.Mode()&os.ModeSymlink != 0 {
				if stagingRoot != "" {
					return nil
				}
				link, e = os.Readlink(p)
				if e != nil {
					return e
				}
			}
			var out io.Writer
			if szw != nil {
				h, e := securezip.FileInfoHeader(info)
				if e != nil {
					return e
				}
				h.Name = name
				if info.IsDir() {
					h.Name += "/"
					h.Method = securezip.Store
				} else {
					h.Method = securezip.Deflate
					h.SetPassword(password)
					h.SetEncryptionMethod(securezip.AES256Encryption)
				}
				out, e = szw.CreateHeader(h)
				if e != nil {
					return e
				}
				if link != "" {
					_, e = io.WriteString(out, link)
					return e
				}
			} else if zw != nil {
				h, e := zip.FileInfoHeader(info)
				if e != nil {
					return e
				}
				h.Name = name
				if info.IsDir() {
					h.Name += "/"
				}
				h.Method = zip.Deflate
				out, e = zw.CreateHeader(h)
				if e != nil {
					return e
				}
				if link != "" {
					_, e = io.WriteString(out, link)
					return e
				}
			} else {
				h, e := tar.FileInfoHeader(info, link)
				if e != nil {
					return e
				}
				h.Name = name
				if e = tw.WriteHeader(h); e != nil {
					return e
				}
				out = tw
			}
			if info.Mode().IsRegular() {
				f, e := os.Open(p)
				if e != nil {
					return e
				}
				_, e = io.Copy(out, contextReader{ctx, f})
				ce := f.Close()
				if e != nil {
					return e
				}
				return ce
			}
			return nil
		})
		if e != nil {
			return e
		}
	}
	if szw != nil {
		return szw.Close()
	}
	if zw != nil {
		return zw.Close()
	}
	if e := tw.Close(); e != nil {
		return e
	}
	return gz.Close()
}
func (m *Module) compress(c *gin.Context) {
	var r struct {
		Paths    []string `json:"paths"`
		Dest     string   `json:"dest"`
		Format   string   `json:"format"`
		Password string   `json:"password"`
		Transfer bool     `json:"transfer"`
	}
	if !response.Bind(c, &r) {
		return
	}
	if r.Format != "zip" && r.Format != "tar.gz" && r.Format != "7z" {
		response.FailEvent(c, response.Invalid, "api.only_tar_gz_zip_and_7z")
		return
	}
	if !strings.HasSuffix(strings.ToLower(r.Dest), "."+r.Format) {
		response.FailEvent(c, response.Invalid, "api.save_file_name_extensions_inconsistent_with_compression")
		return
	}
	if len(r.Password) > 1024 || strings.ContainsRune(r.Password, 0) {
		response.FailEvent(c, response.Invalid, "api.the_compression_password_is_invalid")
		return
	}
	if r.Format == "tar.gz" && r.Password != "" {
		response.FailEvent(c, response.Invalid, "api.tar_gz_does_not_support_setting_compression")
		return
	}
	var sevenZip string
	if r.Format == "7z" {
		sevenZip = findSevenZip()
		if sevenZip == "" {
			response.FailEvent(c, response.Invalid, "api.7z_compression_7zip_packages_for_server_installation")
			return
		}
	}
	paths, e := m.sources(r.Paths, false)
	if e != nil {
		fail(c, e)
		return
	}
	// 文件名已在窗口中生成，按显示值保存，不再追加随机后缀。
	dst, e := m.policy.CheckLink(r.Dest, true)
	if e != nil {
		fail(c, e)
		return
	}
	stagingRoot := ""
	if r.Transfer {
		stagingRoot, e = m.policy.Check(m.transferRoot(), false)
		if e != nil || !pathsafe.Contains(stagingRoot, dst) {
			fail(c, pathsafe.ErrProtected)
			return
		}
	}
	names := map[string]bool{}
	for _, p := range paths {
		if r.Transfer && m.policy.InInstall(p) {
			fail(c, pathsafe.ErrProtected)
			return
		}
		if e = m.policy.CheckTree(p); e != nil {
			fail(c, e)
			return
		}
		if (stagingRoot == "" && pathsafe.Contains(p, dst)) || names[filepath.Base(p)] {
			response.FailEvent(c, response.Invalid, "api.the_output_cannot_be_located_in_the")
			return
		}
		names[filepath.Base(p)] = true
	}
	if _, e = os.Lstat(dst); !os.IsNotExist(e) {
		fail(c, errConflict)
		return
	}
	setAudit(c, "compress", "audit.file.compressed", summarizePaths(paths), dst)
	m.submit(c, "compress", []string{dst}, func(ctx context.Context, _ string) error {
		for _, p := range paths {
			if e := m.policy.CheckTree(p); e != nil {
				return e
			}
		}
		dir, e := os.MkdirTemp(filepath.Dir(dst), ".panel-*")
		if e != nil {
			return e
		}
		defer os.RemoveAll(dir)
		part := filepath.Join(dir, "archive.part")
		if r.Format == "7z" {
			groups := map[string][]string{}
			for _, source := range paths {
				if e = filepath.Walk(source, func(_ string, info os.FileInfo, err error) error {
					if err != nil {
						return err
					}
					if !info.Mode().IsRegular() && !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
						return localize.Error("error.unsupported_special_files")
					}
					return ctx.Err()
				}); e != nil {
					return e
				}
				parent := filepath.Dir(source)
				groups[parent] = append(groups[parent], filepath.Base(source))
			}
			// 固定工作目录保留所选项目名称；禁用通配和列表文件解析，链接按链接归档。
			for parent, names := range groups {
				args := []string{"a", "-t7z", "-snl", "-sse", "-spd", "-y"}
				if r.Password != "" {
					args = append(args, "-p"+r.Password, "-mhe=on")
				}
				args = append(args, "--", part)
				args = append(args, names...)
				if _, e = executor.RunFixed(ctx, time.Hour, parent, nil, sevenZip, args...); e != nil {
					return e
				}
			}
		}
		f, e := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0755)
		if e != nil {
			return e
		}
		if r.Format != "7z" {
			e = writeArchive(ctx, f, paths, r.Format, r.Password, stagingRoot, "")
		}
		if e == nil {
			e = f.Chmod(0755)
		}
		if e == nil {
			e = f.Sync()
		}
		ce := f.Close()
		if e == nil {
			e = ce
		}
		if e != nil {
			return e
		}
		if e = m.checkInstallWrite(dst); e != nil {
			return e
		}
		if e = m.checkInstallWrite(paths...); e != nil {
			return e
		}
		if e = os.Link(part, dst); e != nil {
			return e
		}
		inheritParentOwner(dst)
		return nil
	})
}
func (m *Module) download(c *gin.Context) {
	success := false
	downloadTarget := c.Query("path")
	if c.Request.Method != http.MethodHead && m.auth != nil {
		defer func() {
			session := auth.Current(c)
			name := session.User.Username
			c.Set("panel.auditRecorded", true)
			code := response.System
			if success {
				code = 0
			}
			target := localize.EncodeRaw("/api/files/download")
			if downloadTarget != "" {
				target = localize.EncodeAudit("audit.download_file", response.Summary(downloadTarget))
			}
			m.db.Create(&store.OpLog{Username: &name, IP: m.auth.ClientIP(c), Module: "file", Action: "download", Target: target, Phase: "completed", Success: success, ErrorCode: code, CreatedAt: time.Now().UTC()})
		}()
	}

	p, e := m.policy.Check(c.Query("path"), false)
	if e != nil {
		fail(c, e)
		return
	}
	downloadTarget = p
	info, e := os.Stat(p)
	if e != nil {
		fail(c, e)
		return
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		response.FailEvent(c, response.Forbidden, "api.downloading_special_files_is_not_supported")
		return
	}
	name := info.Name()
	if info.IsDir() {
		if m.policy.InInstall(p) {
			fail(c, pathsafe.ErrProtected)
			return
		}
		if e = m.policy.CheckTree(p); e != nil {
			fail(c, e)
			return
		}
		name += ".zip"
	} else {
		f, e := os.Open(p)
		if e != nil {
			fail(c, e)
			return
		}
		defer f.Close()
		c.Header("Content-Type", "application/octet-stream")
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeDownloadName(name)}))
		http.ServeContent(c.Writer, c.Request, name, info.ModTime(), contextReadSeeker{c.Request.Context(), f})
		success = c.Request.Context().Err() == nil && c.Writer.Status() < 400
		return
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeDownloadName(name)}))
	if c.Request.Method == http.MethodHead {
		return
	}
	if e = archiveWrite(c.Request.Context(), c.Writer, []string{p}, "zip", ""); e != nil {
		panic(http.ErrAbortHandler)
	}
	success = true
}
func safeDownloadName(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
}
