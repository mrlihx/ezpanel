import { bi, t as translate } from '../../i18n';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Form,
  Input,
  Select,
  Skeleton,
  Space,
  Spin,
  Table,
  Tabs,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  openrestyLoad,
  openrestyPerformance,
  saveOpenrestyPerformance,
  type OpenRestyPerformanceValues,
} from '../../api/nginx';
import {
  saveWebsiteDefaultPage,
  saveWebsiteDefaultSite,
  saveWebsiteTLSProtocols,
  websiteAdvanced,
  type DefaultPageKind,
} from '../../api/website';
import { SPACING } from '../../styles/tokens';
import { formatSize } from '../../utils/format';

const CodeEditor = lazy(() => import('../../components/CodeEditor'));

const pageTabItems: { key: DefaultPageKind; label: string; desc: string }[] = [
  {
    key: 'index',
    label: translate('ui.new_web_default_page'),
    desc: translate(
      'ui.the_default_template_that_automatically_contains_the_root',
    ),
  },
  {
    key: '404',
    label: translate('ui.404_error_page'),
    desc: translate('ui.the_default_error_page_displayed_on_the_access'),
  },
  {
    key: 'not_found',
    label: translate('ui.website_does_not_exist'),
    desc: translate('ui.when_no_default_site_is_set_access_to'),
  },
  {
    key: 'stopped',
    label: translate('ui.website_disable_page'),
    desc: translate('ui.the_alert_page_http_503_displayed_on_accessing'),
  },
  {
    key: 'maintenance',
    label: bi('网站维护页', 'Maintenance Page'),
    desc: bi(
      '站点开启维护模式且未单独自定义维护页时，访客看到的默认提示页面（HTTP 503）',
      'Default HTTP 503 page shown to visitors when a site enables maintenance mode without custom HTML',
    ),
  },
];

const tlsOptions = [
  { label: 'TLSv1', value: 'TLSv1' },
  { label: 'TLSv1.1', value: 'TLSv1.1' },
  { label: translate('ui.tlsv1_2_recommended'), value: 'TLSv1.2' },
  { label: translate('ui.tlsv1_3_recommended'), value: 'TLSv1.3' },
];

export function OpenRestyDefaultPagesPanel() {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const [pageKind, setPageKind] = useState<DefaultPageKind>('index');
  const [pageDrafts, setPageDrafts] = useState<
    Partial<Record<DefaultPageKind, string>>
  >({});
  const [saving, setSaving] = useState(false);

  const advanced = useQuery({
    queryKey: ['website-advanced'],
    queryFn: websiteAdvanced,
  });

  const currentPageContent =
    pageDrafts[pageKind] ?? advanced.data?.pages[pageKind] ?? '';
  const currentPageMeta =
    pageTabItems.find((item) => item.key === pageKind) ?? pageTabItems[0];

  async function handleSavePage(reset = false) {
    setSaving(true);
    try {
      const res = await saveWebsiteDefaultPage(
        pageKind,
        reset ? '' : currentPageContent,
        reset,
      );
      setPageDrafts((prev) => ({ ...prev, [pageKind]: res.content }));
      await client.invalidateQueries({ queryKey: ['website-advanced'] });
      void message.success(
        reset
          ? translate('ui.default_page_template_restored')
          : translate('ui.default_page_saved'),
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      <Tabs
        type="card"
        size="small"
        activeKey={pageKind}
        onChange={(key) => setPageKind(key as DefaultPageKind)}
        items={pageTabItems.map((item) => ({
          key: item.key,
          label: item.label,
        }))}
        style={{ marginBottom: 0 }}
      />
      <Typography.Text type="secondary" style={{ fontSize: 12 }}>
        {currentPageMeta.desc}
      </Typography.Text>
      <div style={{ height: 'max(320px, calc(72dvh - 245px))' }}>
        {advanced.isPending ? (
          <Spin />
        ) : (
          <Suspense fallback={<Spin />}>
            <CodeEditor
              path={`default-page-${pageKind}.html`}
              value={currentPageContent}
              onChange={(value) =>
                setPageDrafts((prev) => ({
                  ...prev,
                  [pageKind]: value,
                }))
              }
            />
          </Suspense>
        )}
      </div>
      <Space>
        <Button
          type="primary"
          loading={saving}
          onClick={() => void handleSavePage(false).catch(() => undefined)}
        >
          {translate('ui.save_2')}
        </Button>
        <Button
          disabled={saving}
          onClick={() =>
            modal.confirm({
              title: translate(
                'ui.restore_as_default_template_for_the_system',
                currentPageMeta.label,
              ),
              onOk: () => handleSavePage(true),
            })
          }
        >
          {translate('ui.restore_default')}
        </Button>
      </Space>
    </Space>
  );
}

export function OpenRestyDefaultSitePanel() {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [defaultSite, setDefaultSite] = useState<string>();
  const [saving, setSaving] = useState(false);

  const advanced = useQuery({
    queryKey: ['website-advanced'],
    queryFn: websiteAdvanced,
  });

  const defaultSiteValue = defaultSite ?? advanced.data?.defaultSiteId ?? '';

  async function handleSaveDefaultSite() {
    setSaving(true);
    try {
      await saveWebsiteDefaultSite(defaultSiteValue);
      await client.invalidateQueries({ queryKey: ['website-advanced'] });
      void message.success(
        defaultSiteValue
          ? translate('ui.default_site_set_and_reload_openretty')
          : translate(
              'ui.default_site_cancelled_unbound_domain_access_443_will',
            ),
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      <Alert
        type="info"
        showIcon
        message={translate('ui.all_unbound_domain_names_and_server_ips_will')}
        description={translate('ui.when_the_default_site_is_not_set_the')}
      />
      <Space align="center" wrap>
        <Typography.Text>{translate('ui.default_site_2')}</Typography.Text>
        <Select
          style={{ width: 320, maxWidth: '100%' }}
          loading={advanced.isPending}
          value={defaultSiteValue}
          onChange={setDefaultSite}
          options={[
            {
              value: '',
              label: translate('ui.no_default_site_set_recommended_detachment'),
            },
            ...(advanced.data?.sites ?? []).map((site) => ({
              value: site.id,
              disabled: !site.enabled,
              label: `${site.name}${!site.enabled ? translate('ui.disable_4') : site.sslEnabled ? translate('ui.including_ssl') : ''}`,
            })),
          ]}
        />
      </Space>
      <Button
        type="primary"
        loading={saving}
        onClick={() => void handleSaveDefaultSite().catch(() => undefined)}
      >
        {translate('ui.save_2')}
      </Button>
    </Space>
  );
}

export function OpenRestyTLSPanel() {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [tls, setTls] = useState<string[]>();
  const [saving, setSaving] = useState(false);

  const advanced = useQuery({
    queryKey: ['website-advanced'],
    queryFn: websiteAdvanced,
  });

  const tlsValue = tls ?? advanced.data?.tlsProtocols ?? ['TLSv1.2', 'TLSv1.3'];
  const hasWeakTLS = tlsValue.includes('TLSv1') || tlsValue.includes('TLSv1.1');

  async function handleSaveTLS() {
    if (tlsValue.length === 0) {
      void message.warning(
        translate('ui.please_select_at_least_one_tls_protocol_version'),
      );
      return;
    }
    setSaving(true);
    try {
      await saveWebsiteTLSProtocols(tlsValue);
      await client.invalidateQueries({ queryKey: ['website-advanced'] });
      void message.success(
        translate('ui.global_tls_protocol_saved_and_reloaded_all_ssl'),
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      <Typography.Text type="secondary">
        {translate('ui.global_controls_all_available_tls_versions_of_the')}
      </Typography.Text>
      <Checkbox.Group
        options={tlsOptions}
        value={tlsValue}
        onChange={(values) => setTls(values as string[])}
      />
      {hasWeakTLS && (
        <Alert
          type="warning"
          showIcon
          message={translate('ui.tlsv1_and_tlsv1_1_have_been_abandoned_by')}
        />
      )}
      <Button
        type="primary"
        loading={saving}
        disabled={tlsValue.length === 0}
        onClick={() => void handleSaveTLS().catch(() => undefined)}
      >
        {translate('ui.save_2')}
      </Button>
    </Space>
  );
}

function formatUptime(seconds: number | null | undefined): string {
  if (seconds == null || seconds < 0) return '—';
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const secs = Math.floor(seconds % 60);
  const parts: string[] = [];
  if (days > 0) parts.push(bi(`${days} 天`, `${days}d`));
  if (hours > 0 || days > 0) parts.push(bi(`${hours} 小时`, `${hours}h`));
  if (minutes > 0 || hours > 0 || days > 0)
    parts.push(bi(`${minutes} 分`, `${minutes}m`));
  parts.push(bi(`${secs} 秒`, `${secs}s`));
  return parts.join(' ');
}

export function OpenRestyLoadPanel({ active }: { active: boolean }) {
  const load = useQuery({
    queryKey: ['openresty-load'],
    queryFn: openrestyLoad,
    enabled: active,
    refetchInterval: active ? 5000 : false,
  });

  const data = load.data;
  const rows = [
    {
      key: 'uptime',
      label: bi('运行时长 (Uptime)', 'Uptime'),
      value: data?.running ? formatUptime(data.uptimeSeconds) : '—',
    },
    {
      key: 'qps',
      label: bi('每秒请求数 (QPS)', 'Requests / sec (QPS)'),
      value: data?.qps != null ? `${data.qps} req/s` : '—',
    },
    {
      key: 'active',
      label: bi('活动连接 (Active connections)', 'Active Connections'),
      value: data?.activeConnections ?? '—',
    },
    {
      key: 'accepts',
      label: bi('总连接次数 (accepts)', 'Total Accepts'),
      value: data?.accepts ?? '—',
    },
    {
      key: 'handled',
      label: bi('总握手次数 (handled)', 'Total Handled'),
      value: data?.handled ?? '—',
    },
    {
      key: 'requests',
      label: bi('总请求数 (requests)', 'Total Requests'),
      value: data?.requests ?? '—',
    },
    {
      key: 'reading',
      label: bi('请求数 (Reading)', 'Reading'),
      value: data?.reading ?? '—',
    },
    {
      key: 'writing',
      label: bi('响应数 (Writing)', 'Writing'),
      value: data?.writing ?? '—',
    },
    {
      key: 'waiting',
      label: bi('驻留进程 (Waiting)', 'Waiting'),
      value: data?.waiting ?? '—',
    },
    {
      key: 'workers',
      label: bi('工作进程 (Worker)', 'Worker Processes'),
      value: data ? data.workers : '—',
    },
    {
      key: 'cpu',
      label: bi('OpenResty 占用 CPU (Workercpu)', 'OpenResty CPU Usage'),
      value: data ? `${data.workerCpuPercent}%` : '—',
    },
    {
      key: 'mem',
      label: bi('OpenResty 占用内存 (Workermem)', 'OpenResty Memory Usage'),
      value: data ? formatSize(data.workerMemoryBytes) : '—',
    },
  ];

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      {load.error && (
        <Alert
          type="error"
          showIcon
          message={load.error.message}
          action={
            <Button size="small" onClick={() => void load.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      {data && !data.running && (
        <Alert
          type="warning"
          showIcon
          message={bi(
            'OpenResty 当前未运行，启动服务后可查看实时负载状态。',
            'OpenResty is not running. Start the service to view live load metrics.',
          )}
        />
      )}
      {load.isPending ? (
        <Skeleton active />
      ) : (
        <Table
          size="small"
          bordered
          pagination={false}
          rowKey="key"
          dataSource={rows}
          columns={[
            {
              title: bi('字段', 'Metric'),
              dataIndex: 'label',
              width: '55%',
            },
            {
              title: bi('当前值', 'Value'),
              dataIndex: 'value',
            },
          ]}
        />
      )}
      <Typography.Text type="secondary" style={{ fontSize: 12 }}>
        {bi('每 5 秒自动刷新一次。', 'Auto-refreshes every 5 seconds.')}
      </Typography.Text>
    </Space>
  );
}

type PerfFieldDef = {
  name: keyof OpenRestyPerformanceValues;
  hint: string;
  stripUnit?: RegExp;
  isSelect?: boolean;
};

const openrestyPerfFields: PerfFieldDef[] = [
  {
    name: 'worker_processes',
    hint: bi(
      '处理进程，auto 表示自动，数字表示进程数',
      'Worker processes ("auto" or a positive integer)',
    ),
  },
  {
    name: 'worker_rlimit_nofile',
    hint: bi(
      '单进程最大打开文件数（建议 65535，配合高并发连接）',
      'Max open files per worker (recommended: 65535)',
    ),
  },
  {
    name: 'worker_connections',
    hint: bi(
      '最大并发连接数（推荐 51200）',
      'Max concurrent connections per worker (recommended: 51200)',
    ),
  },
  {
    name: 'keepalive_timeout',
    hint: bi('秒，连接超时时间', 'Seconds, keep-alive connection timeout'),
  },
  {
    name: 'server_tokens',
    hint: bi(
      '是否隐藏 OpenResty 版本号（安全加固建议关闭）',
      'Hide OpenResty version in headers/error pages (recommended: Off)',
    ),
    isSelect: true,
  },
  {
    name: 'client_max_body_size',
    hint: bi('MB，最大上传文件', 'MB, max client request body / upload size'),
    stripUnit: /[mM]$/,
  },
  {
    name: 'server_names_hash_bucket_size',
    hint: bi(
      '服务器名字的 hash 表大小',
      'Bucket size for server names hash tables',
    ),
  },
  {
    name: 'client_header_buffer_size',
    hint: bi(
      'KB，客户端请求头 buffer 大小',
      'KB, client request header buffer size',
    ),
    stripUnit: /[kK]$/,
  },
  {
    name: 'client_body_buffer_size',
    hint: bi('KB，请求主体缓冲区', 'KB, client request body buffer size'),
    stripUnit: /[kK]$/,
  },
];

export function OpenRestyPerformancePanel() {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [reloadKey, setReloadKey] = useState(0);

  const perf = useQuery({
    queryKey: ['openresty-performance'],
    queryFn: openrestyPerformance,
  });

  const saveMutation = useMutation({
    mutationFn: (values: OpenRestyPerformanceValues) =>
      saveOpenrestyPerformance(values, perf.data!.revision),
    onSuccess: ({ applied }) => {
      void message.success(
        applied
          ? bi(
              '性能配置已保存并重新加载 OpenResty',
              'Performance settings saved and OpenResty reloaded',
            )
          : bi(
              '性能配置已保存，OpenResty 启动后生效',
              'Performance settings saved and will apply when OpenResty starts',
            ),
      );
    },
    onSettled: async () => {
      await perf.refetch();
      await client.invalidateQueries({
        queryKey: ['app-settings', 'openresty'],
      });
      setReloadKey((k) => k + 1);
    },
  });

  if (perf.isPending) return <Skeleton active />;
  if (perf.error) {
    return (
      <Alert
        type="error"
        showIcon
        message={perf.error.message}
        action={
          <Button size="small" onClick={() => void perf.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );
  }
  if (!perf.data) return null;

  const initialValues = Object.fromEntries(
    openrestyPerfFields.map(({ name, stripUnit }) => {
      const raw = perf.data.values[name] ?? '';
      return [name, stripUnit ? raw.replace(stripUnit, '') : raw];
    }),
  );

  return (
    <Form
      key={`${perf.data.revision}-${reloadKey}`}
      layout="horizontal"
      labelCol={{ flex: '220px' }}
      wrapperCol={{ flex: 'auto' }}
      colon={false}
      initialValues={initialValues}
      onFinish={(values: OpenRestyPerformanceValues) =>
        saveMutation.mutate(values)
      }
      style={{ maxWidth: 740 }}
    >
      {openrestyPerfFields.map(({ name, hint, isSelect }) => (
        <Form.Item key={name} label={name} style={{ marginBottom: SPACING.sm }}>
          <Space align="center" size={SPACING.md}>
            <Form.Item name={name} noStyle>
              {isSelect ? (
                <Select
                  style={{ width: 150 }}
                  options={[
                    { value: 'off', label: bi('关闭（隐藏）', 'Off (Hide)') },
                    { value: 'on', label: bi('开启（显示）', 'On (Show)') },
                  ]}
                />
              ) : (
                <Input style={{ width: 150 }} maxLength={32} />
              )}
            </Form.Item>
            <Typography.Text type="secondary" style={{ fontSize: 13 }}>
              {hint}
            </Typography.Text>
          </Space>
        </Form.Item>
      ))}
      <Form.Item label=" " style={{ marginTop: SPACING.md, marginBottom: 0 }}>
        <Button
          type="primary"
          htmlType="submit"
          loading={saveMutation.isPending}
        >
          {translate('ui.save_2')}
        </Button>
      </Form.Item>
    </Form>
  );
}
