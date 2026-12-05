import { t as translate } from '../../i18n';
import { useState } from 'react';
import { ReloadOutlined } from '@ant-design/icons';
import { App, Button, Form, Input, Modal, Space } from 'antd';
import type { Database } from '../../api/database';
import { request } from '../../api/client';
import { LAYOUT } from '../../styles/tokens';

export default function DatabasePasswordModal({
  serverId,
  database,
  onClose,
  onSaved,
}: {
  serverId: string;
  database: Database;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [form] = Form.useForm();
  const [busy, setBusy] = useState(false);
  const { message } = App.useApp();
  return (
    <Modal
      open
      title={translate('ui.set_up_database_s_password', database.name)}
      width={LAYOUT.databaseModalWidth}
      maskClosable={false}
      confirmLoading={busy}
      cancelText={translate('ui.cancel_2')}
      okText={translate('ui.confirm_2')}
      onCancel={onClose}
      onOk={async () => {
        const values = await form.validateFields();
        setBusy(true);
        try {
          await request(
            `/api/db/servers/${serverId}/databases/${encodeURIComponent(database.name)}/password`,
            { method: 'PUT', data: { password: values.password } },
          );
          message.success(translate('ui.database_password_changed'));
          onSaved();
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
      >
        <Form.Item label={translate('ui.username')}>
          <Input value={database.username} readOnly />
        </Form.Item>
        <Form.Item label={translate('ui.new_password')} required>
          <Space.Compact style={{ width: '100%' }}>
            <Form.Item
              name="password"
              noStyle
              rules={[
                {
                  required: true,
                  message: translate('ui.please_enter_a_new_password'),
                },
                {
                  max: 1024,
                  message: translate(
                    'ui.the_password_cannot_exceed_1024_characters',
                  ),
                },
              ]}
            >
              <Input.Password autoComplete="new-password" />
            </Form.Item>
            <Button
              icon={<ReloadOutlined />}
              aria-label={translate('ui.generate_random_database_password')}
              onClick={() => {
                const alphabet =
                  'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
                form.setFieldValue(
                  'password',
                  'Aa9!' +
                    Array.from(
                      crypto.getRandomValues(new Uint8Array(12)),
                      (value) => alphabet[value % alphabet.length],
                    ).join(''),
                );
              }}
            />
          </Space.Compact>
        </Form.Item>
      </Form>
    </Modal>
  );
}
