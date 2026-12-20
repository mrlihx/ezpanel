import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  InputNumber,
  Modal,
  Select,
  Space,
  Spin,
  Switch,
  Typography,
} from 'antd';
import { Bell, Play } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import { t as translate } from '../../i18n';
import { LOCAL_NODE_ID } from '../../stores/node';
import { switchNode } from '../../utils/nodeUrl';
import { alertChannelOptionLabel } from '../../api/alerts';
import {
  getNodeAlertConfig,
  listMasterAlertChannels,
  listNodes,
  saveNodeAlertConfig,
  triggerNodeAlertCheck,
  type NodeAlertConfig,
} from '../../api/node';

import './NodeAlertsModal.css';

const ALL_NODES_OPTION = '__ALL_NODES__';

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
  const nodesQuery = useQuery({
    queryKey: ['managed-nodes-for-alerts'],
    queryFn: ({ signal }) => listNodes(signal, false),
  });

  const remoteNodes = (nodesQuery.data?.nodes ?? []).filter(
    (n) => n.id !== LOCAL_NODE_ID && !n.isLocal,
  );

  const notifyOffline = Form.useWatch('notifyOffline', form) ?? true;
  const notifyExpiry = Form.useWatch('notifyExpiry', form) ?? true;

  const handleNodeSelectChange = (nextValues: string[]) => {
    const prevValues = form.getFieldValue('nodeIds') as string[] | undefined;
    const hadAll = prevValues?.includes(ALL_NODES_OPTION) ?? false;
    const hasAll = nextValues.includes(ALL_NODES_OPTION);
    if (hasAll && !hadAll) {
      form.setFieldValue('nodeIds', [ALL_NODES_OPTION]);
      return;
    }
    if (hasAll && nextValues.length > 1) {
      form.setFieldValue(
        'nodeIds',
        nextValues.filter((id) => id !== ALL_NODES_OPTION),
      );
      return;
    }
    form.setFieldValue('nodeIds', nextValues);
  };

  const handleSave = async (vals: NodeAlertConfig) => {
    const selected = vals.nodeIds ?? [];
    if (selected.length === 0) {
      void message.warning(translate('ui.node_alerts_select_nodes_required'));
      return;
    }
    const isAll = selected.includes(ALL_NODES_OPTION);
    setSaving(true);
    try {
      await saveNodeAlertConfig({
        enabled: Boolean(vals.enabled),
        intervalSeconds: vals.intervalSeconds || 120,
        nodeIds: isAll ? [] : selected.filter((id) => id !== ALL_NODES_OPTION),
        channelIds: vals.channelIds ?? [],
        notifyOffline: Boolean(vals.notifyOffline),
        offlineMinutes: vals.offlineMinutes || 5,
        notifyExpiry: Boolean(vals.notifyExpiry),
        expiryDays: vals.expiryDays || 14,
      });
      await queryClient.invalidateQueries({ queryKey: ['node-alert-config'] });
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

  const initialNodeIds =
    cfgQuery.data?.nodeIds && cfgQuery.data.nodeIds.length > 0
      ? cfgQuery.data.nodeIds
      : [ALL_NODES_OPTION];

  const nodeOptions = [
    {
      value: ALL_NODES_OPTION,
      label: translate('ui.node_alerts_all_nodes'),
    },
    ...remoteNodes.map((n) => ({
      value: n.id,
      label: n.name,
    })),
  ];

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
      width={660}
      footer={
        <Flex justify="space-between" align="center">
          <Button
            icon={<Play size={14} />}
            loading={checking}
            onClick={() => void handleCheckNow()}
          >
            {translate('ui.node_alerts_check_now')}
          </Button>
          <Space>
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
        </Flex>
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
            className="node-alert-form"
            colon={false}
            initialValues={{
              ...cfgQuery.data,
              nodeIds: initialNodeIds,
              channelIds: cfgQuery.data?.channelIds ?? [],
              offlineMinutes: cfgQuery.data?.offlineMinutes || 5,
              expiryDays: cfgQuery.data?.expiryDays || 14,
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
              name="nodeIds"
              label={translate('ui.node_alerts_scope')}
              extra={translate('ui.node_alerts_scope_hint')}
              rules={[
                {
                  required: true,
                  type: 'array',
                  min: 1,
                  message: translate('ui.node_alerts_select_nodes_required'),
                },
              ]}
            >
              <Select
                mode="multiple"
                allowClear
                loading={nodesQuery.isFetching}
                optionFilterProp="label"
                placeholder={translate(
                  'ui.node_alerts_select_nodes_placeholder',
                )}
                options={nodeOptions}
                onChange={handleNodeSelectChange}
              />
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
                style={{ width: 180 }}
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
                  label: alertChannelOptionLabel(c),
                }))}
              />
            </Form.Item>

            <Form.Item label={translate('ui.node_alerts_notify_offline')}>
              <Flex align="center" gap={12} wrap>
                <Form.Item name="notifyOffline" valuePropName="checked" noStyle>
                  <Switch />
                </Form.Item>
                {notifyOffline && (
                  <Flex align="center" gap="small" wrap>
                    <Typography.Text type="secondary">
                      {translate('ui.node_alerts_offline_prefix')}
                    </Typography.Text>
                    <Form.Item
                      name="offlineMinutes"
                      noStyle
                      rules={[
                        {
                          required: true,
                          type: 'integer',
                          min: 1,
                          max: 1440,
                        },
                      ]}
                    >
                      <InputNumber min={1} max={1440} style={{ width: 92 }} />
                    </Form.Item>
                    <Typography.Text type="secondary">
                      {translate('ui.node_alerts_offline_suffix')}
                    </Typography.Text>
                  </Flex>
                )}
              </Flex>
            </Form.Item>

            <Form.Item label={translate('ui.node_alerts_notify_expiry')}>
              <Flex align="center" gap={12} wrap>
                <Form.Item name="notifyExpiry" valuePropName="checked" noStyle>
                  <Switch />
                </Form.Item>
                {notifyExpiry && (
                  <Flex align="center" gap="small" wrap>
                    <Typography.Text type="secondary">
                      {translate('ui.node_alerts_expiry_prefix')}
                    </Typography.Text>
                    <Form.Item
                      name="expiryDays"
                      noStyle
                      rules={[
                        { required: true, type: 'integer', min: 1, max: 90 },
                      ]}
                    >
                      <InputNumber min={1} max={90} style={{ width: 92 }} />
                    </Form.Item>
                    <Typography.Text type="secondary">
                      {translate('ui.node_alerts_expiry_suffix')}
                    </Typography.Text>
                  </Flex>
                )}
              </Flex>
            </Form.Item>
          </Form>
        </Space>
      )}
    </Modal>
  );
}
