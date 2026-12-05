package website

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

var errManualConfigConflict = localize.Error("error.website_manual_configuration_conflict")

type configValidationError struct{ error }

type siteConfiguration struct {
	Content  string `json:"content"`
	Revision string `json:"revision"`
	Manual   bool   `json:"manual"`
	Editable bool   `json:"editable"`
}

func configRevision(content string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
}

func (m *Module) effectiveSiteConfig(row store.Website, isDefault bool, extras WebsiteExtras) (string, error) {
	generated := m.renderWithOptions(row, isDefault, extras)
	if row.ConfigOverride == "" {
		return generated, nil
	}
	if row.ConfigBaseRevision != configRevision(generated) {
		return "", errManualConfigConflict
	}
	return row.ConfigOverride, nil
}

func (m *Module) siteConfiguration(row store.Website, editable bool) (siteConfiguration, string, error) {
	extras, err := m.loadWebsiteExtras(row.ID)
	if err != nil {
		return siteConfiguration{}, "", err
	}
	base := m.renderWithOptions(row, row.Enabled && row.ID == m.defaultSiteID(), extras)
	out := siteConfiguration{Content: base, Manual: row.ConfigOverride != "", Editable: editable}
	if !out.Manual || editable {
		if out.Manual {
			out.Content = row.ConfigOverride
		}
		if row.Enabled {
			data, err := os.ReadFile(m.confPath(row.ID, true))
			if err == nil {
				out.Content = string(data)
			} else if !os.IsNotExist(err) {
				return siteConfiguration{}, "", localize.Error("error.site_configuration_file_cannot_be_read_check")
			}
		}
	}
	out.Revision = configRevision(base + "\x00" + out.Content)
	return out, base, nil
}

func (m *Module) configuration(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}
	out, _, err := m.siteConfiguration(row, auth.Current(c).IsAdminSession())
	if err != nil {
		failure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, out)
}

// 限定修改范围为站点 server 块，保留面板维护的入口和已有 include（允许新增自定义 include）。
func splitManagedDirectives(content string) (managed []string, includes []string) {
	var directive []string
	depth := 0
	for _, token := range rewriteTokens(content) {
		switch token {
		case ";", "{", "}":
			if len(directive) != 0 {
				entry := fmt.Sprintf("%d %s%s", depth, strings.Join(directive, " "), token)
				switch {
				case depth == 0, slices.Contains([]string{"listen", "server_name", "ssl_certificate", "ssl_certificate_key"}, directive[0]),
					len(directive) > 1 && directive[0] == "set" && directive[1] == "$ezwaf_site_id":
					managed = append(managed, entry)
				case directive[0] == "include":
					includes = append(includes, entry)
				}
			}
			directive = directive[:0]
			switch token {
			case "{":
				depth++
			case "}":
				depth--
			}
		default:
			directive = append(directive, token)
		}
	}
	return managed, includes
}

func managedDirectivesPreserved(base, content string) bool {
	baseManaged, baseIncludes := splitManagedDirectives(base)
	contentManaged, contentIncludes := splitManagedDirectives(content)
	if !slices.Equal(baseManaged, contentManaged) {
		return false
	}
	// 按顺序检查面板生成的所有 include 是否原样保留，同时允许额外新增自定义 include。
	i := 0
	for _, inc := range contentIncludes {
		if i < len(baseIncludes) && inc == baseIncludes[i] {
			i++
		}
	}
	return i == len(baseIncludes)
}

func (m *Module) saveConfiguration(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var input struct {
		Content  *string `json:"content"`
		Revision string  `json:"revision"`
		Reset    bool    `json:"reset"`
	}
	if !response.Bind(c, &input) {
		return
	}
	if input.Reset == (input.Content != nil) || input.Content != nil &&
		(len(*input.Content) > 512<<10 || strings.TrimSpace(*input.Content) == "" || strings.ContainsRune(*input.Content, 0)) {
		response.FailEvent(c, response.Invalid, "api.website_configuration_content_invalid")
		return
	}
	release, err := m.tasks.Acquire("website:" + c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}
	view, base, err := m.siteConfiguration(row, true)
	if err != nil {
		failure(c, err)
		return
	}
	if input.Revision != view.Revision {
		response.FailEvent(c, response.Conflict, "api.website_configuration_revision_changed")
		return
	}
	content := base
	if !input.Reset {
		content = *input.Content
		if !managedDirectivesPreserved(base, content) {
			response.FailEvent(c, response.Invalid, "api.website_configuration_managed_directives")
			return
		}
	}
	if err := m.installSiteConfiguration(c.Request.Context(), row, content, base); err != nil {
		var invalid configValidationError
		if errors.As(err, &invalid) {
			response.FailError(c, response.Invalid, invalid.error)
		} else {
			failure(c, err)
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, siteConfiguration{Content: content, Revision: configRevision(base + "\x00" + content), Manual: content != base, Editable: true})
}

func (m *Module) installSiteConfiguration(ctx context.Context, row store.Website, content, base string) error {
	override, baseRevision := "", ""
	if content != base {
		override, baseRevision = content, configRevision(base)
	}
	return m.packages.ApplicationChange("openresty", func() error {
		state, err := m.packages.Status(ctx, "openresty")
		if err != nil {
			return err
		}
		if !state.Installed || !state.Manageable {
			return pkgmgr.ErrUnsupported
		}
		checkRow := row
		checkRow.Enabled = true
		if err := m.inspectConfiguration(checkRow, false); err != nil {
			return err
		}
		var reload func(context.Context) error
		if row.Enabled && state.Running != nil && *state.Running {
			reload = m.reload
		}
		return applyValidatedSiteFile(ctx, m.confPath(row.ID, true), content, row.Enabled, m.openRestyTest, reload, func() error {
			return m.db.WithContext(ctx).Model(&row).UpdateColumns(map[string]any{
				"config_override": override, "config_base_revision": baseRevision,
			}).Error
		})
	})
}

func applyValidatedSiteFile(ctx context.Context, path, content string, enabled bool, validate, reload func(context.Context) error, commit func() error) error {
	_, files, err := snapshotFileChanges(map[string]fileChange{path: {}})
	if err != nil {
		return err
	}
	before := files[path]
	if err := atomicWrite(path, []byte(content), 0640); err != nil {
		return localize.Error("error.writing_site_configuration_failed")
	}
	restore := func(cause error, reloadOld bool) error {
		if err := applyFile(path, before); err != nil {
			return localize.Error("error.configuration_restore_failed", errors.Join(cause, err))
		}
		if reloadOld {
			recovery, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := reload(recovery); err != nil {
				return localize.Error("error.configuration_restore_failed", errors.Join(cause, err))
			}
		}
		return cause
	}
	if err := validate(ctx); err != nil {
		return restore(configValidationError{err}, false)
	}
	if !enabled {
		if err := restore(nil, false); err != nil {
			return err
		}
		return commit()
	}
	if reload != nil {
		if err := reload(ctx); err != nil {
			return restore(err, true)
		}
	}
	if err := commit(); err != nil {
		return restore(err, reload != nil)
	}
	return nil
}
