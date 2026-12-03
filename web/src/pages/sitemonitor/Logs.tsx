import { useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Col,
  DatePicker,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Row,
  Segmented,
  Space,
  Statistic,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { RefreshCw, Trash2 } from 'lucide-react';
import {
  clearMonitorLogs,
  getMonitorAccessLogs,
  getMonitorErrorLogs,
  getMonitorSlowLogs,
  type MonitorAccessLogItem,
} from '../../api/siteMonitor';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import { SiteSelect, formatBytes } from './shared';

const ERR_CAT_LABELS: { key: string; label: string; color?: string }[] = [
  { key: '', label: '全部错误' },
  { key: 'notFound', label: '404', color: 'orange' },
  { key: 'perm', label: '文件权限', color: 'volcano' },
  { key: 'proxy', label: '代理异常', color: 'red' },
  { key: 'php', label: 'PHP异常', color: 'magenta' },
  { key: 'lua', label: 'Lua错误', color: 'purple' },
  { key: 'other', label: '其他错误', color: 'default' },
];

export default function Logs() {
  const { message } = App.useApp();
  const [searchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const [subTab, setSubTab] = useState<'error' | 'access' | 'slow'>('error');
  const [siteId, setSiteId] = useState(() => searchParams.get('siteId') ?? '');
  const [range, setRange] = useState('today');
  const [customDates, setCustomDates] = useState<[Dayjs, Dayjs] | null>(null);
  const [category, setCategory] = useState('');
  const [keyword, setKeyword] = useState('');
  const [ip, setIp] = useState('');
  const [page, setPage] = useState(1);

  const timeParams = {
    range: customDates ? undefined : range,
    startDate: customDates?.[0]?.format('YYYY-MM-DD'),
    endDate: customDates?.[1]?.format('YYYY-MM-DD'),
  };

  const errorQuery = useQuery({
    queryKey: ['monitor-logs-error', siteId, timeParams, category, keyword],
    queryFn: () =>
      getMonitorErrorLogs({
        siteId: siteId || undefined,
        ...timeParams,
        category: category || undefined,
        keyword: keyword || undefined,
      }),
    enabled: subTab === 'error',
    placeholderData: (prev) => prev,
  });

  const accessQuery = useQuery({
    queryKey: ['monitor-logs-access', siteId, timeParams, keyword, ip, page],
    queryFn: () =>
      getMonitorAccessLogs({
        siteId: siteId || undefined,
        ...timeParams,
        keyword: keyword || undefined,
        ip: ip || undefined,
        page,
        pageSize: 20,
      }),
    enabled: subTab === 'access',
    placeholderData: (prev) => prev,
  });

  const slowQuery = useQuery({
    queryKey: ['monitor-logs-slow', siteId, timeParams, keyword, ip, page],
    queryFn: () =>
      getMonitorSlowLogs({
        siteId: siteId || undefined,
        ...timeParams,
        keyword: keyword || undefined,
        ip: ip || undefined,
        page,
        pageSize: 20,
      }),
    enabled: subTab === 'slow',
    placeholderData: (prev) => prev,
  });

  const clearMut = useMutation({
    mutationFn: (kind: 'access' | 'slow') => clearMonitorLogs(kind),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['monitor-logs-access'] });
      void queryClient.invalidateQueries({ queryKey: ['monitor-logs-slow'] });
      void message.success('日志已清空');
    },
  });

  const accessCols = [
    {
      title: '时间',
      dataIndex: 'occurredAt',
      width: 165,
      render: (v: number) => dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    { title: '域名', dataIndex: 'host', width: 150, ellipsis: true },
    {
      title: 'IP',
      dataIndex: 'ip',
      width: 130,
      render: (v: string, row: MonitorAccessLogItem) => (
        <Tooltip
          title={
            row.peerIP && row.peerIP !== v
              ? `转发 IP · 连接 IP ${row.peerIP}`
              : undefined
          }
        >
          <Typography.Text style={{ fontFamily: MONO_FONT }}>
            {v}
          </Typography.Text>
        </Tooltip>
      ),
    },
    {
      title: '方法',
      dataIndex: 'method',
      width: 72,
      render: (v: string) => <Tag>{v}</Tag>,
    },
    { title: 'URI', dataIndex: 'uri', ellipsis: true },
    {
      title: '状态',
      dataIndex: 'status',
      width: 72,
      render: (v: number) => (
        <Tag color={v >= 500 ? 'red' : v >= 400 ? 'orange' : 'green'}>{v}</Tag>
      ),
    },
    {
      title: '耗时',
      dataIndex: 'reqMs',
      width: 82,
      render: (v: number) => `${v} ms`,
    },
    {
      title: '流量',
      dataIndex: 'bytesOut',
      width: 90,
      render: (v: number) => formatBytes(v),
    },
    { title: '客户端', dataIndex: 'clientType', width: 84 },
  ];

  const handleRefresh = () => {
    if (subTab === 'error') void errorQuery.refetch();
    else if (subTab === 'access') void accessQuery.refetch();
    else void slowQuery.refetch();
  };

  const stats = errorQuery.data?.stats ?? {
    total: 0,
    notFound: 0,
    perm: 0,
    proxy: 0,
    php: 0,
    lua: 0,
    other: 0,
  };

  return (
    <Flex vertical gap={SPACING.md}>
      <Card size="small">
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Space size={10} wrap>
            <SiteSelect
              value={siteId}
              onChange={(v) => {
                setSiteId(v);
                setPage(1);
              }}
            />
            <Segmented
              value={customDates ? '' : range}
              onChange={(v) => {
                setCustomDates(null);
                setRange(String(v));
                setPage(1);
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
                setPage(1);
              }}
            />
            {subTab !== 'error' && (
              <Input
                value={ip}
                onChange={(e) => {
                  setIp(e.target.value);
                  setPage(1);
                }}
                placeholder="筛选 IP"
                style={{ width: 140 }}
                allowClear
              />
            )}
            <Input
              value={keyword}
              onChange={(e) => {
                setKeyword(e.target.value);
                setPage(1);
              }}
              placeholder="关键词 / URI / UA"
              style={{ width: 200 }}
              allowClear
            />
          </Space>

          <Space>
            {subTab !== 'error' && (
              <Popconfirm
                title={`确认清空${subTab === 'slow' ? '慢日志' : '网站日志'}？`}
                onConfirm={() => clearMut.mutate(subTab)}
              >
                <Button danger icon={<Trash2 size={14} />}>
                  清空
                </Button>
              </Popconfirm>
            )}
            <Button
              icon={<RefreshCw size={14} />}
              loading={
                subTab === 'error'
                  ? errorQuery.isFetching
                  : subTab === 'access'
                    ? accessQuery.isFetching
                    : slowQuery.isFetching
              }
              onClick={handleRefresh}
            />
          </Space>
        </Flex>
      </Card>

      <Card size="small">
        <Tabs
          activeKey={subTab}
          onChange={(k) => {
            setSubTab(k as 'error' | 'access' | 'slow');
            setPage(1);
          }}
          items={[
            {
              key: 'error',
              label: '错误日志',
              children: (
                <Flex vertical gap={SPACING.md}>
                  <Card size="small" title="错误分析统计">
                    <Row gutter={[SPACING.sm, SPACING.sm]}>
                      {ERR_CAT_LABELS.map((item) => {
                        const val =
                          item.key === ''
                            ? stats.total
                            : (stats[item.key as keyof typeof stats] ?? 0);
                        const active = category === item.key;
                        return (
                          <Col xs={12} sm={8} md={3} key={item.key || 'all'}>
                            <Card
                              size="small"
                              hoverable
                              onClick={() => setCategory(item.key)}
                              style={{
                                borderColor: active ? '#1677ff' : undefined,
                              }}
                            >
                              <Statistic title={item.label} value={val} />
                            </Card>
                          </Col>
                        );
                      })}
                    </Row>
                  </Card>

                  <Table
                    size="small"
                    rowKey={(_, idx) => String(idx)}
                    dataSource={errorQuery.data?.items ?? []}
                    locale={{ emptyText: <Empty description="暂无错误日志" /> }}
                    pagination={{ pageSize: 20 }}
                    columns={[
                      { title: '站点', dataIndex: 'siteName', width: 150 },
                      { title: '时间', dataIndex: 'time', width: 165 },
                      {
                        title: '类型',
                        dataIndex: 'category',
                        width: 95,
                        render: (cat: string) => {
                          const meta = ERR_CAT_LABELS.find(
                            (x) => x.key === cat,
                          );
                          return (
                            <Tag color={meta?.color}>{meta?.label ?? cat}</Tag>
                          );
                        },
                      },
                      {
                        title: '日志内容',
                        dataIndex: 'content',
                        render: (v: string) => (
                          <Typography.Text
                            style={{ fontFamily: MONO_FONT, fontSize: 12 }}
                          >
                            {v}
                          </Typography.Text>
                        ),
                      },
                    ]}
                  />
                </Flex>
              ),
            },
            {
              key: 'access',
              label: '网站日志',
              children: (
                <Table
                  size="small"
                  rowKey="id"
                  dataSource={accessQuery.data?.items ?? []}
                  locale={{ emptyText: <Empty description="暂无访问日志" /> }}
                  pagination={{
                    current: page,
                    pageSize: 20,
                    total: accessQuery.data?.total ?? 0,
                    onChange: setPage,
                  }}
                  columns={accessCols}
                />
              ),
            },
            {
              key: 'slow',
              label: '慢日志',
              children: (
                <Table
                  size="small"
                  rowKey="id"
                  dataSource={slowQuery.data?.items ?? []}
                  locale={{ emptyText: <Empty description="暂无慢请求日志" /> }}
                  pagination={{
                    current: page,
                    pageSize: 20,
                    total: slowQuery.data?.total ?? 0,
                    onChange: setPage,
                  }}
                  columns={accessCols}
                />
              ),
            },
          ]}
        />
      </Card>
    </Flex>
  );
}
