import { useState } from 'react';
import { Button, Form, InputNumber, Modal, Select, Space, Switch } from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  alertChannels,
  alertRules,
  saveAlertRule,
  setAlertRuleEnabled,
} from '../../api/alerts';
import { useAuth } from '../../stores/auth';

type ReminderInput = { days: number; channelIds: string[] };

export default function SiteCertificateReminder({
  target,
  disabled,
  onError,
}: {
  target?: string;
  disabled: boolean;
  onError: (error: string) => void;
}) {
  const user = useAuth((state) => state.user);
  const canManage =
    user?.role === 'admin' ||
    user?.permissions
      ?.split(',')
      .some((value) => ['*', 'alerts'].includes(value.trim()));
  const [open, setOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [form] = Form.useForm<ReminderInput>();
  const client = useQueryClient();
  const rules = useQuery({
    queryKey: ['settings-alerts', 'rules', 'certificate', target],
    queryFn: ({ signal }) =>
      alertRules({ kind: 'certificate', target }, signal),
    enabled: !!target && !!canManage,
  });
  const channels = useQuery({
    queryKey: ['settings-alerts', 'channels'],
    queryFn: alertChannels,
    enabled: open,
  });
  const matchedRules =
    rules.data?.list.filter(
      (rule) => rule.kind === 'certificate' && rule.target === target,
    ) ?? [];
  const rule = matchedRules.find((item) => item.enabled) ?? matchedRules[0];

  function configure() {
    form.setFieldsValue({
      days: rule?.days ?? 30,
      channelIds: rule?.channelIds ?? [],
    });
    setOpen(true);
  }

  async function update(action: () => Promise<unknown>) {
    setSaving(true);
    try {
      await action();
      await client.invalidateQueries({
        queryKey: ['settings-alerts', 'rules'],
      });
      setOpen(false);
    } catch (error) {
      onError(error instanceof Error ? error.message : '提醒保存失败');
    } finally {
      setSaving(false);
    }
  }

  return (
    <Space size="small" wrap>
      <Switch
        aria-label="到期提醒"
        checked={!!rule?.enabled}
        disabled={
          disabled || !target || !canManage || rules.isPending || rules.isError
        }
        loading={saving}
        onChange={(enabled) => {
          if (!rule) configure();
          else
            void update(async () => {
              const changed = matchedRules.filter(
                (item) => item.enabled !== enabled,
              );
              for (const item of enabled ? changed.slice(0, 1) : changed) {
                await setAlertRuleEnabled(item.id, enabled);
              }
            });
        }}
      />
      <Button
        type="link"
        size="small"
        disabled={
          disabled ||
          !target ||
          !canManage ||
          saving ||
          rules.isPending ||
          rules.isError
        }
        onClick={configure}
      >
        设置提醒
      </Button>
      <Modal
        title="证书到期提醒"
        open={open}
        okText="保存并启用"
        okButtonProps={{ disabled: channels.isPending || channels.isError }}
        confirmLoading={saving}
        onOk={() => form.submit()}
        onCancel={() => setOpen(false)}
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ flex: '96px' }}
          labelAlign="left"
          onFinish={(values) => {
            if (!target) return;
            void update(() =>
              saveAlertRule(rule?.id, {
                title: rule?.title ?? 'SSL 证书到期',
                enabled: true,
                kind: 'certificate',
                target,
                days: values.days,
                channelIds: values.channelIds,
                intervalSeconds: rule?.intervalSeconds ?? 3600,
                maxDaily: rule?.maxDaily ?? 1,
              }),
            );
          }}
        >
          <Form.Item
            name="days"
            label="提前天数"
            rules={[{ required: true, message: '请填写提前天数' }]}
          >
            <InputNumber min={1} max={365} precision={0} addonAfter="天" />
          </Form.Item>
          <Form.Item
            name="channelIds"
            label="通知渠道"
            rules={[{ required: true, message: '请选择通知渠道' }]}
          >
            <Select
              mode="multiple"
              loading={channels.isFetching}
              placeholder={
                channels.isError ? '通知渠道读取失败' : '选择通知渠道'
              }
              options={channels.data?.list
                .filter(
                  (item) => item.enabled || rule?.channelIds.includes(item.id),
                )
                .map((item) => ({ value: item.id, label: item.name }))}
            />
          </Form.Item>
        </Form>
      </Modal>
    </Space>
  );
}
