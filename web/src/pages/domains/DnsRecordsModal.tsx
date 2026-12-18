import { useMemo, useState } from 'react';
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
  { value: 'default', label: '默认' },
  { value: 'telecom', label: '电信' },
  { value: 'unicom', label: '联通' },
  { value: 'mobile', label: '移动' },
  { value: 'edu', label: '教育网' },
  { value: 'oversea', label: '境外' },
];

const DNSPOD_LINES = [
  { value: '默认', label: '默认' },
  { value: '电信', label: '电信' },
  { value: '联通', label: '联通' },
  { value: '移动', label: '移动' },
  { value: '教育网', label: '教育网' },
  { value: '境外', label: '境外' },
];

const CF_TTL_OPTIONS = [
  { value: 1, label: '自动' },
  { value: 60, label: '1 分钟 (60)' },
  { value: 120, label: '2 分钟 (120)' },
  { value: 300, label: '5 分钟 (300)' },
  { value: 600, label: '10 分钟 (600)' },
  { value: 1800, label: '30 分钟 (1800)' },
  { value: 3600, label: '1 小时 (3600)' },
  { value: 86400, label: '1 天 (86400)' },
];

const STD_TTL_OPTIONS = [
  { value: 600, label: '10 分钟 (600)' },
  { value: 60, label: '1 分钟 (60)' },
  { value: 120, label: '2 分钟 (120)' },
  { value: 300, label: '5 分钟 (300)' },
  { value: 1800, label: '30 分钟 (1800)' },
  { value: 3600, label: '1 小时 (3600)' },
  { value: 86400, label: '1 天 (86400)' },
];

type DraftRecord = {
  host: string;
  type: string;
  line: string;
  proxied: boolean;
  value: string;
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
      return { text: '阿里云', color: 'blue' };
    case 'dnspod':
    case 'tencentcloud':
      return { text: '腾讯云', color: 'geekblue' };
    case 'huaweicloud':
      return { text: '华为云', color: 'red' };
    case 'volcengine':
      return { text: '火山引擎', color: 'cyan' };
    case 'baiduyun':
      return { text: '百度云', color: 'blue' };
    default:
      return { text: name || type.replace(/^plugin:/, ''), color: 'purple' };
  }
}

function lineLabel(providerType: DNSProviderType, line?: string): string {
  if (!line) return '默认';
  if (providerType === 'aliyun') {
    const found = ALIYUN_LINES.find((o) => o.value === line);
    return found ? found.label : line;
  }
  return line;
}

function formatTTL(providerType: DNSProviderType, ttl: number): string {
  if (providerType === 'cloudflare' && ttl === 1) return '自动';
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
        throw new Error('请填写记录值');
      }
      const payload = {
        host,
        type: draft.type,
        line: supportsLine ? draft.line : undefined,
        proxied:
          isCloudflare && canProxyType(draft.type) ? draft.proxied : false,
        value,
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
        editingId === NEW_ROW_ID ? '解析记录已添加' : '解析记录已更新',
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
      message.success('解析记录已同步');
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (recordId: string) => {
      if (!domain) return;
      await deleteDNSRecord(domain.id, recordId);
    },
    onSuccess: async () => {
      message.success('解析记录已删除');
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
      message.success('记录状态已更新');
      await invalidateAll();
    },
  });

  const startCreate = () => {
    if (editingId === NEW_ROW_ID) return;
    setEditingId(NEW_ROW_ID);
    setDraft(defaultDraft(providerType));
  };

  const startEdit = (record: DNSRecord) => {
    setEditingId(record.id);
    setDraft({
      host: record.host,
      type: record.type,
      line: record.line || (providerType === 'aliyun' ? 'default' : '默认'),
      proxied: record.proxied,
      value: record.value,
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
    const kw = keyword.trim().toLowerCase();
    const filtered = raw.filter((r) => {
      if (typeFilter !== 'all' && r.type !== typeFilter) return false;
      if (!kw) return true;
      return (
        r.host.toLowerCase().includes(kw) ||
        r.value.toLowerCase().includes(kw) ||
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
  }, [recordsQuery.data?.records, keyword, typeFilter, editingId, draft]);

  const columns: ColumnsType<DNSRecord> = [
    {
      title: '主机记录',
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
      title: '记录类型',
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
            title: '线路类型',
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
            title: '代理',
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
                  已代理
                </Tag>
              ) : (
                <Tag style={{ marginInlineEnd: 0 }}>仅 DNS</Tag>
              );
            },
          },
        ]
      : []),
    {
      title: '记录值',
      dataIndex: 'value',
      width: 280,
      render: (val: string, record) => {
        if (editingId === record.id && draft) {
          return (
            <Input
              size="small"
              placeholder="IP 地址、域名或文本内容"
              value={draft.value}
              onChange={(e) => setDraft({ ...draft, value: e.target.value })}
            />
          );
        }
        return (
          <Typography.Text copyable style={{ wordBreak: 'break-all' }}>
            {val}
          </Typography.Text>
        );
      },
    },
    {
      title: 'MX 优先级',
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
              onChange={(v) => setDraft({ ...draft, mx: Number(v) || 10 })}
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
      title: '备注',
      dataIndex: 'remark',
      width: 150,
      ellipsis: true,
      render: (val: string, record) => {
        if (editingId === record.id && draft) {
          return (
            <Input
              size="small"
              placeholder="可选备注"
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
      title: '状态',
      dataIndex: 'status',
      width: 84,
      align: 'center',
      render: (val: string, record) => {
        const enabled = val !== 'disabled';
        if (record.id === NEW_ROW_ID) {
          return (
            <Tag color="success" style={{ marginInlineEnd: 0 }}>
              启用
            </Tag>
          );
        }
        if (supportsStatusToggle) {
          const busy =
            statusMutation.isPending &&
            statusMutation.variables?.recordId === record.id;
          return (
            <Tooltip title={enabled ? '点击停用' : '点击启用'}>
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
                {enabled ? '启用' : '停用'}
              </Tag>
            </Tooltip>
          );
        }
        return (
          <Tag
            color={enabled ? 'success' : 'default'}
            style={{ marginInlineEnd: 0 }}
          >
            {enabled ? '启用' : '停用'}
          </Tag>
        );
      },
    },
    {
      title: '更新时间',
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
      title: '操作',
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
                保存
              </Button>
              <Button
                type="link"
                size="small"
                disabled={saveMutation.isPending}
                onClick={cancelEdit}
              >
                取消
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
              编辑
            </Button>
            <Popconfirm
              title="确定删除该解析记录？"
              description={`${record.host} (${record.type}) → ${record.value}`}
              okText="删除"
              cancelText="取消"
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
                删除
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
            <span>域名解析</span>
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
          message="当前插件仅声明了 ACME DNS-01 自动验证能力，未实现解析记录列表与编辑接口；你仍可在域名列表直接一键申请 SSL 证书。"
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
            新增解析记录
          </Button>
          <Button
            icon={<RotateCw size={14} />}
            loading={syncMutation.isPending}
            onClick={() => syncMutation.mutate()}
          >
            同步解析记录
          </Button>
        </Space>
        <Space wrap>
          <Select
            style={{ width: 120 }}
            value={typeFilter}
            onChange={setTypeFilter}
            options={[
              { value: 'all', label: '全部类型' },
              ...RECORD_TYPES.map((t) => ({ value: t, label: t })),
            ]}
          />
          <Input
            allowClear
            prefix={<Search size={14} />}
            placeholder="搜索主机记录、记录值、备注"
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
            showTotal: (total) => `共 ${total} 条记录`,
          }}
        />
      </div>
    </Modal>
  );
}
