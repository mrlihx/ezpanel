import { t as translate } from '../../i18n';
import {
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Tooltip,
  Typography,
} from 'antd';
import { Plus } from 'lucide-react';
import type { TerminalHost, TerminalHostInput } from '../../api/terminal';
import ContentSizedTable from '../../components/ContentSizedTable';
import { LAYOUT } from '../../styles/tokens';

export function HostList({
  hosts,
  loading,
  pending,
  onConnect,
  onAdd,
  onEdit,
  onDelete,
}: {
  hosts: TerminalHost[];
  loading: boolean;
  pending: boolean;
  onConnect: (host: TerminalHost) => void;
  onAdd: () => void;
  onEdit: (host: TerminalHost) => void;
  onDelete: (id: string) => Promise<unknown>;
}) {
  return (
    <Card>
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Button type="primary" icon={<Plus size={16} />} onClick={onAdd}>
          {translate('ui.new_connection')}
        </Button>
        <ContentSizedTable
          rowKey="id"
          fillColumn="address"
          loading={loading}
          dataSource={hosts}
          pagination={false}
          locale={{ emptyText: translate('ui.host_not_available') }}
          columns={[
            { title: translate('ui.name'), dataIndex: 'name' },
            {
              title: translate('ui.host_address'),
              dataIndex: 'address',
              render: (_, host) =>
                (host.address.includes(':')
                  ? '[' + host.address + ']'
                  : host.address) +
                ':' +
                host.port,
            },
            { title: translate('ui.username'), dataIndex: 'username' },
            {
              title: translate('ui.method_of_authentication'),
              dataIndex: 'authType',
              render: (value: TerminalHost['authType']) =>
                value === 'password'
                  ? translate('ui.password')
                  : translate('ui.private_key'),
            },
            {
              title: translate('ui.host_fingerprint'),
              render: (_, host) =>
                host.fingerprint ? (
                  <Tooltip title={host.fingerprint}>
                    <span>{translate('ui.recorded')}</span>
                  </Tooltip>
                ) : (
                  <Typography.Text type="secondary">
                    {translate('ui.confirm_on_first_connection')}
                  </Typography.Text>
                ),
            },
            {
              title: translate('ui.actions_2'),
              render: (_, host) => (
                <Space>
                  <Button type="link" onClick={() => onConnect(host)}>
                    {translate('ui.connection')}
                  </Button>
                  <Button type="link" onClick={() => onEdit(host)}>
                    {translate('ui.edit_3')}
                  </Button>
                  <Popconfirm
                    title={translate('ui.remove_ssh_host')}
                    description={host.name}
                    okText={translate('ui.delete_3')}
                    cancelText={translate('ui.cancel_2')}
                    onConfirm={() => onDelete(host.id)}
                  >
                    <Button type="link" danger disabled={pending}>
                      {translate('ui.delete_3')}
                    </Button>
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Space>
    </Card>
  );
}

export function HostForm({
  host,
  saving,
  onSave,
  onClose,
  getContainer,
}: {
  host?: TerminalHost;
  saving: boolean;
  onSave: (input: TerminalHostInput) => void;
  onClose: () => void;
  getContainer?: () => HTMLElement;
}) {
  const [form] = Form.useForm<TerminalHostInput>();
  const authType =
    Form.useWatch('authType', form) ?? host?.authType ?? 'password';
  const requireCredential = !host || host.authType !== authType;
  const { name, address, port, username } = host ?? {};
  return (
    <Modal
      open
      title={host ? translate('ui.edit_host') : translate('ui.new_connection')}
      getContainer={getContainer}
      confirmLoading={saving}
      closable={!saving}
      cancelButtonProps={{ disabled: saving }}
      maskClosable={false}
      onCancel={onClose}
      onOk={() => form.submit()}
      okText={translate('ui.save_2')}
      cancelText={translate('ui.cancel_2')}
    >
      <Form
        form={form}
        initialValues={{
          name,
          address,
          port: port ?? 22,
          username: username ?? 'root',
          authType: host?.authType ?? 'password',
        }}
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1 }}
        colon={false}
        onFinish={onSave}
        disabled={saving}
      >
        <Form.Item
          label={translate('ui.name')}
          name="name"
          rules={[{ required: true, whitespace: true }]}
        >
          <Input
            placeholder={translate('ui.used_to_identify_host')}
            maxLength={128}
          />
        </Form.Item>
        <Form.Item
          label={translate('ui.host_address')}
          name="address"
          rules={[{ required: true, whitespace: true }]}
        >
          <Input
            placeholder={translate('ui.ip_address_or_domain_name')}
            maxLength={253}
            autoCapitalize="off"
          />
        </Form.Item>
        <Form.Item
          label={translate('ui.ssh_port')}
          name="port"
          rules={[{ required: true, type: 'integer', min: 1, max: 65535 }]}
        >
          <InputNumber min={1} max={65535} precision={0} />
        </Form.Item>
        <Form.Item
          label={translate('ui.username')}
          name="username"
          rules={[{ required: true, whitespace: true }]}
        >
          <Input maxLength={256} autoCapitalize="off" />
        </Form.Item>
        <Form.Item
          label={translate('ui.method_of_authentication')}
          name="authType"
          rules={[{ required: true }]}
        >
          <Select
            options={[
              { value: 'password', label: translate('ui.password') },
              { value: 'privateKey', label: translate('ui.private_key') },
            ]}
          />
        </Form.Item>
        {authType === 'password' ? (
          <Form.Item
            label={translate('ui.ssh_password')}
            name="password"
            preserve={false}
            rules={[{ required: requireCredential }]}
          >
            <Input.Password
              autoComplete="new-password"
              placeholder={
                requireCredential
                  ? undefined
                  : translate('ui.leave_empty_for_original_password')
              }
            />
          </Form.Item>
        ) : (
          <>
            <Form.Item
              label={translate('ui.ssh_private_key')}
              name="privateKey"
              preserve={false}
              rules={[{ required: requireCredential, whitespace: true }]}
            >
              <Input.TextArea
                rows={3}
                placeholder={
                  requireCredential
                    ? translate('ui.paste_private_key_contents')
                    : translate('ui.leave_empty_original_private_key')
                }
                spellCheck={false}
                autoComplete="off"
              />
            </Form.Item>
            <Form.Item
              label={translate('ui.private_key_password')}
              name="passphrase"
              preserve={false}
            >
              <Input.Password autoComplete="new-password" />
            </Form.Item>
          </>
        )}
      </Form>
    </Modal>
  );
}
