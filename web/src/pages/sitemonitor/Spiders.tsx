import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Checkbox,
  Col,
  DatePicker,
  Empty,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Radio,
  Row,
  Segmented,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import * as echarts from 'echarts/core';
import { LineChart, PieChart } from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import ReactECharts from 'echarts-for-react/esm/core';
import dayjs, { type Dayjs } from 'dayjs';
import { Plus, RefreshCw } from 'lucide-react';
import {
  createMonitorSpiderConfig,
  deleteMonitorSpiderConfig,
  getMonitorSpiderConfigs,
  getMonitorSpiderLogs,
  getMonitorSpiderOverview,
  getMonitorSpiderURLs,
  updateMonitorSpiderConfig,
  type MonitorAccessLogItem,
} from '../../api/siteMonitor';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import { requestAddress } from '../../utils/requestAddress';
import RequestLogDetail from './RequestLogDetail';
import { QuickRangeBar, SiteSelect } from './shared';

echarts.use([
  LineChart,
  PieChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
]);

const DEFAULT_SPIDERS = [
  '百度',
  '谷歌',
  '头条',
  '必应',
  '360',
  '搜狗',
  '神马',
  'Yandex',
  '假蜘蛛',
];

export default function Spiders() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [subTab, setSubTab] = useState('overview');
  const [siteId, setSiteId] = useState('');
  const [range, setRange] = useState('today');
  const [date, setDate] = useState('');
  const [customDates, setCustomDates] = useState<[Dayjs, Dayjs] | null>(null);
  const [selectedSpiders, setSelectedSpiders] =
    useState<string[]>(DEFAULT_SPIDERS);
  const [keyword, setKeyword] = useState('');
  const [by, setBy] = useState<'hour' | 'day'>('hour');
  const [mergeSeries, setMergeSeries] = useState(false);
  const [logPage, setLogPage] = useState(1);
  const [logPageSize, setLogPageSize] = useState(20);
  const [urlPage, setURLPage] = useState(1);
  const [logDetail, setLogDetail] = useState<MonitorAccessLogItem | null>(null);
  const [addOpen, setAddOpen] = useState(false);
  const [form] = Form.useForm();

  const overviewQuery = useQuery({
    queryKey: ['monitor-spiders-overview', siteId, range, date, by],
    queryFn: () =>
      getMonitorSpiderOverview({
        siteId: siteId || undefined,
        range: date ? undefined : range,
        date: date || undefined,
        by,
      }),
    enabled: subTab === 'overview',
    placeholderData: (prev) => prev,
  });

  const logsQuery = useQuery({
    queryKey: [
      'monitor-spiders-logs',
      siteId,
      range,
      customDates?.[0]?.format('YYYY-MM-DD') ?? '',
      customDates?.[1]?.format('YYYY-MM-DD') ?? '',
      selectedSpiders,
      keyword,
      logPage,
      logPageSize,
    ],
    queryFn: () =>
      getMonitorSpiderLogs({
        siteId: siteId || undefined,
        range: customDates ? undefined : range,
        startDate: customDates?.[0]?.format('YYYY-MM-DD'),
        endDate: customDates?.[1]?.format('YYYY-MM-DD'),
        spiderTypes: spiderFilterParam,
        keyword: keyword || undefined,
        page: logPage,
        pageSize: logPageSize,
      }),
    enabled: subTab === 'logs',
  });

  const urlsQuery = useQuery({
    queryKey: [
      'monitor-spiders-urls',
      siteId,
      range,
      customDates?.[0]?.format('YYYY-MM-DD') ?? '',
      customDates?.[1]?.format('YYYY-MM-DD') ?? '',
      selectedSpiders,
      urlPage,
    ],
    queryFn: ({ signal }) =>
      getMonitorSpiderURLs(
        {
          siteId: siteId || undefined,
          range: customDates ? undefined : range,
          startDate: customDates?.[0]?.format('YYYY-MM-DD'),
          endDate: customDates?.[1]?.format('YYYY-MM-DD'),
          spiderTypes: spiderFilterParam,
          page: urlPage,
          page_size: 15,
        },
        signal,
      ),
    enabled: subTab === 'urls',
  });

  const configQuery = useQuery({
    queryKey: ['monitor-spiders-config'],
    queryFn: getMonitorSpiderConfigs,
    enabled: subTab === 'config',
  });

  const allSpiderOptions = Array.from(
    new Set([
      ...DEFAULT_SPIDERS,
      ...(configQuery.data ?? [])
        .filter((r) => r.enabled && r.name)
        .map((r) => r.name),
    ]),
  );

  const spiderFilterParam =
    selectedSpiders.length === 0 ||
    selectedSpiders.length >= allSpiderOptions.length
      ? undefined
      : selectedSpiders.join(',');

  const createMut = useMutation({
    mutationFn: createMonitorSpiderConfig,
    onSuccess: () => {
      setAddOpen(false);
      form.resetFields();
      void queryClient.invalidateQueries({
        queryKey: ['monitor-spiders-config'],
      });
      void message.success('已添加蜘蛛规则');
    },
  });

  const toggleMut = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      updateMonitorSpiderConfig(id, { enabled }),
    onSuccess: () =>
      void queryClient.invalidateQueries({
        queryKey: ['monitor-spiders-config'],
      }),
  });

  const deleteMut = useMutation({
    mutationFn: deleteMonitorSpiderConfig,
    onSuccess: async (_, id) => {
      await removeCachedRows(
        queryClient,
        ['monitor-spiders-config'],
        (row) => row.id === id,
      );
      void message.success('已删除蜘蛛规则');
    },
  });

  const ov = overviewQuery.data;
  const spiderTypes = ov?.types ?? DEFAULT_SPIDERS;

  const pieOption = {
    tooltip: { trigger: 'item' },
    series: [
      {
        type: 'pie',
        radius: ['52%', '74%'],
        label: { formatter: '{b}: {d}%', fontSize: 11 },
        data: selectedSpiders.map((name) => ({
          name,
          value: ov?.todayCounts?.[name] ?? 0,
        })),
      },
    ],
  };

  const trendSeries = mergeSeries
    ? [
        {
          name: '蜘蛛总计',
          type: 'line',
          smooth: true,
          data: (ov?.labels ?? []).map((_, idx) =>
            selectedSpiders.reduce(
              (acc, sp) => acc + (ov?.series?.[sp]?.[idx] ?? 0),
              0,
            ),
          ),
        },
      ]
    : selectedSpiders.map((sp) => ({
        name: sp,
        type: 'line',
        smooth: true,
        data: ov?.series?.[sp] ?? [],
      }));

  const lineOption = {
    tooltip: { trigger: 'axis' },
    legend: { top: 0 },
    grid: { left: 42, right: 16, top: 34, bottom: 26 },
    xAxis: { type: 'category', data: ov?.labels ?? [] },
    yAxis: { type: 'value', minInterval: 1 },
    series: trendSeries,
  };

  const renderRangeAndSpiderFilter = (withSearch = false) => (
    <Flex vertical gap={10}>
      <Space size={12} wrap>
        <SiteSelect
          value={siteId}
          onChange={(next) => {
            setSiteId(next);
            setLogPage(1);
            setURLPage(1);
          }}
        />
        <Space size={8} wrap>
          <Typography.Text type="secondary">时间：</Typography.Text>
          <Segmented
            value={customDates ? '' : range}
            onChange={(v) => {
              setCustomDates(null);
              setRange(String(v));
              setLogPage(1);
              setURLPage(1);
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
            placeholder={['自定义开始', '自定义结束']}
            onChange={(vals) => {
              if (vals && vals[0] && vals[1]) {
                setCustomDates([vals[0], vals[1]]);
              } else {
                setCustomDates(null);
              }
              setLogPage(1);
              setURLPage(1);
            }}
          />
        </Space>
      </Space>

      <Flex align="center" gap={8} wrap="wrap">
        <Typography.Text type="secondary">蜘蛛类型：</Typography.Text>
        <Select
          mode="multiple"
          value={selectedSpiders}
          onChange={(vals) => {
            setSelectedSpiders(vals);
            setLogPage(1);
            setURLPage(1);
          }}
          placeholder="点击选择蜘蛛类型"
          style={{ minWidth: 340, flex: 1 }}
          options={allSpiderOptions.map((t) => ({ value: t, label: t }))}
        />
        {withSearch && (
          <>
            <Input
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="请输入URL或访问IP"
              style={{ width: 220 }}
              allowClear
            />
            <Button
              onClick={() => {
                setLogPage(1);
                void logsQuery.refetch();
              }}
            >
              搜索
            </Button>
          </>
        )}
      </Flex>
    </Flex>
  );

  return (
    <Card size="small">
      <Tabs
        activeKey={subTab}
        onChange={setSubTab}
        tabBarExtraContent={
          <Button
            icon={<RefreshCw size={14} />}
            loading={
              subTab === 'overview'
                ? overviewQuery.isFetching
                : subTab === 'logs'
                  ? logsQuery.isFetching
                  : subTab === 'urls'
                    ? urlsQuery.isFetching
                    : configQuery.isFetching
            }
            onClick={() => {
              if (subTab === 'overview') void overviewQuery.refetch();
              else if (subTab === 'logs') void logsQuery.refetch();
              else if (subTab === 'urls') void urlsQuery.refetch();
              else void configQuery.refetch();
            }}
          />
        }
        items={[
          {
            key: 'overview',
            label: '统计概览',
            children: (
              <Flex vertical gap={SPACING.md}>
                <Space size={12} wrap>
                  <SiteSelect
                    value={siteId}
                    onChange={(next) => {
                      setSiteId(next);
                      setLogPage(1);
                      setURLPage(1);
                    }}
                  />
                  <QuickRangeBar
                    range={range}
                    onRangeChange={setRange}
                    dateValue={date}
                    onDateChange={setDate}
                  />
                </Space>

                <Flex align="center" gap={8} wrap="wrap">
                  <Typography.Text type="secondary">蜘蛛类型：</Typography.Text>
                  <Select
                    mode="multiple"
                    value={selectedSpiders}
                    onChange={setSelectedSpiders}
                    style={{ minWidth: 420, flex: 1 }}
                    options={allSpiderOptions.map((t) => ({
                      value: t,
                      label: t,
                    }))}
                  />
                </Flex>

                <Row gutter={[SPACING.md, SPACING.md]} align="middle">
                  <Col xs={24} lg={8}>
                    <ReactECharts
                      echarts={echarts}
                      option={pieOption}
                      style={{ height: 190 }}
                    />
                  </Col>
                  <Col xs={24} lg={16}>
                    <Table
                      size="small"
                      pagination={false}
                      rowKey="rowLabel"
                      scroll={{ x: 640 }}
                      dataSource={[
                        {
                          rowLabel: date
                            ? date
                            : range === 'today'
                              ? '今日'
                              : range === 'yesterday'
                                ? '昨日'
                                : range === '7d'
                                  ? '近7天'
                                  : '近30天',
                          total: ov?.todayTotal ?? 0,
                          ...Object.fromEntries(
                            spiderTypes.map((t) => [
                              t,
                              ov?.todayCounts?.[t] ?? 0,
                            ]),
                          ),
                        },
                        {
                          rowLabel: '上期对比',
                          total: ov?.prevTotal ?? 0,
                          ...Object.fromEntries(
                            spiderTypes.map((t) => [
                              t,
                              ov?.prevCounts?.[t] ?? 0,
                            ]),
                          ),
                        },
                        {
                          rowLabel: '变化',
                          total: (ov?.todayTotal ?? 0) - (ov?.prevTotal ?? 0),
                          ...Object.fromEntries(
                            spiderTypes.map((t) => [
                              t,
                              (ov?.todayCounts?.[t] ?? 0) -
                                (ov?.prevCounts?.[t] ?? 0),
                            ]),
                          ),
                        },
                      ]}
                      columns={[
                        { title: '', dataIndex: 'rowLabel', width: 60 },
                        { title: '总蜘蛛数', dataIndex: 'total', width: 84 },
                        ...spiderTypes.map((t) => ({
                          title: t,
                          dataIndex: t,
                          width: 68,
                        })),
                      ]}
                    />
                  </Col>
                </Row>

                <Space size={16} wrap>
                  <Space size={6}>
                    <Typography.Text type="secondary">时段：</Typography.Text>
                    <Radio.Group
                      size="small"
                      value={by}
                      onChange={(e) => setBy(e.target.value as 'hour' | 'day')}
                    >
                      <Radio value="day">按日</Radio>
                      <Radio value="hour">按时</Radio>
                    </Radio.Group>
                  </Space>
                  <Checkbox
                    checked={mergeSeries}
                    onChange={(e) => setMergeSeries(e.target.checked)}
                  >
                    合并展示
                  </Checkbox>
                </Space>

                <ReactECharts
                  echarts={echarts}
                  option={lineOption}
                  notMerge
                  style={{ height: 280 }}
                />
              </Flex>
            ),
          },
          {
            key: 'logs',
            label: '访问记录',
            children: (
              <Flex vertical gap={SPACING.md}>
                {renderRangeAndSpiderFilter(true)}
                <Table
                  size="small"
                  rowKey="id"
                  loading={logsQuery.isLoading}
                  dataSource={logsQuery.data?.items ?? []}
                  locale={{ emptyText: <Empty description="暂无数据" /> }}
                  pagination={{
                    current: logPage,
                    pageSize: logPageSize,
                    total: logsQuery.data?.total ?? 0,
                    showSizeChanger: true,
                    showTotal: (t) => `共 ${t} 条`,
                    onChange: (p, ps) => {
                      setLogPage(p);
                      setLogPageSize(ps);
                    },
                  }}
                  columns={[
                    {
                      title: '日期',
                      dataIndex: 'occurredAt',
                      width: 165,
                      render: (v: number) =>
                        dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss'),
                    },
                    {
                      title: '访问ip',
                      dataIndex: 'ip',
                      width: 140,
                      render: (v: string) => (
                        <Typography.Text style={{ fontFamily: MONO_FONT }}>
                          {v}
                        </Typography.Text>
                      ),
                    },
                    {
                      title: '蜘蛛类型',
                      dataIndex: 'spiderType',
                      width: 100,
                      render: (v: string) => <Tag color="blue">{v}</Tag>,
                    },
                    {
                      title: '状态/类型',
                      width: 110,
                      render: (_, row) => (
                        <Tag color={row.status >= 400 ? 'red' : 'green'}>
                          {row.status} / {row.method}
                        </Tag>
                      ),
                    },
                    { title: 'URL', dataIndex: 'uri', ellipsis: true },
                    {
                      title: '操作',
                      width: 80,
                      render: (_, row) => (
                        <Button
                          type="link"
                          size="small"
                          style={{ padding: 0 }}
                          onClick={() => setLogDetail(row)}
                        >
                          详情
                        </Button>
                      ),
                    },
                  ]}
                />
              </Flex>
            ),
          },
          {
            key: 'urls',
            label: 'URL排行',
            children: (
              <Flex vertical gap={SPACING.md}>
                {renderRangeAndSpiderFilter(false)}
                <Table
                  size="small"
                  rowKey={(r) => JSON.stringify([r.host, r.uri, r.spiderType])}
                  loading={urlsQuery.isLoading}
                  dataSource={urlsQuery.data?.items ?? []}
                  locale={{
                    emptyText: <Empty description="暂无蜘蛛 URL 排行" />,
                  }}
                  pagination={{
                    current: urlPage,
                    pageSize: 15,
                    total: urlsQuery.data?.total ?? 0,
                    showSizeChanger: false,
                    onChange: setURLPage,
                  }}
                  columns={[
                    {
                      title: 'URI',
                      dataIndex: 'uri',
                      ellipsis: true,
                      render: (_, row) =>
                        requestAddress(row.host, row.uri, row.scheme),
                    },
                    {
                      title: '蜘蛛类型',
                      dataIndex: 'spiderType',
                      width: 110,
                      render: (v: string) => <Tag color="green">{v}</Tag>,
                    },
                    { title: '抓取次数', dataIndex: 'count', width: 100 },
                  ]}
                />
              </Flex>
            ),
          },
          {
            key: 'config',
            label: '蜘蛛配置',
            children: (
              <Flex vertical gap={SPACING.md}>
                <Flex justify="space-between" align="center">
                  <Typography.Text type="secondary">
                    内置百度/谷歌/头条/必应/360/搜狗/神马/Yandex
                    识别，可追加自定义蜘蛛规则。
                  </Typography.Text>
                  <Button
                    type="primary"
                    icon={<Plus size={14} />}
                    onClick={() => setAddOpen(true)}
                  >
                    添加蜘蛛规则
                  </Button>
                </Flex>
                <Table
                  size="small"
                  rowKey="id"
                  dataSource={configQuery.data ?? []}
                  locale={{
                    emptyText: <Empty description="暂无自定义蜘蛛规则" />,
                  }}
                  pagination={false}
                  columns={[
                    { title: '蜘蛛名称', dataIndex: 'name', width: 160 },
                    {
                      title: 'UA 匹配正则',
                      dataIndex: 'pattern',
                      render: (v: string) => (
                        <Typography.Text style={{ fontFamily: MONO_FONT }}>
                          {v}
                        </Typography.Text>
                      ),
                    },
                    {
                      title: '状态',
                      dataIndex: 'enabled',
                      width: 90,
                      render: (v: boolean, row) => (
                        <Switch
                          size="small"
                          checked={v}
                          onChange={(checked) =>
                            toggleMut.mutate({ id: row.id, enabled: checked })
                          }
                        />
                      ),
                    },
                    {
                      title: '操作',
                      width: 80,
                      render: (_, row) => (
                        <Popconfirm
                          title="确认删除该蜘蛛规则？"
                          onConfirm={() => deleteMut.mutate(row.id)}
                        >
                          <Button type="link" size="small" danger>
                            删除
                          </Button>
                        </Popconfirm>
                      ),
                    },
                  ]}
                />
              </Flex>
            ),
          },
        ]}
      />

      <Modal
        open={addOpen}
        title="添加蜘蛛规则"
        onCancel={() => setAddOpen(false)}
        onOk={() => form.submit()}
        confirmLoading={createMut.isPending}
        destroyOnClose
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ span: 6 }}
          wrapperCol={{ span: 18 }}
          onFinish={(vals) => createMut.mutate(vals)}
        >
          <Form.Item
            label="蜘蛛名称"
            name="name"
            rules={[{ required: true, message: '请输入蜘蛛名称' }]}
          >
            <Input placeholder="例如：苹果蜘蛛" />
          </Form.Item>
          <Form.Item
            label="UA 匹配正则"
            name="pattern"
            rules={[{ required: true, message: '请输入匹配正则' }]}
          >
            <Input placeholder="例如：Applebot" />
          </Form.Item>
        </Form>
      </Modal>

      <RequestLogDetail
        row={logDetail}
        title="蜘蛛访问详情"
        onClose={() => setLogDetail(null)}
      />
    </Card>
  );
}
