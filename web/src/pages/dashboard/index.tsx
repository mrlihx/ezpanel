import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Col,
  Descriptions,
  Empty,
  Flex,
  Progress,
  Row,
  Segmented,
  Select,
  Skeleton,
  Space,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import copy from 'copy-to-clipboard';
import {
  Activity,
  Boxes,
  ChevronRight,
  Code,
  Cpu,
  Database,
  Folder,
  Globe,
  HardDrive,
  MemoryStick,
} from 'lucide-react';
import ReactECharts from 'echarts-for-react/esm/core';
import * as echarts from 'echarts/core';
import { LineChart } from 'echarts/charts';
import {
  DataZoomSliderComponent,
  GridComponent,
  TooltipComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  historyPoints,
  overview,
  summary,
  type Point,
  type MonitorFrame,
  type MonitorNetworkFeed,
  type MonitorNetworkFilter,
  type MonitorProcessFilter,
  type Summary,
} from '../../api/sysinfo';
import { useWebSocket } from '../../hooks/useWebSocket';
import {
  CHART_COLORS,
  FONT_SIZE,
  LAYOUT,
  SPACING,
  getUsageLevel,
} from '../../styles/tokens';
import Processes from './Processes';
import NetworkDetails from './NetworkDetails';
import ResourcePopover, { type ResourceKind } from './ResourceDetails';
import SystemBar from './SystemBar';
import { bytes, number } from './format';
import './dashboard.css';
import PluginWidgets from './PluginWidgets';

echarts.use([
  LineChart,
  GridComponent,
  TooltipComponent,
  DataZoomSliderComponent,
  CanvasRenderer,
]);

const historySpan = 60 * 60 * 1000;
const initialSpan = 5 * 60 * 1000;
type TimeRange = { start: number; end: number };
type TimeSelection = TimeRange & { followLatest: boolean; history?: TimeRange };

export default function Dashboard() {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const client = useQueryClient();
  const [processFilter, setProcessFilter] = useState<MonitorProcessFilter>();
  const [processStreamFailed, setProcessStreamFailed] = useState(false);
  const [networkFilter, setNetworkFilter] = useState<MonitorNetworkFilter>();
  const [networkFeed, setNetworkFeed] = useState<MonitorNetworkFeed>();
  const [livePoints, setLivePoints] = useState<Point[]>([]);
  const [selection, setSelection] = useState<TimeSelection>();
  const [monitor, setMonitor] = useState('traffic');
  const [trafficView, setTrafficView] = useState('trend');
  const [diskView, setDiskView] = useState('io');
  const [network, setNetwork] = useState('');
  const [disk, setDisk] = useState('');
  const dragging = useRef(false);
  useEffect(() => {
    const stopDragging = () => {
      dragging.current = false;
    };
    window.addEventListener('pointerup', stopDragging, true);
    window.addEventListener('pointercancel', stopDragging, true);
    return () => {
      window.removeEventListener('pointerup', stopDragging, true);
      window.removeEventListener('pointercancel', stopDragging, true);
    };
  }, []);
  const receive = useCallback(
    (frame: MonitorFrame) => {
      const point = frame.point;
      if (point) {
        const ts = Date.parse(point.ts);
        const cutoff = ts - historySpan;
        setLivePoints((previous) => {
          const last = previous.at(-1);
          if (last && Date.parse(last.ts) >= ts) return previous;
          const first = previous.findIndex(
            (item) => Date.parse(item.ts) >= cutoff,
          );
          return first < 0 ? [point] : [...previous.slice(first), point];
        });
      }
      if (frame.overview) client.setQueryData(['sysinfo'], frame.overview);
      if (frame.processError || frame.top)
        setProcessStreamFailed(frame.processError === true);
      if (frame.top) {
        client.setQueryData(['processes', 'top', 'cpu'], frame.top.cpu);
        client.setQueryData(['processes', 'top', 'mem'], frame.top.mem);
      }
      if (frame.processes) {
        const { filter, list } = frame.processes;
        client.setQueryData(['processes', filter.sort, filter.keyword], list);
      }
      if (frame.network) {
        const { filter, list, detail } = frame.network;
        if (list)
          client.setQueryData(
            [
              'network-processes',
              filter.keyword,
              { page: filter.page, pageSize: filter.pageSize },
            ],
            list,
          );
        if (detail)
          client.setQueryData(
            [
              'network-process-detail',
              filter.pid,
              filter.started,
              { page: filter.detailPage, pageSize: filter.detailPageSize },
            ],
            detail,
          );
        setNetworkFeed(frame.network);
      }
    },
    [client],
  );
  const subscription = JSON.stringify({
    processes: monitor === 'process' ? processFilter : undefined,
    network:
      monitor === 'traffic' && trafficView === 'details'
        ? networkFilter
        : undefined,
  });
  const connection = useWebSocket<MonitorFrame>(
    '/ws/sysinfo?view=dashboard',
    receive,
    subscription,
  );
  const connected = connection === 'connected';
  const processLive = connected && !processStreamFailed;
  const info = useQuery({
    queryKey: ['sysinfo'],
    queryFn: ({ signal }) => overview(signal),
    enabled: !connected,
  });
  const counts = useQuery({
    queryKey: ['sysinfo-summary'],
    queryFn: ({ signal }) => summary(signal),
    refetchInterval: (query) => (query.state.error ? false : 60000),
  });
  const latest = livePoints.at(-1);
  const domainEnd = latest ? Date.parse(latest.ts) : 0;
  const domainStart = domainEnd - historySpan;
  const activeSelection =
    selection && (selection.followLatest || selection.end > domainStart)
      ? selection
      : undefined;
  const end =
    activeSelection && !activeSelection.followLatest
      ? activeSelection.end
      : domainEnd;
  const start = Math.max(
    domainStart,
    activeSelection && !activeSelection.followLatest
      ? activeSelection.start
      : end -
          (activeSelection
            ? activeSelection.end - activeSelection.start
            : initialSpan),
  );
  const historyRange = activeSelection?.history;
  const history = useQuery({
    queryKey: ['sysinfo-history', historyRange],
    queryFn: ({ signal }) => historyPoints(historyRange!, signal),
    enabled: !!historyRange,
  });
  const points = history.data?.length
    ? [...history.data, ...livePoints]
    : livePoints;
  const data = info.data;
  if (!data)
    return info.isError ? (
      <Alert
        type="error"
        message={translate('ui.could_not_load_server_information')}
        action={
          <Button onClick={() => void info.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    ) : (
      <Skeleton active />
    );

  const live = connected ? latest : undefined;
  const currentLoad = live?.load1 ?? data.load?.l1;
  const memoryPercent = live?.memPercent ?? data.mem?.usedPercent;
  const root = data.disks.find((disk) => disk.mount === '/');
  // 负载是排队任务数；圆环按核心数折算，原始负载仍单独展示。
  const loadPercent =
    currentLoad !== undefined && currentLoad !== null && data.cpu.cores
      ? (currentLoad / data.cpu.cores) * 100
      : null;
  const resources: {
    kind: ResourceKind;
    title: string;
    value: string;
    detail: string;
    progress?: number | null;
  }[] = [
    {
      kind: 'load',
      title: translate('ui.system_load'),
      value: number(currentLoad),
      detail: translate(
        'ui.1_5_15_minutes',
        number(currentLoad),
        number(data.load?.l5),
        number(data.load?.l15),
      ),
      progress: loadPercent,
    },
    {
      kind: 'cpu',
      title: 'CPU',
      value: t('ui.cores', data.cpu.cores ?? '--'),
      detail: data.cpu.model || translate('ui.cpu_model_not_available'),
      progress: live?.cpu ?? data.cpu.usage,
    },
    {
      kind: 'memory',
      title: translate('ui.memory'),
      value: bytes(
        data.mem && memoryPercent != null
          ? Math.round((data.mem.total * memoryPercent) / 100)
          : data.mem?.used,
      ),
      detail: translate('ui.total_3', bytes(data.mem?.total)),
      progress: memoryPercent,
    },
    {
      kind: 'disk',
      title: translate('ui.root_disk'),
      value: bytes(root?.used),
      detail: translate('ui.total_3', bytes(root?.total)),
      progress: root?.usedPercent,
    },
  ];
  const diskHighUsage =
    (root?.usedPercent ?? 0) >= 85 ||
    (data.disks ?? []).some((diskItem) => (diskItem.usedPercent ?? 0) >= 85);
  const summaryItems: {
    key: keyof Summary;
    title: string;
    route?: string;
    note?: string;
  }[] = [
    { key: 'websites', title: translate('ui.websites'), route: '/websites' },
    {
      key: 'databases',
      title: translate('ui.databases_2'),
      route: '/databases',
      note: translate(
        'ui.total_number_of_registered_database_servers_operating_library',
      ),
    },
    {
      key: 'docker',
      title: translate('ui.docker_container'),
      route: '/docker/containers',
      note: translate(
        'ui.containing_running_containers_with_stopped_containers',
      ),
    },
    { key: 'crons', title: translate('ui.scheduled_tasks'), route: '/crons' },
  ];
  const selectedNetwork = latest?.networks.find(
    (item) => item.name === network,
  );
  const traffic = network
    ? {
        up: selectedNetwork?.up,
        down: selectedNetwork?.down,
        sent: selectedNetwork?.sent,
        recv: selectedNetwork?.recv,
      }
    : {
        up: latest?.netUp,
        down: latest?.netDown,
        sent: latest?.netSent,
        recv: latest?.netRecv,
      };
  const selectedDisk = latest?.diskIO?.find((item) => item.name === disk);
  const diskMetrics = disk
    ? selectedDisk
    : {
        read: latest?.diskRead,
        write: latest?.diskWrite,
        readOps: latest?.diskReadOps,
        writeOps: latest?.diskWriteOps,
        latency: latest?.diskLatency,
        readLatency: latest?.diskReadLatency,
        writeLatency: latest?.diskWriteLatency,
      };
  const series =
    monitor === 'cpu'
      ? [{ name: 'CPU', values: points.map((point) => point.cpu) }]
      : monitor === 'memory'
        ? [
            {
              name: t('ui.memory'),
              values: points.map((point) => point.memPercent),
            },
          ]
        : monitor === 'disk'
          ? [
              {
                name: t('ui.read'),
                values: points.map((point) =>
                  disk
                    ? (point.diskIO?.find((item) => item.name === disk)?.read ??
                      null)
                    : point.diskRead,
                ),
              },
              {
                name: t('ui.write'),
                values: points.map((point) =>
                  disk
                    ? (point.diskIO?.find((item) => item.name === disk)
                        ?.write ?? null)
                    : point.diskWrite,
                ),
              },
            ]
          : [
              {
                name: t('ui.upload_3'),
                values: points.map((point) =>
                  network
                    ? (point.networks.find((item) => item.name === network)
                        ?.up ?? null)
                    : point.netUp,
                ),
              },
              {
                name: t('ui.download_2'),
                values: points.map((point) =>
                  network
                    ? (point.networks.find((item) => item.name === network)
                        ?.down ?? null)
                    : point.netDown,
                ),
              },
            ];
  const percentMetric = monitor === 'cpu' || monitor === 'memory';
  const release =
    data.release ||
    [data.platformName || data.platform || data.os, data.platformVersion]
      .filter(Boolean)
      .join(' ') ||
    '--';

  return (
    <Space
      className="overview-content"
      direction="vertical"
      size={SPACING.lg}
      style={{ width: '100%' }}
    >
      <SystemBar data={data} release={release} />
      {info.isError && (
        <Alert
          type="warning"
          message={translate(
            'ui.server_information_update_failed_to_display_last_data',
          )}
        />
      )}
      <Row gutter={[SPACING.lg, SPACING.lg]}>
        {resources.map((item) => {
          const iconMap = {
            load: {
              icon: <Activity size={18} strokeWidth={2} />,
              cls: 'apple-res-icon--blue',
            },
            cpu: {
              icon: <Cpu size={18} strokeWidth={2} />,
              cls: 'apple-res-icon--purple',
            },
            memory: {
              icon: <MemoryStick size={18} strokeWidth={2} />,
              cls: 'apple-res-icon--green',
            },
            disk: {
              icon: <HardDrive size={18} strokeWidth={2} />,
              cls: 'apple-res-icon--orange',
            },
          }[item.kind];
          return (
            <Col xs={24} sm={12} xl={6} key={item.kind}>
              <ResourcePopover
                kind={item.kind}
                title={item.title}
                data={data}
                root={root}
                live={processLive}
              >
                <Card size="small" className="apple-resource-card">
                  <Flex
                    justify="space-between"
                    align="flex-end"
                    gap={SPACING.md}
                    style={{
                      minHeight: `var(--overview-resource-height, ${LAYOUT.dashboardResourceHeight}px)`,
                    }}
                  >
                    <Space
                      direction="vertical"
                      size={4}
                      style={{ minWidth: 0 }}
                    >
                      <Flex align="center" gap={8} style={{ marginBottom: 4 }}>
                        <span className={`apple-res-icon ${iconMap.cls}`}>
                          {iconMap.icon}
                        </span>
                        <Typography.Text
                          type="secondary"
                          style={{ fontSize: 13, fontWeight: 500 }}
                        >
                          {item.title}
                        </Typography.Text>
                        {item.kind === 'disk' && diskHighUsage && (
                          <Link
                            to="/tools/cleanup"
                            onClick={(e) => e.stopPropagation()}
                            style={{
                              fontSize: 12,
                              fontWeight: 500,
                              color: token.colorError,
                              marginLeft: 2,
                            }}
                          >
                            {translate('ui.clean_it_up')}
                          </Link>
                        )}
                      </Flex>
                      <Typography.Text
                        strong
                        style={{
                          fontSize: FONT_SIZE.statistic,
                          fontWeight: 700,
                          letterSpacing: '-0.03em',
                          lineHeight: 1.2,
                          fontVariantNumeric: 'tabular-nums',
                        }}
                      >
                        {item.value}
                      </Typography.Text>
                      <Typography.Text
                        type="secondary"
                        style={{
                          fontSize: FONT_SIZE.auxiliary,
                          color: token.colorTextTertiary,
                          overflowWrap: 'anywhere',
                        }}
                      >
                        {item.detail}
                      </Typography.Text>
                    </Space>
                    <Progress
                      type="circle"
                      size={LAYOUT.dashboardRingSize}
                      strokeWidth={9}
                      strokeLinecap="round"
                      percent={
                        item.progress == null ? 0 : Math.min(item.progress, 100)
                      }
                      strokeColor={
                        item.progress == null
                          ? token.colorTextQuaternary
                          : token[getUsageLevel(item.progress)]
                      }
                      trailColor={token.colorFillSecondary}
                      format={() => number(item.progress, '%')}
                      style={{ flexShrink: 0, alignSelf: 'center' }}
                    />
                  </Flex>
                </Card>
              </ResourcePopover>
            </Col>
          );
        })}
      </Row>
      <PluginWidgets />
      <Card title={translate('ui.overview_2')} size="small">
        {counts.isError && (
          <Alert
            type="warning"
            message={translate('ui.overview_number_update_failed')}
            action={
              <Button size="small" onClick={() => void counts.refetch()}>
                {translate('ui.retry')}
              </Button>
            }
            style={{ marginBottom: SPACING.lg }}
          />
        )}
        <Row gutter={[SPACING.xl, SPACING.lg]}>
          {summaryItems.map((item) => {
            const count = counts.data?.[item.key];
            const inner = (
              <Flex gap={10} align="baseline" className="apple-count-inner">
                <Typography.Text
                  strong
                  style={{
                    fontSize: 26,
                    fontWeight: 700,
                    letterSpacing: '-0.03em',
                    fontVariantNumeric: 'tabular-nums',
                    lineHeight: 1.1,
                  }}
                >
                  {counts.isPending ? '…' : (count?.value ?? '--')}
                </Typography.Text>
                <Typography.Text
                  type="secondary"
                  className="apple-count-title"
                  style={{ fontSize: 13.5, fontWeight: 500 }}
                >
                  {item.title}
                </Typography.Text>
                {item.route && (
                  <ChevronRight
                    size={14}
                    strokeWidth={2}
                    className="apple-count-arrow"
                  />
                )}
              </Flex>
            );
            return (
              <Col xs={12} md={6} key={item.key}>
                <Tooltip title={item.note}>
                  {item.route ? (
                    <Link
                      to={item.route}
                      className="apple-count-link"
                      aria-label={translate('ui.open_4', item.title)}
                    >
                      {inner}
                    </Link>
                  ) : (
                    <div>{inner}</div>
                  )}
                </Tooltip>
                {count?.error && (
                  <Typography.Text
                    type="secondary"
                    style={{ fontSize: FONT_SIZE.auxiliary, display: 'block' }}
                  >
                    {count.error}
                  </Typography.Text>
                )}
              </Col>
            );
          })}
        </Row>
      </Card>
      <Row gutter={[SPACING.lg, SPACING.lg]}>
        <Col xs={24} xl={16}>
          <Card className="overview-monitor">
            <Tabs
              activeKey={monitor}
              onChange={setMonitor}
              items={[
                { key: 'traffic', label: translate('ui.traffic') },
                { key: 'cpu', label: 'CPU' },
                { key: 'memory', label: translate('ui.memory') },
                { key: 'disk', label: translate('ui.disk') },
                { key: 'process', label: translate('ui.process') },
              ]}
            />
            {monitor === 'traffic' && (
              <Flex
                justify="space-between"
                align="center"
                gap={SPACING.md}
                wrap
                style={{ marginBottom: SPACING.lg }}
              >
                <Segmented
                  options={[
                    { label: translate('ui.traffic_trends'), value: 'trend' },
                    {
                      label: translate('ui.network_details'),
                      value: 'details',
                    },
                  ]}
                  value={trafficView}
                  onChange={setTrafficView}
                  aria-label={translate('ui.flow_view')}
                />
                <Space size={SPACING.sm}>
                  <Typography.Text type="secondary">
                    {translate('ui.network_interface')}
                  </Typography.Text>
                  <Select
                    aria-label={translate('ui.select_a_network_interface')}
                    disabled={trafficView !== 'trend'}
                    value={network}
                    onChange={setNetwork}
                    style={{ width: LAYOUT.dashboardNetworkSelectWidth }}
                    options={[
                      { label: translate('ui.all_interfaces'), value: '' },
                      ...(latest?.networks.map((item) => ({
                        label: item.name,
                        value: item.name,
                      })) ?? []),
                    ]}
                  />
                </Space>
              </Flex>
            )}
            {monitor === 'disk' && (
              <Flex
                justify="space-between"
                align="center"
                gap={SPACING.md}
                wrap
                style={{ marginBottom: SPACING.lg }}
              >
                <Segmented
                  options={[
                    { label: translate('ui.disk_io'), value: 'io' },
                    {
                      label: translate('ui.disk_partition'),
                      value: 'partitions',
                    },
                  ]}
                  value={diskView}
                  onChange={setDiskView}
                  aria-label={translate('ui.disk_view')}
                />
                <Space size={SPACING.sm}>
                  <Typography.Text type="secondary">
                    {translate('ui.disk')}
                  </Typography.Text>
                  <Select
                    aria-label={translate('ui.select_monitoring_disk')}
                    value={disk}
                    onChange={setDisk}
                    disabled={diskView !== 'io'}
                    style={{ width: LAYOUT.dashboardNetworkSelectWidth }}
                    options={[
                      { label: translate('ui.all_3'), value: '' },
                      ...(latest?.diskIO?.map((item) => ({
                        label: item.name,
                        value: item.name,
                      })) || []),
                    ]}
                  />
                </Space>
              </Flex>
            )}
            {monitor === 'process' ? (
              <Processes live={processLive} onFilter={setProcessFilter} />
            ) : monitor === 'traffic' && trafficView === 'details' ? (
              <NetworkDetails
                live={connected}
                onFilter={setNetworkFilter}
                feed={networkFeed}
              />
            ) : monitor === 'disk' && diskView === 'partitions' ? (
              <ContentSizedTable
                fillColumn="mount"
                size="small"
                rowKey="mount"
                pagination={false}
                dataSource={data.disks}
                columns={[
                  { title: translate('ui.mount_point'), dataIndex: 'mount' },
                  { title: translate('ui.type'), dataIndex: 'fstype' },
                  {
                    title: translate('ui.used_total'),
                    align: 'right',
                    render: (_, disk) =>
                      `${bytes(disk.used)} / ${bytes(disk.total)}`,
                  },
                  {
                    title: translate('ui.usage'),
                    dataIndex: 'usedPercent',
                    align: 'right',
                    render: (value: number) => number(value, '%'),
                  },
                ]}
              />
            ) : (
              <Space
                direction="vertical"
                size={SPACING.lg}
                style={{ width: '100%' }}
              >
                {(monitor === 'traffic' || monitor === 'disk') && (
                  <Row gutter={[SPACING.md, SPACING.sm]}>
                    {(monitor === 'traffic'
                      ? [
                          [
                            translate('ui.upload_3'),
                            `${bytes(traffic.up)}${traffic.up == null ? '' : '/s'}`,
                          ],
                          [
                            translate('ui.download_2'),
                            `${bytes(traffic.down)}${traffic.down == null ? '' : '/s'}`,
                          ],
                          [
                            translate('ui.cumulative_send'),
                            bytes(traffic.sent),
                          ],
                          [
                            translate('ui.cumulative_receipt'),
                            bytes(traffic.recv),
                          ],
                        ]
                      : [
                          [
                            translate('ui.read'),
                            `${bytes(diskMetrics?.read)}${diskMetrics?.read == null ? '' : '/s'}`,
                          ],
                          [
                            translate('ui.write'),
                            `${bytes(diskMetrics?.write)}${diskMetrics?.write == null ? '' : '/s'}`,
                          ],
                          [
                            translate(
                              'ui.number_of_readings_writings_per_second',
                            ),
                            translate(
                              'ui.ops_s',
                              diskMetrics?.readOps == null
                                ? '--'
                                : Math.round(diskMetrics.readOps),
                              diskMetrics?.writeOps == null
                                ? '--'
                                : Math.round(diskMetrics.writeOps),
                            ),
                          ],
                          [
                            translate('ui.io_delay'),
                            number(diskMetrics?.latency, ' ms'),
                          ],
                        ]
                    ).map(([label, value]) => (
                      <Col xs={12} md={6} key={label}>
                        <Space direction="vertical" size={SPACING.xs}>
                          <Typography.Text type="secondary">
                            {label}
                          </Typography.Text>
                          <Typography.Text
                            strong
                            style={{ fontVariantNumeric: 'tabular-nums' }}
                          >
                            {value}
                          </Typography.Text>
                        </Space>
                      </Col>
                    ))}
                  </Row>
                )}
                {series.length > 1 && (
                  <Space
                    size={SPACING.lg}
                    wrap
                    aria-label={translate('ui.legend')}
                  >
                    {series.map((item, index) => (
                      <Badge
                        key={item.name}
                        color={CHART_COLORS[index]}
                        text={item.name}
                      />
                    ))}
                  </Space>
                )}
                {points.length === 0 ? (
                  <Flex
                    justify="center"
                    align="center"
                    style={{ height: LAYOUT.chartHeight }}
                  >
                    <Empty
                      description={translate(
                        'ui.waiting_for_real_time_sampling',
                      )}
                    />
                  </Flex>
                ) : (
                  <div
                    className="overview-chart"
                    onPointerDownCapture={() => {
                      dragging.current = true;
                    }}
                  >
                    <ReactECharts
                      notMerge
                      echarts={echarts}
                      shouldSetOption={() => !dragging.current}
                      style={{ height: LAYOUT.chartHeight }}
                      onEvents={{
                        datazoom: ({
                          start,
                          end,
                        }: {
                          start: number;
                          end: number;
                        }) => {
                          const from = Math.round(
                            domainStart + (historySpan * start) / 100,
                          );
                          const to = Math.round(
                            domainStart + (historySpan * end) / 100,
                          );
                          const historyEnd = Math.min(
                            to,
                            Date.parse(livePoints[0].ts) - 1,
                          );
                          setSelection({
                            start: from,
                            end: to,
                            followLatest: end >= 99.99,
                            history:
                              from <= historyEnd
                                ? { start: from, end: historyEnd }
                                : undefined,
                          });
                        },
                      }}
                      option={{
                        color: CHART_COLORS.slice(0, 2),
                        textStyle: {
                          color: token.colorText,
                          fontFamily: token.fontFamily,
                        },
                        tooltip: {
                          trigger: 'axis',
                          renderMode: 'richText',
                          ...(monitor === 'disk'
                            ? {
                                formatter: (
                                  items: {
                                    dataIndex: number;
                                  }[],
                                ) => {
                                  const point = points[items[0]?.dataIndex];
                                  if (!point) return '';
                                  const metrics = disk
                                    ? point.diskIO?.find(
                                        (item) => item.name === disk,
                                      )
                                    : {
                                        read: point.diskRead,
                                        write: point.diskWrite,
                                        readOps: point.diskReadOps,
                                        writeOps: point.diskWriteOps,
                                        readLatency: point.diskReadLatency,
                                        writeLatency: point.diskWriteLatency,
                                      };
                                  return [
                                    new Date(point.ts).toLocaleTimeString(),
                                    translate(
                                      'ui.read_s',
                                      bytes(metrics?.read),
                                    ),
                                    translate(
                                      'ui.write_s',
                                      bytes(metrics?.write),
                                    ),
                                    translate(
                                      'ui.read_operations_s',
                                      metrics?.readOps == null
                                        ? '--'
                                        : Math.round(metrics.readOps),
                                    ),
                                    translate(
                                      'ui.write_operations_s',
                                      metrics?.writeOps == null
                                        ? '--'
                                        : Math.round(metrics.writeOps),
                                    ),
                                    translate(
                                      'ui.read_latency',
                                      number(metrics?.readLatency, ' ms'),
                                    ),
                                    translate(
                                      'ui.write_latency',
                                      number(metrics?.writeLatency, ' ms'),
                                    ),
                                  ].join('\n');
                                },
                              }
                            : {}),
                          backgroundColor: token.colorBgContainer,
                          borderColor: token.colorBorder,
                          textStyle: { color: token.colorText },
                          valueFormatter: (
                            value: number | null | [number, number | null],
                          ) => {
                            const metric = Array.isArray(value)
                              ? value[1]
                              : value;
                            return percentMetric
                              ? number(metric, '%')
                              : metric == null
                                ? '--'
                                : `${bytes(metric)}/s`;
                          },
                        },
                        grid: {
                          left: SPACING.xs,
                          right: SPACING.lg,
                          top: SPACING.xxl,
                          bottom: 36,
                          containLabel: true,
                        },
                        xAxis: {
                          type: 'time',
                          min: domainStart,
                          max: domainEnd,
                          axisLabel: { color: token.colorTextSecondary },
                        },
                        dataZoom: {
                          type: 'slider',
                          xAxisIndex: 0,
                          startValue: start,
                          endValue: end,
                          minValueSpan: 10_000,
                          realtime: false,
                          height: 22,
                          bottom: 4,
                          brushSelect: false,
                          borderColor: token.colorBorder,
                          backgroundColor: token.colorFillQuaternary,
                          fillerColor: token.colorPrimaryBgHover,
                          textStyle: { color: token.colorTextSecondary },
                          labelFormatter: (value: number) =>
                            new Date(value).toLocaleTimeString(),
                        },
                        yAxis: {
                          type: 'value',
                          name: percentMetric ? '%' : 'B/s',
                          axisLabel: {
                            color: token.colorTextSecondary,
                            formatter: percentMetric
                              ? '{value}%'
                              : (value: number) => bytes(value),
                          },
                          splitLine: {
                            lineStyle: { color: token.colorBorderSecondary },
                          },
                        },
                        series: series.map((item, idx) => {
                          const color = CHART_COLORS[idx] || CHART_COLORS[0];
                          return {
                            name: item.name,
                            type: 'line',
                            smooth: 0.35,
                            lineStyle: { width: 2.2, color },
                            areaStyle: {
                              color: new echarts.graphic.LinearGradient(
                                0,
                                0,
                                0,
                                1,
                                [
                                  { offset: 0, color: `${color}30` },
                                  { offset: 1, color: `${color}02` },
                                ],
                              ),
                            },
                            showSymbol: points.length === 1,
                            connectNulls: false,
                            data: item.values.map((value, index) => [
                              Date.parse(points[index].ts),
                              value,
                            ]),
                          };
                        }),
                      }}
                    />
                  </div>
                )}
                {historyRange &&
                  (history.isError ? (
                    <Alert
                      type="warning"
                      message={translate(
                        'ui.historical_sampling_failed_to_load',
                      )}
                      action={
                        <Button
                          size="small"
                          onClick={() => void history.refetch()}
                        >
                          {translate('ui.retry')}
                        </Button>
                      }
                    />
                  ) : history.isPending || history.data.length === 0 ? (
                    <Typography.Text type="secondary">
                      {history.isPending
                        ? translate('ui.reading_historical_sampling')
                        : translate(
                            'ui.no_sampling_of_selected_historical_areas',
                          )}
                    </Typography.Text>
                  ) : null)}
                {monitor === 'traffic' && (
                  <Typography.Text
                    type="secondary"
                    style={{ fontSize: FONT_SIZE.auxiliary }}
                  >
                    {translate(
                      'ui.traffic_totals_come_from_interface_counters_they_reset',
                    )}
                  </Typography.Text>
                )}
              </Space>
            )}
          </Card>
        </Col>
        <Col xs={24} xl={8}>
          <Space
            direction="vertical"
            size={SPACING.lg}
            style={{ width: '100%' }}
          >
            <Card title={translate('ui.server_information')} size="small">
              <Descriptions
                column={1}
                size="small"
                styles={{
                  label: { whiteSpace: 'nowrap' },
                  content: { overflowWrap: 'anywhere' },
                }}
                items={[
                  {
                    key: 'hostname',
                    label: translate('ui.host_name'),
                    children: data.hostname || '--',
                  },
                  {
                    key: 'release',
                    label: translate('ui.release'),
                    children: release,
                  },
                  {
                    key: 'kernel',
                    label: translate('ui.kernel'),
                    children: data.kernel || '--',
                  },
                  {
                    key: 'system-type',
                    label: translate('ui.system_type'),
                    children:
                      [data.os === 'linux' ? 'Linux' : data.os, data.arch]
                        .filter(Boolean)
                        .join(' / ') || '--',
                  },
                  {
                    key: 'cpu',
                    label: 'CPU',
                    children: data.cpu.model || '--',
                  },
                  {
                    key: 'boot',
                    label: translate('ui.start_time'),
                    children: data.bootTime
                      ? new Date(data.bootTime).toLocaleString()
                      : '--',
                  },
                  {
                    key: 'ips',
                    label: translate('ui.ip_address'),
                    children: data.ips.length ? (
                      <Flex wrap gap={SPACING.xs}>
                        {data.ips.map((ip) => (
                          <Tag
                            key={ip}
                            style={{
                              maxWidth: '100%',
                              whiteSpace: 'normal',
                              overflowWrap: 'anywhere',
                            }}
                          >
                            <button
                              type="button"
                              title={translate('ui.click_to_copy')}
                              aria-label={translate('ui.copy_ip_address', ip)}
                              onClick={() => {
                                if (copy(ip))
                                  void message.success(
                                    translate('ui.ip_address_copied'),
                                  );
                                else
                                  void message.error(
                                    translate('ui.could_not_copy'),
                                  );
                              }}
                              style={{
                                background: 'none',
                                border: 0,
                                padding: 0,
                                font: 'inherit',
                                color: 'inherit',
                                cursor: 'pointer',
                              }}
                            >
                              {ip}
                            </button>
                          </Tag>
                        ))}
                      </Flex>
                    ) : (
                      '--'
                    ),
                  },
                  {
                    key: 'swap',
                    label: 'Swap',
                    children: `${bytes(data.mem?.swapUsed)} / ${bytes(data.mem?.swapTotal)}`,
                  },
                ]}
              />
            </Card>
            <Card title={translate('ui.software_and_tools')} size="small">
              <Row gutter={[SPACING.sm, SPACING.sm]}>
                {[
                  {
                    name: t('ui.terminal'),
                    route: '/terminal',
                    icon: <Code size={16} strokeWidth={1.9} />,
                  },
                  {
                    name: t('ui.websites_2'),
                    route: '/websites',
                    icon: <Globe size={16} strokeWidth={1.9} />,
                  },
                  {
                    name: t('ui.databases_2'),
                    route: '/databases',
                    icon: <Database size={16} strokeWidth={1.9} />,
                  },
                  {
                    name: t('ui.file_manager'),
                    route: '/files',
                    icon: <Folder size={16} strokeWidth={1.9} />,
                  },
                  {
                    name: t('ui.app_store'),
                    route: '/apps',
                    icon: <Boxes size={16} strokeWidth={1.9} />,
                  },
                ].map((item) => (
                  <Col xs={12} key={item.route}>
                    <Link to={item.route} className="apple-tool-tile">
                      <span className="apple-tool-tile__icon">{item.icon}</span>
                      <span>{item.name}</span>
                    </Link>
                  </Col>
                ))}
              </Row>
            </Card>
          </Space>
        </Col>
      </Row>
    </Space>
  );
}
