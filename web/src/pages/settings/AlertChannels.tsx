import { t as translate } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  alertChannelName,
  alertChannels,
  deleteAlertChannel,
  saveAlertChannel,
  testAlertChannel,
  type AlertChannel,
  type AlertChannelInput,
  type AlertChannelKind,
} from '../../api/alerts';
import { usePluginList } from '../../api/plugin';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import ContentSizedTable from '../../components/ContentSizedTable';
import { LAYOUT, SPACING } from '../../styles/tokens';

function AlertChannelEditor({
  kind,
  label,
  channel,
  defaultChannel,
  saving,
  onClose,
  onSave,
}: {
  kind: AlertChannelKind;
  label: string;
  channel?: AlertChannel;
  defaultChannel: boolean;
  saving: boolean;
  onClose: () => void;
  onSave: (data: AlertChannelInput) => void;
}) {
  const [form] = Form.useForm<AlertChannelInput>();
  const method = Form.useWatch('method', form) ?? channel?.method ?? 'POST';
  const format = Form.useWatch('format', form) ?? channel?.format ?? 'json';
  const clearPassword = Form.useWatch('clearPassword', form);
  return (
    <Modal
      title={translate(
        'ui.configure',
        channel ? translate('ui.edit_2') : translate('ui.add_2'),
        label,
      )}
      open
      width={
        kind === 'email' || kind === 'webhook' || kind === 'telegram'
          ? LAYOUT.alertChannelModalWidth
          : LAYOUT.modalWidth
      }
      confirmLoading={saving}
      onCancel={onClose}
      onOk={() => form.submit()}
      okText={translate('ui.save_2')}
    >
      <ApplicationSettingsForm<AlertChannelInput>
        form={form}
        initialValues={
          channel
            ? {
                ...channel,
                ...(channel.webhookAddress
                  ? { url: channel.webhookAddress }
                  : {}),
              }
            : {
                enabled: true,
                isDefault: defaultChannel,
                smtpPort: 587,
                smtpMode: 'starttls',
                method: 'POST',
                format: 'json',
                apiBase: 'https://api.telegram.org',
                verifyTLS: true,
              }
        }
        onFinish={(values) => onSave({ ...values, kind })}
      >
        <Form.Item
          name="name"
          label={translate('ui.configure_name')}
          rules={[{ required: true, whitespace: true }]}
        >
          <Input maxLength={64} />
        </Form.Item>
        {kind === 'email' ? (
          <>
            <Form.Item
              name="smtpHost"
              label={translate('ui.smtp_server')}
              rules={[{ required: true, whitespace: true }]}
            >
              <Input placeholder={translate('ui.domain_name_or_ip_address')} />
            </Form.Item>
            <Form.Item
              name="smtpPort"
              label={translate('ui.smtp_port')}
              rules={[{ required: true, type: 'integer', min: 1, max: 65535 }]}
            >
              <InputNumber min={1} max={65535} precision={0} />
            </Form.Item>
            <Form.Item
              name="smtpMode"
              label={translate('ui.encryption')}
              rules={[{ required: true }]}
            >
              <Select
                options={[
                  { value: 'starttls', label: 'STARTTLS' },
                  { value: 'tls', label: 'SSL/TLS' },
                  { value: 'plain', label: translate('ui.no_encryption') },
                ]}
              />
            </Form.Item>
            <Form.Item
              name="from"
              label={translate('ui.sender_address')}
              rules={[{ required: true, whitespace: true }]}
            >
              <Input />
            </Form.Item>
            <Form.Item name="username" label={translate('ui.smtp_username')}>
              <Input
                autoComplete="off"
                placeholder={translate('ui.empty_mailbox')}
              />
            </Form.Item>
            <Form.Item
              name="password"
              label={translate('ui.password_or_authorization_code')}
            >
              <Input.Password
                autoComplete="new-password"
                disabled={clearPassword}
                placeholder={
                  channel?.hasPassword
                    ? translate(
                        'ui.leave_empty_to_use_the_password_already_available',
                      )
                    : translate(
                        'ui.fill_in_when_smtp_authentication_is_required',
                      )
                }
              />
            </Form.Item>
            {channel?.hasPassword && (
              <Form.Item
                name="clearPassword"
                valuePropName="checked"
                label={translate('ui.password_already_available')}
              >
                <Checkbox
                  onChange={(event) => {
                    if (event.target.checked)
                      form.setFieldValue('password', undefined);
                  }}
                >
                  {translate('ui.clear_existing_password')}
                </Checkbox>
              </Form.Item>
            )}
            <Form.Item
              name="recipients"
              label={translate('ui.recipient_address')}
              rules={[{ required: true, type: 'array', min: 1 }]}
            >
              <Select
                mode="tags"
                tokenSeparators={['\n', ',', '，', ';', '；']}
                placeholder={translate(
                  'ui.press_back_to_the_car_after_entering_the',
                )}
              />
            </Form.Item>
          </>
        ) : kind === 'webhook' ? (
          <>
            <Form.Item
              name="url"
              label={translate('ui.webhook_address')}
              rules={[{ required: !channel?.hasURL, whitespace: true }]}
            >
              <Input
                autoComplete="off"
                placeholder={
                  channel?.hasURL
                    ? translate(
                        'ui.leave_empty_to_continue_with_existing_address',
                      )
                    : translate('ui.http_or_https_address')
                }
              />
            </Form.Item>
            <Form.Item
              name="method"
              label={translate('ui.method_of_request_2')}
              rules={[{ required: true }]}
            >
              <Select
                options={['GET', 'POST', 'PUT', 'PATCH'].map((value) => ({
                  value,
                  label: value,
                }))}
              />
            </Form.Item>
            {method !== 'GET' && (
              <Form.Item
                name="format"
                label={translate('ui.data_format')}
                rules={[{ required: true }]}
              >
                <Select
                  options={[
                    { value: 'json', label: 'JSON' },
                    { value: 'form', label: translate('ui.form_url_encoding') },
                  ]}
                />
              </Form.Item>
            )}
            <Form.Item
              name="params"
              label={translate('ui.request_parameters')}
              extra={
                channel?.hasParams
                  ? translate(
                      'ui.leave_empty_to_follow_existing_parameters_and_fill',
                    )
                  : translate('ui.leave_empty_to_send_the_default_title_and')
              }
            >
              <Input.TextArea
                rows={4}
                style={{ resize: 'vertical' }}
                placeholder={
                  method === 'GET' || format === 'form'
                    ? 'title={{title}}\nbody={{message}}'
                    : '{"title":"{{title}}","message":"{{message}}"}'
                }
              />
            </Form.Item>
            <Form.Item
              name="headers"
              label={translate('ui.request_header')}
              extra={
                channel?.hasHeaders
                  ? translate(
                      'ui.leave_empty_the_existing_request_header_and_fill',
                    )
                  : translate('ui.optional_fill_in_json_objects')
              }
            >
              <Input.TextArea
                rows={4}
                style={{ resize: 'vertical' }}
                placeholder={'{"Authorization":"Bearer …"}'}
              />
            </Form.Item>
            <Form.Item
              name="verifyTLS"
              label={translate('ui.validation')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
          </>
        ) : kind === 'telegram' ? (
          <>
            <Form.Item
              name="botToken"
              label="Bot Token"
              rules={[
                {
                  required: !channel?.hasBotToken,
                  whitespace: true,
                  message: '请输入 Telegram Bot Token',
                },
              ]}
            >
              <Input
                autoComplete="off"
                placeholder="从 @BotFather 获取，例如 123456:ABC-DEF..."
              />
            </Form.Item>
            <Form.Item
              name="chatId"
              label="Chat ID"
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: '请输入接收通知的 Chat ID',
                },
              ]}
              extra="个人账号或群组/频道的 Chat ID（群组通常为负数，如 -1001234567890）"
            >
              <Input
                autoComplete="off"
                placeholder="例如 123456789 或 -1001234567890"
              />
            </Form.Item>
            <Form.Item
              name="apiBase"
              label="API 地址"
              extra="默认 https://api.telegram.org；若服务器无法直连可填写自建反代地址"
            >
              <Input
                autoComplete="off"
                placeholder="https://api.telegram.org"
              />
            </Form.Item>
            <Form.Item
              name="verifyTLS"
              label={translate('ui.validation')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
          </>
        ) : (
          <Form.Item
            name="target"
            label={translate('ui.notification_of_targets')}
          >
            <Input
              maxLength={256}
              placeholder={translate(
                'ui.recipients_or_groups_to_fill_in_plugin_requirements',
              )}
            />
          </Form.Item>
        )}
        <Form.Item
          name="enabled"
          label={translate('ui.enable_configuration')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item
          name="isDefault"
          label={translate('ui.set_as_default')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
      </ApplicationSettingsForm>
    </Modal>
  );
}

export default function AlertChannels() {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const [editing, setEditing] = useState<{
    kind: AlertChannelKind;
    channel?: AlertChannel;
  }>();
  const channels = useQuery({
    queryKey: ['settings-alerts', 'channels'],
    queryFn: alertChannels,
  });
  const plugins = usePluginList(true);
  const refresh = () =>
    Promise.all([
      client.invalidateQueries({ queryKey: ['settings-alerts', 'channels'] }),
      client.invalidateQueries({ queryKey: ['alert-channels'] }),
    ]);
  const save = useMutation({
    mutationFn: (data: AlertChannelInput) =>
      saveAlertChannel(editing?.channel?.id, data),
    onSuccess: async () => {
      setEditing(undefined);
      void message.success(translate('ui.the_alarm_channel_is_preserved'));
      await refresh();
    },
  });
  const test = useMutation({
    mutationFn: testAlertChannel,
    onSuccess: ({ success, error }) => {
      if (success) void message.success(translate('ui.test_notification_sent'));
      else
        void message.error(
          error || translate('ui.test_notification_sent_failed'),
        );
      void client.invalidateQueries({ queryKey: ['settings-alerts', 'logs'] });
    },
  });
  const list = channels.data?.list ?? [];
  const groups = new Map<
    AlertChannelKind,
    { label: string; available: boolean }
  >([
    ['email', { label: alertChannelName('email'), available: true }],
    ['webhook', { label: alertChannelName('webhook'), available: true }],
    ['telegram', { label: alertChannelName('telegram'), available: true }],
  ]);
  for (const plugin of plugins.data ?? []) {
    if (plugin.notificationProvider) {
      groups.set(`plugin:${plugin.id}`, {
        label: plugin.notificationProvider.title,
        available: plugin.runtimeStatus === 'running',
      });
    }
  }
  for (const row of list) {
    if (!groups.has(row.kind))
      groups.set(row.kind, {
        label: alertChannelName(row.kind),
        available: false,
      });
  }
  return (
    <Flex vertical gap={SPACING.xl}>
      {channels.error && (
        <Alert
          type="error"
          showIcon
          message={channels.error.message}
          action={
            <Button size="small" onClick={() => void channels.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      {[...groups].map(([kind, { label, available }]) => {
        const rows = list.filter((channel) => channel.kind === kind);
        if (!available && !rows.length) return null;
        return (
          <Flex key={kind} vertical gap={SPACING.md}>
            <Flex align="center" gap={SPACING.md} justify="space-between" wrap>
              <Typography.Title level={5} style={{ margin: 0 }}>
                {label}
              </Typography.Title>
              <Button
                type="primary"
                disabled={!channels.data || !available}
                onClick={() => setEditing({ kind })}
              >
                {translate('ui.add_2')}
                {label}
                {translate('ui.configuration')}
              </Button>
            </Flex>
            <ContentSizedTable<AlertChannel>
              fillColumn={kind === 'webhook' ? 'webhookAddress' : 'name'}
              rowKey="id"
              size="middle"
              loading={channels.isLoading}
              dataSource={rows}
              pagination={false}
              locale={{ emptyText: translate('ui.not_yet_configure', label) }}
              columns={[
                {
                  title: translate('ui.configure_name'),
                  dataIndex: 'name',
                  render: (name: string, row) => (
                    <Space size={SPACING.sm}>
                      {name}
                      {row.isDefault && <Tag>{translate('ui.default')}</Tag>}
                    </Space>
                  ),
                },
                ...(kind === 'email'
                  ? [
                      {
                        title: translate('ui.sender_address'),
                        dataIndex: 'from',
                        render: (value?: string) => value || '—',
                      },
                      {
                        title: translate('ui.recipient_address'),
                        dataIndex: 'recipients',
                        render: (value?: string[]) => value?.join(', ') || '—',
                      },
                    ]
                  : kind === 'webhook'
                    ? [
                        {
                          title: translate('ui.webhook_address'),
                          dataIndex: 'webhookAddress',
                          render: (value?: string) => value || '—',
                        },
                        {
                          title: translate('ui.method_of_request_2'),
                          dataIndex: 'method',
                        },
                      ]
                    : kind === 'telegram'
                      ? [
                          {
                            title: 'Chat ID',
                            dataIndex: 'chatId',
                            render: (value?: string) => value || '—',
                          },
                          {
                            title: 'API 地址',
                            dataIndex: 'apiBase',
                            render: (value?: string) =>
                              value || 'https://api.telegram.org',
                          },
                        ]
                      : [
                          {
                            title: translate('ui.notification_of_targets'),
                            dataIndex: 'target',
                          },
                        ]),
                {
                  title: translate('ui.status_3'),
                  dataIndex: 'enabled',
                  render: (enabled: boolean) => (
                    <Tag color={enabled ? 'success' : 'default'}>
                      {enabled
                        ? translate('ui.enabled_2')
                        : translate('ui.disabled_2')}
                    </Tag>
                  ),
                },
                {
                  title: translate('ui.actions_2'),
                  key: 'actions',
                  render: (_, row) => (
                    <Space size={SPACING.xs}>
                      <Button
                        type="link"
                        size="small"
                        onClick={() => setEditing({ kind, channel: row })}
                      >
                        {translate('ui.edit_2')}
                      </Button>
                      <Button
                        type="link"
                        size="small"
                        loading={test.isPending && test.variables === row.id}
                        disabled={test.isPending}
                        onClick={() => test.mutate(row.id)}
                      >
                        {translate('ui.send_test')}
                      </Button>
                      <Button
                        type="link"
                        size="small"
                        danger
                        onClick={() =>
                          modal.confirm({
                            title: translate(
                              'ui.delete_the_alarm_channel',
                              row.name,
                            ),
                            okText: translate('ui.delete_3'),
                            okButtonProps: { danger: true },
                            onOk: async () => {
                              await deleteAlertChannel(row.id);
                              await Promise.all([
                                removeCachedRows(
                                  client,
                                  ['settings-alerts', 'channels'],
                                  (item) => item.id === row.id,
                                ),
                                removeCachedRows(
                                  client,
                                  ['alert-channels'],
                                  (item) => item.id === row.id,
                                ),
                              ]);
                              void message.success(
                                translate('ui.notification_channel_deleted'),
                              );
                            },
                          })
                        }
                      >
                        {translate('ui.delete_3')}
                      </Button>
                    </Space>
                  ),
                },
              ]}
            />
          </Flex>
        );
      })}
      {editing && (
        <AlertChannelEditor
          {...editing}
          label={
            groups.get(editing.kind)?.label ?? alertChannelName(editing.kind)
          }
          defaultChannel={
            !list.some(
              (channel) => channel.kind === editing.kind && channel.isDefault,
            )
          }
          saving={save.isPending}
          onClose={() => setEditing(undefined)}
          onSave={(data) => save.mutate(data)}
        />
      )}
    </Flex>
  );
}
