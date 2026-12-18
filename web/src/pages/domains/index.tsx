import { useMemo, useState } from 'react';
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
import { useAuth } from '../../stores/auth';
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
    desc: '使用 Cloudflare API Token 对接（需具备 Zone:Read 与 DNS:Edit 权限）',
  },
  aliyun: {
    label: '阿里云',
    color: 'blue',
    desc: '使用阿里云 RAM AccessKey ID 与 AccessKey Secret 对接（需 AliyunDNSFullAccess）',
  },
  dnspod: {
    label: '腾讯云',
    color: 'geekblue',
    desc: '支持腾讯云 API 密钥（SecretId + SecretKey）与 DNSPod Token 两种接入方式',
  },
  tencentcloud: {
    label: '腾讯云',
    color: 'geekblue',
    desc: '使用腾讯云访问管理 API 密钥（SecretId + SecretKey）对接，需具备 QcloudDNSPodFullAccess 权限',
  },
  huaweicloud: {
    label: '华为云',
    color: 'red',
    desc: '使用华为云访问密钥（AK / SK）对接公网域名解析（需 DNS FullAccess 权限）',
  },
  volcengine: {
    label: '火山引擎',
    color: 'cyan',
    desc: '使用火山引擎访问密钥（AccessKey ID / Secret Access Key）对接云解析 DNS',
  },
  baiduyun: {
    label: '百度云',
    color: 'blue',
    desc: '使用百度智能云访问密钥（Access Key / Secret Key）对接云解析 DNS',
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
      '由已安装的 DNS 插件提供服务，保存后可用于域名解析或 SSL 自动验证',
  };
}

function domainStatusTag(status: string) {
  switch (status) {
    case 'active':
      return <Tag color="success">正常</Tag>;
    case 'paused':
      return <Tag color="warning">已暂停</Tag>;
    case 'pending':
      return <Tag color="processing">待验证</Tag>;
    case 'disabled':
      return <Tag color="default">已停用</Tag>;
    default:
      return <Tag>{status || '正常'}</Tag>;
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
    return <Tag color="error">{dateStr}（已过期）</Tag>;
  }
  if (days <= 30) {
    return (
      <Tag color="error">
        {dateStr}（{days}天）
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
  const canAccessCertificates =
    user?.role === 'admin' ||
    user?.permissions
      ?.split(',')
      .some((permission) => permission === '*' || permission === 'certificate');
  const tabs = [
    { key: 'hosting', label: '域名托管' },
    { key: 'providers', label: '服务商' },
    ...(canAccessCertificates
      ? [{ key: 'certificates', label: 'SSL 证书' }]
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
      message.success('域名到期告警设置已保存');
      setAlertModalOpen(false);
      await queryClient.invalidateQueries({
        queryKey: ['domain-expiry-alert'],
      });
    },
  });

  const whoisMutation = useMutation({
    mutationFn: syncDomainWhois,
    onSuccess: async () => {
      message.success('已通过 WHOIS 同步域名到期时间');
      await queryClient.invalidateQueries({ queryKey: ['hosted-domains'] });
    },
  });

  const deleteDomainMutation = useMutation({
    mutationFn: deleteHostedDomain,
    onSuccess: async () => {
      message.success('域名已移除');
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
      message.success(editingProvider ? '服务商已更新' : '服务商已添加');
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
      message.success('服务商已删除');
      await queryClient.invalidateQueries({ queryKey: ['dns-providers'] });
    },
  });

  const testSavedProviderMutation = useMutation({
    mutationFn: testDNSProvider,
    onSuccess: () => {
      message.success('连接测试成功');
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
      message.success('凭据验证通过');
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
    setEditingProvider(row);
    providerForm.resetFields();
    providerForm.setFieldsValue({
      name: row.name,
      provider: row.provider,
      remark: row.remark,
    });
    setProviderModalOpen(true);
    setLoadingProviderDetail(true);
    try {
      const detail = await getDNSProvider(row.id);
      const inferredAuthMode: 'api_key' | 'token' =
        detail.credentials?.authMode === 'api_key' ||
        detail.provider === 'tencentcloud' ||
        (Boolean(detail.credentials?.secretId) && !detail.credentials?.tokenId)
          ? 'api_key'
          : 'token';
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
    } finally {
      setLoadingProviderDetail(false);
    }
  };

  const domainColumns: ColumnsType<HostedDomain> = [
    {
      title: '服务商',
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
      title: '域名',
      dataIndex: 'domain',
      width: 210,
      render: (val: string, row) => (
        <Typography.Link strong onClick={() => setActiveDomain(row)}>
          {val}
        </Typography.Link>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 90,
      render: (val: string) => domainStatusTag(val),
    },
    {
      title: '记录数',
      dataIndex: 'recordCount',
      width: 84,
      align: 'center',
      render: (val: number) => <Tag>{val ?? 0}</Tag>,
    },
    {
      title: '备注',
      dataIndex: 'remark',
      render: (val: string, row) => (
        <InlineRemark
          key={`${row.id}-${val}`}
          value={val}
          label={`编辑 ${row.domain} 备注`}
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
      title: '域名到期时间',
      dataIndex: 'expiresAt',
      width: 196,
      render: (val: string | null | undefined, row) => {
        const syncing =
          whoisMutation.isPending && whoisMutation.variables === row.id;
        return (
          <Tooltip title="点击通过 WHOIS 同步到期时间">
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
                <Typography.Text type="secondary">点击获取</Typography.Text>
              )}
              {syncing && <Spin size="small" />}
            </span>
          </Tooltip>
        );
      },
    },
    {
      title: '添加时间',
      dataIndex: 'createdAt',
      width: 164,
      render: (val: string) => (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {formatTime(val)}
        </Typography.Text>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 168,
      fixed: 'right',
      render: (_, row) => (
        <Space size={4}>
          <Button type="link" size="small" onClick={() => setActiveDomain(row)}>
            解析
          </Button>
          <Button type="link" size="small" onClick={() => setSslDomain(row)}>
            SSL
          </Button>
          <Popconfirm
            title={`确定移除托管域名 ${row.domain}？`}
            description="仅从面板列表中移除，不会删除服务商处的域名与解析记录。"
            okText="删除"
            cancelText="取消"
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
              删除
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  const providerColumns: ColumnsType<DNSProvider> = [
    {
      title: '名称',
      dataIndex: 'name',
      width: 180,
      render: (val: string) => <Typography.Text strong>{val}</Typography.Text>,
    },
    {
      title: '服务商',
      dataIndex: 'provider',
      width: 140,
      render: (val: DNSProviderType) => {
        const meta = resolveProviderMeta(val, providerTypes);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '凭据标识',
      dataIndex: 'credentialHint',
      width: 180,
      render: (val: string) => (
        <Typography.Text code style={{ fontSize: 12 }}>
          {val || '-'}
        </Typography.Text>
      ),
    },
    {
      title: '托管域名数',
      dataIndex: 'domainCount',
      width: 110,
      align: 'center',
      render: (val: number) => <Tag>{val ?? 0}</Tag>,
    },
    {
      title: '备注',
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
      title: '添加时间',
      dataIndex: 'createdAt',
      width: 168,
      render: (val: string) => (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {formatTime(val)}
        </Typography.Text>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 180,
      fixed: 'right',
      render: (_, row) => (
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
            测试
          </Button>
          <Button
            type="link"
            size="small"
            onClick={() => void openEditProvider(row)}
          >
            编辑
          </Button>
          <Popconfirm
            title={`确定删除服务商 ${row.name}？`}
            okText="删除"
            cancelText="取消"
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
              删除
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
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
              message="尚未配置 DNS 服务商"
              description="请先切换到「服务商」标签页添加 Cloudflare、阿里云或腾讯云 DNSPod Token，之后即可选择导入域名并进行解析管理。"
              action={
                <Button
                  size="small"
                  type="primary"
                  onClick={() => void route.selectTab('providers')}
                >
                  去配置服务商
                </Button>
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
                添加域名
              </Button>
              <Button
                icon={<Bell size={15} strokeWidth={1.9} />}
                onClick={() => void openAlertModal()}
              >
                到期告警
              </Button>
            </Space>
            <Space wrap>
              <Select
                style={{ width: 170 }}
                value={providerFilter}
                onChange={setProviderFilter}
                options={[
                  { value: 'all', label: '全部服务商' },
                  ...providers.map((p) => ({
                    value: p.id,
                    label: `${p.name} (${resolveProviderMeta(p.provider, providerTypes).label})`,
                  })),
                ]}
              />
              <Input.Search
                allowClear
                placeholder="搜索域名或备注"
                onSearch={(value) => setKeyword(value)}
                onChange={(e) => setKeyword(e.target.value)}
                value={keyword}
                style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
              />
              <Button
                aria-label="刷新"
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
              showTotal: (total) => `共 ${total} 个域名`,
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
              <Button
                type="primary"
                icon={<Plus size={16} strokeWidth={2} />}
                onClick={openAddProvider}
              >
                添加服务商
              </Button>
            </Space>
            <Space wrap>
              <Button
                aria-label="刷新"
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
        title="域名到期告警设置"
        width={LAYOUT.databaseModalWidth}
        onCancel={() => setAlertModalOpen(false)}
        onOk={() => alertForm.submit()}
        confirmLoading={saveExpiryAlertMutation.isPending}
        okText="保存"
        cancelText="取消"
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
              label="启用到期告警"
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
            <Form.Item
              name="days"
              label="提前告警天数"
              rules={[{ required: true, message: '请输入提前告警天数' }]}
            >
              <InputNumber min={1} max={365} precision={0} addonAfter="天" />
            </Form.Item>
            <Form.Item
              name="channelIds"
              label="通知渠道"
              extra="复用「面板设置 → 告警通知」中已启用的通知渠道"
            >
              <Select
                mode="multiple"
                placeholder="请选择通知渠道"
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
        title={editingProvider ? '编辑 DNS 服务商' : '添加 DNS 服务商'}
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
              测试连接
            </Button>
            <Space>
              <Button
                onClick={() => {
                  setProviderModalOpen(false);
                  setEditingProvider(null);
                }}
              >
                取消
              </Button>
              <Button
                type="primary"
                loading={saveProviderMutation.isPending}
                onClick={() => providerForm.submit()}
              >
                保存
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
              label="名称"
              rules={[{ required: true, message: '请输入服务商别名' }]}
            >
              <Input placeholder="例如：主 Cloudflare 账号" />
            </Form.Item>
            <Form.Item
              name="provider"
              label="服务商"
              rules={[{ required: true }]}
            >
              <Select
                disabled={Boolean(editingProvider)}
                options={
                  providerTypes.length > 0
                    ? providerTypes.map((t) => ({
                        value: t.type,
                        label: t.type.startsWith('plugin:')
                          ? `${t.name}（插件）`
                          : t.name,
                      }))
                    : [
                        { value: 'cloudflare', label: 'Cloudflare' },
                        { value: 'aliyun', label: '阿里云' },
                        { value: 'dnspod', label: '腾讯云' },
                        { value: 'huaweicloud', label: '华为云' },
                        { value: 'volcengine', label: '火山引擎' },
                        { value: 'baiduyun', label: '百度云' },
                      ]
                }
              />
            </Form.Item>
            {selectedProviderType === 'dnspod' && (
              <Form.Item
                name="authMode"
                label="接入方式"
                initialValue="api_key"
              >
                <Select
                  options={[
                    {
                      value: 'api_key',
                      label: '腾讯云 API 密钥（SecretId / SecretKey）',
                    },
                    {
                      value: 'token',
                      label: 'DNSPod Token（ID / Token）',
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
                    ? '使用腾讯云访问管理 API 密钥（SecretId + SecretKey）对接，需具备 QcloudDNSPodFullAccess 权限'
                    : '使用腾讯云 DNSPod Token（ID + Token）对接'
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
                      ? [{ required: true, message: `请填写 ${field.label}` }]
                      : []
                  }
                  extra={field.hint}
                >
                  {field.type === 'password' ? (
                    <Input.Password placeholder={`输入 ${field.label}`} />
                  ) : (
                    <Input placeholder={`输入 ${field.label}`} />
                  )}
                </Form.Item>
              ))}
            {selectedProviderType === 'cloudflare' && (
              <Form.Item
                name="apiToken"
                label="API Token"
                rules={[
                  { required: true, message: '请填写 Cloudflare API Token' },
                ]}
              >
                <Input.Password placeholder="输入 Cloudflare API Token" />
              </Form.Item>
            )}
            {selectedProviderType === 'aliyun' && (
              <>
                <Form.Item
                  name="accessKeyId"
                  label="AccessKey ID"
                  rules={[{ required: true, message: '请填写 AccessKey ID' }]}
                >
                  <Input placeholder="输入阿里云 AccessKey ID" />
                </Form.Item>
                <Form.Item
                  name="accessKeySecret"
                  label="AccessKey Secret"
                  rules={[
                    { required: true, message: '请填写 AccessKey Secret' },
                  ]}
                >
                  <Input.Password placeholder="输入阿里云 AccessKey Secret" />
                </Form.Item>
              </>
            )}
            {selectedProviderType === 'huaweicloud' && (
              <>
                <Form.Item
                  name="accessKeyId"
                  label="Access Key ID (AK)"
                  rules={[
                    { required: true, message: '请填写华为云 Access Key ID' },
                  ]}
                  extra="在华为云控制台「我的凭证 → 访问密钥」中创建获取的 AK"
                >
                  <Input placeholder="输入华为云 Access Key ID" />
                </Form.Item>
                <Form.Item
                  name="accessKeySecret"
                  label="Secret Access Key (SK)"
                  rules={[
                    {
                      required: true,
                      message: '请填写华为云 Secret Access Key',
                    },
                  ]}
                  extra="在华为云控制台「我的凭证 → 访问密钥」中创建获取的 SK"
                >
                  <Input.Password placeholder="输入华为云 Secret Access Key" />
                </Form.Item>
              </>
            )}
            {selectedProviderType === 'volcengine' && (
              <>
                <Form.Item
                  name="accessKeyId"
                  label="AccessKey ID"
                  rules={[
                    { required: true, message: '请填写火山引擎 AccessKey ID' },
                  ]}
                  extra="在火山引擎控制台「访问控制 → API 访问密钥」中获取的 AccessKey ID"
                >
                  <Input placeholder="输入火山引擎 AccessKey ID" />
                </Form.Item>
                <Form.Item
                  name="accessKeySecret"
                  label="Secret Access Key"
                  rules={[
                    {
                      required: true,
                      message: '请填写火山引擎 Secret Access Key',
                    },
                  ]}
                  extra="在火山引擎控制台「访问控制 → API 访问密钥」中获取的 Secret Access Key"
                >
                  <Input.Password placeholder="输入火山引擎 Secret Access Key" />
                </Form.Item>
              </>
            )}
            {selectedProviderType === 'baiduyun' && (
              <>
                <Form.Item
                  name="accessKeyId"
                  label="Access Key (AK)"
                  rules={[
                    { required: true, message: '请填写百度云 Access Key' },
                  ]}
                  extra="在百度智能云控制台「安全认证 → Access Key」中获取的 AK"
                >
                  <Input placeholder="输入百度云 Access Key" />
                </Form.Item>
                <Form.Item
                  name="accessKeySecret"
                  label="Secret Key (SK)"
                  rules={[
                    { required: true, message: '请填写百度云 Secret Key' },
                  ]}
                  extra="在百度智能云控制台「安全认证 → Access Key」中获取的 SK"
                >
                  <Input.Password placeholder="输入百度云 Secret Key" />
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
                      { required: true, message: '请填写 DNSPod Token ID' },
                    ]}
                    extra="在 DNSPod 控制台「API 密钥 → DNSPod Token」中创建获取的 ID"
                  >
                    <Input placeholder="例如：123456" />
                  </Form.Item>
                  <Form.Item
                    name="token"
                    label="DNSPod Token"
                    rules={[{ required: true, message: '请填写 DNSPod Token' }]}
                    extra="在 DNSPod 控制台「API 密钥 → DNSPod Token」中创建获取的 Token"
                  >
                    <Input.Password placeholder="输入 DNSPod Token" />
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
                    { required: true, message: '请填写腾讯云 API SecretId' },
                  ]}
                  extra="在腾讯云控制台「访问管理 → API 密钥管理」中获取的 SecretId"
                >
                  <Input placeholder="例如：AKIDxxxxxxxxxxxxxxxx" />
                </Form.Item>
                <Form.Item
                  name="secretKey"
                  label="SecretKey"
                  rules={[
                    { required: true, message: '请填写腾讯云 API SecretKey' },
                  ]}
                  extra="在腾讯云控制台「访问管理 → API 密钥管理」中获取的 SecretKey"
                >
                  <Input.Password placeholder="输入腾讯云 SecretKey" />
                </Form.Item>
              </>
            )}
            <Form.Item name="remark" label="备注">
              <Input.TextArea rows={2} placeholder="可选备注信息" />
            </Form.Item>
          </Form>
        </Spin>
      </Modal>
    </>
  );
}
