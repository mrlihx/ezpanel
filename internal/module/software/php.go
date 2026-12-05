package software

import (
	"context"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"gorm.io/gorm"
	"strings"

	"github.com/gin-gonic/gin"
)

func (m *Module) phpRoutes(r *gin.RouterGroup) {
	r.GET("/php/cli", func(c *gin.Context) {
		state, err := m.packages.PHPCLIStatus(c.Request.Context())
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		response.OK(c, state)
	})
	r.PUT("/php/cli", func(c *gin.Context) {
		var in struct {
			ID string `json:"id"`
		}
		if !response.Bind(c, &in) {
			return
		}
		state, err := m.packages.SetDefaultPHPCLI(c.Request.Context(), strings.TrimSpace(in.ID))
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		response.OK(c, state)
	})
	p := r.Group("/:id/php", func(c *gin.Context) {
		if !pkgmgr.IsPHP(c.Param("id")) {
			response.FailEvent(c, response.Invalid, "api.php_version_does_not_exist")
			c.Abort()
		}
	})
	p.GET("/config/:kind", m.phpConfig)
	p.PUT("/config/:kind", m.savePHPConfig)
	p.GET("/extensions", func(c *gin.Context) {
		rows, err := m.packages.PHPExtensions(c.Request.Context(), c.Param("id"))
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		var latest store.Task
		err = m.db.Omit("result").Where("module = ? AND resource_id = ? AND action IN ?", "software", c.Param("id"), []string{"extension-install", "extension-uninstall"}).Order("started_at DESC").First(&latest).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, response.Internal, "")
			return
		}
		locale := localize.FromRequest(c.Request)
		catalog := pkgmgr.PHPExtensionCatalog(c.Param("id"))
		for i := range catalog {
			code := "php.extension." + catalog[i].Name
			catalog[i].Category = locale.Label(code+".category", catalog[i].Category)
			catalog[i].Description = locale.Label(code+".description", catalog[i].Description)
			catalog[i].Notice = locale.Record(catalog[i].Notice)
		}
		response.OK(c, gin.H{"latestTaskId": latest.ID, "installed": rows, "catalog": catalog})
	})
	p.POST("/extensions", m.phpExtension)
	p.GET("/load", func(c *gin.Context) {
		data, err := m.packages.PHPFPMStatus(c.Request.Context(), c.Param("id"))
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		response.OK(c, data)
	})
	p.GET("/info", func(c *gin.Context) {
		data, err := m.packages.PHPInfo(c.Request.Context(), c.Param("id"))
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		response.OK(c, gin.H{"content": data})
	})
}
func phpConfigKind(c *gin.Context) (string, bool) {
	kind := c.Param("kind")
	if kind != "ini" && kind != "fpm" {
		response.FailEvent(c, response.Invalid, "api.invalid_configuration_type")
		return "", false
	}
	return kind, true
}
func (m *Module) phpConfig(c *gin.Context) {
	kind, ok := phpConfigKind(c)
	if !ok {
		return
	}
	data, err := m.packages.Settings(c.Request.Context(), c.Param("id"), kind)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	section := ""
	if kind == "fpm" {
		section = "www"
	}
	response.OK(c, gin.H{"path": data.Path, "content": data.Content, "revision": data.Revision, "values": pkgmgr.PHPDirectives(data.Content, section)})
}
func (m *Module) savePHPConfig(c *gin.Context) {
	kind, ok := phpConfigKind(c)
	if !ok {
		return
	}
	var in struct {
		Content  *string           `json:"content"`
		Values   map[string]string `json:"values"`
		Revision string            `json:"revision"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Revision) != 64 || (in.Content == nil) == (in.Values == nil) || (in.Content != nil && len(*in.Content) > 1<<20) {
		response.FailEvent(c, response.Invalid, "api.invalid_configuration_or_amendment_number")
		return
	}
	settings, err := m.packages.Settings(c.Request.Context(), c.Param("id"), kind)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	var content string
	if in.Content != nil {
		content = *in.Content
	} else {
		section := ""
		if kind == "fpm" {
			section = "www"
		}
		if err = pkgmgr.ValidatePHPValues(kind, in.Values, pkgmgr.PHPDirectives(settings.Content, section)); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		content, err = pkgmgr.SetPHPDirectives(settings.Content, section, in.Values)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}
	if in.Content != nil {
		err = m.packages.SaveSettings(c.Request.Context(), c.Param("id"), content, in.Revision, kind)
	} else {
		err = m.packages.SavePHPOptions(c.Request.Context(), c.Param("id"), content, in.Revision, kind)
	}
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"saved": true})
}
func (m *Module) phpExtension(c *gin.Context) {
	var in struct {
		Name            string `json:"name"`
		Version         string `json:"version"`
		Action          string `json:"action"`
		AcceptedLicense bool   `json:"acceptedLicense"`
	}
	if !response.Bind(c, &in) {
		return
	}
	in.Name = strings.ToLower(strings.TrimSpace(in.Name))
	if !pkgmgr.ValidPHPExtension(in.Name, in.Version) || (in.Action != "install" && in.Action != "uninstall") {
		response.FailEvent(c, response.Invalid, "api.invalid_extension_name_version_or_operation")
		return
	}
	module := pkgmgr.PHPExtensionModule(in.Name)
	if in.Action == "install" && (module == "sourceguardian" || module == "ioncube") && !in.AcceptedLicense {
		response.FailEvent(c, response.Invalid, "api.please_read_and_agree_to_the_manufacturer")
		return
	}
	id := c.Param("id")
	session := auth.Current(c)
	taskID, err := m.tasks.Submit(task.Meta{Module: "software", Action: "extension-" + in.Action, Target: id + "/" + in.Name, ResourceID: id, LockKey: "software-install:" + id, Username: session.User.Username, IP: m.auth.ClientIP(c)}, func(ctx context.Context, log *task.Log) (any, error) {
		err := m.packages.ChangePHPExtension(ctx, id, in.Name, in.Version, in.Action, log.Line)
		if err != nil {
			log.Event(localize.New("task.failed", err.Error()))
		}
		return gin.H{"extension": in.Name}, err
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": taskID})
}
