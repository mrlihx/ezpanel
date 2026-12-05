package website

import (
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
)

var websiteAuditActions = map[string]string{
	"PUT /columns": "audit.website.edit_columns",
	"POST ":        "audit.website.create", "PUT /:id": "audit.website.edit", "DELETE /:id": "audit.website.delete",
	"PUT /:id/remark": "audit.website.update_note", "POST /:id/enable": "audit.website.enable", "POST /:id/disable": "audit.website.disable",
	"POST /:id/ssl": "audit.website.configure_ssl", "DELETE /:id/ssl": "audit.website.disable_ssl", "POST /:id/ssl/check": "audit.website.check_certificate_coverage",
	"PUT /:id/rewrite": "audit.website.edit_rewrites", "PUT /:id/redirect": "audit.website.edit_redirect",
	"PUT /:id/config":  "audit.website.edit_openresty_config",
	"DELETE /:id/logs": "audit.website.clear_logs", "GET /:id/logs/download": "audit.website.download_logs",
	"POST /nginx/reload":        "audit.website.reload_openresty",
	"POST /:id/runtime-restart": "audit.website.restart_project", "PUT /:id/runtime-registry": "audit.website.change_registry",
	"PUT /:id/python-packages": "audit.website.edit_python_requirements", "POST /:id/python-packages": "audit.website.manage_python_packages",
	"POST /:id/node-packages":             "audit.website.manage_node_packages",
	"POST /:id/clone":                     "audit.website.clone",
	"POST /:id/snapshots":                 "audit.website.create_snapshot",
	"POST /:id/snapshots/:snapId/restore": "audit.website.restore_snapshot",
	"PUT /:id/extras":                     "audit.website.edit_runtime_options",
}

func auditWebsiteRoute(c *gin.Context) {
	path := strings.TrimPrefix(c.FullPath(), "/api/websites")
	if action := websiteAuditActions[c.Request.Method+" "+path]; action != "" {
		c.Set("panel.auditAction", action)
	}
	c.Next()
}

func auditSite(c *gin.Context, action string, details ...localize.Event) {
	if action != "" {
		c.Set("panel.auditAction", action)
	}
	if len(details) != 0 {
		c.Set("panel.auditDetails", details)
	}
}

func siteChanges(old, row store.Website) (string, []localize.Event) {
	details := []localize.Event{}
	change := func(label localize.Event, from, to string) {
		if from != to {
			details = append(details, localize.New("audit.website.change_value", label, auditValue(from), auditValue(to)))
		}
	}
	added, removed := domainChanges(websiteDomains(old), websiteDomains(row))
	if len(added) != 0 {
		details = append(details, localize.New("audit.website.domains_added", strings.Join(added, ", ")))
	}
	if len(removed) != 0 {
		details = append(details, localize.New("audit.website.domains_removed", strings.Join(removed, ", ")))
	}
	change(localize.New("audit.website.label_php_version"), old.PHPVersion, row.PHPVersion)
	change(localize.New("audit.website.label_name"), old.Name, row.Name)
	change(localize.New("audit.website.label_project_directory"), old.Root, row.Root)
	change(localize.New("audit.website.label_project_type"), old.ProjectType, row.ProjectType)
	change(localize.New("audit.website.label_runtime_version"), old.RuntimeVersion, row.RuntimeVersion)
	change(localize.New("audit.website.label_launch_method"), old.RuntimeLaunch, row.RuntimeLaunch)
	change(localize.New("audit.website.label_entry_file"), old.RuntimeEntry, row.RuntimeEntry)
	change(localize.New("audit.website.label_executable"), old.RuntimeFile, row.RuntimeFile)
	change(localize.New("audit.website.label_project_port"), fmt.Sprint(old.RuntimePort), fmt.Sprint(row.RuntimePort))
	change(localize.New("audit.website.label_workers"), fmt.Sprint(old.RuntimeWorkers), fmt.Sprint(row.RuntimeWorkers))
	change(localize.New("audit.website.label_threads"), fmt.Sprint(old.RuntimeThreads), fmt.Sprint(row.RuntimeThreads))
	change(localize.New("audit.website.label_execution_timeout"), fmt.Sprint(old.RuntimeTimeout), fmt.Sprint(row.RuntimeTimeout))
	if old.RuntimeAutoStart != row.RuntimeAutoStart {
		details = append(details, localize.New("audit.website.auto_start_changed", auditSwitch(old.RuntimeAutoStart), auditSwitch(row.RuntimeAutoStart)))
	}
	change(localize.New("audit.website.label_package_manager"), old.RuntimePackageManager, row.RuntimePackageManager)
	change(localize.New("audit.website.label_start_script"), old.RuntimeScript, row.RuntimeScript)
	change(localize.New("audit.website.label_note"), old.Remark, row.Remark)
	if old.RuntimeEnvironment != row.RuntimeEnvironment && old.RuntimeVersion == row.RuntimeVersion {
		details = append(details, localize.New("audit.website.runtime_replaced"))
	}
	// 启动命令和变量值可能含应用凭据，只记录发生过变更。
	if old.RuntimeCommand != row.RuntimeCommand {
		details = append(details, localize.New("audit.website.command_changed"))
	}
	if old.RuntimeEnv != row.RuntimeEnv {
		details = append(details, localize.New("audit.website.env_changed"))
	}
	sameRoute := func(a, b store.ProxyRoute) bool { return reflect.DeepEqual(a, b) }
	if !slices.EqualFunc(old.ProxyRoutes, row.ProxyRoutes, sameRoute) {
		details = append(details, localize.New("audit.website.proxy_rules_changed", len(old.ProxyRoutes), len(row.ProxyRoutes)))
		for _, route := range row.ProxyRoutes {
			if !slices.ContainsFunc(old.ProxyRoutes, func(oldRoute store.ProxyRoute) bool { return sameRoute(oldRoute, route) }) {
				details = append(details, localize.New("audit.website.saved_proxy_rule", route.Name, route.Path, auditURL(route.Target), auditSwitch(route.Enabled)))
			}
		}
		for _, route := range old.ProxyRoutes {
			if !slices.ContainsFunc(row.ProxyRoutes, func(current store.ProxyRoute) bool { return current.Name == route.Name && current.Path == route.Path }) {
				details = append(details, localize.New("audit.website.removed_proxy_rule", route.Name, route.Path))
			}
		}
	}
	if len(details) == 1 {
		switch {
		case len(added) != 0:
			return "audit.website.add_domain", details
		case len(removed) != 0:
			return "audit.website.remove_domain", details
		case old.PHPVersion != row.PHPVersion:
			return "audit.website.change_php_version", details
		}
	}
	return "audit.website.edit", details
}

func domainChanges(old, current []string) (added, removed []string) {
	for _, name := range current {
		if !slices.Contains(old, name) {
			added = append(added, name)
		}
	}
	for _, name := range old {
		if !slices.Contains(current, name) {
			removed = append(removed, name)
		}
	}
	return added, removed
}

func auditValue(value string) any {
	if value == "" {
		return localize.New("audit.website.not_set")
	}
	return value
}

func auditSwitch(enabled bool) localize.Event {
	if enabled {
		return localize.New("audit.website.enabled")
	}
	return localize.New("audit.website.disabled")
}

func auditURL(raw string) any {
	u, err := url.Parse(raw)
	if err != nil {
		return localize.New("audit.website.configured")
	}
	u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
	return auditValue(u.String())
}
