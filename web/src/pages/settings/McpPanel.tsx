import { t as translate } from '../../i18n';
import { t } from '../../i18n';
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
import { getActiveNodeOrigin, useNodeStore } from '../../stores/node';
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
  { key: 'allowSystemRead', label: translate('ui.system_monitoring') },
  { key: 'allowWebsiteRead', label: translate('ui.website_view') },
  { key: 'allowDockerRead', label: translate('ui.docker_view') },
  {
    key: 'allowDockerManage',
    label: translate('ui.docker_control'),
    danger: true,
  },
  { key: 'allowFileRead', label: translate('ui.file_only'), danger: true },
  { key: 'allowWafRead', label: translate('ui.waf_view') },
  { key: 'allowServiceRead', label: translate('ui.service_view') },
  {
    key: 'allowServiceManage',
    label: translate('ui.service_restart'),
    danger: true,
  },
  { key: 'allowCronRead', label: translate('ui.scheduled_tasks') },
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
  { value: 0, label: translate('ui.never_expires') },
  { value: 7, label: translate('ui.7_days') },
  { value: 30, label: translate('ui.30_days') },
  { value: 90, label: translate('ui.90_days') },
  { value: 365, label: translate('ui.365_days') },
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

  const activeNodeEndpoint = useNodeStore(
    (s) => s.nodes.find((n) => n.id === s.activeNodeId)?.endpoint ?? '',
  );
  const endpointUrl = useMemo(() => {
    if (!status) return '';
    const baseOrigin = activeNodeEndpoint
      ? getActiveNodeOrigin()
      : window.location.origin;
    const url = new URL(baseOrigin);
    if (publicUrl) url.hostname = new URL(publicUrl, url).hostname;
    url.protocol = `${status.scheme}:`;
    url.port = String(status.port);
    return new URL(status.endpoint, url).href;
  }, [activeNodeEndpoint, publicUrl, status]);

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
      message.success(translate('ui.copyed', label));
    } else {
      message.error(
        translate('ui.copy_failed_please_check_for_copy_manually', label),
      );
    }
  };

  const handleToggleService = async () => {
    const next = !status?.enabled;
    setServiceBusy(true);
    try {
      await setMcpService({ enabled: next });
      message.success(
        next
          ? translate('ui.mcp_service_started')
          : translate('ui.mcp_service_stopped'),
      );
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
      message.success(translate('ui.mcp_port_saved'));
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
        message.success(translate('ui.updated_on_the_basis_of_the_evidence'));
      } else {
        const created = await createMcpCredential({
          name: values.name.trim(),
          expireDays: values.expireDays,
          permissions,
        });
        if (created.token) {
          setCreatedToken({ name: created.name, token: created.token });
        }
        message.success(translate('ui.created_by_document'));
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
    message.success(
      cred.enabled
        ? translate('ui.credential_disabled')
        : translate('ui.credential_enabled'),
    );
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
    message.success(translate('ui.credential_deleted'));
  };

  const columns: TableColumnsType<McpCredential> = [
    {
      title: translate('ui.name'),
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
      title: translate('ui.status_3'),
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
          {enabled ? translate('ui.enable') : translate('ui.disable_3')}
        </Button>
      ),
    },
    {
      title: translate('ui.permissions'),
      dataIndex: 'permissions',
      render: (perms: McpToolPermissions) => {
        const active = PERM_OPTIONS.filter((opt) => perms?.[opt.key]);
        if (active.length === 0) {
          return (
            <Typography.Text type="secondary">
              {translate('ui.no_tool_permissions')}
            </Typography.Text>
          );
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
      title: translate('ui.key_expiration_time'),
      dataIndex: 'expiresAt',
      width: 180,
      render: (expiresAt: string | null | undefined, row) => {
        if (!expiresAt) {
          return (
            <Typography.Text type="secondary">
              {translate('ui.never_expires')}
            </Typography.Text>
          );
        }
        return (
          <Space size={6}>
            <Typography.Text type={row.expired ? 'danger' : undefined}>
              {formatTime(expiresAt)}
            </Typography.Text>
            {row.expired && (
              <Tag color="error">{translate('ui.expired_2')}</Tag>
            )}
          </Space>
        );
      },
    },
    {
      title: translate('ui.actions_2'),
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
            {translate('ui.view')}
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
            {translate('ui.logs')}
          </Button>
          <Button
            type="link"
            size="small"
            icon={<EditOutlined />}
            onClick={() => openEditModal(row)}
          >
            {translate('ui.edit_3')}
          </Button>
          <Popconfirm
            title={translate('ui.confirm_delete_credential', row.name)}
            description={translate('ui.an_ai_client_using_this_key_will_lose')}
            okText={translate('ui.delete_3')}
            okButtonProps={{ danger: true }}
            cancelText={translate('ui.cancel_2')}
            onConfirm={() => handleDeleteCred(row)}
          >
            <Button type="link" size="small" danger icon={<DeleteOutlined />}>
              {translate('ui.delete_3')}
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  const logColumns: TableColumnsType<McpLogItem> = [
    {
      title: translate('ui.time_2'),
      dataIndex: 'createdAt',
      width: 170,
      render: (v: string) => formatTime(v),
    },
    {
      title: translate('ui.credentials'),
      dataIndex: 'credentialName',
      width: 120,
      render: (v: string) => v || '—',
    },
    {
      title: translate('ui.source_ip'),
      dataIndex: 'clientIp',
      width: 130,
    },
    {
      title: translate('ui.methodology_tools'),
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
      title: translate('ui.result'),
      dataIndex: 'success',
      width: 90,
      render: (ok: boolean, row) =>
        ok ? (
          <Tag color="success">
            {translate('ui.success_2')}
            {row.durationMs}ms)
          </Tag>
        ) : (
          <Tag color="error">{translate('ui.failed')}</Tag>
        ),
    },
    {
      title: translate('ui.description_2'),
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
              <Typography.Text strong>
                {translate('ui.mcp_transport_services')}
              </Typography.Text>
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
                    {status?.enabled
                      ? translate('ui.running_2')
                      : translate('ui.stopped')}
                  </Typography.Text>
                }
              />
            </Space>
            <Space size={6}>
              <Typography.Text type="secondary">
                {translate('ui.independent_port')}
              </Typography.Text>
              <Typography.Text code>{status?.port || '—'}</Typography.Text>
              <Button
                type="link"
                size="small"
                disabled={!status || serviceBusy}
                onClick={() => setPortDraft(status?.port)}
              >
                {translate('ui.edit_2')}
              </Button>
            </Space>
            <Space size={6}>
              <Typography.Text type="secondary">
                {translate('ui.valid_evidence')}
              </Typography.Text>
              <Typography.Text strong>
                {status?.activeCredentialCount ?? 0} /{' '}
                {status?.credentialCount ?? 0}
              </Typography.Text>
            </Space>
            <Space size={6}>
              <Typography.Text type="secondary">
                {translate('ui.near_24h_call')}
              </Typography.Text>
              <Typography.Text strong>
                {status?.recentCalls24h ?? 0}
                {translate('ui.numbers')}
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
              {status?.enabled ? translate('ui.stop') : translate('ui.start')}
            </Button>
            <Button
              icon={<LinkOutlined />}
              disabled={!endpointUrl}
              onClick={() => openConnectModal()}
            >
              {translate('ui.connection_details_2')}
            </Button>
            <Button
              icon={<FileTextOutlined />}
              onClick={() => {
                setLogsPage(1);
                setLogsScope(null);
              }}
            >
              {translate('ui.logs')}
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
        title={translate('ui.modify_mcp_port')}
        open={portDraft !== undefined}
        okText={translate('ui.save_2')}
        cancelText={translate('ui.cancel_2')}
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
            label={translate('ui.listen_port')}
            htmlFor="mcp-listen-port"
            extra={translate('ui.save_and_update_the_mcp_access_address_of')}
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
          message={translate('ui.credential_created', createdToken.name)}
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
                onClick={() =>
                  void doCopy(createdToken.token, t('ui.credential_secret'))
                }
              >
                {translate('ui.copy_key')}
              </Button>
            </Space.Compact>
          }
        />
      )}

      {/* 下方 MCP 凭据列表 */}
      <Card
        size="small"
        title={translate('ui.mcp_document_list')}
        extra={
          <Space>
            <Button
              icon={<ReloadOutlined />}
              onClick={() => {
                void statusQuery.refetch();
                void credsQuery.refetch();
              }}
            >
              {translate('ui.refresh_2')}
            </Button>
            <Button
              type="primary"
              icon={<PlusOutlined />}
              onClick={openCreateModal}
            >
              {translate('ui.create_evidence')}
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
          locale={{
            emptyText: translate('ui.no_mcp_proof_click_on_the_top_right'),
          }}
        />
      </Card>

      {/* 连接详情弹窗（同行表单） */}
      <Modal
        open={connectOpen}
        title={translate('ui.mcp_connection_details')}
        width={680}
        footer={[
          <Button key="close" onClick={closeConnectModal}>
            {translate('ui.close_2')}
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
          <Form.Item label={translate('ui.connection_url')}>
            <Space.Compact style={{ width: '100%' }}>
              <Input
                value={endpointUrl}
                readOnly
                style={{ fontFamily: MONO_FONT }}
              />
              <Button
                icon={<CopyOutlined />}
                onClick={() => void doCopy(endpointUrl, t('ui.connection_url'))}
              >
                {translate('ui.copy_2')}
              </Button>
            </Space.Compact>
          </Form.Item>
          <Form.Item label={translate('ui.select_the_evidence')}>
            <Select
              value={selectedCredId || undefined}
              placeholder={
                credentials.length === 0
                  ? translate('ui.please_create_a_credential')
                  : translate('ui.choose_a_credential_to_include_in_the_setup')
              }
              loading={loadingSecret}
              allowClear
              options={credentials.map((c) => ({
                value: c.id,
                label: `${c.name} (${c.tokenPrefix}••••)${!c.enabled ? translate('ui.deactivated') : c.expired ? translate('ui.expired') : ''}`,
              }))}
              onChange={selectCredential}
            />
          </Form.Item>
          <Form.Item label={translate('ui.mcp_client')}>
            <Select<McpClientKind>
              value={clientKind}
              options={CLIENT_OPTIONS}
              onChange={(val) => setClientKind(val)}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.setup_instructions')}
            htmlFor="mcp-client-guide"
            style={{ marginBottom: 0 }}
          >
            <Flex vertical gap={8}>
              <Input.TextArea
                id="mcp-client-guide"
                value={loadingSecret ? '' : clientGuide}
                placeholder={translate('ui.reading_credential_key')}
                readOnly
                rows={12}
                style={{ fontFamily: MONO_FONT, resize: 'none' }}
              />
              {credentialSecret && !credentialSecret.token && (
                <Typography.Text type="danger">
                  {translate(
                    'ui.reading_the_credential_key_failed_retrying_the_connection',
                  )}
                </Typography.Text>
              )}
              <Flex justify="end" gap={8}>
                <Button
                  icon={<CopyOutlined />}
                  disabled={!canExportGuide}
                  onClick={() =>
                    void doCopy(clientGuide, t('ui.setup_instructions'))
                  }
                >
                  {translate('ui.copy_2')}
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
                  {translate('ui.download_3')}
                </Button>
              </Flex>
            </Flex>
          </Form.Item>
        </Form>
      </Modal>

      {/* 创建/编辑凭据弹窗（所有标题与编辑框严格同一行） */}
      <Modal
        open={credModalOpen}
        title={
          editingCred
            ? translate('ui.edit_mcp_credential')
            : translate('ui.create_mcp_credential')
        }
        width={580}
        okText={
          editingCred ? translate('ui.save_changes') : translate('ui.create')
        }
        cancelText={translate('ui.cancel_2')}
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
            label={translate('ui.document_name')}
            name="name"
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.please_enter_the_credential_name'),
              },
              { max: 64, message: translate('ui.maximum_64_characters') },
            ]}
          >
            <Input
              placeholder={translate(
                'ui.for_example_cursor_local_transport_claude_monitor_read',
              )}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.key_validity')}
            name="expireDays"
            rules={[{ required: true }]}
          >
            <Select
              options={
                editingCred
                  ? [
                      {
                        value: -1,
                        label: translate(
                          'ui.keep_the_original_expiry_date_unchanged',
                        ),
                      },
                      ...EXPIRE_OPTIONS,
                    ]
                  : EXPIRE_OPTIONS
              }
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.tool_authorization')}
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
              label={translate('ui.readable_directory')}
              name="fileRoots"
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: translate(
                    'ui.please_fill_in_at_least_one_absolute_path',
                  ),
                },
              ]}
            >
              <Input.TextArea
                rows={3}
                placeholder={translate('ui.one_absolute_path_per_line_e_g_srv')}
              />
            </Form.Item>
          )}
        </Form>
      </Modal>

      {/* MCP 调用日志抽屉 */}
      <Drawer
        open={logsScope !== undefined}
        title={
          logsScope
            ? translate('ui.mcp_call_log_2', logsScope.name)
            : translate('ui.mcp_call_log')
        }
        width="min(820px, 100vw)"
        onClose={() => setLogsScope(undefined)}
        extra={
          <Space>
            <Button
              size="small"
              icon={<ReloadOutlined />}
              onClick={() => void logsQuery.refetch()}
            >
              {translate('ui.refresh_2')}
            </Button>
            {logsScope === null && (
              <Popconfirm
                title={translate('ui.confirming_to_empty_all_mcp_call_logs')}
                okText={translate('ui.clear_3')}
                okButtonProps={{ danger: true }}
                cancelText={translate('ui.cancel_2')}
                onConfirm={async () => {
                  await clearMcpLogs();
                  void queryClient.invalidateQueries({
                    queryKey: ['mcp-logs'],
                  });
                  void queryClient.invalidateQueries({
                    queryKey: ['mcp-status'],
                  });
                  message.success(translate('ui.logs_cleared'));
                }}
              >
                <Button size="small" danger icon={<DeleteOutlined />}>
                  {translate('ui.clear_logs')}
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
          locale={{ emptyText: translate('ui.mcp_call_record_not_available') }}
        />
      </Drawer>
    </Flex>
  );
}
