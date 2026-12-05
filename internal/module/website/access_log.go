package website

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"ezpanel/internal/store"
)

// 保持 combined 的字段顺序，已有日志、轮转文件和统计解析器可继续使用。
const accessLogFormat = `map $remote_addr $ezpanel_access_ip { default $remote_addr; }
log_format ezpanel_access '$ezpanel_access_ip - $remote_user [$time_local] "$request" '
                          '$status $body_bytes_sent "$http_referer" "$http_user_agent"';
`

func (m *Module) accessLogConfPath() string {
	return filepath.Join(m.confDir(), "00-panel-access-log.conf")
}

func siteAccessLog(row store.Website) string {
	return fmt.Sprintf(`    access_log %q ezpanel_access;
    set_by_lua_block $ezpanel_access_ip {
        local waf = package.loaded.core
        return waf and waf.access_log_ip and waf.access_log_ip(%q) or ngx.var.remote_addr
    }
`, siteLogPath(siteLogDirectory(row), "access"), row.ID)
}

// UpgradeManagedSiteConfigs 更新旧的访问日志格式和自定义端口 HTTPS 监听。
func (m *Module) UpgradeManagedSiteConfigs(ctx context.Context) error {
	var sites []store.Website
	if err := m.db.WithContext(ctx).Where("enabled = ?", true).Find(&sites).Error; err != nil {
		return err
	}
	if len(sites) == 0 {
		return nil
	}
	return m.packages.ApplicationChange("openresty", func() error {
		state, err := m.packages.Status(ctx, "openresty")
		if err != nil || !state.Installed || !state.Manageable {
			return err
		}
		formatPath := m.accessLogConfPath()
		changes := map[string]fileChange{formatPath: {}}
		for _, site := range sites {
			changes[m.confPath(site.ID, true)] = fileChange{}
		}
		paths, old, err := snapshotFileChanges(changes)
		if err != nil {
			return err
		}
		clear(changes)
		for _, site := range sites {
			if site.ConfigOverride != "" {
				continue
			}
			path := m.confPath(site.ID, true)
			cfg := old[path]
			if !bytes.HasPrefix(cfg.content, []byte("# 由 ezpanel 管理，请通过面板修改。\n")) {
				continue
			}
			for _, server := range siteServers(site) {
				if server.SSL && server.Port != 443 && bytes.Contains(cfg.content, fmt.Appendf(nil, "    listen %d;\n", server.Port)) {
					if err := m.validateSites(site); err != nil {
						slog.Warn("runtime.skip_site_custom_https_port_migration", "site", site.Name, "error", err)
						break
					}
					if err := m.inspectConfiguration(site, false); err != nil {
						slog.Warn("runtime.skip_site_custom_https_port_migration", "site", site.Name, "error", err)
						break
					}
					extras, err := m.loadWebsiteExtras(site.ID)
					if err != nil {
						return err
					}
					cfg.content = []byte(m.renderWithOptions(site, site.ID == m.defaultSiteID(), extras))
					changes[path] = cfg
					break
				}
			}
			directive := fmt.Appendf(nil, "    access_log %q;\n", siteLogPath(siteLogDirectory(site), "access"))
			if bytes.Contains(cfg.content, directive) {
				cfg.content = bytes.ReplaceAll(cfg.content, directive, []byte(siteAccessLog(site)))
				changes[path] = cfg
			}
		}
		if len(changes) == 0 {
			return nil
		}
		if string(old[formatPath].content) != accessLogFormat {
			changes[formatPath] = fileChange{content: []byte(accessLogFormat), mode: 0644, exists: true}
		}
		running := state.Running != nil && *state.Running
		var written []string
		restore := func(cause error) error {
			for _, path := range written {
				cause = errors.Join(cause, applyFile(path, old[path]))
			}
			if running {
				recovery, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				cause = errors.Join(cause, m.reload(recovery))
			}
			return cause
		}
		for _, path := range paths {
			if cfg, ok := changes[path]; ok {
				if err := applyFile(path, cfg); err != nil {
					return restore(err)
				}
				written = append(written, path)
			}
		}
		if err := m.openRestyTest(ctx); err != nil {
			return restore(err)
		}
		if running {
			if err := m.reload(ctx); err != nil {
				return restore(err)
			}
		}
		return nil
	})
}
