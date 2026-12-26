import { language, t as translate } from '../../i18n';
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
  Grid,
  Input,
  InputNumber,
  List,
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
import { LAYOUT, MONO_FONT, SPACING } from '../../styles/tokens';
import ContentSizedTable from '../../components/ContentSizedTable';
import './waf.css';

const GROUP_OPTIONS = [
  { label: translate('ui.group_all'), value: '' },
  {
    label: translate('ui.sensitive_paths_and_disclosures'),
    value: 'sensitive',
  },
  { label: translate('ui.sql_injection'), value: 'sqli' },
  { label: translate('ui.xss_cross_script'), value: 'xss' },
  { label: translate('ui.command_injection_with_rce'), value: 'rce' },
  { label: translate('ui.directory_through'), value: 'traversal' },
  { label: translate('ui.malicious_scanner'), value: 'scanner' },
  { label: translate('ui.high_risk_script_and_upload'), value: 'upload' },
  { label: translate('ui.cc_frequency_limit'), value: 'cc' },
  { label: translate('ui.dynamic_ban'), value: 'ban' },
  { label: translate('ui.ip_blacklist'), value: 'ip_deny' },
  { label: translate('ui.ua_blacklist'), value: 'ua_deny' },
  { label: translate('ui.geographical_access_control'), value: 'geo' },
  { label: translate('ui.malignant_spider_interception'), value: 'spider' },
  { label: translate('ui.http_request_filter'), value: 'http_filter' },
  { label: translate('ui.url_request_type_interception'), value: 'url_type' },
  { label: translate('ui.static_resource_protection'), value: 'static' },
  { label: translate('ui.non_browser_intercept'), value: 'non_browser' },
  { label: translate('ui.api_interface_protection'), value: 'api' },
  {
    label: translate('ui.sensitive_keyword_interception'),
    value: 'sensitive_word',
  },
  { label: translate('ui.custom_rules'), value: 'custom' },
];

type DetailPayload = {
  eventId?: number;
  occurredAt: number;
  clientIP: string;
  location?: string;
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

function formatSiteDomain(domain?: string): string {
  const value = (domain ?? '').trim();
  if (!value) return '-';
  return value.replace(/:(80|443)$/, '');
}

function formatBanReason(reason?: string): string {
  const value = (reason ?? '').trim();
  if (!value) return '-';
  if (language !== 'en') return value;
  const exact: Record<string, string> = {
    'CC 频率限制触发封锁': 'Blocked by CC rate limit',
    目录扫描行为触发封锁: 'Blocked by directory scan defense',
    '高频触发 WAF 防护规则自动封禁':
      'Auto-banned by high-frequency WAF rule triggers',
    'CC 频率限制': 'CC rate limit',
    目录扫描行为检测: 'Directory scan detection',
    目录扫描行为封禁: 'Directory scan block',
    动态封禁: 'Dynamic ban',
  };
  if (exact[value]) return exact[value];
  const manual = /^攻击日志手动拉黑（(.+)）$/.exec(value);
  if (manual) return `Manual block from attack log (${manual[1]})`;
  const subnet = /^攻击日志一键封禁 \/24 网段（(.+)）$/.exec(value);
  if (subnet) return `One-click /24 subnet ban from attack log (${subnet[1]})`;
  return value;
}

function formatDuration(sec?: number): string {
  if (!sec || sec <= 0) return translate('ui.permanent');
  if (sec >= 86400 && sec % 86400 === 0)
    return translate('ui.days_2', sec / 86400);
  if (sec >= 3600 && sec % 3600 === 0) return translate('ui.hours', sec / 3600);
  return translate('ui.sec_2', sec);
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

function renderEventAction(act: WAFEvent['action']) {
  return (
    <Tag
      color={act === 'block' ? 'red' : act === 'challenge' ? 'blue' : 'orange'}
    >
      {act === 'block'
        ? translate('ui.blocked_2')
        : act === 'challenge'
          ? translate('ui.question')
          : translate('ui.monitor')}
    </Tag>
  );
}

function renderBanStatus(row: WAFBan) {
  const s = row.status || (row.active ? 'active' : 'expired');
  if (s === 'active') return <Tag color="red">{translate('ui.blocked')}</Tag>;
  if (s === 'unbanned')
    return <Tag color="blue">{translate('ui.unblocked')}</Tag>;
  return <Tag color="default">{translate('ui.expired_2')}</Tag>;
}

export default function Events({
  fixedSiteId,
  manageable = true,
}: { fixedSiteId?: string; manageable?: boolean } = {}) {
  const { message, modal } = App.useApp();
  const compact = !Grid.useBreakpoint().md;
  const detailColumns = compact ? 1 : 2;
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
  const [ip, setIP] = useState(() => searchParams.get('ip') ?? '');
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
      void message.success(
        translate('ui.add_the_url_to_the_global_white_list'),
      );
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
      void message.success(translate('ui.unsealed_the_ip'));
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
          ? translate('ui.already_add_permanent_ip_blacklist', vars.ip)
          : translate('ui.band_temporarily', vars.ip),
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
      void message.success(
        translate('ui.deleted_a_matching_attack_log', deleted),
      );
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
    { label: translate('ui.all_sites'), value: '' },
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
      location: row.location,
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
      location: row.location,
      domain: row.domain || '-',
      scheme: row.scheme,
      method: row.method || 'GET',
      uri: row.uri || '/',
      userAgent: row.userAgent || '-',
      ruleGroup: row.ruleGroup || 'ban',
      ruleName:
        formatBanReason(row.reason) !== '-'
          ? formatBanReason(row.reason)
          : row.ruleName || translate('ui.dynamic_ban'),
      matchBytes: row.matchBytes,
    });
  };

  const renderEventActions = (row: WAFEvent) => {
    const rootUri = isRootURI(row.uri);
    return (
      <Space size={6} wrap={compact}>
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
          {translate('ui.block_ip')}
        </Button>
        {rootUri ? (
          <Tooltip
            title={translate(
              'ui.access_to_website_root_directory_is_forbidden_to',
            )}
          >
            <Button type="link" size="small" disabled style={{ padding: 0 }}>
              {translate('ui.url_white')}
            </Button>
          </Tooltip>
        ) : (
          <Popconfirm
            title={translate('ui.will_add_global_url_white_list', row.uri)}
            onConfirm={() => allowURLMutation.mutate(row.uri)}
          >
            <Button
              type="link"
              size="small"
              style={{ padding: 0 }}
              disabled={!manageable}
            >
              {translate('ui.url_white')}
            </Button>
          </Popconfirm>
        )}
        <Button
          type="link"
          size="small"
          style={{ padding: 0 }}
          onClick={() => openEventDetail(row)}
        >
          {translate('ui.details_2')}
        </Button>
      </Space>
    );
  };

  const renderBanActions = (row: WAFBan) => {
    const isActive = row.status === 'active' || (!row.status && row.active);
    return (
      <Space size={8} wrap={compact}>
        <Popconfirm
          title={translate('ui.unlock', row.ip)}
          disabled={!isActive}
          onConfirm={() => unbanMutation.mutate(row.id)}
        >
          <Button
            type="link"
            size="small"
            disabled={!isActive}
            style={{ padding: 0 }}
          >
            {translate('ui.unblock_ip')}
          </Button>
        </Popconfirm>
        <Button
          type="link"
          size="small"
          style={{ padding: 0 }}
          onClick={() => openBanDetail(row)}
        >
          {translate('ui.details_2')}
        </Button>
      </Space>
    );
  };

  const eventPagination = {
    current: page,
    pageSize,
    total: eventsQuery.data?.total ?? 0,
    showSizeChanger: true,
    onChange(p: number, ps: number) {
      setPage(p);
      setPageSize(ps);
    },
  };

  const banPagination = {
    current: banPage,
    pageSize: banPageSize,
    total: bansQuery.data?.total ?? 0,
    showSizeChanger: true,
    onChange(next: number, size: number) {
      setBanPage(size === banPageSize ? next : 1);
      setBanPageSize(size);
    },
  };

  const eventsPanel = (
    <>
      <div className="waf-toolbar waf-event-filters">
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
            { label: translate('ui.all_actions'), value: '' },
            { label: translate('ui.blocked_2'), value: 'block' },
            { label: translate('ui.monitor'), value: 'observe' },
            { label: translate('ui.question'), value: 'challenge' },
          ]}
        />
        <Input
          allowClear
          placeholder={translate('ui.source_or_forward_ip')}
          style={{ width: LAYOUT.dashboardNetworkSelectWidth }}
          value={ip}
          onChange={(e) => {
            setIP(e.target.value);
            setPage(1);
          }}
        />
        <Input
          allowClear
          className="waf-event-keyword"
          placeholder={translate('ui.search_uri_domain_name_rule')}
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
                  : translate(
                      'ui.please_set_at_least_one_filter_condition_first',
                    )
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
                    title: translate(
                      'ui.empty_the_currently_screened_attack_log',
                    ),
                    content: translate(
                      'ui.clears_logs_matching_current_sites_rule_groups_actions',
                    ),
                    okText: translate('ui.clear_matching_logs'),
                    okButtonProps: { danger: true },
                    onOk: () => clearMutation.mutateAsync(eventFilters),
                  })
                }
              >
                {translate('ui.clear_logs')}
              </Button>
            </Tooltip>
          )}
          <Button
            icon={<RefreshCw size={14} />}
            aria-label={translate('ui.refresh_protection_log')}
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
      {compact ? (
        <List
          className="waf-log-list"
          rowKey="id"
          loading={eventsQuery.isLoading}
          dataSource={eventsQuery.data?.list ?? []}
          pagination={{
            ...eventPagination,
            align: 'center',
            showLessItems: true,
          }}
          renderItem={(row) => (
            <List.Item>
              <div className="waf-log-heading">
                <Typography.Text strong style={{ fontFamily: MONO_FONT }}>
                  {row.clientIP}
                </Typography.Text>
                {renderEventAction(row.action)}
              </div>
              <Typography.Text type="secondary" className="waf-log-meta">
                {dayjs.unix(row.occurredAt).format('YYYY-MM-DD HH:mm:ss')}
                {row.location && <> · {row.location}</>}
              </Typography.Text>
              {row.unverifiedIP && (
                <Typography.Text type="secondary" className="waf-log-meta">
                  {translate('ui.connect_ip_visitors_not_verified')}
                </Typography.Text>
              )}
              {row.reportedIP && (
                <Typography.Text type="secondary" className="waf-log-meta">
                  {translate('ui.forward_header')}
                  {row.reportedIP}
                </Typography.Text>
              )}
              <div className="waf-log-request">
                <Typography.Text strong>
                  {formatSiteDomain(row.domain)}
                </Typography.Text>
                <Typography.Text ellipsis style={{ fontFamily: MONO_FONT }}>
                  {row.method} {row.uri}
                </Typography.Text>
              </div>
              <div className="waf-log-rule">
                <Typography.Text>
                  {row.ruleName || row.ruleId || row.ruleGroup}
                </Typography.Text>
                {(row.hitCount ?? 1) > 1 && (
                  <Tag color="volcano">×{row.hitCount}</Tag>
                )}
              </div>
              {renderEventActions(row)}
            </List.Item>
          )}
        />
      ) : (
        <Table
          rowKey="id"
          loading={eventsQuery.isLoading}
          dataSource={eventsQuery.data?.list ?? []}
          scroll={{ x: 960 }}
          pagination={eventPagination}
          columns={[
            {
              title: translate('ui.time_2'),
              dataIndex: 'occurredAt',
              width: 175,
              render: (ts: number) =>
                dayjs.unix(ts).format('YYYY-MM-DD HH:mm:ss'),
            },
            {
              title: translate('ui.source_ip'),
              dataIndex: 'clientIP',
              width: 240,
              render: (val: string, row) => (
                <Space direction="vertical" size={0}>
                  <Typography.Text style={{ fontFamily: MONO_FONT }}>
                    {val}
                  </Typography.Text>
                  {row.unverifiedIP && (
                    <Typography.Text type="secondary">
                      {translate('ui.connect_ip_visitors_not_verified')}
                    </Typography.Text>
                  )}
                  {row.reportedIP && (
                    <Typography.Text
                      type="secondary"
                      style={{ overflowWrap: 'anywhere' }}
                    >
                      {translate('ui.forward_header')}
                      {row.reportedIP}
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
              title: translate('ui.site_request'),
              width: 220,
              render: (_, row) => (
                <Space direction="vertical" size={0}>
                  <Typography.Text strong>
                    {formatSiteDomain(row.domain)}
                  </Typography.Text>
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
              title: translate('ui.the_hit_rule'),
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
              title: translate('ui.actions'),
              dataIndex: 'action',
              width: 90,
              render: renderEventAction,
            },
            {
              title: translate('ui.actions_2'),
              width: 215,
              fixed: 'right',
              render: (_, row) => renderEventActions(row),
            },
          ]}
        />
      )}
    </>
  );

  const bansPanel = (
    <>
      <div className="waf-toolbar waf-ban-filters">
        <Input
          allowClear
          placeholder={translate(
            'ui.search_ip_domain_name_url_reason_place_of',
          )}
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

      {compact ? (
        <>
          {bansQuery.error && (
            <Alert type="error" message={bansQuery.error.message} />
          )}
          <List
            className="waf-log-list"
            rowKey="id"
            loading={bansQuery.isLoading}
            dataSource={bansQuery.data?.list ?? []}
            pagination={{
              ...banPagination,
              align: 'center',
              showLessItems: true,
            }}
            renderItem={(row) => (
              <List.Item>
                <div className="waf-log-heading">
                  <Typography.Text strong style={{ fontFamily: MONO_FONT }}>
                    {row.ip}
                  </Typography.Text>
                  {renderBanStatus(row)}
                </div>
                <Typography.Text type="secondary" className="waf-log-meta">
                  {dayjs.unix(row.createdAt).format('YYYY-MM-DD HH:mm:ss')}
                  {row.location && <> · {row.location}</>}
                </Typography.Text>
                {(row.domain || row.uri) && (
                  <div className="waf-log-request">
                    {row.domain && (
                      <Typography.Text strong>
                        {formatSiteDomain(row.domain)}
                      </Typography.Text>
                    )}
                    {row.uri && (
                      <Typography.Text
                        ellipsis
                        style={{ fontFamily: MONO_FONT }}
                      >
                        {row.method} {row.uri}
                      </Typography.Text>
                    )}
                  </div>
                )}
                <Typography.Text className="waf-log-meta">
                  {formatBanReason(row.reason)}
                </Typography.Text>
                <Typography.Text type="secondary" className="waf-log-meta">
                  {translate('ui.the_time_of_the_blockade')} ·{' '}
                  {formatDuration(row.duration)}
                </Typography.Text>
                {renderBanActions(row)}
              </List.Item>
            )}
          />
        </>
      ) : (
        <ContentSizedTable
          rowKey="id"
          fillColumn="domain"
          growColumns={['ip', 'uri', 'reason']}
          loading={bansQuery.isLoading}
          dataSource={bansQuery.data?.list ?? []}
          pagination={banPagination}
          columns={[
            {
              title: translate('ui.time_2'),
              dataIndex: 'createdAt',
              render: (ts: number) => (
                <span style={{ whiteSpace: 'nowrap' }}>
                  {dayjs.unix(ts).format('YYYY-MM-DD HH:mm:ss')}
                </span>
              ),
            },
            {
              title: 'IP',
              dataIndex: 'ip',
              width: 260,
              render: (v: string, row) => (
                <Space direction="vertical" size={0}>
                  <Typography.Text
                    style={{ fontFamily: MONO_FONT, whiteSpace: 'nowrap' }}
                  >
                    {v}
                  </Typography.Text>
                  {row.location ? (
                    <Typography.Text type="secondary">
                      {row.location}
                    </Typography.Text>
                  ) : null}
                </Space>
              ),
            },
            {
              title: translate('ui.domain_name'),
              dataIndex: 'domain',
              width: 260,
              ellipsis: true,
              render: (v: string) => formatSiteDomain(v),
            },
            {
              title: 'URL',
              dataIndex: 'uri',
              width: 240,
              ellipsis: true,
              render: (v: string) => (
                <Typography.Text style={{ fontFamily: MONO_FONT }}>
                  {v || '-'}
                </Typography.Text>
              ),
            },
            {
              title: translate('ui.reasons_for_the_blockade'),
              dataIndex: 'reason',
              width: 240,
              ellipsis: true,
              render: (v: string) => formatBanReason(v),
            },
            {
              title: translate('ui.the_time_of_the_blockade'),
              dataIndex: 'duration',
              render: (sec: number) => (
                <span style={{ whiteSpace: 'nowrap' }}>
                  {formatDuration(sec)}
                </span>
              ),
            },
            {
              title: translate('ui.status_3'),
              dataIndex: 'status',
              render: (_, row) => renderBanStatus(row),
            },
            {
              key: 'actions',
              title: translate('ui.actions_2'),
              fixed: 'right',
              render: (_, row) => renderBanActions(row),
            },
          ]}
        />
      )}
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
            {
              key: 'events',
              label: translate('ui.blocked_requests'),
              children: eventsPanel,
            },
            {
              key: 'bans',
              label: translate('ui.ip_temporary_black_record'),
              children: bansPanel,
            },
          ]}
        />
      )}

      <Modal
        className="waf-event-detail"
        title={translate('ui.block_details')}
        width={760}
        footer={null}
        open={detail != null}
        onCancel={() => setDetail(null)}
      >
        {detail && (
          <Space direction="vertical" size={14} style={{ width: '100%' }}>
            <Descriptions bordered size="small" column={detailColumns}>
              <Descriptions.Item label={translate('ui.time_2')}>
                {dayjs.unix(detail.occurredAt).format('YYYY-MM-DD HH:mm:ss')}
              </Descriptions.Item>
              <Descriptions.Item
                label={
                  detail.unverifiedIP
                    ? translate('ui.connect_ip_visitors_not_verified')
                    : translate('ui.attack_ip')
                }
              >
                <div
                  className="waf-event-detail-value"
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
                  <Space size={SPACING.sm} wrap={compact}>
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
                          location: detail.location || '',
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
                      {translate('ui.lakker_ip')}
                    </Button>
                    {!detail.unverifiedIP &&
                      detail.clientIP.split('.').length === 4 && (
                        <Popconfirm
                          title={translate(
                            'ui.ban_24',
                            ipToCIDR(detail.clientIP),
                          )}
                          description={translate(
                            'ui.add_ip_blacklist_permanently_and_sync_to_system',
                          )}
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
                            {translate('ui.ban_24_net')}
                          </Button>
                        </Popconfirm>
                      )}
                  </Space>
                </div>
              </Descriptions.Item>
              {detail.reportedIP && (
                <Descriptions.Item
                  label={translate('ui.forward_ip_uncertified')}
                  span={detailColumns}
                >
                  {detail.reportedIP}
                </Descriptions.Item>
              )}
              <Descriptions.Item
                label={translate('ui.ip_location_2')}
                span={detailColumns}
              >
                {detail.location || '-'}
              </Descriptions.Item>
              <Descriptions.Item label={translate('ui.type')}>
                {detail.method}
              </Descriptions.Item>
              <Descriptions.Item label={translate('ui.filter_2')}>
                {detail.ruleGroup}
              </Descriptions.Item>
              <Descriptions.Item
                label={translate('ui.uri_address_2')}
                span={detailColumns}
              >
                <div
                  className="waf-event-detail-value"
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
                    <Tooltip
                      title={translate(
                        'ui.access_to_website_root_directory_is_forbidden_to',
                      )}
                    >
                      <Button
                        type="link"
                        size="small"
                        disabled
                        style={{ padding: 0, flexShrink: 0 }}
                      >
                        {translate('ui.url_white')}
                      </Button>
                    </Tooltip>
                  ) : (
                    <Popconfirm
                      title={translate(
                        'ui.will_add_url_white_list',
                        detail.uri,
                      )}
                      onConfirm={() => allowURLMutation.mutate(detail.uri)}
                    >
                      <Button
                        type="link"
                        size="small"
                        style={{ color: '#1677ff', padding: 0, flexShrink: 0 }}
                      >
                        {translate('ui.url_white')}
                      </Button>
                    </Popconfirm>
                  )}
                </div>
              </Descriptions.Item>
              <Descriptions.Item label="User-Agent" span={detailColumns}>
                <Typography.Text style={{ wordBreak: 'break-all' }}>
                  {detail.userAgent}
                </Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item
                label={translate('ui.filter_rules')}
                span={detailColumns}
              >
                <span>{detail.ruleName}</span>
              </Descriptions.Item>
              {Boolean(detail.matchBytes) && (
                <Descriptions.Item
                  label={translate('ui.length_of_hit_content')}
                  span={detailColumns}
                >
                  {detail.matchBytes}
                  {translate('ui.bytes')}
                </Descriptions.Item>
              )}
            </Descriptions>

            <div>
              <Typography.Text
                strong
                style={{ display: 'block', marginBottom: 8 }}
              >
                {translate('ui.summary_of_request')}
              </Typography.Text>
              <div
                className="waf-event-request-preview"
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
        title={translate('ui.lakker_ip')}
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
                {translate('ui.target_object')}
              </span>
              <Typography.Text strong style={{ fontFamily: MONO_FONT }}>
                {banSegment ? ipToCIDR(banTarget.clientIP) : banTarget.clientIP}
              </Typography.Text>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
              <span style={{ width: 80, flexShrink: 0, color: '#666' }}>
                {translate('ui.zipper_time')}
              </span>
              <Space>
                <InputNumber
                  min={0}
                  max={5256000}
                  value={banMinutes}
                  onChange={(v) => setBanMinutes(v ?? 0)}
                  style={{ width: 130 }}
                  addonAfter={translate('ui.min_4')}
                />
                <Typography.Text type="secondary">
                  {translate('ui.0_for_permanent_blackening')}
                </Typography.Text>
              </Space>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
              <span style={{ width: 80, flexShrink: 0, color: '#666' }}>
                {translate('ui.lager_range')}
              </span>
              <Checkbox
                checked={banSegment}
                onChange={(e) => setBanSegment(e.target.checked)}
              >
                {translate('ui.blacken_the_entire_ip_segment_in_2')}
                {ipToCIDR(banTarget.clientIP)}）
              </Checkbox>
            </div>
          </Space>
        )}
      </Modal>
    </Card>
  );
}
