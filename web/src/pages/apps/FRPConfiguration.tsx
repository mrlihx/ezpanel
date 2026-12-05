import { t as translate } from '../../i18n';
import { lazy, Suspense, useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Skeleton,
  Space,
  Switch,
  Table,
  Tabs,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import {
  frpConfig,
  saveFRPConfig,
  type FRPConfig,
  type FRPProxy,
  type FRPRole,
} from '../../api/frp';
const CodeEditor = lazy(() => import('../../components/CodeEditor'));
const proxyTypes = ['tcp', 'udp', 'http', 'https'];

type Props = {
  role: FRPRole;
  busy: boolean;
  onDirty: (value: boolean) => void;
};
export default function FRPConfiguration({ role, busy, onDirty }: Props) {
  const { modal, message } = App.useApp();
  const [tab, setTab] = useState('visual');
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [raw, setRaw] = useState<string>();
  const [form] = Form.useForm();
  const query = useQuery({
    queryKey: ['frp-config', role],
    queryFn: () => frpConfig(role),
  });
  const markDirty = (value: boolean) => {
    setDirty(value);
    onDirty(value);
  };
  useEffect(() => () => onDirty(false), [onDirty]);
  const changeTab = (value: string) => {
    const change = () => {
      markDirty(false);
      setRaw(undefined);
      setTab(value);
    };
    if (dirty)
      modal.confirm({
        title: translate('ui.discard_unsaved_settings'),
        onOk: change,
      });
    else change();
  };
  async function save(mode: 'visual' | 'raw') {
    if (!query.data) return;
    let data: { content?: string; values?: Record<string, unknown> };
    if (mode === 'raw') data = { content: raw ?? query.data.content };
    else {
      const fields = await form.validateFields();
      const { allowPorts, ...values } = fields;
      if (role === 'frps')
        values.allowPorts = String(allowPorts ?? '')
          .split(/[\s,，]+/)
          .filter(Boolean)
          .map((text) => {
            const ports = text.split('-').map(Number);
            return ports.length === 1
              ? { single: ports[0] }
              : { start: ports[0], end: ports[1] };
          });
      data = { values };
    }
    setSaving(true);
    try {
      const result = await saveFRPConfig(role, {
        revision: query.data.revision,
        ...data,
      });
      message.success(
        result.mode === 'reload'
          ? translate('ui.saved_and_remounted_proxy_configuration')
          : result.mode === 'restart'
            ? translate('ui.saved_and_restarted_service')
            : translate('ui.saved_effective_on_startup'),
      );
      markDirty(false);
      setRaw(undefined);
      await query.refetch();
    } finally {
      setSaving(false);
    }
  }
  if (query.isPending) return <Skeleton active />;
  if (!query.data)
    return (
      <Alert
        type="error"
        message={
          query.error?.message ?? translate('ui.configure_reading_failed')
        }
      />
    );
  return (
    <div className="frp-configuration">
      <Tabs
        activeKey={tab}
        onChange={changeTab}
        items={[
          { key: 'visual', label: translate('ui.service_configuration') },
          { key: 'raw', label: translate('ui.profile') },
        ]}
      />
      <Typography.Text code copyable>
        {query.data.path}
      </Typography.Text>
      {tab === 'raw' ? (
        <>
          <Typography.Text type="secondary">
            {translate(
              'ui.saves_the_pre_validation_configuration_frps_and_changes',
            )}
          </Typography.Text>
          <div className="frp-editor">
            <Suspense fallback={<Skeleton active />}>
              <CodeEditor
                path={query.data.path}
                value={raw ?? query.data.content}
                onChange={(value) => {
                  setRaw(value);
                  markDirty(value !== query.data?.content);
                }}
              />
            </Suspense>
          </div>
          <div className="frp-config-actions">
            <Button
              type="primary"
              loading={saving}
              disabled={busy || !dirty}
              onClick={() => void save('raw')}
            >
              {translate('ui.save_profile')}
            </Button>
          </div>
        </>
      ) : (
        <>
          <FRPVisual
            key={query.data.revision}
            role={role}
            config={query.data}
            form={form}
            disabled={busy || saving}
            onChange={() => markDirty(true)}
          />
          <div className="frp-config-actions">
            <Button
              type="primary"
              loading={saving}
              disabled={busy || !dirty}
              onClick={() => void save('visual')}
            >
              {translate('ui.save_service_configuration')}
            </Button>
          </div>
        </>
      )}
    </div>
  );
}

type VisualProps = {
  role: FRPRole;
  config: FRPConfig;
  form: ReturnType<typeof Form.useForm>[0];
  disabled: boolean;
  onChange: () => void;
};
function FRPVisual({ role, config, form, disabled, onChange }: VisualProps) {
  useEffect(() => {
    form.resetFields();
  }, [config.revision, form]);
  const values = config.values;
  const tokenAuth =
    (!values.auth?.method || values.auth.method === 'token') &&
    !values.auth?.tokenSource;
  const initial: Record<string, unknown> = {
    bindAddr: values.bindAddr ?? '0.0.0.0',
    bindPort: values.bindPort ?? 7000,
    serverAddr: values.serverAddr ?? '127.0.0.1',
    serverPort: values.serverPort ?? 7000,
    user: values.user ?? '',
    'auth.token': values.auth?.token ?? '',
    'transport.protocol': values.transport?.protocol ?? 'tcp',
    'transport.tls.enable': values.transport?.tls?.enable ?? true,
    'log.level': values.log?.level ?? 'info',
    'log.maxDays': values.log?.maxDays ?? 7,
    allowPorts:
      values.allowPorts
        ?.map((row) => row.single || `${row.start}-${row.end}`)
        .join(', ') ?? '',
    'webServer.addr': values.webServer?.addr ?? '127.0.0.1',
    'webServer.port': values.webServer?.port ?? 0,
    'webServer.user': values.webServer?.user ?? '',
    'webServer.password': values.webServer?.password ?? '',
    kcpBindPort: values.kcpBindPort ?? 0,
    quicBindPort: values.quicBindPort ?? 0,
    vhostHTTPPort: values.vhostHTTPPort ?? 0,
    vhostHTTPSPort: values.vhostHTTPSPort ?? 0,
    proxies: (values.proxies ?? [])
      .filter((row) => proxyTypes.includes(row.type))
      .map((row) => ({ ...row, originalName: row.name })),
  };
  const port = (name: string, label: string, optional = false) => (
    <Form.Item
      name={name}
      label={label}
      rules={[{ required: true }]}
      extra={optional ? translate('ui.0_means_close') : undefined}
    >
      <InputNumber min={optional ? 0 : 1} max={65535} precision={0} />
    </Form.Item>
  );
  return (
    <ApplicationSettingsForm
      form={form}
      initialValues={initial}
      onValuesChange={onChange}
      disabled={disabled}
      className="frp-visual-form"
    >
      {role === 'frps' ? (
        <>
          <Form.Item
            name="bindAddr"
            label={translate('ui.listening_address')}
            rules={[{ required: true }]}
          >
            <Input />
          </Form.Item>
          {port('bindPort', translate('ui.listen_port'))}
          {port('vhostHTTPPort', translate('ui.http_proxy_port'), true)}
          {port('vhostHTTPSPort', translate('ui.https_proxy_port'), true)}
          {port('kcpBindPort', translate('ui.kcp_port'), true)}
          {port('quicBindPort', translate('ui.quic_port'), true)}
          <Form.Item
            name="allowPorts"
            label={translate('ui.allow_forwarding_port')}
            extra={translate(
              'ui.leave_empty_for_unlimited_support_6000_7000_8000',
            )}
            rules={[
              {
                validator: (_, value: string) => {
                  const valid =
                    !value ||
                    value
                      .split(/[\s,，]+/)
                      .filter(Boolean)
                      .every((text) => {
                        if (!/^\d+(?:-\d+)?$/.test(text)) return false;
                        const [a, b = a] = text.split('-').map(Number);
                        return a >= 1 && b >= a && b <= 65535;
                      });
                  return valid
                    ? Promise.resolve()
                    : Promise.reject(
                        new Error(
                          translate('ui.enter_a_valid_port_or_port_range'),
                        ),
                      );
                },
              },
            ]}
          >
            <Input />
          </Form.Item>
        </>
      ) : (
        <>
          <Form.Item
            name="serverAddr"
            label={translate('ui.service_address')}
            rules={[{ required: true }]}
          >
            <Input placeholder={translate('ui.ip_or_domain_name')} />
          </Form.Item>
          {port('serverPort', translate('ui.service_port_2'))}
          <Form.Item name="user" label={translate('ui.user_id')}>
            <Input />
          </Form.Item>
          <Form.Item
            name="transport.protocol"
            label={translate('ui.transfer_protocol')}
          >
            <Select
              options={['tcp', 'kcp', 'quic', 'websocket', 'wss'].map(
                (value) => ({ value, label: value.toUpperCase() }),
              )}
            />
          </Form.Item>
          <Form.Item
            name="transport.tls.enable"
            label={translate('ui.synchronising_folder')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
        </>
      )}
      {tokenAuth ? (
        <Form.Item
          name="auth.token"
          label={translate('ui.authenticate_tokens')}
          rules={[{ required: true, whitespace: true }]}
        >
          <Input.Password autoComplete="new-password" />
        </Form.Item>
      ) : (
        <Alert
          type="info"
          message={translate(
            'ui.current_use_of_advanced_assurance_change_the_parameters',
          )}
        />
      )}
      {role === 'frps' && (
        <>
          <Form.Item
            name="webServer.addr"
            label={translate('ui.manage_interface_addresses')}
          >
            <Input />
          </Form.Item>
          {port('webServer.port', translate('ui.manage_interface_port'), true)}
          <Form.Item
            name="webServer.user"
            label={translate('ui.manage_account')}
          >
            <Input />
          </Form.Item>
          <Form.Item
            name="webServer.password"
            label={translate('ui.manage_password')}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
        </>
      )}
      <Form.Item name="log.level" label={translate('ui.log_level')}>
        <Select
          options={['trace', 'debug', 'info', 'warn', 'error'].map((value) => ({
            value,
            label: value,
          }))}
        />
      </Form.Item>
      <Form.Item
        name="log.maxDays"
        label={translate('ui.days_to_keep_logs')}
        rules={[{ required: true }]}
      >
        <InputNumber min={1} max={365} precision={0} />
      </Form.Item>
      {role === 'frpc' && (
        <Form.Item name="proxies" label={translate('ui.proxy_rules')}>
          <ProxyRules disabled={disabled} />
        </Form.Item>
      )}
      <Typography.Text type="secondary">
        {translate(
          'ui.visualizes_to_save_advanced_configuration_fields_and_to',
        )}
      </Typography.Text>
    </ApplicationSettingsForm>
  );
}

function ProxyRules({
  value = [],
  onChange,
  disabled,
}: {
  value?: FRPProxy[];
  onChange?: (rows: FRPProxy[]) => void;
  disabled: boolean;
}) {
  const { modal } = App.useApp();
  const [editing, setEditing] = useState<{ index: number; value: FRPProxy }>();
  const [form] = Form.useForm();
  const kind = Form.useWatch('type', form) ?? 'tcp';
  const show = (index: number, row: FRPProxy) => {
    form.setFieldsValue({
      ...row,
      domains: row.customDomains?.join(', ') ?? '',
    });
    setEditing({ index, value: row });
  };
  return (
    <div>
      <Button
        disabled={disabled}
        onClick={() =>
          show(-1, {
            name: '',
            type: 'tcp',
            localIP: '127.0.0.1',
            localPort: 80,
            remotePort: 6000,
          })
        }
      >
        {translate('ui.add_proxy')}
      </Button>
      <Table
        size="small"
        rowKey="name"
        pagination={false}
        dataSource={value}
        scroll={{ x: 520 }}
        columns={[
          { title: translate('ui.name'), dataIndex: 'name', ellipsis: true },
          { title: translate('ui.type'), dataIndex: 'type', width: 70 },
          {
            title: translate('ui.local_services'),
            render: (_, row) => `${row.localIP}:${row.localPort}`,
          },
          {
            title: translate('ui.remote_port_domain_name'),
            render: (_, row) => row.remotePort ?? row.customDomains?.join(', '),
          },
          {
            title: translate('ui.actions_2'),
            width: 100,
            render: (_, row, index) => (
              <Space>
                <Button
                  type="link"
                  size="small"
                  disabled={disabled}
                  onClick={() => show(index, row)}
                >
                  {translate('ui.edit_2')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  disabled={disabled}
                  onClick={() =>
                    modal.confirm({
                      title: translate('ui.delete_proxy', row.name),
                      onOk: () =>
                        onChange?.(value.filter((_, i) => i !== index)),
                    })
                  }
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        open={!!editing}
        title={
          editing?.index === -1
            ? translate('ui.add_proxy')
            : translate('ui.modify_proxy')
        }
        onCancel={() => setEditing(undefined)}
        onOk={async () => {
          const fields = await form.validateFields();
          const { domains, ...proxy } = fields;
          const row: FRPProxy = {
            ...proxy,
            originalName: editing?.value.originalName,
            customDomains: String(domains ?? '')
              .split(/[\s,，]+/)
              .filter(Boolean),
          };
          onChange?.(
            editing?.index === -1
              ? [...value, row]
              : value.map((item, i) => (i === editing?.index ? row : item)),
          );
          setEditing(undefined);
        }}
        destroyOnHidden
      >
        <ApplicationSettingsForm form={form} preserve={false}>
          <Form.Item
            name="name"
            label={translate('ui.name')}
            rules={[
              { required: true },
              {
                validator: (_, name: string) =>
                  value.some(
                    (row, i) => row.name === name && i !== editing?.index,
                  )
                    ? Promise.reject(
                        new Error(translate('ui.this_name_is_already_in_use')),
                      )
                    : Promise.resolve(),
              },
            ]}
          >
            <Input />
          </Form.Item>
          <Form.Item name="type" label={translate('ui.type')}>
            <Select
              options={proxyTypes.map((item) => ({
                value: item,
                label: item.toUpperCase(),
              }))}
            />
          </Form.Item>
          <Form.Item
            name="localIP"
            label={translate('ui.local_address')}
            rules={[{ required: true }]}
          >
            <Input />
          </Form.Item>
          <Form.Item
            name="localPort"
            label={translate('ui.local_port')}
            rules={[{ required: true }]}
          >
            <InputNumber min={1} max={65535} precision={0} />
          </Form.Item>
          {['tcp', 'udp'].includes(kind) ? (
            <Form.Item
              name="remotePort"
              label={translate('ui.remote_port')}
              rules={[{ required: true }]}
            >
              <InputNumber min={1} max={65535} precision={0} />
            </Form.Item>
          ) : (
            <Form.Item
              name="domains"
              label={translate('ui.domain_name')}
              rules={[{ required: true, whitespace: true }]}
            >
              <Input
                placeholder={translate(
                  'ui.multiple_domain_names_separated_by_commas',
                )}
              />
            </Form.Item>
          )}
        </ApplicationSettingsForm>
      </Modal>
    </div>
  );
}
