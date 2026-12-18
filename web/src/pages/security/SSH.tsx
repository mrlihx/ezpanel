import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useParams } from 'react-router-dom';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import { SSHProtection } from './Fail2banProtection';
import { SSHLoginAlert } from './SSHLoginAlert';
import { useRef, useState, type ComponentRef } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Divider,
  Form,
  Input,
  InputNumber,
  Modal,
  Row,
  Select,
  Space,
  Switch,
  Tabs,
  Tag,
  Typography,
  theme,
  Grid,
} from 'antd';
import { RotateCw } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { removeCachedRows } from '../../utils/removeCachedRows';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  sshState,
  saveSSH,
  sshService,
  sshUsers,
  createSSHUser,
  deleteSSHUser,
  changeSSHPassword,
  sshKeys,
  generateSSHKey,
  type SSHState,
  type SSHUser,
} from '../../api/security';
import { sshLogSummary } from '../../api/oplog';
import { SSHLogs } from '../oplog/Sources';
import '../oplog/logs.css';
import { LAYOUT, MONO_FONT } from '../../styles/tokens';
import { saveBlob } from '../../utils/download';
function randomPassword() {
  const data = crypto.getRandomValues(new Uint8Array(20));
  const alphabet =
    'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%';
  return Array.from(data, (value) => alphabet[value % alphabet.length]).join(
    '',
  );
}
function downloadKeys(name: string, content: string) {
  saveBlob(content, `${name}-ed25519`);
}
export default function SSH() {
  const { modal, message } = App.useApp();
  const { token } = theme.useToken();
  const query = useQuery({ queryKey: ['security-ssh'], queryFn: sshState });
  const logs = useQuery({
    queryKey: ['ssh-login-logs', 'summary'],
    queryFn: ({ signal }) => sshLogSummary(signal),
  });
  const [working, setWorking] = useState(false);
  const [keys, setKeys] = useState<string>();
  const { view } = useParams();
  const route = useRoutedTab('ssh', '/security/ssh', view, [
    'settings',
    'users',
    'logs',
  ]);
  const tab = route.tab;
  const [logView, setLogView] = useState({ status: 'all', id: 0 });
  const [password, setPassword] = useState<{ name: string; value: string }>();
  const summary = logs.data?.summary;
  const count = (success: boolean) =>
    (success ? summary?.all.success : summary?.all.failed) ?? 0;
  const empty = { success: 0, failed: 0 };
  const periods = [
    { name: t('ui.today'), ...(summary?.today ?? empty) },
    { name: t('ui.yesterday'), ...(summary?.yesterday ?? empty) },
    { name: t('ui.last_7_days'), ...(summary?.last7d ?? empty) },
  ];
  if (route.invalid) return <RouteNotFound back="/security/ssh" />;
  return (
    <>
      {query.error && (
        <Alert
          type="error"
          message={query.error.message}
          action={
            <Button onClick={() => void query.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <div className="security-ssh-summary">
        <Card
          title={translate('ui.ssh_services')}
          extra={
            <Switch
              checked={query.data?.running ?? false}
              disabled={!query.data}
              loading={working}
              onChange={(enabled) =>
                modal.confirm({
                  title: enabled
                    ? translate('ui.open_ssh_service')
                    : translate('ui.shut_down_ssh_services'),
                  content: enabled
                    ? undefined
                    : translate('ui.the_ssh_listening_will_be_stopped_and_the'),
                  onOk: async () => {
                    setWorking(true);
                    try {
                      await sshService(enabled);
                      await query.refetch();
                      message.success(
                        translate('ui.ssh_service_status_updated'),
                      );
                    } finally {
                      setWorking(false);
                    }
                  },
                })
              }
            />
          }
        >
          <Tag color={query.data?.running ? 'success' : 'default'}>
            {query.data?.running
              ? translate('ui.ssh_service_enabled')
              : translate('ui.ssh_service_stopped')}
          </Tag>
          <Typography.Paragraph style={{ marginTop: 16, marginBottom: 0 }}>
            {translate('ui.current_status_2')}
            {query.isPending
              ? translate('ui.reading_3')
              : query.data?.running
                ? translate('ui.running_2')
                : translate('ui.stopped')}
          </Typography.Paragraph>
        </Card>
        <Card loading={logs.isPending}>
          {logs.error && <Alert type="error" message={logs.error.message} />}
          <div className="security-ssh-counts">
            {[true, false].map((success) => (
              <button
                type="button"
                key={String(success)}
                className="security-ssh-total"
                aria-label={
                  success
                    ? translate('ui.view_ssh_login_successfully')
                    : translate('ui.view_ssh_login_failed')
                }
                onClick={() => {
                  setLogView((view) => ({
                    status: String(success),
                    id: view.id + 1,
                  }));
                  void route.selectTab('logs');
                }}
                style={{
                  color: success ? token.colorSuccess : token.colorError,
                  background: success
                    ? token.colorSuccessBg
                    : token.colorErrorBg,
                  borderColor: success
                    ? token.colorSuccessBorder
                    : token.colorErrorBorder,
                }}
              >
                <Typography.Text
                  strong
                  style={{ display: 'block', fontSize: 24, color: 'inherit' }}
                >
                  {logs.data ? count(success) : '—'}
                </Typography.Text>
                <Typography.Text>
                  {success
                    ? translate('ui.ssh_login_successfully')
                    : translate('ui.ssh_failed_to_try')}
                </Typography.Text>
              </button>
            ))}
            <div className="security-ssh-periods">
              {periods.map((row) => (
                <div className="security-ssh-period" key={row.name}>
                  <span>{row.name}</span>
                  <div
                    className="security-ssh-bar"
                    style={{ background: token.colorFillSecondary }}
                  >
                    <span
                      style={{
                        width: `${(100 * row.success) / (row.success + row.failed || 1)}%`,
                        background: token.colorSuccess,
                      }}
                    />
                    <span
                      style={{
                        width: `${(100 * row.failed) / (row.success + row.failed || 1)}%`,
                        background: token.colorError,
                      }}
                    />
                  </div>
                  <Space size={6}>
                    <Typography.Text type="success">
                      {logs.data ? row.success : '—'}
                    </Typography.Text>
                    <Typography.Text type="danger">
                      {logs.data ? row.failed : '—'}
                    </Typography.Text>
                  </Space>
                </div>
              ))}
            </div>
          </div>
          <Typography.Text type="secondary">
            {translate('ui.statistical_scope')}
            {logs.data?.scope ??
              translate('ui.sign_in_events_in_the_last_5_000')}
            。
          </Typography.Text>
        </Card>
      </div>
      <Card>
        <Tabs
          activeKey={tab}
          onChange={route.selectTab}
          destroyOnHidden
          items={[
            {
              key: 'settings',
              label: translate('ui.general_settings_2'),
              children: query.data && (
                <BasicSettings
                  key={query.data.revision}
                  data={query.data}
                  refresh={() => void query.refetch()}
                  onKeys={() => setKeys('root')}
                />
              ),
            },
            {
              key: 'users',
              label: translate('ui.ssh_account_management'),
              children: (
                <Accounts
                  onKeys={setKeys}
                  onPassword={(name) => setPassword({ name, value: '' })}
                />
              ),
            },
            {
              key: 'logs',
              label: translate('ui.ssh_login'),
              children: (
                <SSHLogs
                  key={logView.id}
                  initialStatus={logView.status}
                  tableClassName="security-data-table"
                />
              ),
            },
          ]}
        />
      </Card>
      {keys && (
        <KeysModal key={keys} name={keys} onClose={() => setKeys(undefined)} />
      )}
      {password && (
        <PasswordModal
          target={password}
          onClose={() => setPassword(undefined)}
        />
      )}
    </>
  );
}
function BasicSettings({
  data,
  refresh,
  onKeys,
}: {
  data: SSHState;
  refresh: () => void;
  onKeys: () => void;
}) {
  const { modal, message } = App.useApp();
  const [form] = Form.useForm();
  const [saving, setSaving] = useState(false);
  const [password, setPassword] = useState('');
  const pubkeyEnabled =
    Form.useWatch('pubkey', form) ?? data.values.pubkeyauthentication === 'yes';
  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card title={translate('ui.ssh_foundation_settings')} size="small">
        <Form
          form={form}
          layout="vertical"
          initialValues={{
            password: data.values.passwordauthentication === 'yes',
            pubkey: data.values.pubkeyauthentication === 'yes',
            port: Number(data.values.port.split(',')[0]),
            rootLogin: data.values.permitrootlogin,
          }}
          onFinish={(values) =>
            modal.confirm({
              title: translate('ui.save_and_apply_ssh_settings'),
              content: data.socketActivated
                ? translate(
                    'ui.the_port_is_currently_activated_using_socket_and',
                  )
                : translate(
                    'ui.checks_the_configuration_before_saving_and_reloads_ssh',
                  ),
              onOk: async () => {
                setSaving(true);
                try {
                  const result = await saveSSH({
                    ...values,
                    revision: data.revision,
                  });
                  refresh();
                  if (result.keyGenerated) onKeys();
                  message.success(translate('ui.ssh_settings_saved'));
                } finally {
                  setSaving(false);
                }
              },
            })
          }
        >
          <Row gutter={24}>
            <Col xs={24} md={12}>
              <Form.Item
                name="password"
                label={translate('ui.ssh_password_login')}
                valuePropName="checked"
              >
                <Switch />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item
                name="pubkey"
                label={translate('ui.ssh_key_login')}
                valuePropName="checked"
              >
                <Switch />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item
            name="port"
            label={translate('ui.ssh_port_2')}
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_ssh_port'),
              },
            ]}
          >
            <InputNumber
              min={1}
              max={65535}
              style={{ width: 260, maxWidth: '100%' }}
            />
          </Form.Item>
          <Form.Item
            name="rootLogin"
            label={translate('ui.root_login_settings')}
            rules={[{ required: true }]}
          >
            <Select
              style={{ width: 400, maxWidth: '100%' }}
              options={[
                {
                  value: 'yes',
                  label: translate('ui.yes_allow_password_and_key_login'),
                },
                {
                  value: 'prohibit-password',
                  label: translate(
                    'ui.prohibit_password_only_key_login_is_allowed',
                  ),
                },
                {
                  value: 'forced-commands-only',
                  label: translate(
                    'ui.forced_committees_only_allowed_restricted_command_keys_only',
                  ),
                },
                { value: 'no', label: translate('ui.no_no_root_login') },
              ]}
            />
          </Form.Item>
          <Space>
            <Button type="primary" htmlType="submit" loading={saving}>
              {translate('ui.save_settings')}
            </Button>
            <Button
              icon={<RotateCw size={15} strokeWidth={1.9} />}
              disabled={saving}
              onClick={refresh}
            >
              {translate('ui.refresh_2')}
            </Button>
          </Space>
        </Form>
        <Typography.Paragraph
          type="secondary"
          style={{ marginTop: 16, marginBottom: 0 }}
        >
          {translate('ui.when_you_open_the_key_login_and_save')}
        </Typography.Paragraph>
      </Card>
      <Card title={translate('ui.root_settings')} size="small">
        <Typography.Paragraph strong>
          {translate('ui.root_password_2')}
        </Typography.Paragraph>
        <Space wrap style={{ width: '100%' }}>
          <Space.Compact style={{ width: 382, maxWidth: '100%' }}>
            <Input.Password
              style={{ flex: 1, minWidth: 0 }}
              autoComplete="new-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              placeholder={translate(
                'ui.please_enter_a_new_password_at_least_8',
              )}
            />
            <Button
              icon={<RotateCw size={15} strokeWidth={1.9} />}
              aria-label={translate('ui.generate_random_password')}
              onClick={() => setPassword(randomPassword())}
            />
          </Space.Compact>
          <Button
            type="primary"
            disabled={password.length < 8}
            onClick={() => {
              if (password.length < 8) {
                message.warning(translate('ui.use_at_least_8_characters'));
                return;
              }
              modal.confirm({
                title: translate('ui.confirm_changes_to_root_password'),
                content: translate(
                  'ui.the_linux_system_root_account_password_will_be',
                ),
                okText: translate('ui.confirm_changes'),
                cancelText: translate('ui.cancel_2'),
                onOk: async () => {
                  await changeSSHPassword('root', password);
                  setPassword('');
                  message.success(
                    translate('ui.root_password_changed_save_the_new_password'),
                  );
                },
              });
            }}
          >
            {translate('ui.reset_2')}
          </Button>
        </Space>
        {pubkeyEnabled && (
          <>
            <Divider />
            <Typography.Paragraph strong>
              {translate('ui.root_key')}
            </Typography.Paragraph>
            <Space wrap>
              <Button type="primary" onClick={onKeys}>
                {translate('ui.view_keys')}
              </Button>
              <Button
                onClick={async () => {
                  const key = await sshKeys('root');
                  if (key.privateKey) downloadKeys('root', key.privateKey);
                  else onKeys();
                }}
              >
                {translate('ui.download_3')}
              </Button>
            </Space>
            <Typography.Paragraph
              type="secondary"
              style={{ marginTop: 12, marginBottom: 0 }}
            >
              {translate('ui.ed25519_enters_the_private_key_and_saves_it')}
            </Typography.Paragraph>
          </>
        )}
      </Card>
      <SSHLoginAlert />
      <SSHProtection port={Number(data.values.port.split(',')[0]) || 22} />
    </Space>
  );
}
function Accounts({
  onKeys,
  onPassword,
}: {
  onKeys: (name: string) => void;
  onPassword: (name: string) => void;
}) {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const query = useQuery({
    queryKey: ['security-ssh-users'],
    queryFn: sshUsers,
  });
  const [adding, setAdding] = useState(false);
  const [working, setWorking] = useState(false);
  const [form] = Form.useForm();
  return (
    <>
      <div className="security-toolbar">
        <Button
          type="primary"
          onClick={() => {
            form.resetFields();
            form.setFieldsValue({
              shell: '/bin/bash',
              password: randomPassword(),
            });
            setAdding(true);
          }}
        >
          {translate('ui.add_account')}
        </Button>
        <Button
          icon={<RotateCw size={15} strokeWidth={1.9} />}
          aria-label={translate('ui.refresh_ssh_account')}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        />
      </div>
      {query.error && <Alert type="error" message={query.error.message} />}
      <ContentSizedTable<SSHUser>
        className="security-data-table"
        fillColumn="home"
        rowKey="name"
        size="middle"
        dataSource={query.data?.list ?? []}
        loading={query.isLoading}
        columns={[
          {
            title: translate('ui.account_number'),
            dataIndex: 'name',
            width: 160,
            ellipsis: true,
          },
          { title: 'UID', dataIndex: 'uid', width: 72 },
          {
            title: translate('ui.home_directory'),
            dataIndex: 'home',
            ellipsis: true,
          },
          {
            title: translate('ui.login_shell'),
            dataIndex: 'shell',
            width: 160,
            ellipsis: true,
          },
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            fixed: fixedActions,
            render: (_, row) => (
              <Space size={12}>
                <Button
                  type="link"
                  size="small"
                  onClick={() => onPassword(row.name)}
                >
                  {translate('ui.change_password_2')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  onClick={() => onKeys(row.name)}
                >
                  {translate('ui.key')}
                </Button>
                {!row.system && (
                  <Button
                    type="link"
                    size="small"
                    danger
                    onClick={() => {
                      let confirmation = '';
                      let removeHome = false;
                      modal.confirm({
                        title: translate('ui.delete_ssh_account', row.name),
                        content: (
                          <Space direction="vertical">
                            <Typography.Text>
                              {translate(
                                'ui.enter_the_full_account_number_confirmation_the_account',
                              )}
                            </Typography.Text>
                            <Input
                              onChange={(event) => {
                                confirmation = event.target.value;
                              }}
                              placeholder={row.name}
                            />
                            <Switch
                              checkedChildren={translate(
                                'ui.delete_home_directory',
                              )}
                              unCheckedChildren={translate(
                                'ui.keep_home_directory',
                              )}
                              onChange={(value) => {
                                removeHome = value;
                              }}
                            />
                          </Space>
                        ),
                        onOk: async () => {
                          if (confirmation !== row.name) {
                            void message.info(
                              translate('ui.enter_the_full_account_name'),
                            );
                            throw new Error(
                              translate('ui.the_account_name_does_not_match'),
                            );
                          }
                          await deleteSSHUser(
                            row.name,
                            confirmation,
                            removeHome,
                          );
                          await removeCachedRows<SSHUser>(
                            client,
                            ['security-ssh-users'],
                            (item) => item.name === row.name,
                          );
                          message.success(translate('ui.account_deleted'));
                        },
                      });
                    }}
                  >
                    {translate('ui.delete_3')}
                  </Button>
                )}
              </Space>
            ),
          },
        ]}
      />
      <Modal
        open={adding}
        title={translate('ui.add_ssh_account')}
        maskClosable={false}
        confirmLoading={working}
        onCancel={() => setAdding(false)}
        onOk={async () => {
          const values = await form.validateFields();
          setWorking(true);
          try {
            await createSSHUser(values);
            setAdding(false);
            await query.refetch();
            message.success(translate('ui.account_created'));
          } finally {
            setWorking(false);
          }
        }}
      >
        <Form form={form} layout="vertical">
          <Form.Item
            name="name"
            label={translate('ui.account_number')}
            rules={[
              { required: true },
              {
                pattern: /^[a-z_][a-z0-9_-]{0,31}$/,
                message: translate(
                  'ui.use_lowercase_letters_numbers_underlineds_or_short_lines',
                ),
              },
            ]}
          >
            <Input autoComplete="off" />
          </Form.Item>
          <Form.Item
            name="password"
            label={translate('ui.password')}
            rules={[
              {
                required: true,
                min: 8,
                message: translate('ui.password_at_least_8_characters'),
              },
            ]}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item name="shell" label={translate('ui.login_shell')}>
            <Select
              options={[
                { value: '/bin/bash', label: '/bin/bash' },
                { value: '/bin/sh', label: '/bin/sh' },
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
function PasswordModal({
  target,
  onClose,
}: {
  target: { name: string; value: string };
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const [value, setValue] = useState(target.value);
  const [saving, setSaving] = useState(false);
  return (
    <Modal
      open
      title={translate('ui.reset_password', target.name)}
      maskClosable={false}
      onCancel={onClose}
      confirmLoading={saving}
      okButtonProps={{ disabled: value.length < 8 }}
      onOk={async () => {
        setSaving(true);
        try {
          await changeSSHPassword(target.name, value);
          message.success(
            translate(
              'ui.system_account_password_changed_save_the_new_password',
            ),
          );
          onClose();
        } finally {
          setSaving(false);
        }
      }}
    >
      <Typography.Paragraph>
        {translate('ui.changes_are_made_to_the_linux_system_account')}
      </Typography.Paragraph>
      <Space.Compact style={{ width: '100%' }}>
        <Input.Password
          autoComplete="new-password"
          value={value}
          onChange={(event) => setValue(event.target.value)}
        />
        <Button
          icon={<RotateCw size={15} strokeWidth={1.9} />}
          aria-label={translate('ui.generate_random_password')}
          onClick={() => setValue(randomPassword())}
        />
      </Space.Compact>
    </Modal>
  );
}
function KeysModal({ name, onClose }: { name: string; onClose: () => void }) {
  const { message, modal } = App.useApp();
  const query = useQuery({
    queryKey: ['security-ssh-keys', name],
    queryFn: () => sshKeys(name),
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const [saving, setSaving] = useState(false);
  const [generatedKey, setGeneratedKey] = useState<string>();
  const input = useRef<ComponentRef<typeof Input.TextArea>>(null);
  const privateKey = generatedKey ?? query.data?.privateKey ?? '';
  const generate = async () => {
    setSaving(true);
    try {
      const result = await generateSSHKey(name, !!privateKey);
      setGeneratedKey(result.privateKey);
      message.success(
        translate('ui.ed25519_key_generated_please_save_download'),
      );
    } finally {
      setSaving(false);
    }
  };
  return (
    <Modal
      open
      title={translate('ui.ssh_key_login_2', name === 'root' ? 'Root' : name)}
      width={LAYOUT.shellWidth}
      maskClosable={false}
      onCancel={onClose}
      footer={null}
    >
      {query.error && <Alert type="error" message={query.error.message} />}
      <Input.TextArea
        ref={input}
        style={{ fontFamily: MONO_FONT }}
        rows={12}
        readOnly
        aria-label={translate('ui.ed25519_login_private_key', name)}
        value={privateKey}
        placeholder={
          query.isPending
            ? translate('ui.reading_key')
            : translate('ui.no_key_has_been_generated_for_the_panel')
        }
      />
      <Space wrap style={{ marginTop: 16 }}>
        <Button
          type="primary"
          disabled={!privateKey || saving}
          onClick={() => {
            const area = input.current?.resizableTextArea?.textArea;
            if (!area) return;
            area.select();
            if (document.execCommand('copy'))
              message.success(translate('ui.secret_copied'));
            else
              message.info(translate('ui.copy_the_selected_secret_manually'));
          }}
        >
          {translate('ui.copy_2')}
        </Button>
        <Button
          type="primary"
          disabled={!privateKey || saving}
          onClick={() => downloadKeys(name, privateKey)}
        >
          {translate('ui.download_3')}
        </Button>
        <Button
          loading={saving}
          disabled={!query.data}
          onClick={() => {
            if (!privateKey) void generate();
            else
              modal.confirm({
                title: translate('ui.regeneration_ed25519_key'),
                content: translate(
                  'ui.the_old_panel_login_key_will_expire_immediately',
                ),
                onOk: generate,
              });
          }}
        >
          {privateKey
            ? translate('ui.regenerated')
            : translate('ui.generate_keys')}
        </Button>
      </Space>
    </Modal>
  );
}
