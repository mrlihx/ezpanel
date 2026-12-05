import { t as translate } from '../../i18n';
import { Alert, Button, Space, Typography } from 'antd';
import WebsiteLogContent from './WebsiteLogContent';

import type { SiteSettingsState } from './SiteSettingsContent';
const errorText = (e: unknown) =>
  e instanceof Error ? e.message : translate('ui.request_failed');

export default function SiteRuntimeLogsPanel({
  projectLogs,
  tab,
}: Pick<SiteSettingsState, 'projectLogs' | 'tab'>) {
  return tab === 'runtime-logs' ? (
    <div className="website-settings-fill-panel">
      <Space>
        <Typography.Text>
          {projectLogs.data?.running
            ? translate('ui.running_2')
            : translate('ui.stopped')}
        </Typography.Text>
        <Button
          loading={projectLogs.isFetching}
          onClick={() => void projectLogs.refetch()}
        >
          {translate('ui.refresh_2')}
        </Button>
      </Space>
      {projectLogs.data?.failedAttempt && (
        <Typography.Text type="warning">
          {translate('ui.last_failed_log')}
        </Typography.Text>
      )}
      {projectLogs.error ? (
        <Alert type="error" message={errorText(projectLogs.error)} />
      ) : (
        <WebsiteLogContent
          fill
          content={projectLogs.data?.content}
          loading={projectLogs.isFetching}
        >
          {!projectLogs.isPending && translate('ui.no_logs')}
        </WebsiteLogContent>
      )}
    </div>
  ) : null;
}
