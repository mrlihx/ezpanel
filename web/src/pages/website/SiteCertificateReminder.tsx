import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Button, Form, InputNumber, Modal, Select, Space, Switch } from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  alertChannelOptionLabel,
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
      onError(
        error instanceof Error
          ? error.message
          : translate('ui.failed_to_save_the_reminder'),
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <Space size="small" wrap>
      <Switch
        aria-label={translate('ui.synchronising_folder_2')}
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
        {translate('ui.set_reminder')}
      </Button>
      <Modal
        title={translate('ui.certificate_expiration_reminder')}
        open={open}
        okText={translate('ui.save_and_enable')}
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
                title: rule?.title ?? translate('ui.ssl_certificate_expire'),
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
            label={translate('ui.days_in_advance')}
            rules={[
              {
                required: true,
                message: translate(
                  'ui.please_fill_in_the_number_of_days_ahead',
                ),
              },
            ]}
          >
            <InputNumber
              min={1}
              max={365}
              precision={0}
              addonAfter={translate('ui.days_3')}
            />
          </Form.Item>
          <Form.Item
            name="channelIds"
            label={translate('ui.channel_of_notification')}
            rules={[
              {
                required: true,
                message: translate('ui.select_the_channel_for_notification'),
              },
            ]}
          >
            <Select
              mode="multiple"
              loading={channels.isFetching}
              placeholder={
                channels.isError
                  ? translate('ui.notifier_channel_reading_failed')
                  : translate('ui.selection_of_channels_for_notification')
              }
              options={channels.data?.list
                .filter(
                  (item) => item.enabled || rule?.channelIds.includes(item.id),
                )
                .map((item) => ({
                  value: item.id,
                  label: alertChannelOptionLabel(item),
                }))}
            />
          </Form.Item>
        </Form>
      </Modal>
    </Space>
  );
}
