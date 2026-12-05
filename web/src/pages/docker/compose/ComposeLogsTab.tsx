import { t as translate } from '../../../i18n';
import { useEffect, useMemo, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Flex,
  Input,
  Select,
  Skeleton,
  Space,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  composeProjectLogStreamURL,
  composeProjectLogs,
  downloadComposeProjectLogs,
  type ComposeLogView,
} from '../../../api/composeProjects';
import { openEventStream } from '../../../api/eventStream';
import LogText from '../../../components/LogText';
import '../container-manager.css';

const displayLimit = 1 << 20;

export default function ComposeLogsTab({
  name,
  services,
  containerRevision,
  active,
}: {
  name: string;
  services: string[];
  containerRevision: string;
  active: boolean;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [service, setService] = useState<string>();
  const [tail, setTail] = useState(100);
  const [since, setSince] = useState<string>();
  const [timestamps, setTimestamps] = useState(false);
  const [keyword, setKeyword] = useState('');
  const [live, setLive] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [streamRevision, setStreamRevision] = useState(0);
  const [streamStatus, setStreamStatus] = useState<{
    key: string;
    message?: string;
    reconnecting?: boolean;
  }>();
  const filters = { service, tail, since, timestamps, keyword };
  const serviceOptions = services.map((value) => ({ value, label: value }));
  if (service && !services.includes(service)) {
    serviceOptions.push({
      value: service,
      label: translate('ui.not_available', service),
    });
  }
  const queryKey = useMemo(
    () => [
      'compose-project-logs',
      name,
      service,
      tail,
      since,
      timestamps,
      keyword,
    ],
    [name, service, tail, since, timestamps, keyword],
  );
  const logs = useQuery({
    queryKey,
    queryFn: ({ signal }) => composeProjectLogs(name, filters, signal),
    enabled: active && !live,
    retry: false,
  });
  const streamURL = composeProjectLogStreamURL(name, filters);
  const connectionKey = `${streamURL}:${containerRevision}:${streamRevision}`;
  const currentStream =
    active && live && streamStatus?.key === connectionKey
      ? streamStatus
      : undefined;
  const connecting = active && live && !currentStream;

  useEffect(() => {
    if (!active || !live) return;
    return openEventStream(
      streamURL,
      {
        snapshot(data) {
          client.setQueryData<ComposeLogView>(queryKey, data as ComposeLogView);
          setStreamStatus({ key: connectionKey });
        },
        append(data) {
          const { text, truncated, interrupted } = data as Pick<
            ComposeLogView,
            'text' | 'truncated' | 'interrupted'
          >;
          client.setQueryData<ComposeLogView>(queryKey, (previous) => {
            if (!previous) return previous;
            const merged =
              previous.text && text
                ? `${previous.text}\n${text}`
                : previous.text + text;
            const overflow = merged.length - displayLimit;
            const newline = overflow > 0 ? merged.indexOf('\n', overflow) : -1;
            return {
              ...previous,
              text:
                overflow > 0
                  ? merged.slice(newline >= 0 ? newline + 1 : overflow)
                  : merged,
              truncated: previous.truncated || truncated || overflow > 0,
              interrupted,
            };
          });
        },
      },
      (message, reconnecting) =>
        setStreamStatus({ key: connectionKey, message, reconnecting }),
    );
  }, [active, client, connectionKey, live, queryKey, streamURL]);

  async function download() {
    setDownloading(true);
    try {
      await downloadComposeProjectLogs(name, filters);
    } catch (error) {
      void message.error(
        error instanceof Error
          ? error.message
          : translate('ui.log_download_failed'),
      );
    } finally {
      setDownloading(false);
    }
  }

  return (
    <Flex vertical gap={12}>
      <Space wrap>
        <Select
          aria-label={translate('ui.services_2')}
          style={{ minWidth: 140 }}
          placeholder={translate('ui.total_services')}
          allowClear
          value={service}
          options={serviceOptions}
          onChange={setService}
        />
        <Select
          aria-label={translate('ui.log_lines')}
          value={tail}
          options={[100, 500, 1000].map((value) => ({
            value,
            label: translate('ui.okay_2', value),
          }))}
          onChange={setTail}
        />
        <Select
          aria-label={translate('ui.log_time_range')}
          value={since}
          allowClear
          placeholder={translate('ui.all_time')}
          style={{ minWidth: 120 }}
          options={[
            { value: '10m', label: translate('ui.recent_10_minutes') },
            { value: '1h', label: translate('ui.recent_1_hour') },
            { value: '24h', label: translate('ui.recent_24_hours') },
          ]}
          onChange={setSince}
        />
        <Input.Search
          aria-label={translate('ui.search_log_keys')}
          placeholder={translate('ui.filter_log_key')}
          allowClear
          maxLength={256}
          onSearch={setKeyword}
        />
        <Checkbox
          checked={timestamps}
          onChange={(event) => setTimestamps(event.target.checked)}
        >
          {translate('ui.timestamp')}
        </Checkbox>
        <Checkbox
          checked={live}
          onChange={(event) => setLive(event.target.checked)}
        >
          {translate('ui.real_time_tracking')}
        </Checkbox>
      </Space>
      <Space wrap>
        <Button
          loading={logs.isFetching || connecting}
          onClick={() => {
            if (live) setStreamRevision((revision) => revision + 1);
            else void logs.refetch();
          }}
        >
          {translate('ui.refresh_logs')}
        </Button>
        <Button
          loading={downloading}
          disabled={!logs.data?.text && !logs.data?.truncated}
          onClick={() => void download()}
        >
          {translate('ui.download_log')}
        </Button>
      </Space>
      {!live && logs.error && (
        <Alert type="error" message={logs.error.message} showIcon />
      )}
      {currentStream?.message && (
        <Alert
          type={currentStream.reconnecting ? 'warning' : 'error'}
          message={currentStream.message}
          showIcon
        />
      )}
      {logs.data?.truncated && (
        <Alert
          type="warning"
          message={translate(
            'ui.preview_reached_maximum_size_and_more_logs_can',
          )}
          showIcon
        />
      )}
      {!!logs.data?.unavailable && (
        <Alert
          type="warning"
          message={translate(
            'ui.could_not_read_logs_for_containers',
            logs.data.unavailable,
          )}
          showIcon
        />
      )}
      {live && !!logs.data?.interrupted && (
        <Alert
          type="warning"
          message={translate(
            'ui.yeah_the_real_time_log_connection_for_each',
            logs.data.interrupted,
          )}
          showIcon
        />
      )}
      {logs.isLoading || (connecting && !logs.data) ? (
        <Skeleton active />
      ) : (
        <LogText key={streamURL} className="docker-container-log">
          {logs.data?.text || translate('ui.no_logs')}
        </LogText>
      )}
    </Flex>
  );
}
