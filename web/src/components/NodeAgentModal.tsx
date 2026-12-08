import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Descriptions,
  Form,
  Input,
  Modal,
  Popconfirm,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
} from 'antd';
import copy from 'copy-to-clipboard';
import { Copy, KeyRound, RefreshCw, ShieldCheck } from 'lucide-react';
import { t as translate } from '../i18n';
import {
  getNodeAgentConfig,
  rotateNodeAgentToken,
  updateNodeAgentConfig,
  type NodeAgentConfig,
} from '../api/node';
import { formatTime } from '../utils/format';

export default function NodeAgentModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [allowedIPsDraft, setAllowedIPsDraft] = useState<string | null>(null);
  const [generated, setGenerated] = useState<{
    token: string;
    joinString: string;
  } | null>(null);

  const query = useQuery({
    queryKey: ['node-agent-config'],
    queryFn: ({ signal }) => getNodeAgentConfig(signal),
    enabled: open,
  });

  const allowedIPs = allowedIPsDraft ?? query.data?.allowedIPs ?? '';

  const applyUpdate = (next: NodeAgentConfig) => {
    client.setQueryData(['node-agent-config'], next);
    if (next.token && next.joinString) {
      setGenerated({ token: next.token, joinString: next.joinString });
    }
  };

  const toggleMutation = useMutation({
    mutationFn: (enabled: boolean) => updateNodeAgentConfig({ enabled }),
    onSuccess: (next) => {
      applyUpdate(next);
      void message.success(
        next.enabled
          ? translate('ui.node_agent_enabled_msg')
          : translate('ui.node_agent_disabled_msg'),
      );
    },
  });

  const saveIPsMutation = useMutation({
    mutationFn: () => updateNodeAgentConfig({ allowedIPs }),
    onSuccess: (next) => {
      applyUpdate(next);
      void message.success(translate('ui.node_agent_ips_saved'));
    },
  });

  const rotateMutation = useMutation({
    mutationFn: () => rotateNodeAgentToken({ allowedIPs, enable: true }),
    onSuccess: (next) => {
      applyUpdate(next);
      void message.success(translate('ui.node_agent_token_rotated'));
    },
  });

  const copyText = async (text: string, label: string) => {
    const ok = navigator.clipboard?.writeText
      ? await navigator.clipboard.writeText(text).then(
          () => true,
          () => copy(text),
        )
      : copy(text);
    if (ok) void message.success(translate('ui.copyed_2', label));
    else void message.warning(translate('ui.copy_failed_please_copy_manually'));
  };

  const cfg = query.data;

  return (
    <Modal
      open={open}
      onCancel={() => {
        setGenerated(null);
        setAllowedIPsDraft(null);
        onClose();
      }}
      title={
        <Space size={8}>
          <ShieldCheck size={18} />
          <span>{translate('ui.node_agent_title')}</span>
        </Space>
      }
      width={620}
      footer={
        <Button
          onClick={() => {
            setGenerated(null);
            setAllowedIPsDraft(null);
            onClose();
          }}
        >
          {translate('ui.close_2')}
        </Button>
      }
      destroyOnHidden
    >
      {query.isPending ? (
        <div style={{ padding: '32px 0', textAlign: 'center' }}>
          <Spin />
        </div>
      ) : query.isLoadingError ? (
        <Alert
          type="error"
          showIcon
          message={query.error.message}
          action={
            <Button size="small" onClick={() => void query.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      ) : (
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message={translate('ui.node_agent_intro')}
          />

          <Form layout="vertical">
            <Form.Item label={translate('ui.node_agent_allow_switch')}>
              <Space align="center" size={12}>
                <Switch
                  checked={Boolean(cfg?.enabled)}
                  loading={toggleMutation.isPending}
                  onChange={(checked) => toggleMutation.mutate(checked)}
                />
                <Tag color={cfg?.enabled ? 'success' : 'default'}>
                  {cfg?.enabled
                    ? translate('ui.enabled')
                    : translate('ui.disabled')}
                </Tag>
              </Space>
            </Form.Item>

            <Descriptions size="small" bordered column={1}>
              <Descriptions.Item label={translate('ui.node_agent_endpoint')}>
                <Typography.Text copyable={Boolean(cfg?.endpoint)}>
                  {cfg?.endpoint || '—'}
                </Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item label={translate('ui.node_cert_fingerprint')}>
                <Typography.Text
                  copyable={Boolean(cfg?.certFingerprint)}
                  code={Boolean(cfg?.certFingerprint)}
                >
                  {cfg?.certFingerprint ||
                    translate('ui.node_agent_http_no_cert')}
                </Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item
                label={translate('ui.node_agent_token_status')}
              >
                {cfg?.tokenConfigured ? (
                  <Space wrap>
                    <Tag color="blue">{cfg.tokenPrefix}...</Tag>
                    {cfg.createdAt && (
                      <Typography.Text type="secondary">
                        {translate('ui.created_at_colon')}{' '}
                        {formatTime(cfg.createdAt)}
                      </Typography.Text>
                    )}
                    {cfg.lastUsedAt && (
                      <Typography.Text type="secondary">
                        · {translate('ui.node_agent_last_used')}{' '}
                        {formatTime(cfg.lastUsedAt)}
                      </Typography.Text>
                    )}
                  </Space>
                ) : (
                  <Typography.Text type="secondary">
                    {translate('ui.node_agent_not_generated')}
                  </Typography.Text>
                )}
              </Descriptions.Item>
            </Descriptions>

            <Form.Item
              label={translate('ui.node_agent_allowed_ips')}
              extra={translate('ui.node_agent_allowed_ips_hint')}
              style={{ marginTop: 16 }}
            >
              <Space.Compact style={{ width: '100%' }}>
                <Input
                  value={allowedIPs}
                  onChange={(e) => setAllowedIPsDraft(e.target.value)}
                  placeholder="10.0.0.1, 192.168.10.0/24"
                />
                <Button
                  loading={saveIPsMutation.isPending}
                  onClick={() => saveIPsMutation.mutate()}
                >
                  {translate('ui.save_2')}
                </Button>
              </Space.Compact>
            </Form.Item>
          </Form>

          <Space wrap>
            {cfg?.tokenConfigured ? (
              <Popconfirm
                title={translate('ui.node_agent_rotate_confirm')}
                description={translate('ui.node_agent_rotate_confirm_desc')}
                okText={translate('ui.node_agent_rotate_btn')}
                cancelText={translate('ui.cancel_2')}
                onConfirm={() => rotateMutation.mutate()}
              >
                <Button
                  type="primary"
                  icon={<RefreshCw size={15} />}
                  loading={rotateMutation.isPending}
                >
                  {translate('ui.node_agent_rotate_btn')}
                </Button>
              </Popconfirm>
            ) : (
              <Button
                type="primary"
                icon={<KeyRound size={15} />}
                loading={rotateMutation.isPending}
                onClick={() => rotateMutation.mutate()}
              >
                {translate('ui.node_agent_generate_btn')}
              </Button>
            )}
          </Space>

          {generated && (
            <Alert
              type="warning"
              showIcon
              message={translate('ui.node_agent_once_notice')}
              description={
                <Space
                  direction="vertical"
                  size="small"
                  style={{ width: '100%', marginTop: 8 }}
                >
                  <div>
                    <Typography.Text strong>
                      {translate('ui.node_join_string')}
                    </Typography.Text>
                    <Space.Compact style={{ width: '100%', marginTop: 4 }}>
                      <Input.TextArea
                        readOnly
                        autoSize={{ minRows: 2, maxRows: 4 }}
                        value={generated.joinString}
                      />
                      <Button
                        icon={<Copy size={14} />}
                        onClick={() =>
                          void copyText(
                            generated.joinString,
                            translate('ui.node_join_string'),
                          )
                        }
                      >
                        {translate('ui.copy_2')}
                      </Button>
                    </Space.Compact>
                  </div>
                  <div>
                    <Typography.Text strong>
                      {translate('ui.node_access_token')}
                    </Typography.Text>
                    <Space.Compact style={{ width: '100%', marginTop: 4 }}>
                      <Input readOnly value={generated.token} />
                      <Button
                        icon={<Copy size={14} />}
                        onClick={() =>
                          void copyText(
                            generated.token,
                            translate('ui.node_access_token'),
                          )
                        }
                      >
                        {translate('ui.copy_2')}
                      </Button>
                    </Space.Compact>
                  </div>
                </Space>
              }
            />
          )}
        </Space>
      )}
    </Modal>
  );
}
