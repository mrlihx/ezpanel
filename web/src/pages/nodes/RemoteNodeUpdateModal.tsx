import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Descriptions,
  Modal,
  Space,
  Spin,
  Tag,
  Typography,
} from 'antd';
import { t as translate } from '../../i18n';
import { request } from '../../api/client';
import { probeNodes } from '../../api/node';
import type { PanelStatus } from '../../api/sysinfo';
import type { ManagedNode } from '../../stores/node';

export default function RemoteNodeUpdateModal({
  node,
  onClose,
  onUpdated,
}: {
  node: ManagedNode | null;
  onClose: () => void;
  onUpdated: () => void;
}) {
  if (!node) return null;
  return (
    <RemoteNodeUpdateBody
      key={node.id}
      node={node}
      onClose={onClose}
      onUpdated={onUpdated}
    />
  );
}

function RemoteNodeUpdateBody({
  node,
  onClose,
  onUpdated,
}: {
  node: ManagedNode;
  onClose: () => void;
  onUpdated: () => void;
}) {
  const { message } = App.useApp();
  const [status, setStatus] = useState<PanelStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [checking, setChecking] = useState(false);
  const [updating, setUpdating] = useState(false);
  const [restarting, setRestarting] = useState(false);
  const [error, setError] = useState('');
  const pollTimer = useRef<number | null>(null);

  const stopPolling = () => {
    if (pollTimer.current !== null) {
      window.clearInterval(pollTimer.current);
      pollTimer.current = null;
    }
  };

  useEffect(() => {
    let active = true;
    void request<PanelStatus>('/api/sysinfo/panel-status', {
      headers: { 'X-Panel-Node': node.id },
      silentError: true,
    })
      .then((res) => {
        if (active) setStatus(res);
      })
      .catch((err: unknown) => {
        if (active) {
          setError(
            err instanceof Error
              ? err.message
              : translate(
                  'ui.request_failed_check_your_connection_and_try_again',
                ),
          );
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
      stopPolling();
    };
  }, [node.id]);

  const handleCheck = async () => {
    setChecking(true);
    setError('');
    try {
      const next = await request<PanelStatus>(
        '/api/sysinfo/panel-update/check',
        {
          method: 'POST',
          headers: { 'X-Panel-Node': node.id },
          silentError: true,
        },
      );
      setStatus(next);
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : translate('ui.request_failed_check_your_connection_and_try_again'),
      );
    } finally {
      setChecking(false);
    }
  };

  const handleApply = async () => {
    if (!status?.latestTag) return;
    setUpdating(true);
    setError('');
    try {
      const res = await request<{
        updating: boolean;
        targetVersion: string;
        targetTag: string;
      }>('/api/sysinfo/panel-update/apply', {
        method: 'POST',
        data: { tag: status.latestTag },
        headers: { 'X-Panel-Node': node.id },
        silentError: true,
      });
      if (!res.updating) {
        setUpdating(false);
        return;
      }
      setRestarting(true);
      let attempts = 0;
      stopPolling();
      pollTimer.current = window.setInterval(async () => {
        attempts++;
        if (attempts > 36) {
          stopPolling();
          setRestarting(false);
          setUpdating(false);
          setError(translate('ui.node_remote_update_timeout'));
          return;
        }
        try {
          const results = await probeNodes([node.id]);
          const probed = results.find((r) => r.id === node.id);
          if (
            probed?.status === 'online' &&
            probed.summary &&
            (probed.summary.currentTag
              ? probed.summary.currentTag === res.targetTag
              : probed.version === res.targetVersion)
          ) {
            stopPolling();
            setRestarting(false);
            setUpdating(false);
            void message.success(
              translate(
                'ui.panel_updated_to_to_be_refreshed',
                probed.summary.currentTag || `v${probed.version}`,
              ),
            );
            onUpdated();
            onClose();
          }
        } catch {
          // Node is restarting; continue polling.
        }
      }, 2500);
    } catch (err) {
      setUpdating(false);
      setError(
        err instanceof Error
          ? err.message
          : translate('ui.panel_update_failed_original_version_not_affected'),
      );
    }
  };

  return (
    <Modal
      open
      onCancel={updating || restarting ? undefined : onClose}
      closable={!updating && !restarting}
      maskClosable={!updating && !restarting}
      keyboard={!updating && !restarting}
      title={translate('ui.node_remote_upgrade_title', node.name)}
      width={540}
      footer={
        <Space>
          <Button
            disabled={updating || restarting}
            loading={checking}
            onClick={() => void handleCheck()}
          >
            {translate('ui.check_again')}
          </Button>
          {status?.hasUpdate && (
            <Button
              type="primary"
              loading={updating || restarting}
              onClick={() => void handleApply()}
            >
              {translate('ui.update_online_immediately')}
            </Button>
          )}
          <Button disabled={updating || restarting} onClick={onClose}>
            {translate('ui.close_2')}
          </Button>
        </Space>
      }
      destroyOnHidden
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        {error && <Alert type="error" showIcon message={error} />}
        {loading ? (
          <div style={{ padding: '24px 0', textAlign: 'center' }}>
            <Spin />
          </div>
        ) : restarting ? (
          <div style={{ padding: '24px 0', textAlign: 'center' }}>
            <Spin size="large" />
            <Typography.Paragraph style={{ marginTop: 16, marginBottom: 4 }}>
              {translate('ui.node_waiting_reconnect')}
            </Typography.Paragraph>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {translate('ui.if_a_new_version_of_the_health_check')}
            </Typography.Text>
          </div>
        ) : (
          status && (
            <Descriptions size="small" bordered column={1}>
              <Descriptions.Item label={translate('ui.current_version')}>
                <Tag>{status.currentTag || `v${status.panelVersion}`}</Tag>
              </Descriptions.Item>
              <Descriptions.Item label={translate('ui.latest_version')}>
                {status.hasUpdate ? (
                  <Tag color="processing">
                    {status.latestTag || `v${status.latestVersion}`}
                  </Tag>
                ) : (
                  <Tag color="success">
                    {translate(
                      'ui.current_is_the_latest_version_v',
                      status.panelVersion,
                    )}
                  </Tag>
                )}
              </Descriptions.Item>
            </Descriptions>
          )
        )}
      </Space>
    </Modal>
  );
}
