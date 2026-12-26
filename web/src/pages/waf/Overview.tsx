import { bi, t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Drawer,
  Empty,
  Flex,
  Popconfirm,
  Progress,
  Row,
  Segmented,
  Skeleton,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
  theme,
} from 'antd';
import * as echarts from 'echarts/core';
import { LineChart } from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import ReactECharts from 'echarts-for-react/esm/core';
import dayjs from 'dayjs';
import { RefreshCw, RotateCcw, Shield } from 'lucide-react';
import {
  createWAFBan,
  deleteWAFBan,
  getWAFOverview,
  listWAFBans,
  syncWAFBanFirewall,
  syncWAFEngine,
} from '../../api/waf';
import { MONO_FONT, SPACING } from '../../styles/tokens';

echarts.use([
  LineChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
]);

function formatTrafficRate(bytesPerSec: number): string {
  if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return '0 B/s';
  if (bytesPerSec >= 1024 * 1024) {
    return `${(bytesPerSec / (1024 * 1024)).toFixed(2)} MB/s`;
  }
  if (bytesPerSec >= 1024) {
    return `${(bytesPerSec / 1024).toFixed(1)} KB/s`;
  }
  return `${Math.round(bytesPerSec)} B/s`;
}

export default function Overview() {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [range, setRange] = useState<'24h' | '7d' | '30d'>('24h');
  const [bansDrawerOpen, setBansDrawerOpen] = useState(false);
  const [bansPage, setBansPage] = useState(1);

  const { data, isLoading, isError, error, refetch, isFetching } = useQuery({
    queryKey: ['waf-overview', range],
    queryFn: () => getWAFOverview(range),
    refetchInterval: 5000,
    refetchIntervalInBackground: false,
    placeholderData: (prev) => prev,
  });

  const bansQuery = useQuery({
    queryKey: ['waf-bans', bansPage],
    queryFn: ({ signal }) => listWAFBans({ page: bansPage, size: 15 }, signal),
    enabled: bansDrawerOpen,
  });

  const syncMutation = useMutation({
    mutationFn: syncWAFEngine,
    onSuccess: () => {
      message.success(translate('ui.waf_engine_synchronized_and_reloaded'));
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
    },
  });

  const quickBanMutation = useMutation({
    mutationFn: (ip: string) =>
      createWAFBan({
        ip,
        reason: translate('ui.from_waf_overview_top_attack_source_manual_ban'),
        duration: 86400,
      }),
    onSuccess: () => {
      message.success(translate('ui.the_ip_24_hours_is_blocked'));
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
      void queryClient.invalidateQueries({ queryKey: ['waf-bans'] });
    },
  });

  const deleteBanMutation = useMutation({
    mutationFn: deleteWAFBan,
    onSuccess: async (_, id) => {
      await removeCachedRows(queryClient, ['waf-bans'], (row) => row.id === id);
      message.success(translate('ui.unsealed_the_ip'));
      void queryClient.invalidateQueries({
        queryKey: ['waf-bans-history'],
        refetchType: 'none',
      });
      void queryClient.invalidateQueries({
        queryKey: ['waf-overview'],
        refetchType: 'none',
      });
    },
  });

  const syncFirewallMutation = useMutation({
    mutationFn: syncWAFBanFirewall,
    onSuccess: () => {
      message.success(translate('ui.sinked_to_system_firewalls_nftables'));
      void queryClient.invalidateQueries({ queryKey: ['waf-bans'] });
    },
  });

  if (isError && !data) {
    return (
      <Alert
        type="error"
        showIcon
        message={translate('ui.failed_to_load_waf_overview')}
        description={
          error instanceof Error
            ? error.message
            : translate('ui.please_try_again_later')
        }
        action={
          <Button size="small" onClick={() => void refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );
  }

  if (isLoading && !data) {
    return <Skeleton active />;
  }
  if (!data) return null;

  const tooltipStyle = {
    backgroundColor: token.colorBgElevated,
    borderColor: token.colorBorderSecondary,
    textStyle: { color: token.colorText },
  };

  const qpsSeries = data.realtimeQPS ?? [];
  const trafficSeries = data.realtimeTraffic ?? [];
  const currentQPS = qpsSeries.length ? qpsSeries[qpsSeries.length - 1].qps : 0;
  const currentIn = trafficSeries.length
    ? trafficSeries[trafficSeries.length - 1].inBytesPerSec
    : 0;
  const currentOut = trafficSeries.length
    ? trafficSeries[trafficSeries.length - 1].outBytesPerSec
    : 0;

  const qpsOption = {
    animation: false,
    tooltip: { trigger: 'axis', ...tooltipStyle },
    grid: { left: 42, right: 14, top: 18, bottom: 24 },
    xAxis: {
      type: 'category',
      data: qpsSeries.map((p) => dayjs.unix(p.ts).format('HH:mm:ss')),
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
        name: 'QPS',
        type: 'line',
        smooth: true,
        showSymbol: false,
        itemStyle: { color: token.colorPrimary },
        areaStyle: { opacity: 0.14 },
        data: qpsSeries.map((p) => p.qps),
      },
    ],
  };

  const trafficOption = {
    animation: false,
    tooltip: {
      trigger: 'axis',
      ...tooltipStyle,
      valueFormatter: (v: number) => `${v.toFixed(1)} KB/s`,
    },
    legend: {
      top: 0,
      right: 0,
      textStyle: { color: token.colorTextSecondary, fontSize: 11 },
    },
    grid: { left: 48, right: 14, top: 24, bottom: 24 },
    xAxis: {
      type: 'category',
      data: trafficSeries.map((p) => dayjs.unix(p.ts).format('HH:mm:ss')),
      axisLabel: { color: token.colorTextTertiary, fontSize: 11 },
      axisLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    yAxis: {
      type: 'value',
      axisLabel: {
        color: token.colorTextTertiary,
        fontSize: 11,
        formatter: '{value} KB/s',
      },
      splitLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    series: [
      {
        name: t('ui.inbound'),
        type: 'line',
        smooth: true,
        showSymbol: false,
        itemStyle: { color: token.colorSuccess },
        areaStyle: { opacity: 0.1 },
        data: trafficSeries.map((p) =>
          Number((p.inBytesPerSec / 1024).toFixed(2)),
        ),
      },
      {
        name: t('ui.outbound'),
        type: 'line',
        smooth: true,
        showSymbol: false,
        itemStyle: { color: token.colorInfo },
        areaStyle: { opacity: 0.1 },
        data: trafficSeries.map((p) =>
          Number((p.outBytesPerSec / 1024).toFixed(2)),
        ),
      },
    ],
  };

  const trendOption = {
    tooltip: { trigger: 'axis', ...tooltipStyle },
    legend: {
      top: 0,
      textStyle: { color: token.colorTextSecondary },
    },
    grid: { left: 42, right: 16, top: 34, bottom: 26 },
    xAxis: {
      type: 'category',
      data: data.trend.map((p) =>
        dayjs.unix(p.ts).format(range === '24h' ? 'HH:mm' : 'MM-DD HH:mm'),
      ),
      axisLabel: { color: token.colorTextTertiary },
      axisLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      axisLabel: { color: token.colorTextTertiary },
      splitLine: { lineStyle: { color: token.colorBorderSecondary } },
    },
    series: [
      {
        name: t('ui.blocked_2'),
        type: 'line',
        smooth: true,
        showSymbol: false,
        itemStyle: { color: token.colorError },
        areaStyle: { opacity: 0.14 },
        data: data.trend.map((p) => p.blocked),
      },
      {
        name: t('ui.observed'),
        type: 'line',
        smooth: true,
        showSymbol: false,
        itemStyle: { color: token.colorWarning },
        areaStyle: { opacity: 0.1 },
        data: data.trend.map((p) => p.observed),
      },
    ],
  };

  const blockRate =
    data.todayRequests > 0
      ? ((data.todayBlocked / data.todayRequests) * 100).toFixed(2)
      : '0.00';

  const statusBar = data.statusSummary ?? {
    s2xx: 0,
    s4xx: 0,
    s444: 0,
    s5xx: 0,
  };

  return (
    <Flex vertical gap={SPACING.lg}>
      {!data.engine.openRestyInstalled && (
        <Alert
          type="warning"
          showIcon
          message={translate('ui.openretty_not_detected')}
          description={translate(
            'ui.the_waf_protection_engine_relies_on_openresty_inline',
          )}
        />
      )}

      {/* 顶部状态栏（与全局设置顶部卡片保持一致） */}
      <Card size="small">
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={SPACING.md}
        >
          <Space size={SPACING.md} wrap>
            <Space size={8}>
              <Shield
                size={18}
                color={
                  data.enabled && data.engine.engineMounted
                    ? token.colorSuccess
                    : token.colorTextTertiary
                }
              />
              <Typography.Text strong style={{ fontSize: 15 }}>
                {data.enabled
                  ? translate('ui.waf_protection_operation_in_progress')
                  : translate('ui.waf_global_protection_is_off')}
              </Typography.Text>
            </Space>
            <Tag color={data.mode === 'block' ? 'red' : 'orange'}>
              {data.mode === 'block'
                ? translate('ui.blocking_mode')
                : translate('ui.monitoring_only')}
            </Tag>
            <Space size={6} wrap>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {translate('ui.almost_10_minutes_of_status_code')}
              </Typography.Text>
              <Tag color="success">2xx/3xx: {statusBar.s2xx}</Tag>
              <Tag color="warning">4xx: {statusBar.s4xx}</Tag>
              <Tag color="volcano">444: {statusBar.s444}</Tag>
              <Tag color={statusBar.s5xx > 0 ? 'error' : 'default'}>
                5xx: {statusBar.s5xx}
              </Tag>
            </Space>
          </Space>

          <Space wrap>
            <Button
              type="primary"
              icon={<RotateCcw size={14} />}
              loading={syncMutation.isPending}
              onClick={() => syncMutation.mutate()}
            >
              {translate('ui.reload_engine')}
            </Button>
            <Button
              icon={<RefreshCw size={14} />}
              loading={isFetching}
              onClick={() => void refetch()}
            />
          </Space>
        </Flex>
      </Card>

      {/* 核心指标卡片 */}
      <Row gutter={[SPACING.md, SPACING.md]}>
        <Col xs={12} md={6}>
          <Card size="small">
            <Statistic
              title={translate('ui.interception_today')}
              value={data.todayBlocked}
              valueStyle={{
                color:
                  data.todayBlocked > 0 ? token.colorError : token.colorText,
              }}
            />
          </Card>
        </Col>
        <Col xs={12} md={6}>
          <Card size="small">
            <Statistic
              title={translate('ui.today_s_request')}
              value={data.todayRequests ?? 0}
              suffix={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {translate('ui.interception_rate')}
                  {blockRate}%
                </Typography.Text>
              }
            />
          </Card>
        </Col>
        <Col xs={12} md={6}>
          <Card size="small">
            <Statistic
              title={
                <Flex justify="space-between" align="center">
                  <span>{translate('ui.active_ban_ip')}</span>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0, height: 'auto' }}
                    onClick={() => setBansDrawerOpen(true)}
                  >
                    {translate('ui.management_2')}
                  </Button>
                </Flex>
              }
              value={data.activeBans}
            />
          </Card>
        </Col>
        <Col xs={12} md={6}>
          <Card size="small">
            <Statistic
              title={translate('ui.protected_sites')}
              value={data.protectedSites}
              suffix={`/ ${data.totalSites}`}
            />
          </Card>
        </Col>
      </Row>

      {/* 中区：左侧上下 (实时 QPS + 网站实时流量)，右侧 (防护趋势) */}
      <Row gutter={[SPACING.lg, SPACING.lg]}>
        <Col xs={24} lg={8}>
          <Flex vertical gap={SPACING.md}>
            <Card
              size="small"
              title={translate('ui.real_time_qps_near_10_minutes')}
              extra={
                <Tag color="processing" style={{ marginRight: 0 }}>
                  {translate('ui.current_3')}
                  {currentQPS} req/s
                </Tag>
              }
            >
              <ReactECharts
                echarts={echarts}
                option={qpsOption}
                style={{ height: 152 }}
              />
            </Card>
            <Card
              size="small"
              title={translate('ui.real_time_traffic_on_the_website_nearly_10')}
              extra={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {translate('ui.enter')}
                  {formatTrafficRate(currentIn)}
                  {translate('ui.out')} {formatTrafficRate(currentOut)}
                </Typography.Text>
              }
            >
              <ReactECharts
                echarts={echarts}
                option={trafficOption}
                style={{ height: 152 }}
              />
            </Card>
          </Flex>
        </Col>
        <Col xs={24} lg={16}>
          <Card
            size="small"
            title={translate('ui.protection_trends')}
            style={{ height: '100%' }}
            extra={
              <Segmented
                size="small"
                value={range}
                onChange={(val) => setRange(val as '24h' | '7d' | '30d')}
                options={[
                  { label: translate('ui.24_hours'), value: '24h' },
                  { label: translate('ui.nearly_7_days'), value: '7d' },
                  { label: bi('近 30 天', '30d'), value: '30d' },
                ]}
              />
            }
          >
            <ReactECharts
              echarts={echarts}
              option={trendOption}
              style={{ height: 376 }}
            />
          </Card>
        </Col>
      </Row>

      {/* 底区：受攻击站点 Top 5 + 攻击类型排行 + 高频攻击源 IP Top 5 */}
      <Row gutter={[SPACING.lg, SPACING.lg]}>
        <Col xs={24} lg={8}>
          <Card
            size="small"
            title={translate('ui.targeted_site_top_5')}
            style={{ height: '100%' }}
          >
            <Table
              size="small"
              rowKey="siteId"
              pagination={false}
              dataSource={data.topSites}
              locale={{
                emptyText: (
                  <Empty description={translate('ui.no_record_available')} />
                ),
              }}
              columns={[
                {
                  title: translate('ui.site'),
                  dataIndex: 'name',
                  ellipsis: true,
                },
                {
                  title: translate('ui.blocks'),
                  dataIndex: 'count',
                  width: 90,
                  align: 'right',
                  render: (v: number) => <Tag color="red">{v}</Tag>,
                },
              ]}
            />
          </Card>
        </Col>
        <Col xs={24} lg={8}>
          <Card
            size="small"
            title={translate('ui.type_of_attack')}
            style={{ height: '100%' }}
          >
            <Table
              size="small"
              rowKey="group"
              pagination={false}
              dataSource={data.ruleGroups}
              locale={{
                emptyText: (
                  <Empty
                    description={translate('ui.no_record_of_type_of_attack')}
                  />
                ),
              }}
              columns={[
                {
                  title: translate('ui.type'),
                  dataIndex: 'label',
                  ellipsis: true,
                },
                {
                  title: translate('ui.number'),
                  dataIndex: 'count',
                  width: 90,
                  align: 'right',
                  render: (v: number) => <Tag color="orange">{v}</Tag>,
                },
              ]}
            />
          </Card>
        </Col>
        <Col xs={24} lg={8}>
          <Card
            size="small"
            title={translate('ui.high_frequency_attack_source_ip_top_5')}
            style={{ height: '100%' }}
          >
            <Table
              size="small"
              rowKey="ip"
              pagination={false}
              dataSource={data.topIPs.slice(0, 5)}
              locale={{
                emptyText: (
                  <Empty description={translate('ui.no_record_available')} />
                ),
              }}
              columns={[
                {
                  title: translate('ui.ip_place_of_origin'),
                  render: (_, row) => (
                    <Space direction="vertical" size={0}>
                      <Typography.Text
                        style={{ fontFamily: MONO_FONT, fontSize: 12.5 }}
                      >
                        {row.ip}
                      </Typography.Text>
                      <Typography.Text
                        type="secondary"
                        style={{ fontSize: 11 }}
                      >
                        {row.location || translate('ui.unknown')}
                      </Typography.Text>
                    </Space>
                  ),
                },
                {
                  title: translate('ui.number_2'),
                  dataIndex: 'count',
                  width: 68,
                  align: 'right',
                },
                {
                  title: translate('ui.actions_2'),
                  width: 112,
                  align: 'right',
                  render: (_, row) => (
                    <Space size={4}>
                      <Button
                        type="link"
                        size="small"
                        onClick={() =>
                          void navigate(
                            `/waf/events?ip=${encodeURIComponent(row.ip)}`,
                          )
                        }
                      >
                        {bi('记录', 'Logs')}
                      </Button>
                      <Popconfirm
                        title={translate(
                          'ui.confirm_block_ip_24_hours',
                          row.ip,
                        )}
                        onConfirm={() => quickBanMutation.mutate(row.ip)}
                      >
                        <Button type="link" size="small" danger>
                          {translate('ui.block')}
                        </Button>
                      </Popconfirm>
                    </Space>
                  ),
                },
              ]}
            />
          </Card>
        </Col>
      </Row>

      {/* 攻击来源地区 Top 10 */}
      <Card
        size="small"
        title={bi('攻击来源地区 Top 10', 'Top 10 Attack Regions')}
      >
        {(() => {
          const locations = data.topLocations ?? [];
          const maxCount = locations[0]?.count || 1;
          return (
            <Table
              size="small"
              rowKey="location"
              pagination={false}
              dataSource={locations}
              locale={{
                emptyText: (
                  <Empty description={translate('ui.no_record_available')} />
                ),
              }}
              columns={[
                {
                  title: bi('国家 / 地区', 'Region'),
                  dataIndex: 'location',
                  width: 220,
                  render: (v: string) =>
                    v && v !== '-' ? v : translate('ui.unknown'),
                },
                {
                  title: bi('攻击占比', 'Share'),
                  render: (_, row) => (
                    <Progress
                      percent={Math.max(
                        2,
                        Math.round((row.count / maxCount) * 100),
                      )}
                      showInfo={false}
                      strokeColor={token.colorError}
                      size="small"
                    />
                  ),
                },
                {
                  title: translate('ui.blocks'),
                  dataIndex: 'count',
                  width: 100,
                  align: 'right',
                  render: (v: number) => <Tag color="red">{v}</Tag>,
                },
              ]}
            />
          );
        })()}
      </Card>

      {/* 活跃封禁 IP 管理抽屉 */}
      <Drawer
        title={translate('ui.actively_block_ip_administration')}
        width={680}
        open={bansDrawerOpen}
        onClose={() => setBansDrawerOpen(false)}
      >
        <Table
          size="small"
          rowKey="id"
          loading={bansQuery.isLoading}
          dataSource={bansQuery.data?.list ?? []}
          pagination={{
            current: bansPage,
            pageSize: 15,
            total: bansQuery.data?.total ?? 0,
            showSizeChanger: false,
            onChange: setBansPage,
          }}
          locale={{
            emptyText: translate(
              'ui.there_is_currently_no_active_containment_ip',
            ),
          }}
          columns={[
            {
              title: 'IP',
              render: (_, row) => (
                <Space direction="vertical" size={0}>
                  <Typography.Text style={{ fontFamily: MONO_FONT }}>
                    {row.ip}
                  </Typography.Text>
                  <Typography.Text type="secondary" style={{ fontSize: 11.5 }}>
                    {row.location || translate('ui.unknown')}
                  </Typography.Text>
                </Space>
              ),
            },
            {
              title: translate('ui.reason_for_ban'),
              dataIndex: 'reason',
              ellipsis: true,
            },
            {
              title: translate('ui.due_date'),
              width: 145,
              render: (_, row) =>
                row.expiresAt === 0
                  ? translate('ui.permanent')
                  : dayjs.unix(row.expiresAt).format('MM-DD HH:mm'),
            },
            {
              title: translate('ui.actions_2'),
              width: 150,
              render: (_, row) => (
                <Space size={4}>
                  {!row.nftSynced && (
                    <Button
                      size="small"
                      type="link"
                      onClick={() => syncFirewallMutation.mutate(row.id)}
                    >
                      {translate('ui.down_the_firewall')}
                    </Button>
                  )}
                  <Popconfirm
                    title={translate('ui.confirm_unlock', row.ip)}
                    onConfirm={() => deleteBanMutation.mutate(row.id)}
                  >
                    <Button size="small" type="link" danger>
                      {translate('ui.unblock')}
                    </Button>
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Drawer>
    </Flex>
  );
}
