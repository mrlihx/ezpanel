import { useMemo, useState } from 'react';
import { bi } from '../../i18n';
import {
  Alert,
  App,
  Button,
  Card,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Skeleton,
  Space,
  Spin,
  Switch,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import dayjs from 'dayjs';
import { Bell, Plus, RotateCw } from 'lucide-react';
import { useParams } from 'react-router-dom';
import { alertChannelOptionLabel, alertChannels } from '../../api/alerts';
import { useAuth, useIsAdmin } from '../../stores/auth';
import Certificates from '../security/Certificates';
import {
  createDNSProvider,
  deleteDNSProvider,
  deleteHostedDomain,
  getDNSProvider,
  getDomainExpiryAlert,
  listDNSProviderTypes,
  listDNSProviders,
  listHostedDomains,
  saveDomainExpiryAlert,
  syncDomainWhois,
  testDNSProvider,
  testDNSProviderDraft,
  updateDNSProvider,
  updateHostedDomain,
  type DNSProvider,
  type DNSProviderType,
  type DNSProviderTypeSpec,
  type DomainExpiryAlertConfig,
  type HostedDomain,
  type ProviderCredentials,
} from '../../api/domain';
import ContentSizedTable from '../../components/ContentSizedTable';
import InlineRemark from '../../components/InlineRemark';
import SectionTabs from '../../components/SectionTabs';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';
import AddDomainModal from './AddDomainModal';
import DnsRecordsModal from './DnsRecordsModal';
import DomainSslModal from './DomainSslModal';

const PROVIDER_META: Record<
  string,
  { label: string; color: string; desc: string }
> = {
  cloudflare: {
    label: 'Cloudflare',
    color: 'orange',
    desc: bi(
      '使用 Cloudflare API Token 对接（需具备 Zone:Read 与 DNS:Edit 权限）',
      'Connect with a Cloudflare API Token (requires Zone:Read and DNS:Edit permissions)',
    ),
  },
  aliyun: {
    label: bi('阿里云', 'Alibaba Cloud'),
    color: 'blue',
    desc: bi(
      '使用阿里云 RAM AccessKey ID 与 AccessKey Secret 对接（需 AliyunDNSFullAccess）',
      'Connect with Alibaba Cloud RAM AccessKey ID and AccessKey Secret (requires AliyunDNSFullAccess)',
    ),
  },
  dnspod: {
    label: bi('腾讯云', 'Tencent Cloud'),
    color: 'geekblue',
    desc: bi(
      '支持腾讯云 API 密钥（SecretId + SecretKey）与 DNSPod Token 两种接入方式',
      'Supports both Tencent Cloud API Keys (SecretId + SecretKey) and DNSPod Token',
    ),
  },
  tencentcloud: {
    label: bi('腾讯云', 'Tencent Cloud'),
    color: 'geekblue',
    desc: bi(
      '使用腾讯云访问管理 API 密钥（SecretId + SecretKey）对接，需具备 QcloudDNSPodFullAccess 权限',
      'Connect with Tencent Cloud CAM API Keys (SecretId + SecretKey), requires QcloudDNSPodFullAccess',
    ),
  },
  huaweicloud: {
    label: bi('华为云', 'Huawei Cloud'),
    color: 'red',
    desc: bi(
      '使用华为云访问密钥（AK / SK）对接公网域名解析（需 DNS FullAccess 权限）',
      'Connect with Huawei Cloud Access Keys (AK / SK) for public DNS (requires DNS FullAccess)',
    ),
  },
  volcengine: {
    label: bi('火山引擎', 'Volcengine'),
    color: 'cyan',
    desc: bi(
      '使用火山引擎访问密钥（AccessKey ID / Secret Access Key）对接云解析 DNS',
      'Connect with Volcengine Access Keys (AccessKey ID / Secret Access Key) for DNS',
    ),
  },
  baiduyun: {
    label: bi('百度云', 'Baidu Cloud'),
    color: 'blue',
    desc: bi(
      '使用百度智能云访问密钥（Access Key / Secret Key）对接云解析 DNS',
      'Connect with Baidu AI Cloud Access Keys (Access Key / Secret Key) for DNS',
    ),
  },
};

function resolveProviderMeta(
  type: DNSProviderType,
  providerTypes: DNSProviderTypeSpec[],
): { label: string; color: string; desc: string } {
  if (PROVIDER_META[type]) {
    return PROVIDER_META[type];
  }
  const found = providerTypes.find((t) => t.type === type);
  return {
    label: found?.name || type.replace(/^plugin:/, ''),
    color: 'purple',
    desc:
      found?.description ||
      bi(
        '由已安装的 DNS 插件提供服务，保存后可用于域名解析或 SSL 自动验证',
        'Provided by an installed DNS plugin; save to use for DNS management or automatic SSL verification',
      ),
  };
}

function domainStatusTag(status: string) {
  switch (status) {
    case 'active':
      return <Tag color="success">{bi('正常', 'Active')}</Tag>;
    case 'paused':
      return <Tag color="warning">{bi('已暂停', 'Paused')}</Tag>;
    case 'pending':
      return <Tag color="processing">{bi('待验证', 'Pending')}</Tag>;
    case 'disabled':
      return <Tag color="default">{bi('已停用', 'Disabled')}</Tag>;
    default:
      return <Tag>{status || bi('正常', 'Active')}</Tag>;
  }
}

function renderExpiry(expiresAt?: string | null) {
  if (!expiresAt) return <Typography.Text type="secondary">-</Typography.Text>;
  const dateStr = /^\d{4}-\d{2}-\d{2}/.test(expiresAt)
    ? expiresAt.slice(0, 10)
    : dayjs(expiresAt).format('YYYY-MM-DD');
  const days = dayjs(dateStr)
    .startOf('day')
    .diff(dayjs().startOf('day'), 'day');
  if (days < 0) {
    return (
      <Tag color="error">
        {bi(`${dateStr}（已过期）`, `${dateStr} (Expired)`)}
      </Tag>
    );
  }
  if (days <= 30) {
    return (
      <Tag color="error">
        {bi(`${dateStr}（${days}天）`, `${dateStr} (${days}d)`)}
      </Tag>
    );
  }
  return <Typography.Text>{dateStr}</Typography.Text>;
}

type ProviderFormValues = {
  name: string;
  provider: DNSProviderType;
  authMode?: 'api_key' | 'token';
  apiToken?: string;
  accessKeyId?: string;
  accessKeySecret?: string;
  tokenId?: string;
  token?: string;
  secretId?: string;
  secretKey?: string;
  pluginFields?: Record<string, string>;
  remark?: string;
};

export default function DomainsPage() {
  const { section } = useParams();
  const user = useAuth((state) => state.user);
  const isAdmin = useIsAdmin();
  const canAccessCertificates =
    user?.role === 'admin' ||
    user?.permissions
      ?.split(',')
      .some((permission) => permission === '*' || permission === 'certificate');
  const tabs = [
    { key: 'hosting', label: bi('域名托管', 'Domains') },
    { key: 'providers', label: bi('服务商', 'DNS Providers') },
    ...(canAccessCertificates
      ? [{ key: 'certificates', label: bi('SSL 证书', 'SSL Certificates') }]
      : []),
  ];
  const route = useRoutedTab(
    'domains',
    '/domains',
    section,
    tabs.map((item) => item.key),
  );
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [keyword, setKeyword] = useState('');
  const [providerFilter, setProviderFilter] = useState<string>('all');
  const [activeDomain, setActiveDomain] = useState<HostedDomain | null>(null);
  const [sslDomain, setSslDomain] = useState<HostedDomain | null>(null);
  const [addDomainOpen, setAddDomainOpen] = useState(false);

  const [alertModalOpen, setAlertModalOpen] = useState(false);
  const [alertForm] = Form.useForm<DomainExpiryAlertConfig>();

  const [providerModalOpen, setProviderModalOpen] = useState(false);
  const [editingProvider, setEditingProvider] = useState<DNSProvider | null>(
    null,
  );
  const [loadingProviderDetail, setLoadingProviderDetail] = useState(false);
  const [loadingEditProviderId, setLoadingEditProviderId] = useState<
    string | null
  >(null);
  const [providerForm] = Form.useForm<ProviderFormValues>();
  const selectedProviderType =
    Form.useWatch('provider', providerForm) ?? 'cloudflare';
  const selectedAuthMode = Form.useWatch('authMode', providerForm) ?? 'api_key';

  const providerTypesQuery = useQuery({
    queryKey: ['dns-provider-types'],
    queryFn: ({ signal }) => listDNSProviderTypes(signal),
  });

  const providersQuery = useQuery({
    queryKey: ['dns-providers'],
    queryFn: ({ signal }) => listDNSProviders(signal),
  });

  const domainsQuery = useQuery({
    queryKey: ['hosted-domains'],
    queryFn: ({ signal }) => listHostedDomains(undefined, signal),
  });

  const channelsQuery = useQuery({
    queryKey: ['settings-alerts', 'channels'],
    queryFn: alertChannels,
    enabled: alertModalOpen,
  });

  const expiryAlertQuery = useQuery({
    queryKey: ['domain-expiry-alert'],
    queryFn: ({ signal }) => getDomainExpiryAlert(signal),
    enabled: alertModalOpen,
  });

  const providerTypes = useMemo(
    () => providerTypesQuery.data ?? [],
    [providerTypesQuery.data],
  );
  const selectedTypeSpec = useMemo(
    () => providerTypes.find((t) => t.type === selectedProviderType),
    [providerTypes, selectedProviderType],
  );
  const providers = useMemo(
    () => providersQuery.data ?? [],
    [providersQuery.data],
  );
  const domains = useMemo(() => domainsQuery.data ?? [], [domainsQuery.data]);

  const filteredDomains = useMemo(() => {
    const kw = keyword.trim().toLowerCase();
    return domains.filter((d) => {
      if (providerFilter !== 'all' && d.providerId !== providerFilter) {
        return false;
      }
      if (!kw) return true;
      return (
        d.domain.toLowerCase().includes(kw) ||
        d.providerName.toLowerCase().includes(kw) ||
        (d.remark ?? '').toLowerCase().includes(kw)
      );
    });
  }, [domains, keyword, providerFilter]);

  const saveExpiryAlertMutation = useMutation({
    mutationFn: saveDomainExpiryAlert,
    onSuccess: async () => {
      message.success(
        bi('域名到期告警设置已保存', 'Domain expiry alert settings saved'),
      );
      setAlertModalOpen(false);
      await queryClient.invalidateQueries({
        queryKey: ['domain-expiry-alert'],
      });
    },
  });

  const whoisMutation = useMutation({
    mutationFn: syncDomainWhois,
    onSuccess: async () => {
      message.success(
        bi('已通过 WHOIS 同步域名到期时间', 'Domain expiry synced via WHOIS'),
      );
      await queryClient.invalidateQueries({ queryKey: ['hosted-domains'] });
    },
  });

  const deleteDomainMutation = useMutation({
    mutationFn: deleteHostedDomain,
    onSuccess: async () => {
      message.success(bi('域名已移除', 'Domain removed'));
      await queryClient.invalidateQueries({ queryKey: ['hosted-domains'] });
      await queryClient.invalidateQueries({ queryKey: ['dns-providers'] });
    },
  });

  const buildCredentials = (v: ProviderFormValues): ProviderCredentials => {
    if (v.provider.startsWith('plugin:')) {
      return { pluginFields: v.pluginFields ?? {} };
    }
    switch (v.provider) {
      case 'cloudflare':
        return { apiToken: v.apiToken?.trim() };
      case 'aliyun':
      case 'huaweicloud':
      case 'volcengine':
      case 'baiduyun':
        return {
          accessKeyId: v.accessKeyId?.trim(),
          accessKeySecret: v.accessKeySecret?.trim(),
        };
      case 'dnspod':
        if (v.authMode === 'api_key') {
          return {
            authMode: 'api_key',
            secretId: v.secretId?.trim(),
            secretKey: v.secretKey?.trim(),
          };
        }
        return {
          authMode: 'token',
          tokenId: v.tokenId?.trim(),
          token: v.token?.trim(),
        };
      case 'tencentcloud':
        return {
          authMode: 'api_key',
          secretId: v.secretId?.trim(),
          secretKey: v.secretKey?.trim(),
        };
      default:
        return {};
    }
  };

  const saveProviderMutation = useMutation({
    mutationFn: async (values: ProviderFormValues) => {
      const credentials = buildCredentials(values);
      if (editingProvider) {
        await updateDNSProvider(editingProvider.id, {
          name: values.name.trim(),
          credentials,
          remark: values.remark?.trim() ?? '',
        });
      } else {
        await createDNSProvider({
          name: values.name.trim(),
          provider: values.provider,
          credentials,
          remark: values.remark?.trim() ?? '',
        });
      }
    },
    onSuccess: async () => {
      message.success(
        editingProvider
          ? bi('服务商已更新', 'Provider updated')
          : bi('服务商已添加', 'Provider added'),
      );
      setProviderModalOpen(false);
      setEditingProvider(null);
      providerForm.resetFields();
      await queryClient.invalidateQueries({ queryKey: ['dns-providers'] });
      await queryClient.invalidateQueries({ queryKey: ['hosted-domains'] });
    },
  });

  const deleteProviderMutation = useMutation({
    mutationFn: deleteDNSProvider,
    onSuccess: async () => {
      message.success(bi('服务商已删除', 'Provider deleted'));
      await queryClient.invalidateQueries({ queryKey: ['dns-providers'] });
    },
  });

  const testSavedProviderMutation = useMutation({
    mutationFn: testDNSProvider,
    onSuccess: () => {
      message.success(bi('连接测试成功', 'Connection test succeeded'));
    },
  });

  const testDraftProviderMutation = useMutation({
    mutationFn: async () => {
      const values = providerForm.getFieldsValue();
      await testDNSProviderDraft({
        provider: values.provider,
        credentials: buildCredentials(values),
      });
    },
    onSuccess: () => {
      message.success(bi('凭据验证通过', 'Credentials verified'));
    },
  });

  if (route.invalid) return <RouteNotFound back="/domains" />;
  if (route.loading) return <Skeleton active />;

  const openAlertModal = async () => {
    setAlertModalOpen(true);
    try {
      const cfg = await getDomainExpiryAlert();
      alertForm.setFieldsValue({
        enabled: cfg.enabled,
        days: cfg.days || 30,
        channelIds: cfg.channelIds ?? [],
      });
    } catch {
      alertForm.setFieldsValue({ enabled: false, days: 30, channelIds: [] });
    }
  };

  const openAddProvider = () => {
    setEditingProvider(null);
    setLoadingProviderDetail(false);
    providerForm.resetFields();
    providerForm.setFieldsValue({
      provider: 'cloudflare',
      authMode: 'api_key',
    });
    setProviderModalOpen(true);
  };

  const openEditProvider = async (row: DNSProvider) => {
    setLoadingEditProviderId(row.id);
    setLoadingProviderDetail(true);
    try {
      const detail = await getDNSProvider(row.id);
      const inferredAuthMode: 'api_key' | 'token' =
        detail.credentials?.authMode === 'api_key' ||
        detail.provider === 'tencentcloud' ||
        (Boolean(detail.credentials?.secretId) && !detail.credentials?.tokenId)
          ? 'api_key'
          : 'token';
      setEditingProvider(row);
      providerForm.resetFields();
      providerForm.setFieldsValue({
        name: detail.name,
        provider: detail.provider,
        authMode: inferredAuthMode,
        remark: detail.remark,
        apiToken: detail.credentials?.apiToken ?? '',
        accessKeyId: detail.credentials?.accessKeyId ?? '',
        accessKeySecret: detail.credentials?.accessKeySecret ?? '',
        tokenId: detail.credentials?.tokenId ?? '',
        token: detail.credentials?.token ?? '',
        secretId: detail.credentials?.secretId ?? '',
        secretKey: detail.credentials?.secretKey ?? '',
        pluginFields: detail.credentials?.pluginFields ?? {},
      });
      setProviderModalOpen(true);
    } catch {
      setProviderModalOpen(false);
      setEditingProvider(null);
    } finally {
      setLoadingProviderDetail(false);
      setLoadingEditProviderId(null);
    }
  };

  const domainColumns: ColumnsType<HostedDomain> = [
    {
      title: bi('服务商', 'Provider'),
      dataIndex: 'providerName',
      width: 170,
      render: (_, row) => {
        const meta = resolveProviderMeta(row.providerType, providerTypes);
        return (
          <Space size={6} wrap>
            <Tag color={meta.color} style={{ marginInlineEnd: 0 }}>
              {meta.label}
            </Tag>
            <span>{row.providerName || '-'}</span>
          </Space>
        );
      },
    },
    {
      title: bi('域名', 'Domain'),
      dataIndex: 'domain',
      width: 210,
      render: (val: string, row) => (
        <Typography.Link strong onClick={() => setActiveDomain(row)}>
          {val}
        </Typography.Link>
      ),
    },
    {
      title: bi('状态', 'Status'),
      dataIndex: 'status',
      width: 90,
      render: (val: string) => domainStatusTag(val),
    },
    {
      title: bi('记录数', 'Records'),
      dataIndex: 'recordCount',
      width: 84,
      align: 'center',
      render: (val: number) => <Tag>{val ?? 0}</Tag>,
    },
    {
      title: bi('备注', 'Remark'),
      dataIndex: 'remark',
      render: (val: string, row) => (
        <InlineRemark
          key={`${row.id}-${val}`}
          value={val}
          label={bi(`编辑 ${row.domain} 备注`, `Edit remark for ${row.domain}`)}
          onSave={async (next) => {
            await updateHostedDomain(row.id, { remark: next });
            await queryClient.invalidateQueries({
              queryKey: ['hosted-domains'],
            });
          }}
        />
      ),
    },
    {
      title: bi('域名到期时间', 'Expiration'),
      dataIndex: 'expiresAt',
      width: 196,
      render: (val: string | null | undefined, row) => {
        const syncing =
          whoisMutation.isPending && whoisMutation.variables === row.id;
        return (
          <Tooltip
            title={bi(
              '点击通过 WHOIS 同步到期时间',
              'Click to sync expiration via WHOIS',
            )}
          >
            <span
              role="button"
              tabIndex={0}
              style={{
                cursor: syncing ? 'wait' : 'pointer',
                display: 'inline-flex',
                alignItems: 'center',
                gap: 6,
              }}
              onClick={() => {
                if (!syncing) whoisMutation.mutate(row.id);
              }}
              onKeyDown={(e) => {
                if ((e.key === 'Enter' || e.key === ' ') && !syncing) {
                  e.preventDefault();
                  whoisMutation.mutate(row.id);
                }
              }}
            >
              {val ? (
                renderExpiry(val)
              ) : (
                <Typography.Text type="secondary">
                  {bi('点击获取', 'Click to fetch')}
                </Typography.Text>
              )}
              {syncing && <Spin size="small" />}
            </span>
          </Tooltip>
        );
      },
    },
    {
      title: bi('添加时间', 'Added At'),
      dataIndex: 'createdAt',
      width: 164,
      render: (val: string) => (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {formatTime(val)}
        </Typography.Text>
      ),
    },
    {
      title: bi('操作', 'Actions'),
      key: 'actions',
      width: 168,
      fixed: 'right',
      render: (_, row) => (
        <Space size={4}>
          <Button type="link" size="small" onClick={() => setActiveDomain(row)}>
            {bi('解析', 'DNS')}
          </Button>
          <Button type="link" size="small" onClick={() => setSslDomain(row)}>
            SSL
          </Button>
          <Popconfirm
            title={bi(
              `确定移除托管域名 ${row.domain}？`,
              `Remove hosted domain ${row.domain}?`,
            )}
            description={bi(
              '仅从面板列表中移除，不会删除服务商处的域名与解析记录。',
              'Only removes it from the panel list; DNS records at your provider will not be affected.',
            )}
            okText={bi('删除', 'Delete')}
            cancelText={bi('取消', 'Cancel')}
            okButtonProps={{ danger: true }}
            onConfirm={() => deleteDomainMutation.mutateAsync(row.id)}
          >
            <Button
              type="link"
              size="small"
              danger
              loading={
                deleteDomainMutation.isPending &&
                deleteDomainMutation.variables === row.id
              }
            >
              {bi('删除', 'Delete')}
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  const providerColumns: ColumnsType<DNSProvider> = [
    {
      title: bi('名称', 'Name'),
      dataIndex: 'name',
      width: 180,
      render: (val: string) => <Typography.Text strong>{val}</Typography.Text>,
    },
    {
      title: bi('服务商', 'Provider'),
      dataIndex: 'provider',
      width: 140,
      render: (val: DNSProviderType) => {
        const meta = resolveProviderMeta(val, providerTypes);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: bi('凭据标识', 'Credential ID'),
      dataIndex: 'credentialHint',
      width: 180,
      render: (val: string) => (
        <Typography.Text code style={{ fontSize: 12 }}>
          {val || '-'}
        </Typography.Text>
      ),
    },
    {
      title: bi('托管域名数', 'Domains'),
      dataIndex: 'domainCount',
      width: 110,
      align: 'center',
      render: (val: number) => <Tag>{val ?? 0}</Tag>,
    },
    {
      title: bi('备注', 'Remark'),
      dataIndex: 'remark',
      ellipsis: true,
      render: (val: string) =>
        val ? (
          <Typography.Text ellipsis={{ tooltip: val }}>{val}</Typography.Text>
        ) : (
          <Typography.Text type="secondary">-</Typography.Text>
        ),
    },
    {
      title: bi('添加时间', 'Added At'),
      dataIndex: 'createdAt',
      width: 168,
      render: (val: string) => (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {formatTime(val)}
        </Typography.Text>
      ),
    },
    ...(isAdmin
      ? [
          {
            title: bi('操作', 'Actions'),
            key: 'actions',
            width: 180,
            fixed: 'right' as const,
            render: (_: unknown, row: DNSProvider) => (
              <Space size={4}>
                <Button
                  type="link"
                  size="small"
                  loading={
                    testSavedProviderMutation.isPending &&
                    testSavedProviderMutation.variables === row.id
                  }
                  onClick={() => testSavedProviderMutation.mutate(row.id)}
                >
                  {bi('测试', 'Test')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  loading={loadingEditProviderId === row.id}
                  onClick={() => void openEditProvider(row)}
                >
                  {bi('编辑', 'Edit')}
                </Button>
                <Popconfirm
                  title={bi(
                    `确定删除服务商 ${row.name}？`,
                    `Delete provider ${row.name}?`,
                  )}
                  okText={bi('删除', 'Delete')}
                  cancelText={bi('取消', 'Cancel')}
                  okButtonProps={{ danger: true }}
                  onConfirm={() => deleteProviderMutation.mutateAsync(row.id)}
                >
                  <Button
                    type="link"
                    size="small"
                    danger
                    loading={
                      deleteProviderMutation.isPending &&
                      deleteProviderMutation.variables === row.id
                    }
                  >
                    {bi('删除', 'Delete')}
                  </Button>
                </Popconfirm>
              </Space>
            ),
          },
        ]
      : []),
  ];

  return (
    <>
      <SectionTabs
        activeKey={route.tab}
        style={{ marginBottom: SPACING.lg }}
        onChange={(key) => {
          void route.selectTab(key);
        }}
        items={tabs}
      />

      {route.tab === 'certificates' ? (
        <Certificates />
      ) : route.tab === 'hosting' ? (
        <Card>
          {providers.length === 0 && !providersQuery.isLoading && (
            <Alert
              type="info"
              showIcon
              style={{ marginBottom: SPACING.lg }}
              message={bi('尚未配置 DNS 服务商', 'No DNS providers configured')}
              description={
                isAdmin
                  ? bi(
                      '请先切换到「服务商」标签页添加 Cloudflare、阿里云或腾讯云 DNSPod Token，之后即可选择导入域名并进行解析管理。',
                      'Switch to the "DNS Providers" tab to add Cloudflare, Alibaba Cloud, or Tencent Cloud DNSPod credentials, then import domains to manage DNS records.',
                    )
                  : bi(
                      '请联系管理员在「服务商」标签页配置 DNS 服务商凭据后，再导入域名进行解析管理。',
                      'Ask an administrator to configure DNS provider credentials before importing domains.',
                    )
              }
              action={
                isAdmin ? (
                  <Button
                    size="small"
                    type="primary"
                    onClick={() => void route.selectTab('providers')}
                  >
                    {bi('去配置服务商', 'Configure Provider')}
                  </Button>
                ) : undefined
              }
            />
          )}
          <Flex
            justify="space-between"
            gap={SPACING.md}
            wrap
            style={{ marginBottom: SPACING.lg }}
          >
            <Space wrap>
              <Button
                type="primary"
                icon={<Plus size={16} strokeWidth={2} />}
                disabled={providers.length === 0}
                onClick={() => setAddDomainOpen(true)}
              >
                {bi('添加域名', 'Add Domain')}
              </Button>
              <Button
                icon={<Bell size={15} strokeWidth={1.9} />}
                onClick={() => void openAlertModal()}
              >
                {bi('到期告警', 'Expiry Alert')}
              </Button>
            </Space>
            <Space wrap>
              <Select
                style={{ width: 170 }}
                value={providerFilter}
                onChange={setProviderFilter}
                options={[
                  { value: 'all', label: bi('全部服务商', 'All Providers') },
                  ...providers.map((p) => ({
                    value: p.id,
                    label: `${p.name} (${resolveProviderMeta(p.provider, providerTypes).label})`,
                  })),
                ]}
              />
              <Input.Search
                allowClear
                placeholder={bi('搜索域名或备注', 'Search domains or remarks')}
                onSearch={(value) => setKeyword(value)}
                onChange={(e) => setKeyword(e.target.value)}
                value={keyword}
                style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
              />
              <Button
                aria-label={bi('刷新', 'Refresh')}
                icon={<RotateCw size={16} strokeWidth={1.9} />}
                loading={domainsQuery.isFetching}
                onClick={() => void domainsQuery.refetch()}
              />
            </Space>
          </Flex>

          <ContentSizedTable<HostedDomain>
            rowKey="id"
            fillColumn={['remark', 'domain']}
            growColumns={['remark', 'domain']}
            loading={domainsQuery.isPending}
            dataSource={filteredDomains}
            columns={domainColumns}
            pagination={{
              defaultPageSize: 15,
              showSizeChanger: true,
              showTotal: (total) =>
                bi(`共 ${total} 个域名`, `${total} domains`),
            }}
          />
        </Card>
      ) : (
        <Card>
          <Flex
            justify="space-between"
            gap={SPACING.md}
            wrap
            style={{ marginBottom: SPACING.lg }}
          >
            <Space wrap>
              {isAdmin && (
                <Button
                  type="primary"
                  icon={<Plus size={16} strokeWidth={2} />}
                  onClick={openAddProvider}
                >
                  {bi('添加服务商', 'Add Provider')}
                </Button>
              )}
            </Space>
            <Space wrap>
              <Button
                aria-label={bi('刷新', 'Refresh')}
                icon={<RotateCw size={16} strokeWidth={1.9} />}
                loading={providersQuery.isFetching}
                onClick={() => void providersQuery.refetch()}
              />
            </Space>
          </Flex>

          <ContentSizedTable<DNSProvider>
            rowKey="id"
            fillColumn={['remark', 'name']}
            growColumns={['remark', 'name']}
            loading={providersQuery.isPending}
            dataSource={providers}
            columns={providerColumns}
            pagination={false}
          />
        </Card>
      )}

      <AddDomainModal
        open={addDomainOpen}
        providers={providers}
        providerTypes={providerTypes}
        hostedDomains={domains}
        onClose={() => setAddDomainOpen(false)}
      />

      <DnsRecordsModal
        domain={activeDomain}
        onClose={() => setActiveDomain(null)}
      />

      <DomainSslModal domain={sslDomain} onClose={() => setSslDomain(null)} />

      <Modal
        open={alertModalOpen}
        title={bi('域名到期告警设置', 'Domain Expiry Alert Settings')}
        width={LAYOUT.databaseModalWidth}
        onCancel={() => setAlertModalOpen(false)}
        onOk={() => alertForm.submit()}
        confirmLoading={saveExpiryAlertMutation.isPending}
        okText={bi('保存', 'Save')}
        cancelText={bi('取消', 'Cancel')}
        destroyOnHidden
      >
        <Spin spinning={expiryAlertQuery.isLoading}>
          <Form<DomainExpiryAlertConfig>
            form={alertForm}
            layout="horizontal"
            labelCol={{ flex: LAYOUT.formLabelWidth }}
            wrapperCol={{ flex: 1 }}
            labelWrap
            colon={false}
            initialValues={{ enabled: false, days: 30, channelIds: [] }}
            onFinish={(v) => void saveExpiryAlertMutation.mutateAsync(v)}
          >
            <Form.Item
              name="enabled"
              label={bi('启用到期告警', 'Enable Expiry Alert')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
            <Form.Item
              name="days"
              label={bi('提前告警天数', 'Alert Threshold')}
              rules={[
                {
                  required: true,
                  message: bi(
                    '请输入提前告警天数',
                    'Please enter alert threshold in days',
                  ),
                },
              ]}
            >
              <InputNumber
                min={1}
                max={365}
                precision={0}
                addonAfter={bi('天', 'days')}
              />
            </Form.Item>
            <Form.Item
              name="channelIds"
              label={bi('通知渠道', 'Notification Channels')}
              extra={bi(
                '复用「面板设置 → 告警通知」中已启用的通知渠道',
                'Reuses enabled notification channels from Panel Settings → Alert Notifications',
              )}
            >
              <Select
                mode="multiple"
                placeholder={bi(
                  '请选择通知渠道',
                  'Select notification channels',
                )}
                loading={channelsQuery.isFetching}
                options={(channelsQuery.data?.list ?? [])
                  .filter((item) => item.enabled)
                  .map((item) => ({
                    value: item.id,
                    label: alertChannelOptionLabel(item),
                  }))}
              />
            </Form.Item>
          </Form>
        </Spin>
      </Modal>

      <Modal
        open={providerModalOpen}
        title={
          editingProvider
            ? bi('编辑 DNS 服务商', 'Edit DNS Provider')
            : bi('添加 DNS 服务商', 'Add DNS Provider')
        }
        width={LAYOUT.databaseModalWidth}
        onCancel={() => {
          setProviderModalOpen(false);
          setEditingProvider(null);
        }}
        destroyOnHidden
        footer={
          <Flex justify="space-between" align="center">
            <Button
              loading={testDraftProviderMutation.isPending}
              onClick={() => void testDraftProviderMutation.mutateAsync()}
            >
              {bi('测试连接', 'Test Connection')}
            </Button>
            <Space>
              <Button
                onClick={() => {
                  setProviderModalOpen(false);
                  setEditingProvider(null);
                }}
              >
                {bi('取消', 'Cancel')}
              </Button>
              <Button
                type="primary"
                loading={saveProviderMutation.isPending}
                onClick={() => providerForm.submit()}
              >
                {bi('保存', 'Save')}
              </Button>
            </Space>
          </Flex>
        }
      >
        <Spin spinning={loadingProviderDetail}>
          <Form<ProviderFormValues>
            form={providerForm}
            layout="horizontal"
            labelCol={{ flex: LAYOUT.formLabelWidth }}
            wrapperCol={{ flex: 1 }}
            labelWrap
            colon={false}
            onFinish={(v) => void saveProviderMutation.mutateAsync(v)}
          >
            <Form.Item
              name="name"
              label={bi('名称', 'Name')}
              rules={[
                {
                  required: true,
                  message: bi('请输入服务商别名', 'Please enter provider name'),
                },
              ]}
            >
              <Input
                placeholder={bi(
                  '例如：主 Cloudflare 账号',
                  'e.g. Main Cloudflare Account',
                )}
              />
            </Form.Item>
            <Form.Item
              name="provider"
              label={bi('服务商', 'Provider')}
              rules={[{ required: true }]}
            >
              <Select
                disabled={Boolean(editingProvider)}
                options={
                  providerTypes.length > 0
                    ? providerTypes.map((t) => ({
                        value: t.type,
                        label: t.type.startsWith('plugin:')
                          ? bi(`${t.name}（插件）`, `${t.name} (Plugin)`)
                          : t.name,
                      }))
                    : [
                        { value: 'cloudflare', label: 'Cloudflare' },
                        {
                          value: 'aliyun',
                          label: bi('阿里云', 'Alibaba Cloud'),
                        },
                        {
                          value: 'dnspod',
                          label: bi('腾讯云', 'Tencent Cloud'),
                        },
                        {
                          value: 'huaweicloud',
                          label: bi('华为云', 'Huawei Cloud'),
                        },
                        {
                          value: 'volcengine',
                          label: bi('火山引擎', 'Volcengine'),
                        },
                        {
                          value: 'baiduyun',
                          label: bi('百度云', 'Baidu Cloud'),
                        },
                      ]
                }
              />
            </Form.Item>
            {selectedProviderType === 'dnspod' && (
              <Form.Item
                name="authMode"
                label={bi('接入方式', 'Auth Method')}
                initialValue="api_key"
              >
                <Select
                  options={[
                    {
                      value: 'api_key',
                      label: bi(
                        '腾讯云 API 密钥（SecretId / SecretKey）',
                        'Tencent Cloud API Keys (SecretId / SecretKey)',
                      ),
                    },
                    {
                      value: 'token',
                      label: bi(
                        'DNSPod Token（ID / Token）',
                        'DNSPod Token (ID / Token)',
                      ),
                    },
                  ]}
                />
              </Form.Item>
            )}
            <Alert
              type="info"
              showIcon
              style={{ marginBottom: 16 }}
              message={
                selectedProviderType === 'dnspod'
                  ? selectedAuthMode === 'api_key'
                    ? bi(
                        '使用腾讯云访问管理 API 密钥（SecretId + SecretKey）对接，需具备 QcloudDNSPodFullAccess 权限',
                        'Connect with Tencent Cloud CAM API Keys (SecretId + SecretKey), requires QcloudDNSPodFullAccess',
                      )
                    : bi(
                        '使用腾讯云 DNSPod Token（ID + Token）对接',
                        'Connect with Tencent Cloud DNSPod Token (ID + Token)',
                      )
                  : resolveProviderMeta(selectedProviderType, providerTypes)
                      .desc
              }
            />
            {selectedProviderType.startsWith('plugin:') &&
              (selectedTypeSpec?.fields ?? []).map((field) => (
                <Form.Item
                  key={field.key}
                  name={['pluginFields', field.key]}
                  label={field.label}
                  rules={
                    field.required
                      ? [
                          {
                            required: true,
                            message: bi(
                              `请填写 ${field.label}`,
                              `Please enter ${field.label}`,
                            ),
                          },
                        ]
                      : []
                  }
                  extra={field.hint}
                >
                  {field.type === 'password' ? (
                    <Input.Password
                      placeholder={bi(
                        `输入 ${field.label}`,
                        `Enter ${field.label}`,
                      )}
                    />
                  ) : (
                    <Input
                      placeholder={bi(
                        `输入 ${field.label}`,
                        `Enter ${field.label}`,
                      )}
                    />
                  )}
                </Form.Item>
              ))}
            {selectedProviderType === 'cloudflare' && (
              <Form.Item
                name="apiToken"
                label="API Token"
                rules={[
                  {
                    required: true,
                    message: bi(
                      '请填写 Cloudflare API Token',
                      'Please enter Cloudflare API Token',
                    ),
                  },
                ]}
              >
                <Input.Password
                  placeholder={bi(
                    '输入 Cloudflare API Token',
                    'Enter Cloudflare API Token',
                  )}
                />
              </Form.Item>
            )}
            {selectedProviderType === 'aliyun' && (
              <>
                <Form.Item
                  name="accessKeyId"
                  label="AccessKey ID"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写 AccessKey ID',
                        'Please enter AccessKey ID',
                      ),
                    },
                  ]}
                >
                  <Input
                    placeholder={bi(
                      '输入阿里云 AccessKey ID',
                      'Enter Alibaba Cloud AccessKey ID',
                    )}
                  />
                </Form.Item>
                <Form.Item
                  name="accessKeySecret"
                  label="AccessKey Secret"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写 AccessKey Secret',
                        'Please enter AccessKey Secret',
                      ),
                    },
                  ]}
                >
                  <Input.Password
                    placeholder={bi(
                      '输入阿里云 AccessKey Secret',
                      'Enter Alibaba Cloud AccessKey Secret',
                    )}
                  />
                </Form.Item>
              </>
            )}
            {selectedProviderType === 'huaweicloud' && (
              <>
                <Form.Item
                  name="accessKeyId"
                  label="Access Key ID (AK)"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写华为云 Access Key ID',
                        'Please enter Huawei Cloud Access Key ID',
                      ),
                    },
                  ]}
                  extra={bi(
                    '在华为云控制台「我的凭证 → 访问密钥」中创建获取的 AK',
                    'Create and obtain AK from Huawei Cloud Console → My Credentials → Access Keys',
                  )}
                >
                  <Input
                    placeholder={bi(
                      '输入华为云 Access Key ID',
                      'Enter Huawei Cloud Access Key ID',
                    )}
                  />
                </Form.Item>
                <Form.Item
                  name="accessKeySecret"
                  label="Secret Access Key (SK)"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写华为云 Secret Access Key',
                        'Please enter Huawei Cloud Secret Access Key',
                      ),
                    },
                  ]}
                  extra={bi(
                    '在华为云控制台「我的凭证 → 访问密钥」中创建获取的 SK',
                    'Create and obtain SK from Huawei Cloud Console → My Credentials → Access Keys',
                  )}
                >
                  <Input.Password
                    placeholder={bi(
                      '输入华为云 Secret Access Key',
                      'Enter Huawei Cloud Secret Access Key',
                    )}
                  />
                </Form.Item>
              </>
            )}
            {selectedProviderType === 'volcengine' && (
              <>
                <Form.Item
                  name="accessKeyId"
                  label="AccessKey ID"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写火山引擎 AccessKey ID',
                        'Please enter Volcengine AccessKey ID',
                      ),
                    },
                  ]}
                  extra={bi(
                    '在火山引擎控制台「访问控制 → API 访问密钥」中获取的 AccessKey ID',
                    'Obtain AccessKey ID from Volcengine Console → IAM → API Access Keys',
                  )}
                >
                  <Input
                    placeholder={bi(
                      '输入火山引擎 AccessKey ID',
                      'Enter Volcengine AccessKey ID',
                    )}
                  />
                </Form.Item>
                <Form.Item
                  name="accessKeySecret"
                  label="Secret Access Key"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写火山引擎 Secret Access Key',
                        'Please enter Volcengine Secret Access Key',
                      ),
                    },
                  ]}
                  extra={bi(
                    '在火山引擎控制台「访问控制 → API 访问密钥」中获取的 Secret Access Key',
                    'Obtain Secret Access Key from Volcengine Console → IAM → API Access Keys',
                  )}
                >
                  <Input.Password
                    placeholder={bi(
                      '输入火山引擎 Secret Access Key',
                      'Enter Volcengine Secret Access Key',
                    )}
                  />
                </Form.Item>
              </>
            )}
            {selectedProviderType === 'baiduyun' && (
              <>
                <Form.Item
                  name="accessKeyId"
                  label="Access Key (AK)"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写百度云 Access Key',
                        'Please enter Baidu Cloud Access Key',
                      ),
                    },
                  ]}
                  extra={bi(
                    '在百度智能云控制台「安全认证 → Access Key」中获取的 AK',
                    'Obtain AK from Baidu AI Cloud Console → Security Certification → Access Key',
                  )}
                >
                  <Input
                    placeholder={bi(
                      '输入百度云 Access Key',
                      'Enter Baidu Cloud Access Key',
                    )}
                  />
                </Form.Item>
                <Form.Item
                  name="accessKeySecret"
                  label="Secret Key (SK)"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写百度云 Secret Key',
                        'Please enter Baidu Cloud Secret Key',
                      ),
                    },
                  ]}
                  extra={bi(
                    '在百度智能云控制台「安全认证 → Access Key」中获取的 SK',
                    'Obtain SK from Baidu AI Cloud Console → Security Certification → Access Key',
                  )}
                >
                  <Input.Password
                    placeholder={bi(
                      '输入百度云 Secret Key',
                      'Enter Baidu Cloud Secret Key',
                    )}
                  />
                </Form.Item>
              </>
            )}
            {selectedProviderType === 'dnspod' &&
              selectedAuthMode === 'token' && (
                <>
                  <Form.Item
                    name="tokenId"
                    label="DNSPod Token ID"
                    rules={[
                      {
                        required: true,
                        message: bi(
                          '请填写 DNSPod Token ID',
                          'Please enter DNSPod Token ID',
                        ),
                      },
                    ]}
                    extra={bi(
                      '在 DNSPod 控制台「API 密钥 → DNSPod Token」中创建获取的 ID',
                      'Create and obtain ID from DNSPod Console → API Keys → DNSPod Token',
                    )}
                  >
                    <Input placeholder={bi('例如：123456', 'e.g. 123456')} />
                  </Form.Item>
                  <Form.Item
                    name="token"
                    label="DNSPod Token"
                    rules={[
                      {
                        required: true,
                        message: bi(
                          '请填写 DNSPod Token',
                          'Please enter DNSPod Token',
                        ),
                      },
                    ]}
                    extra={bi(
                      '在 DNSPod 控制台「API 密钥 → DNSPod Token」中创建获取的 Token',
                      'Create and obtain Token from DNSPod Console → API Keys → DNSPod Token',
                    )}
                  >
                    <Input.Password
                      placeholder={bi(
                        '输入 DNSPod Token',
                        'Enter DNSPod Token',
                      )}
                    />
                  </Form.Item>
                </>
              )}
            {((selectedProviderType === 'dnspod' &&
              selectedAuthMode === 'api_key') ||
              selectedProviderType === 'tencentcloud') && (
              <>
                <Form.Item
                  name="secretId"
                  label="SecretId"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写腾讯云 API SecretId',
                        'Please enter Tencent Cloud API SecretId',
                      ),
                    },
                  ]}
                  extra={bi(
                    '在腾讯云控制台「访问管理 → API 密钥管理」中获取的 SecretId',
                    'Obtain SecretId from Tencent Cloud Console → CAM → API Key Management',
                  )}
                >
                  <Input
                    placeholder={bi(
                      '例如：AKIDxxxxxxxxxxxxxxxx',
                      'e.g. AKIDxxxxxxxxxxxxxxxx',
                    )}
                  />
                </Form.Item>
                <Form.Item
                  name="secretKey"
                  label="SecretKey"
                  rules={[
                    {
                      required: true,
                      message: bi(
                        '请填写腾讯云 API SecretKey',
                        'Please enter Tencent Cloud API SecretKey',
                      ),
                    },
                  ]}
                  extra={bi(
                    '在腾讯云控制台「访问管理 → API 密钥管理」中获取的 SecretKey',
                    'Obtain SecretKey from Tencent Cloud Console → CAM → API Key Management',
                  )}
                >
                  <Input.Password
                    placeholder={bi(
                      '输入腾讯云 SecretKey',
                      'Enter Tencent Cloud SecretKey',
                    )}
                  />
                </Form.Item>
              </>
            )}
            <Form.Item name="remark" label={bi('备注', 'Remark')}>
              <Input.TextArea
                rows={2}
                placeholder={bi('可选备注信息', 'Optional remark')}
              />
            </Form.Item>
          </Form>
        </Spin>
      </Modal>
    </>
  );
}
