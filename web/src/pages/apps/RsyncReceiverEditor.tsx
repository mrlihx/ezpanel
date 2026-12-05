import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Alert, Form, Input, Modal, Skeleton, Switch } from 'antd';
import { useQuery } from '@tanstack/react-query';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { request } from '../../api/client';
import type { RsyncReceiver } from '../../api/rsync';
import HostToolDirectory from './HostToolDirectory';

export default function RsyncReceiverEditor({
  receiver,
  saving,
  onSave,
  onClose,
}: {
  receiver: RsyncReceiver;
  saving: boolean;
  onSave: (row: RsyncReceiver) => Promise<unknown>;
  onClose: () => void;
}) {
  const [form] = Form.useForm<RsyncReceiver>();
  const [visible, setVisible] = useState(true);
  const password = useQuery({
    queryKey: ['rsync-receiver-password', receiver.name],
    queryFn: () =>
      request<{ password: string }>(
        `/api/software/rsync/receivers/${encodeURIComponent(receiver.name)}/password`,
        { silentError: true },
      ),
    enabled: !!receiver.name,
    gcTime: 0,
    retry: false,
  });
  const loading = !!receiver.name && password.isPending;
  return (
    <Modal
      open
      title={
        receiver.name
          ? translate('ui.edit_receiving_tasks')
          : translate('ui.create_recipient_task')
      }
      width={680}
      onCancel={onClose}
      onOk={() => form.submit()}
      confirmLoading={saving}
      okButtonProps={{ disabled: loading || !!password.error }}
      destroyOnHidden
      maskClosable={false}
    >
      {loading ? (
        <Skeleton active />
      ) : password.error ? (
        <Alert type="error" message={password.error.message} />
      ) : (
        <ApplicationSettingsForm
          form={form}
          initialValues={{
            ...receiver,
            password: password.data?.password ?? receiver.password,
          }}
          disabled={saving}
          autoComplete="off"
          onFinish={(fields) => void onSave({ ...fields, name: receiver.name })}
        >
          <Form.Item
            name="path"
            label={translate('ui.receiving_directory')}
            rules={[{ required: true }]}
          >
            <HostToolDirectory />
          </Form.Item>
          <Form.Item
            name="username"
            label={translate('ui.username')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input autoComplete="off" />
          </Form.Item>
          <Form.Item
            name="password"
            label={translate('ui.password')}
            rules={[{ required: true }]}
          >
            <Input.Password
              autoComplete="new-password"
              visibilityToggle={{ visible, onVisibleChange: setVisible }}
            />
          </Form.Item>
          <Form.Item
            name="allow"
            label={translate('ui.ip_white_list')}
            extra={translate('ui.a_single_ip_or_cidr_section_in_each')}
          >
            <Input.TextArea
              rows={3}
              placeholder={'192.168.10.0/24\n192.168.10.10'}
            />
          </Form.Item>
          <Form.Item
            name="enabled"
            label={translate('ui.enable_receiving')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
        </ApplicationSettingsForm>
      )}
    </Modal>
  );
}
