import { useState } from 'react';
import { requestAddress } from '../../utils/requestAddress';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useSearchParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Descriptions,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import { RefreshCw } from 'lucide-react';
import {
  clearWAFEvents,
  createWAFBan,
  deleteWAFBan,
  importWAFList,
  listWAFBans,
  listWAFEvents,
  listWAFSiteOptions,
  type WAFBan,
  type WAFEvent,
} from '../../api/waf';
import { LAYOUT, MONO_FONT } from '../../styles/tokens';
import './waf.css';

const GROUP_OPTIONS = [
  { label: '全部分组', value: '' },
  { label: '敏感路径与泄露', value: 'sensitive' },
  { label: 'SQL 注入', value: 'sqli' },
  { label: 'XSS 跨站脚本', value: 'xss' },
  { label: '命令注入与 RCE', value: 'rce' },
  { label: '目录穿越', value: 'traversal' },
  { label: '恶意扫描器', value: 'scanner' },
  { label: '高危脚本与上传', value: 'upload' },
  { label: 'CC 频率限制', value: 'cc' },
  { label: '动态封禁', value: 'ban' },
  { label: 'IP 黑名单', value: 'ip_deny' },
  { label: 'UA 黑名单', value: 'ua_deny' },
  { label: '地域访问控制', value: 'geo' },
  { label: '恶意蜘蛛拦截', value: 'spider' },
  { label: 'HTTP 请求过滤', value: 'http_filter' },
  { label: 'URL 请求类型拦截', value: 'url_type' },
  { label: '静态资源防护', value: 'static' },
  { label: '非浏览器拦截', value: 'non_browser' },
  { label: 'API 接口防护', value: 'api' },
  { label: '敏感词/关键词拦截', value: 'sensitive_word' },
  { label: '自定义规则', value: 'custom' },
];

type DetailPayload = {
  eventId?: number;
  occurredAt: number;
  clientIP: string;
  reportedIP?: string;
  unverifiedIP?: boolean;
  domain: string;
  scheme?: string;
  method: string;
  uri: string;
  userAgent: string;
  ruleGroup: string;
  ruleName: string;
  matchBytes?: number;
};

function formatDuration(sec?: number): string {
  if (!sec || sec <= 0) return '永久';
  if (sec >= 86400 && sec % 86400 === 0) return `${sec / 86400} 天`;
  if (sec >= 3600 && sec % 3600 === 0) return `${sec / 3600} 小时`;
  return `${sec} 秒`;
}

function isRootURI(uri?: string): boolean {
  const path = (uri ?? '').split('?')[0].trim();
  return path === '' || path === '/';
}

function ipToCIDR(ip: string): string {
  const clean = ip.trim();
  if (clean.includes('/')) return clean;
  const parts = clean.split('.');
  if (parts.length === 4) {
    return `${parts[0]}.${parts[1]}.${parts[2]}.0/24`;
  }
  if (clean.includes(':')) {
    const segs = clean.split(':').slice(0, 4);
    while (segs.length < 4) segs.push('0');
    return `${segs.join(':')}::/64`;
  }
  return clean;
}

function buildHTTPPreview(d: DetailPayload): string[] {
  const lines = [`${d.method || 'GET'} ${d.uri || '/'}`];
  if (d.domain) lines.push(`Host: ${d.domain}`);
  if (d.userAgent) lines.push(`User-Agent: ${d.userAgent}`);
  return lines;
}

export default function Events({
  fixedSiteId,
  manageable = true,
}: { fixedSiteId?: string; manageable?: boolean } = {}) {
  const { message, modal } = App.useApp();
  const [searchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const [subTab, setSubTab] = useState<'events' | 'bans'>('events');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [siteFilter, setSiteId] = useState(
    () => searchParams.get('siteId') ?? '',
  );
  const siteId = fixedSiteId ?? siteFilter;
  const [ruleGroup, setRuleGroup] = useState('');
  const [action, setAction] = useState('');
  const [ip, setIP] = useState('');
  const [keyword, setKeyword] = useState('');
  const [banIPSearch, setBanIPSearch] = useState('');
  const [banPage, setBanPage] = useState(1);
  const [banPageSize, setBanPageSize] = useState(20);
  const [detail, setDetail] = useState<DetailPayload | null>(null);
  const [banTarget, setBanTarget] = useState<WAFEvent | null>(null);
  const [banMinutes, setBanMinutes] = useState<number>(0);
  const [banSegment, setBanSegment] = useState(false);
  const eventFilters = {
    siteId: siteId || undefined,
    ruleGroup: ruleGroup || undefined,
    action: action || undefined,
    ip: ip.trim() || undefined,
    keyword: keyword.trim() || undefined,
  };

  const sitesQuery = useQuery({
    queryKey: ['waf-site-options'],
    queryFn: listWAFSiteOptions,
    enabled: !fixedSiteId,
  });

  const eventsQuery = useQuery({
    queryKey: ['waf-events', eventFilters, page, pageSize],
    queryFn: ({ signal }) =>
      listWAFEvents({ ...eventFilters, page, pageSize }, signal),
    enabled: subTab === 'events',
  });

  const bansQuery = useQuery({
    queryKey: ['waf-bans-history', banIPSearch, banPage, banPageSize],
    queryFn: ({ signal }) =>
      listWAFBans(
        {
          q: banIPSearch || undefined,
          includeExpired: true,
          page: banPage,
          size: banPageSize,
        },
        signal,
      ),
    enabled: !fixedSiteId && subTab === 'bans',
  });

  const allowURLMutation = useMutation({
    mutationFn: (uri: string) => importWAFList('allow_url', [uri]),
    onSuccess: () => {
      void message.success('已将该 URL 加入全局白名单');
      void queryClient.invalidateQueries({ queryKey: ['waf-list'] });
    },
  });

  const unbanMutation = useMutation({
    mutationFn: deleteWAFBan,
    onSuccess: async (_, id) => {
      const history = { queryKey: ['waf-bans-history'] };
      await queryClient.cancelQueries(history);
      queryClient.setQueriesData<Awaited<ReturnType<typeof listWAFBans>>>(
        history,
        (data) =>
          data && {
            ...data,
            list: data.list.map((row) =>
              row.id === id
                ? { ...row, status: 'unbanned', active: false }
                : row,
            ),
          },
      );
      await removeCachedRows(queryClient, ['waf-bans'], (row) => row.id === id);
      void message.success('已解封该 IP');
      void queryClient.invalidateQueries({
        queryKey: ['waf-overview'],
        refetchType: 'none',
      });
    },
  });

  const banMutation = useMutation({
    mutationFn: (payload: {
      ip: string;
      reason: string;
      durationSec: number;
    }) =>
      createWAFBan({
        ip: payload.ip,
        siteId: fixedSiteId,
        reason: payload.reason,
        duration: payload.durationSec,
      }),
    onSuccess: (_, vars) => {
      void message.success(
        vars.durationSec === 0
          ? `已将 ${vars.ip} 加入永久 IP 黑名单`
          : `已临时封禁 ${vars.ip}`,
      );
      setBanTarget(null);
      void queryClient.invalidateQueries({ queryKey: ['waf-list'] });
      void queryClient.invalidateQueries({ queryKey: ['waf-overview'] });
    },
  });

  const clearMutation = useMutation({
    mutationFn: clearWAFEvents,
    onSuccess: async ({ deleted }, filters) => {
      await queryClient.cancelQueries({ queryKey: ['waf-events'] });
      queryClient.setQueriesData<Awaited<ReturnType<typeof listWAFEvents>>>(
        { queryKey: ['waf-events', filters] },
        (data) => data && { ...data, list: [], total: 0 },
      );
      void message.success(`已删除 ${deleted} 条匹配的攻击日志`);
      void queryClient.invalidateQueries({
        queryKey: ['waf-events'],
        refetchType: 'none',
      });
      void queryClient.invalidateQueries({
        queryKey: ['waf-overview'],
        refetchType: 'none',
      });
    },
  });

  const siteOptions = [
    { label: '全部站点', value: '' },
    ...(sitesQuery.data?.list ?? []).map((s) => ({
      label: s.name,
      value: s.siteId,
    })),
  ];

  const openEventDetail = (row: WAFEvent) => {
    setDetail({
      eventId: row.id,
      occurredAt: row.occurredAt,
      clientIP: row.clientIP,
      reportedIP: row.reportedIP,
      unverifiedIP: row.unverifiedIP,
      domain: row.domain || '-',
      scheme: row.scheme,
      method: row.method || 'GET',
      uri: row.uri || '/',
      userAgent: row.userAgent || '-',
      ruleGroup: row.ruleGroup || '-',
      ruleName: row.ruleName || row.ruleId || '-',
      matchBytes: row.matchBytes,
    });
  };

  const openBanDetail = (row: WAFBan) => {
    setDetail({
      eventId: row.eventId,
      occurredAt: row.createdAt,
      clientIP: row.ip,
      domain: row.domain || '-',
      scheme: row.scheme,
      method: row.method || 'GET',
      uri: row.uri || '/',
      userAgent: row.userAgent || '-',
      ruleGroup: row.ruleGroup || 'ban',
      ruleName: row.reason || row.ruleName || '动态封禁',
      matchBytes: row.matchBytes,
    });
  };

  const eventsPanel = (
    <>
      <div className="waf-toolbar">
        {!fixedSiteId && (
          <Select
            style={{ width: LAYOUT.dashboardNetworkSelectWidth }}
            value={siteId}
            onChange={(v) => {
              setSiteId(v);
              setPage(1);
            }}
            options={siteOptions}
          />
        )}
        <Select
          style={{ width: LAYOUT.dashboardNetworkSelectWidth }}
          value={ruleGroup}
          onChange={(v) => {
            setRuleGroup(v);
            setPage(1);
          }}
          options={GROUP_OPTIONS}
        />
        <Select
          style={{ width: LAYOUT.fileToolbarPrimaryWidth }}
          value={action}
          onChange={(v) => {
            setAction(v);
            setPage(1);
          }}
          options={[
            { label: '全部动作', value: '' },
            { label: '拦截', value: 'block' },
            { label: '观察', value: 'observe' },
            { label: '质询', value: 'challenge' },
          ]}
        />
        <Input
          allowClear
          placeholder="来源或转发 IP"
          style={{ width: LAYOUT.dashboardNetworkSelectWidth }}
          value={ip}
          onChange={(e) => {
            setIP(e.target.value);
            setPage(1);
          }}
        />
        <Input
          allowClear
          placeholder="搜索 URI / 域名 / 规则"
          style={{ width: LAYOUT.dashboardProcessSearchWidth }}
          value={keyword}
          onChange={(e) => {
            setKeyword(e.target.value);
            setPage(1);
          }}
        />
        <div className="waf-toolbar-right">
          {!fixedSiteId && manageable && (
            <Tooltip
              title={
                Object.values(eventFilters).some(Boolean)
                  ? undefined
                  : '请先设置至少一项筛选条件'
              }
            >
              <Button
                danger
                loading={clearMutation.isPending}
                disabled={
                  !Object.values(eventFilters).some(Boolean) ||
                  !eventsQuery.data?.total ||
                  eventsQuery.isError
                }
                onClick={() =>
                  modal.confirm({
                    title: '清空当前筛选的攻击日志？',
                    content:
                      '按当前站点、规则组、动作、IP 和关键词清理匹配的日志，包含其他分页。',
                    okText: '清空匹配日志',
                    okButtonProps: { danger: true },
                    onOk: () => clearMutation.mutateAsync(eventFilters),
                  })
                }
              >
                清空日志
              </Button>
            </Tooltip>
          )}
          <Button
            icon={<RefreshCw size={14} />}
            aria-label="刷新防护日志"
            loading={eventsQuery.isFetching}
            onClick={() => {
              // 清空后原页可能超出范围，手动刷新时从最新一页读取。
              if (page > 1 && !eventsQuery.data?.list.length) setPage(1);
              else void eventsQuery.refetch();
            }}
          />
        </div>
      </div>

      {eventsQuery.error && (
        <Alert type="error" message={eventsQuery.error.message} />
      )}
      <Table
        rowKey="id"
        loading={eventsQuery.isLoading}
        dataSource={eventsQuery.data?.list ?? []}
        scroll={{ x: 960 }}
        pagination={{
          current: page,
          pageSize,
          total: eventsQuery.data?.total ?? 0,
          showSizeChanger: true,
          onChange: (p, ps) => {
            setPage(p);
            setPageSize(ps);
          },
        }}
        columns={[
          {
            title: '时间',
            dataIndex: 'occurredAt',
            width: 175,
            render: (ts: number) =>
              dayjs.unix(ts).format('YYYY-MM-DD HH:mm:ss'),
          },
          {
            title: '来源 IP',
            dataIndex: 'clientIP',
            width: 190,
            render: (val: string, row) => (
              <Space direction="vertical" size={0}>
                <Typography.Text style={{ fontFamily: MONO_FONT }}>
                  {val}
                </Typography.Text>
                {row.unverifiedIP && (
                  <Typography.Text type="secondary">
                    连接 IP（访客未核验）
                  </Typography.Text>
                )}
                {row.reportedIP && (
                  <Typography.Text
                    type="secondary"
                    style={{ overflowWrap: 'anywhere' }}
                  >
                    转发头 {row.reportedIP}
                  </Typography.Text>
                )}
                {row.location ? (
                  <Typography.Text type="secondary">
                    {row.location}
                  </Typography.Text>
                ) : null}
              </Space>
            ),
          },
          {
            title: '站点 / 请求',
            width: 220,
            render: (_, row) => (
              <Space direction="vertical" size={0}>
                <Typography.Text strong>{row.domain || '-'}</Typography.Text>
                <Typography.Text
                  ellipsis
                  style={{ fontFamily: MONO_FONT, maxWidth: 200 }}
                >
                  {row.method} {row.uri}
                </Typography.Text>
              </Space>
            ),
          },
          {
            title: '命中规则',
            width: 220,
            render: (_, row) => (
              <Space direction="vertical" size={0}>
                <Space size={6}>
                  <Typography.Text>
                    {row.ruleName || row.ruleId}
                  </Typography.Text>
                  {(row.hitCount ?? 1) > 1 && (
                    <Tag color="volcano" style={{ marginRight: 0 }}>
                      ×{row.hitCount}
                    </Tag>
                  )}
                </Space>
                <Typography.Text type="secondary">
                  {row.ruleGroup}
                </Typography.Text>
              </Space>
            ),
          },
          {
            title: '动作',
            dataIndex: 'action',
            width: 90,
            render: (act: string) => (
              <Tag
                color={
                  act === 'block'
                    ? 'red'
                    : act === 'challenge'
                      ? 'blue'
                      : 'orange'
                }
              >
                {act === 'block'
                  ? '拦截'
                  : act === 'challenge'
                    ? '质询'
                    : '观察'}
              </Tag>
            ),
          },
          {
            title: '操作',
            width: 215,
            fixed: 'right',
            render: (_, row) => {
              const rootUri = isRootURI(row.uri);
              return (
                <Space size={6}>
                  <Button
                    type="link"
                    size="small"
                    danger
                    style={{ padding: 0 }}
                    disabled={!manageable || row.unverifiedIP}
                    onClick={() => {
                      setBanTarget(row);
                      setBanMinutes(0);
                      setBanSegment(false);
                    }}
                  >
                    拉黑
                  </Button>
                  {rootUri ? (
                    <Tooltip title="访问网站根目录禁止加白">
                      <Button
                        type="link"
                        size="small"
                        disabled
                        style={{ padding: 0 }}
                      >
                        URL加白
                      </Button>
                    </Tooltip>
                  ) : (
                    <Popconfirm
                      title={`将 ${row.uri} 加入全局 URL 白名单？`}
                      onConfirm={() => allowURLMutation.mutate(row.uri)}
                    >
                      <Button
                        type="link"
                        size="small"
                        style={{ padding: 0 }}
                        disabled={!manageable}
                      >
                        URL加白
                      </Button>
                    </Popconfirm>
                  )}
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={() => openEventDetail(row)}
                  >
                    详情
                  </Button>
                </Space>
              );
            },
          },
        ]}
      />
    </>
  );

  const bansPanel = (
    <>
      <div className="waf-toolbar">
        <Input
          allowClear
          placeholder="搜索 IP / 域名 / URL / 原因 / 归属地"
          style={{ width: 280 }}
          value={banIPSearch}
          onChange={(e) => {
            setBanIPSearch(e.target.value);
            setBanPage(1);
          }}
        />
        <div className="waf-toolbar-right">
          <Button
            icon={<RefreshCw size={14} />}
            loading={bansQuery.isFetching}
            onClick={() => void bansQuery.refetch()}
          />
        </div>
      </div>

      <Table
        rowKey="id"
        loading={bansQuery.isLoading}
        dataSource={bansQuery.data?.list ?? []}
        pagination={{
          current: banPage,
          pageSize: banPageSize,
          total: bansQuery.data?.total ?? 0,
          showSizeChanger: true,
          onChange(next, size) {
            setBanPage(size === banPageSize ? next : 1);
            setBanPageSize(size);
          },
        }}
        columns={[
          {
            title: '时间',
            dataIndex: 'createdAt',
            width: 155,
            render: (ts: number) => (
              <span style={{ whiteSpace: 'nowrap' }}>
                {dayjs.unix(ts).format('YYYY-MM-DD HH:mm:ss')}
              </span>
            ),
          },
          {
            title: 'IP',
            dataIndex: 'ip',
            width: 125,
            render: (v: string) => (
              <Typography.Text style={{ fontFamily: MONO_FONT }}>
                {v}
              </Typography.Text>
            ),
          },
          {
            title: '域名',
            dataIndex: 'domain',
            width: 120,
            ellipsis: true,
            render: (v: string) => v || '-',
          },
          {
            title: 'URL',
            dataIndex: 'uri',
            width: 130,
            ellipsis: true,
            render: (v: string) => (
              <Typography.Text style={{ fontFamily: MONO_FONT }}>
                {v || '-'}
              </Typography.Text>
            ),
          },
          {
            title: '封锁原因',
            dataIndex: 'reason',
            ellipsis: true,
          },
          {
            title: '封锁时长',
            dataIndex: 'duration',
            width: 82,
            render: (sec: number) => formatDuration(sec),
          },
          {
            title: '状态',
            dataIndex: 'status',
            width: 76,
            render: (status: string | undefined, row) => {
              const s = status || (row.active ? 'active' : 'expired');
              if (s === 'active') return <Tag color="red">封锁中</Tag>;
              if (s === 'unbanned') return <Tag color="blue">已解封</Tag>;
              return <Tag color="default">已过期</Tag>;
            },
          },
          {
            title: 'IP归属地',
            dataIndex: 'location',
            width: 90,
            ellipsis: true,
            render: (v: string) => v || '-',
          },
          {
            title: '操作',
            width: 110,
            render: (_, row) => {
              const isActive =
                row.status === 'active' || (!row.status && row.active);
              return (
                <Space size={8}>
                  <Popconfirm
                    title={`解封 ${row.ip}？`}
                    disabled={!isActive}
                    onConfirm={() => unbanMutation.mutate(row.id)}
                  >
                    <Button
                      type="link"
                      size="small"
                      disabled={!isActive}
                      style={{ padding: 0 }}
                    >
                      解封IP
                    </Button>
                  </Popconfirm>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={() => openBanDetail(row)}
                  >
                    详情
                  </Button>
                </Space>
              );
            },
          },
        ]}
      />
    </>
  );

  const httpLines = detail ? buildHTTPPreview(detail) : [];

  return (
    <Card>
      {fixedSiteId ? (
        eventsPanel
      ) : (
        <Tabs
          activeKey={subTab}
          onChange={(k) => setSubTab(k as 'events' | 'bans')}
          items={[
            { key: 'events', label: '拦截记录', children: eventsPanel },
            { key: 'bans', label: 'IP临时拉黑记录', children: bansPanel },
          ]}
        />
      )}

      <Modal
        title="拦截详情"
        width={760}
        footer={null}
        open={detail != null}
        onCancel={() => setDetail(null)}
      >
        {detail && (
          <Space direction="vertical" size={14} style={{ width: '100%' }}>
            <Descriptions bordered size="small" column={2}>
              <Descriptions.Item label="时间">
                {dayjs.unix(detail.occurredAt).format('YYYY-MM-DD HH:mm:ss')}
              </Descriptions.Item>
              <Descriptions.Item
                label={
                  detail.unverifiedIP ? '连接 IP（访客未核验）' : '攻击 IP'
                }
              >
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    gap: 8,
                  }}
                >
                  <Typography.Text
                    strong
                    style={{ fontFamily: MONO_FONT, color: '#1677ff' }}
                  >
                    {detail.clientIP}
                  </Typography.Text>
                  <Space size={8}>
                    <Button
                      type="link"
                      size="small"
                      danger
                      style={{ padding: 0 }}
                      disabled={!manageable || detail.unverifiedIP}
                      onClick={() => {
                        setBanTarget({
                          id: detail.eventId ?? 0,
                          occurredAt: detail.occurredAt,
                          siteId: '',
                          domain: detail.domain,
                          clientIP: detail.clientIP,
                          location: '',
                          method: detail.method,
                          uri: detail.uri,
                          userAgent: detail.userAgent,
                          ruleGroup: detail.ruleGroup,
                          ruleId: detail.ruleName,
                          ruleName: detail.ruleName,
                          action: 'block',
                          matchBytes: detail.matchBytes,
                          statusCode: 403,
                        });
                        setBanMinutes(0);
                        setBanSegment(false);
                      }}
                    >
                      拉黑 IP
                    </Button>
                    {!detail.unverifiedIP &&
                      detail.clientIP.split('.').length === 4 && (
                        <Popconfirm
                          title={`封禁 /24 网段（${ipToCIDR(detail.clientIP)}）？`}
                          description="将永久加入 IP 黑名单并同步至系统防火墙"
                          disabled={!manageable}
                          onConfirm={() =>
                            banMutation.mutate({
                              ip: ipToCIDR(detail.clientIP),
                              reason: `攻击日志一键封禁 /24 网段（${detail.ruleName || detail.ruleGroup}）`,
                              durationSec: 0,
                            })
                          }
                        >
                          <Button
                            type="link"
                            size="small"
                            danger
                            style={{ padding: 0 }}
                            disabled={!manageable}
                          >
                            封禁 /24 网段
                          </Button>
                        </Popconfirm>
                      )}
                  </Space>
                </div>
              </Descriptions.Item>
              {detail.reportedIP && (
                <Descriptions.Item label="转发 IP（未核验）" span={2}>
                  {detail.reportedIP}
                </Descriptions.Item>
              )}
              <Descriptions.Item label="类型">
                {detail.method}
              </Descriptions.Item>
              <Descriptions.Item label="过滤器">
                {detail.ruleGroup}
              </Descriptions.Item>
              <Descriptions.Item label="URI地址" span={2}>
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    gap: 12,
                  }}
                >
                  <Typography.Text
                    style={{ fontFamily: MONO_FONT, wordBreak: 'break-all' }}
                  >
                    {requestAddress(detail.domain, detail.uri, detail.scheme)}
                  </Typography.Text>
                  {isRootURI(detail.uri) ? (
                    <Tooltip title="访问网站根目录禁止加白">
                      <Button
                        type="link"
                        size="small"
                        disabled
                        style={{ padding: 0, flexShrink: 0 }}
                      >
                        URL加白
                      </Button>
                    </Tooltip>
                  ) : (
                    <Popconfirm
                      title={`将 ${detail.uri} 加入 URL 白名单？`}
                      onConfirm={() => allowURLMutation.mutate(detail.uri)}
                    >
                      <Button
                        type="link"
                        size="small"
                        style={{ color: '#1677ff', padding: 0, flexShrink: 0 }}
                      >
                        URL加白
                      </Button>
                    </Popconfirm>
                  )}
                </div>
              </Descriptions.Item>
              <Descriptions.Item label="User-Agent" span={2}>
                <Typography.Text style={{ wordBreak: 'break-all' }}>
                  {detail.userAgent}
                </Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item label="过滤规则" span={2}>
                <span>{detail.ruleName}</span>
              </Descriptions.Item>
              {Boolean(detail.matchBytes) && (
                <Descriptions.Item label="命中内容长度" span={2}>
                  {detail.matchBytes} 字节
                </Descriptions.Item>
              )}
            </Descriptions>

            <div>
              <Typography.Text
                strong
                style={{ display: 'block', marginBottom: 8 }}
              >
                请求摘要
              </Typography.Text>
              <div
                style={{
                  background: '#1e1e1e',
                  color: '#d4d4d4',
                  borderRadius: 6,
                  padding: '10px 12px',
                  fontFamily: MONO_FONT,
                  fontSize: 12.5,
                  lineHeight: 1.65,
                  maxHeight: 240,
                  overflow: 'auto',
                }}
              >
                {httpLines.map((line, idx) => (
                  <div key={idx} style={{ display: 'flex', gap: 12 }}>
                    <span
                      style={{
                        color: '#6b7280',
                        userSelect: 'none',
                        minWidth: 20,
                        textAlign: 'right',
                      }}
                    >
                      {idx + 1}
                    </span>
                    <span style={{ wordBreak: 'break-all' }}>{line}</span>
                  </div>
                ))}
              </div>
            </div>
          </Space>
        )}
      </Modal>

      <Modal
        title="拉黑 IP"
        width={480}
        open={banTarget != null}
        confirmLoading={banMutation.isPending}
        onCancel={() => setBanTarget(null)}
        onOk={() => {
          if (!banTarget) return;
          const targetIP = banSegment
            ? ipToCIDR(banTarget.clientIP)
            : banTarget.clientIP;
          banMutation.mutate({
            ip: targetIP,
            reason: `攻击日志手动拉黑（${banTarget.ruleName || banTarget.ruleId}）`,
            durationSec: Math.max(0, Math.round(banMinutes * 60)),
          });
        }}
      >
        {banTarget && (
          <Space
            direction="vertical"
            size={14}
            style={{ width: '100%', paddingTop: 6 }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
              <span style={{ width: 80, flexShrink: 0, color: '#666' }}>
                目标对象
              </span>
              <Typography.Text strong style={{ fontFamily: MONO_FONT }}>
                {banSegment ? ipToCIDR(banTarget.clientIP) : banTarget.clientIP}
              </Typography.Text>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
              <span style={{ width: 80, flexShrink: 0, color: '#666' }}>
                拉黑时间
              </span>
              <Space>
                <InputNumber
                  min={0}
                  max={5256000}
                  value={banMinutes}
                  onChange={(v) => setBanMinutes(v ?? 0)}
                  style={{ width: 130 }}
                  addonAfter="分钟"
                />
                <Typography.Text type="secondary">0 为永久拉黑</Typography.Text>
              </Space>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
              <span style={{ width: 80, flexShrink: 0, color: '#666' }}>
                拉黑范围
              </span>
              <Checkbox
                checked={banSegment}
                onChange={(e) => setBanSegment(e.target.checked)}
              >
                拉黑整个 IP 段（{ipToCIDR(banTarget.clientIP)}）
              </Checkbox>
            </div>
          </Space>
        )}
      </Modal>
    </Card>
  );
}
