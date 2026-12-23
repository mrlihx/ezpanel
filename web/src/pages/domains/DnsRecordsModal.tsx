import { useMemo, useState } from 'react';
import { bi } from '../../i18n';
import {
  Alert,
  App,
  Button,
  Flex,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus, RotateCw, Search } from 'lucide-react';
import {
  createDNSRecord,
  deleteDNSRecord,
  listDNSRecords,
  setDNSRecordStatus,
  syncDNSRecords,
  updateDNSRecord,
  type DNSProviderType,
  type DNSRecord,
  type HostedDomain,
} from '../../api/domain';
import { formatTime } from '../../utils/format';

const NEW_ROW_ID = '__new_dns_record__';

const RECORD_TYPES = [
  'A',
  'AAAA',
  'CNAME',
  'TXT',
  'MX',
  'NS',
  'SRV',
  'CAA',
] as const;

const ALIYUN_LINES = [
  { value: 'default', label: bi('默认', 'Default') },
  { value: 'telecom', label: bi('电信', 'China Telecom') },
  { value: 'unicom', label: bi('联通', 'China Unicom') },
  { value: 'mobile', label: bi('移动', 'China Mobile') },
  { value: 'edu', label: bi('教育网', 'CERNET') },
  { value: 'oversea', label: bi('境外', 'Overseas') },
];

const DNSPOD_LINES = [
  { value: '默认', label: bi('默认', 'Default') },
  { value: '电信', label: bi('电信', 'China Telecom') },
  { value: '联通', label: bi('联通', 'China Unicom') },
  { value: '移动', label: bi('移动', 'China Mobile') },
  { value: '教育网', label: bi('教育网', 'CERNET') },
  { value: '境外', label: bi('境外', 'Overseas') },
];

const CF_TTL_OPTIONS = [
  { value: 1, label: bi('自动', 'Auto') },
  { value: 60, label: bi('1 分钟 (60)', '1 min (60)') },
  { value: 120, label: bi('2 分钟 (120)', '2 min (120)') },
  { value: 300, label: bi('5 分钟 (300)', '5 min (300)') },
  { value: 600, label: bi('10 分钟 (600)', '10 min (600)') },
  { value: 1800, label: bi('30 分钟 (1800)', '30 min (1800)') },
  { value: 3600, label: bi('1 小时 (3600)', '1 hr (3600)') },
  { value: 86400, label: bi('1 天 (86400)', '1 day (86400)') },
];

const STD_TTL_OPTIONS = [
  { value: 600, label: bi('10 分钟 (600)', '10 min (600)') },
  { value: 60, label: bi('1 分钟 (60)', '1 min (60)') },
  { value: 120, label: bi('2 分钟 (120)', '2 min (120)') },
  { value: 300, label: bi('5 分钟 (300)', '5 min (300)') },
  { value: 1800, label: bi('30 分钟 (1800)', '30 min (1800)') },
  { value: 3600, label: bi('1 小时 (3600)', '1 hr (3600)') },
  { value: 86400, label: bi('1 天 (86400)', '1 day (86400)') },
];

type DraftRecord = {
  host: string;
  type: string;
  line: string;
  proxied: boolean;
  value: string;
  previousValues?: string[];
  mx: number;
  ttl: number;
  remark: string;
  status: string;
};

function providerLabel(
  type: DNSProviderType,
  name?: string,
): {
  text: string;
  color: string;
} {
  switch (type) {
    case 'cloudflare':
      return { text: 'Cloudflare', color: 'orange' };
    case 'aliyun':
      return { text: bi('阿里云', 'Alibaba Cloud'), color: 'blue' };
    case 'dnspod':
    case 'tencentcloud':
      return { text: bi('腾讯云', 'Tencent Cloud'), color: 'geekblue' };
    case 'huaweicloud':
      return { text: bi('华为云', 'Huawei Cloud'), color: 'red' };
    case 'volcengine':
      return { text: bi('火山引擎', 'Volcengine'), color: 'cyan' };
    case 'baiduyun':
      return { text: bi('百度云', 'Baidu Cloud'), color: 'blue' };
    default:
      return { text: name || type.replace(/^plugin:/, ''), color: 'purple' };
  }
}

function lineLabel(providerType: DNSProviderType, line?: string): string {
  if (!line) return bi('默认', 'Default');
  if (providerType === 'aliyun') {
    const found = ALIYUN_LINES.find((o) => o.value === line);
    return found ? found.label : line;
  }
  const found = DNSPOD_LINES.find((o) => o.value === line);
  return found ? found.label : line;
}

function formatTTL(providerType: DNSProviderType, ttl: number): string {
  if (providerType === 'cloudflare' && ttl === 1) return bi('自动', 'Auto');
  return `${ttl}s`;
}

function canProxyType(type: string): boolean {
  return type === 'A' || type === 'AAAA' || type === 'CNAME';
}

function defaultDraft(providerType: DNSProviderType): DraftRecord {
  return {
    host: '',
    type: 'A',
    line: providerType === 'aliyun' ? 'default' : '默认',
    proxied: false,
    value: '',
    mx: 10,
    ttl: providerType === 'cloudflare' ? 1 : 600,
    remark: '',
    status: 'enabled',
  };
}

export default function DnsRecordsModal({
  domain,
  onClose,
}: {
  domain: HostedDomain | null;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [keyword, setKeyword] = useState('');
  const [typeFilter, setTypeFilter] = useState<string>('all');
  const [editingId, setEditingId] = useState<string | null>(null);
  const [draft, setDraft] = useState<DraftRecord | null>(null);

  const recordsQuery = useQuery({
    queryKey: ['domain-records', domain?.id],
    queryFn: ({ signal }) => listDNSRecords(domain!.id, signal),
    enabled: Boolean(domain),
  });

  const providerType: DNSProviderType =
    recordsQuery.data?.providerType ?? domain?.providerType ?? 'cloudflare';
  const capabilities = useMemo(
    () => recordsQuery.data?.capabilities ?? domain?.capabilities ?? [],
    [recordsQuery.data?.capabilities, domain?.capabilities],
  );
  const isCloudflare = providerType === 'cloudflare';
  const isHuawei = providerType === 'huaweicloud';
  const isPlugin = providerType.startsWith('plugin:');
  const supportsLine =
    providerType === 'aliyun' ||
    providerType === 'dnspod' ||
    providerType === 'tencentcloud' ||
    providerType === 'huaweicloud' ||
    providerType === 'volcengine' ||
    providerType === 'baiduyun' ||
    capabilities.includes('line');
  const supportsProxy = isCloudflare || capabilities.includes('proxy');
  const supportsStatusToggle =
    providerType === 'aliyun' ||
    providerType === 'dnspod' ||
    providerType === 'tencentcloud' ||
    providerType === 'huaweicloud' ||
    providerType === 'volcengine' ||
    providerType === 'baiduyun' ||
    capabilities.includes('status');
  const supportsRecords = !isPlugin || capabilities.includes('records');
  const lineOptions = providerType === 'aliyun' ? ALIYUN_LINES : DNSPOD_LINES;
  const ttlOptions = isCloudflare ? CF_TTL_OPTIONS : STD_TTL_OPTIONS;

  const invalidateAll = async () => {
    await queryClient.invalidateQueries({
      queryKey: ['domain-records', domain?.id],
    });
    await queryClient.invalidateQueries({ queryKey: ['hosted-domains'] });
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      if (!domain || !draft || !editingId) return;
      const host = draft.host.trim() || '@';
      const value = draft.value.trim();
      if (!value) {
        throw new Error(bi('请填写记录值', 'Please enter a record value'));
      }
      const payload = {
        host,
        type: draft.type,
        line: supportsLine ? draft.line : undefined,
        proxied:
          isCloudflare && canProxyType(draft.type) ? draft.proxied : false,
        value,
        values: isHuawei
          ? value
              .split(/\r?\n/)
              .map((line) => line.trim())
              .filter(Boolean)
          : undefined,
        previousValues: draft.previousValues,
        mx: draft.type === 'MX' ? draft.mx || 10 : 0,
        ttl: draft.ttl,
        remark: draft.remark.trim(),
        status: draft.status,
      };
      if (editingId === NEW_ROW_ID) {
        await createDNSRecord(domain.id, payload);
      } else {
        await updateDNSRecord(domain.id, editingId, payload);
      }
    },
    onSuccess: async () => {
      message.success(
        editingId === NEW_ROW_ID
          ? bi('解析记录已添加', 'DNS record added')
          : bi('解析记录已更新', 'DNS record updated'),
      );
      setEditingId(null);
      setDraft(null);
      await invalidateAll();
    },
  });

  const syncMutation = useMutation({
    mutationFn: async () => {
      if (!domain) return null;
      return syncDNSRecords(domain.id);
    },
    onSuccess: async (data) => {
      if (domain && data) {
        queryClient.setQueryData(['domain-records', domain.id], data);
      }
      await queryClient.invalidateQueries({ queryKey: ['hosted-domains'] });
      message.success(bi('解析记录已同步', 'DNS records synced'));
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (recordId: string) => {
      if (!domain) return;
      await deleteDNSRecord(domain.id, recordId);
    },
    onSuccess: async () => {
      message.success(bi('解析记录已删除', 'DNS record deleted'));
      await invalidateAll();
    },
  });

  const statusMutation = useMutation({
    mutationFn: async ({
      recordId,
      enabled,
    }: {
      recordId: string;
      enabled: boolean;
    }) => {
      if (!domain) return;
      await setDNSRecordStatus(domain.id, recordId, enabled);
    },
    onSuccess: async () => {
      message.success(bi('记录状态已更新', 'Record status updated'));
      await invalidateAll();
    },
  });

  const startCreate = () => {
    if (editingId === NEW_ROW_ID) return;
    setEditingId(NEW_ROW_ID);
    setDraft(defaultDraft(providerType));
  };

  const startEdit = (record: DNSRecord) => {
    if (isHuawei && !record.values?.length) {
      message.warning(
        bi(
          '请先同步解析记录，再编辑记录集',
          'Sync DNS records before editing this record set',
        ),
      );
      return;
    }
    setEditingId(record.id);
    setDraft({
      host: record.host,
      type: record.type,
      line: record.line || (providerType === 'aliyun' ? 'default' : '默认'),
      proxied: record.proxied,
      value: isHuawei
        ? (record.values ?? [record.value]).join('\n')
        : record.value,
      previousValues: isHuawei ? record.values : undefined,
      mx: record.mx || 10,
      ttl: record.ttl || (isCloudflare ? 1 : 600),
      remark: record.remark || '',
      status: record.status || 'enabled',
    });
  };

  const cancelEdit = () => {
    setEditingId(null);
    setDraft(null);
  };

  const handleClose = () => {
    setEditingId(null);
    setDraft(null);
    setKeyword('');
    setTypeFilter('all');
    onClose();
  };

  const dataSource = useMemo(() => {
    const raw = recordsQuery.data?.records ?? [];
    const apexDomain = (domain?.domain ?? '')
      .trim()
      .toLowerCase()
      .replace(/\.$/, '');
    const kw = keyword.trim().toLowerCase();
    const filtered = raw.filter((r) => {
      const upperType = r.type.toUpperCase();
      const normalizedHost = r.host.trim().toLowerCase().replace(/\.$/, '');
      const isApex =
        normalizedHost === '' ||
        normalizedHost === '@' ||
        (apexDomain !== '' && normalizedHost === apexDomain);
      if ((upperType === 'NS' || upperType === 'SOA') && isApex) {
        return false;
      }
      if (typeFilter !== 'all' && r.type !== typeFilter) return false;
      if (!kw) return true;
      return (
        r.host.toLowerCase().includes(kw) ||
        (r.values ?? [r.value]).some((value) =>
          value.toLowerCase().includes(kw),
        ) ||
        (r.remark ?? '').toLowerCase().includes(kw) ||
        r.type.toLowerCase().includes(kw)
      );
    });
    if (editingId === NEW_ROW_ID && draft) {
      const newRow: DNSRecord = {
        id: NEW_ROW_ID,
        host: draft.host,
        type: draft.type,
        line: draft.line,
        proxied: draft.proxied,
        value: draft.value,
        mx: draft.mx,
        ttl: draft.ttl,
        remark: draft.remark,
        status: 'enabled',
        updatedAt: '',
      };
      return [newRow, ...filtered];
    }
    return filtered;
  }, [
    recordsQuery.data?.records,
    domain?.domain,
    keyword,
    typeFilter,
    editingId,
    draft,
  ]);

  const columns: ColumnsType<DNSRecord> = [
    {
      title: bi('主机记录', 'Host'),
      dataIndex: 'host',
      width: 150,
      render: (val: string, record) => {
        if (editingId === record.id && draft) {
          return (
            <Input
              size="small"
              autoFocus={record.id === NEW_ROW_ID}
              placeholder="@ / www / *"
              value={draft.host}
              onChange={(e) => setDraft({ ...draft, host: e.target.value })}
            />
          );
        }
        return (
          <Typography.Text code style={{ fontSize: 12 }}>
            {val || '@'}
          </Typography.Text>
        );
      },
    },
    {
      title: bi('记录类型', 'Type'),
      dataIndex: 'type',
      width: 108,
      render: (val: string, record) => {
        if (editingId === record.id && draft) {
          return (
            <Select
              size="small"
              style={{ width: '100%' }}
              value={draft.type}
              options={RECORD_TYPES.map((t) => ({ value: t, label: t }))}
              onChange={(nextType) =>
                setDraft({
                  ...draft,
                  type: nextType,
                  proxied: canProxyType(nextType) ? draft.proxied : false,
                })
              }
            />
          );
        }
        return <Tag>{val}</Tag>;
      },
    },
    ...(supportsLine
      ? [
          {
            title: bi('线路类型', 'Line'),
            dataIndex: 'line',
            width: 112,
            render: (val: string | undefined, record: DNSRecord) => {
              if (editingId === record.id && draft) {
                const opts = lineOptions.some((o) => o.value === draft.line)
                  ? lineOptions
                  : [...lineOptions, { value: draft.line, label: draft.line }];
                return (
                  <Select
                    size="small"
                    style={{ width: '100%' }}
                    value={draft.line}
                    options={opts}
                    onChange={(line) => setDraft({ ...draft, line })}
                  />
                );
              }
              return lineLabel(providerType, val);
            },
          },
        ]
      : []),
    ...(supportsProxy
      ? [
          {
            title: bi('代理', 'Proxy'),
            dataIndex: 'proxied',
            width: 82,
            align: 'center' as const,
            render: (val: boolean, record: DNSRecord) => {
              if (editingId === record.id && draft) {
                const allowed = canProxyType(draft.type);
                return (
                  <Switch
                    size="small"
                    disabled={!allowed}
                    checked={allowed && draft.proxied}
                    onChange={(proxied) =>
                      setDraft({
                        ...draft,
                        proxied,
                        ttl: proxied ? 1 : draft.ttl,
                      })
                    }
                  />
                );
              }
              if (!canProxyType(record.type)) {
                return <Typography.Text type="secondary">-</Typography.Text>;
              }
              return val ? (
                <Tag color="orange" style={{ marginInlineEnd: 0 }}>
                  {bi('已代理', 'Proxied')}
                </Tag>
              ) : (
                <Tag style={{ marginInlineEnd: 0 }}>
                  {bi('仅 DNS', 'DNS Only')}
                </Tag>
              );
            },
          },
        ]
      : []),
    {
      title: bi('记录值', 'Value'),
      dataIndex: 'value',
      width: 280,
      render: (val: string, record) => {
        if (editingId === record.id && draft) {
          if (isHuawei) {
            return (
              <Input.TextArea
                size="small"
                autoSize={{ minRows: 1, maxRows: 5 }}
                placeholder={
                  draft.type === 'MX'
                    ? bi(
                        '每行填写优先级和邮件服务器，例如 10 mail.example.com',
                        'Enter priority and mail server per line, e.g. 10 mail.example.com',
                      )
                    : bi('每行一个记录值', 'One record value per line')
                }
                value={draft.value}
                onChange={(e) => setDraft({ ...draft, value: e.target.value })}
              />
            );
          }
          return (
            <Input
              size="small"
              placeholder={bi(
                'IP 地址、域名或文本内容',
                'IP address, domain, or text',
              )}
              value={draft.value}
              onChange={(e) => setDraft({ ...draft, value: e.target.value })}
            />
          );
        }
        return (
          <Typography.Text
            copyable
            style={{ wordBreak: 'break-all', whiteSpace: 'pre-wrap' }}
          >
            {record.values?.join('\n') ?? val}
          </Typography.Text>
        );
      },
    },
    ...(!isHuawei
      ? ([
          {
            title: bi('MX 优先级', 'MX Priority'),
            dataIndex: 'mx',
            width: 96,
            align: 'center',
            render: (val: number, record) => {
              if (editingId === record.id && draft) {
                if (draft.type !== 'MX') {
                  return <Typography.Text type="secondary">-</Typography.Text>;
                }
                return (
                  <InputNumber
                    size="small"
                    min={1}
                    max={65535}
                    style={{ width: '100%' }}
                    value={draft.mx}
                    onChange={(v) =>
                      setDraft({ ...draft, mx: Number(v) || 10 })
                    }
                  />
                );
              }
              return record.type === 'MX' ? (
                val
              ) : (
                <Typography.Text type="secondary">-</Typography.Text>
              );
            },
          },
        ] satisfies ColumnsType<DNSRecord>)
      : []),
    {
      title: 'TTL',
      dataIndex: 'ttl',
      width: 124,
      render: (val: number, record) => {
        if (editingId === record.id && draft) {
          const opts = ttlOptions.some((o) => o.value === draft.ttl)
            ? ttlOptions
            : [...ttlOptions, { value: draft.ttl, label: `${draft.ttl}s` }];
          return (
            <Select
              size="small"
              style={{ width: '100%' }}
              disabled={isCloudflare && draft.proxied}
              value={isCloudflare && draft.proxied ? 1 : draft.ttl}
              options={opts}
              onChange={(ttl) => setDraft({ ...draft, ttl })}
            />
          );
        }
        return formatTTL(providerType, val);
      },
    },
    {
      title: bi('备注', 'Remark'),
      dataIndex: 'remark',
      width: 150,
      ellipsis: true,
      render: (val: string, record) => {
        if (editingId === record.id && draft) {
          return (
            <Input
              size="small"
              placeholder={bi('可选备注', 'Optional remark')}
              value={draft.remark}
              onChange={(e) => setDraft({ ...draft, remark: e.target.value })}
            />
          );
        }
        return val ? (
          <Typography.Text ellipsis={{ tooltip: val }}>{val}</Typography.Text>
        ) : (
          <Typography.Text type="secondary">-</Typography.Text>
        );
      },
    },
    {
      title: bi('状态', 'Status'),
      dataIndex: 'status',
      width: 84,
      align: 'center',
      render: (val: string, record) => {
        const enabled = val !== 'disabled';
        if (record.id === NEW_ROW_ID) {
          return (
            <Tag color="success" style={{ marginInlineEnd: 0 }}>
              {bi('启用', 'Enabled')}
            </Tag>
          );
        }
        if (supportsStatusToggle) {
          const busy =
            statusMutation.isPending &&
            statusMutation.variables?.recordId === record.id;
          return (
            <Tooltip
              title={
                enabled
                  ? bi('点击停用', 'Click to disable')
                  : bi('点击启用', 'Click to enable')
              }
            >
              <Tag
                color={enabled ? 'success' : 'default'}
                style={{
                  marginInlineEnd: 0,
                  cursor: busy ? 'wait' : 'pointer',
                  userSelect: 'none',
                  opacity: busy ? 0.6 : 1,
                }}
                onClick={() => {
                  if (!busy) {
                    statusMutation.mutate({
                      recordId: record.id,
                      enabled: !enabled,
                    });
                  }
                }}
              >
                {enabled ? bi('启用', 'Enabled') : bi('停用', 'Disabled')}
              </Tag>
            </Tooltip>
          );
        }
        return (
          <Tag
            color={enabled ? 'success' : 'default'}
            style={{ marginInlineEnd: 0 }}
          >
            {enabled ? bi('启用', 'Enabled') : bi('停用', 'Disabled')}
          </Tag>
        );
      },
    },
    {
      title: bi('更新时间', 'Updated At'),
      dataIndex: 'updatedAt',
      width: 162,
      render: (val: string) =>
        val ? (
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {formatTime(val)}
          </Typography.Text>
        ) : (
          <Typography.Text type="secondary">-</Typography.Text>
        ),
    },
    {
      title: bi('操作', 'Actions'),
      key: 'actions',
      width: 132,
      fixed: 'right',
      render: (_, record) => {
        if (editingId === record.id) {
          return (
            <Space size={4}>
              <Button
                type="link"
                size="small"
                loading={saveMutation.isPending}
                onClick={() => void saveMutation.mutateAsync()}
              >
                {bi('保存', 'Save')}
              </Button>
              <Button
                type="link"
                size="small"
                disabled={saveMutation.isPending}
                onClick={cancelEdit}
              >
                {bi('取消', 'Cancel')}
              </Button>
            </Space>
          );
        }
        return (
          <Space size={4}>
            <Button
              type="link"
              size="small"
              disabled={editingId !== null}
              onClick={() => startEdit(record)}
            >
              {bi('编辑', 'Edit')}
            </Button>
            <Popconfirm
              title={bi('确定删除该解析记录？', 'Delete this DNS record?')}
              description={`${record.host} (${record.type}) → ${record.value}`}
              okText={bi('删除', 'Delete')}
              cancelText={bi('取消', 'Cancel')}
              okButtonProps={{ danger: true }}
              onConfirm={() => deleteMutation.mutateAsync(record.id)}
            >
              <Button
                type="link"
                size="small"
                danger
                disabled={editingId !== null}
                loading={
                  deleteMutation.isPending &&
                  deleteMutation.variables === record.id
                }
              >
                {bi('删除', 'Delete')}
              </Button>
            </Popconfirm>
          </Space>
        );
      },
    },
  ];

  const badge = providerLabel(providerType, domain?.providerName);

  return (
    <Modal
      open={Boolean(domain)}
      onCancel={handleClose}
      maskClosable={false}
      keyboard={false}
      footer={null}
      width="92vw"
      style={{ top: '4vh', maxWidth: '96vw' }}
      styles={{
        body: {
          height: '82dvh',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        },
      }}
      destroyOnHidden
      title={
        domain && (
          <Space size="small" wrap>
            <span>{bi('域名解析', 'DNS Records')}</span>
            <Typography.Text code>{domain.domain}</Typography.Text>
            <Tag color={badge.color}>{badge.text}</Tag>
            {domain.providerName && (
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {domain.providerName}
              </Typography.Text>
            )}
          </Space>
        )
      }
    >
      {!supportsRecords && (
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 12 }}
          message={bi(
            '当前插件仅声明了 ACME DNS-01 自动验证能力，未实现解析记录列表与编辑接口；你仍可在域名列表直接一键申请 SSL 证书。',
            'This plugin only supports ACME DNS-01 automatic validation and does not implement DNS record listing or editing. You can still issue SSL certificates directly from the domain list.',
          )}
        />
      )}

      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={8}
        style={{ marginBottom: 12 }}
      >
        <Space wrap>
          <Button
            type="primary"
            icon={<Plus size={14} />}
            disabled={!supportsRecords || editingId === NEW_ROW_ID}
            onClick={startCreate}
          >
            {bi('新增解析记录', 'Add Record')}
          </Button>
          <Button
            icon={<RotateCw size={14} />}
            loading={syncMutation.isPending}
            onClick={() => syncMutation.mutate()}
          >
            {bi('同步解析记录', 'Sync Records')}
          </Button>
        </Space>
        <Space wrap>
          <Select
            style={{ width: 120 }}
            value={typeFilter}
            onChange={setTypeFilter}
            options={[
              { value: 'all', label: bi('全部类型', 'All Types') },
              ...RECORD_TYPES.map((t) => ({ value: t, label: t })),
            ]}
          />
          <Input
            allowClear
            prefix={<Search size={14} />}
            placeholder={bi(
              '搜索主机记录、记录值、备注',
              'Search host, value, or remark',
            )}
            style={{ width: 240 }}
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
          />
        </Space>
      </Flex>

      <div style={{ flex: 1, minHeight: 0 }}>
        <Table<DNSRecord>
          rowKey="id"
          size="small"
          loading={recordsQuery.isLoading}
          dataSource={dataSource}
          columns={columns}
          scroll={{ x: 1180, y: 'calc(82dvh - 150px)' }}
          pagination={{
            defaultPageSize: 20,
            showSizeChanger: true,
            showTotal: (total) => bi(`共 ${total} 条记录`, `${total} records`),
          }}
        />
      </div>
    </Modal>
  );
}
