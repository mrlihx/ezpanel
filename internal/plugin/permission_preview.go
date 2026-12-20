package plugin

import (
	"ezpanel/internal/localize"
	"maps"
	"slices"
	"sort"
)

const (
	highRisk  = "high"
	attention = "attention"
)

type permissionInfo struct {
	Label string `json:"label"`
	Scope string `json:"scope"`
	Risk  string `json:"risk,omitempty"`
}

// 清单校验和安装提示共用此表，新增权限时同时写明用途和范围。
var pluginPermissions = map[string]permissionInfo{
	"exec.run":                {Risk: highRisk},
	"fs.read":                 {Risk: attention},
	"fs.write":                {Risk: highRisk},
	"sysinfo.read":            {Risk: ""},
	"sites.read":              {Risk: ""},
	"sites.logs.read":         {Risk: ""},
	"sites.restart":           {Risk: ""},
	"sites.control":           {Risk: ""},
	"containers.read":         {Risk: ""},
	"containers.logs.read":    {Risk: ""},
	"containers.metrics.read": {Risk: ""},
	"containers.control":      {Risk: ""},
	"databases.read":          {Risk: ""},
	"databases.backup":        {Risk: ""},
	"databases.restore":       {Risk: highRisk},
	"certificates.read":       {Risk: ""},
	"certificates.bind":       {Risk: ""},
	"certificates.renew":      {Risk: ""},
	"backups.read":            {Risk: ""},
	"backups.create":          {Risk: ""},
	"backups.verify":          {Risk: ""},
	"backups.restore":         {Risk: highRisk},
	"backup.storage":          {Risk: highRisk},
	"notifications.send":      {Risk: ""},
	"notifications.provider":  {Risk: ""},
	"jobs.run":                {Risk: ""},
	"jobs.webhook":            {Risk: ""},
	"events.subscribe":        {Risk: ""},
	"dashboard.widget":        {Risk: ""},
	"services.call":           {Risk: ""},
	"services.provide":        {Risk: ""},
	"compose.read":            {Risk: ""},
	"compose.deploy":          {Risk: attention},
	"deployment.hooks":        {Risk: attention},
	"monitoring.read":         {Risk: ""},
	"monitoring.provide":      {Risk: ""},
	"apps.read":               {Risk: ""},
	"apps.control":            {Risk: ""},
	"security.read":           {Risk: ""},
	"hardening.scan":          {Risk: ""},
	"audit.read":              {Risk: ""},
	"acme.dns":                {Risk: ""},
	"credentials.read":        {Risk: highRisk},
}

func validPermission(code string) bool {
	_, ok := pluginPermissions[code]
	return ok
}

func permissionDenied(code string, disabledByAdmin bool) error {
	var label any = code
	if validPermission(code) {
		label = localize.New("plugin.permission." + code + ".label")
	}
	if disabledByAdmin {
		return localize.Error("plugin.permission.disabled", label, code)
	}
	return localize.Error("plugin.permission.undeclared", label, code)
}

func defaultDisabledPermissions(m Manifest) []string {
	var disabled []string
	for _, code := range m.Permissions {
		if spec, ok := pluginPermissions[code]; ok && spec.Risk == highRisk {
			disabled = append(disabled, code)
		}
	}
	sort.Strings(disabled)
	return slices.Compact(disabled)
}

type previewPermission struct {
	Code    string `json:"code"`
	Enabled *bool  `json:"enabled,omitempty"`
	permissionInfo
}

type previewCapability struct {
	Label string   `json:"label"`
	Items []string `json:"items"`
}

type permissionPreview struct {
	Permissions  []previewPermission `json:"permissions"`
	Capabilities []previewCapability `json:"capabilities"`
	RuntimeRisks []permissionInfo    `json:"runtimeRisks"`
}

func previewManifest(m Manifest) permissionPreview {
	return previewManifestWithDisabled(m, nil, false)
}

func previewManifestWithDisabled(m Manifest, disabled []string, includeEnabled bool) permissionPreview {
	preview := permissionPreview{
		Permissions:  make([]previewPermission, 0, len(m.Permissions)),
		Capabilities: []previewCapability{}, RuntimeRisks: []permissionInfo{},
	}
	for _, code := range m.Permissions {
		spec, ok := pluginPermissions[code]
		if !ok {
			spec = permissionInfo{code, "plugin.permission.unknown_scope", attention}
		}
		item := previewPermission{Code: code, permissionInfo: spec}
		if includeEnabled {
			enabled := !slices.Contains(disabled, code)
			item.Enabled = &enabled
		}
		preview.Permissions = append(preview.Permissions, item)
	}
	add := func(label string, items ...string) {
		if len(items) > 0 {
			preview.Capabilities = append(preview.Capabilities, previewCapability{label, items})
		}
	}
	if m.Menu != nil {
		items := []string{m.Menu.Title}
		for _, child := range m.Menu.Children {
			items = append(items, m.Menu.Title+" / "+child.Title)
		}
		add("plugin.capability.side_menu", items...)
	}
	if m.FileAction != nil {
		add("plugin.capability.file_menu", m.FileAction.Title)
	}
	if m.SiteAction != nil {
		add("plugin.capability.website_setup_entry", m.SiteAction.Title)
	}
	for _, group := range []struct{ key, title string }{{"sites", "plugin.capability.website_operations"}, {"containers", "plugin.capability.container_operations"}, {"databases", "plugin.capability.database_operations"}, {"certificates", "plugin.capability.certificate_operation"}} {
		if title := m.ResourceActions[group.key]; title != "" {
			add(group.title, title)
		}
	}
	for _, entry := range []struct {
		label string
		value *ExtensionTitle
	}{
		{"plugin.capability.overview_portal", m.Dashboard}, {"plugin.capability.channel_of_notification", m.NotificationProvider}, {"plugin.capability.single_sign_on_provider", m.SSOProvider},
	} {
		if entry.value != nil {
			add(entry.label, entry.value.Title)
		}
	}
	if m.DNSProvider != nil {
		add("plugin.capability.acme_dns_authentication_channel", m.DNSProvider.Title)
	}
	if m.BackupProvider != nil {
		add("plugin.capability.backup_storage_channel", m.BackupProvider.Name)
	}
	if m.SSOProvider != nil {
		preview.RuntimeRisks = append(preview.RuntimeRisks, permissionInfo{"plugin.risk.provide_a_single_sign_on_provider", "plugin.risk.when_the_manager_selects_the_channel_the", highRisk})
	}
	jobs := make([]string, 0, len(m.Jobs))
	for _, job := range m.Jobs {
		label := job.Title
		if job.Webhook {
			label = localize.Encode(localize.New("plugin.capability.webhook_suffix", label))
		}
		jobs = append(jobs, label)
	}
	add("plugin.capability.plugin_tasks", jobs...)
	add("plugin.capability.subscriptions", m.Events...)
	add("plugin.capability.external_plugin_services", m.Services...)
	if slices.Contains(m.Permissions, "deployment.hooks") {
		add("plugin.capability.deployment_of_hooks", localize.Encode(localize.New("plugin.capability.compose_hook_item")))
	}
	checks := make([]string, 0, len(m.Checks))
	for _, check := range m.Checks {
		checks = append(checks, check.Title)
	}
	add("plugin.capability.surveillance_and_inspection", checks...)
	credentials := make([]string, 0, len(m.CredentialSlots))
	for _, slot := range m.CredentialSlots {
		credentials = append(credentials, slot.Title)
	}
	add("plugin.capability.compressable_evidence", credentials...)
	dependencies := make([]string, 0, len(m.Dependencies))
	for _, id := range slices.Sorted(maps.Keys(m.Dependencies)) {
		dependencies = append(dependencies, id+" ≥ "+m.Dependencies[id])
	}
	add("plugin.capability.reliance_plugins", dependencies...)

	if m.UIMode == "legacy" {
		preview.RuntimeRisks = append(preview.RuntimeRisks, permissionInfo{"plugin.risk.front_end_parent_mode", "plugin.risk.closes_the_front_end_and_the_plugin", attention})
	}
	if m.Type == "process" {
		if m.Sandbox == nil {
			preview.RuntimeRisks = append(preview.RuntimeRisks, permissionInfo{"plugin.risk.backend_compatibility_mode", "plugin.risk.compatibility_processes_can_access_the_resources_to", attention})
		} else if m.Sandbox.Network == "outbound" {
			preview.RuntimeRisks = append(preview.RuntimeRisks, permissionInfo{"plugin.risk.allow_outstation_network", "plugin.risk.the_plugin_process_connects_external_services_and", attention})
		}
	}
	return preview
}
