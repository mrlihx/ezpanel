import { t as translate } from '../../i18n';
import { language } from '../../i18n';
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
import { useNodeStore } from '../../stores/node';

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
  { value: 0, label: translate('ui.never_expiry') },
  { value: 7, label: translate('ui.7_days') },
  { value: 30, label: translate('ui.30_days') },
  { value: 90, label: translate('ui.90_days') },
  { value: 365, label: translate('ui.365_days') },
];

function formatDateTime(raw: string | null) {
  if (!raw) return '-';
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw;
  return d.toLocaleString(language, { hour12: false });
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
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const tokensQuery = useQuery({
    queryKey: ['panel-api-tokens', activeNodeId],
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
    await queryClient.invalidateQueries({
      queryKey: ['panel-api-tokens', activeNodeId],
    });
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
        message.warning(
          translate('ui.please_select_at_least_one_permission_module'),
        );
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
      message.success(translate('ui.api_token_created'));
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
    message.success(translate('ui.api_token_revoked'));
  }

  return (
    <>
      <Modal
        open={open}
        title={translate('ui.api_token_management')}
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
            {translate('ui.pass_the_header')}{' '}
            <Typography.Text code>
              Authorization: Bearer ezp_...
            </Typography.Text>{' '}
            {translate('ui.call_panel_openapi')}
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
            {translate('ui.create_token')}
          </Button>
        </Flex>

        {createdToken && (
          <Alert
            type="success"
            showIcon
            closable
            onClose={() => setCreatedToken(null)}
            style={{ marginBottom: 16 }}
            message={translate(
              'ui.the_token_has_been_generated_show_only_once',
            )}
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
          locale={{
            emptyText: translate('ui.no_api_token_for_the_time_being'),
          }}
          columns={[
            {
              title: translate('ui.name'),
              dataIndex: 'name',
              key: 'name',
              render: (name: string, record) => (
                <Space direction="vertical" size={0}>
                  <span>{name}</span>
                  {record.username && (
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {translate('ui.account_number_to_which')}
                      {record.username}
                    </Typography.Text>
                  )}
                </Space>
              ),
            },
            {
              title: translate('ui.prefix'),
              dataIndex: 'tokenPrefix',
              key: 'tokenPrefix',
              width: 140,
              render: (prefix: string) => (
                <Typography.Text code>{prefix}...</Typography.Text>
              ),
            },
            {
              title: translate('ui.scope_of_competence'),
              dataIndex: 'scopes',
              key: 'scopes',
              render: (scopes: string) => {
                if (!scopes || scopes === '*') {
                  return <Tag color="blue">{translate('ui.all_modules')}</Tag>;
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
              title: translate('ui.expiry_time'),
              dataIndex: 'expiresAt',
              key: 'expiresAt',
              width: 160,
              render: (val: string | null) =>
                val ? (
                  formatDateTime(val)
                ) : (
                  <Tag>{translate('ui.never_expiry')}</Tag>
                ),
            },
            {
              title: translate('ui.last_used'),
              dataIndex: 'lastUsedAt',
              key: 'lastUsedAt',
              width: 160,
              render: (val: string | null) =>
                val ? formatDateTime(val) : translate('ui.never_used'),
            },
            {
              title: translate('ui.actions_2'),
              key: 'actions',
              width: 80,
              render: (_, record) => (
                <Popconfirm
                  title={translate(
                    'ui.make_sure_you_cancel_the_token',
                    record.name,
                  )}
                  description={translate(
                    'ui.the_request_for_an_interface_to_use_the',
                  )}
                  okText={translate('ui.cancel_3')}
                  okButtonProps={{ danger: true }}
                  cancelText={translate('ui.cancel_2')}
                  onConfirm={() => void handleRevoke(record.id)}
                >
                  <Button type="link" size="small" danger>
                    {translate('ui.cancel_3')}
                  </Button>
                </Popconfirm>
              ),
            },
          ]}
        />
      </Modal>

      <Modal
        open={createOpen}
        title={translate('ui.create_api_tokens')}
        width={540}
        maskClosable={false}
        confirmLoading={creating}
        okText={translate('ui.generate')}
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
            label={translate('ui.assign_name')}
            name="name"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_token_name'),
              },
              { max: 64, message: translate('ui.maximum_64_characters') },
            ]}
          >
            <Input
              placeholder={translate(
                'ui.for_example_ci_cd_automatic_deployment',
              )}
              maxLength={64}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.valid_period')}
            name="expiresInDays"
            rules={[{ required: true }]}
          >
            <Select options={EXPIRY_OPTIONS} />
          </Form.Item>
          <Form.Item
            label={translate('ui.scope_of_competence')}
            name="scopeMode"
          >
            <Radio.Group>
              <Radio value="all">{translate('ui.all_modules')}</Radio>
              <Radio value="custom">{translate('ui.specify_modules')}</Radio>
            </Radio.Group>
          </Form.Item>
          {scopeMode === 'custom' && (
            <Form.Item
              label={translate('ui.allow_modules')}
              name="modules"
              rules={[
                {
                  required: true,
                  message: translate('ui.please_select_at_least_one_module'),
                },
              ]}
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
