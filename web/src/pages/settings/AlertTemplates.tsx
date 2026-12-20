import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Flex,
  Form,
  Input,
  Popconfirm,
  Row,
  Segmented,
  Space,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  alertTemplates,
  resetAlertTemplate,
  saveAlertTemplate,
  type AlertTemplateKind,
} from '../../api/alerts';
import { bi } from '../../i18n';
import { SPACING } from '../../styles/tokens';

const TEMPLATE_VARIABLES = [
  { key: '{{title}}', label: bi('告警标题', 'Alert Title') },
  { key: '{{message}}', label: bi('告警详情', 'Alert Details') },
  { key: '{{host}}', label: bi('主机名', 'Hostname') },
  { key: '{{ip}}', label: bi('服务器 IP', 'Server IP') },
  { key: '{{time}}', label: bi('触发时间', 'Triggered At') },
  { key: '{{panel}}', label: bi('面板名称', 'Panel Name') },
];

const SAMPLE_VALUES: Record<string, string> = {
  '{{title}}': bi('主机磁盘使用率过高', 'High Host Disk Usage'),
  '{{message}}': bi(
    '挂载点 / 当前使用率 91.5%，已超过设定阈值 85%',
    'Mount point / usage is at 91.5%, exceeding the 85% threshold',
  ),
  '{{host}}': 'prod-web-01',
  '{{ip}}': '203.0.113.10',
  '{{time}}': '2026-12-18 14:30:00',
  '{{panel}}': 'EzPanel',
};

function renderPreview(text: string, isHtml: boolean) {
  let out = text || '';
  for (const [k, v] of Object.entries(SAMPLE_VALUES)) {
    const val = isHtml ? v.replace(/\n/g, '<br/>') : v;
    out = out.split(k).join(val);
  }
  return out;
}

export default function AlertTemplates() {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [kind, setKind] = useState<AlertTemplateKind>('email');
  const [form] = Form.useForm<{ title: string; body: string }>();

  const query = useQuery({
    queryKey: ['settings-alerts', 'templates'],
    queryFn: alertTemplates,
  });

  const current = query.data?.[kind];
  const currentUpdatedAt = current?.updatedAt ?? '';
  useEffect(() => {
    if (current) {
      form.setFieldsValue({ title: current.title, body: current.body });
    }
    // 仅在切换模板类型或服务端版本更新时同步表单，避免刷新引用覆盖编辑中的内容
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kind, currentUpdatedAt, form]);

  const watchedTitle = Form.useWatch('title', form) ?? current?.title ?? '';
  const watchedBody = Form.useWatch('body', form) ?? current?.body ?? '';

  const save = useMutation({
    mutationFn: (payload: {
      targetKind: AlertTemplateKind;
      values: { title: string; body: string };
    }) => saveAlertTemplate(payload.targetKind, payload.values),
    onSuccess: async () => {
      void message.success(bi('通知模板已保存', 'Notification template saved'));
      await client.invalidateQueries({
        queryKey: ['settings-alerts', 'templates'],
      });
    },
  });

  const reset = useMutation({
    mutationFn: (targetKind: AlertTemplateKind) =>
      resetAlertTemplate(targetKind),
    onSuccess: async (tpl, targetKind) => {
      if (targetKind === kind) {
        form.setFieldsValue({ title: tpl.title, body: tpl.body });
      }
      void message.success(
        bi('已恢复内置默认模板', 'Restored built-in default template'),
      );
      await client.invalidateQueries({
        queryKey: ['settings-alerts', 'templates'],
      });
    },
  });

  const insertVariable = (token: string) => {
    const body = form.getFieldValue('body') ?? '';
    form.setFieldValue('body', body + token);
  };

  const isHtmlPreview =
    kind === 'email' && /(<html|<body|<table|<div)/i.test(watchedBody.trim());
  const previewTitle = renderPreview(watchedTitle, false);
  const previewBody = renderPreview(watchedBody, isHtmlPreview);

  return (
    <Flex vertical gap={SPACING.lg}>
      <Alert
        type="info"
        showIcon
        message={bi(
          '面板内所有告警任务、拨测、WAF、多机节点、域名到期与 SSH 登录告警均会按对应渠道类型套用此处的通知模板。',
          'All alert tasks, probes, WAF, multi-node, domain expiry, and SSH login alerts use the templates configured here based on channel type.',
        )}
      />
      {query.isError && (
        <Alert
          type="error"
          showIcon
          message={bi(
            '加载通知模板失败',
            'Failed to load notification templates',
          )}
          action={
            <Button size="small" onClick={() => void query.refetch()}>
              {bi('重试', 'Retry')}
            </Button>
          }
        />
      )}
      <Flex align="center" justify="space-between" wrap gap={SPACING.md}>
        <Segmented<AlertTemplateKind>
          value={kind}
          disabled={save.isPending || reset.isPending}
          onChange={setKind}
          options={[
            { label: bi('邮箱', 'Email'), value: 'email' },
            { label: 'Webhook', value: 'webhook' },
            { label: 'Telegram', value: 'telegram' },
            { label: bi('企业微信', 'WeCom'), value: 'wecom' },
            { label: bi('钉钉', 'DingTalk'), value: 'dingtalk' },
            { label: bi('飞书', 'Feishu'), value: 'feishu' },
            {
              label: bi('微信 ClawBot', 'WeChat ClawBot'),
              value: 'weixin_clawbot',
            },
          ]}
        />
        <Space>
          <Popconfirm
            title={bi(
              '确认恢复为面板内置默认模板？',
              'Restore the built-in default template?',
            )}
            onConfirm={() => reset.mutate(kind)}
          >
            <Button loading={reset.isPending} disabled={query.isError}>
              {bi('恢复默认模板', 'Reset to Default')}
            </Button>
          </Popconfirm>
          <Button
            type="primary"
            loading={save.isPending}
            disabled={query.isError}
            onClick={() => form.submit()}
          >
            {bi('保存模板', 'Save Template')}
          </Button>
        </Space>
      </Flex>

      <Row gutter={[16, 16]}>
        <Col xs={24} lg={12}>
          <Card
            size="small"
            title={
              kind === 'email'
                ? bi(
                    '邮箱模板编辑（支持 HTML）',
                    'Email Template Editor (HTML supported)',
                  )
                : kind === 'telegram'
                  ? bi('Telegram 模板编辑', 'Telegram Template Editor')
                  : kind === 'wecom'
                    ? bi(
                        '企业微信模板编辑（支持 Markdown）',
                        'WeCom Template Editor (Markdown supported)',
                      )
                    : kind === 'dingtalk'
                      ? bi(
                          '钉钉模板编辑（支持 Markdown）',
                          'DingTalk Template Editor (Markdown supported)',
                        )
                      : kind === 'feishu'
                        ? bi(
                            '飞书卡片模板编辑（支持 Markdown）',
                            'Feishu Card Template Editor (Markdown supported)',
                          )
                        : kind === 'weixin_clawbot'
                          ? bi(
                              '微信 ClawBot 模板编辑',
                              'WeChat ClawBot Template Editor',
                            )
                          : bi('Webhook 模板编辑', 'Webhook Template Editor')
            }
            loading={query.isLoading}
          >
            <Form
              form={form}
              layout="vertical"
              onFinish={(values) => save.mutate({ targetKind: kind, values })}
            >
              <Form.Item
                name="title"
                label={bi('通知标题模板', 'Notification Title Template')}
                rules={[
                  {
                    required: true,
                    whitespace: true,
                    message: bi(
                      '请输入标题模板',
                      'Please enter a title template',
                    ),
                  },
                ]}
              >
                <Input maxLength={200} />
              </Form.Item>
              <Form.Item
                name="body"
                label={bi('通知正文模板', 'Notification Body Template')}
                rules={[
                  {
                    required: true,
                    whitespace: true,
                    message: bi(
                      '请输入正文模板',
                      'Please enter a body template',
                    ),
                  },
                ]}
                extra={
                  <Space size={[6, 6]} wrap style={{ marginTop: 8 }}>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {bi('点击插入变量：', 'Click to insert variable:')}
                    </Typography.Text>
                    {TEMPLATE_VARIABLES.map((v) => (
                      <Tag
                        key={v.key}
                        color="blue"
                        style={{ cursor: 'pointer', margin: 0 }}
                        onClick={() => insertVariable(v.key)}
                      >
                        {v.key} {v.label}
                      </Tag>
                    ))}
                  </Space>
                }
              >
                <Input.TextArea
                  rows={14}
                  style={{
                    resize: 'vertical',
                    fontFamily:
                      'ui-monospace, SFMono-Regular, Menlo, monospace',
                    fontSize: 12,
                  }}
                />
              </Form.Item>
            </Form>
          </Card>
        </Col>
        <Col xs={24} lg={12}>
          <Card size="small" title={bi('实时预览', 'Live Preview')}>
            <Flex vertical gap={SPACING.md}>
              <div>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {bi('标题预览', 'Title Preview')}
                </Typography.Text>
                <div
                  style={{
                    marginTop: 4,
                    padding: '8px 12px',
                    borderRadius: 6,
                    background: 'var(--ant-color-fill-quaternary)',
                    fontWeight: 500,
                  }}
                >
                  {previewTitle || '—'}
                </div>
              </div>
              <div>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {bi('正文预览', 'Body Preview')}
                </Typography.Text>
                {isHtmlPreview ? (
                  <iframe
                    title="email-template-preview"
                    sandbox=""
                    srcDoc={previewBody}
                    style={{
                      marginTop: 4,
                      width: '100%',
                      height: 360,
                      border: '1px solid var(--ant-color-border-secondary)',
                      borderRadius: 8,
                      background: '#f3f5f8',
                    }}
                  />
                ) : (
                  <pre
                    style={{
                      marginTop: 4,
                      padding: 14,
                      minHeight: 200,
                      whiteSpace: 'pre-wrap',
                      wordBreak: 'break-word',
                      borderRadius: 8,
                      background: 'var(--ant-color-fill-quaternary)',
                      border: '1px solid var(--ant-color-border-secondary)',
                      fontFamily:
                        'ui-monospace, SFMono-Regular, Menlo, monospace',
                      fontSize: 13,
                      lineHeight: 1.7,
                    }}
                  >
                    {previewBody || '—'}
                  </pre>
                )}
              </div>
            </Flex>
          </Card>
        </Col>
      </Row>
    </Flex>
  );
}
