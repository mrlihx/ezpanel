import { t as translate } from '../../i18n';
import { useState } from 'react';
import { App, Form, Input, InputNumber, Modal, Segmented, Select } from 'antd';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import type { RsyncRule, RsyncSender } from '../../api/rsync';
import HostToolDirectory from './HostToolDirectory';

type SenderFields = RsyncSender & { host?: string; port?: number };

export default function RsyncSenderEditor({
  sender,
  rules,
  saving,
  onClose,
  onSave,
}: {
  sender: RsyncSender;
  rules: RsyncRule[];
  saving: boolean;
  onClose: () => void;
  onSave: (row: RsyncSender) => Promise<unknown>;
}) {
  const { modal } = App.useApp();
  const [form] = Form.useForm<SenderFields>();
  const [local, setLocal] = useState(sender.destination.startsWith('/'));
  const schedule = Form.useWatch('schedule', form) ?? sender.schedule;
  const target =
    sender.destination && !sender.destination.startsWith('/')
      ? new URL(sender.destination)
      : undefined;
  function submit(fields: SenderFields) {
    const { host, port, ...values } = fields;
    let destination = values.destination;
    if (!local) {
      const hostname = host!.trim().replace(/^\[|\]$/g, '');
      const address = hostname.includes(':') ? `[${hostname}]` : hostname;
      const sameTarget =
        target &&
        target.hostname.replace(/^\[|\]$/g, '').toLowerCase() ===
          hostname.toLowerCase() &&
        Number(target.port || 873) === port &&
        sender.username === values.username;
      destination = sameTarget
        ? sender.destination
        : `rsync://${address}:${port}/${values.username}`;
    }
    const row = {
      ...values,
      id: sender.id,
      destination,
      username: local ? '' : values.username,
      password: local ? '' : values.password,
    };
    const save = () => onSave(row);
    if (row.mode === 'full')
      modal.confirm({
        title: translate('ui.save_full_sync_tasks'),
        content: translate(
          'ui.the_target_end_redundant_document_will_be_removed',
        ),
        onOk: save,
      });
    else void save();
  }
  return (
    <Modal
      open
      title={
        sender.id
          ? translate('ui.edit_send_job')
          : translate('ui.create_notification_task')
      }
      width={720}
      onCancel={onClose}
      onOk={() => form.submit()}
      confirmLoading={saving}
      destroyOnHidden
      maskClosable={false}
    >
      <ApplicationSettingsForm
        form={form}
        initialValues={{
          ...sender,
          host: target?.hostname.replace(/^\[|\]$/g, ''),
          port: Number(target?.port || 873),
        }}
        autoComplete="off"
        disabled={saving}
        onFinish={submit}
      >
        <Form.Item
          name="name"
          label={translate('ui.task_name')}
          rules={[{ required: true, whitespace: true }]}
        >
          <Input maxLength={256} />
        </Form.Item>
        <Form.Item
          name="source"
          label={translate('ui.directory_of_data_sources')}
          rules={[{ required: true }]}
        >
          <HostToolDirectory />
        </Form.Item>
        <Form.Item label={translate('ui.target_type')}>
          <Segmented
            value={local ? 'local' : 'remote'}
            options={[
              { value: 'remote', label: translate('ui.remote_rsync') },
              { value: 'local', label: translate('ui.directory') },
            ]}
            onChange={(value) => {
              setLocal(value === 'local');
              form.setFieldsValue({
                destination: '',
                host: '',
                username: '',
                password: '',
              });
            }}
          />
        </Form.Item>
        {local ? (
          <Form.Item
            name="destination"
            label={translate('ui.destination_directory')}
            rules={[{ required: true }]}
            preserve={false}
          >
            <HostToolDirectory />
          </Form.Item>
        ) : (
          <>
            <Form.Item
              name="host"
              label={translate('ui.ip_domain_name')}
              rules={[{ required: true, whitespace: true }]}
              preserve={false}
            >
              <Input
                placeholder={translate('ui.192_168_10_97_or_sync_example_com')}
              />
            </Form.Item>
            <Form.Item
              name="port"
              label={translate('ui.port')}
              rules={[{ required: true }]}
            >
              <InputNumber min={1} max={65535} precision={0} />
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
              rules={[{ required: !sender.id }]}
            >
              <Input.Password
                autoComplete="new-password"
                placeholder={
                  sender.id
                    ? translate(
                        'ui.leave_empty_the_password_when_the_address_and',
                      )
                    : translate('ui.fill_in_the_password_for_receiving_tasks')
                }
              />
            </Form.Item>
          </>
        )}
        <Form.Item
          name="mode"
          label={translate('ui.synchronisation_method')}
          rules={[{ required: true }]}
          extra={translate(
            'ui.keeps_the_target_end_extra_files_incrementally_and',
          )}
        >
          <Segmented
            options={[
              { value: 'incremental', label: translate('ui.incremental') },
              { value: 'full', label: translate('ui.full') },
            ]}
          />
        </Form.Item>
        <Form.Item
          name="bandwidthKb"
          label={translate('ui.speed_limit')}
          rules={[{ required: true }]}
          extra={translate('ui.represents_no_speed_limit')}
        >
          <InputNumber min={0} precision={0} addonAfter="KB/s" />
        </Form.Item>
        <Form.Item
          name="schedule"
          label={translate('ui.sync_period')}
          rules={[{ required: true }]}
        >
          <Segmented
            options={[
              { value: 'realtime', label: translate('ui.real_time_sync') },
              { value: 'interval', label: translate('ui.timesync') },
            ]}
          />
        </Form.Item>
        <Form.Item
          name="checkMinutes"
          label={translate('ui.timesync_check')}
          rules={[{ required: true }]}
          extra={
            schedule === 'realtime'
              ? translate('ui.0_indicates_that_the_time_check_is_closed')
              : translate('ui.0_means_to_close_automatic_sync_and_can')
          }
        >
          <InputNumber
            min={0}
            max={153722867}
            precision={0}
            addonBefore={translate('ui.every')}
            addonAfter={translate('ui.min_4')}
          />
        </Form.Item>
        <Form.Item name="ruleId" label={translate('ui.exclusion_rules')}>
          <Select
            allowClear
            placeholder={translate('ui.select_exclusion_rule')}
            options={rules.map((rule) => ({
              value: rule.id,
              label: rule.name,
            }))}
          />
        </Form.Item>
      </ApplicationSettingsForm>
    </Modal>
  );
}
