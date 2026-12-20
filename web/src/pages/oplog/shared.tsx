import { t as translate } from '../../i18n';
import LogPathLink from '../../components/LogPathLink';
import LogText from '../../components/LogText';
import { Alert, Spin, Typography } from 'antd';
import type { TextLog } from '../../api/oplog';

export const moduleNames: Record<string, string> = {
  website: translate('ui.websites_2'),
  database: translate('ui.database_management'),
  file: translate('ui.file_manager'),
  software: translate('ui.application_management'),
  app_config: translate('ui.apply_configuration'),
  settings: translate('ui.panel_settings'),
  process: translate('ui.process_management'),
  cron: translate('ui.scheduled_tasks'),
  waf: 'WAF',
  docker: 'Docker',
  plugins: translate('ui.apply_plugins'),
  security: translate('ui.security_management'),
  certificate: translate('ui.certificate_management'),
  domain: translate('ui.domain_hosting'),
  alerts: translate('ui.police_management'),
  terminal: translate('ui.terminal'),
  toolbox: translate('ui.system_tools'),
  sysinfo: translate('ui.system_info'),
  'site-monitor': translate('ui.site_monitor'),
  backup: translate('ui.backup_management'),
  mcp: 'MCP',
  phpmyadmin: 'phpMyAdmin',
  oplog: translate('ui.log_management'),
  auth: translate('ui.authentication'),
  node: translate('ui.multi_node_management'),
  'node-proxy': translate('ui.node_proxy_operation'),
};
export function LogOutput({
  data,
  loading,
  error,
  keyword = '',
  fill = false,
}: {
  data?: TextLog | null;
  loading: boolean;
  error?: Error | null;
  keyword?: string;
  fill?: boolean;
}) {
  const content = keyword
    ? data?.content
        .split('\n')
        .filter((line) => line.includes(keyword))
        .join('\n')
    : data?.content;
  return (
    <>
      {error && <Alert showIcon type="error" message={error.message} />}
      <div className="logs-source">
        {data?.path ? (
          <LogPathLink path={data.path} size={data.size} />
        ) : (
          <Typography.Text type="secondary">—</Typography.Text>
        )}
      </div>
      {data?.truncated && (
        <Alert
          type="info"
          showIcon
          message={translate('ui.only_the_most_recent_log_is_currently_shown')}
        />
      )}
      <Spin
        spinning={loading}
        className={fill ? 'logs-output-fill' : undefined}
      >
        <LogText
          className="logs-output"
          downloadPath={data?.path}
          downloadSize={data?.size}
          tabIndex={0}
          aria-label={translate('ui.log_contents')}
        >
          {content ||
            (loading ? translate('ui.loading_logs') : translate('ui.no_logs'))}
        </LogText>
      </Spin>
    </>
  );
}
