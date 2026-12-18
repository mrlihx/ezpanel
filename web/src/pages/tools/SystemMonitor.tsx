import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  DatePicker,
  Empty,
  Flex,
  Form,
  InputNumber,
  Modal,
  Popover,
  Radio,
  Select,
  Skeleton,
  Switch,
  Table,
  Typography,
  theme,
} from 'antd';
import { BarChart3, RefreshCw } from 'lucide-react';
import dayjs, { type Dayjs } from 'dayjs';
import ReactECharts from 'echarts-for-react/esm/core';
import * as echarts from 'echarts/core';
import { LineChart } from 'echarts/charts';
import {
  DataZoomSliderComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import { request } from '../../api/client';
import type { Point } from '../../api/sysinfo';
import { t } from '../../i18n';
import { useAuth } from '../../stores/auth';
import { CHART_COLORS, LAYOUT, SPACING } from '../../styles/tokens';
import { bytes } from '../dashboard/format';
import { timeSeriesSlider } from '../../components/timeSeriesSlider';
import MonitorReportDialog from './MonitorReportDialog';

echarts.use([
  LineChart,
  DataZoomSliderComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
]);

const endpoint = '/api/toolbox/monitor';
type Settings = { enabled: boolean; retentionDays: number };
type Status = Settings & { size: number; writeFailed: boolean };
type Sample = Point & {
  load5: number | null;
  load15: number | null;
  rootPercent: number | null;
  networks: (Point['networks'][number] & { ip?: string })[];
};
type Preset = 'today' | 'yesterday' | 'week' | 'custom';
type Metric = 'usage' | 'load' | 'cpu' | 'memory' | 'disk' | 'network';
type RateUnit = 'KB' | 'MB' | 'GB';
type TrafficDay = { date: string; up: number; down: number };
const rateUnits: { value: RateUnit; label: string }[] = [
  { value: 'KB', label: 'KB/s' },
  { value: 'MB', label: 'MB/s' },
  { value: 'GB', label: 'GB/s' },
];
const divisors: Record<RateUnit, number> = {
  KB: 1024,
  MB: 1024 ** 2,
  GB: 1024 ** 3,
};
const trafficUnits = ['KB', 'MB', 'GB', 'TB'];
const rateNumber = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 2,
});

function trafficBytes(value: number) {
  let unit = 0;
  let amount = value / 1024;
  while (amount >= 1024 && unit < trafficUnits.length - 1) {
    amount /= 1024;
    unit++;
  }
  return `${rateNumber.format(amount)} ${trafficUnits[unit]}`;
}

export default function SystemMonitor() {
  const admin = useAuth((state) => state.user?.role === 'admin');
  const client = useQueryClient();
  const { modal, message } = App.useApp();
  const [form] = Form.useForm<Pick<Settings, 'retentionDays'>>();
  const [refreshing, setRefreshing] = useState(false);
  const [reportOpen, setReportOpen] = useState(false);
  const status = useQuery({
    queryKey: ['system-monitor'],
    queryFn: ({ signal }) =>
      request<Status>(endpoint, { signal, silentError: true }),
    refetchInterval: 60000,
  });
  const refresh = () =>
    Promise.all([
      client.invalidateQueries({ queryKey: ['system-monitor'] }),
      client.invalidateQueries({ queryKey: ['system-monitor-history'] }),
      client.invalidateQueries({ queryKey: ['system-monitor-traffic'] }),
    ]);
  const save = useMutation({
    mutationFn: (data: Partial<Settings>) =>
      request<Settings>(endpoint, { method: 'PUT', data }),
    onSuccess: async (settings) => {
      client.setQueryData<Status>(['system-monitor'], (old) =>
        old ? { ...old, ...settings } : old,
      );
      await refresh();
      void message.success(t('ui.settings_saved'));
    },
  });
  const clear = useMutation({
    mutationFn: () => request(endpoint + '/history', { method: 'DELETE' }),
    onSuccess: async () => {
      await refresh();
      void message.success(t('ui.monitor_history_cleared'));
    },
  });

  if (status.isPending) return <Skeleton active />;
  if (!status.data)
    return (
      <Alert
        type="error"
        message={status.error.message}
        action={
          <Button onClick={() => void status.refetch()}>{t('ui.retry')}</Button>
        }
      />
    );

  const { enabled, retentionDays, size, writeFailed } = status.data;
  return (
    <div className="system-monitor">
      {reportOpen && (
        <MonitorReportDialog onClose={() => setReportOpen(false)} />
      )}
      <Card size="small">
        <Form
          form={form}
          layout="inline"
          className="system-monitor-settings"
          initialValues={{ retentionDays }}
          colon={false}
          onFinish={({ retentionDays }) => save.mutate({ retentionDays })}
        >
          <Form.Item label={t('ui.monitor_long_enabled')}>
            <Switch
              aria-label={t('ui.monitor_long_enabled')}
              checked={
                save.isPending ? (save.variables.enabled ?? enabled) : enabled
              }
              loading={save.isPending && save.variables.enabled !== undefined}
              disabled={!admin || save.isPending}
              onChange={(enabled) => save.mutate({ enabled })}
            />
          </Form.Item>
          <Form.Item label={t('ui.days_to_keep_logs')}>
            <Flex align="center" gap={8}>
              <Form.Item
                noStyle
                name="retentionDays"
                rules={[
                  {
                    required: true,
                    type: 'integer',
                    min: 1,
                    max: 365,
                    message: t('ui.monitor_retention_range'),
                  },
                ]}
              >
                <InputNumber
                  aria-label={t('ui.days_to_keep_logs')}
                  min={1}
                  max={365}
                  precision={0}
                  disabled={!admin || save.isPending}
                />
              </Form.Item>
              {admin && (
                <>
                  <Button
                    type="primary"
                    htmlType="submit"
                    disabled={save.isPending}
                    loading={
                      save.isPending &&
                      save.variables.retentionDays !== undefined
                    }
                  >
                    {t('ui.save')}
                  </Button>
                  <Button onClick={() => setReportOpen(true)}>
                    {t('ui.monitor_report_title')}
                  </Button>
                </>
              )}
            </Flex>
          </Form.Item>
          <Form.Item label={t('ui.monitor_log_size')}>
            <Typography.Text>{bytes(size)}</Typography.Text>
          </Form.Item>
          {admin && (
            <Form.Item>
              <Button
                danger
                loading={clear.isPending}
                disabled={size === 0}
                onClick={() =>
                  modal.confirm({
                    title: t('ui.monitor_clear_history'),
                    content: t('ui.monitor_clear_confirm'),
                    onOk: () => clear.mutateAsync(),
                  })
                }
              >
                {t('ui.monitor_clear_history')}
              </Button>
            </Form.Item>
          )}
          <Form.Item>
            <Typography.Text type="secondary">
              {t(enabled ? 'ui.monitor_one_minute' : 'ui.monitor_one_hour')}
            </Typography.Text>
          </Form.Item>
          <Form.Item className="system-monitor-refresh">
            <Button
              aria-label={t('ui.refresh')}
              icon={<RefreshCw size={16} />}
              loading={refreshing}
              onClick={async () => {
                setRefreshing(true);
                try {
                  await refresh();
                } finally {
                  setRefreshing(false);
                }
              }}
            />
          </Form.Item>
        </Form>
        {writeFailed && (
          <Alert
            style={{ marginTop: 12 }}
            type="warning"
            showIcon
            message={t('ui.monitor_log_write_failed')}
          />
        )}
      </Card>
      <Card size="small">
        <div className="system-monitor-grid">
          <Trend
            metric="usage"
            title={t('ui.monitor_resource_usage')}
            enabled={enabled}
          />
          <Trend
            metric="load"
            title={t('ui.monitor_load_details')}
            enabled={enabled}
          />
        </div>
      </Card>
      <div className="system-monitor-grid">
        <Card size="small">
          <Trend metric="cpu" title="CPU" enabled={enabled} />
        </Card>
        <Card size="small">
          <Trend metric="memory" title={t('ui.memory')} enabled={enabled} />
        </Card>
        <Card size="small">
          <Trend
            metric="disk"
            title={t('ui.monitor_disk_io')}
            enabled={enabled}
          />
        </Card>
        <Card size="small">
          <Trend
            metric="network"
            title={t('ui.monitor_network_io')}
            enabled={enabled}
          />
        </Card>
      </div>
    </div>
  );
}

const periods = [
  { value: 'yesterday', label: t('ui.monitor_yesterday') },
  { value: 'today', label: t('ui.monitor_today') },
  { value: 'week', label: t('ui.last_7_days_2') },
  { value: 'custom', label: t('ui.monitor_custom_time') },
];

function Trend({
  metric,
  title,
  enabled,
}: {
  metric: Metric;
  title: string;
  enabled: boolean;
}) {
  const { token } = theme.useToken();
  const [preset, setPreset] = useState<Preset>('today');
  const [custom, setCustom] = useState<[Dayjs, Dayjs]>();
  const [device, setDevice] = useState('');
  const [unit, setUnit] = useState<RateUnit>('KB');
  const [customOpen, setCustomOpen] = useState(false);
  const [trafficOpen, setTrafficOpen] = useState(false);
  const [liveZoom, setLiveZoom] = useState({
    start: (55 / 60) * 100,
    end: 100,
  });
  const today = dayjs().startOf('day');
  const start = !enabled
    ? 0
    : preset === 'custom'
      ? custom?.[0].valueOf()
      : today
          .subtract(
            preset === 'week' ? 6 : preset === 'yesterday' ? 1 : 0,
            'day',
          )
          .valueOf();
  const end = !enabled
    ? 0
    : preset === 'custom'
      ? custom?.[1].valueOf()
      : today
          .add(preset === 'yesterday' ? 0 : 1, 'day')
          .subtract(1, 'millisecond')
          .valueOf();
  const history = useQuery({
    queryKey: ['system-monitor-history', enabled, start, end],
    queryFn: ({ signal }) =>
      request<Sample[]>(endpoint + '/history', {
        params: { start, end },
        signal,
        silentError: true,
      }),
    enabled: start !== undefined && end !== undefined,
    staleTime: enabled ? 30000 : 2500,
    refetchInterval: () =>
      !enabled ? 3000 : end !== undefined && end >= Date.now() ? 60000 : false,
  });
  const points = history.data ?? [];
  const devices = new Map<string, string>();
  if (metric === 'disk' || metric === 'network') {
    for (const point of points) {
      for (const item of metric === 'disk'
        ? (point.diskIO ?? [])
        : (point.networks ?? [])) {
        devices.set(
          item.name,
          'ip' in item && item.ip ? item.name + ' · ' + item.ip : item.name,
        );
      }
    }
  }
  const selected = devices.has(device) ? device : '';
  const percent = metric === 'cpu' || metric === 'memory' || metric === 'usage';
  const flow = metric === 'disk' || metric === 'network';
  const showLegend = metric !== 'cpu' && metric !== 'memory';
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const traffic = useQuery({
    queryKey: ['system-monitor-traffic', zone],
    queryFn: ({ signal }) =>
      request<TrafficDay[]>(endpoint + '/traffic', {
        params: { zone },
        signal,
        silentError: true,
      }),
    enabled: trafficOpen,
  });
  const format = (value: number) =>
    percent
      ? rateNumber.format(value) + '%'
      : flow
        ? rateNumber.format(value) + ' ' + unit + '/s'
        : rateNumber.format(value);
  const lines: Record<Metric, [string, (p: Sample) => number | null][]> = {
    usage: [
      ['CPU', (p) => p.cpu],
      [t('ui.memory'), (p) => p.memPercent],
      [t('ui.root_disk'), (p) => p.rootPercent],
    ],
    load: [
      ['1 min', (p) => p.load1],
      ['5 min', (p) => p.load5],
      ['15 min', (p) => p.load15],
    ],
    cpu: [['CPU', (p) => p.cpu]],
    memory: [[t('ui.memory'), (p) => p.memPercent]],
    disk: [
      [
        t('ui.read'),
        (p) =>
          selected
            ? (p.diskIO?.find((item) => item.name === selected)?.read ?? null)
            : p.diskRead,
      ],
      [
        t('ui.write'),
        (p) =>
          selected
            ? (p.diskIO?.find((item) => item.name === selected)?.write ?? null)
            : p.diskWrite,
      ],
    ],
    network: [
      [
        t('ui.upload_3'),
        (p) =>
          selected
            ? (p.networks?.find((item) => item.name === selected)?.up ?? null)
            : p.netUp,
      ],
      [
        t('ui.download_2'),
        (p) =>
          selected
            ? (p.networks?.find((item) => item.name === selected)?.down ?? null)
            : p.netDown,
      ],
    ],
  };
  return (
    <section className="system-monitor-trend">
      <Flex align="center" justify="space-between" gap={8} wrap>
        <Flex align="center" gap={8} wrap>
          <Typography.Text strong>{title}</Typography.Text>
          {flow && (
            <>
              <Select
                size="small"
                aria-label={title}
                className="system-monitor-device"
                value={selected}
                onChange={setDevice}
                popupMatchSelectWidth={metric !== 'network'}
                optionRender={
                  metric === 'network'
                    ? (option) => (
                        <span className="system-monitor-network-option">
                          {option.label}
                        </span>
                      )
                    : undefined
                }
                options={[
                  { value: '', label: t('ui.all') },
                  ...Array.from(devices, ([value, label]) => ({
                    value,
                    label,
                    title: label,
                  })),
                ]}
              />
              <Select<RateUnit>
                size="small"
                aria-label={t('ui.monitor_rate_unit')}
                value={unit}
                options={rateUnits}
                onChange={setUnit}
              />
            </>
          )}
        </Flex>
        <Flex align="center" gap={6} wrap className="system-monitor-filters">
          {metric === 'network' && (
            <Button
              size="small"
              aria-label={t('ui.monitor_traffic_totals')}
              title={t('ui.monitor_traffic_totals')}
              icon={<BarChart3 size={15} />}
              onClick={() => setTrafficOpen(true)}
            />
          )}
          <Radio.Group
            size="small"
            aria-label={t('ui.monitor_time_range')}
            value={enabled ? preset : 'today'}
            disabled={!enabled}
            onChange={(event) => {
              const next = event.target.value as Preset;
              if (next !== 'custom') {
                setPreset(next);
                setCustomOpen(false);
              }
            }}
          >
            {periods.map(({ value, label }) =>
              value === 'custom' ? (
                <Popover
                  key={value}
                  placement="bottomRight"
                  trigger="click"
                  open={enabled && customOpen}
                  onOpenChange={(open) => setCustomOpen(enabled && open)}
                  destroyOnHidden
                  content={
                    <MonitorTimeRange
                      value={custom}
                      onCancel={() => setCustomOpen(false)}
                      onApply={(range) => {
                        setCustom(range);
                        setPreset('custom');
                        setCustomOpen(false);
                      }}
                    />
                  }
                >
                  <Radio.Button
                    value={value}
                    title={custom
                      ?.map((date) => date.format('YYYY-MM-DD HH:mm'))
                      .join(' – ')}
                  >
                    {label}
                  </Radio.Button>
                </Popover>
              ) : (
                <Radio.Button key={value} value={value}>
                  {label}
                </Radio.Button>
              ),
            )}
          </Radio.Group>
        </Flex>
      </Flex>
      {trafficOpen && (
        <Modal
          open
          title={t('ui.monitor_traffic_totals')}
          footer={null}
          onCancel={() => setTrafficOpen(false)}
        >
          <Flex vertical gap={12}>
            {traffic.isError && (
              <Alert
                type="error"
                message={traffic.error.message}
                action={
                  <Button
                    size="small"
                    loading={traffic.isFetching}
                    onClick={() => void traffic.refetch()}
                  >
                    {t('ui.retry')}
                  </Button>
                }
              />
            )}
            <Table<TrafficDay>
              rowKey="date"
              size="small"
              loading={traffic.isFetching}
              dataSource={traffic.data ?? []}
              columns={[
                { title: t('ui.monitor_traffic_date'), dataIndex: 'date' },
                {
                  title: t('ui.upload_3'),
                  dataIndex: 'up',
                  align: 'right',
                  render: trafficBytes,
                },
                {
                  title: t('ui.download_2'),
                  dataIndex: 'down',
                  align: 'right',
                  render: trafficBytes,
                },
              ]}
            />
          </Flex>
        </Modal>
      )}
      <div
        className="system-monitor-chart-body"
        style={{ height: LAYOUT.chartHeight }}
      >
        {history.isError ? (
          <Alert
            type="error"
            message={history.error.message}
            action={
              <Button onClick={() => void history.refetch()}>
                {t('ui.retry')}
              </Button>
            }
          />
        ) : history.isLoading ? (
          <Skeleton active />
        ) : !points.length ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={t('ui.monitor_no_samples')}
          />
        ) : (
          <ReactECharts
            key={`${enabled}:${start}:${end}`}
            echarts={echarts}
            style={{ height: '100%' }}
            onEvents={
              enabled
                ? undefined
                : {
                    datazoom: ({
                      start,
                      end,
                    }: {
                      start: number;
                      end: number;
                    }) => setLiveZoom({ start, end }),
                  }
            }
            option={{
              color: CHART_COLORS,
              textStyle: {
                color: token.colorText,
                fontFamily: token.fontFamily,
              },
              tooltip: {
                trigger: 'axis',
                renderMode: 'richText',
                valueFormatter: (value: number | string) =>
                  typeof value === 'number' ? format(value) : '—',
              },
              legend: {
                show: showLegend,
                top: 0,
                left: SPACING.xs,
                selectedMode: 'multiple',
                textStyle: { color: token.colorTextSecondary },
              },
              grid: {
                left: SPACING.xs,
                right: SPACING.lg,
                top: showLegend ? SPACING.xxl : SPACING.lg,
                bottom: 36,
                containLabel: true,
              },
              dataZoom: {
                ...timeSeriesSlider(token),
                ...(!enabled ? liveZoom : {}),
                ...(enabled && preset !== 'today'
                  ? {
                      labelFormatter: (value: number) =>
                        dayjs(value).format('MM-DD HH:mm'),
                    }
                  : {}),
              },
              xAxis: {
                type: 'time',
                ...(!enabled
                  ? {
                      min:
                        Date.parse(points[points.length - 1].ts) -
                        60 * 60 * 1000,
                      max: Date.parse(points[points.length - 1].ts),
                    }
                  : {}),
                axisLabel: {
                  color: token.colorTextSecondary,
                  hideOverlap: true,
                },
              },
              yAxis: {
                type: 'value',
                min: 0,
                max: percent ? 100 : undefined,
                axisLabel: {
                  color: token.colorTextSecondary,
                  formatter: (value: number) =>
                    percent
                      ? value + '%'
                      : flow
                        ? rateNumber.format(value) + ' ' + unit + '/s'
                        : String(value),
                },
                splitLine: { lineStyle: { color: token.colorBorderSecondary } },
              },
              series: lines[metric].map(([name, read], index) => ({
                name,
                type: 'line',
                showSymbol: points.length === 1,
                smooth: true,
                areaStyle: {
                  color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
                    { offset: 0, color: CHART_COLORS[index] + '30' },
                    { offset: 1, color: CHART_COLORS[index] + '04' },
                  ]),
                },
                data: points.map((point) => {
                  const value = read(point);
                  return [
                    Date.parse(point.ts),
                    flow && value != null ? value / divisors[unit] : value,
                  ];
                }),
              })),
            }}
          />
        )}
      </div>
    </section>
  );
}

function MonitorTimeRange({
  value,
  onCancel,
  onApply,
}: {
  value?: [Dayjs, Dayjs];
  onCancel: () => void;
  onApply: (range: [Dayjs, Dayjs]) => void;
}) {
  const [range, setRange] = useState<[Dayjs, Dayjs]>(
    () => value ?? [dayjs().subtract(6, 'hour'), dayjs()],
  );
  const quickRanges: { label: string; range: () => [Dayjs, Dayjs] }[] = [
    {
      label: t('ui.last_1_hour'),
      range: () => [dayjs().subtract(1, 'hour'), dayjs()],
    },
    {
      label: t('ui.last_6_hours'),
      range: () => [dayjs().subtract(6, 'hour'), dayjs()],
    },
    {
      label: t('ui.last_24_hours'),
      range: () => [dayjs().subtract(24, 'hour'), dayjs()],
    },
    {
      label: t('ui.last_3_days'),
      range: () => [dayjs().subtract(3, 'day'), dayjs()],
    },
  ];
  const valid = Boolean(
    range?.[0] && range?.[1] && !range[1].isBefore(range[0]),
  );

  return (
    <Flex vertical gap={10} className="system-monitor-range-panel">
      <Flex gap={6} wrap>
        {quickRanges.map((item) => (
          <Button
            key={item.label}
            size="small"
            onClick={() => onApply(item.range())}
          >
            {item.label}
          </Button>
        ))}
      </Flex>
      <DatePicker.RangePicker
        style={{ width: '100%' }}
        placement="bottomRight"
        showTime={{ format: 'HH:mm' }}
        format="YYYY-MM-DD HH:mm"
        allowClear={false}
        needConfirm={false}
        value={range}
        disabledDate={(date) => date.isAfter(dayjs(), 'day')}
        getPopupContainer={(trigger) => trigger.parentElement ?? document.body}
        onChange={(next) => {
          if (next?.[0] && next[1]) {
            setRange([next[0], next[1]]);
          }
        }}
      />
      <Flex justify="end" gap={8}>
        <Button size="small" onClick={onCancel}>
          {t('ui.cancel')}
        </Button>
        <Button
          size="small"
          type="primary"
          disabled={!valid}
          onClick={() => {
            if (valid) onApply(range);
          }}
        >
          {t('ui.confirm')}
        </Button>
      </Flex>
    </Flex>
  );
}
