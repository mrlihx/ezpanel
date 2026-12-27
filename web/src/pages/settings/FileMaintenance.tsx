import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Form,
  Input,
  InputNumber,
  Modal,
  Space,
  Switch,
  Typography,
} from 'antd';
import { files } from '../../api/file';
import { t } from '../../i18n';
import { formatTime } from '../../utils/format';

type Protection = { enabled: boolean; expiresAt: number };
type MaintenanceForm = { hours: number; currentPassword: string };

const protectionKey = ['file-protection'];

export default function FileMaintenance() {
  const [confirm, setConfirm] = useState(false);
  const [form] = Form.useForm<MaintenanceForm>();
  const client = useQueryClient();
  const query = useQuery({
    queryKey: protectionKey,
    queryFn: () => files<Protection>('/protection'),
  });
  const update = useMutation({
    mutationFn: (data: { enabled: boolean } & Partial<MaintenanceForm>) =>
      files<Protection>('/protection', { method: 'PUT', data }),
    onSuccess: (status) => {
      client.setQueryData(protectionKey, status);
      void client.invalidateQueries({ queryKey: ['files'] });
      setConfirm(false);
    },
  });
  const status = query.data;
  const maintenanceEnabled = status?.enabled === false;
  useEffect(() => {
    if (!status || status.enabled) return;
    const timer = window.setTimeout(
      () => {
        void client.invalidateQueries({ queryKey: protectionKey });
        void client.invalidateQueries({ queryKey: ['files'] });
      },
      Math.min(2 ** 31 - 1, Math.max(0, status.expiresAt - Date.now())),
    );
    return () => window.clearTimeout(timer);
  }, [client, status]);

  return (
    <Form.Item label={t('ui.file_maintenance_mode')}>
      <Space align="center" wrap>
        <Switch
          aria-label={t('ui.file_maintenance_mode')}
          checked={maintenanceEnabled}
          disabled={!status}
          loading={update.isPending || query.isPending}
          onChange={(enabled) => {
            if (enabled) setConfirm(true);
            else update.mutate({ enabled: true });
          }}
        />
        <Typography.Text type="secondary">
          {status && !status.enabled
            ? t(
                'ui.file_maintenance_expires_at',
                formatTime(new Date(status.expiresAt).toISOString()),
              )
            : t('ui.install_directory_read_only')}
        </Typography.Text>
      </Space>
      <Modal
        open={confirm}
        title={t('ui.file_maintenance_enable')}
        okText={t('ui.file_maintenance_enable')}
        confirmLoading={update.isPending}
        destroyOnHidden
        onCancel={() => setConfirm(false)}
        onOk={() => form.submit()}
      >
        <Typography.Paragraph>
          {t('ui.file_maintenance_description')}
        </Typography.Paragraph>
        <Form
          form={form}
          layout="horizontal"
          labelAlign="left"
          labelCol={{ flex: '136px' }}
          wrapperCol={{ flex: 1 }}
          colon={false}
          initialValues={{ hours: 1 }}
          preserve={false}
          onFinish={(values) => update.mutate({ enabled: false, ...values })}
        >
          <Form.Item
            name="hours"
            label={t('ui.file_maintenance_hours')}
            rules={[{ required: true, type: 'integer', min: 1, max: 24 }]}
          >
            <InputNumber
              min={1}
              max={24}
              precision={0}
              style={{ width: '100%' }}
            />
          </Form.Item>
          <Form.Item
            name="currentPassword"
            label={t('ui.account_current_password')}
            rules={[{ required: true }]}
          >
            <Input.Password autoComplete="current-password" />
          </Form.Item>
        </Form>
      </Modal>
    </Form.Item>
  );
}
