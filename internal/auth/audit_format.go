package auth

import (
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"strings"

	"github.com/gin-gonic/gin"
)

// classifyAudit 根据路由和动作选审计事件，资源名称作为参数。
// Returns skip=true when the route should not be recorded in operation logs.
func classifyAudit(c *gin.Context, module, method, action, name string) (auditModule, target string, skip bool) {
	path := c.FullPath()
	auditModule = module

	// 1. 计划任务：只记录 新增、修改、删除、执行
	if module == "cron" {
		switch {
		case method == "POST" && (path == "/api/crons" || path == "/api/crons/"):
			return "cron", withBracket("audit.add_planned_tasks", name), false
		case method == "PUT" && path == "/api/crons/:id":
			return "cron", withBracket("audit.modify_planned_tasks", firstNonEmpty(name, c.Param("id"))), false
		case method == "DELETE" && path == "/api/crons/:id":
			return "cron", withBracket("audit.delete_scheduled_tasks", firstNonEmpty(name, c.Param("id"))), false
		case method == "POST" && path == "/api/crons/:id/run":
			return "cron", withBracket("audit.implementation_of_the_plan_s_mandate", firstNonEmpty(name, c.Param("id"))), false
		default:
			return "cron", "", true
		}
	}

	// 2. 应用配置：将所有应用的设置、性能调整、端口、远程访问、扩展等归类为 app_config
	if isAppConfigRoute(module, path) {
		auditModule = "app_config"
		return auditModule, formatAppConfigTarget(c, method, path, name), false
	}

	// 3. 应用管理
	if module == "software" {
		appName := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.HasSuffix(path, "/install"):
			return "software", withBracket("audit.install_application", appName), false
		case strings.HasSuffix(path, "/uninstall"):
			return "software", withBracket("audit.uninstall_app", appName), false
		case strings.HasSuffix(path, "/update"):
			return "software", withBracket("audit.update_application", appName), false
		case strings.HasSuffix(path, "/service") || strings.Contains(path, "/instances/:instance/action"):
			return "software", withBracket("audit.control_application_services", appName), false
		case strings.HasSuffix(path, "/check-updates"):
			return "software", localize.Encode(localize.New("audit.check_for_application_updates")), false
		default:
			return "software", withBracket(defaultAuditCode(method, "audit.create_application", "audit.edit_application", "audit.delete_application", "audit.manage_application"), appName), false
		}
	}

	// 4. 网站管理
	if module == "website" {
		site := firstNonEmpty(name, c.Param("id"))
		if strings.HasPrefix(action, "audit.website.") {
			return "website", withBracket(action, site), false
		}
		switch {
		case method == "POST" && path == "/api/websites":
			return "website", withBracket("audit.create_a_website", site), false
		case method == "DELETE" && path == "/api/websites/:id":
			return "website", withBracket("audit.delete_website", site), false
		case method == "PUT" && path == "/api/websites/:id":
			return "website", withBracket("audit.modify_web_foundation_settings", site), false
		case strings.HasSuffix(path, "/remark"):
			return "website", withBracket("audit.modify_the_site_note", site), false
		case strings.HasSuffix(path, "/enable"):
			return "website", withBracket("audit.enable_website", site), false
		case strings.HasSuffix(path, "/disable"):
			return "website", withBracket("audit.disable_site", site), false
		case strings.HasSuffix(path, "/start"):
			return "website", withBracket("audit.launch_the_website", site), false
		case strings.HasSuffix(path, "/stop"):
			return "website", withBracket("audit.stop_website", site), false
		case strings.HasSuffix(path, "/restart"):
			return "website", withBracket("audit.restart_website", site), false
		case strings.HasSuffix(path, "/runtime-restart"):
			return "website", withBracket("audit.restart_the_project_runtime", site), false
		case strings.HasSuffix(path, "/runtime-registry"):
			return "website", withBracket("audit.modify_project_mirror_source_configuration", site), false
		case strings.HasSuffix(path, "/python-packages"):
			return "website", withBracket("audit.manage_python_dependent_packages", site), false
		case strings.HasSuffix(path, "/node-packages"):
			return "website", withBracket("audit.manage_node_js_relying_packages", site), false
		case strings.HasSuffix(path, "/ssl") && method == "DELETE":
			return "website", withBracket("audit.close_website_ssl", site), false
		case strings.HasSuffix(path, "/ssl/check"):
			return "website", withBracket("audit.test_website_ssl_certificates", site), false
		case strings.Contains(path, "/ssl/bindings"):
			return "website", withBracket(defaultAuditCode(method, "audit.create_site_tls_certificate_binding", "audit.edit_site_tls_certificate_binding", "audit.delete_site_tls_certificate_binding", "audit.manage_site_tls_certificate_binding"), site), false
		case strings.HasSuffix(path, "/ssl") || strings.Contains(path, "/ssl/"):
			return "website", withBracket("audit.configure_website_ssl", site), false
		case strings.HasSuffix(path, "/rewrite"):
			return "website", withBracket("audit.change_the_website_s_pseudo_static_rule", site), false
		case strings.HasSuffix(path, "/redirect"):
			return "website", withBracket("audit.change_website_re_direction_rules", site), false
		case strings.HasSuffix(path, "/extras"):
			return "website", withBracket("audit.modify_website_advanced_and_maintenance_settings", site), false
		case strings.HasSuffix(path, "/traffic-limit"):
			return "website", withBracket("audit.website_traffic_limit", site), false
		case strings.HasSuffix(path, "/hotlink"):
			return "website", withBracket("audit.website_hotlink", site), false
		case strings.HasSuffix(path, "/run-directory"):
			return "website", withBracket("audit.website_run_directory", site), false
		case strings.HasSuffix(path, "/maintenance"):
			return "website", withBracket("audit.website_maintenance", site), false
		case strings.HasSuffix(path, "/fix-permissions"):
			return "website", withBracket("audit.fix_site_directory_privileges", site), false
		case strings.HasSuffix(path, "/logs") && method == "DELETE":
			return "website", withBracket("audit.empty_website_log", site), false
		case strings.HasSuffix(path, "/clone"):
			return "website", withBracket("audit.cloning_website", site), false
		case strings.Contains(path, "/snapshots") && strings.HasSuffix(path, "/restore"):
			return "website", withBracket("audit.restore_the_configuration_snapshot", site), false
		case strings.Contains(path, "/snapshots"):
			return "website", withBracket("audit.create_a_website_configuration_snapshot", site), false
		case strings.Contains(path, "/advanced/pages"):
			return "website", withBracket("audit.modify_the_website_default_page_configuration", firstNonEmpty(name, c.Param("kind"))), false
		case strings.HasSuffix(path, "/advanced/default-site"):
			return "website", localize.Encode(localize.New("audit.modify_default_site_configuration")), false
		case strings.HasSuffix(path, "/advanced/tls"):
			return "website", localize.Encode(localize.New("audit.modify_global_tls_protocol_settings")), false
		case strings.HasSuffix(path, "/nginx/reload"):
			return "website", localize.Encode(localize.New("audit.reload_openresty_nginx_configuration")), false
		case strings.HasSuffix(path, "/columns"):
			return "website", localize.Encode(localize.New("audit.saves_the_list_of_web_sites_display")), false
		case strings.HasSuffix(path, "/proxy") || strings.Contains(path, "/proxy/"):
			return "website", withBracket("audit.modify_website_reverse_agent", site), false
		case strings.HasSuffix(path, "/php"):
			return "website", withBracket("audit.switch_website_php_version", site), false
		case strings.HasSuffix(path, "/waf"):
			return "waf", withBracket("audit.modify_site_waf_configuration", site), false
		default:
			if !isHTTPMethod(action) && action != "" && name != "" {
				return "website", withBracket(action, name), false
			}
			return "website", withBracket(defaultAuditCode(method, "audit.create_site_configuration", "audit.edit_site_configuration", "audit.delete_site_configuration", "audit.manage_site_configuration"), site), false
		}
	}

	// 5. 数据库管理
	if module == "database" {
		dbName := firstNonEmpty(name, c.Param("name"), c.Param("table"), c.Param("database"), c.Param("id"), c.Param("instance"))
		switch {
		case strings.Contains(path, "/replication/pair/create"):
			return "database", withBracket("audit.create_mysql_replication_pair", firstNonEmpty(name, c.Param("instance"), "default")), false
		case strings.Contains(path, "/replication/pair/connect-sibling"):
			return "database", withBracket("audit.connect_mysql_sibling_replication", firstNonEmpty(name, c.Param("instance"), "default")), false
		case strings.Contains(path, "/replication/pair/inspect"):
			return "database", localize.Encode(localize.New("audit.inspect_mysql_replication_pair")), false
		case strings.Contains(path, "/replication/pair/apply"):
			return "database", withBracket("audit.apply_mysql_replication_pair", firstNonEmpty(name, c.Param("instance"), "default")), false
		case strings.Contains(path, "/replication/pair/") && method == "DELETE":
			return "database", withBracket("audit.delete_mysql_replication_pair", firstNonEmpty(name, c.Param("pairId"), "default")), false
		case strings.Contains(path, "/replication/config"):
			return "database", withBracket("audit.configure_mysql_replication", firstNonEmpty(c.Param("instance"), "default")), false
		case strings.Contains(path, "/replication/users") && method == "POST":
			return "database", withBracket("audit.create_mysql_replication_user", dbName), false
		case strings.Contains(path, "/replication/users") && method == "DELETE":
			return "database", withBracket("audit.delete_mysql_replication_user", dbName), false
		case strings.Contains(path, "/replication/source/test"):
			return "database", localize.Encode(localize.New("audit.test_mysql_replication_connection")), false
		case strings.Contains(path, "/replication/source"):
			return "database", withBracket("audit.configure_mysql_replication_source", firstNonEmpty(name, c.Param("instance"), "default")), false
		case strings.Contains(path, "/replication/action"):
			return "database", withBracket("audit.control_mysql_replication", firstNonEmpty(name, c.Param("instance"), "default")), false
		case strings.Contains(path, "/replication/tls/init"):
			return "database", withBracket("audit.init_mysql_replication_tls", firstNonEmpty(c.Param("instance"), "default")), false
		case strings.Contains(path, "/sessions/") && strings.HasSuffix(path, "/kill"):
			return "database", withBracket("audit.aborting_the_database_session", firstNonEmpty(c.Param("pid"), dbName)), false
		case strings.HasSuffix(path, "/backup-tables"):
			return "database", withBracket("audit.backup_database_by_table", dbName), false
		case strings.HasSuffix(path, "/trash/empty"):
			return "database", localize.Encode(localize.New("audit.empty_database_trash")), false
		case strings.Contains(path, "/trash/") && strings.HasSuffix(path, "/restore"):
			return "database", withBracket("audit.restore_database_from_trash", dbName), false
		case strings.Contains(path, "/trash/") && method == "DELETE":
			return "database", withBracket("audit.permanently_delete_the_database_from_trash", dbName), false
		case strings.Contains(path, "/sqlite/files") && strings.Contains(path, "/backups"):
			if method == "POST" && strings.HasSuffix(path, "/restore") {
				return "database", withBracket("audit.restore_sqlite_backup", c.Param("filename")), false
			}
			if method == "DELETE" {
				return "database", withBracket("audit.remove_sqlite_backup", c.Param("filename")), false
			}
			return "database", withBracket("audit.backup_sqlite_database", dbName), false
		case strings.Contains(path, "/sqlite/files") && strings.HasSuffix(path, "/rows"):
			return "database", withBracket(defaultAuditCode(method, "audit.create_sqlite_row", "audit.edit_sqlite_row", "audit.delete_sqlite_row", "audit.manage_sqlite_row"), c.Param("table")), false
		case strings.Contains(path, "/sqlite/files") && strings.HasSuffix(path, "/query"):
			return "database", localize.Encode(localize.New("audit.execute_sqlite_sql_query")), false
		case path == "/api/db/sqlite/files" && method == "POST":
			return "database", withBracket("audit.add_sqlite_database", dbName), false
		case path == "/api/db/sqlite/files/:id" && method == "DELETE":
			return "database", withBracket("audit.remove_sqlite_database", dbName), false
		case strings.HasSuffix(path, "/backups/batch"):
			return "database", localize.Encode(localize.New("audit.batch_backup_database")), false
		case strings.Contains(path, "/backups") && strings.HasSuffix(path, "/restore"):
			return "database", withBracket("audit.restore_database_backup", dbName), false
		case strings.Contains(path, "/backups"):
			if method == "DELETE" {
				return "database", withBracket("audit.remove_database_backup", firstNonEmpty(c.Param("filename"), dbName)), false
			}
			return "database", withBracket("audit.backup_database", dbName), false
		case strings.HasSuffix(path, "/password/reveal") || strings.HasSuffix(path, "/root-password/reveal"):
			return "database", "", true
		case strings.HasSuffix(path, "/root-password/reset"):
			return "database", withBracket("audit.reset_database_root_password", dbName), false
		case strings.Contains(path, "/root-password"):
			return "database", withBracket("audit.modify_database_root_password", dbName), false
		case strings.Contains(path, "/password"):
			return "database", withBracket("audit.modify_database_password", dbName), false
		case strings.HasSuffix(path, "/metadata") || strings.HasSuffix(path, "/remark"):
			return "database", withBracket("audit.modify_database_remarks", dbName), false
		case strings.HasSuffix(path, "/access"):
			return "database", withBracket("audit.modify_database_access_rights", dbName), false
		case strings.HasSuffix(path, "/query"):
			return "database", withBracket("audit.execute_sql_query", dbName), false
		case strings.HasSuffix(path, "/databases/batch"):
			return "database", localize.Encode(localize.New("audit.batch_operating_database")), false
		case strings.HasSuffix(path, "/databases") && method == "POST":
			return "database", withBracket("audit.new_database", dbName), false
		case (strings.HasSuffix(path, "/databases/:name") || strings.HasSuffix(path, "/databases/:database")) && method == "DELETE":
			return "database", withBracket("audit.delete_database", dbName), false
		case strings.HasSuffix(path, "/users") && method == "POST":
			return "database", withBracket("audit.new_database_user", dbName), false
		case strings.HasSuffix(path, "/users") && method == "DELETE":
			return "database", withBracket("audit.delete_database_user", dbName), false
		case strings.HasSuffix(path, "/import/run") || strings.HasSuffix(path, "/run"):
			return "database", withBracket("audit.import_database_file", dbName), false
		case strings.HasSuffix(path, "/servers/test"):
			return "database", localize.Encode(localize.New("audit.test_remote_database_connection")), false
		case strings.HasSuffix(path, "/columns"):
			return "database", localize.Encode(localize.New("audit.save_database_list_display_column")), false
		case strings.Contains(path, "/servers"):
			return "database", withBracket(defaultAuditCode(method, "audit.create_remote_database_configuration", "audit.edit_remote_database_configuration", "audit.delete_remote_database_configuration", "audit.manage_remote_database_configuration"), dbName), false
		default:
			if !isHTTPMethod(action) && action != "" && name != "" {
				return "database", withBracket(action, name), false
			}
			return "database", withBracket(defaultAuditCode(method, "audit.create_database", "audit.edit_database", "audit.delete_database", "audit.manage_database"), dbName), false
		}
	}

	// 6. 文件管理
	if module == "file" {
		switch {
		case strings.HasSuffix(path, "/workspace") ||
			strings.HasSuffix(path, "/size") ||
			strings.HasSuffix(path, "/transfer/preview") ||
			strings.HasSuffix(path, "/diff"):
			return "file", "", true
		case strings.HasSuffix(path, "/create"):
			return "file", withBracket("audit.new_file_directory", name), false
		case strings.HasSuffix(path, "/content"):
			return "file", withBracket("audit.edit_save_file", name), false
		case strings.HasSuffix(path, "/rename"):
			return "file", withBracket("audit.rename_file", name), false
		case strings.HasSuffix(path, "/move"):
			return "file", withBracket("audit.move_file", name), false
		case strings.HasSuffix(path, "/copy"):
			return "file", withBracket("audit.copy_file", name), false
		case strings.HasSuffix(path, "/delete") || strings.Contains(path, "/trash"):
			return "file", withBracket("audit.delete_cleansing_files", name), false
		case strings.HasSuffix(path, "/compress"):
			return "file", withBracket("audit.compress_file", name), false
		case strings.HasSuffix(path, "/extract"):
			return "file", withBracket("audit.depression_file", name), false
		case strings.HasSuffix(path, "/chmod") || strings.HasSuffix(path, "/chown") || strings.Contains(path, "/permissions"):
			return "file", withBracket("audit.modify_file_permissions", name), false
		case strings.HasSuffix(path, "/remark"):
			return "file", withBracket("audit.modify_document_remarks", name), false
		case strings.Contains(path, "/upload"):
			return "file", withBracket("audit.upload_file", name), false
		case strings.HasSuffix(path, "/download"):
			return "file", withBracket("audit.download_file", name), false
		default:
			return "file", withBracket(defaultAuditCode(method, "audit.create_file", "audit.edit_file", "audit.delete_file", "audit.manage_file"), name), false
		}
	}

	// 7. 面板设置
	if module == "settings" {
		switch {
		case strings.HasSuffix(path, "/basic"):
			return "settings", localize.Encode(localize.New("audit.modify_panel_foundation_settings")), false
		case strings.HasSuffix(path, "/menus"):
			return "settings", localize.Encode(localize.New("audit.change_panel_menu_settings")), false
		case strings.HasSuffix(path, "/account"):
			return "settings", localize.Encode(localize.New("audit.change_panel_account_and_security_settings")), false
		case strings.HasSuffix(path, "/network"):
			return "settings", localize.Encode(localize.New("audit.modify_panel_network_and_port_settings")), false
		case strings.HasSuffix(path, "/terminal"):
			return "settings", localize.Encode(localize.New("audit.change_panel_terminal_settings")), false
		case strings.HasSuffix(path, "/navigation"):
			return "settings", localize.Encode(localize.New("audit.modify_panel_navigation_settings")), false
		case strings.Contains(path, "/security"):
			return "settings", localize.Encode(localize.New("audit.modify_panel_security_settings")), false
		default:
			if !isHTTPMethod(action) && action != "" {
				return "settings", withBracket(action, name), false
			}
			return "settings", withBracket("audit.modify_panel_settings", name), false
		}
	}

	// 7.5 认证 / 用户 / API 令牌管理
	if module == "auth" {
		targetID := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.Contains(path, "/users") && method == "POST":
			return "auth", withBracket("audit.add_panel_user", targetID), false
		case strings.Contains(path, "/users") && strings.HasSuffix(path, "/status"):
			return "auth", withBracket("audit.modify_user_status", targetID), false
		case strings.Contains(path, "/users") && strings.HasSuffix(path, "/password"):
			if action == "audit.edit_panel_user" {
				return "auth", withBracket(action, targetID), false
			}
			return "auth", withBracket("audit.reset_user_password", targetID), false
		case strings.Contains(path, "/users") && strings.HasSuffix(path, "/permissions"):
			return "auth", withBracket("audit.modify_user_module_privileges", targetID), false
		case strings.Contains(path, "/users") && method == "DELETE":
			return "auth", withBracket("audit.remove_panel_user", targetID), false
		case strings.Contains(path, "/tokens") && method == "POST":
			return "auth", withBracket("audit.create_api_access_tokens", targetID), false
		case strings.Contains(path, "/tokens") && method == "DELETE":
			return "auth", withBracket("audit.undo_api_access_tokens", targetID), false
		case strings.HasSuffix(path, "/totp/setup"):
			return "auth", localize.Encode(localize.New("audit.initialization_of_dual_factor_authentication_2fa")), false
		case strings.HasSuffix(path, "/totp/enable"):
			return "auth", localize.Encode(localize.New("audit.enable_dual_factor_authentication_2fa")), false
		case strings.HasSuffix(path, "/totp/disable"):
			return "auth", localize.Encode(localize.New("audit.close_double_factor_authentication_2fa")), false
		case strings.Contains(path, "/sso/config"):
			return "auth", localize.Encode(localize.New("audit.edit_single_sign_on_settings")), false
		case strings.HasSuffix(path, "/login-alert"):
			return "auth", localize.Encode(localize.New("audit.auth.login_alert")), false
		case strings.HasSuffix(path, "/password"):
			return "auth", localize.Encode(localize.New("audit.change_current_account_password")), false
		default:
			if !isHTTPMethod(action) && action != "" {
				return "auth", withBracket(action, targetID), false
			}
			return "auth", withBracket(defaultAuditCode(method, "audit.create_account_security_settings", "audit.edit_account_security_settings", "audit.delete_account_security_settings", "audit.manage_account_security_settings"), targetID), false
		}
	}

	// 8. WAF
	if module == "waf" {
		targetID := firstNonEmpty(name, c.Param("id"), c.Param("kind"))
		switch {
		case strings.HasSuffix(path, "/config/reset"):
			return "waf", localize.Encode(localize.New("audit.reset_waf_global_configuration")), false
		case strings.HasSuffix(path, "/config/import"):
			return "waf", localize.Encode(localize.New("audit.import_waf_configuration")), false
		case strings.HasSuffix(path, "/config"):
			return "waf", localize.Encode(localize.New("audit.modify_waf_global_configuration")), false
		case strings.Contains(path, "/lists/") && strings.HasSuffix(path, "/import"):
			return "waf", withBracket("audit.import_waf_list", targetID), false
		case strings.Contains(path, "/lists/") && method == "DELETE":
			return "waf", withBracket("audit.clear_waf_list", targetID), false
		case strings.Contains(path, "/lists/"):
			return "waf", withBracket("audit.modify_waf_list", targetID), false
		case strings.Contains(path, "/rules/builtin"):
			return "waf", withBracket("audit.modify_waf_internal_rules", targetID), false
		case strings.Contains(path, "/rules/custom"):
			return "waf", withBracket(defaultAuditCode(method, "audit.create_custom_waf_rule", "audit.edit_custom_waf_rule", "audit.delete_custom_waf_rule", "audit.manage_custom_waf_rule"), targetID), false
		case strings.Contains(path, "/rules"):
			return "waf", withBracket(defaultAuditCode(method, "audit.create_waf_rule", "audit.edit_waf_rule", "audit.delete_waf_rule", "audit.manage_waf_rule"), targetID), false
		case strings.Contains(path, "/bans") && strings.HasSuffix(path, "/firewall"):
			return "waf", withBracket("audit.sync_waf_ban_to_firewall", targetID), false
		case strings.Contains(path, "/bans") && method == "DELETE":
			return "waf", withBracket("audit.unblock_waf_ip", targetID), false
		case strings.Contains(path, "/bans"):
			return "waf", withBracket("audit.add_waf_ip_ban", targetID), false
		case strings.Contains(path, "/events") && strings.HasSuffix(path, "/allow"):
			return "waf", withBracket("audit.add_waf_white_list_from_intercept_log", targetID), false
		case strings.Contains(path, "/events") && method == "DELETE":
			return "waf", localize.Encode(localize.New("audit.clear_waf_intercept_log")), false
		case strings.Contains(path, "/exemptions"):
			return "waf", withBracket(defaultAuditCode(method, "audit.create_waf_allowlist", "audit.edit_waf_allowlist", "audit.delete_waf_allowlist", "audit.manage_waf_allowlist"), targetID), false
		case strings.Contains(path, "/sites"):
			return "waf", withBracket("audit.modify_site_waf_policy", firstNonEmpty(name, c.Param("siteId"), c.Param("id"))), false
		case strings.HasSuffix(path, "/engine/sync"):
			return "waf", localize.Encode(localize.New("audit.sync_waf_engine_configuration")), false
		case strings.HasSuffix(path, "/geoip/sync"):
			return "waf", localize.Encode(localize.New("audit.sync_waf_geoip_database")), false
		case strings.HasSuffix(path, "/simulate"):
			return "waf", localize.Encode(localize.New("audit.execute_waf_rule_simulation_tests")), false
		case strings.HasSuffix(path, "/digest/test"):
			return "waf", localize.Encode(localize.New("audit.testing_waf_summary_notifications")), false
		default:
			return "waf", withBracket(defaultAuditCode(method, "audit.create_waf_configuration", "audit.edit_waf_configuration", "audit.delete_waf_configuration", "audit.manage_waf_configuration"), targetID), false
		}
	}

	// 9. Docker
	if module == "docker" {
		targetID := firstNonEmpty(name, c.Param("id"), c.Param("name"))
		switch {
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/action"):
			verbs := map[string]string{
				"start": "audit.start_the_container", "stop": "audit.stop_the_container", "restart": "audit.restart_container",
				"pause": "audit.stop_the_container_2", "unpause": "audit.restore_container", "kill": "audit.force_the_termination_of_the_container",
			}
			if verb := verbs[strings.ToLower(action)]; verb != "" {
				return "docker", withBracket(verb, targetID), false
			}
			return "docker", withBracket("audit.control_container_state", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/start"):
			return "docker", withBracket("audit.start_the_container", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/stop"):
			return "docker", withBracket("audit.stop_the_container", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/restart"):
			return "docker", withBracket("audit.restart_container", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/update"):
			return "docker", withBracket("audit.update_container_configuration", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/recreate"):
			return "docker", withBracket("audit.rebuild_containers", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/commit"):
			return "docker", withBracket("audit.submit_container_as_image", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/exec"):
			return "docker", withBracket("audit.execute_commands_in_containers", targetID), false
		case strings.Contains(path, "/containers") && strings.Contains(path, "/files/"):
			return "docker", withBracket("audit.operating_container_file", targetID), false
		case strings.Contains(path, "/containers") && method == "DELETE":
			return "docker", withBracket("audit.remove_container", targetID), false
		case strings.Contains(path, "/containers") && method == "POST":
			return "docker", withBracket("audit.create_container", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/pull"):
			return "docker", withBracket("audit.pull_docker_image", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/push"):
			return "docker", withBracket("audit.send_docker_image", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/load"):
			return "docker", withBracket("audit.import_docker_image", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/build"):
			return "docker", withBracket("audit.build_docker_image", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/tag"):
			return "docker", withBracket("audit.mark_docker_image", targetID), false
		case strings.Contains(path, "/images") && method == "DELETE":
			return "docker", withBracket("audit.remove_docker_image", targetID), false
		case strings.Contains(path, "/networks") && strings.HasSuffix(path, "/connect"):
			return "docker", withBracket("audit.connect_to_docker_network", targetID), false
		case strings.Contains(path, "/networks"):
			return "docker", withBracket(defaultAuditCode(method, "audit.create_docker_network", "audit.edit_docker_network", "audit.delete_docker_network", "audit.manage_docker_network"), targetID), false
		case strings.Contains(path, "/volumes"):
			return "docker", withBracket(defaultAuditCode(method, "audit.create_docker_volume", "audit.edit_docker_volume", "audit.delete_docker_volume", "audit.manage_docker_volume"), targetID), false
		case strings.Contains(path, "/compose"):
			return "docker", withBracket(defaultAuditCode(method, "audit.create_compose_project", "audit.edit_compose_project", "audit.delete_compose_project", "audit.manage_compose_project"), targetID), false
		case strings.Contains(path, "/prune"):
			return "docker", withBracket("audit.clear_idle_docker_resources", firstNonEmpty(c.Param("kind"), targetID)), false
		case strings.Contains(path, "/appstore/deploy"):
			return "docker", withBracket("audit.deploy_docker_applications", targetID), false
		default:
			return "docker", withBracket(defaultAuditCode(method, "audit.create_docker_resource", "audit.edit_docker_resource", "audit.delete_docker_resource", "audit.manage_docker_resource"), targetID), false
		}
	}

	// 10. 安全管理
	if module == "security" {
		targetID := firstNonEmpty(name, c.Param("name"), c.Param("id"))
		switch {
		case strings.Contains(path, "/hardening"):
			labels := map[string]string{
				"enable": "audit.enable_system_hardening", "disable": "audit.disable_system_hardening", "scan": "audit.check_system_hardening",
				"baseline": "audit.update_enhanced_baseline", "pause": "audit.temporary_release_of_reinforced_protection", "resume": "audit.restoring_reinforced_protection",
			}
			if label := labels[action]; label != "" {
				if action == "enable" || action == "disable" || action == "scan" {
					return "security", withBracket(label, ""), false
				}
				return "security", withBracket(label, targetID), false
			}
			return "security", withBracket(defaultAuditCode(method, "audit.create_hardening_rule", "audit.edit_hardening_rule", "audit.delete_hardening_rule", "audit.manage_hardening_rule"), targetID), false
		case strings.HasSuffix(path, "/firewall") && method == "PUT":
			return "security", localize.Encode(localize.New("audit.modify_firewall_global_settings")), false
		case strings.HasSuffix(path, "/firewall/rules/batch"):
			return "security", localize.Encode(localize.New("audit.batch_operation_of_firewall_rules")), false
		case strings.HasSuffix(path, "/firewall/import"):
			return "security", localize.Encode(localize.New("audit.import_firewall_rules")), false
		case strings.HasSuffix(path, "/firewall/ip-pools/update"):
			return "security", localize.Encode(localize.New("audit.update_firewall_ip_library")), false
		case strings.Contains(path, "/firewall/rules") && method == "POST":
			return "security", withBracket("audit.add_firewall_rules", targetID), false
		case strings.Contains(path, "/firewall"):
			return "security", withBracket(defaultAuditCode(method, "audit.create_firewall_rule", "audit.edit_firewall_rule", "audit.delete_firewall_rule", "audit.manage_firewall_rule"), targetID), false
		case strings.HasSuffix(path, "/ssh/service"):
			return "security", localize.Encode(localize.New("audit.control_ssh_service_state")), false
		case strings.Contains(path, "/ssh/users") && strings.HasSuffix(path, "/password"):
			return "security", withBracket("audit.modify_ssh_user_password", targetID), false
		case strings.Contains(path, "/ssh/users") && strings.HasSuffix(path, "/keys"):
			return "security", withBracket("audit.configure_ssh_public_key", targetID), false
		case strings.Contains(path, "/ssh/users"):
			return "security", withBracket(defaultAuditCode(method, "audit.create_ssh_user", "audit.edit_ssh_user", "audit.delete_ssh_user", "audit.manage_ssh_user"), targetID), false
		case strings.Contains(path, "/ssh/login-alert/logs") && method == "DELETE":
			return "security", localize.Encode(localize.New("audit.security.clear_ssh_login_alert_logs")), false
		case strings.Contains(path, "/ssh/login-alert"):
			return "security", localize.Encode(localize.New("audit.security.ssh_login_alert")), false
		case strings.Contains(path, "/ssh"):
			return "security", localize.Encode(localize.New("audit.modify_ssh_security_settings")), false
		case strings.Contains(path, "/fail2ban"):
			return "security", withBracket(defaultAuditCode(method, "audit.create_fail2ban_rule", "audit.edit_fail2ban_rule", "audit.delete_fail2ban_rule", "audit.manage_fail2ban_rule"), targetID), false
		default:
			return "security", withBracket(defaultAuditCode(method, "audit.create_security_settings", "audit.edit_security_settings", "audit.delete_security_settings", "audit.manage_security_settings"), targetID), false
		}
	}

	// 11. 证书管理
	if module == "certificate" {
		certName := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.Contains(path, "/orders") || strings.Contains(path, "/apply"):
			return "certificate", withBracket("audit.application_for_ssl_certificate", certName), false
		case strings.Contains(path, "/renew"):
			return "certificate", withBracket("audit.renew_ssl_certificates", certName), false
		case strings.Contains(path, "/deploy"):
			return "certificate", withBracket("audit.deployment_of_ssl_certificates", certName), false
		case method == "DELETE":
			return "certificate", withBracket("audit.delete_tls_certificate", certName), false
		default:
			return "certificate", withBracket(defaultAuditCode(method, "audit.create_tls_certificate", "audit.edit_tls_certificate", "audit.delete_tls_certificate", "audit.manage_tls_certificate"), certName), false
		}
	}

	// 12. 告警管理
	if module == "alerts" {
		targetID := firstNonEmpty(name, c.Param("id"), c.Param("kind"))
		switch {
		case strings.Contains(path, "/channels") && strings.HasSuffix(path, "/test"):
			return "alerts", withBracket("audit.test_the_alarm_tunnel", targetID), false
		case strings.Contains(path, "/channels"):
			return "alerts", withBracket(defaultAuditCode(method, "audit.create_alert_channel", "audit.edit_alert_channel", "audit.delete_alert_channel", "audit.manage_alert_channel"), targetID), false
		case strings.Contains(path, "/rules"):
			return "alerts", withBracket(defaultAuditCode(method, "audit.create_alert_rule", "audit.edit_alert_rule", "audit.delete_alert_rule", "audit.manage_alert_rule"), targetID), false
		case strings.Contains(path, "/templates") && strings.HasSuffix(path, "/reset"):
			return "alerts", withBracket("audit.alerts.reset_template", targetID), false
		case strings.Contains(path, "/templates"):
			return "alerts", withBracket("audit.alerts.edit_template", targetID), false
		case strings.Contains(path, "/uptime") && strings.HasSuffix(path, "/check"):
			return "alerts", withBracket("audit.alerts.check_uptime", targetID), false
		case strings.Contains(path, "/uptime"):
			return "alerts", withBracket(defaultAuditCode(method, "audit.alerts.create_uptime", "audit.alerts.edit_uptime", "audit.alerts.delete_uptime", "audit.alerts.edit_uptime"), targetID), false
		default:
			return "alerts", withBracket(defaultAuditCode(method, "audit.create_alert_settings", "audit.edit_alert_settings", "audit.delete_alert_settings", "audit.manage_alert_settings"), targetID), false
		}
	}

	// 12.5 域名托管
	if module == "domain" {
		switch {
		case strings.HasSuffix(path, "/test") || strings.HasSuffix(path, "/remote-domains"):
			return "domain", "", true
		case strings.HasSuffix(path, "/expiry-alert"):
			return "domain", localize.Encode(localize.New("audit.domain.save_expiry_alert")), false
		}
	}

	// 12.6 多机管理
	if module == "node" {
		targetID := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.HasSuffix(path, "/test") || strings.HasSuffix(path, "/probe"):
			return "node", "", true
		case strings.Contains(path, "/alerts/config"):
			return "node", localize.Encode(localize.New("audit.node.alerts")), false
		case strings.Contains(path, "/alerts/check"):
			return "node", localize.Encode(localize.New("audit.node.alerts_check")), false
		case strings.HasSuffix(path, "/exec"):
			return "node", localize.Encode(localize.New("audit.node.batch_exec")), false
		case strings.Contains(path, "/groups"):
			return "node", withBracket(defaultAuditCode(method, "audit.node.group_create", "audit.node.group_edit", "audit.node.group_delete", "audit.node.group_edit"), targetID), false
		case strings.Contains(path, "/grants"):
			return "node", withBracket("audit.node.grants", targetID), false
		case strings.Contains(path, "/node-agent/token"):
			return "node", localize.Encode(localize.New("audit.node.agent_token")), false
		case strings.Contains(path, "/node-agent/config"):
			return "node", localize.Encode(localize.New("audit.node.agent_config")), false
		case strings.HasSuffix(path, "/upgrade"):
			return "node", withBracket("audit.node.upgrade", targetID), false
		case method == "POST":
			return "node", withBracket("audit.node.add", targetID), false
		case method == "PUT" || method == "PATCH":
			return "node", withBracket("audit.node.edit", targetID), false
		case method == "DELETE":
			return "node", withBracket("audit.node.delete", targetID), false
		}
	}

	// 13. 应用插件
	if module == "plugins" || strings.HasPrefix(module, "plugin:") {
		pluginID := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.HasSuffix(path, "/enable"):
			return "plugins", withBracket("audit.enable_plugins", pluginID), false
		case strings.HasSuffix(path, "/disable"):
			return "plugins", withBracket("audit.disable_plugin", pluginID), false
		case strings.HasSuffix(path, "/config"):
			return "plugins", withBracket("audit.modify_plugin_configuration", pluginID), false
		case method == "DELETE":
			return "plugins", withBracket("audit.uninstall_plugin", pluginID), false
		case method == "POST":
			return "plugins", withBracket("audit.install_plugins", pluginID), false
		default:
			return "plugins", withBracket(defaultAuditCode(method, "audit.create_plugin", "audit.edit_plugin", "audit.delete_plugin", "audit.manage_plugin"), pluginID), false
		}
	}

	// 14. 系统工具
	if module == "toolbox" {
		tool := firstNonEmpty(name, c.Param("name"), c.Param("section"), c.Param("tool"), c.Param("id"))
		switch {
		case strings.Contains(path, "/systemd/services/") && strings.HasSuffix(path, "/action"):
			verbs := map[string]string{
				"start":   "audit.start_systemd_service",
				"stop":    "audit.stop_systemsted_service",
				"restart": "audit.restart_systemd_service",
				"reload":  "audit.reload_systemstemd_service",
				"enable":  "audit.enable_systemd_startup",
				"disable": "audit.disablesystemd_startup",
			}
			if verb := verbs[strings.ToLower(action)]; verb != "" {
				return "toolbox", withBracket(verb, tool), false
			}
			return "toolbox", withBracket("audit.operation_system_service", tool), false
		case strings.Contains(path, "/swap"):
			return "toolbox", localize.Encode(localize.New("audit.adjusting_swap_virtual_memory")), false
		case strings.Contains(path, "/dns/test"):
			return "toolbox", localize.Encode(localize.New("audit.test_system_dns_delay")), false
		case strings.Contains(path, "/dns"):
			return "toolbox", localize.Encode(localize.New("audit.modify_system_dns_settings")), false
		case strings.Contains(path, "/timezone") || strings.Contains(path, "/time"):
			return "toolbox", localize.Encode(localize.New("audit.change_system_time_zone_time")), false
		case strings.Contains(path, "/hostname"):
			return "toolbox", localize.Encode(localize.New("audit.modify_hostname")), false
		case strings.Contains(path, "/kernel"):
			return "toolbox", localize.Encode(localize.New("audit.modify_kernel_parameters")), false
		case strings.Contains(path, "/ip"):
			return "toolbox", localize.Encode(localize.New("audit.modify_system_network_ip_settings")), false
		case strings.Contains(path, "/mirrors"):
			return "toolbox", localize.Encode(localize.New("audit.modify_the_system_software_source_image")), false
		case strings.Contains(path, "/hosts"):
			return "toolbox", localize.Encode(localize.New("audit.modify_system_hosts_files")), false
		case strings.Contains(path, "/commands"):
			return "toolbox", localize.Encode(localize.New("audit.modify_common_commands")), false
		case strings.Contains(path, "/disk") || strings.Contains(path, "/mount"):
			return "toolbox", withBracket("audit.disk_mount_operation", tool), false
		case strings.Contains(path, "/cleanup/schedule"):
			return "toolbox", localize.Encode(localize.New("audit.update_scheduled_cleanup_settings")), false
		case strings.Contains(path, "/clean"):
			return "toolbox", localize.Encode(localize.New("audit.run_disk_cleanup")), false
		default:
			return "toolbox", withBracket(defaultAuditCode(method, "audit.create_system_tool", "audit.edit_system_tool", "audit.delete_system_tool", "audit.manage_system_tool"), tool), false
		}
	}

	// 14.5 系统信息与监控
	if module == "sysinfo" {
		switch {
		case path == "/api/toolbox/monitor" && method == "PUT":
			return "toolbox", localize.Encode(localize.New("audit.sysinfo.monitor_settings.details", localize.StoredArgument(name))), false
		case path == "/api/toolbox/monitor/history" && method == "DELETE":
			return "toolbox", localize.Encode(localize.New("audit.sysinfo.monitor_clear")), false
		case path == "/api/toolbox/monitor/report" && method == "PUT":
			return "toolbox", localize.Encode(localize.New("audit.sysinfo.monitor_report_save.details", localize.StoredArgument(name))), false
		case path == "/api/toolbox/monitor/report/test" && method == "POST":
			return "toolbox", localize.Encode(localize.New("audit.sysinfo.monitor_report_test")), false
		case path == "/api/sysinfo/panel-update/check":
			return "settings", localize.Encode(localize.New("audit.sysinfo.panel_update_check")), false
		case path == "/api/sysinfo/panel-update/source":
			return "settings", withBracket("audit.sysinfo.panel_update_source", name), false
		case path == "/api/sysinfo/panel-update/apply":
			return "settings", localize.Encode(localize.New("audit.sysinfo.panel_update_apply")), false
		case path == "/api/sysinfo/panel-update/error":
			return "settings", "", true
		case strings.Contains(path, "/processes/") && strings.HasSuffix(path, "/terminate"):
			return "process", withBracket("audit.sysinfo.terminate_process", firstNonEmpty(name, c.Param("pid"))), false
		case path == "/api/sysinfo/restart":
			return "settings", localize.Encode(localize.New("audit.sysinfo.restart_panel")), false
		}
	}

	// 14.6 备份渠道管理
	if strings.HasPrefix(path, "/api/backups/channels") {
		channelName := firstNonEmpty(name, c.Param("id"))
		switch {
		case path == "/api/backups/channels" && method == "POST":
			if channelName != "" {
				return "settings", withBracket("audit.backup_channel.create", channelName), false
			}
			return "settings", withBracket("audit.backup_channel.create", ""), false
		case path == "/api/backups/channels/test" && method == "POST":
			return "settings", withBracket("audit.backup_channel.test", ""), false
		case method == "PUT":
			if channelName != "" {
				return "settings", withBracket("audit.backup_channel.update", channelName), false
			}
			return "settings", withBracket("audit.backup_channel.update", ""), false
		case method == "PATCH":
			return "settings", withBracket("audit.backup_channel.toggle", channelName), false
		case method == "DELETE":
			return "settings", withBracket("audit.backup_channel.delete", channelName), false
		}
	}

	// 15. 默认回退
	if !isHTTPMethod(action) && action != "" && name != "" {
		return auditModule, withBracket(action, name), false
	}
	if name != "" {
		return auditModule, withBracket(defaultAuditCode(method, "audit.create_configuration", "audit.edit_configuration", "audit.delete_configuration", "audit.manage_configuration"), name), false
	}
	return auditModule, localize.EncodeRaw(path), false
}

func isHTTPMethod(v string) bool {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

func isAppConfigRoute(module, path string) bool {
	if module == "database" && strings.Contains(path, "/extensions") {
		return true
	}
	if module != "software" {
		return false
	}
	for _, seg := range []string{
		"/settings", "/options", "/port", "/remote-access",
		"/config", "/extensions", "/php/", "/nginx/", "/openresty/",
		"/frp/", "/ftp/", "/clamav/", "/rsync/", "/supervisor/", "/phpmyadmin/", "/syncthing/",
	} {
		if strings.Contains(path, seg) {
			return true
		}
	}
	return false
}

func formatAppConfigTarget(c *gin.Context, method, path, name string) string {
	appName := firstNonEmpty(name, c.Param("id"), c.Param("instance"))
	switch {
	case strings.Contains(path, "/frp/"):
		return withBracket(defaultAuditCode(method, "audit.create_frp_service_configuration", "audit.edit_frp_service_configuration", "audit.delete_frp_service_configuration", "audit.manage_frp_service_configuration"), firstNonEmpty(name, c.Param("role")))
	case strings.Contains(path, "/supervisor/"):
		verb := "audit.save_daemon_configuration"
		if strings.HasSuffix(path, "/log") {
			verb = "audit.clear_daemon_log"
			appName = firstNonEmpty(c.Query("name"), "Supervisor")
		} else if strings.HasSuffix(path, "/action") {
			switch c.GetString("panel.auditAction") {
			case "start":
				verb = "audit.start_the_daemon"
			case "stop":
				verb = "audit.stop_daemon"
			case "restart":
				verb = "audit.restart_daemon"
			case "delete":
				verb = "audit.remove_daemon"
			}
		}
		return withBracket(verb, appName)
	case strings.Contains(path, "/extensions"):
		ext := firstNonEmpty(c.Param("name"), name)
		if method == "DELETE" {
			return withBracket("audit.uninstall_application_extension", ext)
		}
		return withBracket("audit.install_application_extensions", ext)
	case strings.HasSuffix(path, "/port"):
		return withBracket("audit.modify_application_port", appName)
	case strings.HasSuffix(path, "/remote-access"):
		return withBracket("audit.modify_remote_access_settings", appName)
	case strings.HasSuffix(path, "/options") || strings.HasSuffix(path, "/performance"):
		if appName == "" && strings.Contains(path, "/openresty/") {
			appName = "OpenResty"
		}
		return withBracket("audit.adjust_applied_performance_parameters", appName)
	case strings.HasSuffix(path, "/settings") || strings.Contains(path, "/config"):
		return withBracket("audit.modify_application_profile", appName)
	default:
		return withBracket(defaultAuditCode(method, "audit.create_application_settings", "audit.edit_application_settings", "audit.delete_application_settings", "audit.manage_application_settings"), appName)
	}
}

func withBracket(code, item string) string {
	item = response.Summary(strings.TrimSpace(item))
	if strings.HasPrefix(code, "audit.") {
		return localize.EncodeAudit(code, item)
	}
	if item != "" {
		code += "[" + item + "]"
	}
	return localize.EncodeRaw(response.Summary(code))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func defaultAuditCode(method, create, edit, delete, other string) string {
	switch method {
	case "POST":
		return create
	case "PUT", "PATCH":
		return edit
	case "DELETE":
		return delete
	default:
		return other
	}
}
