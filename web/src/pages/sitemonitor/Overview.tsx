import { t as translate } from '../../i18n';
import {
  clientTypes as clientNames,
  monitorLabel,
  spiderTypes as builtInSpiders,
} from '../../i18n/monitor';
import { t } from '../../i18n';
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
  regionLabel,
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
    refetchInterval: 5000,
    refetchIntervalInBackground: false,
    placeholderData: (prev) => prev,
  });

  const summaryQuery = useQuery({
    queryKey: ['monitor-summary-all'],
    queryFn: getMonitorSummaryAll,
    enabled: viewMode === 'summary',
    refetchInterval: 5000,
    refetchIntervalInBackground: false,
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
            {translate('ui.all_stop_real_time_surveillance_overview')}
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
                { label: translate('ui.today'), value: 'today' },
                { label: translate('ui.yesterday'), value: 'yesterday' },
                { label: translate('ui.almost_seven_days'), value: '7d' },
                { label: translate('ui.almost_30_days'), value: '30d' },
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
              { label: translate('ui.overview'), value: 'summary' },
              { label: translate('ui.charts'), value: 'chart' },
              { label: translate('ui.list'), value: 'list' },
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
        name: regionLabel(item.name),
        value: mapMetric === 'ips' ? item.ips : item.requests,
      }));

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
                label: translate('ui.number_requested'),
                v: s.today.requests,
                y: s.yesterday.requests,
                w: s.last7d.requests,
              },
              {
                label: translate('ui.traffic'),
                v: formatBytes(s.today.traffic),
                y: formatBytes(s.yesterday.traffic),
                w: formatBytes(s.last7d.traffic),
              },
              {
                label: translate('ui.spiders'),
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
                  {translate('ui.yesterday_2')}
                  {it.y}
                </Typography.Text>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {translate('ui.almost_seven_days_2')}
                  {it.w}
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
              title={translate('ui.real_timeqps')}
              extra={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  QPS:{s.curQPS}
                  {translate('ui.average_time_taken')}
                  {s.curAvgMs}ms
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
                      name: t('ui.average_time_ms'),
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
            <Card size="small" title={translate('ui.trend_in_website_traffic')}>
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
                      name: t('ui.upload_b_s'),
                      type: 'line',
                      smooth: true,
                      showSymbol: false,
                      itemStyle: { color: '#16a34a' },
                      data: s.realtime.map((p) => p.inBytesPerSec ?? 0),
                    },
                    {
                      name: t('ui.download_b_s'),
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
              title={translate('ui.site_line_top5')}
              extra={
                <Space size={4} wrap>
                  <Segmented
                    size="small"
                    value={rankOrder}
                    onChange={(v) => setRankOrder(v as 'desc' | 'asc')}
                    options={[
                      { label: translate('ui.descending'), value: 'desc' },
                      { label: translate('ui.raised'), value: 'asc' },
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
                      {
                        value: 'requests',
                        label: translate('ui.request_volume'),
                      },
                      { value: 'traffic', label: translate('ui.traffic') },
                      { value: 'spiders', label: translate('ui.spider') },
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
              title={translate('ui.visiting_maps')}
              extra={
                <Space size={8}>
                  <Segmented
                    size="small"
                    value={mapScope}
                    onChange={(v) => setMapScope(v as 'china' | 'world')}
                    options={[
                      { label: translate('ui.world'), value: 'world' },
                      { label: translate('ui.china'), value: 'china' },
                    ]}
                  />
                  <Segmented
                    size="small"
                    value={mapMetric}
                    onChange={(v) => setMapMetric(v as 'requests' | 'ips')}
                    options={[
                      { label: translate('ui.requests'), value: 'requests' },
                      { label: translate('ui.unique_ips_2'), value: 'ips' },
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
                    tooltip: {
                      trigger: 'item',
                      renderMode: 'richText',
                      formatter: ({
                        name,
                        value,
                      }: {
                        name: string;
                        value?: number;
                      }) =>
                        `${regionLabel(name)}: ${Number.isFinite(value) ? value : 0}`,
                    },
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
            <Card
              size="small"
              title={translate('ui.top10_ratio_of_areas_visited')}
            >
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
                        : [{ name: t('ui.no_data_2'), value: 0 }],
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
            <Card
              size="small"
              title={translate('ui.visiting_spider_type_statistics')}
            >
              <ReactECharts
                echarts={echarts}
                option={{
                  tooltip: { trigger: 'axis' },
                  grid: { left: 60, right: 20, top: 14, bottom: 24 },
                  xAxis: { type: 'value', minInterval: 1 },
                  yAxis: {
                    type: 'category',
                    data: [...builtInSpiders].reverse().map(monitorLabel),
                  },
                  series: [
                    {
                      type: 'bar',
                      data: [...builtInSpiders]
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
            <Card
              size="small"
              title={translate('ui.visiting_client_statistics')}
            >
              <ReactECharts
                echarts={echarts}
                option={{
                  tooltip: { trigger: 'axis' },
                  grid: { left: 40, right: 16, top: 16, bottom: 32 },
                  xAxis: {
                    type: 'category',
                    data: clientNames.map(monitorLabel),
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
        <Card size="small" title={translate('ui.visit_ip_top5')}>
          <Table
            size="small"
            rowKey="ip"
            pagination={false}
            dataSource={s.topIps}
            locale={{
              emptyText: <Empty description={translate('ui.data_is_empty')} />,
            }}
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
              {
                title: translate('ui.place_of_origin'),
                dataIndex: 'region',
                render: regionLabel,
              },
              { title: translate('ui.requests'), dataIndex: 'requests' },
              { title: 'UV', dataIndex: 'uv' },
              {
                title: translate('ui.traffic'),
                dataIndex: 'traffic',
                render: (v: number) => formatBytes(v),
              },
            ]}
          />
        </Card>

        <Card
          size="small"
          title={translate('ui.most_visited_uri_request_top5')}
        >
          <Table
            size="small"
            rowKey={(r) => `${r.siteName}-${r.uri}`}
            pagination={false}
            dataSource={s.topUris}
            locale={{
              emptyText: <Empty description={translate('ui.data_is_empty')} />,
            }}
            columns={[
              { title: 'URI', dataIndex: 'uri', ellipsis: true },
              {
                title: translate('ui.site'),
                dataIndex: 'siteName',
                width: 160,
              },
              {
                title: translate('ui.requests'),
                dataIndex: 'requests',
                width: 90,
              },
              { title: 'PV', dataIndex: 'pv', width: 70 },
              { title: 'UV', dataIndex: 'uv', width: 70 },
              {
                title: translate('ui.traffic'),
                dataIndex: 'traffic',
                width: 96,
                render: (v: number) => formatBytes(v),
              },
            ]}
          />
        </Card>

        <Card
          size="small"
          title={translate('ui.most_visited_sites_by_spiders_uri_top5')}
        >
          <Table
            size="small"
            rowKey={(r) => `${r.spider}-${r.siteName}-${r.uri}`}
            pagination={false}
            dataSource={s.topSpiderUris}
            locale={{
              emptyText: <Empty description={translate('ui.data_is_empty')} />,
            }}
            columns={[
              {
                title: translate('ui.spider'),
                dataIndex: 'spider',
                render: monitorLabel,
                width: 100,
              },
              {
                title: translate('ui.site'),
                dataIndex: 'siteName',
                width: 160,
              },
              { title: 'URI', dataIndex: 'uri', ellipsis: true },
              {
                title: translate('ui.number_of_visits'),
                dataIndex: 'count',
                width: 90,
              },
            ]}
          />
        </Card>

        <Row gutter={[SPACING.md, SPACING.md]}>
          <Col xs={24} lg={12}>
            <Card
              size="small"
              title={translate('ui.top_50x_status_code_top5_site')}
            >
              <Table
                size="small"
                rowKey="siteName"
                pagination={false}
                dataSource={s.top50xSites}
                locale={{
                  emptyText: (
                    <Empty description={translate('ui.data_is_empty')} />
                  ),
                }}
                columns={[
                  { title: translate('ui.site'), dataIndex: 'siteName' },
                  {
                    title: translate('ui.number_requested'),
                    dataIndex: 'count',
                    width: 90,
                  },
                ]}
              />
            </Card>
          </Col>
          <Col xs={24} lg={12}>
            <Card
              size="small"
              title={translate('ui.top_40x_status_code_top5_site')}
            >
              <Table
                size="small"
                rowKey="siteName"
                pagination={false}
                dataSource={s.top40xSites}
                locale={{
                  emptyText: (
                    <Empty description={translate('ui.data_is_empty')} />
                  ),
                }}
                columns={[
                  { title: translate('ui.site'), dataIndex: 'siteName' },
                  {
                    title: translate('ui.number_requested'),
                    dataIndex: 'count',
                    width: 90,
                  },
                ]}
              />
            </Card>
          </Col>
        </Row>

        <Row gutter={[SPACING.md, SPACING.md]}>
          {(
            [
              ['notFound', translate('ui.404_recent_log')],
              ['perm', translate('ui.file_permissions_updated_log')],
              ['proxy', translate('ui.agent_anomaly_latest_log')],
              ['php', translate('ui.php_anomaly_latest_log')],
              ['lua', translate('ui.lua_error_recent_log')],
              ['other', translate('ui.other_errors_recent_log')],
            ] as const
          ).map(([key, title]) => (
            <Col xs={24} lg={12} key={key}>
              <Card size="small" title={title}>
                <Table
                  size="small"
                  rowKey={(_, idx) => String(idx)}
                  pagination={false}
                  dataSource={s.errorGroups?.[key] ?? []}
                  locale={{
                    emptyText: (
                      <Empty description={translate('ui.data_is_empty')} />
                    ),
                  }}
                  columns={[
                    {
                      title: translate('ui.site'),
                      dataIndex: 'siteName',
                      width: 120,
                    },
                    {
                      title: translate('ui.time_2'),
                      dataIndex: 'time',
                      width: 150,
                    },
                    {
                      title: translate('ui.information'),
                      dataIndex: 'message',
                      ellipsis: true,
                    },
                  ]}
                />
              </Card>
            </Col>
          ))}
        </Row>

        <Card size="small" title={translate('ui.10_new_visitors_information')}>
          <Table
            size="small"
            rowKey="id"
            pagination={false}
            dataSource={s.latestVisitors}
            locale={{
              emptyText: <Empty description={translate('ui.data_is_empty')} />,
            }}
            columns={[
              {
                title: translate('ui.time_2'),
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
              {
                title: translate('ui.place_of_origin'),
                dataIndex: 'region',
                render: regionLabel,
                width: 140,
              },
              {
                title: translate('ui.enter_url_2'),
                dataIndex: 'entryUrl',
                ellipsis: true,
              },
              {
                title: translate('ui.final_visit'),
                dataIndex: 'lastSeenAt',
                width: 160,
                render: (v: number) =>
                  dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss'),
              },
              {
                title: translate('ui.source'),
                dataIndex: 'referer',
                ellipsis: true,
                render: (v: string) => v || t('ui.direct_access'),
              },
              {
                title: translate('ui.status_3'),
                dataIndex: 'status',
                width: 72,
                render: (v: number) => <Tag>{v}</Tag>,
              },
            ]}
          />
        </Card>

        <Card size="small" title={translate('ui.slow_request_site_uri_top5')}>
          <Table
            size="small"
            rowKey={(r) => `${r.siteName}-${r.uri}`}
            pagination={false}
            dataSource={s.topSlowUris}
            locale={{
              emptyText: <Empty description={translate('ui.data_is_empty')} />,
            }}
            columns={[
              {
                title: translate('ui.site'),
                dataIndex: 'siteName',
                width: 180,
              },
              { title: 'URI', dataIndex: 'uri', ellipsis: true },
              {
                title: translate('ui.average_time_ms'),
                dataIndex: 'avgMs',
                width: 120,
              },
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
            locale={{
              emptyText: (
                <Empty description={translate('ui.no_statistics_available')} />
              ),
            }}
            columns={[
              {
                title: translate('ui.period'),
                dataIndex: 'label',
                width: 90,
                fixed: 'left',
              },
              { title: translate('ui.browser_pv'), dataIndex: 'pv' },
              { title: translate('ui.visitors_uv'), dataIndex: 'uv' },
              { title: translate('ui.number_of_ip'), dataIndex: 'ips' },
              {
                title: translate('ui.traffic'),
                dataIndex: 'traffic',
                render: (v: number) => formatBytes(v),
              },
              { title: translate('ui.request'), dataIndex: 'requests' },
              { title: translate('ui.desktop_device'), dataIndex: 'pc' },
              { title: translate('ui.mobile_device'), dataIndex: 'mobile' },
              { title: 'GET', dataIndex: 'getCount' },
              { title: 'POST', dataIndex: 'postCount' },
              { title: translate('ui.slow_request'), dataIndex: 'slowCount' },
              { title: translate('ui.spider'), dataIndex: 'spiderCount' },
            ]}
          />
        </Card>
      </Flex>
    );
  }

  // ========== 形态 2：图表（参考图 1） ==========
  const metricLabels: Record<TrendMetric, string> = {
    pv: translate('ui.browser_pv'),
    uv: translate('ui.number_of_visitors_uv'),
    ips: translate('ui.number_of_ip'),
    traffic: translate('ui.traffic'),
    requests: translate('ui.request'),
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
              name: comparePrev
                ? t('ui.previous_day')
                : t('ui.same_day_last_week'),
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
      name: monitorLabel(name),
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
              title={translate('ui.10_minute_active_users')}
              value={d.activeUsers}
              valueStyle={{ color: token.colorWarning, fontWeight: 700 }}
            />
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {translate('ui.i_ve_been_on_my_own_for_almost')}
            </Typography.Text>
          </Card>
        </Col>
        <Col xs={24} lg={20}>
          <Card size="small" style={{ height: '100%' }}>
            <Row gutter={[SPACING.md, SPACING.md]}>
              {[
                {
                  label: translate('ui.browser_pv'),
                  val: d.summary.pv,
                  prev: d.prevSummary.pv,
                },
                {
                  label: translate('ui.number_of_visitors_uv'),
                  val: d.summary.uv,
                  prev: d.prevSummary.uv,
                },
                {
                  label: translate('ui.number_of_ip'),
                  val: d.summary.ips,
                  prev: d.prevSummary.ips,
                },
                {
                  label: translate('ui.request'),
                  val: d.summary.requests,
                  prev: d.prevSummary.requests,
                },
                {
                  label: translate('ui.traffic'),
                  val: formatBytes(d.summary.traffic),
                  prev: formatBytes(d.prevSummary.traffic),
                },
                {
                  label: translate('ui.spider_reptiles'),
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
                    {translate('ui.for_the_same_period')}
                    {item.prev}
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
            <Card size="small" title={translate('ui.analysis_of_trends')}>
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
                  <Radio value="pv">{translate('ui.browser_pv')}</Radio>
                  <Radio value="uv">
                    {translate('ui.number_of_visitors_uv')}
                  </Radio>
                  <Radio value="ips">{translate('ui.number_of_ip')}</Radio>
                  <Radio value="traffic">{translate('ui.traffic')}</Radio>
                  <Radio value="requests">{translate('ui.request')}</Radio>
                </Radio.Group>

                <Space size={14} wrap>
                  <Space size={4}>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {translate('ui.gravity')}
                    </Typography.Text>
                    <Radio.Group
                      size="small"
                      value={granularity}
                      onChange={(e) =>
                        setGranularity(e.target.value as 'hour' | 'minute')
                      }
                    >
                      <Radio value="minute">{translate('ui.min_4')}</Radio>
                      <Radio value="hour">{translate('ui.hours_2')}</Radio>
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
                      {translate('ui.previous_day')}
                    </Checkbox>
                    <Checkbox
                      checked={compareLastWeek}
                      onChange={(e) => {
                        setCompareLastWeek(e.target.checked);
                        if (e.target.checked) setComparePrev(false);
                      }}
                    >
                      {translate('ui.same_day_last_week')}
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

            <Card size="small" title={translate('ui.spider_analysis')}>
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
              title={translate('ui.qps_sub', d.curQPS)}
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
              title={translate('ui.average_response_time_ms', d.curAvgMs)}
              bodyStyle={{ padding: '8px 12px' }}
            >
              <ReactECharts
                echarts={echarts}
                option={makeMiniOption(
                  t('ui.average_latency'),
                  (d.realtime ?? []).map((p) => p.avgMs),
                  token.colorPrimary,
                  'ms',
                )}
                style={{ height: 158 }}
              />
            </Card>
            <Card
              size="small"
              title={translate('ui.flow', formatTrafficRate(d.curTraffic))}
              bodyStyle={{ padding: '8px 12px' }}
            >
              <ReactECharts
                echarts={echarts}
                option={makeMiniOption(
                  t('ui.outbound_traffic'),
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
          <Card size="small" title={translate('ui.uri_statistics_top100')}>
            <Table
              size="small"
              rowKey="uri"
              pagination={{ pageSize: 8, simple: true }}
              dataSource={d.topUris}
              locale={{
                emptyText: (
                  <Empty description={translate('ui.no_record_available')} />
                ),
              }}
              columns={[
                { title: 'URI', dataIndex: 'uri', ellipsis: true },
                {
                  title: translate('ui.number_requested'),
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
          <Card size="small" title={translate('ui.source_statistics_top100')}>
            <Table
              size="small"
              rowKey="source"
              pagination={{ pageSize: 8, simple: true }}
              dataSource={d.topSources}
              locale={{
                emptyText: (
                  <Empty description={translate('ui.no_record_available')} />
                ),
              }}
              columns={[
                {
                  title: translate('ui.source'),
                  dataIndex: 'source',
                  render: monitorLabel,
                  ellipsis: true,
                },
                {
                  title: translate('ui.number_requested'),
                  dataIndex: 'requests',
                  width: 80,
                  align: 'right',
                },
              ]}
            />
          </Card>
        </Col>
        <Col xs={24} lg={8}>
          <Card size="small" title={translate('ui.ip_statistics_top100')}>
            <Table
              size="small"
              rowKey="source"
              pagination={{ pageSize: 8, simple: true }}
              dataSource={d.topIps}
              locale={{
                emptyText: (
                  <Empty description={translate('ui.no_record_available')} />
                ),
              }}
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
                  title: translate('ui.number_requested'),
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
