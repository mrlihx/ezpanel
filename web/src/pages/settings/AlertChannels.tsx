import { bi, t as translate } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { type ReactNode, useEffect, useState } from 'react';
import {
  ApiOutlined,
  AppstoreOutlined,
  DingdingOutlined,
  MailOutlined,
  PlusOutlined,
  WechatOutlined,
  WechatWorkOutlined,
} from '@ant-design/icons';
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
  QRCode,
  Radio,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  alertChannelName,
  alertChannels,
  deleteAlertChannel,
  fetchClawbotQRCode,
  pollClawbotQRCodeStatus,
  saveAlertChannel,
  setAlertChannelEnabled,
  syncClawbotSession,
  testAlertChannel,
  type AlertChannel,
  type AlertChannelInput,
  type AlertChannelKind,
} from '../../api/alerts';
import { usePluginList } from '../../api/plugin';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { LAYOUT, SPACING } from '../../styles/tokens';

type ChannelMeta = {
  kind: AlertChannelKind;
  label: string;
  description: string;
  icon: ReactNode;
  iconBg: string;
  available: boolean;
};

function FeishuBrandIcon() {
  return (
    <svg viewBox="0 0 24 24" width="22" height="22" fill="none">
      <path
        d="M5.2 4.2L15.4 9.5C16.2 9.9 16.5 10.9 16 11.7L12.6 17.1C11.9 18.2 10.4 18.6 9.3 17.9L5.2 15.2C4.6 14.8 4.2 14.1 4.2 13.4V5.1C4.2 4.3 4.8 3.9 5.2 4.2Z"
        fill="#00D6B9"
      />
      <path
        d="M19.8 7.6L11.7 12.1L10.3 18.3C10.1 19.1 10.9 19.7 11.6 19.4L19.1 15.6C19.7 15.3 20.1 14.7 20.1 14V8.2C20.1 7.7 20.1 7.4 19.8 7.6Z"
        fill="#3370FF"
      />
      <path
        d="M11.7 12.1L16 11.7L12.6 17.1C12.1 17.9 11.2 18.3 10.3 18.3L11.7 12.1Z"
        fill="#1456F0"
      />
    </svg>
  );
}

function TelegramBrandIcon() {
  return (
    <svg viewBox="0 0 24 24" width="20" height="20" fill="none">
      <path
        d="M20.665 3.717L2.935 10.554c-1.21.486-1.203 1.161-.222 1.462l4.552 1.42 10.532-6.645c.498-.303.953-.14.579.192l-8.533 7.701-.314 4.692c.46 0 .663-.211.921-.46l2.211-2.15 4.599 3.397c.848.467 1.457.227 1.668-.785l3.019-14.228c.309-1.239-.473-1.8-1.282-1.434z"
        fill="#FFFFFF"
      />
    </svg>
  );
}

function channelMetaDefaults(
  kind: AlertChannelKind,
  label: string,
): ChannelMeta {
  switch (kind) {
    case 'email':
      return {
        kind,
        label,
        description: bi(
          'SMTP 邮件消息通道，用于接收面板告警与报告推送',
          'SMTP email channel for receiving panel alerts and reports',
        ),
        icon: <MailOutlined />,
        iconBg: '#1677ff',
        available: true,
      };
    case 'wecom':
      return {
        kind,
        label,
        description: bi(
          '企业微信群机器人消息通道，支持 Markdown 与 @提醒',
          'WeCom group bot channel supporting Markdown and @mentions',
        ),
        icon: <WechatWorkOutlined />,
        iconBg: '#2b7bf5',
        available: true,
      };
    case 'dingtalk':
      return {
        kind,
        label,
        description: bi(
          '钉钉群机器人消息通道，支持安全加签与 @提醒',
          'DingTalk group bot channel supporting signature verification and @mentions',
        ),
        icon: <DingdingOutlined />,
        iconBg: '#0089ff',
        available: true,
      };
    case 'feishu':
      return {
        kind,
        label,
        description: bi(
          '飞书 / Lark 群机器人消息通道，支持交互卡片与签名校验',
          'Feishu / Lark group bot channel supporting interactive cards and signature verification',
        ),
        icon: <FeishuBrandIcon />,
        iconBg: '#eef6ff',
        available: true,
      };
    case 'weixin_clawbot':
      return {
        kind,
        label,
        description: bi(
          '微信 ClawBot（iLink 协议）个人微信消息通道，支持扫码绑定',
          'WeChat ClawBot (iLink protocol) personal WeChat channel with QR code binding',
        ),
        icon: <WechatOutlined />,
        iconBg: '#07c160',
        available: true,
      };
    case 'telegram':
      return {
        kind,
        label,
        description: bi(
          'Telegram Bot 消息通道，支持个人、群组与频道推送',
          'Telegram Bot channel supporting direct chats, groups, and channels',
        ),
        icon: <TelegramBrandIcon />,
        iconBg: 'linear-gradient(135deg, #2aabee 0%, #229ed9 100%)',
        available: true,
      };
    case 'webhook':
      return {
        kind,
        label,
        description: bi(
          '自定义 HTTP / Webhook 通道，可接入 Bark、Discord、ntfy 等',
          'Custom HTTP / Webhook channel compatible with Bark, Discord, ntfy, etc.',
        ),
        icon: <ApiOutlined />,
        iconBg: '#597ef7',
        available: true,
      };
    default:
      return {
        kind,
        label,
        description: bi(
          '扩展插件提供的通知渠道',
          'Notification channel provided by an extension plugin',
        ),
        icon: <AppstoreOutlined />,
        iconBg: '#722ed1',
        available: true,
      };
  }
}

function formatMentionSummary(row: AlertChannel) {
  const mode = row.mentionMode ?? (row.mentionAll ? 'all' : 'none');
  if (mode === 'all') return <Tag color="blue">{bi('@所有人', '@All')}</Tag>;
  if (mode === 'users') {
    const count = row.mentionTargets?.length ?? 0;
    return <Tag color="cyan">{bi(`指定 ${count} 人`, `${count} user(s)`)}</Tag>;
  }
  return (
    <Typography.Text type="secondary">
      {bi('不提醒', 'No mention')}
    </Typography.Text>
  );
}

function MentionFields({
  kind,
  form,
}: {
  kind: 'wecom' | 'dingtalk' | 'feishu';
  form: ReturnType<typeof Form.useForm<AlertChannelInput>>[0];
}) {
  const mentionMode = Form.useWatch('mentionMode', form) ?? 'none';
  const placeholder =
    kind === 'dingtalk'
      ? bi('请输入钉钉手机号或 UserID', 'Enter DingTalk phone number or UserID')
      : kind === 'wecom'
        ? bi(
            '请输入企业微信手机号或 UserID',
            'Enter WeCom phone number or UserID',
          )
        : bi(
            '请输入飞书用户 OpenID（如 ou_xxxx）',
            'Enter Feishu user OpenID (e.g. ou_xxxx)',
          );
  return (
    <>
      <Form.Item
        name="mentionMode"
        label={bi('提醒', 'Mention')}
        extra={bi(
          '「不提醒」仍会正常推送消息到群内，仅不 @ 任何成员',
          '"No mention" still sends messages to the group without @mentioning anyone',
        )}
      >
        <Radio.Group
          optionType="button"
          buttonStyle="solid"
          onChange={(e) => {
            if (e.target.value === 'users') {
              const cur = form.getFieldValue('mentionTargets') as
                string[] | undefined;
              if (!cur || cur.length === 0) {
                form.setFieldValue('mentionTargets', ['']);
              }
            }
          }}
          options={[
            {
              value: 'all',
              label: bi('所有用户(@所有人)', 'All users (@all)'),
            },
            { value: 'users', label: bi('指定用户', 'Specific users') },
            { value: 'none', label: bi('不提醒', 'No mention') },
          ]}
        />
      </Form.Item>
      {mentionMode === 'users' && (
        <Form.Item label={bi('指定用户', 'Specific Users')} required>
          <Form.List name="mentionTargets">
            {(fields, { add, remove }) => (
              <Flex vertical gap={SPACING.sm}>
                {fields.map((field) => (
                  <Flex key={field.key} align="center" gap={SPACING.sm}>
                    <Form.Item
                      {...field}
                      noStyle
                      rules={[
                        {
                          required: true,
                          whitespace: true,
                          message: bi(
                            '请输入用户标识',
                            'Please enter a user identifier',
                          ),
                        },
                      ]}
                    >
                      <Input autoComplete="off" placeholder={placeholder} />
                    </Form.Item>
                    {fields.length > 1 && (
                      <Button
                        type="link"
                        danger
                        size="small"
                        onClick={() => remove(field.name)}
                      >
                        {bi('删除', 'Remove')}
                      </Button>
                    )}
                  </Flex>
                ))}
                <div>
                  <Button
                    size="small"
                    icon={<PlusOutlined />}
                    onClick={() => add('')}
                  >
                    {bi('添加指定用户', 'Add User')}
                  </Button>
                </div>
              </Flex>
            )}
          </Form.List>
        </Form.Item>
      )}
    </>
  );
}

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
  const { message } = App.useApp();
  const [form] = Form.useForm<AlertChannelInput>();
  const method = Form.useWatch('method', form) ?? channel?.method ?? 'POST';
  const format = Form.useWatch('format', form) ?? channel?.format ?? 'json';
  const clearPassword = Form.useWatch('clearPassword', form);
  const clearSignSecret = Form.useWatch('clearSignSecret', form);
  const [qrState, setQrState] = useState<{
    qrcode: string;
    content: string;
    status: string;
  } | null>(null);
  const [qrLoading, setQrLoading] = useState(false);
  const [syncingSession, setSyncingSession] = useState(false);

  const qrCodeId = qrState?.qrcode;

  useEffect(() => {
    if (!qrCodeId || kind !== 'weixin_clawbot') return;
    let active = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const poll = async () => {
      if (!active) return;
      try {
        const res = await pollClawbotQRCodeStatus({
          qrcode: qrCodeId,
          apiBase: form.getFieldValue('apiBase'),
          verifyTLS: form.getFieldValue('verifyTLS'),
        });
        if (!active) return;
        if (res.status === 'confirmed' && res.botToken) {
          form.setFieldsValue({
            botToken: res.botToken,
            ...(res.ilinkUserId ? { chatId: res.ilinkUserId } : {}),
            ...(res.baseUrl ? { apiBase: res.baseUrl } : {}),
          });
          setQrState(null);
          void message.success(
            bi(
              '扫码绑定成功，已自动填入凭证',
              'QR code bound successfully; credentials filled automatically',
            ),
          );
          return;
        }
        if (res.status === 'expired') {
          setQrState(null);
          void message.warning(
            bi(
              '二维码已过期，请重新获取',
              'QR code expired, please generate a new one',
            ),
          );
          return;
        }
        setQrState((prev) =>
          prev ? { ...prev, status: res.status || 'wait' } : prev,
        );
      } catch {
        // 轮询偶发失败时不打断扫码流程
      }
      if (active) {
        timer = setTimeout(() => void poll(), 2000);
      }
    };
    timer = setTimeout(() => void poll(), 1500);
    return () => {
      active = false;
      if (timer) clearTimeout(timer);
    };
  }, [qrCodeId, kind, form, message]);

  const startClawbotQR = async () => {
    setQrLoading(true);
    try {
      const res = await fetchClawbotQRCode({
        apiBase: form.getFieldValue('apiBase'),
        verifyTLS: form.getFieldValue('verifyTLS'),
      });
      setQrState({
        qrcode: res.qrcode,
        content: res.qrcodeImgContent,
        status: 'wait',
      });
    } catch {
      // request() 已统一弹出错误提示
    } finally {
      setQrLoading(false);
    }
  };

  const handleSyncClawbotSession = async () => {
    setSyncingSession(true);
    try {
      const res = await syncClawbotSession({
        channelId: channel?.id,
        botToken: form.getFieldValue('botToken'),
        chatId: form.getFieldValue('chatId'),
        apiBase: form.getFieldValue('apiBase'),
        verifyTLS: form.getFieldValue('verifyTLS'),
      });
      if (res.contextToken) {
        form.setFieldsValue({
          contextToken: res.contextToken,
          ...(res.userId && !form.getFieldValue('chatId')
            ? { chatId: res.userId }
            : {}),
        });
        void message.success(
          bi('已同步到最新会话上下文', 'Synced to the latest session context'),
        );
      } else {
        void message.info(
          bi(
            '未检测到新消息，请先在微信中向 ClawBot 发送任意一条消息后再试',
            'No new message detected. Send any message to ClawBot in WeChat and try again.',
          ),
        );
      }
    } catch {
      // request() 已统一弹出错误提示
    } finally {
      setSyncingSession(false);
    }
  };

  const isWideModal = !kind.startsWith('plugin:');

  const initialMentionMode =
    channel?.mentionMode ?? (channel?.mentionAll ? 'all' : 'none');

  return (
    <Modal
      title={translate(
        'ui.configure',
        channel ? translate('ui.edit_2') : translate('ui.add_2'),
        label,
      )}
      open
      width={isWideModal ? LAYOUT.alertChannelModalWidth : LAYOUT.modalWidth}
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
                mentionMode: initialMentionMode,
                mentionTargets:
                  channel.mentionTargets && channel.mentionTargets.length > 0
                    ? channel.mentionTargets
                    : [''],
                msgType: channel.msgType || 'markdown',
              }
            : {
                enabled: true,
                isDefault: defaultChannel,
                smtpPort: 587,
                smtpMode: 'starttls',
                method: 'POST',
                format: 'json',
                apiBase:
                  kind === 'weixin_clawbot'
                    ? 'https://ilinkai.weixin.qq.com'
                    : 'https://api.telegram.org',
                mentionMode: 'none',
                mentionTargets: [''],
                msgType: 'markdown',
                verifyTLS: true,
              }
        }
        onFinish={(values) => {
          const cleanedTargets =
            values.mentionMode === 'users'
              ? (values.mentionTargets ?? [])
                  .map((item) => item.trim())
                  .filter(Boolean)
              : [];
          onSave({
            ...values,
            enabled: channel ? channel.enabled : true,
            mentionTargets: cleanedTargets,
            mentionAll: values.mentionMode === 'all',
            kind,
          });
        }}
      >
        <Form.Item
          name="name"
          label={translate('ui.configure_name')}
          rules={[{ required: true, whitespace: true }]}
        >
          <Input
            maxLength={64}
            placeholder={bi('机器人名称或备注', 'Bot name or note')}
          />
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
                  message: bi(
                    '请输入 Telegram Bot Token',
                    'Please enter Telegram Bot Token',
                  ),
                },
              ]}
            >
              <Input
                autoComplete="off"
                placeholder={bi(
                  '从 @BotFather 获取，例如 123456:ABC-DEF...',
                  'Obtained from @BotFather, e.g. 123456:ABC-DEF...',
                )}
              />
            </Form.Item>
            <Form.Item
              name="chatId"
              label="Chat ID"
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: bi(
                    '请输入接收通知的 Chat ID',
                    'Please enter the recipient Chat ID',
                  ),
                },
              ]}
              extra={bi(
                '个人账号或群组/频道的 Chat ID（群组通常为负数，如 -1001234567890）',
                'Personal, group, or channel Chat ID (groups are usually negative, e.g. -1001234567890)',
              )}
            >
              <Input
                autoComplete="off"
                placeholder={bi(
                  '例如 123456789 或 -1001234567890',
                  'e.g. 123456789 or -1001234567890',
                )}
              />
            </Form.Item>
            <Form.Item
              name="apiBase"
              label={bi('API 地址', 'API Base URL')}
              extra={bi(
                '默认 https://api.telegram.org；若服务器无法直连可填写自建反代地址',
                'Default: https://api.telegram.org; specify a custom reverse proxy if direct access is unavailable',
              )}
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
        ) : kind === 'wecom' ? (
          <>
            <Form.Item
              name="url"
              label={bi('Webhook 地址', 'Webhook URL')}
              rules={[
                {
                  required: !channel?.hasURL,
                  whitespace: true,
                  message: bi(
                    '请输入企业微信群机器人 Webhook 地址',
                    'Please enter the WeCom group bot Webhook URL',
                  ),
                },
              ]}
              extra={bi(
                '在企业微信群中添加自定义机器人后获取，例如 https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...',
                'Obtained after adding a custom bot to a WeCom group, e.g. https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...',
              )}
            >
              <Input.TextArea
                rows={2}
                autoComplete="off"
                placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..."
              />
            </Form.Item>
            <MentionFields kind="wecom" form={form} />
            <Form.Item
              name="msgType"
              label={bi('发送类型', 'Message Type')}
              extra={bi(
                '企业微信 @所有人 或 @手机号 时将自动以文本方式发送以确保提醒生效',
                'WeCom automatically sends as plain text when @all or @phone is used to ensure mentions work',
              )}
            >
              <Select
                options={[
                  { value: 'markdown', label: 'Markdown' },
                  {
                    value: 'text',
                    label: bi('纯文本 (text)', 'Plain text (text)'),
                  },
                ]}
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
        ) : kind === 'dingtalk' ? (
          <>
            <Form.Item
              name="url"
              label={bi('Webhook 地址', 'Webhook URL')}
              rules={[
                {
                  required: !channel?.hasURL,
                  whitespace: true,
                  message: bi(
                    '请输入钉钉群机器人 Webhook 地址',
                    'Please enter the DingTalk group bot Webhook URL',
                  ),
                },
              ]}
              extra={bi(
                '在钉钉群机器人设置中获取，例如 https://oapi.dingtalk.com/robot/send?access_token=...',
                'Obtained from DingTalk group bot settings, e.g. https://oapi.dingtalk.com/robot/send?access_token=...',
              )}
            >
              <Input.TextArea
                rows={2}
                autoComplete="off"
                placeholder="https://oapi.dingtalk.com/robot/send?access_token=..."
              />
            </Form.Item>
            <Form.Item
              name="signSecret"
              label={bi('加签密钥', 'Signing Secret')}
              extra={bi(
                '若钉钉机器人启用了「加签」安全设置，请填入 SEC 开头的密钥（选填）',
                'If signature verification is enabled for the DingTalk bot, enter the secret starting with SEC (optional)',
              )}
            >
              <Input.Password
                autoComplete="new-password"
                disabled={clearSignSecret}
                placeholder={
                  channel?.hasSignSecret
                    ? bi(
                        '留空沿用已有加签密钥',
                        'Leave empty to keep existing signing secret',
                      )
                    : bi('例如 SECxxxxxxxx...', 'e.g. SECxxxxxxxx...')
                }
              />
            </Form.Item>
            {channel?.hasSignSecret && (
              <Form.Item
                name="clearSignSecret"
                valuePropName="checked"
                label={bi('已有加签密钥', 'Existing Signing Secret')}
              >
                <Checkbox
                  onChange={(event) => {
                    if (event.target.checked)
                      form.setFieldValue('signSecret', undefined);
                  }}
                >
                  {bi('清除已有加签密钥', 'Clear existing signing secret')}
                </Checkbox>
              </Form.Item>
            )}
            <MentionFields kind="dingtalk" form={form} />
            <Form.Item
              name="verifyTLS"
              label={translate('ui.validation')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
          </>
        ) : kind === 'feishu' ? (
          <>
            <Form.Item
              name="url"
              label={bi('Webhook 地址', 'Webhook URL')}
              rules={[
                {
                  required: !channel?.hasURL,
                  whitespace: true,
                  message: bi(
                    '请输入飞书/Lark 群机器人 Webhook 地址',
                    'Please enter the Feishu / Lark group bot Webhook URL',
                  ),
                },
              ]}
              extra={bi(
                '在飞书群添加自定义机器人后获取，例如 https://open.feishu.cn/open-apis/bot/v2/hook/...',
                'Obtained after adding a custom bot to a Feishu group, e.g. https://open.feishu.cn/open-apis/bot/v2/hook/...',
              )}
            >
              <Input.TextArea
                rows={2}
                autoComplete="off"
                placeholder="https://open.feishu.cn/open-apis/bot/v2/hook/..."
              />
            </Form.Item>
            <Form.Item
              name="signSecret"
              label={bi('签名密钥', 'Signing Secret')}
              extra={bi(
                '若飞书机器人开启了「签名校验」，请填入对应密钥（选填）',
                'If signature verification is enabled for the Feishu bot, enter the signing secret (optional)',
              )}
            >
              <Input.Password
                autoComplete="new-password"
                disabled={clearSignSecret}
                placeholder={
                  channel?.hasSignSecret
                    ? bi(
                        '留空沿用已有签名密钥',
                        'Leave empty to keep existing signing secret',
                      )
                    : bi(
                        '选填，留空则不启用签名校验',
                        'Optional; leave empty to disable signature verification',
                      )
                }
              />
            </Form.Item>
            {channel?.hasSignSecret && (
              <Form.Item
                name="clearSignSecret"
                valuePropName="checked"
                label={bi('已有签名密钥', 'Existing Signing Secret')}
              >
                <Checkbox
                  onChange={(event) => {
                    if (event.target.checked)
                      form.setFieldValue('signSecret', undefined);
                  }}
                >
                  {bi('清除已有签名密钥', 'Clear existing signing secret')}
                </Checkbox>
              </Form.Item>
            )}
            <MentionFields kind="feishu" form={form} />
            <Form.Item
              name="verifyTLS"
              label={translate('ui.validation')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
          </>
        ) : kind === 'weixin_clawbot' ? (
          <>
            <Form.Item label={bi('扫码绑定', 'QR Code Binding')}>
              <Flex vertical gap={SPACING.sm}>
                <Space wrap>
                  <Button
                    loading={qrLoading}
                    onClick={() => void startClawbotQR()}
                  >
                    {qrState
                      ? bi('刷新二维码', 'Refresh QR Code')
                      : bi('微信扫码获取凭证', 'Scan with WeChat to Bind')}
                  </Button>
                  {qrState && (
                    <Button onClick={() => setQrState(null)}>
                      {bi('取消扫码', 'Cancel')}
                    </Button>
                  )}
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {bi(
                      '使用微信扫码确认后，将自动填入 Bot Token 与接收用户 ID',
                      'After scanning and confirming in WeChat, Bot Token and Recipient User ID will be filled automatically',
                    )}
                  </Typography.Text>
                </Space>
                {qrState && (
                  <Flex align="center" gap={SPACING.md}>
                    <QRCode value={qrState.content} size={160} />
                    <Flex vertical gap={4}>
                      <Typography.Text strong>
                        {qrState.status === 'scaned'
                          ? bi(
                              '已扫码，请在微信上点击确认',
                              'Scanned, please confirm in WeChat',
                            )
                          : bi(
                              '请使用微信扫描二维码',
                              'Please scan the QR code with WeChat',
                            )}
                      </Typography.Text>
                      <Typography.Text
                        type="secondary"
                        style={{ fontSize: 12 }}
                      >
                        {bi(
                          '授权完成后会自动填充下方配置，无需手动复制。',
                          'Credentials below will be filled automatically once authorized.',
                        )}
                      </Typography.Text>
                    </Flex>
                  </Flex>
                )}
              </Flex>
            </Form.Item>
            <Form.Item
              name="botToken"
              label="Bot Token"
              rules={[
                {
                  required: !channel?.hasBotToken,
                  whitespace: true,
                  message: bi(
                    '请扫码获取或输入微信 ClawBot Token',
                    'Please scan QR code or enter WeChat ClawBot Token',
                  ),
                },
              ]}
            >
              <Input
                autoComplete="off"
                placeholder={bi(
                  '扫码自动获取，或手动填入 bot_token',
                  'Filled via QR scan, or enter bot_token manually',
                )}
              />
            </Form.Item>
            <Form.Item
              name="chatId"
              label={bi('接收用户 ID', 'Recipient User ID')}
              rules={[
                {
                  required: true,
                  whitespace: true,
                  message: bi(
                    '请输入接收通知的微信用户 ID（ilink_user_id）',
                    'Please enter the recipient WeChat user ID (ilink_user_id)',
                  ),
                },
              ]}
              extra={bi(
                '扫码绑定后自动获取，格式通常为 xxx@im.wechat',
                'Automatically filled after QR binding, usually formatted as xxx@im.wechat',
              )}
            >
              <Input
                autoComplete="off"
                placeholder={bi(
                  '例如 o9cq809L...@im.wechat',
                  'e.g. o9cq809L...@im.wechat',
                )}
              />
            </Form.Item>
            <Form.Item
              label={bi('会话上下文', 'Session Context')}
              extra={bi(
                '微信 iLink 协议要求携带最近 24 小时内用户与机器人互动产生的 context_token；若发送提示上下文过期，先在微信给机器人发任意消息再点「同步会话」',
                'The WeChat iLink protocol requires a context_token from user-bot interaction within the last 24 hours. If sending reports an expired context, send any message to the bot in WeChat and click "Sync Session".',
              )}
            >
              <Flex gap={SPACING.sm}>
                <Form.Item name="contextToken" noStyle>
                  <Input
                    autoComplete="off"
                    placeholder={bi(
                      '选填；点击右侧「同步会话」自动拉取',
                      'Optional; click "Sync Session" on the right to fetch',
                    )}
                  />
                </Form.Item>
                <Button
                  loading={syncingSession}
                  onClick={() => void handleSyncClawbotSession()}
                >
                  {bi('同步会话', 'Sync Session')}
                </Button>
              </Flex>
            </Form.Item>
            <Form.Item
              name="apiBase"
              label={bi('API 地址', 'API Base URL')}
              extra={bi(
                '默认 https://ilinkai.weixin.qq.com',
                'Default: https://ilinkai.weixin.qq.com',
              )}
            >
              <Input
                autoComplete="off"
                placeholder="https://ilinkai.weixin.qq.com"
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
  const [managingKind, setManagingKind] = useState<AlertChannelKind>();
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
  const toggleEnabled = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      setAlertChannelEnabled(id, enabled),
    onSuccess: async (_, vars) => {
      void message.success(
        vars.enabled
          ? bi('已启用该渠道', 'Channel enabled')
          : bi('已停用该渠道', 'Channel disabled'),
      );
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
  const builtinKinds: AlertChannelKind[] = [
    'email',
    'wecom',
    'dingtalk',
    'feishu',
    'weixin_clawbot',
    'telegram',
    'webhook',
  ];
  const groups = new Map<AlertChannelKind, ChannelMeta>(
    builtinKinds.map((kind) => [
      kind,
      channelMetaDefaults(kind, alertChannelName(kind)),
    ]),
  );
  for (const plugin of plugins.data ?? []) {
    if (plugin.notificationProvider) {
      const pKind: AlertChannelKind = `plugin:${plugin.id}`;
      groups.set(pKind, {
        ...channelMetaDefaults(pKind, plugin.notificationProvider.title),
        available: plugin.runtimeStatus === 'running',
      });
    }
  }
  for (const row of list) {
    if (!groups.has(row.kind)) {
      groups.set(row.kind, {
        ...channelMetaDefaults(row.kind, alertChannelName(row.kind)),
        available: false,
      });
    }
  }

  const visibleMetas = [...groups.values()].filter(
    (meta) =>
      meta.available || list.some((channel) => channel.kind === meta.kind),
  );
  const managingMeta = managingKind ? groups.get(managingKind) : undefined;
  const managingRows = managingKind
    ? list.filter((channel) => channel.kind === managingKind)
    : [];

  return (
    <Flex vertical gap={SPACING.lg}>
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
      <Table<ChannelMeta>
        rowKey="kind"
        size="middle"
        loading={channels.isLoading}
        dataSource={visibleMetas}
        pagination={false}
        columns={[
          {
            title: bi('告警模块', 'Alert Module'),
            dataIndex: 'label',
            width: '40%',
            render: (_: string, meta) => (
              <Flex align="center" gap={SPACING.md}>
                <div
                  style={{
                    width: 36,
                    height: 36,
                    borderRadius: 10,
                    background: meta.iconBg,
                    color: '#fff',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    fontSize: 18,
                    flexShrink: 0,
                  }}
                >
                  {meta.icon}
                </div>
                <Flex vertical gap={2}>
                  <Typography.Text strong>{meta.label}</Typography.Text>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {meta.description}
                  </Typography.Text>
                </Flex>
              </Flex>
            ),
          },
          {
            title: bi('配置情况', 'Configuration'),
            key: 'status',
            render: (_, meta) => {
              const rows = list.filter((c) => c.kind === meta.kind);
              if (rows.length === 0) {
                return (
                  <Typography.Text type="danger">
                    {bi('未配置', 'Not configured')}
                  </Typography.Text>
                );
              }
              const enabledCount = rows.filter((r) => r.enabled).length;
              const previewNames = rows
                .slice(0, 3)
                .map((r) => bi(`【${r.name}】`, `[${r.name}]`))
                .join(bi('、', ', '));
              const suffix =
                rows.length > 3
                  ? bi(` 等 ${rows.length} 个配置`, ` and ${rows.length} total`)
                  : '';
              return (
                <Space size={SPACING.xs} wrap>
                  <Tag color={enabledCount > 0 ? 'success' : 'default'}>
                    {bi(
                      `已配置 ${rows.length} 个`,
                      `${rows.length} configured`,
                    )}
                  </Tag>
                  <Typography.Text>
                    {previewNames}
                    {suffix}
                  </Typography.Text>
                </Space>
              );
            },
          },
          {
            title: bi('操作', 'Actions'),
            key: 'action',
            width: 100,
            align: 'right',
            render: (_, meta) => (
              <Button
                type="link"
                disabled={
                  !channels.data ||
                  (!meta.available && !list.some((c) => c.kind === meta.kind))
                }
                onClick={() => setManagingKind(meta.kind)}
              >
                {bi('配置', 'Configure')}
              </Button>
            ),
          },
        ]}
      />

      {managingKind && managingMeta && (
        <Modal
          title={bi(
            `${managingMeta.label}配置`,
            `${managingMeta.label} Configuration`,
          )}
          open
          width={860}
          footer={null}
          onCancel={() => setManagingKind(undefined)}
        >
          <Flex vertical gap={SPACING.md}>
            <div>
              <Button
                type="primary"
                icon={<PlusOutlined />}
                disabled={!managingMeta.available}
                onClick={() => setEditing({ kind: managingKind })}
              >
                {bi('添加', 'Add')}
              </Button>
            </div>
            <Table<AlertChannel>
              rowKey="id"
              size="middle"
              loading={channels.isLoading}
              dataSource={managingRows}
              pagination={false}
              locale={{
                emptyText: translate(
                  'ui.not_yet_configure',
                  managingMeta.label,
                ),
              }}
              columns={[
                {
                  title: translate('ui.configure_name'),
                  dataIndex: 'name',
                  render: (name: string, row) => (
                    <Space size={SPACING.xs}>
                      {name}
                      {row.isDefault && <Tag>{translate('ui.default')}</Tag>}
                    </Space>
                  ),
                },
                ...(managingKind === 'email'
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
                  : managingKind === 'webhook'
                    ? [
                        {
                          title: translate('ui.webhook_address'),
                          dataIndex: 'webhookAddress',
                          ellipsis: true,
                          render: (value?: string) => value || '—',
                        },
                        {
                          title: translate('ui.method_of_request_2'),
                          dataIndex: 'method',
                          width: 90,
                        },
                      ]
                    : managingKind === 'telegram'
                      ? [
                          {
                            title: 'Chat ID',
                            dataIndex: 'chatId',
                            render: (value?: string) => value || '—',
                          },
                          {
                            title: bi('API 地址', 'API Base URL'),
                            dataIndex: 'apiBase',
                            ellipsis: true,
                            render: (value?: string) =>
                              value || 'https://api.telegram.org',
                          },
                        ]
                      : managingKind === 'wecom' ||
                          managingKind === 'dingtalk' ||
                          managingKind === 'feishu'
                        ? [
                            {
                              title: bi('Webhook 地址', 'Webhook URL'),
                              dataIndex: 'webhookAddress',
                              ellipsis: true,
                              render: (value?: string) => value || '—',
                            },
                            {
                              title: bi('提醒', 'Mention'),
                              key: 'mention',
                              width: 110,
                              render: (_: unknown, row: AlertChannel) =>
                                formatMentionSummary(row),
                            },
                            ...(managingKind !== 'wecom'
                              ? [
                                  {
                                    title: bi('签名校验', 'Signature'),
                                    dataIndex: 'hasSignSecret',
                                    width: 96,
                                    render: (value?: boolean) =>
                                      value ? (
                                        <Tag color="green">
                                          {bi('已配置', 'Configured')}
                                        </Tag>
                                      ) : (
                                        bi('未配置', 'Not configured')
                                      ),
                                  },
                                ]
                              : []),
                          ]
                        : managingKind === 'weixin_clawbot'
                          ? [
                              {
                                title: bi('接收用户 ID', 'Recipient User ID'),
                                dataIndex: 'chatId',
                                ellipsis: true,
                                render: (value?: string) => value || '—',
                              },
                              {
                                title: bi('会话上下文', 'Session Context'),
                                dataIndex: 'hasContextToken',
                                width: 100,
                                render: (value?: boolean) =>
                                  value ? (
                                    <Tag color="green">
                                      {bi('已同步', 'Synced')}
                                    </Tag>
                                  ) : (
                                    <Tag color="warning">
                                      {bi('待同步', 'Pending')}
                                    </Tag>
                                  ),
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
                  width: 84,
                  render: (enabled: boolean, row) => (
                    <Switch
                      size="small"
                      checked={enabled}
                      loading={
                        toggleEnabled.isPending &&
                        toggleEnabled.variables?.id === row.id
                      }
                      onChange={(checked) =>
                        toggleEnabled.mutate({ id: row.id, enabled: checked })
                      }
                    />
                  ),
                },
                {
                  title: translate('ui.actions_2'),
                  key: 'actions',
                  width: 180,
                  render: (_, row) => (
                    <Space size={SPACING.xs}>
                      <Button
                        type="link"
                        size="small"
                        onClick={() =>
                          setEditing({ kind: managingKind, channel: row })
                        }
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
        </Modal>
      )}

      {editing && (
        <AlertChannelEditor
          key={`${editing.kind}:${editing.channel?.id ?? 'new'}`}
          kind={editing.kind}
          label={
            groups.get(editing.kind)?.label ?? alertChannelName(editing.kind)
          }
          channel={editing.channel}
          defaultChannel={!list.some((row) => row.kind === editing.kind)}
          saving={save.isPending}
          onClose={() => setEditing(undefined)}
          onSave={(data) => save.mutate(data)}
        />
      )}
    </Flex>
  );
}
