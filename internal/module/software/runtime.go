package software

import (
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func runtimeProjects(db *gorm.DB, id string) *gorm.DB {
	query := db.Model(&store.Website{})
	switch id {
	case "tomcat":
		return query.Where("project_type = ? AND runtime_launch = ?", "java", "tomcat")
	case "java":
		return query.Where("project_type = ? AND COALESCE(runtime_launch, '') <> ?", id, "tomcat")
	default:
		return query.Where("project_type = ?", id)
	}
}

func (m *Module) runtimeEnvironments(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 10)
	if !ok {
		return
	}
	id := c.Param("id")
	if !pkgmgr.IsRuntimeEnvironment(id) {
		response.FailEvent(c, response.Invalid, "api.invalid_runtime")
		return
	}
	items, err := m.packages.RuntimeEnvironments(id)
	if err != nil {
		fail(c, err)
		return
	}
	total := len(items)
	if response.PageRequested(c) {
		items = response.PageSlice(items, page, size)
	}
	type project struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	type environment struct {
		ID            string    `json:"id"`
		Version       string    `json:"version"`
		UpdateVersion string    `json:"updateVersion,omitempty"`
		Projects      []project `json:"projects"`
	}
	var sites []store.Website
	if len(items) > 0 {
		ids := make([]string, 0, len(items))
		for _, env := range items {
			ids = append(ids, env.ID)
		}
		err = runtimeProjects(m.db.WithContext(c.Request.Context()), id).
			Select("id", "name", "runtime_environment").Where("runtime_environment IN ?", ids).
			Order("name").Find(&sites).Error
		if err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
	}
	projects := map[string][]project{}
	for _, site := range sites {
		projects[site.RuntimeEnvironment] = append(projects[site.RuntimeEnvironment], project{ID: site.ID, Name: site.Name})
	}
	list := make([]environment, 0, len(items))
	ctx := c.Request.Context()
	for _, item := range items {
		list = append(list, environment{
			ID:            item.ID,
			Version:       item.Version,
			UpdateVersion: m.packages.ContainerUpdateVersion(ctx, id, item.Version),
			Projects:      append([]project{}, projects[item.ID]...),
		})
	}
	response.OK(c, gin.H{"list": list, "total": total})
}
