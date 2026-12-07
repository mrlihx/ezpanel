import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Form,
  InputNumber,
  Modal,
  Select,
  Space,
  Spin,
  Switch,
} from 'antd';
import { Bell, Play } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import { t as translate } from '../../i18n';
import { LOCAL_NODE_ID } from '../../stores/node';
import { switchNode } from '../../utils/nodeUrl';
import {
  getNodeAlertConfig,
  listMasterAlertChannels,
  saveNodeAlertConfig,
  triggerNodeAlertCheck,
  type NodeAlertConfig,
} from '../../api/node';

export default function NodeAlertsModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  if (!open) return null;
  return <NodeAlertsBody onClose={onClose} />;
}

function NodeAlertsBody({ onClose }: { onClose: () => void }) {
  const { message } = App.useApp();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<NodeAlertConfig>();
  const [saving, setSaving] = useState(false);
  const [checking, setChecking] = useState(false);

  const cfgQuery = useQuery({
    queryKey: ['node-alert-config'],
    queryFn: ({ signal }) => getNodeAlertConfig(signal),
  });
  const channelsQuery = useQuery({
    queryKey: ['master-alert-channels'],
    queryFn: ({ signal }) => listMasterAlertChannels(signal),
  });

  const handleSave = async (vals: NodeAlertConfig) => {
    setSaving(true);
    try {
      await saveNodeAlertConfig({
        enabled: Boolean(vals.enabled),
        intervalSeconds: vals.intervalSeconds || 120,
        channelIds: vals.channelIds ?? [],
        notifyOffline: Boolean(vals.notifyOffline),
        notifyExpiry: Boolean(vals.notifyExpiry),
        expiryDays: vals.expiryDays || 14,
      });
      void message.success(translate('ui.node_alerts_saved'));
      onClose();
    } finally {
      setSaving(false);
    }
  };

  const handleCheckNow = async () => {
    setChecking(true);
    try {
      const res = await triggerNodeAlertCheck();
      void message.success(
        translate('ui.node_alerts_checked_msg', res.checked, res.alertsSent),
      );
    } finally {
      setChecking(false);
    }
  };

  const channels = Array.isArray(channelsQuery.data)
    ? channelsQuery.data.filter((ch) => ch.enabled)
    : [];

  return (
    <Modal
      open
      onCancel={onClose}
      title={
        <Space size={8}>
          <Bell size={17} />
          <span>{translate('ui.node_alerts_title')}</span>
        </Space>
      }
      width={640}
      footer={
        <Space>
          <Button
            icon={<Play size={14} />}
            loading={checking}
            onClick={() => void handleCheckNow()}
          >
            {translate('ui.node_alerts_check_now')}
          </Button>
          <Button onClick={onClose}>{translate('ui.cancel_2')}</Button>
          <Button
            type="primary"
            loading={saving}
            disabled={cfgQuery.isPending}
            onClick={() => form.submit()}
          >
            {translate('ui.save_2')}
          </Button>
        </Space>
      }
      destroyOnHidden
    >
      {cfgQuery.isPending ? (
        <div style={{ padding: '28px 0', textAlign: 'center' }}>
          <Spin />
        </div>
      ) : cfgQuery.isLoadingError ? (
        <Alert
          type="error"
          showIcon
          message={cfgQuery.error.message}
          action={
            <Button size="small" onClick={() => void cfgQuery.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      ) : (
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {!channelsQuery.isPending && channels.length === 0 && (
            <Alert
              type="warning"
              showIcon
              message={translate('ui.node_alerts_no_channels')}
              action={
                <Button
                  size="small"
                  onClick={() => {
                    onClose();
                    switchNode(LOCAL_NODE_ID, {
                      targetPath: '/settings/alerts/channels',
                      navigate,
                      queryClient,
                    });
                  }}
                >
                  {translate('ui.node_alerts_go_channels')}
                </Button>
              }
            />
          )}
          <Form
            form={form}
            layout="horizontal"
            labelAlign="left"
            labelCol={{ flex: '0 0 196px' }}
            wrapperCol={{ flex: 1, style: { minWidth: 0 } }}
            colon={false}
            initialValues={{
              ...cfgQuery.data,
              channelIds: cfgQuery.data?.channelIds ?? [],
            }}
            onFinish={(v) => void handleSave(v)}
          >
            <Form.Item
              name="enabled"
              label={translate('ui.node_alerts_enable')}
              valuePropName="checked"
              extra={translate('ui.node_alerts_enable_hint')}
            >
              <Switch />
            </Form.Item>

            <Form.Item
              name="intervalSeconds"
              label={translate('ui.node_alerts_interval')}
              rules={[{ required: true, type: 'integer', min: 60, max: 3600 }]}
            >
              <InputNumber
                min={60}
                max={3600}
                step={30}
                addonAfter={translate('ui.sec')}
                style={{ width: '100%' }}
              />
            </Form.Item>

            <Form.Item
              name="channelIds"
              label={translate('ui.node_alerts_channels')}
              extra={translate('ui.node_alerts_channels_hint')}
            >
              <Select
                mode="multiple"
                allowClear
                placeholder={translate('ui.node_alerts_all_channels')}
                options={channels.map((c) => ({
                  value: c.id,
                  label: `${c.name} (${c.kind})`,
                }))}
              />
            </Form.Item>

            <Form.Item
              name="notifyOffline"
              label={translate('ui.node_alerts_notify_offline')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>

            <Form.Item
              name="notifyExpiry"
              label={translate('ui.node_alerts_notify_expiry')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>

            <Form.Item
              name="expiryDays"
              label={translate('ui.node_alerts_expiry_days')}
              rules={[{ required: true, type: 'integer', min: 1, max: 90 }]}
            >
              <InputNumber min={1} max={90} style={{ width: 140 }} />
            </Form.Item>
          </Form>
        </Space>
      )}
    </Modal>
  );
}
