import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Radio,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import { PlusOutlined } from '@ant-design/icons';
import {
  createAPIToken,
  deleteAPIToken,
  listAPITokens,
  type APIToken,
} from '../../api/auth';
import { PERMISSION_MODULES } from './UsersModal';

const MODAL_FORM_PROPS = {
  layout: 'horizontal' as const,
  labelCol: { span: 6 },
  wrapperCol: { span: 18 },
  colon: false,
};

const MODULE_LABEL_MAP = new Map(
  PERMISSION_MODULES.map((m) => [m.value, m.label]),
);

const EXPIRY_OPTIONS = [
  { value: 0, label: '永不过期' },
  { value: 7, label: '7 天' },
  { value: 30, label: '30 天' },
  { value: 90, label: '90 天' },
  { value: 365, label: '365 天' },
];

function formatDateTime(raw: string | null) {
  if (!raw) return '-';
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw;
  return d.toLocaleString('zh-CN', { hour12: false });
}

export default function ApiTokensModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const tokensQuery = useQuery({
    queryKey: ['panel-api-tokens'],
    queryFn: listAPITokens,
    enabled: open,
  });

  const [createOpen, setCreateOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [createdToken, setCreatedToken] = useState<string | null>(null);
  const [form] = Form.useForm();
  const scopeMode = Form.useWatch('scopeMode', form) as
    'all' | 'custom' | undefined;

  async function refreshTokens() {
    await queryClient.invalidateQueries({ queryKey: ['panel-api-tokens'] });
  }

  async function handleCreate(values: {
    name: string;
    expiresInDays: number;
    scopeMode: 'all' | 'custom';
    modules?: string[];
  }) {
    setCreating(true);
    try {
      const scopes =
        values.scopeMode === 'all' ? '*' : (values.modules ?? []).join(',');
      if (values.scopeMode === 'custom' && !scopes) {
        message.warning('请至少选择一个权限模块');
        return;
      }
      const res = await createAPIToken({
        name: values.name.trim(),
        scopes,
        expiresInDays: values.expiresInDays,
      });
      await refreshTokens();
      setCreateOpen(false);
      form.resetFields();
      setCreatedToken(res.token);
      message.success('API 令牌已创建');
    } finally {
      setCreating(false);
    }
  }

  async function handleRevoke(id: string) {
    await deleteAPIToken(id);
    await removeCachedRows(
      queryClient,
      ['panel-api-tokens'],
      (row) => row.id === id,
    );
    message.success('API 令牌已吊销');
  }

  return (
    <>
      <Modal
        open={open}
        title="API 令牌管理"
        width={800}
        onCancel={onClose}
        footer={null}
        destroyOnClose
      >
        <Flex
          justify="space-between"
          align="center"
          style={{ marginBottom: 16 }}
        >
          <Typography.Text type="secondary">
            通过请求头{' '}
            <Typography.Text code>
              Authorization: Bearer ezp_...
            </Typography.Text>{' '}
            调用面板 OpenAPI。
          </Typography.Text>
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => {
              form.resetFields();
              form.setFieldsValue({
                expiresInDays: 90,
                scopeMode: 'all',
                modules: [],
              });
              setCreateOpen(true);
            }}
          >
            创建令牌
          </Button>
        </Flex>

        {createdToken && (
          <Alert
            type="success"
            showIcon
            closable
            onClose={() => setCreatedToken(null)}
            style={{ marginBottom: 16 }}
            message="令牌已生成（仅展示一次，请立即复制保存）"
            description={
              <Typography.Paragraph
                copyable={{ text: createdToken }}
                code
                style={{ marginBottom: 0, wordBreak: 'break-all' }}
              >
                {createdToken}
              </Typography.Paragraph>
            }
          />
        )}

        <Table<APIToken>
          rowKey="id"
          size="middle"
          loading={tokensQuery.isPending}
          dataSource={tokensQuery.data ?? []}
          pagination={false}
          locale={{ emptyText: '暂无 API 令牌' }}
          columns={[
            {
              title: '名称',
              dataIndex: 'name',
              key: 'name',
              render: (name: string, record) => (
                <Space direction="vertical" size={0}>
                  <span>{name}</span>
                  {record.username && (
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      所属账号：{record.username}
                    </Typography.Text>
                  )}
                </Space>
              ),
            },
            {
              title: '前缀',
              dataIndex: 'tokenPrefix',
              key: 'tokenPrefix',
              width: 140,
              render: (prefix: string) => (
                <Typography.Text code>{prefix}...</Typography.Text>
              ),
            },
            {
              title: '权限范围',
              dataIndex: 'scopes',
              key: 'scopes',
              render: (scopes: string) => {
                if (!scopes || scopes === '*') {
                  return <Tag color="blue">全部模块</Tag>;
                }
                const list = scopes.split(',').filter(Boolean);
                return (
                  <Space size={[4, 4]} wrap>
                    {list.slice(0, 3).map((m) => (
                      <Tag key={m}>{MODULE_LABEL_MAP.get(m) ?? m}</Tag>
                    ))}
                    {list.length > 3 && <Tag>+{list.length - 3}</Tag>}
                  </Space>
                );
              },
            },
            {
              title: '过期时间',
              dataIndex: 'expiresAt',
              key: 'expiresAt',
              width: 160,
              render: (val: string | null) =>
                val ? formatDateTime(val) : <Tag>永不过期</Tag>,
            },
            {
              title: '最后使用',
              dataIndex: 'lastUsedAt',
              key: 'lastUsedAt',
              width: 160,
              render: (val: string | null) =>
                val ? formatDateTime(val) : '从未使用',
            },
            {
              title: '操作',
              key: 'actions',
              width: 80,
              render: (_, record) => (
                <Popconfirm
                  title={`确定吊销令牌「${record.name}」？`}
                  description="吊销后使用该令牌的接口请求将立即失效。"
                  okText="吊销"
                  okButtonProps={{ danger: true }}
                  cancelText="取消"
                  onConfirm={() => void handleRevoke(record.id)}
                >
                  <Button type="link" size="small" danger>
                    吊销
                  </Button>
                </Popconfirm>
              ),
            },
          ]}
        />
      </Modal>

      <Modal
        open={createOpen}
        title="创建 API 令牌"
        width={540}
        maskClosable={false}
        confirmLoading={creating}
        okText="生成"
        onCancel={() => setCreateOpen(false)}
        onOk={() => form.submit()}
        destroyOnClose
      >
        <Form
          {...MODAL_FORM_PROPS}
          form={form}
          initialValues={{ expiresInDays: 90, scopeMode: 'all', modules: [] }}
          onFinish={(v) => void handleCreate(v)}
        >
          <Form.Item
            label="令牌名称"
            name="name"
            rules={[
              { required: true, message: '请输入令牌名称' },
              { max: 64, message: '最多 64 个字符' },
            ]}
          >
            <Input placeholder="例如：CI/CD 自动部署" maxLength={64} />
          </Form.Item>
          <Form.Item
            label="有效期"
            name="expiresInDays"
            rules={[{ required: true }]}
          >
            <Select options={EXPIRY_OPTIONS} />
          </Form.Item>
          <Form.Item label="权限范围" name="scopeMode">
            <Radio.Group>
              <Radio value="all">全部模块</Radio>
              <Radio value="custom">指定模块</Radio>
            </Radio.Group>
          </Form.Item>
          {scopeMode === 'custom' && (
            <Form.Item
              label="允许模块"
              name="modules"
              rules={[{ required: true, message: '请至少选择一个模块' }]}
            >
              <Checkbox.Group style={{ width: '100%' }}>
                <Flex wrap="wrap" gap={8}>
                  {PERMISSION_MODULES.map((m) => (
                    <Checkbox
                      key={m.value}
                      value={m.value}
                      style={{ width: 112, marginInlineStart: 0 }}
                    >
                      {m.label}
                    </Checkbox>
                  ))}
                </Flex>
              </Checkbox.Group>
            </Form.Item>
          )}
        </Form>
      </Modal>
    </>
  );
}
