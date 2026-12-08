import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Collapse,
  DatePicker,
  Form,
  Input,
  Modal,
  Radio,
  Select,
  Space,
  Switch,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { CheckCircle2, ShieldAlert, Wifi } from 'lucide-react';
import { t as translate } from '../../i18n';
import {
  createNode,
  parseJoinString,
  testNodeConnection,
  updateNode,
  type JoinPayload,
  type NodeTestResult,
} from '../../api/node';
import type {
  ManagedNode,
  NodeEnvTag,
  NodeGroup,
  NodeTLSMode,
} from '../../stores/node';

type FormValues = {
  joinString?: string;
  name: string;
  endpoint: string;
  token?: string;
  groupId?: string;
  envTag: NodeEnvTag;
  tlsMode: NodeTLSMode;
  certFingerprint?: string;
  pinned?: boolean;
  provider?: string;
  region?: string;
  expiresAt?: Dayjs | null;
  remark?: string;
};

export default function NodeFormModal({
  open,
  node,
  groups,
  onClose,
  onSaved,
}: {
  open: boolean;
  node: ManagedNode | null;
  groups: NodeGroup[];
  onClose: () => void;
  onSaved: () => void;
}) {
  if (!open) return null;
  return (
    <NodeFormModalInner
      key={node?.id ?? 'new'}
      node={node}
      groups={groups}
      onClose={onClose}
      onSaved={onSaved}
    />
  );
}

function NodeFormModalInner({
  node,
  groups,
  onClose,
  onSaved,
}: {
  node: ManagedNode | null;
  groups: NodeGroup[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const { message } = App.useApp();
  const [form] = Form.useForm<FormValues>();
  const [modeTab, setModeTab] = useState<'join' | 'manual'>(
    node ? 'manual' : 'join',
  );
  const [joinDraft, setJoinDraft] = useState('');
  const [parsedJoin, setParsedJoin] = useState<JoinPayload | null>(null);
  const [joinParsedError, setJoinParsedError] = useState('');
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<NodeTestResult | null>(null);

  const tlsMode = Form.useWatch('tlsMode', form) ?? 'system';
  const endpointValue = Form.useWatch('endpoint', form) ?? '';
  const isEditing = Boolean(node);
  const isJoinMode = !isEditing && modeTab === 'join';

  const initialValues: FormValues = node
    ? {
        name: node.name,
        endpoint: node.endpoint,
        token: '',
        groupId: node.groupId || undefined,
        envTag: node.envTag === 'local' ? 'prod' : node.envTag,
        tlsMode: node.tlsMode || 'system',
        certFingerprint: node.certFingerprint || '',
        pinned: Boolean(node.pinned),
        provider: node.provider || '',
        region: node.region || '',
        expiresAt: node.expiresAt ? dayjs(node.expiresAt.slice(0, 10)) : null,
        remark: node.remark || '',
      }
    : {
        name: '',
        endpoint: '',
        envTag: 'prod',
        tlsMode: 'system',
        pinned: false,
      };

  const handleJoinStringChange = (raw: string) => {
    setJoinDraft(raw);
    setTestResult(null);
    const trimmed = raw.trim();
    if (!trimmed) {
      setParsedJoin(null);
      setJoinParsedError('');
      return;
    }
    const parsed = parseJoinString(trimmed);
    if (!parsed) {
      setParsedJoin(null);
      setJoinParsedError(translate('ui.node_join_string_invalid'));
      return;
    }
    setParsedJoin(parsed);
    setJoinParsedError('');
    form.setFieldsValue({
      endpoint: parsed.endpoint,
      token: parsed.token,
      name: form.getFieldValue('name') || parsed.name || '',
      tlsMode: parsed.certFingerprint ? 'pin' : 'system',
      certFingerprint: parsed.certFingerprint || '',
    });
  };

  const handleTest = async () => {
    if (isJoinMode && !parsedJoin) {
      setJoinParsedError(translate('ui.node_join_required'));
      return;
    }
    setTesting(true);
    setTestResult(null);
    try {
      const vals = form.getFieldsValue();
      const targetEndpoint = isJoinMode
        ? parsedJoin?.endpoint?.trim()
        : vals.endpoint?.trim();
      const targetToken = isJoinMode
        ? parsedJoin?.token?.trim()
        : vals.token?.trim() || undefined;
      const targetTLSMode = isJoinMode
        ? parsedJoin?.certFingerprint
          ? 'pin'
          : 'system'
        : vals.tlsMode;
      const targetFingerprint = isJoinMode
        ? parsedJoin?.certFingerprint?.trim()
        : vals.certFingerprint?.trim();

      const res = await testNodeConnection({
        nodeId: node?.id,
        endpoint: targetEndpoint,
        token: targetToken,
        tlsMode: targetTLSMode,
        certFingerprint: targetFingerprint,
      });
      setTestResult(res);
    } catch {
      // Error message already displayed by client.ts.
    } finally {
      setTesting(false);
    }
  };

  const handleSubmit = async (vals: FormValues) => {
    if (isJoinMode && !parsedJoin) {
      setJoinParsedError(translate('ui.node_join_required'));
      return;
    }
    setSaving(true);
    try {
      const rawEndpoint = isJoinMode ? parsedJoin!.endpoint : vals.endpoint;
      const rawToken = isJoinMode
        ? parsedJoin!.token
        : vals.token?.trim() || undefined;
      const rawTLSMode: NodeTLSMode = isJoinMode
        ? parsedJoin!.certFingerprint
          ? 'pin'
          : 'system'
        : vals.tlsMode;
      const rawFingerprint = isJoinMode
        ? parsedJoin!.certFingerprint?.trim() || ''
        : rawTLSMode === 'pin'
          ? vals.certFingerprint?.trim() || ''
          : '';

      const payload = {
        name: vals.name.trim(),
        endpoint: rawEndpoint.trim().replace(/\/+$/, ''),
        token: rawToken,
        groupId: vals.groupId || '',
        envTag: vals.envTag,
        tlsMode: rawTLSMode,
        certFingerprint: rawFingerprint,
        pinned: Boolean(vals.pinned),
        provider: vals.provider?.trim() || '',
        region: vals.region?.trim() || '',
        expiresAt: vals.expiresAt ? vals.expiresAt.format('YYYY-MM-DD') : '',
        remark: vals.remark?.trim() || '',
      };
      if (node) {
        await updateNode(node.id, payload);
        void message.success(translate('ui.node_updated'));
      } else {
        await createNode(payload);
        void message.success(translate('ui.node_created'));
      }
      onSaved();
      onClose();
    } finally {
      setSaving(false);
    }
  };

  const trustDetectedFingerprint = () => {
    if (!testResult?.certFingerprint) return;
    form.setFieldsValue({
      tlsMode: 'pin',
      certFingerprint: testResult.certFingerprint,
    });
    void message.success(translate('ui.node_tofu_applied'));
  };

  return (
    <Modal
      open
      onCancel={onClose}
      title={
        isEditing
          ? translate('ui.node_edit_title')
          : translate('ui.node_add_title')
      }
      width={740}
      footer={
        <Space>
          <Button
            icon={<Wifi size={14} />}
            loading={testing}
            onClick={() => void handleTest()}
          >
            {translate('ui.node_test_connection')}
          </Button>
          <Button onClick={onClose}>{translate('ui.cancel_2')}</Button>
          <Button type="primary" loading={saving} onClick={() => form.submit()}>
            {isEditing ? translate('ui.save_2') : translate('ui.add')}
          </Button>
        </Space>
      }
      destroyOnHidden
    >
      {!isEditing && (
        <Tabs
          activeKey={modeTab}
          onChange={(k) => setModeTab(k as 'join' | 'manual')}
          items={[
            {
              key: 'join',
              label: translate('ui.node_tab_join_string'),
            },
            {
              key: 'manual',
              label: translate('ui.node_tab_manual'),
            },
          ]}
          style={{ marginBottom: 8 }}
        />
      )}

      <Form
        form={form}
        layout="horizontal"
        labelAlign="left"
        labelCol={{ flex: '0 0 124px' }}
        wrapperCol={{ flex: 1, style: { minWidth: 0 } }}
        colon={false}
        initialValues={initialValues}
        onFinish={(v) => void handleSubmit(v)}
      >
        {isJoinMode && (
          <Form.Item
            required
            label={translate('ui.node_tab_join_string')}
            validateStatus={joinParsedError ? 'error' : undefined}
            extra={
              <div
                style={{
                  minHeight: 22,
                  lineHeight: '22px',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {joinParsedError ? (
                  <Typography.Text type="danger" style={{ fontSize: 12 }}>
                    {joinParsedError}
                  </Typography.Text>
                ) : parsedJoin ? (
                  <Typography.Text type="success" style={{ fontSize: 12 }}>
                    {translate('ui.node_join_parsed_ok', parsedJoin.endpoint)}
                  </Typography.Text>
                ) : (
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {translate('ui.node_join_paste_hint')}
                  </Typography.Text>
                )}
              </div>
            }
          >
            <Input.TextArea
              rows={3}
              value={joinDraft}
              onChange={(e) => handleJoinStringChange(e.target.value)}
              placeholder="ezpanel-node://eyJ2IjoxLCJlbmRwb2ludCI6Imh0dHBzOi8v..."
              style={{
                width: '100%',
                resize: 'none',
                wordBreak: 'break-all',
              }}
            />
          </Form.Item>
        )}

        <Form.Item
          name="name"
          label={translate('ui.node_name')}
          rules={[{ required: true, max: 64 }]}
        >
          <Input placeholder="hk-prod-01" maxLength={64} />
        </Form.Item>

        <Form.Item
          name="envTag"
          label={translate('ui.node_env_tag')}
          rules={[{ required: true }]}
        >
          <Select
            options={[
              { value: 'prod', label: translate('ui.node_env_prod') },
              { value: 'staging', label: translate('ui.node_env_staging') },
              { value: 'dev', label: translate('ui.node_env_dev') },
              { value: 'custom', label: translate('ui.node_env_custom') },
            ]}
          />
        </Form.Item>

        {!isJoinMode && (
          <>
            <Form.Item
              name="endpoint"
              label={translate('ui.node_endpoint')}
              rules={[
                { required: true },
                {
                  pattern: /^https?:\/\/.+/,
                  message: translate('ui.node_endpoint_pattern_err'),
                },
              ]}
            >
              <Input placeholder="https://192.168.10.98:8080" />
            </Form.Item>

            {endpointValue.trim().toLowerCase().startsWith('http://') && (
              <Alert
                type="warning"
                showIcon
                style={{ marginBottom: 16 }}
                message={translate('ui.node_http_warning')}
              />
            )}

            <Form.Item
              name="token"
              label={translate('ui.node_access_token')}
              rules={isEditing ? [] : [{ required: true }]}
              extra={
                isEditing ? translate('ui.node_token_edit_hint') : undefined
              }
            >
              <Input.Password
                autoComplete="new-password"
                placeholder={
                  isEditing
                    ? translate('ui.node_token_keep_placeholder')
                    : 'eznode_...'
                }
              />
            </Form.Item>

            <Form.Item name="tlsMode" label={translate('ui.node_tls_mode')}>
              <Radio.Group optionType="button" buttonStyle="solid">
                <Radio value="system">{translate('ui.node_tls_system')}</Radio>
                <Radio value="pin">{translate('ui.node_tls_pin')}</Radio>
                <Radio value="insecure">
                  {translate('ui.node_tls_insecure')}
                </Radio>
              </Radio.Group>
            </Form.Item>

            {tlsMode === 'insecure' && (
              <Alert
                type="warning"
                showIcon
                icon={<ShieldAlert size={16} />}
                style={{ marginBottom: 16 }}
                message={translate('ui.node_tls_insecure_warning')}
              />
            )}

            {tlsMode === 'pin' && (
              <Form.Item
                name="certFingerprint"
                label={translate('ui.node_cert_fingerprint')}
                rules={[{ required: true }]}
                extra={translate('ui.node_cert_fingerprint_hint')}
              >
                <Input placeholder="sha256:AB:CD:..." />
              </Form.Item>
            )}
          </>
        )}

        {testResult && (
          <Alert
            style={{ marginBottom: 16 }}
            type={testResult.authenticated ? 'success' : 'warning'}
            showIcon
            icon={
              testResult.authenticated ? <CheckCircle2 size={16} /> : undefined
            }
            message={
              testResult.authenticated ? (
                <Space wrap>
                  <span>{translate('ui.node_test_success')}</span>
                  {typeof testResult.latencyMs === 'number' && (
                    <Tag color="green">{testResult.latencyMs} ms</Tag>
                  )}
                  {testResult.version && (
                    <Tag color="blue">v{testResult.version}</Tag>
                  )}
                  {testResult.os && <Tag>{testResult.os}</Tag>}
                </Space>
              ) : (
                testResult.error || translate('ui.node_test_failed')
              )
            }
            description={
              testResult.certFingerprint ? (
                <Space direction="vertical" size={6} style={{ marginTop: 4 }}>
                  <Typography.Text code style={{ fontSize: 12 }}>
                    {testResult.certFingerprint}
                  </Typography.Text>
                  {tlsMode !== 'pin' && (
                    <Button size="small" onClick={trustDetectedFingerprint}>
                      {translate('ui.node_trust_pin_btn')}
                    </Button>
                  )}
                </Space>
              ) : undefined
            }
          />
        )}

        <Form.Item name="groupId" label={translate('ui.node_group')}>
          <Select
            allowClear
            placeholder={translate('ui.node_group_none')}
            options={groups.map((g) => ({ value: g.id, label: g.name }))}
          />
        </Form.Item>

        <Form.Item
          name="pinned"
          label={translate('ui.node_pinned')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>

        <Collapse
          ghost
          items={[
            {
              key: 'meta',
              label: translate('ui.node_optional_meta'),
              children: (
                <>
                  <Form.Item
                    name="provider"
                    label={translate('ui.node_provider')}
                  >
                    <Input placeholder="Aliyun / AWS" maxLength={64} />
                  </Form.Item>
                  <Form.Item name="region" label={translate('ui.node_region')}>
                    <Input placeholder="Hong Kong" maxLength={64} />
                  </Form.Item>
                  <Form.Item
                    name="expiresAt"
                    label={translate('ui.node_expires_at')}
                  >
                    <DatePicker style={{ width: '100%' }} />
                  </Form.Item>
                  <Form.Item name="remark" label={translate('ui.remark')}>
                    <Input.TextArea rows={2} maxLength={255} />
                  </Form.Item>
                </>
              ),
            },
          ]}
        />
      </Form>
    </Modal>
  );
}
