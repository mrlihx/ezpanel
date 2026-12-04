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

const ROLE_OPTIONS: { value: PanelRole; label: string }[] = [
  { value: 'admin', label: '管理员' },
  { value: 'user', label: '普通用户' },
];

const ROLE_LABELS: Record<PanelRole, { label: string; color: string }> = {
  admin: { label: '管理员', color: 'gold' },
  user: { label: '普通用户', color: 'blue' },
};

export const PERMISSION_MODULES: { value: string; label: string }[] = [
  { value: 'website', label: '网站管理' },
  { value: 'certificate', label: 'SSL 证书' },
  { value: 'database', label: '数据库' },
  { value: 'phpmyadmin', label: 'phpMyAdmin' },
  { value: 'docker', label: 'Docker' },
  { value: 'file', label: '文件管理' },
  { value: 'waf', label: 'WAF 防火墙' },
  { value: 'sitemonitor', label: '网站监控' },
  { value: 'security', label: '系统安全' },
  { value: 'apps', label: '软件商店' },
  { value: 'plugins', label: '插件' },
  { value: 'cron', label: '计划任务' },
  { value: 'terminal', label: '终端' },
  { value: 'tools', label: '系统工具' },
  { value: 'oplog', label: '操作日志' },
  { value: 'settings', label: '面板设置' },
  { value: 'alerts', label: '告警通知' },
  { value: 'sysinfo', label: '系统信息' },
  { value: 'backup', label: '备份管理' },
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
  const usersQuery = useQuery({
    queryKey: ['panel-users'],
    queryFn: listUsers,
    enabled: open,
  });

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
    await queryClient.invalidateQueries({ queryKey: ['panel-users'] });
  }

  async function handleToggleStatus(record: PanelUser) {
    if (record.isSystem || record.username === currentUsername) return;
    setTogglingId(record.id);
    try {
      await updateUserStatus(record.id, !record.enabled);
      await refreshUsers();
      message.success(record.enabled ? '账号已停用' : '账号已启用');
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
      message.success('用户已添加');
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
        self && values.password ? '账号已更新，请重新登录' : '账号已更新',
      );
      setPwdUser(null);
      pwdForm.resetFields();
      if (self && !values.password) setUser(await me());
      await refreshUsers();
    } finally {
      setSaving(false);
    }
  }

  async function handleSavePermissions(values: {
    role: PanelRole;
    modules?: string[];
  }) {
    if (!permUser) return;
    setSaving(true);
    try {
      const modules = values.modules ?? [];
      const permissions =
        values.role === 'admin' || modules.length === ALL_MODULE_KEYS.length
          ? '*'
          : modules.join(',');
      await updateUserPermissions(permUser.id, {
        role: values.role,
        permissions,
      });
      await refreshUsers();
      message.success('权限已保存');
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
      ['panel-users'],
      (row) => row.id === record.id,
    );
    message.success('账号已删除');
  }

  return (
    <>
      <Modal
        open={open}
        title="面板账号管理"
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
            管理系统登录账号、角色与模块访问权限。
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
            添加用户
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
              title: '用户名',
              dataIndex: 'username',
              key: 'username',
              render: (username: string, record) => (
                <Space size={6}>
                  <span>{username}</span>
                  {record.isSystem && <Tag>默认账号</Tag>}
                  {username === currentUsername && <Tag color="blue">当前</Tag>}
                </Space>
              ),
            },
            {
              title: '角色',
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
              title: '状态',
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
                    {enabled ? '启用' : '停用'}
                  </Tag>
                );
                if (locked) {
                  return (
                    <Tooltip
                      title={
                        record.isSystem
                          ? '系统默认账号不可停用'
                          : '当前登录账号不可停用'
                      }
                    >
                      {tag}
                    </Tooltip>
                  );
                }
                return (
                  <Tooltip title={enabled ? '点击停用账号' : '点击启用账号'}>
                    {tag}
                  </Tooltip>
                );
              },
            },
            {
              title: '操作',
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
                      修改
                    </Button>
                    <Button
                      type="link"
                      size="small"
                      disabled={record.isSystem}
                      onClick={() => {
                        const selected =
                          !record.permissions || record.permissions === '*'
                            ? ALL_MODULE_KEYS
                            : record.permissions
                                .split(',')
                                .map((s) => s.trim())
                                .filter(Boolean);
                        permForm.setFieldsValue({
                          role: record.role === 'admin' ? 'admin' : 'user',
                          modules: selected,
                        });
                        setPermUser(record);
                      }}
                    >
                      权限
                    </Button>
                    <Popconfirm
                      title={`确定删除账号「${record.username}」？`}
                      description="删除后该账号的会话和 API 令牌将全部失效。"
                      okText="删除"
                      okButtonProps={{ danger: true }}
                      cancelText="取消"
                      disabled={record.isSystem || isSelf}
                      onConfirm={() => void handleDeleteUser(record)}
                    >
                      <Button
                        type="link"
                        size="small"
                        danger
                        disabled={record.isSystem || isSelf}
                      >
                        删除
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
        title="添加用户"
        width={480}
        maskClosable={false}
        confirmLoading={saving}
        okText="确定"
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
            label="角色"
            name="role"
            rules={[{ required: true, message: '请选择角色' }]}
          >
            <Select options={ROLE_OPTIONS} />
          </Form.Item>
          <Form.Item
            label="用户名"
            name="username"
            rules={[
              { required: true, message: '请输入用户名' },
              {
                pattern: /^[a-zA-Z0-9_][a-zA-Z0-9_.-]{2,31}$/,
                message: '3至32位字母、数字或_.-，首位为字母、数字或下划线',
              },
            ]}
          >
            <Input
              placeholder="请输入用户名"
              autoComplete="off"
              maxLength={32}
            />
          </Form.Item>
          <Form.Item label="密码" required>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item
                name="password"
                noStyle
                rules={[
                  { required: true, message: '请输入密码' },
                  {
                    validator: (_, value: string) =>
                      !value || validPassword(value)
                        ? Promise.resolve()
                        : Promise.reject(
                            new Error('至少8个字符，包含字母和数字'),
                          ),
                  },
                ]}
              >
                <Input.Password
                  placeholder="至少8位，含字母和数字"
                  autoComplete="new-password"
                />
              </Form.Item>
              <Button
                onClick={() =>
                  addForm.setFieldValue('password', randomPassword())
                }
              >
                随机生成
              </Button>
            </Space.Compact>
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!pwdUser}
        title="修改面板账号"
        width={480}
        maskClosable={false}
        confirmLoading={saving}
        okText="保存"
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
            label="用户名"
            name="username"
            rules={[
              { required: true, message: '请输入用户名' },
              {
                pattern: /^[a-zA-Z0-9_.-]{3,32}$/,
                message: '请输入3至32位字母、数字或_.-',
              },
            ]}
          >
            <Input maxLength={32} autoComplete="off" />
          </Form.Item>
          <Form.Item label="新密码">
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
                            new Error('至少8个字符，包含字母和数字'),
                          ),
                  },
                ]}
              >
                <Input.Password
                  placeholder="留空保留原密码"
                  autoComplete="new-password"
                />
              </Form.Item>
              <Button
                onClick={() => {
                  const pwd = randomPassword();
                  pwdForm.setFieldsValue({ password: pwd, confirm: pwd });
                }}
              >
                随机生成
              </Button>
            </Space.Compact>
          </Form.Item>
          <Form.Item
            label="确认密码"
            name="confirm"
            dependencies={['password']}
            rules={[
              ({ getFieldValue }) => ({
                validator: (_, value) =>
                  (value || '') === (getFieldValue('password') || '')
                    ? Promise.resolve()
                    : Promise.reject(new Error('两次输入的密码不一致')),
              }),
            ]}
          >
            <Input.Password
              placeholder="请再次输入新密码"
              autoComplete="new-password"
            />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!permUser}
        title={`权限配置：${permUser?.username ?? ''}`}
        width={560}
        maskClosable={false}
        confirmLoading={saving}
        okText="保存"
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
            label="角色"
            name="role"
            rules={[{ required: true, message: '请选择角色' }]}
          >
            <Select
              options={ROLE_OPTIONS}
              onChange={(val: PanelRole) => {
                if (val === 'admin') {
                  permForm.setFieldValue('modules', ALL_MODULE_KEYS);
                }
              }}
            />
          </Form.Item>
          <Form.Item
            label="模块权限"
            name="modules"
            extra={
              permRole === 'admin'
                ? '管理员默认拥有全部模块读写权限。'
                : '勾选该普通用户允许访问和管理的功能模块。'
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
        </Form>
      </Modal>
    </>
  );
}
