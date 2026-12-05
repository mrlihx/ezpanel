import { useState } from 'react';
import { Button, Form, Input, Modal, Space, Typography } from 'antd';
import { useMutation } from '@tanstack/react-query';
import { changeOwnPassword } from '../../api/auth';
import { useAuth } from '../../stores/auth';
import { t } from '../../i18n';
import { LAYOUT } from '../../styles/tokens';

type PasswordFields = {
  oldPassword: string;
  newPassword: string;
  confirmPassword: string;
};

export default function OwnPasswordSetting({ username }: { username: string }) {
  const [open, setOpen] = useState(false);
  const [form] = Form.useForm<PasswordFields>();
  const change = useMutation({
    mutationFn: changeOwnPassword,
    onSuccess: ({ loginUrl }) => {
      useAuth.getState().setUser(null);
      window.location.replace(loginUrl);
    },
  });
  return (
    <>
      <Form.Item label={t('ui.change_password_2')}>
        <Space.Compact style={{ width: '100%' }}>
          <Input
            value={username}
            readOnly
            aria-label={t('ui.change_password_2')}
          />
          <Button onClick={() => setOpen(true)}>
            {t('ui.change_password_2')}
          </Button>
        </Space.Compact>
      </Form.Item>
      <Modal
        open={open}
        title={t('ui.change_password_2')}
        confirmLoading={change.isPending}
        onCancel={() => {
          if (!change.isPending) setOpen(false);
        }}
        onOk={() => form.submit()}
        destroyOnClose
      >
        <Form
          form={form}
          preserve={false}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          labelWrap
          colon={false}
          onFinish={({ oldPassword, newPassword }) =>
            change.mutate({ oldPassword, newPassword })
          }
        >
          <Form.Item
            name="oldPassword"
            label={t('ui.account_current_password')}
            rules={[{ required: true }]}
          >
            <Input.Password autoComplete="current-password" />
          </Form.Item>
          <Form.Item
            name="newPassword"
            label={t('ui.new_password')}
            rules={[{ required: true, min: 8 }]}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item
            name="confirmPassword"
            label={t('ui.confirm_password')}
            dependencies={['newPassword']}
            rules={[
              { required: true },
              ({ getFieldValue }) => ({
                validator: (_, value: string) =>
                  !value || value === getFieldValue('newPassword')
                    ? Promise.resolve()
                    : Promise.reject(
                        new Error(t('ui.account_password_mismatch')),
                      ),
              }),
            ]}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Typography.Text type="secondary">
            {t('ui.account_password_sign_in_again')}
          </Typography.Text>
        </Form>
      </Modal>
    </>
  );
}
