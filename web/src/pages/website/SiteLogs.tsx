import { t as translate } from '../../i18n';
import { useEffect, useMemo, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Empty,
  Flex,
  Select,
  Space,
  Switch,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { openEventStream } from '../../api/eventStream';
import { clearSiteLog, siteLogs } from '../../api/website';
import { SPACING } from '../../styles/tokens';
import { useIsAdmin } from '../../stores/auth';
import { withNodeQuery } from '../../utils/nodeUrl';
import SiteCDNModal from './SiteCDNModal';
import SiteLogLocation from './SiteLogLocation';
import WebsiteLogContent from './WebsiteLogContent';

export default function SiteLogs({
  id,
  directory,
}: {
  id: string;
  directory?: string;
}) {
  const [type, setType] = useState<'access' | 'error'>('access');
  const [lines, setLines] = useState(200);
  const [auto, setAuto] = useState(false);
  const [streamAttempt, setStreamAttempt] = useState(0);
  const [streamError, setStreamError] = useState<{
    key: string;
    message: string;
    reconnecting: boolean;
  }>();
  const [clearing, setClearing] = useState(false);
  const [cdnOpen, setCDNOpen] = useState(false);
  const isAdmin = useIsAdmin();
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const queryKey = useMemo(
    () => ['website-logs', id, type, lines],
    [id, type, lines],
  );
  const streamKey = `${id}:${type}:${lines}:${streamAttempt}`;
  const connectionError =
    auto && streamError?.key === streamKey ? streamError : undefined;
  const logs = useQuery({
    queryKey,
    queryFn: () => siteLogs(id, type, lines),
    enabled: !auto,
  });

  useEffect(() => {
    if (!auto) return;
    return openEventStream(
      `/api/websites/${encodeURIComponent(id)}/logs/stream?type=${type}&lines=${lines}`,
      {
        logs(data) {
          client.setQueryData(
            queryKey,
            data as Awaited<ReturnType<typeof siteLogs>>,
          );
          setStreamError(undefined);
        },
      },
      (message, reconnecting) =>
        setStreamError({ key: streamKey, message, reconnecting }),
    );
  }, [auto, client, id, lines, queryKey, streamKey, type]);

  return (
    <div className="website-settings-fill-panel">
      <SiteLogLocation directory={directory} />
      <Flex gap={SPACING.sm} wrap align="center">
        {isAdmin && (
          <Button onClick={() => setCDNOpen(true)}>
            {translate('ui.cdn_source_ip')}
          </Button>
        )}
        <Select
          aria-label={translate('ui.log_type')}
          value={type}
          onChange={setType}
          options={[
            { value: 'access', label: translate('ui.access_logs') },
            { value: 'error', label: translate('ui.error_logs') },
          ]}
        />
        <Select
          aria-label={translate('ui.show_number_of_lines')}
          value={lines}
          onChange={setLines}
          options={[200, 500, 1000].map((value) => ({
            value,
            label: translate('ui.recent_okay', value),
          }))}
        />
        <Button loading={logs.isFetching} onClick={() => void logs.refetch()}>
          {translate('ui.refresh_2')}
        </Button>
        <Space>
          <Switch
            aria-label={translate('ui.real_time_log')}
            checked={auto}
            onChange={(checked) => {
              setAuto(checked);
              if (checked) setStreamAttempt((attempt) => attempt + 1);
            }}
          />
          <Typography.Text>{translate('ui.real_time_log')}</Typography.Text>
        </Space>
        <Button
          href={withNodeQuery(
            `/api/websites/${encodeURIComponent(id)}/logs/download?type=${type}`,
          )}
        >
          {translate('ui.download_log')}
        </Button>
        <Button
          danger
          loading={clearing}
          onClick={() =>
            modal.confirm({
              title: translate(
                'ui.clear_log_2',
                type === 'access'
                  ? translate('ui.visits')
                  : translate('ui.error'),
              ),
              content: translate('ui.the_contents_of_the_current_log_will_be'),
              okText: translate('ui.clear_3'),
              okButtonProps: { danger: true },
              onOk: async () => {
                setClearing(true);
                try {
                  await clearSiteLog(id, type);
                  void message.success(translate('ui.logs_cleared'));
                  await logs.refetch();
                } finally {
                  setClearing(false);
                }
              },
            })
          }
        >
          {translate('ui.clear_logs')}
        </Button>
      </Flex>
      {isAdmin && cdnOpen && (
        <SiteCDNModal id={id} onClose={() => setCDNOpen(false)} />
      )}
      {connectionError && (
        <Alert
          showIcon
          type={connectionError.reconnecting ? 'warning' : 'error'}
          message={connectionError.message}
          action={
            !connectionError.reconnecting && (
              <Button
                onClick={() => setStreamAttempt((attempt) => attempt + 1)}
              >
                {translate('ui.reconnect_2')}
              </Button>
            )
          }
        />
      )}
      {!auto && logs.isError && (
        <Alert
          type="error"
          message={logs.error.message}
          action={
            <Button onClick={() => void logs.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <WebsiteLogContent
        fill
        key={`${type}:${lines}`}
        content={logs.data?.content}
        downloadPath={logs.data?.path}
        loading={
          logs.isFetching || (auto && logs.isPending && !connectionError)
        }
        truncated={logs.data?.truncated}
        dark
      >
        {!logs.isPending && !logs.isError && (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={translate('ui.no_logbook_at_this_time')}
          />
        )}
      </WebsiteLogContent>
    </div>
  );
}
