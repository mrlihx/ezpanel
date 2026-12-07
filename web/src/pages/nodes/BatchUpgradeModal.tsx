import { useRef, useState } from 'react';
import { Alert, Button, List, Modal, Space, Tag, Typography } from 'antd';
import { UploadCloud } from 'lucide-react';
import { t as translate } from '../../i18n';
import { request } from '../../api/client';
import { probeNodes } from '../../api/node';
import type { PanelStatus } from '../../api/sysinfo';
import type { ManagedNode } from '../../stores/node';

type UpgradePhase =
  | 'pending'
  | 'checking'
  | 'applying'
  | 'restarting'
  | 'done'
  | 'latest'
  | 'failed';

type NodeUpgradeItem = {
  node: ManagedNode;
  phase: UpgradePhase;
  detail?: string;
};

const PHASE_COLOR: Record<UpgradePhase, string> = {
  pending: 'default',
  checking: 'processing',
  applying: 'processing',
  restarting: 'warning',
  done: 'success',
  latest: 'cyan',
  failed: 'error',
};

export default function BatchUpgradeModal({
  nodes,
  onClose,
  onCompleted,
}: {
  nodes: ManagedNode[];
  onClose: () => void;
  onCompleted: () => void;
}) {
  if (nodes.length === 0) return null;
  return (
    <BatchUpgradeBody
      key={nodes.map((n) => n.id).join(',')}
      nodes={nodes}
      onClose={onClose}
      onCompleted={onCompleted}
    />
  );
}

function BatchUpgradeBody({
  nodes,
  onClose,
  onCompleted,
}: {
  nodes: ManagedNode[];
  onClose: () => void;
  onCompleted: () => void;
}) {
  const [items, setItems] = useState<NodeUpgradeItem[]>(() =>
    nodes.map((node) => ({ node, phase: 'pending' })),
  );
  const [running, setRunning] = useState(false);
  const cancelledRef = useRef(false);

  const updateItem = (id: string, phase: UpgradePhase, detail?: string) => {
    setItems((prev) =>
      prev.map((item) =>
        item.node.id === id ? { ...item, phase, detail } : item,
      ),
    );
  };

  const phaseLabel = (phase: UpgradePhase): string => {
    switch (phase) {
      case 'pending':
        return translate('ui.node_batch_phase_pending');
      case 'checking':
        return translate('ui.node_batch_phase_checking');
      case 'applying':
        return translate('ui.node_batch_phase_applying');
      case 'restarting':
        return translate('ui.node_batch_phase_restarting');
      case 'done':
        return translate('ui.node_batch_phase_done');
      case 'latest':
        return translate('ui.node_batch_phase_latest');
      case 'failed':
        return translate('ui.failed');
    }
  };

  const upgradeOne = async (node: ManagedNode) => {
    if (cancelledRef.current) return;
    try {
      updateItem(node.id, 'checking');
      const status = await request<PanelStatus>(
        '/api/sysinfo/panel-update/check',
        {
          method: 'POST',
          headers: { 'X-Panel-Node': node.id },
          silentError: true,
        },
      );
      if (!status.hasUpdate || !status.latestTag) {
        updateItem(
          node.id,
          'latest',
          status.currentTag || `v${status.panelVersion}`,
        );
        return;
      }

      updateItem(node.id, 'applying', status.latestTag);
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
        updateItem(node.id, 'failed', translate('ui.failed'));
        return;
      }

      updateItem(node.id, 'restarting', res.targetTag);
      for (let attempt = 0; attempt < 36; attempt++) {
        if (cancelledRef.current) return;
        await new Promise((r) => window.setTimeout(r, 2500));
        if (cancelledRef.current) return;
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
            updateItem(
              node.id,
              'done',
              probed.summary.currentTag || `v${probed.version}`,
            );
            return;
          }
        } catch {
          // Node is restarting; continue polling.
        }
      }
      updateItem(node.id, 'failed', translate('ui.node_remote_update_timeout'));
    } catch (err) {
      updateItem(
        node.id,
        'failed',
        err instanceof Error ? err.message : translate('ui.failed'),
      );
    }
  };

  const handleStart = async () => {
    setRunning(true);
    cancelledRef.current = false;
    const queue = [...nodes];
    const concurrency = 2;
    const workers = Array.from(
      { length: Math.min(concurrency, queue.length) },
      async () => {
        while (queue.length > 0 && !cancelledRef.current) {
          const next = queue.shift();
          if (next) await upgradeOne(next);
        }
      },
    );
    await Promise.all(workers);
    setRunning(false);
    onCompleted();
  };

  return (
    <Modal
      open
      onCancel={() => {
        if (running) return;
        cancelledRef.current = true;
        onClose();
      }}
      closable={!running}
      maskClosable={!running}
      keyboard={!running}
      title={
        <Space size={8}>
          <UploadCloud size={17} />
          <span>{translate('ui.node_batch_upgrade_title', nodes.length)}</span>
        </Space>
      }
      width={620}
      footer={
        <Space>
          <Button disabled={running} onClick={onClose}>
            {translate('ui.close_2')}
          </Button>
          <Button
            type="primary"
            loading={running}
            onClick={() => void handleStart()}
          >
            {translate('ui.node_batch_upgrade_start')}
          </Button>
        </Space>
      }
      destroyOnHidden
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Alert
          type="info"
          showIcon
          message={translate('ui.node_batch_upgrade_hint')}
        />
        <List
          size="small"
          bordered
          dataSource={items}
          renderItem={(item) => (
            <List.Item
              extra={
                <Space size={6}>
                  {item.detail && (
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {item.detail}
                    </Typography.Text>
                  )}
                  <Tag color={PHASE_COLOR[item.phase]}>
                    {phaseLabel(item.phase)}
                  </Tag>
                </Space>
              }
            >
              <Space>
                <Typography.Text strong>{item.node.name}</Typography.Text>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {item.node.endpoint}
                </Typography.Text>
              </Space>
            </List.Item>
          )}
        />
      </Space>
    </Modal>
  );
}
