import { language, t as translate } from '../../i18n';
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

const builtinFirewallRemarksEn: Record<string, string> = {
  SSH管理端口: 'SSH management port',
  面板管理端口: 'Panel management port',
  'MCP 服务端口': 'MCP service port',
  'WebDAV 服务端口': 'WebDAV service port',
  项目服务端口: 'Project service port',
  网站端口自动放行: 'Auto-allowed website port',
};

export function firewallRuleRemarkLabel(remark?: string) {
  const value = (remark ?? '').trim();
  if (!value || language !== 'en') return value;
  if (builtinFirewallRemarksEn[value]) return builtinFirewallRemarksEn[value];
  const dbRemote = /^(.+?)\s*远程访问$/.exec(value);
  if (dbRemote) return `${dbRemote[1].trim()} remote access`;
  return value;
}
