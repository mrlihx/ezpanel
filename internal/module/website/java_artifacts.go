package website

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"ezpanel/internal/auth"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"

	"github.com/gin-gonic/gin"
)

func validJavaArtifactPath(name string) bool {
	return fs.ValidPath(name) && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (m *Module) javaArtifacts(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	if row.ProjectType != "java" || row.RuntimeEnvironment == "" || row.Root == "" {
		response.Fail(c, response.Invalid, "该站点没有 Java 项目目录")
		return
	}
	dir, extension := c.DefaultQuery("dir", "."), c.Query("extension")
	if !validJavaArtifactPath(dir) || (extension != ".jar" && extension != ".war") {
		response.Fail(c, response.Invalid, "项目目录或文件类型无效")
		return
	}
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}

	root, err := m.policy.Check(row.Root, true)
	if err != nil || root != row.Root || m.policy.CheckTree(root) != nil {
		response.Fail(c, response.Forbidden, "项目目录已变更或不可访问")
		return
	}
	anchor := root
	if !auth.Current(c).IsAdminSession() {
		// 网站权限可编辑项目目录，普通账号只能浏览默认建站目录下的单个项目。
		anchor, err = m.policy.Check(m.cfg.Current().SiteRoot, true)
		if err != nil || anchor == root || !pathsafe.Contains(anchor, root) {
			response.Fail(c, response.Forbidden, "只能浏览默认建站目录下的 Java 项目，请手动填写项目文件的相对路径")
			return
		}
	}
	project, err := filepath.Rel(anchor, root)
	if err != nil {
		failure(c, err)
		return
	}
	base, err := os.Open(anchor)
	if err != nil {
		response.Fail(c, response.Invalid, "无法打开项目目录")
		return
	}
	defer base.Close()
	entries, err := fs.ReadDir(pathsafe.DirectoryTree{Root: base}, filepath.ToSlash(filepath.Join(project, dir)))
	if err != nil {
		response.Fail(c, response.Invalid, "目录不存在或无法访问")
		return
	}
	type artifact struct {
		Name  string `json:"name"`
		Path  string `json:"path"`
		IsDir bool   `json:"isDir"`
	}
	dirs, archives := make([]artifact, 0), make([]artifact, 0)
	for _, entry := range entries {
		name := entry.Name()
		if !validJavaArtifactPath(name) {
			continue
		}
		item := artifact{Name: name, Path: path.Join(dir, name), IsDir: entry.IsDir()}
		if item.IsDir {
			dirs = append(dirs, item)
		} else if entry.Type().IsRegular() && strings.EqualFold(filepath.Ext(name), extension) {
			archives = append(archives, item)
		}
	}
	list := append(dirs, archives...)
	start := min((page-1)*size, len(list))
	end := min(start+size, len(list))
	response.OK(c, gin.H{"list": list[start:end], "total": len(list)})
}
