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
		response.FailEvent(c, response.Invalid, "api.there_is_no_java_project_directory_at")
		return
	}
	dir, extension := c.DefaultQuery("dir", "."), c.Query("extension")
	if !validJavaArtifactPath(dir) || (extension != ".jar" && extension != ".war") {
		response.FailEvent(c, response.Invalid, "api.invalid_item_directory_or_file_type")
		return
	}
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}

	root, err := m.policy.Check(row.Root, true)
	if err != nil || root != row.Root || m.policy.CheckTree(root) != nil {
		response.FailEvent(c, response.Forbidden, "api.item_directory_changed_or_not_accessible")
		return
	}
	anchor := root
	if !auth.Current(c).IsAdminSession() {
		// 网站权限可编辑项目目录，普通账号只能浏览默认建站目录下的单个项目。
		anchor, err = m.policy.Check(m.cfg.Current().SiteRoot, true)
		if err != nil || anchor == root || !pathsafe.Contains(anchor, root) {
			response.FailEvent(c, response.Forbidden, "api.only_java_items_under_the_default_builder")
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
		response.FailEvent(c, response.Invalid, "api.could_not_open_project_directory")
		return
	}
	defer base.Close()
	entries, err := fs.ReadDir(pathsafe.DirectoryTree{Root: base}, filepath.ToSlash(filepath.Join(project, dir)))
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.directory_does_not_exist_or_cannot_be")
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
