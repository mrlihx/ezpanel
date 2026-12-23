import { bi, t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  DatePicker,
  Empty,
  Flex,
  Modal,
  Popover,
  Segmented,
  Skeleton,
  Space,
  Switch,
  Typography,
} from 'antd';
import { ChevronDown, RotateCw } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { request } from '../../api/client';
import LogText from '../../components/LogText';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatSize } from '../../utils/format';

type LogView = {
  name: string;
  path: string;
  size: number;
  log: string;
  truncated: boolean;
  localPath: string;
  running: boolean;
  cursor: string;
  append?: boolean;
  legacyAvailable?: boolean;
};

export default function LogsDrawer({
  id,
  onClose,
  onRun,
}: {
  id: string;
  onClose: () => void;
  onRun: () => Promise<void>;
}) {
  const { modal } = App.useApp();
  const [period, setPeriod] = useState('1');
  const [dates, setDates] = useState<[string, string]>();
  const client = useQueryClient();
  const [auto, setAuto] = useState(true);
  const [starting, setStarting] = useState(false);
  const [logResetKey, setLogResetKey] = useState(0);
  const reset = () => setLogResetKey((k) => k + 1);
  const endpoint = '/api/crons/' + id;
  const logKey = ['cron-log-view', id];
  const rangeReady = period !== 'custom' || !!dates;
  const params =
    period === 'custom'
      ? { from: dates?.[0], to: dates?.[1] }
      : period === 'raw'
        ? { days: '0', view: 'raw' }
        : { days: period };
  const query = useQuery({
    queryKey: [...logKey, period, params],
    queryFn: async ({ queryKey, signal }) => {
      const previous = client.getQueryData<LogView>(queryKey);
      const next = await request<LogView>(endpoint + '/log-view', {
        params: { ...params, cursor: previous?.cursor },
        signal,
        silentError: true,
        timeout: 10000,
      });
      return previous && next.append
        ? { ...next, log: previous.log + next.log }
        : next;
    },
    enabled: rangeReady,
    refetchInterval: ({ state }) =>
      auto ? (state.data?.running ? 1500 : 4000) : false,
    refetchOnWindowFocus: auto,
    refetchOnReconnect: auto,
    retry: false,
  });
  const data = query.data;
  return (
    <Modal
      open
      title={
        data
          ? translate('ui.view_logs_for', data.name)
          : translate('ui.mission_performance_records')
      }
      width={Math.max(LAYOUT.logDrawerWidth, 1080)}
      onCancel={onClose}
      footer={null}
    >
      <Flex vertical gap={SPACING.md}>
        {data && (
          <Flex gap={SPACING.md} wrap>
            <Typography.Text
              type="secondary"
              style={{ overflowWrap: 'anywhere' }}
            >
              {translate('ui.log_path')}
              {data.path}
            </Typography.Text>
            <Typography.Text type="secondary">
              {translate('ui.size_2')}
              {formatSize(data.size)}
            </Typography.Text>
          </Flex>
        )}
        <Flex gap={SPACING.md} wrap justify="space-between">
          <Space wrap>
            <Space.Compact>
              <Button
                icon={<RotateCw size={15} strokeWidth={1.9} />}
                disabled={period === 'custom' && !dates}
                loading={query.isFetching && !auto}
                onClick={() => void query.refetch()}
              >
                {translate('ui.refresh_logs')}
              </Button>
              <Popover
                trigger="click"
                content={
                  <Space>
                    <span>{translate('ui.follow_in_real_time')}</span>
                    <Switch
                      aria-label={translate('ui.follow_logs_in_real_time')}
                      checked={auto}
                      onChange={setAuto}
                    />
                  </Space>
                }
              >
                <Button
                  icon={<ChevronDown size={15} strokeWidth={2} />}
                  aria-label={translate('ui.refresh_settings')}
                />
              </Popover>
            </Space.Compact>
            <Button
              danger
              onClick={() =>
                modal.confirm({
                  title: translate(
                    'ui.clear_completed_run_logs_for_this_schedule',
                  ),
                  content: translate('ui.logs_in_progress_will_be_maintained'),
                  onOk: async () => {
                    await request(endpoint + '/logs', { method: 'DELETE' });
                    await client.cancelQueries({ queryKey: logKey });
                    void client.invalidateQueries({ queryKey: logKey });
                  },
                })
              }
            >
              {translate('ui.clear_logs')}
            </Button>
            <Button
              disabled={data?.running}
              loading={starting}
              onClick={async () => {
                setStarting(true);
                try {
                  await onRun();
                  const queryKey = [...logKey, '1'];
                  await client.cancelQueries({ queryKey });
                  setPeriod('1');
                  reset();
                  setAuto(true);
                  void client.invalidateQueries({ queryKey });
                } finally {
                  setStarting(false);
                }
              }}
            >
              {translate('ui.mission_implementation')}
            </Button>
          </Space>
          <Segmented
            value={period === 'raw' ? '0' : period}
            onChange={(value) => {
              reset();
              setPeriod(value);
            }}
            options={[
              { value: '1', label: translate('ui.last_24_hours') },
              { value: '3', label: translate('ui.about_three_days') },
              { value: '7', label: translate('ui.almost_seven_days') },
              { value: '30', label: translate('ui.almost_30_days') },
              { value: '0', label: translate('ui.all_2') },
              { value: 'custom', label: translate('ui.custom') },
            ]}
          />
        </Flex>
        {period === 'custom' && (
          <DatePicker.RangePicker
            format="YYYY-MM-DD"
            onChange={(_, [from, to]) => {
              reset();
              setDates(from && to ? [from, to] : undefined);
            }}
            style={{ alignSelf: 'flex-end', maxWidth: '100%' }}
          />
        )}
        {rangeReady && query.error && (
          <Alert type="error" message={query.error.message} showIcon />
        )}
        {(data?.legacyAvailable || period === 'raw') && (
          <Alert
            type="info"
            showIcon
            message={
              period === 'raw'
                ? bi(
                    '共享日志原文包含多个时间段',
                    'The raw shared log can include multiple time periods',
                  )
                : bi(
                    '部分旧日志缺少执行区间，可查看共享日志原文',
                    'Some older runs lack log offsets. Their output is available in the raw shared log.',
                  )
            }
            action={
              <Button
                size="small"
                onClick={() => {
                  reset();
                  setPeriod(period === 'raw' ? '0' : 'raw');
                }}
              >
                {period === 'raw'
                  ? bi('返回按执行查看', 'View by run')
                  : bi('查看共享日志原文', 'View raw shared log')}
              </Button>
            }
          />
        )}
        {data?.truncated && (
          <Alert
            type="info"
            message={translate('ui.the_latest_log_of_the_selected_time_period')}
            showIcon
          />
        )}
        {period === 'custom' && !dates ? (
          <Empty
            description={translate('ui.select_date_range')}
            image={Empty.PRESENTED_IMAGE_SIMPLE}
          />
        ) : query.isPending ? (
          <Skeleton active />
        ) : (
          <LogText
            key={logResetKey}
            downloadPath={data?.path}
            downloadSize={data?.size}
            aria-label={translate('ui.task_log')}
            style={{
              padding: SPACING.md,
              paddingTop: 42,
              height: 'min(56vh, 580px)',
            }}
          >
            {data?.log || translate('ui.no_log_for_selected_period')}
          </LogText>
        )}
        {data?.localPath && (
          <Link
            to={'/files?path=' + encodeURIComponent(data.localPath)}
            onClick={onClose}
          >
            {translate('ui.open_local_backup_directory')}
          </Link>
        )}
      </Flex>
    </Modal>
  );
}
