import { t as translate } from '../../i18n';
import {
  monitorLabel,
  spiderTypes as builtInSpiders,
} from '../../i18n/monitor';
import { t } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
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

export default function Spiders() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [subTab, setSubTab] = useState('overview');
  const [siteId, setSiteId] = useState('');
  const [range, setRange] = useState('today');
  const [date, setDate] = useState('');
  const [customDates, setCustomDates] = useState<[Dayjs, Dayjs] | null>(null);
  const [selectedSpiders, setSelectedSpiders] =
    useState<string[]>(builtInSpiders);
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
    queryFn: ({ signal }) =>
      getMonitorSpiderLogs(
        {
          siteId: siteId || undefined,
          range: customDates ? undefined : range,
          startDate: customDates?.[0]?.format('YYYY-MM-DD'),
          endDate: customDates?.[1]?.format('YYYY-MM-DD'),
          spiderTypes: spiderFilterParam,
          keyword: keyword || undefined,
          page: logPage,
          page_size: logPageSize,
        },
        signal,
      ),
    enabled: subTab === 'logs',
    placeholderData: (prev) => prev,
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
      ...builtInSpiders,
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
      void message.success(translate('ui.added_spider_rules'));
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
      void message.success(translate('ui.deleted_spider_rules'));
    },
  });

  const ov = overviewQuery.data;
  const spiderTypes = ov?.types ?? builtInSpiders;

  const pieOption = {
    tooltip: { trigger: 'item' },
    series: [
      {
        type: 'pie',
        radius: ['52%', '74%'],
        label: { formatter: '{b}: {d}%', fontSize: 11 },
        data: selectedSpiders.map((name) => ({
          name: monitorLabel(name),
          value: ov?.todayCounts?.[name] ?? 0,
        })),
      },
    ],
  };

  const trendSeries = mergeSeries
    ? [
        {
          name: t('ui.total_crawler_visits'),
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
        name: monitorLabel(sp),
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
          <Typography.Text type="secondary">
            {translate('ui.time_3')}
          </Typography.Text>
          <Segmented
            value={customDates ? '' : range}
            onChange={(v) => {
              setCustomDates(null);
              setRange(String(v));
              setLogPage(1);
              setURLPage(1);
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
            placeholder={[
              translate('ui.custom_start'),
              translate('ui.custom_end'),
            ]}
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
        <Typography.Text type="secondary">
          {translate('ui.spider_type_2')}
        </Typography.Text>
        <Select
          mode="multiple"
          value={selectedSpiders}
          onChange={(vals) => {
            setSelectedSpiders(vals);
            setLogPage(1);
            setURLPage(1);
          }}
          placeholder={translate('ui.click_to_select_the_spider_type')}
          style={{ minWidth: 340, flex: 1 }}
          options={allSpiderOptions.map((t) => ({
            value: t,
            label: monitorLabel(t),
          }))}
        />
        {withSearch && (
          <>
            <Input
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder={translate('ui.please_enter_a_url_or_access_ip')}
              style={{ width: 220 }}
              allowClear
            />
            <Button
              onClick={() => {
                setLogPage(1);
                void logsQuery.refetch();
              }}
            >
              {translate('ui.search_2')}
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
            label: translate('ui.statistical_overview'),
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
                  <Typography.Text type="secondary">
                    {translate('ui.spider_type_2')}
                  </Typography.Text>
                  <Select
                    mode="multiple"
                    value={selectedSpiders}
                    onChange={setSelectedSpiders}
                    style={{ minWidth: 420, flex: 1 }}
                    options={allSpiderOptions.map((t) => ({
                      value: t,
                      label: monitorLabel(t),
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
                              ? translate('ui.today')
                              : range === 'yesterday'
                                ? translate('ui.yesterday')
                                : range === '7d'
                                  ? translate('ui.almost_seven_days')
                                  : translate('ui.almost_30_days'),
                          total: ov?.todayTotal ?? 0,
                          ...Object.fromEntries(
                            spiderTypes.map((t) => [
                              t,
                              ov?.todayCounts?.[t] ?? 0,
                            ]),
                          ),
                        },
                        {
                          rowLabel: translate('ui.previous_period'),
                          total: ov?.prevTotal ?? 0,
                          ...Object.fromEntries(
                            spiderTypes.map((t) => [
                              t,
                              ov?.prevCounts?.[t] ?? 0,
                            ]),
                          ),
                        },
                        {
                          rowLabel: translate('ui.change'),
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
                        {
                          title: translate('ui.total_spiders'),
                          dataIndex: 'total',
                          width: 84,
                        },
                        ...spiderTypes.map((t) => ({
                          title: monitorLabel(t),
                          dataIndex: t,
                          width: 68,
                        })),
                      ]}
                    />
                  </Col>
                </Row>

                <Space size={16} wrap>
                  <Space size={6}>
                    <Typography.Text type="secondary">
                      {translate('ui.time_period')}
                    </Typography.Text>
                    <Radio.Group
                      size="small"
                      value={by}
                      onChange={(e) => setBy(e.target.value as 'hour' | 'day')}
                    >
                      <Radio value="day">{translate('ui.day_by_day')}</Radio>
                      <Radio value="hour">{translate('ui.on_time')}</Radio>
                    </Radio.Group>
                  </Space>
                  <Checkbox
                    checked={mergeSeries}
                    onChange={(e) => setMergeSeries(e.target.checked)}
                  >
                    {translate('ui.merge_presentation')}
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
            label: translate('ui.access_records'),
            children: (
              <Flex vertical gap={SPACING.md}>
                {renderRangeAndSpiderFilter(true)}
                {logsQuery.error && (
                  <Alert
                    type="error"
                    showIcon
                    message={logsQuery.error.message}
                  />
                )}
                <Table
                  size="small"
                  rowKey="id"
                  loading={logsQuery.isLoading}
                  dataSource={logsQuery.data?.list ?? []}
                  locale={{
                    emptyText: logsQuery.error ? null : (
                      <Empty description={translate('ui.no_data_2')} />
                    ),
                  }}
                  pagination={{
                    current: logPage,
                    pageSize: logPageSize,
                    total: logsQuery.data?.total ?? 0,
                    showSizeChanger: true,
                    showTotal: (t) => translate('ui.entries', t),
                    onChange: (p, ps) => {
                      setLogPage(p);
                      setLogPageSize(ps);
                    },
                  }}
                  columns={[
                    {
                      title: translate('ui.date'),
                      dataIndex: 'occurredAt',
                      width: 165,
                      render: (v: number) =>
                        dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss'),
                    },
                    {
                      title: translate('ui.visit_p'),
                      dataIndex: 'ip',
                      width: 140,
                      render: (v: string) => (
                        <Typography.Text style={{ fontFamily: MONO_FONT }}>
                          {v}
                        </Typography.Text>
                      ),
                    },
                    {
                      title: translate('ui.spider_type'),
                      dataIndex: 'spiderType',
                      width: 100,
                      render: (v: string) => (
                        <Tag color="blue">{monitorLabel(v)}</Tag>
                      ),
                    },
                    {
                      title: translate('ui.status_type'),
                      width: 110,
                      render: (_, row) => (
                        <Tag color={row.status >= 400 ? 'red' : 'green'}>
                          {row.status} / {row.method}
                        </Tag>
                      ),
                    },
                    { title: 'URL', dataIndex: 'uri', ellipsis: true },
                    {
                      title: translate('ui.actions_2'),
                      width: 80,
                      render: (_, row) => (
                        <Button
                          type="link"
                          size="small"
                          style={{ padding: 0 }}
                          onClick={() => setLogDetail(row)}
                        >
                          {translate('ui.details_2')}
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
            label: translate('ui.url_line'),
            children: (
              <Flex vertical gap={SPACING.md}>
                {renderRangeAndSpiderFilter(false)}
                <Table
                  size="small"
                  rowKey={(r) => JSON.stringify([r.host, r.uri, r.spiderType])}
                  loading={urlsQuery.isLoading}
                  dataSource={urlsQuery.data?.list ?? []}
                  locale={{
                    emptyText: (
                      <Empty
                        description={translate('ui.no_spider_url_line_for_now')}
                      />
                    ),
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
                      title: translate('ui.spider_type'),
                      dataIndex: 'spiderType',
                      width: 110,
                      render: (v: string) => (
                        <Tag color="green">{monitorLabel(v)}</Tag>
                      ),
                    },
                    {
                      title: translate('ui.number_of_grabs'),
                      dataIndex: 'count',
                      width: 100,
                    },
                  ]}
                />
              </Flex>
            ),
          },
          {
            key: 'config',
            label: translate('ui.spider_configuration'),
            children: (
              <Flex vertical gap={SPACING.md}>
                <Flex justify="space-between" align="center">
                  <Typography.Text type="secondary">
                    {translate(
                      'ui.entire_100_degrees_google_headline_must_be_360',
                    )}
                  </Typography.Text>
                  <Button
                    type="primary"
                    icon={<Plus size={14} />}
                    onClick={() => setAddOpen(true)}
                  >
                    {translate('ui.add_spider_rules')}
                  </Button>
                </Flex>
                <Table
                  size="small"
                  rowKey="id"
                  dataSource={configQuery.data ?? []}
                  locale={{
                    emptyText: (
                      <Empty
                        description={translate(
                          'ui.there_is_no_self_defined_spider_rule',
                        )}
                      />
                    ),
                  }}
                  pagination={false}
                  columns={[
                    {
                      title: translate('ui.spider_name'),
                      dataIndex: 'name',
                      width: 160,
                    },
                    {
                      title: translate('ui.ua_match_normal'),
                      dataIndex: 'pattern',
                      render: (v: string) => (
                        <Typography.Text style={{ fontFamily: MONO_FONT }}>
                          {v}
                        </Typography.Text>
                      ),
                    },
                    {
                      title: translate('ui.status_3'),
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
                      title: translate('ui.actions_2'),
                      width: 80,
                      render: (_, row) => (
                        <Popconfirm
                          title={translate(
                            'ui.confirm_to_delete_the_spider_rule',
                          )}
                          onConfirm={() => deleteMut.mutate(row.id)}
                        >
                          <Button type="link" size="small" danger>
                            {translate('ui.delete_3')}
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
        title={translate('ui.add_spider_rules')}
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
            label={translate('ui.spider_name')}
            name="name"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_a_spider_name'),
              },
            ]}
          >
            <Input placeholder={translate('ui.for_example_apple_spiders')} />
          </Form.Item>
          <Form.Item
            label={translate('ui.ua_match_normal')}
            name="pattern"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_regular_match'),
              },
            ]}
          >
            <Input placeholder={translate('ui.for_example_applebot')} />
          </Form.Item>
        </Form>
      </Modal>

      <RequestLogDetail
        row={logDetail}
        title={translate('ui.crawler_visit_details')}
        onClose={() => setLogDetail(null)}
      />
    </Card>
  );
}
