import { t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import { RotateCw } from 'lucide-react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '../../api/client';
import ContentSizedTable from '../../components/ContentSizedTable';
import { getActiveNodeOrigin, useNodeStore } from '../../stores/node';
import HostToolDirectory from './HostToolDirectory';

type Settings = {
  address: string;
  port: number;
  passiveStart: number;
  passiveEnd: number;
  logging: boolean;
};
type User = {
  name: string;
  root: string;
  password?: string;
  remark: string;
  enabled: boolean;
};

export function FTPServiceSettings() {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [portOpen, setPortOpen] = useState(false);
  const [form] = Form.useForm<Settings>();
  const endpoint = '/api/software/ftp/visual';
  const queryKey = ['ftp-visual'];
  const query = useQuery({
    queryKey,
    queryFn: () => request<Settings>(endpoint),
  });
  const save = useMutation({
    mutationFn: (data: Settings) =>
      request<Settings>(endpoint, { method: 'PUT', data }),
    onSuccess: (next) => {
      client.setQueryData(queryKey, next);
      void client.invalidateQueries({
        queryKey: ['application-log-sources', 'ftp'],
      });
      setPortOpen(false);
      message.success(translate('ui.pure_ftpd_settings_saved'));
    },
  });
  useNodeStore((s) => s.activeNodeId);
  useNodeStore((s) => s.nodes);
  const data = query.data;
  if (query.isLoadingError)
    return <Alert type="error" message={query.error.message} />;
  if (!data) return null;
  const activeHostname = (() => {
    try {
      return new URL(getActiveNodeOrigin()).hostname;
    } catch {
      return window.location.hostname;
    }
  })();
  const host =
    data.address && !['0.0.0.0', '::'].includes(data.address)
      ? data.address
      : activeHostname;
  const address =
    host.includes(':') && !host.startsWith('[') ? `[${host}]` : host;
  return (
    <>
      <ApplicationSettingsForm>
        <Form.Item label={translate('ui.current_ftp_address')}>
          <Space wrap>
            <Typography.Text
              copyable
            >{`ftp://${address}:${data.port}`}</Typography.Text>
            <Button onClick={() => setPortOpen(true)}>
              {translate('ui.port_settings')}
            </Button>
          </Space>
        </Form.Item>
        <Form.Item
          label={translate('ui.log_management')}
          extra={translate('ui.open_audit_logs_application_logs_pure_ftpd_to')}
        >
          <Switch
            aria-label={translate('ui.ftp_transfer_log')}
            checked={data.logging}
            loading={save.isPending}
            onChange={(logging) => save.mutate({ ...data, logging })}
          />
        </Form.Item>
      </ApplicationSettingsForm>
      <Modal
        title={translate('ui.pure_ftpd_port_settings')}
        open={portOpen}
        destroyOnHidden
        onCancel={() => setPortOpen(false)}
        onOk={() => form.submit()}
        confirmLoading={save.isPending}
      >
        <ApplicationSettingsForm
          form={form}

          preserve={false}
          initialValues={data}
          onFinish={(values) => save.mutate({ ...data, ...values })}
        >
          <Form.Item name="address" label={translate('ui.listening_address')}>
            <Input
              placeholder={translate('ui.leave_all_the_addresses_on_the_radio')}
            />
          </Form.Item>
          <Form.Item
            name="port"
            label={translate('ui.service_port')}
            rules={[{ required: true }]}
          >
            <InputNumber min={1} max={65535} precision={0} />
          </Form.Item>
          <Form.Item
            name="passiveStart"
            label={translate('ui.passive_port_start')}
            rules={[{ required: true }]}
          >
            <InputNumber min={0} max={65535} precision={0} />
          </Form.Item>
          <Form.Item
            name="passiveEnd"
            label={translate('ui.passive_port_end')}
            extra={translate(
              'ui.automatically_distributed_by_the_service_when_passive_ports',
            )}
            rules={[{ required: true }]}
          >
            <InputNumber min={0} max={65535} precision={0} />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>
    </>
  );
}

export function FTPUsers() {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const [editing, setEditing] = useState<Partial<User>>();
  const [form] = Form.useForm<User>();
  const endpoint = '/api/software/ftp/users';
  const queryKey = ['ftp-users'];
  const query = useQuery({
    queryKey,
    queryFn: () => request<User[]>(endpoint),
  });
  const save = useMutation({
    mutationFn: (data: Partial<User> & { action: string }) =>
      request<void>(endpoint, { method: 'POST', data }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey });
      setEditing(undefined);
      message.success(translate('ui.ftp_user_updated'));
    },
  });
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Button
        type="primary"
        onClick={() => setEditing({ enabled: true, root: '/www/wwwroot' })}
      >
        {translate('ui.add_ftp_user')}
      </Button>
      {query.error && <Alert type="error" message={query.error.message} />}
      <ContentSizedTable<User>
        fillColumn="root"
        rowKey="name"
        loading={query.isPending}
        dataSource={query.data}
        scroll={{ x: 'max-content' }}
        columns={[
          { title: translate('ui.username'), dataIndex: 'name' },
          {
            title: translate('ui.status_3'),
            render: (_, row) => (
              <Tag color={row.enabled ? 'success' : 'default'}>
                {row.enabled
                  ? translate('ui.enable')
                  : translate('ui.disable_3')}
              </Tag>
            ),
          },
          { title: translate('ui.root_directory'), dataIndex: 'root' },
          { title: translate('ui.notes'), dataIndex: 'remark' },
          {
            title: translate('ui.actions_2'),
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  size="small"
                  onClick={() => setEditing(row)}
                >
                  {translate('ui.edit_3')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  disabled={save.isPending}
                  onClick={() =>
                    save.mutate({
                      action: 'toggle',
                      name: row.name,
                      enabled: !row.enabled,
                    })
                  }
                >
                  {row.enabled
                    ? translate('ui.disable_3')
                    : translate('ui.enable')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  onClick={() =>
                    modal.confirm({
                      title: translate('ui.remove_ftp_user', row.name),
                      content: translate('ui.the_user_file_will_be_kept'),
                      onOk: () =>
                        save.mutateAsync({ action: 'delete', name: row.name }),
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
        title={
          editing?.name
            ? translate('ui.edit_ftp_users')
            : translate('ui.add_ftp_user')
        }
        open={!!editing}
        destroyOnHidden
        onCancel={() => setEditing(undefined)}
        onOk={() => form.submit()}
        confirmLoading={save.isPending}
      >
        <ApplicationSettingsForm
          form={form}

          preserve={false}
          initialValues={editing}
          autoComplete="off"
          onFinish={(values) =>
            save.mutate({
              ...values,
              name: editing?.name ?? values.name,
              action: editing?.name ? 'edit' : 'create',
            })
          }
        >
          <Form.Item
            name="name"
            label={translate('ui.username')}
            rules={[{ required: true }]}
          >
            <Input disabled={!!editing?.name} />
          </Form.Item>
          <Form.Item label={translate('ui.password')} required={!editing?.name}>
            <Space.Compact block>
              <Form.Item
                name="password"
                noStyle
                rules={[{ required: !editing?.name }]}
              >
                <Input.Password
                  autoComplete="new-password"
                  placeholder={
                    editing?.name
                      ? translate('ui.leave_empty_for_original_password')
                      : translate('ui.enter_or_generate_password')
                  }
                />
              </Form.Item>
              <Button
                icon={<RotateCw size={15} strokeWidth={1.9} />}
                aria-label={translate('ui.generate_password')}
                onClick={() => {
                  const alphabet =
                    'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789-_!@#%+';
                  const bytes = crypto.getRandomValues(new Uint8Array(20));
                  form.setFieldValue(
                    'password',
                    Array.from(
                      bytes,
                      (byte) => alphabet[byte % alphabet.length],
                    ).join(''),
                  );
                }}
              />
            </Space.Compact>
          </Form.Item>
          <Form.Item
            name="root"
            label={translate('ui.root_directory')}
            rules={[{ required: true }]}
            extra={translate(
              'ui.read_and_write_permissions_are_determined_by_the',
            )}
          >
            <HostToolDirectory />
          </Form.Item>
          <Form.Item name="remark" label={translate('ui.notes')}>
            <Input />
          </Form.Item>
          <Form.Item
            name="enabled"
            label={translate('ui.enable')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>
    </Space>
  );
}
