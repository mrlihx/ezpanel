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
import { SPACING } from '../../styles/tokens';

const TEMPLATE_VARIABLES = [
  { key: '{{title}}', label: '告警标题' },
  { key: '{{message}}', label: '告警详情' },
  { key: '{{host}}', label: '主机名' },
  { key: '{{ip}}', label: '服务器 IP' },
  { key: '{{time}}', label: '触发时间' },
  { key: '{{panel}}', label: '面板名称' },
];

const SAMPLE_VALUES: Record<string, string> = {
  '{{title}}': '主机磁盘使用率过高',
  '{{message}}': '挂载点 / 当前使用率 91.5%，已超过设定阈值 85%',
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
      void message.success('通知模板已保存');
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
      void message.success('已恢复内置默认模板');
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
        message="面板内所有告警任务、拨测、WAF、多机节点、域名到期与 SSH 登录告警均会按对应渠道类型套用此处的通知模板。"
      />
      {query.isError && (
        <Alert
          type="error"
          showIcon
          message="加载通知模板失败"
          action={
            <Button size="small" onClick={() => void query.refetch()}>
              重试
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
            { label: '邮箱', value: 'email' },
            { label: 'Webhook', value: 'webhook' },
            { label: 'Telegram', value: 'telegram' },
            { label: '企业微信', value: 'wecom' },
            { label: '钉钉', value: 'dingtalk' },
            { label: '飞书', value: 'feishu' },
            { label: '微信 ClawBot', value: 'weixin_clawbot' },
          ]}
        />
        <Space>
          <Popconfirm
            title="确认恢复为面板内置默认模板？"
            onConfirm={() => reset.mutate(kind)}
          >
            <Button loading={reset.isPending} disabled={query.isError}>
              恢复默认模板
            </Button>
          </Popconfirm>
          <Button
            type="primary"
            loading={save.isPending}
            disabled={query.isError}
            onClick={() => form.submit()}
          >
            保存模板
          </Button>
        </Space>
      </Flex>

      <Row gutter={[16, 16]}>
        <Col xs={24} lg={12}>
          <Card
            size="small"
            title={
              kind === 'email'
                ? '邮箱模板编辑（支持 HTML）'
                : kind === 'telegram'
                  ? 'Telegram 模板编辑'
                  : kind === 'wecom'
                    ? '企业微信模板编辑（支持 Markdown）'
                    : kind === 'dingtalk'
                      ? '钉钉模板编辑（支持 Markdown）'
                      : kind === 'feishu'
                        ? '飞书卡片模板编辑（支持 Markdown）'
                        : kind === 'weixin_clawbot'
                          ? '微信 ClawBot 模板编辑'
                          : 'Webhook 模板编辑'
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
                label="通知标题模板"
                rules={[
                  {
                    required: true,
                    whitespace: true,
                    message: '请输入标题模板',
                  },
                ]}
              >
                <Input maxLength={200} />
              </Form.Item>
              <Form.Item
                name="body"
                label="通知正文模板"
                rules={[
                  {
                    required: true,
                    whitespace: true,
                    message: '请输入正文模板',
                  },
                ]}
                extra={
                  <Space size={[6, 6]} wrap style={{ marginTop: 8 }}>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      点击插入变量：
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
          <Card size="small" title="实时预览">
            <Flex vertical gap={SPACING.md}>
              <div>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  标题预览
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
                  正文预览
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
