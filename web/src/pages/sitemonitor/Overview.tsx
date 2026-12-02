import { useCallback, useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Button,
  Card,
  Checkbox,
  Col,
  DatePicker,
  Empty,
  Flex,
  Radio,
  Row,
  Segmented,
  Select,
  Skeleton,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
  theme,
} from 'antd';
import * as echarts from 'echarts/core';
import { BarChart, LineChart, MapChart, PieChart } from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
  VisualMapComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import ReactECharts from 'echarts-for-react/esm/core';
import dayjs, { type Dayjs } from 'dayjs';
import { RefreshCw } from 'lucide-react';
import { useSearchParams } from 'react-router-dom';
import {
  getMonitorOverview,
  getMonitorSummaryAll,
  type MonitorRealtimePoint,
} from '../../api/siteMonitor';
import { useWebSocket } from '../../hooks/useWebSocket';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import {
  SiteSelect,
  formatBytes,
  formatTrafficRate,
  loadAndRegisterMap,
  toMapCountry,
  toMapProvince,
} from './shared';

echarts.use([
  BarChart,
  LineChart,
  MapChart,
  PieChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  VisualMapComponent,
  CanvasRenderer,
]);

type ViewMode = 'summary' | 'chart' | 'list';
type TrendMetric = 'pv' | 'uv' | 'ips' | 'traffic' | 'requests';
type RankMetric = 'pv' | 'uv' | 'ips' | 'requests' | 'traffic' | 'spiders';

type MonitorWSFrame = {
  activeUsers: number;
  curQPS: number;
  curAvgMs: number;
  curTraffic: number;
  realtime: MonitorRealtimePoint[];
};

export default function Overview() {
  const { token } = theme.useToken();
  const [searchParams, setSearchParams] = useSearchParams();
  const siteId = searchParams.get('siteId') ?? '';
  const queryView = searchParams.get('view') as ViewMode | null;
  const viewMode: ViewMode =
    queryView === 'summary' || queryView === 'chart' || queryView === 'list'
      ? queryView
      : 'chart';

  const setSiteId = (nextSiteId: string) => {
    const p = new URLSearchParams(searchParams);
    if (nextSiteId) {
      p.set('siteId', nextSiteId);
    } else {
      p.delete('siteId');
    }
    setSearchParams(p, { replace: true });
  };

  const [range, setRange] = useState('today');
  const [customDates, setCustomDates] = useState<[Dayjs, Dayjs] | null>(null);
  const [metric, setMetric] = useState<TrendMetric>('pv');
  const [granularity, setGranularity] = useState<'hour' | 'minute'>('hour');
  const [comparePrev, setComparePrev] = useState(true);
  const [compareLastWeek, setCompareLastWeek] = useState(false);
  const [liveState, setLiveState] = useState<{
    siteKey: string;
    frame: MonitorWSFrame;
  } | null>(null);

  const wsSiteId = viewMode === 'summary' ? '' : siteId;
  const liveFrame = liveState?.siteKey === wsSiteId ? liveState.frame : null;

  const onLiveFrame = useCallback(
    (frame: MonitorWSFrame) => {
      setLiveState({ siteKey: wsSiteId, frame });
    },
    [wsSiteId],
  );
  useWebSocket<MonitorWSFrame>(
    viewMode === 'list'
      ? ''
      : `/api/site-monitor/ws/realtime?siteId=${encodeURIComponent(wsSiteId)}`,
    onLiveFrame,
  );

  // 总览形态控件状态
  const [rankOrder, setRankOrder] = useState<'desc' | 'asc'>('desc');
  const [rankMetric, setRankMetric] = useState<RankMetric>('pv');
  const [mapScope, setMapScope] = useState<'china' | 'world'>('china');
  const [mapMetric, setMapMetric] = useState<'requests' | 'ips'>('ips');
  const [loadedMaps, setLoadedMaps] = useState<{
    china: boolean;
    world: boolean;
  }>({ china: false, world: false });
  const mapReady = loadedMaps[mapScope];

  useEffect(() => {
    if (viewMode !== 'summary' || loadedMaps[mapScope]) return;
    let active = true;
    void loadAndRegisterMap(echarts as never, mapScope).then(() => {
      if (active) {
        setLoadedMaps((prev) => ({ ...prev, [mapScope]: true }));
      }
    });
    return () => {
      active = false;
    };
  }, [viewMode, mapScope, loadedMaps]);

  const compareParam = comparePrev
    ? 'prev'
    : compareLastWeek
      ? 'lastweek'
      : 'none';

  const overviewQuery = useQuery({
    queryKey: [
      'monitor-overview',
      siteId,
      range,
      customDates?.[0]?.format('YYYY-MM-DD') ?? '',
      customDates?.[1]?.format('YYYY-MM-DD') ?? '',
      granularity,
      compareParam,
    ],
    queryFn: () =>
      getMonitorOverview({
        siteId: siteId || undefined,
        range: customDates ? undefined : range,
        startDate: customDates?.[0]?.format('YYYY-MM-DD'),
        endDate: customDates?.[1]?.format('YYYY-MM-DD'),
        granularity,
        compare: compareParam,
      }),
    enabled: viewMode !== 'summary',
    refetchInterval: 15000,
    placeholderData: (prev) => prev,
  });

  const summaryQuery = useQuery({
    queryKey: ['monitor-summary-all'],
    queryFn: getMonitorSummaryAll,
    enabled: viewMode === 'summary',
    refetchInterval: 15000,
    placeholderData: (prev) => prev,
  });

  const handleModeChange = (next: ViewMode) => {
    const p = new URLSearchParams(searchParams);
    p.set('view', next);
    setSearchParams(p, { replace: true });
  };

  const renderModeBar = () => (
    <Card size="small">
      <Flex justify="space-between" align="center" wrap="wrap" gap={SPACING.md}>
        {viewMode === 'summary' ? (
          <Typography.Text strong style={{ fontSize: 15 }}>
            全站实时监控总览
          </Typography.Text>
        ) : (
          <Space size={12} wrap>
            <SiteSelect value={siteId} onChange={setSiteId} />
            <Segmented
              value={customDates ? '' : range}
              onChange={(v) => {
                setCustomDates(null);
                setRange(String(v));
              }}
              options={[
                { label: '今日', value: 'today' },
                { label: '昨日', value: 'yesterday' },
                { label: '近7天', value: '7d' },
                { label: '近30天', value: '30d' },
              ]}
            />
            <DatePicker.RangePicker
              value={customDates}
              onChange={(vals) => {
                if (vals && vals[0] && vals[1]) {
                  setCustomDates([vals[0], vals[1]]);
                } else {
                  setCustomDates(null);
                }
              }}
            />
          </Space>
        )}

        <Space wrap>
          <Segmented
            value={viewMode}
            onChange={(v) => handleModeChange(v as ViewMode)}
            options={[
              { label: '总览', value: 'summary' },
              { label: '图表', value: 'chart' },
              { label: '列表', value: 'list' },
            ]}
          />
          <Button
            icon={<RefreshCw size={14} />}
            loading={
              viewMode === 'summary'
                ? summaryQuery.isFetching
                : overviewQuery.isFetching
            }
            onClick={() =>
              void (viewMode === 'summary'
                ? summaryQuery.refetch()
                : overviewQuery.refetch())
            }
          />
        </Space>
      </Flex>
    </Card>
  );

  // ========== 形态 1：总览（参考图 1-5） ==========
  if (viewMode === 'summary') {
    if (summaryQuery.isLoading && !summaryQuery.data) {
      return (
        <Flex vertical gap={SPACING.md}>
          {renderModeBar()}
          <Skeleton active paragraph={{ rows: 12 }} />
        </Flex>
      );
    }
    const rawSummary = summaryQuery.data!;
    const s = liveFrame
      ? {
          ...rawSummary,
          curQPS: liveFrame.curQPS,
          curAvgMs: liveFrame.curAvgMs,
          realtime: liveFrame.realtime,
        }
      : rawSummary;
    const rtLabels = (s.realtime ?? []).map((p) =>
      dayjs.unix(p.ts).format('HH:mm:ss'),
    );
    const sortedSites = [...(s.siteRanks ?? [])]
      .sort((a, b) =>
        rankOrder === 'desc'
          ? b[rankMetric] - a[rankMetric]
          : a[rankMetric] - b[rankMetric],
      )
      .slice(0, 5);

    const mapData =
      mapScope === 'china'
        ? (s.provinces ?? []).map((p) => ({
            name: toMapProvince(p.name),
            value: mapMetric === 'ips' ? p.ips : p.requests,
          }))
        : (s.countries ?? []).map((c) => ({
            name: toMapCountry(c.name),
            value: mapMetric === 'ips' ? c.ips : c.requests,
          }));

    const regionTop10 = (
      mapScope === 'china' ? (s.provinces ?? []) : (s.countries ?? [])
    )
      .slice(0, 10)
      .map((item) => ({
        name: item.name,
        value: mapMetric === 'ips' ? item.ips : item.requests,
      }));

    const spiderNames = [
      '谷歌',
      '百度',
      '360',
      '搜狗',
      '神马',
      '必应',
      '头条',
      'Yandex',
      '假蜘蛛',
    ];
    const clientNames = [
      'Safari',
      'Chrome',
      'Firefox',
      'Opera',
      'IE',
      'Edge',
      '蜘蛛',
      '机器',
      '扫描器',
      'QQ',
      '微信',
      '遨游',
      '搜狗',
      '360',
      '猎豹',
      'UC',
    ];

    return (
      <Flex vertical gap={SPACING.md}>
        {renderModeBar()}

        {/* 顶部 6 指标卡（含昨日与近7天对比） */}
        <Card size="small">
          <Row gutter={[SPACING.md, SPACING.md]}>
            {[
              {
                label: 'PV',
                v: s.today.pv,
                y: s.yesterday.pv,
                w: s.last7d.pv,
              },
              {
                label: 'UV',
                v: s.today.uv,
                y: s.yesterday.uv,
                w: s.last7d.uv,
              },
              {
                label: 'IP',
                v: s.today.ips,
                y: s.yesterday.ips,
                w: s.last7d.ips,
              },
              {
                label: '请求数',
                v: s.today.requests,
                y: s.yesterday.requests,
                w: s.last7d.requests,
              },
              {
                label: '流量',
                v: formatBytes(s.today.traffic),
                y: formatBytes(s.yesterday.traffic),
                w: formatBytes(s.last7d.traffic),
              },
              {
                label: '蜘蛛数',
                v: s.today.spiders,
                y: s.yesterday.spiders,
                w: s.last7d.spiders,
              },
            ].map((it) => (
              <Col xs={12} sm={8} md={4} key={it.label}>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  ● {it.label}
                </Typography.Text>
                <div style={{ fontSize: 22, fontWeight: 600, margin: '4px 0' }}>
                  {it.v}
                </div>
                <Typography.Text
                  type="secondary"
                  style={{ fontSize: 12, display: 'block' }}
                >
                  昨日 {it.y}
                </Typography.Text>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  近7天 {it.w}
                </Typography.Text>
              </Col>
            ))}
          </Row>
        </Card>

        {/* 第二行：实时QPS | 网站流量趋势 | 站点排行 Top5 */}
        <Row gutter={[SPACING.md, SPACING.md]}>
          <Col xs={24} lg={8}>
            <Card
              size="small"
              title="实时QPS"
              extra={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  QPS:{s.curQPS}次 · 平均耗时:{s.curAvgMs}ms
                </Typography.Text>
              }
            >
              <ReactECharts
                echarts={echarts}
                option={{
                  tooltip: { trigger: 'axis' },
                  grid: { left: 40, right: 12, top: 20, bottom: 24 },
                  xAxis: { type: 'category', data: rtLabels },
                  yAxis: { type: 'value', minInterval: 1 },
                  series: [
                    {
                      name: 'QPS',
                      type: 'line',
                      smooth: true,
                      showSymbol: false,
                      itemStyle: { color: '#16a34a' },
                      data: s.realtime.map((p) => p.qps),
                    },
                    {
                      name: '平均耗时(ms)',
                      type: 'line',
                      smooth: true,
                      showSymbol: false,
                      itemStyle: { color: '#38bdf8' },
                      data: s.realtime.map((p) => p.avgMs),
                    },
                  ],
                }}
                style={{ height: 190 }}
              />
            </Card>
          </Col>

          <Col xs={24} lg={8}>
            <Card size="small" title="网站流量趋势">
              <ReactECharts
                echarts={echarts}
                option={{
                  tooltip: { trigger: 'axis' },
                  legend: { top: 0 },
                  grid: { left: 46, right: 12, top: 28, bottom: 24 },
                  xAxis: { type: 'category', data: rtLabels },
                  yAxis: { type: 'value', minInterval: 1 },
                  series: [
                    {
                      name: '上行(B/s)',
                      type: 'line',
                      smooth: true,
                      showSymbol: false,
                      itemStyle: { color: '#16a34a' },
                      data: s.realtime.map((p) => p.inBytesPerSec ?? 0),
                    },
                    {
                      name: '下行(B/s)',
                      type: 'line',
                      smooth: true,
                      showSymbol: false,
                      itemStyle: { color: '#38bdf8' },
                      data: s.realtime.map((p) => p.bytesPerSec),
                    },
                  ],
                }}
                style={{ height: 190 }}
              />
            </Card>
          </Col>

          <Col xs={24} lg={8}>
            <Card
              size="small"
              title="站点排行Top5"
              extra={
                <Space size={4} wrap>
                  <Segmented
                    size="small"
                    value={rankOrder}
                    onChange={(v) => setRankOrder(v as 'desc' | 'asc')}
                    options={[
                      { label: '降序', value: 'desc' },
                      { label: '升序', value: 'asc' },
                    ]}
                  />
                  <Select
                    size="small"
                    value={rankMetric}
                    onChange={setRankMetric}
                    style={{ width: 82 }}
                    options={[
                      { value: 'pv', label: 'PV' },
                      { value: 'uv', label: 'UV' },
                      { value: 'ips', label: 'IP' },
                      { value: 'requests', label: '请求量' },
                      { value: 'traffic', label: '流量' },
                      { value: 'spiders', label: '蜘蛛' },
                    ]}
                  />
                </Space>
              }
            >
              <ReactECharts
                echarts={echarts}
                option={{
                  tooltip: { trigger: 'axis' },
                  grid: { left: 100, right: 24, top: 12, bottom: 24 },
                  xAxis: { type: 'value', minInterval: 1 },
                  yAxis: {
                    type: 'category',
                    data: sortedSites.map((x) => x.name).reverse(),
                  },
                  series: [
                    {
                      type: 'bar',
                      data: sortedSites.map((x) => x[rankMetric]).reverse(),
                      itemStyle: { color: '#16a34a' },
                    },
                  ],
                }}
                style={{ height: 190 }}
              />
            </Card>
          </Col>
        </Row>

        {/* 第三行：来访地图 + 来访地区占比 Top10 */}
        <Row gutter={[SPACING.md, SPACING.md]}>
          <Col xs={24} lg={12}>
            <Card
              size="small"
              title="来访地图"
              extra={
                <Space size={8}>
                  <Segmented
                    size="small"
                    value={mapScope}
                    onChange={(v) => setMapScope(v as 'china' | 'world')}
                    options={[
                      { label: '世界', value: 'world' },
                      { label: '中国', value: 'china' },
                    ]}
                  />
                  <Segmented
                    size="small"
                    value={mapMetric}
                    onChange={(v) => setMapMetric(v as 'requests' | 'ips')}
                    options={[
                      { label: '请求次数', value: 'requests' },
                      { label: '请求IP数', value: 'ips' },
                    ]}
                  />
                </Space>
              }
            >
              {mapReady ? (
                <ReactECharts
                  echarts={echarts}
                  notMerge
                  option={{
                    tooltip: { trigger: 'item' },
                    visualMap: {
                      min: 0,
                      max: Math.max(
                        10,
                        ...mapData.map((d) => Number(d.value) || 0),
                      ),
                      left: 8,
                      bottom: 8,
                      inRange: { color: ['#e5e7eb', '#86efac', '#16a34a'] },
                    },
                    series: [
                      {
                        type: 'map',
                        map: mapScope,
                        roam: true,
                        data: mapData,
                      },
                    ],
                  }}
                  style={{ height: 280 }}
                />
              ) : (
                <Skeleton active paragraph={{ rows: 5 }} />
              )}
            </Card>
          </Col>

          <Col xs={24} lg={12}>
            <Card size="small" title="来访地区占比Top10">
              <ReactECharts
                echarts={echarts}
                option={{
                  tooltip: { trigger: 'item' },
                  legend: { orient: 'vertical', left: 10, top: 'middle' },
                  series: [
                    {
                      type: 'pie',
                      radius: ['42%', '70%'],
                      center: ['60%', '50%'],
                      data: regionTop10.length
                        ? regionTop10
                        : [{ name: '暂无数据', value: 0 }],
                    },
                  ],
                }}
                style={{ height: 280 }}
              />
            </Card>
          </Col>
        </Row>

        {/* 第四行：来访蜘蛛类型统计 + 来访客户端统计 */}
        <Row gutter={[SPACING.md, SPACING.md]}>
          <Col xs={24} lg={12}>
            <Card size="small" title="来访蜘蛛类型统计">
              <ReactECharts
                echarts={echarts}
                option={{
                  tooltip: { trigger: 'axis' },
                  grid: { left: 60, right: 20, top: 14, bottom: 24 },
                  xAxis: { type: 'value', minInterval: 1 },
                  yAxis: {
                    type: 'category',
                    data: [...spiderNames].reverse(),
                  },
                  series: [
                    {
                      type: 'bar',
                      data: [...spiderNames]
                        .reverse()
                        .map((n) => s.spiderCounts?.[n] ?? 0),
                      itemStyle: { color: '#3b82f6' },
                    },
                  ],
                }}
                style={{ height: 240 }}
              />
            </Card>
          </Col>

          <Col xs={24} lg={12}>
            <Card size="small" title="来访客户端统计">
              <ReactECharts
                echarts={echarts}
                option={{
                  tooltip: { trigger: 'axis' },
                  grid: { left: 40, right: 16, top: 16, bottom: 32 },
                  xAxis: {
                    type: 'category',
                    data: clientNames,
                    axisLabel: { interval: 0, fontSize: 10 },
                  },
                  yAxis: { type: 'value', minInterval: 1 },
                  series: [
                    {
                      type: 'bar',
                      data: clientNames.map((c) => s.clientCounts?.[c] ?? 0),
                      itemStyle: { color: '#22c55e' },
                    },
                  ],
                }}
                style={{ height: 240 }}
              />
            </Card>
          </Col>
        </Row>

        {/* 第五~十行：IP Top5 / URI Top5 / 蜘蛛+URI Top5 / 50x&40x / 6类错误 / 最新10条访客 / 慢请求 Top5 */}
        <Card size="small" title="来访IP Top5">
          <Table
            size="small"
            rowKey="ip"
            pagination={false}
            dataSource={s.topIps}
            locale={{ emptyText: <Empty description="数据为空" /> }}
            columns={[
              {
                title: 'IP',
                dataIndex: 'ip',
                render: (v: string) => (
                  <Typography.Text style={{ fontFamily: MONO_FONT }}>
                    {v}
                  </Typography.Text>
                ),
              },
              { title: '归属地', dataIndex: 'region' },
              { title: '请求次数', dataIndex: 'requests' },
              { title: 'UV', dataIndex: 'uv' },
              {
                title: '流量',
                dataIndex: 'traffic',
                render: (v: number) => formatBytes(v),
              },
            ]}
          />
        </Card>

        <Card size="small" title="访问最多的 URI 请求 Top5">
          <Table
            size="small"
            rowKey={(r) => `${r.siteName}-${r.uri}`}
            pagination={false}
            dataSource={s.topUris}
            locale={{ emptyText: <Empty description="数据为空" /> }}
            columns={[
              { title: 'URI', dataIndex: 'uri', ellipsis: true },
              { title: '站点', dataIndex: 'siteName', width: 160 },
              { title: '请求次数', dataIndex: 'requests', width: 90 },
              { title: 'PV', dataIndex: 'pv', width: 70 },
              { title: 'UV', dataIndex: 'uv', width: 70 },
              {
                title: '流量',
                dataIndex: 'traffic',
                width: 96,
                render: (v: number) => formatBytes(v),
              },
            ]}
          />
        </Card>

        <Card size="small" title="来访蜘蛛访问最多的站点+URI Top5">
          <Table
            size="small"
            rowKey={(r) => `${r.spider}-${r.siteName}-${r.uri}`}
            pagination={false}
            dataSource={s.topSpiderUris}
            locale={{ emptyText: <Empty description="数据为空" /> }}
            columns={[
              { title: '蜘蛛', dataIndex: 'spider', width: 100 },
              { title: '站点', dataIndex: 'siteName', width: 160 },
              { title: 'URI', dataIndex: 'uri', ellipsis: true },
              { title: '访问数', dataIndex: 'count', width: 90 },
            ]}
          />
        </Card>

        <Row gutter={[SPACING.md, SPACING.md]}>
          <Col xs={24} lg={12}>
            <Card size="small" title="50x 状态码最多的 Top5 站点">
              <Table
                size="small"
                rowKey="siteName"
                pagination={false}
                dataSource={s.top50xSites}
                locale={{ emptyText: <Empty description="数据为空" /> }}
                columns={[
                  { title: '站点', dataIndex: 'siteName' },
                  { title: '请求数', dataIndex: 'count', width: 90 },
                ]}
              />
            </Card>
          </Col>
          <Col xs={24} lg={12}>
            <Card size="small" title="40x 状态码最多的 Top5 站点">
              <Table
                size="small"
                rowKey="siteName"
                pagination={false}
                dataSource={s.top40xSites}
                locale={{ emptyText: <Empty description="数据为空" /> }}
                columns={[
                  { title: '站点', dataIndex: 'siteName' },
                  { title: '请求数', dataIndex: 'count', width: 90 },
                ]}
              />
            </Card>
          </Col>
        </Row>

        <Row gutter={[SPACING.md, SPACING.md]}>
          {(
            [
              ['notFound', '404 最新日志'],
              ['perm', '文件权限 最新日志'],
              ['proxy', '代理异常 最新日志'],
              ['php', 'php异常 最新日志'],
              ['lua', 'lua错误 最新日志'],
              ['other', '其他错误 最新日志'],
            ] as const
          ).map(([key, title]) => (
            <Col xs={24} lg={12} key={key}>
              <Card size="small" title={title}>
                <Table
                  size="small"
                  rowKey={(_, idx) => String(idx)}
                  pagination={false}
                  dataSource={s.errorGroups?.[key] ?? []}
                  locale={{ emptyText: <Empty description="数据为空" /> }}
                  columns={[
                    { title: '站点', dataIndex: 'siteName', width: 120 },
                    { title: '时间', dataIndex: 'time', width: 150 },
                    { title: '信息', dataIndex: 'message', ellipsis: true },
                  ]}
                />
              </Card>
            </Col>
          ))}
        </Row>

        <Card size="small" title="最新10条访客信息">
          <Table
            size="small"
            rowKey="id"
            pagination={false}
            dataSource={s.latestVisitors}
            locale={{ emptyText: <Empty description="数据为空" /> }}
            columns={[
              {
                title: '时间',
                dataIndex: 'startedAt',
                width: 160,
                render: (v: number) =>
                  dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss'),
              },
              {
                title: 'IP',
                dataIndex: 'ip',
                width: 130,
                render: (v: string) => (
                  <Typography.Text style={{ fontFamily: MONO_FONT }}>
                    {v}
                  </Typography.Text>
                ),
              },
              { title: '归属地', dataIndex: 'region', width: 140 },
              { title: '入口URL', dataIndex: 'entryUrl', ellipsis: true },
              {
                title: '最后访问',
                dataIndex: 'lastSeenAt',
                width: 160,
                render: (v: number) =>
                  dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss'),
              },
              {
                title: '来源',
                dataIndex: 'referer',
                ellipsis: true,
                render: (v: string) => v || '直接访问',
              },
              {
                title: '状态',
                dataIndex: 'status',
                width: 72,
                render: (v: number) => <Tag>{v}</Tag>,
              },
            ]}
          />
        </Card>

        <Card size="small" title="慢请求站点+URI Top5">
          <Table
            size="small"
            rowKey={(r) => `${r.siteName}-${r.uri}`}
            pagination={false}
            dataSource={s.topSlowUris}
            locale={{ emptyText: <Empty description="数据为空" /> }}
            columns={[
              { title: '站点', dataIndex: 'siteName', width: 180 },
              { title: 'URI', dataIndex: 'uri', ellipsis: true },
              { title: '平均耗时(ms)', dataIndex: 'avgMs', width: 120 },
            ]}
          />
        </Card>
      </Flex>
    );
  }

  // ========== 形态 2 & 3 共享数据 ==========
  if (overviewQuery.isLoading && !overviewQuery.data) {
    return (
      <Flex vertical gap={SPACING.md}>
        {renderModeBar()}
        <Skeleton active paragraph={{ rows: 10 }} />
      </Flex>
    );
  }

  const baseOverview = overviewQuery.data ?? {
    activeUsers: 0,
    summary: { pv: 0, uv: 0, ips: 0, requests: 0, traffic: 0, spiders: 0 },
    prevSummary: { pv: 0, uv: 0, ips: 0, requests: 0, traffic: 0, spiders: 0 },
    trend: [],
    trendCompare: [],
    spiderChart: { labels: [], series: {} },
    realtime: [],
    curQPS: 0,
    curAvgMs: 0,
    curTraffic: 0,
    topUris: [],
    topSources: [],
    topIps: [],
  };
  const d = liveFrame
    ? {
        ...baseOverview,
        activeUsers: liveFrame.activeUsers,
        curQPS: liveFrame.curQPS,
        curAvgMs: liveFrame.curAvgMs,
        curTraffic: liveFrame.curTraffic,
        realtime: liveFrame.realtime,
      }
    : baseOverview;

  // ========== 形态 3：列表（参考图 6） ==========
  if (viewMode === 'list') {
    return (
      <Flex vertical gap={SPACING.md}>
        {renderModeBar()}
        <Card size="small">
          <Table
            size="small"
            rowKey="ts"
            dataSource={d.trend}
            pagination={false}
            scroll={{ x: 960, y: 520 }}
            locale={{ emptyText: <Empty description="暂无统计数据" /> }}
            columns={[
              { title: '时段', dataIndex: 'label', width: 90, fixed: 'left' },
              { title: '浏览量(PV)', dataIndex: 'pv' },
              { title: '访客量(UV)', dataIndex: 'uv' },
              { title: 'IP数', dataIndex: 'ips' },
              {
                title: '流量',
                dataIndex: 'traffic',
                render: (v: number) => formatBytes(v),
              },
              { title: '请求', dataIndex: 'requests' },
              { title: 'PC', dataIndex: 'pc' },
              { title: 'Mobile', dataIndex: 'mobile' },
              { title: 'GET', dataIndex: 'getCount' },
              { title: 'POST', dataIndex: 'postCount' },
              { title: '慢请求', dataIndex: 'slowCount' },
              { title: '蜘蛛', dataIndex: 'spiderCount' },
            ]}
          />
        </Card>
      </Flex>
    );
  }

  // ========== 形态 2：图表（参考图 1） ==========
  const metricLabels: Record<TrendMetric, string> = {
    pv: '浏览量(PV)',
    uv: '访客数(UV)',
    ips: 'IP数',
    traffic: '流量',
    requests: '请求',
  };

  const trendOption = {
    tooltip: { trigger: 'axis' },
    legend: {
      top: 0,
      right: 12,
      textStyle: { color: token.colorTextSecondary, fontSize: 12 },
    },
    grid: { left: 46, right: 16, top: 32, bottom: 26 },
    xAxis: {
      type: 'category',
      data: d.trend.map((p) => p.label),
      axisLabel: { color: token.colorTextTertiary, fontSize: 11 },
      axisLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      axisLabel: { color: token.colorTextTertiary, fontSize: 11 },
      splitLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    series: [
      {
        name: metricLabels[metric],
        type: 'line',
        smooth: true,
        showSymbol: false,
        itemStyle: { color: token.colorSuccess },
        areaStyle: { opacity: 0.14 },
        data: d.trend.map((p) => p[metric]),
      },
      ...(compareParam !== 'none' && d.trendCompare?.length
        ? [
            {
              name: comparePrev ? '对比前一天' : '对比上周同期',
              type: 'line',
              smooth: true,
              showSymbol: false,
              lineStyle: { type: 'dashed' },
              itemStyle: { color: token.colorPrimary },
              data: d.trendCompare.map((p) => p[metric]),
            },
          ]
        : []),
    ],
  };

  const spiderNames = Object.keys(d.spiderChart.series ?? {});
  const spiderOption = {
    tooltip: { trigger: 'axis' },
    legend: {
      top: 0,
      textStyle: { color: token.colorTextSecondary, fontSize: 11 },
    },
    grid: { left: 42, right: 16, top: 36, bottom: 26 },
    xAxis: {
      type: 'category',
      data: d.spiderChart.labels ?? [],
      axisLabel: { color: token.colorTextTertiary, fontSize: 11 },
      axisLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      axisLabel: { color: token.colorTextTertiary, fontSize: 11 },
      splitLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    series: spiderNames.map((name) => ({
      name,
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: d.spiderChart.series[name] ?? [],
    })),
  };

  const rtLabels = (d.realtime ?? []).map((p) =>
    dayjs.unix(p.ts).format('HH:mm:ss'),
  );
  const makeMiniOption = (
    name: string,
    values: number[],
    color: string,
    unit = '',
  ) => ({
    tooltip: { trigger: 'axis' },
    grid: { left: 42, right: 12, top: 14, bottom: 22 },
    xAxis: {
      type: 'category',
      data: rtLabels,
      axisLabel: { color: token.colorTextTertiary, fontSize: 10 },
      axisLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      axisLabel: {
        color: token.colorTextTertiary,
        fontSize: 10,
        formatter: (v: number) => `${v}${unit}`,
      },
      splitLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    series: [
      {
        name,
        type: 'line',
        smooth: true,
        showSymbol: false,
        itemStyle: { color },
        areaStyle: { opacity: 0.14 },
        data: values,
      },
    ],
  });

  return (
    <Flex vertical gap={SPACING.md}>
      {renderModeBar()}

      {/* 10 分钟活跃用户 + 6 项核心指标 */}
      <Row gutter={[SPACING.md, SPACING.md]}>
        <Col xs={24} lg={4}>
          <Card size="small" style={{ height: '100%' }}>
            <Statistic
              title="10分钟活跃用户"
              value={d.activeUsers}
              valueStyle={{ color: token.colorWarning, fontWeight: 700 }}
            />
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              近10分钟独立访问 IP
            </Typography.Text>
          </Card>
        </Col>
        <Col xs={24} lg={20}>
          <Card size="small" style={{ height: '100%' }}>
            <Row gutter={[SPACING.md, SPACING.md]}>
              {[
                {
                  label: '浏览量(PV)',
                  val: d.summary.pv,
                  prev: d.prevSummary.pv,
                },
                {
                  label: '访客数(UV)',
                  val: d.summary.uv,
                  prev: d.prevSummary.uv,
                },
                {
                  label: 'IP数',
                  val: d.summary.ips,
                  prev: d.prevSummary.ips,
                },
                {
                  label: '请求',
                  val: d.summary.requests,
                  prev: d.prevSummary.requests,
                },
                {
                  label: '流量',
                  val: formatBytes(d.summary.traffic),
                  prev: formatBytes(d.prevSummary.traffic),
                },
                {
                  label: '蜘蛛爬虫',
                  val: d.summary.spiders,
                  prev: d.prevSummary.spiders,
                },
              ].map((item) => (
                <Col xs={12} sm={8} md={4} key={item.label}>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {item.label}
                  </Typography.Text>
                  <div
                    style={{
                      fontSize: 22,
                      fontWeight: 600,
                      marginTop: 4,
                      lineHeight: 1.2,
                    }}
                  >
                    {item.val}
                  </div>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    同期 {item.prev}
                  </Typography.Text>
                </Col>
              ))}
            </Row>
          </Card>
        </Col>
      </Row>

      {/* 中部：左侧 2 卡总高度对齐右侧 3 卡 */}
      <Row gutter={[SPACING.md, SPACING.md]}>
        <Col xs={24} lg={17}>
          <Flex vertical gap={SPACING.md}>
            <Card size="small" title="趋势分析">
              <Flex
                justify="space-between"
                align="center"
                wrap="wrap"
                gap={10}
                style={{ marginBottom: 8 }}
              >
                <Radio.Group
                  size="small"
                  value={metric}
                  onChange={(e) => setMetric(e.target.value as TrendMetric)}
                >
                  <Radio value="pv">浏览量(PV)</Radio>
                  <Radio value="uv">访客数(UV)</Radio>
                  <Radio value="ips">IP数</Radio>
                  <Radio value="traffic">流量</Radio>
                  <Radio value="requests">请求</Radio>
                </Radio.Group>

                <Space size={14} wrap>
                  <Space size={4}>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      粒度：
                    </Typography.Text>
                    <Radio.Group
                      size="small"
                      value={granularity}
                      onChange={(e) =>
                        setGranularity(e.target.value as 'hour' | 'minute')
                      }
                    >
                      <Radio value="minute">分钟</Radio>
                      <Radio value="hour">小时</Radio>
                    </Radio.Group>
                  </Space>
                  <Space size={8}>
                    <Checkbox
                      checked={comparePrev}
                      onChange={(e) => {
                        setComparePrev(e.target.checked);
                        if (e.target.checked) setCompareLastWeek(false);
                      }}
                    >
                      对比前一天
                    </Checkbox>
                    <Checkbox
                      checked={compareLastWeek}
                      onChange={(e) => {
                        setCompareLastWeek(e.target.checked);
                        if (e.target.checked) setComparePrev(false);
                      }}
                    >
                      对比上周同期
                    </Checkbox>
                  </Space>
                </Space>
              </Flex>
              <ReactECharts
                echarts={echarts}
                option={trendOption}
                style={{ height: 244 }}
              />
            </Card>

            <Card size="small" title="蜘蛛分析">
              <ReactECharts
                echarts={echarts}
                option={spiderOption}
                style={{ height: 266 }}
              />
            </Card>
          </Flex>
        </Col>

        <Col xs={24} lg={7}>
          <Flex vertical gap={SPACING.md}>
            <Card
              size="small"
              title={`Qps：${d.curQPS}/次`}
              bodyStyle={{ padding: '8px 12px' }}
            >
              <ReactECharts
                echarts={echarts}
                option={makeMiniOption(
                  'QPS',
                  (d.realtime ?? []).map((p) => p.qps),
                  token.colorSuccess,
                )}
                style={{ height: 158 }}
              />
            </Card>
            <Card
              size="small"
              title={`平均响应耗时：${d.curAvgMs} ms`}
              bodyStyle={{ padding: '8px 12px' }}
            >
              <ReactECharts
                echarts={echarts}
                option={makeMiniOption(
                  '平均耗时',
                  (d.realtime ?? []).map((p) => p.avgMs),
                  token.colorPrimary,
                  'ms',
                )}
                style={{ height: 158 }}
              />
            </Card>
            <Card
              size="small"
              title={`流量：${formatTrafficRate(d.curTraffic)}`}
              bodyStyle={{ padding: '8px 12px' }}
            >
              <ReactECharts
                echarts={echarts}
                option={makeMiniOption(
                  '出站流量',
                  (d.realtime ?? []).map((p) => p.bytesPerSec),
                  token.colorWarning,
                )}
                style={{ height: 158 }}
              />
            </Card>
          </Flex>
        </Col>
      </Row>

      {/* 底部三列 TOP100 */}
      <Row gutter={[SPACING.md, SPACING.md]}>
        <Col xs={24} lg={8}>
          <Card size="small" title="URI统计（TOP100）">
            <Table
              size="small"
              rowKey="uri"
              pagination={{ pageSize: 8, simple: true }}
              dataSource={d.topUris}
              locale={{ emptyText: <Empty description="暂无记录" /> }}
              columns={[
                { title: 'URI', dataIndex: 'uri', ellipsis: true },
                {
                  title: '请求数',
                  dataIndex: 'requests',
                  width: 72,
                  align: 'right',
                },
                { title: 'PV', dataIndex: 'pv', width: 58, align: 'right' },
                { title: 'UV', dataIndex: 'uv', width: 58, align: 'right' },
              ]}
            />
          </Card>
        </Col>
        <Col xs={24} lg={8}>
          <Card size="small" title="来源统计（TOP100）">
            <Table
              size="small"
              rowKey="source"
              pagination={{ pageSize: 8, simple: true }}
              dataSource={d.topSources}
              locale={{ emptyText: <Empty description="暂无记录" /> }}
              columns={[
                { title: '来源', dataIndex: 'source', ellipsis: true },
                {
                  title: '请求数',
                  dataIndex: 'requests',
                  width: 80,
                  align: 'right',
                },
              ]}
            />
          </Card>
        </Col>
        <Col xs={24} lg={8}>
          <Card size="small" title="IP统计（TOP100）">
            <Table
              size="small"
              rowKey="source"
              pagination={{ pageSize: 8, simple: true }}
              dataSource={d.topIps}
              locale={{ emptyText: <Empty description="暂无记录" /> }}
              columns={[
                {
                  title: 'IP',
                  dataIndex: 'source',
                  render: (v: string) => (
                    <Typography.Text style={{ fontFamily: MONO_FONT }}>
                      {v}
                    </Typography.Text>
                  ),
                },
                {
                  title: '请求数',
                  dataIndex: 'requests',
                  width: 80,
                  align: 'right',
                },
              ]}
            />
          </Card>
        </Col>
      </Row>
    </Flex>
  );
}
