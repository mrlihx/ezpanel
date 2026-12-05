import { t as translate } from '../../i18n';
import { useState } from 'react';
import { App, Button, Form, Input, InputNumber, Modal, Space } from 'antd';
import {
  saveServer,
  testServer,
  type Server,
  type ServerInput,
} from '../../api/database';
import { LAYOUT } from '../../styles/tokens';
type Fields = {
  host: string;
  port: number;
  username: string;
  password?: string;
  name?: string;
};
export default function ServerForm({
  server,
  onClose,
  onSaved,
}: {
  server?: Server;
  onClose: () => void;
  onSaved: (id: string) => void;
}) {
  const [form] = Form.useForm<Fields>();
  const [busy, setBusy] = useState(false);
  const { message } = App.useApp();
  const submit = async (test: boolean) => {
    const values = await form.validateFields();
    setBusy(true);
    try {
      const data: ServerInput = {
        ...values,
        name: values.name?.trim() || `${values.host}:${values.port}`,
        type: server?.type ?? 'mysql',
        network: 'tcp',
        socketPath: '',
        tls: server?.tls ?? { mode: 'disabled', serverName: '' },
        serverId: server?.id,
        password:
          server && !values.password ? undefined : (values.password ?? ''),
      };
      if (test) {
        const result = await testServer(data);
        void message.success(
          translate('ui.connection_success', result.version),
        );
      } else {
        const result = await saveServer(server?.id, data);
        onSaved(result.id);
      }
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      title={
        server
          ? translate('ui.edit_remote_database')
          : translate('ui.add_remote_database')
      }
      width={LAYOUT.databaseModalWidth}
      onCancel={onClose}
      footer={
        <Space>
          <Button loading={busy} onClick={() => void submit(true)}>
            {translate('ui.test_connection')}
          </Button>
          <Button onClick={onClose}>{translate('ui.cancel_2')}</Button>
          <Button
            type="primary"
            loading={busy}
            onClick={() => void submit(false)}
          >
            {translate('ui.save_2')}
          </Button>
        </Space>
      }
    >
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1 }}
        colon={false}
        initialValues={server ?? { host: '', port: 3306, username: 'root' }}
      >
        <Form.Item
          name="host"
          label={translate('ui.server_address')}
          rules={[{ required: true }]}
        >
          <Input />
        </Form.Item>
        <Form.Item
          name="port"
          label={translate('ui.database_port')}
          rules={[{ required: true }]}
        >
          <InputNumber min={1} max={65535} />
        </Form.Item>
        <Form.Item
          name="username"
          label={translate('ui.administrator_s_name')}
          rules={[{ required: true }]}
        >
          <Input autoComplete="off" />
        </Form.Item>
        <Form.Item
          name="password"
          label={translate('ui.administrator_password')}
        >
          <Input.Password
            autoComplete="new-password"
            placeholder={
              server
                ? translate('ui.leave_it_alone')
                : translate('ui.allow_empty_password')
            }
          />
        </Form.Item>
        <Form.Item
          name="name"
          label={translate('ui.notes')}
          rules={[{ max: 64 }]}
        >
          <Input />
        </Form.Item>
      </Form>
    </Modal>
  );
}
