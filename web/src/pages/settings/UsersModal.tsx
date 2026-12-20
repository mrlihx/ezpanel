import { bi, t as translate } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Checkbox,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { PlusOutlined } from '@ant-design/icons';
import {
  createUser,
  deleteUser,
  listUsers,
  me,
  updateUserCredentials,
  updateUserPermissions,
  updateUserStatus,
  type PanelRole,
  type PanelUser,
} from '../../api/auth';
import { validPassword } from '../../utils/format';
import { useAuth } from '../../stores/auth';
import { listNodeGrants, listNodes, saveUserNodeGrants } from '../../api/node';
import { LOCAL_NODE_ID, useNodeStore } from '../../stores/node';
import {
  nodeEnvLabel,
  nodeEnvTagColor,
} from '../../components/NodeQuickSwitchModal';

const ROLE_OPTIONS: { value: PanelRole; label: string }[] = [
  { value: 'admin', label: translate('ui.administrator') },
  { value: 'user', label: translate('ui.normal_user') },
];

const ROLE_LABELS: Record<PanelRole, { label: string; color: string }> = {
  admin: { label: translate('ui.administrator'), color: 'gold' },
  user: { label: translate('ui.normal_user'), color: 'blue' },
};

export const PERMISSION_MODULES: { value: string; label: string }[] = [
  { value: 'domain', label: bi('域名', 'Domains') },
  { value: 'website', label: translate('ui.websites_2') },
  { value: 'certificate', label: translate('ui.ssl_certificate') },
  { value: 'database', label: translate('ui.databases_2') },
  { value: 'phpmyadmin', label: 'phpMyAdmin' },
  { value: 'docker', label: `Docker · ${translate('ui.read_only')}` },
  { value: 'file', label: translate('ui.server_file_permission') },
  { value: 'waf', label: translate('ui.waf_firewall') },
  { value: 'sitemonitor', label: translate('ui.website_monitoring') },
  { value: 'security', label: translate('ui.system_security') },
  { value: 'apps', label: translate('ui.software_store') },
  { value: 'plugins', label: translate('ui.plugin') },
  { value: 'cron', label: translate('ui.scheduled_tasks') },
  { value: 'terminal', label: translate('ui.terminal') },
  { value: 'tools', label: translate('ui.system_tools') },
  { value: 'oplog', label: translate('ui.audit_logs_2') },
  { value: 'settings', label: translate('ui.panel_settings') },
  { value: 'alerts', label: translate('ui.alerts') },
  { value: 'sysinfo', label: translate('ui.system_information') },
  { value: 'backup', label: translate('ui.backup_management') },
];

const ALL_MODULE_KEYS = PERMISSION_MODULES.map((m) => m.value);

const MODAL_FORM_PROPS = {
  layout: 'horizontal' as const,
  labelCol: { span: 6 },
  wrapperCol: { span: 18 },
  colon: false,
};

function randomPassword() {
  const bytes = crypto.getRandomValues(new Uint8Array(10));
  return `Aa1${Array.from(bytes, (n) => n.toString(16).padStart(2, '0')).join('')}`;
}

export default function UsersModal({
  open,
  currentUsername,
  onClose,
}: {
  open: boolean;
  currentUsername: string;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const setUser = useAuth((state) => state.setUser);
  const queryClient = useQueryClient();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const isLocalNode = activeNodeId === LOCAL_NODE_ID;
  const usersQuery = useQuery({
    queryKey: ['panel-users', activeNodeId],
    queryFn: listUsers,
    enabled: open,
  });
  const nodesQuery = useQuery({
    queryKey: ['panel-nodes'],
    queryFn: ({ signal }) => listNodes(signal),
    enabled: open && isLocalNode,
  });
  const remoteNodes = isLocalNode
    ? (nodesQuery.data?.nodes ?? []).filter((n) => n.id !== LOCAL_NODE_ID)
    : [];
  const grantsQuery = useQuery({
    queryKey: ['node-grants'],
    queryFn: ({ signal }) => listNodeGrants(signal),
    enabled: open && isLocalNode && remoteNodes.length > 0,
  });
  const showNodeGrants = isLocalNode && remoteNodes.length > 0;

  const [addOpen, setAddOpen] = useState(false);
  const [pwdUser, setPwdUser] = useState<PanelUser | null>(null);
  const [permUser, setPermUser] = useState<PanelUser | null>(null);
  const [togglingId, setTogglingId] = useState<number | null>(null);
  const [saving, setSaving] = useState(false);

  const [addForm] = Form.useForm();
  const [pwdForm] = Form.useForm();
  const [permForm] = Form.useForm();
  const permRole = Form.useWatch('role', permForm) as PanelRole | undefined;

  async function refreshUsers() {
    await queryClient.invalidateQueries({
      queryKey: ['panel-users', activeNodeId],
    });
  }

  async function handleToggleStatus(record: PanelUser) {
    if (record.isSystem || record.username === currentUsername) return;
    setTogglingId(record.id);
    try {
      await updateUserStatus(record.id, !record.enabled);
      await refreshUsers();
      message.success(
        record.enabled
          ? translate('ui.account_disabled')
          : translate('ui.account_enabled'),
      );
    } finally {
      setTogglingId(null);
    }
  }

  async function handleCreateUser(values: {
    role: PanelRole;
    username: string;
    password: string;
  }) {
    setSaving(true);
    try {
      await createUser(values);
      await refreshUsers();
      message.success(translate('ui.user_added'));
      setAddOpen(false);
      addForm.resetFields();
    } finally {
      setSaving(false);
    }
  }

  async function handleEditUser(values: {
    username: string;
    password?: string;
  }) {
    if (!pwdUser) return;
    setSaving(true);
    try {
      const self = pwdUser.username === currentUsername;
      await updateUserCredentials(pwdUser.id, {
        username: values.username.trim(),
        password: values.password,
      });
      message.success(
        self && values.password
          ? translate('ui.account_updated_please_re_entry')
          : translate('ui.account_updated'),
      );
      setPwdUser(null);
      pwdForm.resetFields();
      if (isLocalNode && self && !values.password) setUser(await me());
      await refreshUsers();
    } finally {
      setSaving(false);
    }
  }

  async function handleSavePermissions(values: {
    role: PanelRole;
    modules?: string[];
    nodeIds?: string[];
  }) {
    if (!permUser) return;
    setSaving(true);
    try {
      const modules = values.modules ?? [];
      const permissions = values.role === 'admin' ? '*' : modules.join(',');
      await updateUserPermissions(permUser.id, {
        role: values.role,
        permissions,
      });
      if (showNodeGrants && values.role !== 'admin') {
        await saveUserNodeGrants(permUser.id, values.nodeIds ?? []);
        await queryClient.invalidateQueries({ queryKey: ['node-grants'] });
      }
      await refreshUsers();
      message.success(translate('ui.permissions_saved'));
      setPermUser(null);
      permForm.resetFields();
    } finally {
      setSaving(false);
    }
  }

  async function handleDeleteUser(record: PanelUser) {
    await deleteUser(record.id);
    await removeCachedRows(
      queryClient,
      ['panel-users', activeNodeId],
      (row) => row.id === record.id,
    );
    message.success(translate('ui.account_deleted'));
  }

  return (
    <>
      <Modal
        open={open}
        title={translate('ui.manage_panel_accounts')}
        width={760}
        onCancel={onClose}
        footer={null}
        destroyOnClose
      >
        <Flex
          justify="space-between"
          align="center"
          style={{ marginBottom: 16 }}
        >
          <Typography.Text type="secondary">
            {translate(
              'ui.management_system_access_to_accounts_roles_and_modules',
            )}
          </Typography.Text>
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => {
              addForm.resetFields();
              addForm.setFieldsValue({ role: 'user' });
              setAddOpen(true);
            }}
          >
            {translate('ui.add_user')}
          </Button>
        </Flex>

        <Table<PanelUser>
          rowKey="id"
          size="middle"
          loading={usersQuery.isPending}
          dataSource={usersQuery.data ?? []}
          pagination={false}
          columns={[
            {
              title: translate('ui.username'),
              dataIndex: 'username',
              key: 'username',
              render: (username: string, record) => (
                <Space size={6}>
                  <span>{username}</span>
                  {record.isSystem && (
                    <Tag>{translate('ui.default_account')}</Tag>
                  )}
                  {username === currentUsername && (
                    <Tag color="blue">{translate('ui.current_2')}</Tag>
                  )}
                </Space>
              ),
            },
            {
              title: translate('ui.role'),
              dataIndex: 'role',
              key: 'role',
              width: 120,
              render: (role: string) => {
                const info =
                  role === 'admin' ? ROLE_LABELS.admin : ROLE_LABELS.user;
                return <Tag color={info.color}>{info.label}</Tag>;
              },
            },
            {
              title: translate('ui.status_3'),
              dataIndex: 'enabled',
              key: 'enabled',
              width: 100,
              render: (enabled: boolean, record) => {
                const locked =
                  record.isSystem || record.username === currentUsername;
                const tag = (
                  <Tag
                    color={enabled ? 'green' : 'red'}
                    style={{
                      cursor: locked ? 'not-allowed' : 'pointer',
                      userSelect: 'none',
                      opacity: togglingId === record.id ? 0.5 : 1,
                    }}
                    onClick={() => {
                      if (!locked && togglingId === null) {
                        void handleToggleStatus(record);
                      }
                    }}
                  >
                    {enabled
                      ? translate('ui.enable')
                      : translate('ui.disable_3')}
                  </Tag>
                );
                if (locked) {
                  return (
                    <Tooltip
                      title={
                        record.isSystem
                          ? translate(
                              'ui.system_default_account_is_not_disabled',
                            )
                          : translate(
                              'ui.current_login_account_is_not_disabled',
                            )
                      }
                    >
                      {tag}
                    </Tooltip>
                  );
                }
                return (
                  <Tooltip
                    title={
                      enabled
                        ? translate('ui.click_to_disable_the_account')
                        : translate('ui.click_to_enable_account')
                    }
                  >
                    {tag}
                  </Tooltip>
                );
              },
            },
            {
              title: translate('ui.actions_2'),
              key: 'actions',
              width: 180,
              render: (_, record) => {
                const isSelf = record.username === currentUsername;
                return (
                  <Space size={4}>
                    <Button
                      type="link"
                      size="small"
                      onClick={() => {
                        pwdForm.resetFields();
                        pwdForm.setFieldValue('username', record.username);
                        setPwdUser(record);
                      }}
                    >
                      {translate('ui.edit_2')}
                    </Button>
                    <Button
                      type="link"
                      size="small"
                      disabled={record.isSystem}
                      onClick={() => {
                        const selected =
                          record.role === 'admin'
                            ? ALL_MODULE_KEYS
                            : record.permissions === '*'
                              ? ALL_MODULE_KEYS.filter((key) => key !== 'file')
                              : (record.permissions ?? '')
                                  .split(',')
                                  .filter(Boolean);
                        const grantedNodeIds =
                          record.role === 'admin'
                            ? remoteNodes.map((n) => n.id)
                            : ((grantsQuery.data?.users ?? []).find(
                                (u) => u.userId === record.id,
                              )?.nodeIds ?? []);
                        permForm.setFieldsValue({
                          role: record.role === 'admin' ? 'admin' : 'user',
                          modules: selected,
                          nodeIds: grantedNodeIds,
                        });
                        setPermUser(record);
                      }}
                    >
                      {translate('ui.permissions_2')}
                    </Button>
                    <Popconfirm
                      title={translate(
                        'ui.make_sure_to_delete_the_account_number',
                        record.username,
                      )}
                      description={translate(
                        'ui.deletes_the_session_and_api_tokens_of_the',
                      )}
                      okText={translate('ui.delete_3')}
                      okButtonProps={{ danger: true }}
                      cancelText={translate('ui.cancel_2')}
                      disabled={record.isSystem || isSelf}
                      onConfirm={() => void handleDeleteUser(record)}
                    >
                      <Button
                        type="link"
                        size="small"
                        danger
                        disabled={record.isSystem || isSelf}
                      >
                        {translate('ui.delete_3')}
                      </Button>
                    </Popconfirm>
                  </Space>
                );
              },
            },
          ]}
        />
      </Modal>

      <Modal
        open={addOpen}
        title={translate('ui.add_user')}
        width={480}
        maskClosable={false}
        confirmLoading={saving}
        okText={translate('ui.ok_2')}
        onCancel={() => setAddOpen(false)}
        onOk={() => addForm.submit()}
        destroyOnClose
      >
        <Form
          {...MODAL_FORM_PROPS}
          form={addForm}
          initialValues={{ role: 'user' }}
          onFinish={(v) => void handleCreateUser(v)}
        >
          <Form.Item
            label={translate('ui.role')}
            name="role"
            rules={[
              {
                required: true,
                message: translate('ui.please_select_the_character'),
              },
            ]}
          >
            <Select options={ROLE_OPTIONS} />
          </Form.Item>
          <Form.Item
            label={translate('ui.username')}
            name="username"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_a_username'),
              },
              {
                pattern: /^[a-zA-Z0-9_][a-zA-Z0-9_.-]{2,31}$/,
                message: translate('ui.3_to_32_bit_letters_numbers_or_with'),
              },
            ]}
          >
            <Input
              placeholder={translate('ui.please_enter_a_username')}
              autoComplete="off"
              maxLength={32}
            />
          </Form.Item>
          <Form.Item label={translate('ui.password')} required>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item
                name="password"
                noStyle
                rules={[
                  {
                    required: true,
                    message: translate('ui.please_enter_the_password'),
                  },
                  {
                    validator: (_, value: string) =>
                      !value || validPassword(value)
                        ? Promise.resolve()
                        : Promise.reject(
                            new Error(
                              translate(
                                'ui.use_at_least_8_characters_with_letters_and',
                              ),
                            ),
                          ),
                  },
                ]}
              >
                <Input.Password
                  placeholder={translate(
                    'ui.at_least_eight_alphabetical_and_numerical',
                  )}
                  autoComplete="new-password"
                />
              </Form.Item>
              <Button
                onClick={() =>
                  addForm.setFieldValue('password', randomPassword())
                }
              >
                {translate('ui.random_generate')}
              </Button>
            </Space.Compact>
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!pwdUser}
        title={translate('ui.modify_panel_account')}
        width={480}
        maskClosable={false}
        confirmLoading={saving}
        okText={translate('ui.save_2')}
        onCancel={() => setPwdUser(null)}
        onOk={() => pwdForm.submit()}
        destroyOnClose
      >
        <Form
          {...MODAL_FORM_PROPS}
          form={pwdForm}
          onFinish={(v) => void handleEditUser(v)}
        >
          <Form.Item
            label={translate('ui.username')}
            name="username"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_a_username'),
              },
              {
                pattern: /^[a-zA-Z0-9_.-]{3,32}$/,
                message: translate(
                  'ui.please_enter_3_to_32_bit_letters_numbers',
                ),
              },
            ]}
          >
            <Input maxLength={32} autoComplete="off" />
          </Form.Item>
          <Form.Item label={translate('ui.new_password')}>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item
                name="password"
                noStyle
                rules={[
                  {
                    validator: (_, value: string) =>
                      !value || validPassword(value)
                        ? Promise.resolve()
                        : Promise.reject(
                            new Error(
                              translate(
                                'ui.use_at_least_8_characters_with_letters_and',
                              ),
                            ),
                          ),
                  },
                ]}
              >
                <Input.Password
                  placeholder={translate(
                    'ui.leave_empty_for_original_password',
                  )}
                  autoComplete="new-password"
                />
              </Form.Item>
              <Button
                onClick={() => {
                  const pwd = randomPassword();
                  pwdForm.setFieldsValue({ password: pwd, confirm: pwd });
                }}
              >
                {translate('ui.random_generate')}
              </Button>
            </Space.Compact>
          </Form.Item>
          <Form.Item
            label={translate('ui.confirm_password')}
            name="confirm"
            dependencies={['password']}
            rules={[
              ({ getFieldValue }) => ({
                validator: (_, value) =>
                  (value || '') === (getFieldValue('password') || '')
                    ? Promise.resolve()
                    : Promise.reject(
                        new Error(translate('ui.the_passwords_do_not_match')),
                      ),
              }),
            ]}
          >
            <Input.Password
              placeholder={translate('ui.please_enter_a_new_password_again')}
              autoComplete="new-password"
            />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!permUser}
        title={translate(
          'ui.permission_configuration',
          permUser?.username ?? '',
        )}
        width={560}
        maskClosable={false}
        confirmLoading={saving}
        okText={translate('ui.save_2')}
        onCancel={() => setPermUser(null)}
        onOk={() => permForm.submit()}
        destroyOnClose
      >
        <Form
          {...MODAL_FORM_PROPS}
          form={permForm}
          onFinish={(v) => void handleSavePermissions(v)}
        >
          <Form.Item
            label={translate('ui.role')}
            name="role"
            rules={[
              {
                required: true,
                message: translate('ui.please_select_the_character'),
              },
            ]}
          >
            <Select
              options={ROLE_OPTIONS}
              onChange={(val: PanelRole) => {
                permForm.setFieldValue(
                  'modules',
                  val === 'admin' ? ALL_MODULE_KEYS : [],
                );
                if (showNodeGrants) {
                  const userGrantIds =
                    (grantsQuery.data?.users ?? []).find(
                      (u) => u.userId === permUser?.id,
                    )?.nodeIds ?? [];
                  permForm.setFieldValue(
                    'nodeIds',
                    val === 'admin'
                      ? remoteNodes.map((n) => n.id)
                      : userGrantIds,
                  );
                }
              }}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.module_permissions')}
            name="modules"
            extra={
              permRole === 'admin'
                ? translate(
                    'ui.administrator_defaults_to_have_all_module_reading_and',
                  )
                : translate('ui.server_file_permission_hint')
            }
          >
            <Checkbox.Group
              disabled={permRole === 'admin'}
              style={{ width: '100%' }}
            >
              <Flex wrap="wrap" gap={8}>
                {PERMISSION_MODULES.map((m) => (
                  <Checkbox
                    key={m.value}
                    value={m.value}
                    style={{ width: 112, marginInlineStart: 0 }}
                  >
                    {m.label}
                  </Checkbox>
                ))}
              </Flex>
            </Checkbox.Group>
          </Form.Item>
          {showNodeGrants && (
            <Form.Item
              label={translate('ui.node_grants_title')}
              extra={
                permRole === 'admin'
                  ? translate('ui.node_grants_admin_all_hint')
                  : translate('ui.node_grants_user_hint')
              }
            >
              {permRole !== 'admin' && (
                <Space size={8} style={{ marginBottom: 6 }}>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0, height: 'auto' }}
                    onClick={() =>
                      permForm.setFieldValue(
                        'nodeIds',
                        remoteNodes.map((n) => n.id),
                      )
                    }
                  >
                    {translate('ui.select_all')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0, height: 'auto' }}
                    onClick={() => permForm.setFieldValue('nodeIds', [])}
                  >
                    {translate('ui.clear_3')}
                  </Button>
                </Space>
              )}
              <Form.Item name="nodeIds" noStyle>
                <Checkbox.Group
                  disabled={permRole === 'admin'}
                  style={{ width: '100%' }}
                >
                  <Space
                    direction="vertical"
                    size={6}
                    style={{ width: '100%' }}
                  >
                    {remoteNodes.map((n) => (
                      <Checkbox key={n.id} value={n.id}>
                        <Space size={6} wrap>
                          <span>{n.name}</span>
                          <Tag
                            color={nodeEnvTagColor(n.envTag)}
                            style={{ marginInlineEnd: 0 }}
                          >
                            {nodeEnvLabel(n.envTag)}
                          </Tag>
                          <Typography.Text
                            type="secondary"
                            style={{ fontSize: 12 }}
                          >
                            {n.endpoint}
                          </Typography.Text>
                        </Space>
                      </Checkbox>
                    ))}
                  </Space>
                </Checkbox.Group>
              </Form.Item>
            </Form.Item>
          )}
        </Form>
      </Modal>
    </>
  );
}
