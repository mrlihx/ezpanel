import { t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { useLogScroll } from '../../hooks/useLogScroll';
import {
  Alert,
  App,
  Button,
  DatePicker,
  Empty,
  Flex,
  Grid,
  Modal,
  Popover,
  Segmented,
  Skeleton,
  Space,
  Switch,
  Typography,
} from 'antd';
import { ChevronDown, Maximize2, Minimize2, RotateCw } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { request } from '../../api/client';
import { openEventStream } from '../../api/eventStream';
import {
  LAYOUT,
  MONO_FONT,
  SPACING,
  TERMINAL_COLORS,
} from '../../styles/tokens';
import { formatSize } from '../../utils/format';

type LogView = {
  name: string;
  path: string;
  size: number;
  log: string;
  truncated: boolean;
  localPath: string;
  running: boolean;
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
  const [period, setPeriod] = useState('3');
  const [dates, setDates] = useState<[string, string]>();
  const client = useQueryClient();
  const [auto, setAuto] = useState(true);
  const [streamError, setStreamError] = useState('');
  const [reconnect, setReconnect] = useState(0);
  const [starting, setStarting] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  const { md } = Grid.useBreakpoint();
  const endpoint = '/api/crons/' + id;
  const rangeReady = period !== 'custom' || !!dates;
  const params =
    period === 'custom'
      ? new URLSearchParams({ from: dates?.[0] ?? '', to: dates?.[1] ?? '' })
      : new URLSearchParams({ days: period });
  const filters = params.toString();
  const query = useQuery({
    queryKey: ['cron-log-view', id, period, dates],
    queryFn: ({ signal }) =>
      request<LogView>(endpoint + '/log-view', {
        params:
          period === 'custom'
            ? { from: dates?.[0], to: dates?.[1] }
            : { days: period },
        signal,
        silentError: true,
      }),
    enabled: rangeReady && !auto,
  });
  useEffect(() => {
    if (!auto || !rangeReady) return;
    const key = ['cron-log-view', id, period, dates];
    return openEventStream(
      `${endpoint}/log-view/stream?${filters}`,
      {
        snapshot: (data) => {
          setStreamError('');
          client.setQueryData(key, data as LogView);
        },
        append: (data) => {
          setStreamError('');
          const next = data as LogView;
          client.setQueryData<LogView>(key, (previous) => ({
            ...next,
            log: (previous?.log ?? '') + next.log,
          }));
        },
      },
      setStreamError,
    );
  }, [
    auto,
    rangeReady,
    client,
    id,
    period,
    dates,
    endpoint,
    filters,
    reconnect,
  ]);
  const data = query.data;
  const {
    ref: output,
    onScroll,
    reset,
  } = useLogScroll<HTMLPreElement>(data?.log);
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
                onClick={() => {
                  if (auto) setReconnect((value) => value + 1);
                  else void query.refetch();
                }}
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
                    if (rangeReady && !auto) await query.refetch();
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
                  setPeriod('3');
                  reset();
                  setAuto(true);
                } finally {
                  setStarting(false);
                }
              }}
            >
              {translate('ui.mission_implementation')}
            </Button>
          </Space>
          <Segmented
            value={period}
            onChange={(value) => {
              reset();
              setPeriod(value);
            }}
            options={[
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
        {auto && streamError && rangeReady && (
          <Alert type="warning" message={streamError} showIcon />
        )}
        {!auto && query.error && (
          <Alert type="error" message={query.error.message} showIcon />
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
        ) : query.isPending && !(auto && streamError) ? (
          <Skeleton active />
        ) : (
          (() => {
            const logNode = (
              <div
                className={[
                  'panel-log-box-host',
                  fullscreen && 'panel-log-box-host--fullscreen',
                ]
                  .filter(Boolean)
                  .join(' ')}
              >
                {(!md || fullscreen) && (
                  <button
                    type="button"
                    className="panel-log-fullscreen-btn"
                    aria-label={
                      fullscreen
                        ? translate('ui.exit_full_screen_of_the_log')
                        : translate('ui.full_screen_view_log')
                    }
                    onClick={() => setFullscreen((v) => !v)}
                  >
                    {fullscreen ? (
                      <Minimize2 size={14} strokeWidth={2} />
                    ) : (
                      <Maximize2 size={14} strokeWidth={2} />
                    )}
                    <span>
                      {fullscreen
                        ? translate('ui.exit_full_screen')
                        : translate('ui.fullscreen')}
                    </span>
                  </button>
                )}
                <pre
                  ref={output}
                  aria-label={translate('ui.task_log')}
                  tabIndex={0}
                  className="panel-scroll-box"
                  onScroll={onScroll}
                  style={{
                    margin: 0,
                    background: TERMINAL_COLORS.background,
                    color: TERMINAL_COLORS.foreground,
                    fontFamily: MONO_FONT,
                    padding: SPACING.md,
                    paddingTop: fullscreen ? 52 : SPACING.md,
                    borderRadius: fullscreen ? 0 : 14,
                    height: fullscreen ? '100%' : 'min(56vh, 580px)',
                    flex: fullscreen ? 1 : undefined,
                    minHeight: fullscreen ? 0 : undefined,
                    overflow: 'auto',
                    overscrollBehavior: 'contain',
                    WebkitOverflowScrolling: 'touch',
                    touchAction: 'pan-y',
                    whiteSpace: 'pre-wrap',
                    overflowWrap: 'anywhere',
                  }}
                >
                  {data?.log || translate('ui.no_log_for_selected_period')}
                </pre>
              </div>
            );
            return fullscreen && typeof document !== 'undefined'
              ? createPortal(logNode, document.body)
              : logNode;
          })()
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
