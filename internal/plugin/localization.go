package plugin

import (
	"maps"
	"slices"
	"strings"

	"ezpanel/internal/localize"

	"gopkg.in/yaml.v3"
)

// 翻译仅覆盖清单中用于显示的文字。标识、路径、权限和配置值沿用原清单。
func (m Manifest) presentation(locale localize.Locale) Manifest {
	dictionary := m.Translations[locale]
	m.Translations = nil
	if len(dictionary) == 0 {
		return m
	}
	translate := func(code, source string) string {
		if value := dictionary[code]; value != "" {
			return value
		}
		// 兼容旧版插件按原文发布的语言包。

		if value := dictionary[source]; value != "" {
			return value
		}
		return source
	}
	optionLabels := func(code string, options []string) map[string]string {
		labels := make(map[string]string)
		for _, value := range options {
			if label := translate(code+"."+value, value); label != value {
				labels[value] = label
			}
		}
		return labels
	}
	fields := func(prefix string, in []Env) []Env {
		out := slices.Clone(in)
		for i := range out {
			code := prefix + "." + out[i].Key
			out[i].Label = translate(code+".label", out[i].Label)
			out[i].Help = translate(code+".help", out[i].Help)
			out[i].OptionLabels = optionLabels(code+".options", out[i].Options)
		}
		return out
	}

	m.Name = translate("name", m.Name)
	m.Description = translate("description", m.Description)
	m.Env = fields("env", m.Env)
	if m.Menu != nil {
		menu := *m.Menu
		menu.Title = translate("menu.title", menu.Title)
		menu.Children = slices.Clone(menu.Children)
		for i := range menu.Children {
			menu.Children[i].Title = translate("menu.children."+menu.Children[i].Path+".title", menu.Children[i].Title)
		}
		m.Menu = &menu
	}
	if m.SiteAction != nil {
		action := *m.SiteAction
		action.Title = translate("siteAction.title", action.Title)
		m.SiteAction = &action
	}
	if m.FileAction != nil {
		action := *m.FileAction
		action.Title = translate("fileAction.title", action.Title)
		m.FileAction = &action
	}
	if m.DNSProvider != nil {
		provider := *m.DNSProvider
		provider.Title = translate("dnsProvider.title", provider.Title)
		provider.Description = translate("dnsProvider.description", provider.Description)
		m.DNSProvider = &provider
	}
	for _, extension := range []struct {
		key   string
		title **ExtensionTitle
	}{{"dashboard", &m.Dashboard}, {"notificationProvider", &m.NotificationProvider}, {"ssoProvider", &m.SSOProvider}} {
		if *extension.title != nil {
			title := **extension.title
			title.Title = translate(extension.key+".title", title.Title)
			*extension.title = &title
		}
	}
	m.Jobs = slices.Clone(m.Jobs)
	for i := range m.Jobs {
		code := "jobs." + m.Jobs[i].ID
		m.Jobs[i].Title = translate(code+".title", m.Jobs[i].Title)
		m.Jobs[i].Params = fields(code+".params", m.Jobs[i].Params)
	}
	m.Checks = slices.Clone(m.Checks)
	for i := range m.Checks {
		m.Checks[i].Title = translate("checks."+m.Checks[i].ID+".title", m.Checks[i].Title)
	}
	m.CredentialSlots = slices.Clone(m.CredentialSlots)
	for i := range m.CredentialSlots {
		m.CredentialSlots[i].Title = translate("credentialSlots."+m.CredentialSlots[i].ID+".title", m.CredentialSlots[i].Title)
	}
	m.ResourceActions = maps.Clone(m.ResourceActions)
	for key, title := range m.ResourceActions {
		m.ResourceActions[key] = translate("resourceActions."+key, title)
	}
	if m.BackupProvider != nil {
		provider := *m.BackupProvider
		provider.Name = translate("backupProvider.name", provider.Name)
		provider.Fields = slices.Clone(provider.Fields)
		for i := range provider.Fields {
			code := "backupProvider.fields." + provider.Fields[i].Key
			provider.Fields[i].Label = translate(code+".label", provider.Fields[i].Label)
			provider.Fields[i].OptionLabels = optionLabels(code+".options", provider.Fields[i].Options)
		}
		m.BackupProvider = &provider
	}
	return m
}

func validateTranslations(node *yaml.Node) error {
	for i := 0; i < len(node.Content); i += 2 {
		key, values := node.Content[i], node.Content[i+1]
		locale := localize.Locale(key.Value)
		if key.Tag != "!!str" || locale != localize.Chinese && locale != localize.English || values.Kind != yaml.MappingNode {
			return localize.Error("error.plugin_translations_must_use_en_or_zh")
		}
		for _, value := range values.Content {
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" || strings.TrimSpace(value.Value) == "" {
				return localize.Error("error.translation_keys_and_values_must_be_non")
			}
		}
	}
	return nil
}

func (p permissionPreview) presentation(locale localize.Locale) permissionPreview {
	for i := range p.Permissions {
		code := "plugin.permission." + p.Permissions[i].Code
		p.Permissions[i].Label = locale.Label(code+".label", p.Permissions[i].Label)
		p.Permissions[i].Scope = locale.Label(code+".scope", locale.Label(p.Permissions[i].Scope, p.Permissions[i].Scope))
	}
	for i := range p.Capabilities {
		p.Capabilities[i].Label = locale.Label(p.Capabilities[i].Label, p.Capabilities[i].Label)
		for j, item := range p.Capabilities[i].Items {
			p.Capabilities[i].Items[j] = locale.Record(item)
		}
	}
	for i := range p.RuntimeRisks {
		p.RuntimeRisks[i].Label = locale.Label(p.RuntimeRisks[i].Label, p.RuntimeRisks[i].Label)
		p.RuntimeRisks[i].Scope = locale.Label(p.RuntimeRisks[i].Scope, p.RuntimeRisks[i].Scope)
	}
	return p
}
