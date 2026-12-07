import { t as translate } from '../../i18n';
import { monitorLabel } from '../../i18n/monitor';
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
  getMonitorErrorLogs,
  getMonitorLogs,
  type MonitorAccessLogItem,
} from '../../api/siteMonitor';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import RequestLogDetail from './RequestLogDetail';
import { SiteSelect, formatBytes } from './shared';
import './Logs.css';

const accessLogScroll = { x: 1100 };

const ERR_CAT_LABELS: { key: string; label: string; color?: string }[] = [
  { key: '', label: translate('ui.all_errors') },
  { key: 'notFound', label: '404', color: 'orange' },
  { key: 'perm', label: translate('ui.file_permissions'), color: 'volcano' },
  { key: 'proxy', label: translate('ui.proxy_anomalies'), color: 'red' },
  { key: 'php', label: translate('ui.php_anomaly'), color: 'magenta' },
  { key: 'lua', label: translate('ui.lua_error'), color: 'purple' },
  { key: 'other', label: translate('ui.other_errors'), color: 'default' },
];

export default function Logs() {
  const { message, modal } = App.useApp();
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
  const [detail, setDetail] = useState<MonitorAccessLogItem | null>(null);

  const timeParams = {
    range: customDates ? undefined : range,
    startDate: customDates?.[0]?.format('YYYY-MM-DD'),
    endDate: customDates?.[1]?.format('YYYY-MM-DD'),
  };
  const filters = {
    siteId: siteId || undefined,
    keyword: keyword.trim() || undefined,
    ip: ip.trim() || undefined,
  };
  const logParams = { ...filters, ...timeParams, page, page_size: 20 };

  const errorQuery = useQuery({
    queryKey: [
      'monitor-logs-error',
      siteId,
      timeParams,
      category,
      keyword,
      page,
    ],
    queryFn: ({ signal }) =>
      getMonitorErrorLogs(
        {
          siteId: siteId || undefined,
          ...timeParams,
          category: category || undefined,
          keyword: keyword || undefined,
          page,
          page_size: 20,
        },
        signal,
      ),
    enabled: subTab === 'error',
  });

  const accessQuery = useQuery({
    queryKey: ['monitor-logs-access', logParams],
    queryFn: ({ signal }) => getMonitorLogs('access', logParams, signal),
    enabled: subTab === 'access',
  });

  const slowQuery = useQuery({
    queryKey: ['monitor-logs-slow', logParams],
    queryFn: ({ signal }) => getMonitorLogs('slow', logParams, signal),
    enabled: subTab === 'slow',
  });

  const clearMut = useMutation({
    mutationFn: (args: Parameters<typeof clearMonitorLogs>) =>
      clearMonitorLogs(...args),
    onSuccess: async ({ deleted }, [kind, scope]) => {
      const affected = {
        predicate: ({ queryKey }: { queryKey: readonly unknown[] }) =>
          queryKey[0] === 'monitor-logs-slow' ||
          (kind === 'access' && queryKey[0] === 'monitor-logs-access'),
      };
      await queryClient.cancelQueries(affected);
      queryClient.setQueriesData<Awaited<ReturnType<typeof getMonitorLogs>>>(
        {
          predicate: (query) => {
            if (!affected.predicate(query)) return false;
            const params = query.queryKey[1] as typeof logParams;
            return (
              params?.siteId === scope.siteId &&
              params?.ip === scope.ip &&
              params?.keyword === scope.keyword
            );
          },
        },
        (data) =>
          data?.startAt === scope.startAt && data.endAt === scope.endAt
            ? { ...data, list: [], total: 0 }
            : data,
      );
      void queryClient.invalidateQueries({ ...affected, refetchType: 'none' });
      if (kind === 'slow')
        void queryClient.invalidateQueries({
          queryKey: ['monitor-logs-access'],
          refetchType: 'none',
        });
      void message.success(translate('ui.deleted_a_matching_log', deleted));
    },
  });
  const visibleLogs = subTab === 'slow' ? slowQuery : accessQuery;

  const accessCols = [
    {
      title: translate('ui.time_2'),
      dataIndex: 'occurredAt',
      width: 165,
      render: (v: number) => dayjs.unix(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    {
      title: translate('ui.domain_name'),
      dataIndex: 'host',
      width: 150,
      ellipsis: true,
    },
    {
      title: 'IP',
      dataIndex: 'ip',
      width: 130,
      render: (v: string, row: MonitorAccessLogItem) => (
        <Tooltip
          title={
            row.peerIP && row.peerIP !== v
              ? translate('ui.forward_ip_connect_ip', row.peerIP)
              : undefined
          }
        >
          <Typography.Text
            className="site-monitor-log-address"
            style={{ fontFamily: MONO_FONT }}
          >
            {v}
          </Typography.Text>
        </Tooltip>
      ),
    },
    {
      title: translate('ui.methodology'),
      dataIndex: 'method',
      width: 72,
      render: (v: string) => <Tag>{v}</Tag>,
    },
    {
      title: 'URI',
      dataIndex: 'uri',
      width: 240,
      ellipsis: true,
      render: (uri: string, row: MonitorAccessLogItem) => (
        <Button
          type="link"
          size="small"
          style={{ padding: 0, maxWidth: '100%' }}
          onClick={() => setDetail(row)}
        >
          <Typography.Text
            ellipsis={{ tooltip: uri }}
            style={{ color: 'inherit', minWidth: 0 }}
          >
            {uri || '/'}
          </Typography.Text>
        </Button>
      ),
    },
    {
      title: translate('ui.status_3'),
      dataIndex: 'status',
      width: 72,
      render: (v: number) => (
        <Tag color={v >= 500 ? 'red' : v >= 400 ? 'orange' : 'green'}>{v}</Tag>
      ),
    },
    {
      title: translate('ui.duration'),
      dataIndex: 'reqMs',
      width: 82,
      render: (v: number) => `${v} ms`,
    },
    {
      title: translate('ui.traffic'),
      dataIndex: 'bytesOut',
      width: 90,
      render: (v: number) => formatBytes(v),
    },
    {
      title: translate('ui.client'),
      dataIndex: 'clientType',
      render: monitorLabel,
      width: 84,
    },
  ];

  const handleRefresh = () => {
    const current = subTab === 'error' ? errorQuery : visibleLogs;
    if (page > 1 && !current.data?.list.length) setPage(1);
    else void current.refetch();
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
                placeholder={translate('ui.filter_ip')}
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
              placeholder={translate('ui.keywords_uri_ua')}
              style={{ width: 200 }}
              allowClear
            />
          </Space>

          <Space>
            {subTab !== 'error' && (
              <Button
                danger
                disabled={!visibleLogs.data?.total || visibleLogs.isError}
                loading={clearMut.isPending}
                icon={<Trash2 size={14} />}
                onClick={() => {
                  const { startAt, endAt } = visibleLogs.data!;
                  modal.confirm({
                    title: translate(
                      'ui.empty_current_filter',
                      subTab === 'slow'
                        ? translate('ui.slow_log')
                        : translate('ui.website_logs'),
                    ),
                    content: translate(
                      'ui.filter_with_current_sites_ip_and_keywords_clean',
                      dayjs.unix(startAt).format('YYYY-MM-DD'),
                      dayjs.unix(endAt - 1).format('YYYY-MM-DD'),
                    ),
                    okText: translate('ui.clear_matching_logs'),
                    okButtonProps: { danger: true },
                    onOk: () =>
                      clearMut.mutateAsync([
                        subTab,
                        { ...filters, startAt, endAt },
                      ]),
                  });
                }}
              >
                {translate('ui.clear_logs')}
              </Button>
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
              label: translate('ui.error_logs'),
              children: (
                <Flex vertical gap={SPACING.md}>
                  <Card
                    size="small"
                    title={translate('ui.error_analysis_statistics')}
                  >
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
                              onClick={() => {
                                setCategory(item.key);
                                setPage(1);
                              }}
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
                    rowKey={(_, idx) => `${page}:${idx}`}
                    loading={errorQuery.isLoading}
                    dataSource={errorQuery.data?.list ?? []}
                    locale={{
                      emptyText: (
                        <Empty
                          description={translate('ui.there_is_no_error_log')}
                        />
                      ),
                    }}
                    pagination={{
                      current: page,
                      pageSize: 20,
                      total: errorQuery.data?.total ?? 0,
                      showSizeChanger: false,
                      onChange: setPage,
                    }}
                    columns={[
                      {
                        title: translate('ui.site'),
                        dataIndex: 'siteName',
                        width: 150,
                      },
                      {
                        title: translate('ui.time_2'),
                        dataIndex: 'time',
                        width: 165,
                      },
                      {
                        title: translate('ui.type'),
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
                        title: translate('ui.log_contents'),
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
              label: translate('ui.website_logs'),
              children: (
                <Table
                  size="small"
                  rowKey="id"
                  loading={accessQuery.isLoading}
                  dataSource={accessQuery.data?.list ?? []}
                  scroll={accessLogScroll}
                  locale={{
                    emptyText: (
                      <Empty description={translate('ui.no_access_log')} />
                    ),
                  }}
                  pagination={{
                    current: page,
                    pageSize: 20,
                    total: accessQuery.data?.total ?? 0,
                    showSizeChanger: false,
                    onChange: setPage,
                  }}
                  columns={accessCols}
                />
              ),
            },
            {
              key: 'slow',
              label: translate('ui.slow_log'),
              children: (
                <Table
                  size="small"
                  rowKey="id"
                  loading={slowQuery.isLoading}
                  dataSource={slowQuery.data?.list ?? []}
                  scroll={accessLogScroll}
                  locale={{
                    emptyText: (
                      <Empty
                        description={translate('ui.no_slow_request_log')}
                      />
                    ),
                  }}
                  pagination={{
                    current: page,
                    pageSize: 20,
                    total: slowQuery.data?.total ?? 0,
                    showSizeChanger: false,
                    onChange: setPage,
                  }}
                  columns={accessCols}
                />
              ),
            },
          ]}
        />
      </Card>
      <RequestLogDetail
        row={detail}
        wideOnDesktop
        onClose={() => setDetail(null)}
      />
    </Flex>
  );
}
