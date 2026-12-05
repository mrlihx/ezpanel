package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/alerts"
	"ezpanel/internal/module/backup"
	"ezpanel/internal/module/certificate"
	"ezpanel/internal/module/cron"
	"ezpanel/internal/module/database"
	"ezpanel/internal/module/docker"
	"ezpanel/internal/module/file"
	"ezpanel/internal/module/security"
	"ezpanel/internal/module/waf"
	"ezpanel/internal/module/website"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Services struct {
	Alerts       *alerts.Module
	Backups      *backup.Module
	Cron         *cron.Module
	Docker       *docker.Module
	Database     *database.Module
	Websites     *website.Module
	Packages     *pkgmgr.Manager
	Security     *security.Module
	WAF          *waf.Module
	Certificates *certificate.Module
	Files        *file.Module
}

const grantPrefix = "plugin.capabilities."

type capabilityGrant struct {
	AllResources        []string          `json:"allResources,omitempty"`
	SiteIDs             []string          `json:"siteIds"`
	ContainerIDs        []string          `json:"containerIds"`
	DatabaseIDs         []string          `json:"databaseIds"`
	CertificateIDs      []string          `json:"certificateIds"`
	ComposeNames        []string          `json:"composeNames"`
	AppIDs              []string          `json:"appIds"`
	Credentials         map[string]string `json:"credentials"`
	ChannelID           string            `json:"channelId"`
	Schedules           map[string]string `json:"schedules"`
	Events              []string          `json:"events"`
	DisabledPermissions []string          `json:"disabledPermissions,omitempty"`
}

func (g capabilityGrant) permissionDisabled(code string) bool {
	return slices.Contains(g.DisabledPermissions, code)
}

func (m *Module) checkPermission(id string, mf Manifest, perm string) error {
	if !slices.Contains(mf.Permissions, perm) {
		return permissionDenied(perm, false)
	}
	grant, err := m.grant(id)
	if err != nil {
		return localize.Error("error.could_not_read_plugin_authorization")
	}
	if grant.permissionDisabled(perm) {
		return permissionDenied(perm, true)
	}
	return nil
}

var eventPermissions = map[string]string{
	"site.backup.finished":         "backups.read",
	"certificate.renewal.finished": "certificates.read",
	"site.project.finished":        "sites.read",
	"compose.task.finished":        "compose.read",
	"database.backup.finished":     "databases.backup",
}

func validateCapabilities(m Manifest, permissions map[string]bool) error {
	for kind, title := range m.ResourceActions {
		if !slices.Contains([]string{"sites", "containers", "databases", "certificates"}, kind) ||
			!permissions[kind+".read"] || strings.TrimSpace(title) == "" || len([]rune(title)) > 64 {
			return localize.Error("error.invalid_resource_menu_type_title_or_read")
		}
	}
	if len(m.CredentialSlots) > 16 || permissions["credentials.read"] != (len(m.CredentialSlots) > 0) {
		return localize.Error("error.credentials_read_permissions_required_by_the_credential")
	}
	slots := map[string]bool{}
	for _, slot := range m.CredentialSlots {
		if !idPattern.MatchString(slot.ID) || strings.TrimSpace(slot.Title) == "" || len([]rune(slot.Title)) > 64 || slots[slot.ID] {
			return localize.Error("error.invalid_or_duplicated_name_of_the_slot")
		}
		slots[slot.ID] = true
	}
	if len(m.Jobs) > 20 || len(m.Jobs) > 0 && !permissions["jobs.run"] {
		return localize.Error("error.timed_tasks_require_jobs_run_permissions_with")
	}
	ids := map[string]bool{}
	webhook := false
	for _, job := range m.Jobs {
		webhook = webhook || job.Webhook
		if !idPattern.MatchString(job.ID) || strings.TrimSpace(job.Title) == "" || len([]rune(job.Title)) > 64 || ids[job.ID] {
			return localize.Error("error.invalid_id_or_title_for_a_time")
		}
		ids[job.ID] = true
		steps := map[string]bool{}
		if len(job.Steps) > 10 {
			return localize.Error("error.workstream_maximum_of_10_steps")
		}
		for _, step := range job.Steps {
			if !idPattern.MatchString(step) || steps[step] {
				return localize.Error("error.invalid_or_repeated_workstream_step_name")
			}
			steps[step] = true
		}
		keys := map[string]bool{}
		if len(job.Params) > 8 {
			return localize.Error("error.a_maximum_of_8_parameters_for_each")
		}
		for _, field := range job.Params {
			if !envPattern.MatchString(field.Key) || keys[field.Key] || field.Secret || field.Type == "password" || len(field.Default) > 512 || strings.ContainsRune(field.Default, 0) {
				return localize.Error("error.task_parameters_are_invalid_provided_through_plugin")
			}
			if err := validateEnvField(field); err != nil {
				return err
			}
			keys[field.Key] = true
		}
	}
	if webhook != permissions["jobs.webhook"] || webhook && !slices.ContainsFunc(m.Env, func(field Env) bool {
		return field.Key == webhookSecretKey && (field.Secret || field.Type == "password") && field.Required && field.Default == ""
	}) {
		return localize.Error("error.webhook_jobs_require_jobs_webhook_permissions_and")
	}
	events := map[string]bool{}
	for _, name := range m.Events {
		permission, ok := eventPermissions[name]
		if !ok || events[name] || !permissions["events.subscribe"] || !permissions[permission] {
			return localize.Error("error.invalid_event_subscription", name)
		}
		events[name] = true
	}
	if m.SiteAction != nil && (!permissions["sites.read"] || strings.TrimSpace(m.SiteAction.Title) == "" || len([]rune(m.SiteAction.Title)) > 64) {
		return localize.Error("error.website_settings_portal_requires_valid_titles_and")
	}
	if m.FileAction != nil && (!permissions["fs.read"] || strings.TrimSpace(m.FileAction.Title) == "" || len([]rune(m.FileAction.Title)) > 64) {
		return localize.Error("error.file_menu_requires_valid_title_and_fs")
	}
	if widget := m.Dashboard; permissions["dashboard.widget"] != (widget != nil) || widget != nil && (strings.TrimSpace(widget.Title) == "" || len([]rune(widget.Title)) > 64) {
		return localize.Error("error.the_overview_card_needs_a_valid_title")
	}
	if provider := m.NotificationProvider; permissions["notifications.provider"] != (provider != nil) || provider != nil && (strings.TrimSpace(provider.Title) == "" || len([]rune(provider.Title)) > 64) {
		return localize.Error("error.notification_channel_requires_valid_title_and_notifications")
	}
	if provider := m.DNSProvider; permissions["acme.dns"] != (provider != nil) || provider != nil && (strings.TrimSpace(provider.Title) == "" || len([]rune(provider.Title)) > 64) {
		return localize.Error("error.dns_authentication_requires_valid_title_and_acme")
	}
	if permissions["services.provide"] != (len(m.Services) > 0) || len(m.Services) > 20 {
		return localize.Error("error.plugin_service_requires_service_provide_privileges_with")
	}
	serviceNames := map[string]bool{}
	for _, name := range m.Services {
		if !idPattern.MatchString(name) || serviceNames[name] {
			return localize.Error("error.plugin_service_name_invalid_or_duplicate")
		}
		serviceNames[name] = true
	}
	if permissions["monitoring.provide"] != (len(m.Checks) > 0) || len(m.Checks) > 20 {
		return localize.Error("error.custom_testing_requires_monitoring_provide_permissions_with")
	}
	checkIDs := map[string]bool{}
	for _, check := range m.Checks {
		if !idPattern.MatchString(check.ID) || strings.TrimSpace(check.Title) == "" || len([]rune(check.Title)) > 64 || checkIDs[check.ID] {
			return localize.Error("error.custom_detection_name_invalid_or_duplicate")
		}
		checkIDs[check.ID] = true
	}
	if permissions["backup.storage"] != (m.BackupProvider != nil) {
		return localize.Error("error.backup_stoppage_permissions_and_backupprovider_must_be")
	}
	if m.BackupProvider != nil {
		return validateBackupProvider(*m.BackupProvider)
	}
	return nil
}

func hasCapabilities(m Manifest) bool {
	return slices.ContainsFunc(resourceScopes, func(scope resourceScope) bool { return scope.declared(m) }) ||
		slices.Contains(m.Permissions, "notifications.send") || len(m.Jobs) > 0 || len(m.Events) > 0 || len(m.CredentialSlots) > 0
}

func (m *Module) grant(id string) (capabilityGrant, error) {
	var out capabilityGrant
	var row store.Setting
	err := m.db.First(&row, "key = ?", grantPrefix+id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal([]byte(row.Value), &out)
}

func (m *Module) capabilities(c *gin.Context) {
	p, ok := m.row(c)
	if !ok {
		return
	}
	var mf Manifest
	grant, err := m.grant(p.ID)
	if err != nil || json.Unmarshal([]byte(p.Manifest), &mf) != nil {
		response.FailEvent(c, response.System, "api.could_not_read_plugin_authorization")
		return
	}
	locale := localize.FromRequest(c.Request)
	mf = mf.presentation(locale)
	scopes := []gin.H{}
	for _, scope := range resourceScopes {
		if !scope.declared(mf) {
			continue
		}
		var declaredPerms, disabledPerms []string
		for _, perm := range scope.Permissions {
			if slices.Contains(mf.Permissions, perm) {
				declaredPerms = append(declaredPerms, perm)
				if grant.permissionDisabled(perm) {
					disabledPerms = append(disabledPerms, perm)
				}
			}
		}
		options, err := m.resourceCatalog(c.Request.Context(), scope.Kind)
		scopes = append(scopes, gin.H{
			"kind":                scope.Kind,
			"label":               locale.Label("plugin.scope."+scope.Kind, scope.Label),
			"options":             options,
			"unavailable":         err != nil,
			"disabled":            len(declaredPerms) > 0 && len(disabledPerms) == len(declaredPerms),
			"disabledPermissions": disabledPerms,
		})
	}
	var channels []alerts.PluginChannel
	if slices.Contains(mf.Permissions, "notifications.send") {
		channels, err = m.services.Alerts.PluginChannels(c.Request.Context())
		if err != nil {
			response.FailEvent(c, response.System, "api.could_not_read_the_notification_channel")
			return
		}
	}
	var rows []store.Task
	if err := m.db.Where("module = ?", "plugin:"+p.ID).Order("started_at DESC").Limit(20).Find(&rows).Error; err != nil {
		response.FailEvent(c, response.System, "api.could_not_read_plugin_task")
		return
	}
	history := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		history = append(history, task.Summary(row, locale))
	}
	deliveries := []eventDelivery{}
	if len(mf.Events) > 0 {
		if err := m.db.Where("plugin_id = ?", p.ID).Order("created_at DESC, id DESC").Limit(20).Find(&deliveries).Error; err != nil {
			response.FailEvent(c, response.System, "api.could_not_read_the_event_delivery_history")
			return
		}
		for i := range deliveries {
			deliveries[i].LastError = locale.Record(deliveries[i].LastError)
		}
	}
	if len(mf.CredentialSlots) > 0 {
		var bindings []credentialBinding
		if err := m.db.Where("plugin_id = ?", p.ID).Find(&bindings).Error; err != nil {
			response.FailEvent(c, response.System, "api.could_not_read_the_plugin_s_credential")
			return
		}
		grant.Credentials = map[string]string{}
		for _, binding := range bindings {
			grant.Credentials[binding.Slot] = binding.CredentialID
		}
	}
	response.OK(c, gin.H{"grant": grant, "scopes": scopes, "channels": channels, "credentialSlots": mf.CredentialSlots,
		"notifications": slices.Contains(mf.Permissions, "notifications.send"), "jobs": mf.Jobs, "events": mf.Events,
		"tasks": history, "deliveries": deliveries, "running": p.Enabled && m.status(p) == "running",
		"disabledPermissions": grant.DisabledPermissions})
}

func (m *Module) saveCapabilities(c *gin.Context) {
	var in capabilityGrant
	if !response.Bind(c, &in) {
		return
	}
	id := c.Param("id")
	release, err := m.tasks.Acquire("plugin:" + id)
	if err != nil {
		response.FailEvent(c, response.Conflict, "api.plugin_busy")
		return
	}
	defer release()
	p, ok := m.row(c)
	if !ok {
		return
	}
	if p.Operation != nil {
		response.FailEvent(c, response.Conflict, "api.plugin_has_unrecovered_operation_records")
		return
	}
	var mf Manifest
	if json.Unmarshal([]byte(p.Manifest), &mf) != nil {
		response.FailEvent(c, response.System, "api.could_not_read_plugin_list")
		return
	}
	existing, err := loadTransitionGrant(m.db, id)
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_read_current_authorization_for_plugin")
		return
	}
	in.DisabledPermissions = slices.Clone(existing.DisabledPermissions)
	if err := m.validateGrant(c, mf, &in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if err := validateGrantPermissions(mf, existing, in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if err := m.saveGrants(id, mf, in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	m.replaceSchedules(id, mf, in)
	response.OK(c, nil)
}

func validateGrantPermissions(mf Manifest, existing, in capabilityGrant) error {
	for _, scope := range resourceScopes {
		var declared, disabled int
		for _, perm := range scope.Permissions {
			if slices.Contains(mf.Permissions, perm) {
				declared++
				if existing.permissionDisabled(perm) {
					disabled++
				}
			}
		}
		if declared > 0 && disabled == declared {
			wasAll := slices.Contains(existing.AllResources, scope.Kind)
			isAll := slices.Contains(in.AllResources, scope.Kind)
			oldIDs := slices.Clone(*existing.resourceIDs(scope.Kind))
			slices.Sort(oldIDs)
			newIDs := *in.resourceIDs(scope.Kind)
			if (isAll || len(newIDs) > 0) && (isAll != wasAll || !slices.Equal(oldIDs, newIDs)) {
				return localize.Error("error.plugin_scope_disabled", scope.Label)
			}
		}
	}
	if existing.permissionDisabled("credentials.read") {
		for slot, credID := range in.Credentials {
			if credID != "" && credID != existing.Credentials[slot] {
				return permissionDenied("credentials.read", true)
			}
		}
	}
	if existing.permissionDisabled("notifications.send") && in.ChannelID != "" && in.ChannelID != existing.ChannelID {
		return permissionDenied("notifications.send", true)
	}
	for _, ev := range in.Events {
		if slices.Contains(existing.Events, ev) {
			continue
		}
		if existing.permissionDisabled("events.subscribe") {
			return permissionDenied("events.subscribe", true)
		}
		if perm := eventPermissions[ev]; perm != "" && existing.permissionDisabled(perm) {
			return permissionDenied(perm, true)
		}
	}
	if existing.permissionDisabled("jobs.run") {
		for jobID, expr := range in.Schedules {
			if expr != "" && expr != existing.Schedules[jobID] {
				return permissionDenied("jobs.run", true)
			}
		}
	}
	return nil
}

func (m *Module) validateGrant(c *gin.Context, mf Manifest, in *capabilityGrant) error {
	slices.Sort(in.AllResources)
	in.AllResources = slices.Compact(in.AllResources)
	for _, kind := range in.AllResources {
		if !slices.ContainsFunc(resourceScopes, func(scope resourceScope) bool {
			return scope.Kind == kind && scope.declared(mf)
		}) {
			return localize.Error("error.undeclared_resource", kind)
		}
	}
	for _, scope := range resourceScopes {
		ids := in.resourceIDs(scope.Kind)
		if slices.Contains(in.AllResources, scope.Kind) {
			*ids = nil
			continue
		}
		if len(*ids) == 0 {
			continue
		}
		if !scope.declared(mf) {
			return localize.Error("error.plugin_scope_undeclared", scope.Label)
		}
		slices.Sort(*ids)
		*ids = slices.Compact(*ids)
		rows, err := m.resourceCatalog(c.Request.Context(), scope.Kind)
		for _, id := range *ids {
			if !slices.ContainsFunc(rows, func(row resource) bool { return row.ID == id }) {
				if err != nil {
					return localize.Error("error.plugin_scope_unavailable", scope.Label)
				}
				return localize.Error("error.plugin_scope_invalid_resource", scope.Label)
			}
		}
	}
	if in.ChannelID != "" {
		if !slices.Contains(mf.Permissions, "notifications.send") {
			return localize.Error("error.plugin_undeclared_notification_permissions")
		}
		channels, err := m.services.Alerts.PluginChannels(c.Request.Context())
		if err != nil || !slices.ContainsFunc(channels, func(ch alerts.PluginChannel) bool { return ch.ID == in.ChannelID }) {
			return localize.Error("error.select_the_channel_of_notification_that_has")
		}
	}
	slices.Sort(in.Events)
	in.Events = slices.Compact(in.Events)
	for _, event := range in.Events {
		if !slices.Contains(mf.Events, event) {
			return localize.Error("error.undeclared_event", event)
		}
	}
	for id, expression := range in.Schedules {
		expression = strings.TrimSpace(expression)
		if expression == "" {
			delete(in.Schedules, id)
			continue
		}
		index := slices.IndexFunc(mf.Jobs, func(job Job) bool { return job.ID == id })
		if index < 0 {
			return localize.Error("error.undeclared_schedule", id)
		}
		if slices.ContainsFunc(mf.Jobs[index].Params, func(field Env) bool { return field.Required && field.Default == "" }) {
			return localize.Error("error.schedule_default_required", id)
		}
		if err := m.services.Cron.ValidatePluginSchedule(expression); err != nil {
			return fmt.Errorf("%s：%w", id, err)
		}
		in.Schedules[id] = expression
	}
	return nil
}

func (m *Module) runJob(c *gin.Context) {
	p, ok := m.row(c)
	if !ok {
		return
	}
	var input struct {
		Params map[string]string
	}
	if c.Request.ContentLength != 0 && !response.Bind(c, &input) {
		return
	}
	id, err := m.submitJob(p.ID, c.Param("job"), auth.Current(c).User.Username, m.auth.ClientIP(c), "", "manual", input.Params)
	if err != nil {
		response.FailError(c, response.Conflict, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}

func (m *Module) siteActions(c *gin.Context) {
	var rows []store.Plugin
	if m.db.Where("enabled = ?", true).Find(&rows).Error != nil {
		response.FailEvent(c, response.System, "api.could_not_read_plugin_entry")
		return
	}
	out := []gin.H{}
	for _, p := range rows {
		var mf Manifest
		if m.status(p) != "running" || json.Unmarshal([]byte(p.Manifest), &mf) != nil || mf.SiteAction == nil {
			continue
		}
		grant, err := m.grant(p.ID)
		if err == nil && !grant.permissionDisabled("sites.read") && grant.allowsResource("sites", c.Param("site")) {
			out = append(out, gin.H{"pluginId": p.ID, "title": mf.presentation(localize.FromRequest(c.Request)).SiteAction.Title, "version": p.Version, "embed": mf.SiteAction.Embed})
		}
	}
	response.OK(c, out)
}
