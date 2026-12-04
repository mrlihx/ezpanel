import { removeCachedRows } from '../../utils/removeCachedRows';
import { useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Checkbox,
  Drawer,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  theme,
  type TableColumnsType,
} from 'antd';
import {
  CopyOutlined,
  DeleteOutlined,
  DownloadOutlined,
  EditOutlined,
  EyeOutlined,
  FileTextOutlined,
  LinkOutlined,
  PlayCircleOutlined,
  PlusOutlined,
  PoweroffOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import {
  clearMcpLogs,
  createMcpCredential,
  deleteMcpCredential,
  getMcpCredentialSecret,
  getMcpStatus,
  listMcpCredentials,
  listMcpLogs,
  setMcpService,
  toggleMcpCredentialStatus,
  updateMcpCredential,
  type McpCredential,
  type McpLogItem,
  type McpToolPermissions,
} from '../../api/mcp';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import { saveBlob } from '../../utils/download';
import { formatTime } from '../../utils/format';
import {
  buildMcpClientGuide,
  MCP_CLIENTS,
  type McpClientKind,
} from './mcpClientGuide';

type Props = {
  publicUrl?: string;
};

const PERM_OPTIONS: Array<{
  key: Exclude<keyof McpToolPermissions, 'fileRoots'>;
  label: string;
  danger?: boolean;
}> = [
  { key: 'allowSystemRead', label: '系统监控' },
  { key: 'allowWebsiteRead', label: '网站查看' },
  { key: 'allowDockerRead', label: 'Docker 查看' },
  { key: 'allowDockerManage', label: 'Docker 控制', danger: true },
  { key: 'allowFileRead', label: '文件只读', danger: true },
  { key: 'allowWafRead', label: 'WAF 查看' },
  { key: 'allowServiceRead', label: '服务查看' },
  { key: 'allowServiceManage', label: '服务重启', danger: true },
  { key: 'allowCronRead', label: '计划任务' },
];

const DEFAULT_PERMS: McpToolPermissions = {
  allowSystemRead: true,
  allowWebsiteRead: true,
  allowDockerRead: true,
  allowDockerManage: false,
  allowFileRead: false,
  allowWafRead: true,
  allowServiceRead: true,
  allowServiceManage: false,
  allowCronRead: true,
};

const EXPIRE_OPTIONS = [
  { value: 0, label: '永久有效' },
  { value: 7, label: '7 天' },
  { value: 30, label: '30 天' },
  { value: 90, label: '90 天' },
  { value: 365, label: '365 天' },
];

const CLIENT_OPTIONS = Object.entries(MCP_CLIENTS).map(([value, [label]]) => ({
  value,
  label,
}));

async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fallback below
  }
  try {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.left = '-9999px';
    area.style.top = '-9999px';
    document.body.appendChild(area);
    area.focus();
    area.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(area);
    return ok;
  } catch {
    return false;
  }
}

function permsToKeys(p: McpToolPermissions): string[] {
  return PERM_OPTIONS.filter((opt) => p[opt.key]).map((opt) => opt.key);
}

function keysToPerms(keys: string[]): McpToolPermissions {
  const set = new Set(keys);
  return {
    allowSystemRead: set.has('allowSystemRead'),
    allowWebsiteRead: set.has('allowWebsiteRead'),
    allowDockerRead: set.has('allowDockerRead'),
    allowDockerManage: set.has('allowDockerManage'),
    allowFileRead: set.has('allowFileRead'),
    allowWafRead: set.has('allowWafRead'),
    allowServiceRead: set.has('allowServiceRead'),
    allowServiceManage: set.has('allowServiceManage'),
    allowCronRead: set.has('allowCronRead'),
  };
}

export default function McpPanel({ publicUrl }: Props) {
  const { message } = App.useApp();
  const { token: antToken } = theme.useToken();
  const queryClient = useQueryClient();

  const statusQuery = useQuery({
    queryKey: ['mcp-status'],
    queryFn: getMcpStatus,
  });
  const credsQuery = useQuery({
    queryKey: ['mcp-credentials'],
    queryFn: listMcpCredentials,
  });

  const [serviceBusy, setServiceBusy] = useState(false);
  const [portDraft, setPortDraft] = useState<number | null>();
  const [connectOpen, setConnectOpen] = useState(false);
  const [clientKind, setClientKind] = useState<McpClientKind>('cursor');
  const [selectedCredId, setSelectedCredId] = useState<string>();
  const [secretResult, setSecretResult] = useState<{
    id: string;
    token: string;
  }>();

  useEffect(() => {
    if (!connectOpen || !selectedCredId) return;
    const controller = new AbortController();
    void getMcpCredentialSecret(selectedCredId, controller.signal).then(
      ({ token }) => {
        if (!controller.signal.aborted)
          setSecretResult({ id: selectedCredId, token });
      },
      () => {
        if (!controller.signal.aborted)
          setSecretResult({ id: selectedCredId, token: '' });
      },
    );
    return () => controller.abort();
  }, [connectOpen, selectedCredId]);

  const [logsScope, setLogsScope] = useState<Pick<
    McpCredential,
    'id' | 'name'
  > | null>();
  const [logsPage, setLogsPage] = useState(1);
  const logsQuery = useQuery({
    queryKey: ['mcp-logs', logsScope?.id, logsPage],
    queryFn: ({ signal }) => listMcpLogs(logsPage, 20, logsScope?.id, signal),
    enabled: logsScope !== undefined,
  });

  const [credModalOpen, setCredModalOpen] = useState(false);
  const [editingCred, setEditingCred] = useState<McpCredential | null>(null);
  const [credSaving, setCredSaving] = useState(false);
  const [createdToken, setCreatedToken] = useState<{
    name: string;
    token: string;
  } | null>(null);
  const [credForm] = Form.useForm<{
    name: string;
    expireDays: number;
    permKeys: string[];
    fileRoots?: string;
  }>();

  const fileReadEnabled = Form.useWatch('permKeys', credForm)?.includes(
    'allowFileRead',
  );
  const status = statusQuery.data;
  const credentials = useMemo(
    () => credsQuery.data?.list ?? [],
    [credsQuery.data?.list],
  );

  const endpointUrl = useMemo(() => {
    if (!status) return '';
    const url = new URL(window.location.origin);
    if (publicUrl) url.hostname = new URL(publicUrl, url).hostname;
    url.protocol = `${status.scheme}:`;
    url.port = String(status.port);
    return new URL(status.endpoint, url).href;
  }, [publicUrl, status]);

  const credentialSecret =
    secretResult?.id === selectedCredId ? secretResult : undefined;
  const loadingSecret = Boolean(selectedCredId && !credentialSecret);
  const canExportGuide = !selectedCredId || Boolean(credentialSecret?.token);
  const clientGuide = buildMcpClientGuide(
    clientKind,
    endpointUrl,
    credentialSecret?.token ?? '',
  );

  const doCopy = async (text: string, label: string) => {
    const ok = await copyText(text);
    if (ok) {
      message.success(`${label}已复制`);
    } else {
      message.error(`复制${label}失败，请手动选中复制`);
    }
  };

  const handleToggleService = async () => {
    const next = !status?.enabled;
    setServiceBusy(true);
    try {
      await setMcpService({ enabled: next });
      message.success(next ? 'MCP 服务已启动' : 'MCP 服务已停止');
    } catch {
      // 请求层显示监听或保存错误。
    } finally {
      void queryClient.invalidateQueries({ queryKey: ['mcp-status'] });
      setServiceBusy(false);
    }
  };

  const portValid =
    typeof portDraft === 'number' &&
    Number.isInteger(portDraft) &&
    portDraft >= 1 &&
    portDraft <= 65535;
  const handleSavePort = async () => {
    if (!portDraft || !portValid) return;
    setServiceBusy(true);
    try {
      await setMcpService({ port: portDraft });
      await queryClient.invalidateQueries({ queryKey: ['mcp-status'] });
      setPortDraft(undefined);
      message.success('MCP 端口已保存');
    } catch {
      // 请求层已显示错误，保留端口供用户修改。
    } finally {
      setServiceBusy(false);
    }
  };

  const selectCredential = (id?: string) => {
    if (id === selectedCredId) return;
    setSecretResult(undefined);
    setSelectedCredId(id);
  };

  const openConnectModal = (cred?: McpCredential) => {
    selectCredential(
      (
        cred ??
        credentials.find((c) => c.enabled && !c.expired) ??
        credentials[0]
      )?.id,
    );
    setConnectOpen(true);
  };

  const closeConnectModal = () => {
    setConnectOpen(false);
    selectCredential();
  };

  const openCreateModal = () => {
    setEditingCred(null);
    credForm.setFieldsValue({
      name: '',
      expireDays: 0,
      permKeys: permsToKeys(DEFAULT_PERMS),
      fileRoots: '',
    });
    setCredModalOpen(true);
  };

  const openEditModal = (cred: McpCredential) => {
    setEditingCred(cred);
    credForm.setFieldsValue({
      name: cred.name,
      expireDays: -1,
      permKeys: permsToKeys(cred.permissions),
      fileRoots: cred.permissions.fileRoots?.join('\n') ?? '',
    });
    setCredModalOpen(true);
  };

  const handleSaveCredential = async () => {
    const values = await credForm.validateFields();
    setCredSaving(true);
    try {
      const permissions = keysToPerms(values.permKeys ?? []);
      if (permissions.allowFileRead) {
        permissions.fileRoots = (values.fileRoots ?? '')
          .split('\n')
          .map((line) => line.trim())
          .filter(Boolean);
      }
      if (editingCred) {
        await updateMcpCredential(editingCred.id, {
          name: values.name.trim(),
          expireDays: values.expireDays < 0 ? 0 : values.expireDays,
          keepExpiresAt: values.expireDays < 0,
          permissions,
        });
        message.success('凭据已更新');
      } else {
        const created = await createMcpCredential({
          name: values.name.trim(),
          expireDays: values.expireDays,
          permissions,
        });
        if (created.token) {
          setCreatedToken({ name: created.name, token: created.token });
        }
        message.success('凭据已创建');
      }
      setCredModalOpen(false);
      void queryClient.invalidateQueries({ queryKey: ['mcp-credentials'] });
      void queryClient.invalidateQueries({ queryKey: ['mcp-status'] });
    } finally {
      setCredSaving(false);
    }
  };

  const handleToggleCredStatus = async (cred: McpCredential) => {
    await toggleMcpCredentialStatus(cred.id, !cred.enabled);
    void queryClient.invalidateQueries({ queryKey: ['mcp-credentials'] });
    void queryClient.invalidateQueries({ queryKey: ['mcp-status'] });
    message.success(cred.enabled ? '凭据已停用' : '凭据已启用');
  };

  const handleDeleteCred = async (cred: McpCredential) => {
    await deleteMcpCredential(cred.id);
    await removeCachedRows(
      queryClient,
      ['mcp-credentials'],
      (row) => row.id === cred.id,
    );
    void queryClient.invalidateQueries({
      queryKey: ['mcp-status'],
      refetchType: 'none',
    });
    message.success('凭据已删除');
  };

  const columns: TableColumnsType<McpCredential> = [
    {
      title: '名称',
      dataIndex: 'name',
      width: 180,
      render: (name: string, row) => (
        <Space direction="vertical" size={0}>
          <Typography.Text strong>{name}</Typography.Text>
          <Typography.Text
            type="secondary"
            style={{ fontSize: 12, fontFamily: MONO_FONT }}
          >
            {row.tokenPrefix}••••
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '状态',
      dataIndex: 'enabled',
      width: 100,
      render: (enabled: boolean, row) => (
        <Button
          type="link"
          size="small"
          style={{
            padding: 0,
            color: enabled ? antToken.colorSuccess : antToken.colorError,
            fontWeight: 500,
          }}
          onClick={() => void handleToggleCredStatus(row)}
        >
          {enabled ? '启用' : '停用'}
        </Button>
      ),
    },
    {
      title: '授权',
      dataIndex: 'permissions',
      render: (perms: McpToolPermissions) => {
        const active = PERM_OPTIONS.filter((opt) => perms?.[opt.key]);
        if (active.length === 0) {
          return <Typography.Text type="secondary">无工具权限</Typography.Text>;
        }
        return (
          <Flex gap={4} wrap>
            {active.map((opt) => (
              <Tag
                key={opt.key}
                color={opt.danger ? 'orange' : 'blue'}
                style={{ margin: 0 }}
              >
                {opt.label}
              </Tag>
            ))}
          </Flex>
        );
      },
    },
    {
      title: '密钥到期时间',
      dataIndex: 'expiresAt',
      width: 180,
      render: (expiresAt: string | null | undefined, row) => {
        if (!expiresAt) {
          return <Typography.Text type="secondary">永久有效</Typography.Text>;
        }
        return (
          <Space size={6}>
            <Typography.Text type={row.expired ? 'danger' : undefined}>
              {formatTime(expiresAt)}
            </Typography.Text>
            {row.expired && <Tag color="error">已过期</Tag>}
          </Space>
        );
      },
    },
    {
      title: '操作',
      key: 'actions',
      width: 254,
      render: (_, row) => (
        <Space size={4}>
          <Button
            type="link"
            size="small"
            icon={<EyeOutlined />}
            onClick={() => openConnectModal(row)}
          >
            查看
          </Button>
          <Button
            type="link"
            size="small"
            icon={<FileTextOutlined />}
            onClick={() => {
              setLogsPage(1);
              setLogsScope(row);
            }}
          >
            日志
          </Button>
          <Button
            type="link"
            size="small"
            icon={<EditOutlined />}
            onClick={() => openEditModal(row)}
          >
            编辑
          </Button>
          <Popconfirm
            title={`确认删除凭据「${row.name}」？`}
            description="删除后使用该密钥的 AI 客户端将立即失去访问权限。"
            okText="删除"
            okButtonProps={{ danger: true }}
            cancelText="取消"
            onConfirm={() => handleDeleteCred(row)}
          >
            <Button type="link" size="small" danger icon={<DeleteOutlined />}>
              删除
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  const logColumns: TableColumnsType<McpLogItem> = [
    {
      title: '时间',
      dataIndex: 'createdAt',
      width: 170,
      render: (v: string) => formatTime(v),
    },
    {
      title: '凭据',
      dataIndex: 'credentialName',
      width: 120,
      render: (v: string) => v || '—',
    },
    {
      title: '来源 IP',
      dataIndex: 'clientIp',
      width: 130,
    },
    {
      title: '方法 / 工具',
      key: 'call',
      render: (_, row) => (
        <Space size={6}>
          <Tag style={{ margin: 0 }}>{row.method}</Tag>
          {row.toolName && (
            <Typography.Text code>{row.toolName}</Typography.Text>
          )}
        </Space>
      ),
    },
    {
      title: '结果',
      dataIndex: 'success',
      width: 90,
      render: (ok: boolean, row) =>
        ok ? (
          <Tag color="success">成功 ({row.durationMs}ms)</Tag>
        ) : (
          <Tag color="error">失败</Tag>
        ),
    },
    {
      title: '说明',
      dataIndex: 'errorMsg',
      ellipsis: true,
      render: (v: string) => v || '—',
    },
  ];

  return (
    <Flex vertical gap={SPACING.lg}>
      {/* 顶部 MCP 服务状态卡片 */}
      <Card size="small" loading={statusQuery.isPending}>
        <Flex align="center" justify="space-between" wrap gap={16}>
          <Space size={24} wrap>
            <Space size={8}>
              <Typography.Text strong>MCP 运维服务</Typography.Text>
              <Badge
                status={status?.enabled ? 'processing' : 'error'}
                text={
                  <Typography.Text
                    style={{
                      color: status?.enabled
                        ? antToken.colorSuccess
                        : antToken.colorError,
                      fontWeight: 500,
                    }}
                  >
                    {status?.enabled ? '运行中' : '已停止'}
                  </Typography.Text>
                }
              />
            </Space>
            <Space size={6}>
              <Typography.Text type="secondary">独立端口：</Typography.Text>
              <Typography.Text code>{status?.port || '—'}</Typography.Text>
              <Button
                type="link"
                size="small"
                disabled={!status || serviceBusy}
                onClick={() => setPortDraft(status?.port)}
              >
                修改
              </Button>
            </Space>
            <Space size={6}>
              <Typography.Text type="secondary">有效凭据：</Typography.Text>
              <Typography.Text strong>
                {status?.activeCredentialCount ?? 0} /{' '}
                {status?.credentialCount ?? 0}
              </Typography.Text>
            </Space>
            <Space size={6}>
              <Typography.Text type="secondary">近 24h 调用：</Typography.Text>
              <Typography.Text strong>
                {status?.recentCalls24h ?? 0} 次
              </Typography.Text>
            </Space>
          </Space>

          <Space wrap>
            <Button
              type={status?.enabled ? 'default' : 'primary'}
              danger={status?.enabled}
              icon={
                status?.enabled ? <PoweroffOutlined /> : <PlayCircleOutlined />
              }
              loading={serviceBusy}
              onClick={() => void handleToggleService()}
            >
              {status?.enabled ? '停止' : '启动'}
            </Button>
            <Button
              icon={<LinkOutlined />}
              disabled={!endpointUrl}
              onClick={() => openConnectModal()}
            >
              连接详情
            </Button>
            <Button
              icon={<FileTextOutlined />}
              onClick={() => {
                setLogsPage(1);
                setLogsScope(null);
              }}
            >
              日志
            </Button>
          </Space>
        </Flex>
        {status?.listenError && (
          <Alert
            type="warning"
            showIcon
            message={status.listenError}
            style={{ marginTop: 12 }}
          />
        )}
      </Card>

      <Modal
        title="修改 MCP 端口"
        open={portDraft !== undefined}
        okText="保存"
        cancelText="取消"
        confirmLoading={serviceBusy}
        okButtonProps={{ disabled: !portValid || portDraft === status?.port }}
        onOk={() => void handleSavePort()}
        onCancel={() => {
          if (!serviceBusy) setPortDraft(undefined);
        }}
      >
        <Form
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
        >
          <Form.Item
            label="监听端口"
            htmlFor="mcp-listen-port"
            extra="保存后请更新客户端的 MCP 接入地址。"
          >
            <InputNumber
              id="mcp-listen-port"
              min={1}
              max={65535}
              precision={0}
              value={portDraft}
              onChange={setPortDraft}
              style={{ width: '100%' }}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 新创建密钥一次性展示提示 */}
      {createdToken && (
        <Alert
          type="success"
          showIcon
          closable
          onClose={() => setCreatedToken(null)}
          message={`凭据「${createdToken.name}」已创建`}
          description={
            <Space.Compact style={{ width: '100%', maxWidth: 560 }}>
              <Input
                value={createdToken.token}
                readOnly
                style={{ fontFamily: MONO_FONT }}
              />
              <Button
                type="primary"
                icon={<CopyOutlined />}
                onClick={() => void doCopy(createdToken.token, '凭据密钥')}
              >
                复制密钥
              </Button>
            </Space.Compact>
          }
        />
      )}

      {/* 下方 MCP 凭据列表 */}
      <Card
        size="small"
        title="MCP 凭据列表"
        extra={
          <Space>
            <Button
              icon={<ReloadOutlined />}
              onClick={() => {
                void statusQuery.refetch();
                void credsQuery.refetch();
              }}
            >
              刷新
            </Button>
            <Button
              type="primary"
              icon={<PlusOutlined />}
              onClick={openCreateModal}
            >
              创建凭据
            </Button>
          </Space>
        }
      >
        <Table<McpCredential>
          rowKey="id"
          size="middle"
          loading={credsQuery.isLoading}
          dataSource={credentials}
          columns={columns}
          pagination={false}
          locale={{ emptyText: '暂无 MCP 凭据，点击右上角「创建凭据」新增' }}
        />
      </Card>

      {/* 连接详情弹窗（同行表单） */}
      <Modal
        open={connectOpen}
        title="MCP 连接详情"
        width={680}
        footer={[
          <Button key="close" onClick={closeConnectModal}>
            关闭
          </Button>,
        ]}
        onCancel={closeConnectModal}
      >
        <Form
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
        >
          <Form.Item label="接入地址">
            <Space.Compact style={{ width: '100%' }}>
              <Input
                value={endpointUrl}
                readOnly
                style={{ fontFamily: MONO_FONT }}
              />
              <Button
                icon={<CopyOutlined />}
                onClick={() => void doCopy(endpointUrl, '接入地址')}
              >
                复制
              </Button>
            </Space.Compact>
          </Form.Item>
          <Form.Item label="选择凭据">
            <Select
              value={selectedCredId || undefined}
              placeholder={
                credentials.length === 0
                  ? '暂无凭据，请先创建凭据'
                  : '选择写入接入说明的凭据'
              }
              loading={loadingSecret}
              allowClear
              options={credentials.map((c) => ({
                value: c.id,
                label: `${c.name} (${c.tokenPrefix}••••)${!c.enabled ? ' [已停用]' : c.expired ? ' [已过期]' : ''}`,
              }))}
              onChange={selectCredential}
            />
          </Form.Item>
          <Form.Item label="MCP 客户端">
            <Select<McpClientKind>
              value={clientKind}
              options={CLIENT_OPTIONS}
              onChange={(val) => setClientKind(val)}
            />
          </Form.Item>
          <Form.Item
            label="接入说明"
            htmlFor="mcp-client-guide"
            style={{ marginBottom: 0 }}
          >
            <Flex vertical gap={8}>
              <Input.TextArea
                id="mcp-client-guide"
                value={loadingSecret ? '' : clientGuide}
                placeholder="正在读取凭据密钥…"
                readOnly
                rows={12}
                style={{ fontFamily: MONO_FONT, resize: 'none' }}
              />
              {credentialSecret && !credentialSecret.token && (
                <Typography.Text type="danger">
                  读取凭据密钥失败，请重新打开连接详情重试。
                </Typography.Text>
              )}
              <Flex justify="end" gap={8}>
                <Button
                  icon={<CopyOutlined />}
                  disabled={!canExportGuide}
                  onClick={() => void doCopy(clientGuide, '接入说明')}
                >
                  复制
                </Button>
                <Button
                  icon={<DownloadOutlined />}
                  disabled={!canExportGuide}
                  onClick={() =>
                    saveBlob(
                      clientGuide,
                      `ezpanel-mcp-${clientKind}.md`,
                      'text/markdown;charset=utf-8',
                    )
                  }
                >
                  下载
                </Button>
              </Flex>
            </Flex>
          </Form.Item>
        </Form>
      </Modal>

      {/* 创建/编辑凭据弹窗（所有标题与编辑框严格同一行） */}
      <Modal
        open={credModalOpen}
        title={editingCred ? '编辑 MCP 凭据' : '创建 MCP 凭据'}
        width={580}
        okText={editingCred ? '保存修改' : '创建'}
        cancelText="取消"
        confirmLoading={credSaving}
        onOk={() => void handleSaveCredential()}
        onCancel={() => setCredModalOpen(false)}
        destroyOnHidden
      >
        <Form
          form={credForm}
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
        >
          <Form.Item
            label="凭据名称"
            name="name"
            rules={[
              { required: true, whitespace: true, message: '请输入凭据名称' },
              { max: 64, message: '最多 64 个字符' },
            ]}
          >
            <Input placeholder="例如：Cursor 本地运维 / Claude 监控只读" />
          </Form.Item>
          <Form.Item
            label="密钥有效期"
            name="expireDays"
            rules={[{ required: true }]}
          >
            <Select
              options={
                editingCred
                  ? [
                      { value: -1, label: '保持原到期时间不变' },
                      ...EXPIRE_OPTIONS,
                    ]
                  : EXPIRE_OPTIONS
              }
            />
          </Form.Item>
          <Form.Item
            label="工具授权"
            name="permKeys"
            style={{ marginBottom: 0 }}
          >
            <Checkbox.Group style={{ width: '100%' }}>
              <Flex wrap gap="8px 16px" style={{ paddingTop: 5 }}>
                {PERM_OPTIONS.map((opt) => (
                  <Checkbox key={opt.key} value={opt.key}>
                    {opt.label}
                  </Checkbox>
                ))}
              </Flex>
            </Checkbox.Group>
          </Form.Item>
          {fileReadEnabled && (
            <Form.Item
              label="可读取目录"
              name="fileRoots"
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: '请至少填写一个绝对路径',
                },
              ]}
            >
              <Input.TextArea
                rows={3}
                placeholder="每行一个绝对路径，例如 /srv/www/example"
              />
            </Form.Item>
          )}
        </Form>
      </Modal>

      {/* MCP 调用日志抽屉 */}
      <Drawer
        open={logsScope !== undefined}
        title={logsScope ? `MCP 调用日志 · ${logsScope.name}` : 'MCP 调用日志'}
        width="min(820px, 100vw)"
        onClose={() => setLogsScope(undefined)}
        extra={
          <Space>
            <Button
              size="small"
              icon={<ReloadOutlined />}
              onClick={() => void logsQuery.refetch()}
            >
              刷新
            </Button>
            {logsScope === null && (
              <Popconfirm
                title="确认清空全部 MCP 调用日志？"
                okText="清空"
                okButtonProps={{ danger: true }}
                cancelText="取消"
                onConfirm={async () => {
                  await clearMcpLogs();
                  void queryClient.invalidateQueries({
                    queryKey: ['mcp-logs'],
                  });
                  void queryClient.invalidateQueries({
                    queryKey: ['mcp-status'],
                  });
                  message.success('日志已清空');
                }}
              >
                <Button size="small" danger icon={<DeleteOutlined />}>
                  清空日志
                </Button>
              </Popconfirm>
            )}
          </Space>
        }
      >
        <Table<McpLogItem>
          key={logsScope?.id ?? 'all'}
          rowKey="id"
          size="small"
          loading={logsQuery.isLoading}
          dataSource={logsQuery.data?.list ?? []}
          columns={logColumns}
          scroll={{ x: 760 }}
          pagination={{
            current: logsPage,
            pageSize: 20,
            total: logsQuery.data?.total ?? 0,
            showSizeChanger: false,
            onChange: setLogsPage,
          }}
          locale={{ emptyText: '暂无 MCP 调用记录' }}
        />
      </Drawer>
    </Flex>
  );
}
