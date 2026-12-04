import { useState } from 'react';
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
  const [range, setRange] = useState<'24h' | '7d'>('24h');
  const [bansDrawerOpen, setBansDrawerOpen] = useState(false);
  const [bansPage, setBansPage] = useState(1);

  const { data, isLoading, isError, error, refetch, isFetching } = useQuery({
    queryKey: ['waf-overview', range],
    queryFn: () => getWAFOverview(range),
    refetchInterval: 10000,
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
      message.success('WAF 引擎已同步并重载');
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
    },
  });

  const quickBanMutation = useMutation({
    mutationFn: (ip: string) =>
      createWAFBan({
        ip,
        reason: '从 WAF 概览 Top 攻击源手动封禁',
        duration: 86400,
      }),
    onSuccess: () => {
      message.success('已封禁该 IP（24 小时）');
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
      void queryClient.invalidateQueries({ queryKey: ['waf-bans'] });
    },
  });

  const deleteBanMutation = useMutation({
    mutationFn: deleteWAFBan,
    onSuccess: async (_, id) => {
      await removeCachedRows(queryClient, ['waf-bans'], (row) => row.id === id);
      message.success('已解封该 IP');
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
      message.success('已下沉至系统防火墙（nftables）');
      void queryClient.invalidateQueries({ queryKey: ['waf-bans'] });
    },
  });

  if (isError && !data) {
    return (
      <Alert
        type="error"
        showIcon
        message="加载 WAF 概览失败"
        description={error instanceof Error ? error.message : '请稍后重试'}
        action={
          <Button size="small" onClick={() => void refetch()}>
            重试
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
        name: '入站',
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
        name: '出站',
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
        name: '拦截',
        type: 'line',
        smooth: true,
        showSymbol: false,
        itemStyle: { color: token.colorError },
        areaStyle: { opacity: 0.14 },
        data: data.trend.map((p) => p.blocked),
      },
      {
        name: '观察记录',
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
          message="尚未检测到 OpenResty"
          description="WAF 防护引擎依赖 OpenResty（内置 LuaJIT），请先在「应用管理」安装并启动 OpenResty。"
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
                {data.enabled ? 'WAF 防护运行中' : 'WAF 全局防护已关闭'}
              </Typography.Text>
            </Space>
            <Tag color={data.mode === 'block' ? 'red' : 'orange'}>
              {data.mode === 'block' ? '拦截模式' : '仅观察模式'}
            </Tag>
            <Space size={6} wrap>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                近10分钟状态码：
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
              重载引擎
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
              title="今日拦截"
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
              title="今日总请求"
              value={data.todayRequests ?? 0}
              suffix={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  拦截率 {blockRate}%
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
                  <span>活跃封禁 IP</span>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0, height: 'auto' }}
                    onClick={() => setBansDrawerOpen(true)}
                  >
                    管理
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
              title="受保护站点"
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
              title="实时 QPS（近 10 分钟）"
              extra={
                <Tag color="processing" style={{ marginRight: 0 }}>
                  当前 {currentQPS} req/s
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
              title="网站实时流量（近 10 分钟）"
              extra={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  入 {formatTrafficRate(currentIn)} · 出{' '}
                  {formatTrafficRate(currentOut)}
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
            title="防护趋势"
            style={{ height: '100%' }}
            extra={
              <Segmented
                size="small"
                value={range}
                onChange={(val) => setRange(val as '24h' | '7d')}
                options={[
                  { label: '24 小时', value: '24h' },
                  { label: '近 7 天', value: '7d' },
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
            title="受攻击站点 Top 5"
            style={{ height: '100%' }}
          >
            <Table
              size="small"
              rowKey="siteId"
              pagination={false}
              dataSource={data.topSites}
              locale={{ emptyText: <Empty description="暂无记录" /> }}
              columns={[
                { title: '站点', dataIndex: 'name', ellipsis: true },
                {
                  title: '拦截次数',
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
          <Card size="small" title="攻击类型" style={{ height: '100%' }}>
            <Table
              size="small"
              rowKey="group"
              pagination={false}
              dataSource={data.ruleGroups}
              locale={{ emptyText: <Empty description="暂无攻击类型记录" /> }}
              columns={[
                { title: '类型', dataIndex: 'label', ellipsis: true },
                {
                  title: '数量',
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
            title="高频攻击源 IP Top 5"
            style={{ height: '100%' }}
          >
            <Table
              size="small"
              rowKey="ip"
              pagination={false}
              dataSource={data.topIPs.slice(0, 5)}
              locale={{ emptyText: <Empty description="暂无记录" /> }}
              columns={[
                {
                  title: 'IP / 归属地',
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
                        {row.location || '未知'}
                      </Typography.Text>
                    </Space>
                  ),
                },
                {
                  title: '次数',
                  dataIndex: 'count',
                  width: 68,
                  align: 'right',
                },
                {
                  title: '操作',
                  width: 66,
                  align: 'right',
                  render: (_, row) => (
                    <Popconfirm
                      title={`确认封禁 IP ${row.ip}（24 小时）？`}
                      onConfirm={() => quickBanMutation.mutate(row.ip)}
                    >
                      <Button type="link" size="small" danger>
                        封禁
                      </Button>
                    </Popconfirm>
                  ),
                },
              ]}
            />
          </Card>
        </Col>
      </Row>

      {/* 活跃封禁 IP 管理抽屉 */}
      <Drawer
        title="活跃封禁 IP 管理"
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
          locale={{ emptyText: '当前无活跃封禁 IP' }}
          columns={[
            {
              title: 'IP',
              render: (_, row) => (
                <Space direction="vertical" size={0}>
                  <Typography.Text style={{ fontFamily: MONO_FONT }}>
                    {row.ip}
                  </Typography.Text>
                  <Typography.Text type="secondary" style={{ fontSize: 11.5 }}>
                    {row.location || '未知'}
                  </Typography.Text>
                </Space>
              ),
            },
            { title: '封禁原因', dataIndex: 'reason', ellipsis: true },
            {
              title: '到期时间',
              width: 145,
              render: (_, row) =>
                row.expiresAt === 0
                  ? '永久'
                  : dayjs.unix(row.expiresAt).format('MM-DD HH:mm'),
            },
            {
              title: '操作',
              width: 150,
              render: (_, row) => (
                <Space size={4}>
                  {!row.nftSynced && (
                    <Button
                      size="small"
                      type="link"
                      onClick={() => syncFirewallMutation.mutate(row.id)}
                    >
                      下沉防火墙
                    </Button>
                  )}
                  <Popconfirm
                    title={`确认解封 ${row.ip}？`}
                    onConfirm={() => deleteBanMutation.mutate(row.id)}
                  >
                    <Button size="small" type="link" danger>
                      解封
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
