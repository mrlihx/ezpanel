import { useMemo, useState } from 'react';
import { bi } from '../../i18n';
import {
  Alert,
  App,
  Button,
  Flex,
  Input,
  Modal,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  theme,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Globe, Search } from 'lucide-react';
import {
  batchCreateHostedDomains,
  createHostedDomain,
  listRemoteDomains,
  type DNSProvider,
  type DNSProviderType,
  type DNSProviderTypeSpec,
  type HostedDomain,
  type RemoteDomainItem,
} from '../../api/domain';
import { SPACING } from '../../styles/tokens';

const PROVIDER_CARDS: Array<{
  type: DNSProviderType;
  badge: string;
  badgeBg: string;
  title: string;
}> = [
  {
    type: 'aliyun',
    badge: 'AL',
    badgeBg: '#ff6a00',
    title: bi('阿里云 DNS', 'Alibaba Cloud DNS'),
  },
  {
    type: 'dnspod',
    badge: 'TC',
    badgeBg: '#0052d9',
    title: bi('腾讯云 DNS', 'Tencent Cloud DNS'),
  },
  {
    type: 'huaweicloud',
    badge: 'HW',
    badgeBg: '#cf0a2c',
    title: bi('华为云 DNS', 'Huawei Cloud DNS'),
  },
  {
    type: 'volcengine',
    badge: 'VE',
    badgeBg: '#1664ff',
    title: bi('火山引擎 DNS', 'Volcengine DNS'),
  },
  {
    type: 'baiduyun',
    badge: 'BD',
    badgeBg: '#2932e1',
    title: bi('百度云 DNS', 'Baidu Cloud DNS'),
  },
  { type: 'cloudflare', badge: 'CF', badgeBg: '#f38020', title: 'Cloudflare' },
];

function remoteStatusTag(status: string) {
  switch (status) {
    case 'active':
      return <Tag color="success">{bi('正常', 'Active')}</Tag>;
    case 'paused':
      return <Tag color="warning">{bi('已暂停', 'Paused')}</Tag>;
    case 'pending':
      return <Tag color="processing">{bi('待验证', 'Pending')}</Tag>;
    case 'disabled':
      return <Tag>{bi('已停用', 'Disabled')}</Tag>;
    default:
      return <Tag color="success">{status || bi('正常', 'Active')}</Tag>;
  }
}

export default function AddDomainModal({
  open,
  providers,
  providerTypes,
  hostedDomains,
  onClose,
}: {
  open: boolean;
  providers: DNSProvider[];
  providerTypes: DNSProviderTypeSpec[];
  hostedDomains: HostedDomain[];
  onClose: () => void;
}) {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const initialType: DNSProviderType = providers[0]?.provider ?? 'aliyun';
  const [providerType, setProviderType] =
    useState<DNSProviderType>(initialType);
  const [selectedProviderId, setSelectedProviderId] = useState<string>(
    providers.find((p) => p.provider === initialType)?.id ?? '',
  );
  const [keyword, setKeyword] = useState('');
  const [selectedDomains, setSelectedDomains] = useState<string[]>([]);
  const [manualDomain, setManualDomain] = useState('');

  const pluginCards = useMemo(
    () =>
      providerTypes
        .filter((t) => t.type.startsWith('plugin:'))
        .map((t) => ({
          type: t.type,
          badge: 'PL',
          badgeBg: '#722ed1',
          title: t.name,
        })),
    [providerTypes],
  );

  const allCards = useMemo(
    () => [...PROVIDER_CARDS, ...pluginCards],
    [pluginCards],
  );

  const typeProviders = useMemo(
    () => providers.filter((p) => p.provider === providerType),
    [providers, providerType],
  );

  const effectiveProviderId = useMemo(() => {
    if (
      selectedProviderId &&
      typeProviders.some((p) => p.id === selectedProviderId)
    ) {
      return selectedProviderId;
    }
    return typeProviders[0]?.id ?? '';
  }, [selectedProviderId, typeProviders]);

  const currentTypeSpec = useMemo(
    () => providerTypes.find((t) => t.type === providerType),
    [providerTypes, providerType],
  );
  const supportsRemoteZones =
    !providerType.startsWith('plugin:') ||
    Boolean(currentTypeSpec?.capabilities.includes('zones'));

  const remoteQuery = useQuery({
    queryKey: ['remote-domains', effectiveProviderId],
    queryFn: ({ signal }) => listRemoteDomains(effectiveProviderId, signal),
    enabled: open && Boolean(effectiveProviderId) && supportsRemoteZones,
  });

  const remoteList = useMemo(() => remoteQuery.data ?? [], [remoteQuery.data]);

  const filteredList = useMemo(() => {
    const kw = keyword.trim().toLowerCase();
    if (!kw) return remoteList;
    return remoteList.filter((r) => r.domain.toLowerCase().includes(kw));
  }, [remoteList, keyword]);

  const importMutation = useMutation({
    mutationFn: async () => {
      if (!effectiveProviderId) return;
      if (!supportsRemoteZones) {
        const name = manualDomain.trim();
        if (!name) return;
        await createHostedDomain({
          providerId: effectiveProviderId,
          domain: name,
        });
        return { added: 1 };
      }
      if (selectedDomains.length === 0) return;
      const chosen = remoteList.filter((r) =>
        selectedDomains.includes(r.domain),
      );
      return batchCreateHostedDomains({
        providerId: effectiveProviderId,
        domains: chosen.map((c) => ({
          domain: c.domain,
          remoteId: c.remoteId,
          status: c.status,
          recordCount: c.recordCount,
        })),
      });
    },
    onSuccess: async (res) => {
      if (res) {
        message.success(
          bi(
            `已添加 ${res.added} 个域名，WHOIS 到期时间已自动同步`,
            `Added ${res.added} domain(s); WHOIS expiration synced automatically`,
          ),
        );
      }
      setSelectedDomains([]);
      setManualDomain('');
      await queryClient.invalidateQueries({ queryKey: ['hosted-domains'] });
      await queryClient.invalidateQueries({ queryKey: ['dns-providers'] });
      await queryClient.invalidateQueries({
        queryKey: ['remote-domains', effectiveProviderId],
      });
      onClose();
    },
  });

  const handleSelectType = (nextType: DNSProviderType) => {
    setProviderType(nextType);
    const first = providers.find((p) => p.provider === nextType);
    setSelectedProviderId(first?.id ?? '');
    setSelectedDomains([]);
    setManualDomain('');
    setKeyword('');
  };

  const handleClose = () => {
    setSelectedDomains([]);
    setManualDomain('');
    setKeyword('');
    onClose();
  };

  const columns: ColumnsType<RemoteDomainItem> = [
    {
      title: bi('域名名称', 'Domain'),
      dataIndex: 'domain',
      render: (val: string, row) => (
        <Space size={8}>
          <Typography.Text strong>{val}</Typography.Text>
          {row.imported && (
            <Tag color="default">{bi('已在系统', 'Imported')}</Tag>
          )}
        </Space>
      ),
    },
    {
      title: bi('解析记录', 'Records'),
      dataIndex: 'recordCount',
      width: 110,
      render: (val: number) => bi(`${val ?? 0} 条`, `${val ?? 0}`),
    },
    {
      title: bi('状态', 'Status'),
      dataIndex: 'status',
      width: 100,
      render: (val: string) => remoteStatusTag(val),
    },
  ];

  return (
    <Modal
      open={open}
      onCancel={handleClose}
      width={780}
      centered
      destroyOnHidden
      title={
        <Space size={10} align="center">
          <div
            style={{
              width: 34,
              height: 34,
              borderRadius: 10,
              background: token.colorPrimaryBg,
              color: token.colorPrimary,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
            }}
          >
            <Globe size={18} />
          </div>
          <div>
            <div style={{ fontWeight: 600, lineHeight: 1.3 }}>
              {bi('新增域名', 'Add Domain')}
            </div>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {bi(
                '选择服务商 → 选择凭证 → 勾选要导入系统的云端域名',
                'Select provider → Select credentials → Choose remote domains to import',
              )}
            </Typography.Text>
          </div>
        </Space>
      }
      footer={
        <Space>
          <Button onClick={handleClose}>{bi('取消', 'Cancel')}</Button>
          <Button
            type="primary"
            disabled={
              !effectiveProviderId ||
              (supportsRemoteZones
                ? selectedDomains.length === 0
                : !manualDomain.trim())
            }
            loading={importMutation.isPending}
            onClick={() => void importMutation.mutateAsync()}
          >
            {bi('确认添加', 'Add')}
            {supportsRemoteZones && selectedDomains.length > 0
              ? ` (${selectedDomains.length})`
              : ''}
          </Button>
        </Space>
      }
    >
      <Space
        direction="vertical"
        size={SPACING.md}
        style={{ width: '100%', marginTop: 4 }}
      >
        <Alert
          type="info"
          showIcon
          message={bi(
            '仅勾选的域名会被导入本系统并自动通过 WHOIS 同步到期时间，未勾选域名不会进入系统。',
            'Only checked domains will be imported and synced via WHOIS for expiration dates.',
          )}
        />

        <div>
          <Typography.Text strong style={{ display: 'block', marginBottom: 8 }}>
            <span style={{ color: token.colorError }}>*</span>{' '}
            {bi('① 选择服务商', '1. Select Provider')}
          </Typography.Text>
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
              gap: 10,
            }}
          >
            {allCards.map((card) => {
              const credCount = providers.filter(
                (p) => p.provider === card.type,
              ).length;
              const hostedCount = hostedDomains.filter(
                (d) => d.providerType === card.type,
              ).length;
              const active = providerType === card.type;
              return (
                <div
                  key={card.type}
                  role="button"
                  tabIndex={0}
                  onClick={() => handleSelectType(card.type)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      handleSelectType(card.type);
                    }
                  }}
                  style={{
                    padding: '12px 14px',
                    borderRadius: 10,
                    border: `1.5px solid ${active ? token.colorPrimary : token.colorBorderSecondary}`,
                    background: active
                      ? token.colorPrimaryBg
                      : token.colorBgContainer,
                    cursor: 'pointer',
                    display: 'flex',
                    alignItems: 'center',
                    gap: 10,
                    position: 'relative',
                    transition: 'border-color 0.15s ease',
                  }}
                >
                  <div
                    style={{
                      width: 30,
                      height: 30,
                      borderRadius: 8,
                      background: card.badgeBg,
                      color: '#fff',
                      fontWeight: 700,
                      fontSize: 12,
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      flexShrink: 0,
                    }}
                  >
                    {card.badge}
                  </div>
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div style={{ fontWeight: 600, fontSize: 13 }}>
                      {card.title}
                    </div>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {bi(
                        `${credCount} 套可用凭证 · 已纳管 ${hostedCount} 个域名`,
                        `${credCount} credential(s) · ${hostedCount} hosted`,
                      )}
                    </Typography.Text>
                  </div>
                  {active && (
                    <CheckCircle2
                      size={16}
                      color={token.colorPrimary}
                      style={{ flexShrink: 0 }}
                    />
                  )}
                </div>
              );
            })}
          </div>
        </div>

        <Flex align="center" gap={12} wrap="wrap">
          <Typography.Text strong style={{ whiteSpace: 'nowrap' }}>
            <span style={{ color: token.colorError }}>*</span>{' '}
            {bi('② 选择凭证', '2. Select Credentials')}
          </Typography.Text>
          <Select
            style={{ width: 280 }}
            value={effectiveProviderId || undefined}
            placeholder={bi(
              '暂无该服务商凭证，请先在服务商页添加',
              'No credentials for this provider; add one in DNS Providers first',
            )}
            disabled={typeProviders.length === 0}
            options={typeProviders.map((p) => ({
              value: p.id,
              label: `${p.name}${p.credentialHint ? ` (${p.credentialHint})` : ''}`,
            }))}
            onChange={(id) => {
              setSelectedProviderId(id);
              setSelectedDomains([]);
            }}
          />
          {supportsRemoteZones && (
            <Typography.Text
              type="secondary"
              style={{ fontSize: 12, whiteSpace: 'nowrap' }}
            >
              {bi(
                `共拉取 ${remoteList.length} 个云端域名 · 已选 ${selectedDomains.length} 个`,
                `${remoteList.length} remote domains · ${selectedDomains.length} selected`,
              )}
            </Typography.Text>
          )}
        </Flex>

        {supportsRemoteZones ? (
          <div>
            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={8}
              style={{ marginBottom: 8 }}
            >
              <Typography.Text strong>
                <span style={{ color: token.colorError }}>*</span>{' '}
                {bi('③ 选择要添加的域名', '3. Select Domains to Add')}
              </Typography.Text>
              <Input
                allowClear
                size="small"
                prefix={<Search size={13} />}
                placeholder={bi('搜索云端域名', 'Search remote domains')}
                style={{ width: 210 }}
                value={keyword}
                onChange={(e) => setKeyword(e.target.value)}
              />
            </Flex>

            {remoteQuery.isError && (
              <Alert
                type="error"
                showIcon
                style={{ marginBottom: 8 }}
                message={remoteQuery.error.message}
              />
            )}

            <Table<RemoteDomainItem>
              rowKey="domain"
              size="small"
              loading={remoteQuery.isFetching}
              dataSource={filteredList}
              columns={columns}
              pagination={false}
              scroll={{ y: 240 }}
              rowSelection={{
                selectedRowKeys: selectedDomains,
                onChange: (keys) => setSelectedDomains(keys as string[]),
                getCheckboxProps: (record) => ({
                  disabled: record.imported,
                }),
              }}
            />
          </div>
        ) : (
          <div>
            <Typography.Text
              strong
              style={{ display: 'block', marginBottom: 8 }}
            >
              <span style={{ color: token.colorError }}>*</span>{' '}
              {bi('③ 输入要添加的域名', '3. Enter Domain to Add')}
            </Typography.Text>
            <Input
              placeholder={bi('例如 example.com', 'e.g. example.com')}
              value={manualDomain}
              onChange={(e) => setManualDomain(e.target.value)}
            />
            <Typography.Text
              type="secondary"
              style={{ fontSize: 12, display: 'block', marginTop: 6 }}
            >
              {bi(
                '当前插件未声明云端域名列表接口，支持手动输入域名用于一键签发 SSL 证书（导入后自动同步 WHOIS 到期时间）。',
                'This plugin does not support listing remote domains. Enter a domain manually for one-click SSL issuance (WHOIS expiration will sync automatically).',
              )}
            </Typography.Text>
          </div>
        )}
      </Space>
    </Modal>
  );
}
