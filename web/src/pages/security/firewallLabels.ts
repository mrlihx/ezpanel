import { t as translate } from '../../i18n';
export const firewallRuleNames = {
  port: translate('ui.port_rules'),
  ip: translate('ui.ip_rules'),
  forward: translate('ui.port_forward'),
  region: translate('ui.regional_rules'),
};

export const firewallRuleOrigins: Record<string, string> = {
  builtin: translate('ui.panel_internal'),
  system: translate('ui.system_default'),
  panel: translate('ui.panel_port'),
  website: translate('ui.build_station_automatically_release'),
  mcp: translate('ui.mcp_automatic_release'),
  manual: translate('ui.manual_add'),
  imported: translate('ui.rule_import'),
  external: translate('ui.other_rules_of_the_system'),
};

export function firewallRuleOriginLabel(origin?: string) {
  if (!origin) return translate('ui.manual_add');
  if (origin.startsWith('webdav:')) return 'WebDAV';
  if (origin.startsWith('project:')) return translate('ui.project_port');
  if (origin.startsWith('database:'))
    return translate('ui.database_remote_access');
  return firewallRuleOrigins[origin] ?? origin;
}
