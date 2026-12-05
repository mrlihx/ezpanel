import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Button,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Typography,
} from 'antd';
import { ReloadOutlined, CheckCircleFilled } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { charsetList, databaseList, type Server } from '../../api/database';
import { request } from '../../api/client';
import { LAYOUT } from '../../styles/tokens';

function randomPassword() {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
  return (
    'Aa9!' +
    Array.from(
      crypto.getRandomValues(new Uint8Array(12)),
      (n) => alphabet[n % alphabet.length],
    ).join('')
  );
}
export default function CreateDatabaseModal({
  servers,
  initialServer,
  onClose,
  onCreated,
  onRemote,
}: {
  servers: Server[];
  initialServer?: string;
  onClose: () => void;
  onCreated: (id: string) => Promise<void>;
  onRemote: () => void;
}) {
  const [form] = Form.useForm();
  const [initialPassword] = useState(randomPassword);
  const [server, setServer] = useState(
    initialServer || servers.find((row) => row.local)?.id || servers[0]?.id,
  );
  const [customUser, setCustomUser] = useState(false),
    [busy, setBusy] = useState(false);
  const access = Form.useWatch('access', form);
  const chars = useQuery({
    queryKey: ['db-charsets', server],
    queryFn: () => charsetList(server!),
    enabled: !!server,
  });
  const status = useQuery({
    queryKey: ['db-databases', server],
    queryFn: () => databaseList(server!),
    enabled: !!server,
  });
  const current = servers.find((row) => row.id === server);
  return (
    <Modal
      title={translate('ui.add_mysql_database')}
      open
      maskClosable={false}
      width={LAYOUT.databaseModalWidth}
      onCancel={onClose}
      confirmLoading={busy}
      okButtonProps={{ disabled: !server }}
      onOk={async () => {
        const values = await form.validateFields();
        setBusy(true);
        try {
          await request(`/api/db/servers/${server}/databases`, {
            method: 'POST',
            data: {
              name: values.name,
              username: values.username,
              password: values.password,
              charset: values.charset,
              host:
                values.access === 'all'
                  ? '%'
                  : values.access === 'ip'
                    ? values.ip
                    : 'localhost',
            },
          });
          await onCreated(server!);
          onClose();
        } finally {
          setBusy(false);
        }
      }}
    >
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1 }}
        colon={false}
        initialValues={{
          charset: 'utf8mb4',
          access: 'local',
          password: initialPassword,
        }}
        onValuesChange={(changed) => {
          if ('username' in changed)
            setCustomUser(changed.username !== form.getFieldValue('name'));
          if ('name' in changed && !customUser)
            form.setFieldValue(
              'username',
              String(changed.name || '').slice(0, 32),
            );
        }}
      >
        <Form.Item label={translate('ui.database_name')} required>
          <Space.Compact style={{ width: '100%' }}>
            <Form.Item
              name="name"
              noStyle
              rules={[
                {
                  required: true,
                  pattern: /^[a-zA-Z0-9_]{1,64}$/,
                  message: translate('ui.enter_1_to_64_bit_letters_numbers_or'),
                },
              ]}
            >
              <Input
                placeholder={translate('ui.new_database_name')}
                style={{ flex: 1 }}
              />
            </Form.Item>
            <Form.Item name="charset" noStyle rules={[{ required: true }]}>
              <Select
                aria-label={translate('ui.character_set')}
                loading={chars.isFetching}
                style={{ width: 170 }}
                options={
                  chars.data?.list.map((row) => ({
                    value: row.charset,
                    label: row.charset,
                  })) || [{ value: 'utf8mb4', label: 'utf8mb4' }]
                }
              />
            </Form.Item>
          </Space.Compact>
        </Form.Item>
        <Form.Item
          name="username"
          label={translate('ui.username')}
          rules={[
            {
              required: true,
              pattern: /^[a-zA-Z0-9_]{1,32}$/,
              message: translate('ui.please_enter_1_to_32_bit_letters_numbers'),
            },
          ]}
        >
          <Input placeholder={translate('ui.database_users')} />
        </Form.Item>
        <Form.Item
          name="password"
          label={translate('ui.password')}
          rules={[{ required: true }, { max: 1024 }]}
        >
          <Input
            autoComplete="new-password"
            addonAfter={
              <Button
                type="text"
                size="small"
                icon={<ReloadOutlined />}
                aria-label={translate('ui.generate_random_database_password')}
                onClick={() => form.setFieldValue('password', randomPassword())}
              />
            }
          />
        </Form.Item>
        <Form.Item
          name="access"
          label={translate('ui.access_rights')}
          extra={translate('ui.local_servers_and_specified_ips_allow_host_and')}
        >
          <Select
            options={[
              { value: 'all', label: translate('ui.all_of_them') },
              { value: 'local', label: translate('ui.local_servers') },
              { value: 'ip', label: translate('ui.assign_ip') },
            ]}
          />
        </Form.Item>
        {access === 'ip' && (
          <Form.Item
            name="ip"
            label={translate('ui.assign_ip')}
            extra={translate('ui.one_in_each_row_supports_ipv4_ipv6_and')}
            rules={[
              {
                required: true,
                message: translate(
                  'ui.please_enter_an_ip_address_or_web_section',
                ),
              },
            ]}
          >
            <Input.TextArea
              autoSize={{ minRows: 3, maxRows: 8 }}
              placeholder={'192.168.1.10\n192.168.2.0/24'}
            />
          </Form.Item>
        )}
        <Form.Item label={translate('ui.add_to')} required>
          <Space wrap>
            <Select
              aria-label={translate('ui.add_to_database_server')}
              value={server}
              onChange={setServer}
              style={{ width: 280, maxWidth: '100%' }}
              options={servers.map((row) => ({
                value: row.id,
                disabled: row.running === false,
                label: `${row.name}（${row.host ? `${row.host}:${row.port}` : row.socketPath}）`,
              }))}
            />
            <Button type="link" onClick={onRemote}>
              {translate('ui.manage_remote_databases')}
            </Button>
          </Space>
        </Form.Item>
        <Form.Item label=" ">
          <Space wrap>
            {status.error ? (
              <Typography.Text type="danger">
                {translate('ui.connection_failed_2')}
                {status.error.message}
              </Typography.Text>
            ) : status.isFetching ? (
              <Typography.Text type="secondary">
                {translate('ui.connecting_2')}
              </Typography.Text>
            ) : (
              current && (
                <Typography.Text type="success">
                  <CheckCircleFilled />{' '}
                  {current.host || translate('ui.local_socket')}
                  {translate('ui.status_normal')}
                </Typography.Text>
              )
            )}
            <Button
              type="link"
              icon={<ReloadOutlined />}
              onClick={() => {
                void status.refetch();
                void chars.refetch();
              }}
            >
              {translate('ui.refresh_2')}
            </Button>
          </Space>
        </Form.Item>
        {chars.error && <Alert type="error" message={chars.error.message} />}
      </Form>
    </Modal>
  );
}
