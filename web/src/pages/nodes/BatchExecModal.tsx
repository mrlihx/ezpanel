import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Collapse,
  Flex,
  Input,
  InputNumber,
  Modal,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import copy from 'copy-to-clipboard';
import { Copy, Play, TerminalSquare } from 'lucide-react';
import { t as translate } from '../../i18n';
import { batchExecNodes, type BatchExecResult } from '../../api/node';
import type { ManagedNode } from '../../stores/node';
import { MONO_FONT } from '../../styles/tokens';

const DANGEROUS_PATTERNS = [
  /\brm\s+-[^\n]*r[^\n]*f/i,
  /\bmkfs\b/i,
  /\bdd\s+if=/i,
  /\b(shutdown|reboot|poweroff|halt|init\s+0|init\s+6)\b/i,
  /\bchmod\s+-R\s+777\s+\//i,
  /:\(\)\{\s*:\|:&\s*\};:/,
];

function isDangerousCommand(cmd: string): boolean {
  return DANGEROUS_PATTERNS.some((re) => re.test(cmd));
}

export default function BatchExecModal({
  nodes,
  onClose,
}: {
  nodes: ManagedNode[];
  onClose: () => void;
}) {
  if (nodes.length === 0) return null;
  return (
    <BatchExecBody
      key={nodes.map((n) => n.id).join(',')}
      nodes={nodes}
      onClose={onClose}
    />
  );
}

function BatchExecBody({
  nodes,
  onClose,
}: {
  nodes: ManagedNode[];
  onClose: () => void;
}) {
  const { message, modal } = App.useApp();
  const [command, setCommand] = useState('');
  const [timeoutSeconds, setTimeoutSeconds] = useState(30);
  const [running, setRunning] = useState(false);
  const [results, setResults] = useState<BatchExecResult[] | null>(null);
  const [onlyFailed, setOnlyFailed] = useState(false);

  const runExec = async () => {
    setRunning(true);
    try {
      const res = await batchExecNodes({
        nodeIds: nodes.map((n) => n.id),
        command: command.trim(),
        timeoutSeconds,
      });
      setResults(res.results);
    } finally {
      setRunning(false);
    }
  };

  const handleTrigger = () => {
    const cmd = command.trim();
    if (!cmd) return;
    if (isDangerousCommand(cmd)) {
      modal.confirm({
        title: translate('ui.node_batch_exec_danger_title'),
        content: translate('ui.node_batch_exec_danger_desc', nodes.length),
        okText: translate('ui.node_batch_exec_run_btn'),
        okButtonProps: { danger: true },
        cancelText: translate('ui.cancel_2'),
        onOk: runExec,
      });
      return;
    }
    void runExec();
  };

  const copyOutput = async (r: BatchExecResult) => {
    const text = [r.stdout, r.stderr, r.error].filter(Boolean).join('\n');
    const ok = navigator.clipboard?.writeText
      ? await navigator.clipboard.writeText(text).then(
          () => true,
          () => copy(text),
        )
      : copy(text);
    if (ok) void message.success(translate('ui.copyed_2', r.name));
    else void message.warning(translate('ui.copy_failed_please_copy_manually'));
  };

  const visibleResults = results
    ? onlyFailed
      ? results.filter((r) => !r.success)
      : results
    : [];
  const successCount = results ? results.filter((r) => r.success).length : 0;
  const failedCount = results ? results.length - successCount : 0;

  return (
    <Modal
      open
      onCancel={running ? undefined : onClose}
      closable={!running}
      maskClosable={!running}
      title={
        <Space size={8}>
          <TerminalSquare size={17} />
          <span>{translate('ui.node_batch_exec_title', nodes.length)}</span>
        </Space>
      }
      width={780}
      footer={
        <Space>
          <Button disabled={running} onClick={onClose}>
            {translate('ui.close_2')}
          </Button>
          <Button
            type="primary"
            icon={<Play size={14} />}
            loading={running}
            disabled={!command.trim()}
            onClick={handleTrigger}
          >
            {translate('ui.node_batch_exec_run_btn')}
          </Button>
        </Space>
      }
      destroyOnHidden
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Flex wrap="wrap" gap={6} align="center">
          <Typography.Text type="secondary">
            {translate('ui.node_batch_targets')}
          </Typography.Text>
          {nodes.map((n) => (
            <Tag key={n.id}>{n.name}</Tag>
          ))}
        </Flex>

        <div>
          <Input.TextArea
            rows={3}
            value={command}
            onChange={(e) => setCommand(e.target.value)}
            placeholder="uname -a && uptime"
            style={{ fontFamily: MONO_FONT }}
            maxLength={8192}
          />
          <Flex justify="space-between" align="center" style={{ marginTop: 8 }}>
            <Space size={8}>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {translate('ui.node_batch_exec_timeout')}
              </Typography.Text>
              <InputNumber
                size="small"
                min={1}
                max={300}
                value={timeoutSeconds}
                onChange={(v) => setTimeoutSeconds(v ?? 30)}
                addonAfter={translate('ui.sec')}
              />
            </Space>
            {isDangerousCommand(command) && (
              <Tag color="error">
                {translate('ui.node_batch_exec_danger_tag')}
              </Tag>
            )}
          </Flex>
        </div>

        {results && (
          <>
            <Flex justify="space-between" align="center">
              <Space>
                <Tag color="success">
                  {translate('ui.node_batch_exec_ok_count', successCount)}
                </Tag>
                {failedCount > 0 && (
                  <Tag color="error">
                    {translate('ui.node_batch_exec_fail_count', failedCount)}
                  </Tag>
                )}
              </Space>
              <Space size={6}>
                <Switch
                  size="small"
                  checked={onlyFailed}
                  onChange={setOnlyFailed}
                />
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {translate('ui.node_batch_exec_only_failed')}
                </Typography.Text>
              </Space>
            </Flex>

            {visibleResults.length === 0 ? (
              <Alert
                type="success"
                showIcon
                message={translate('ui.node_batch_exec_all_ok')}
              />
            ) : (
              <Collapse
                defaultActiveKey={visibleResults.map((r) => r.id)}
                items={visibleResults.map((r) => ({
                  key: r.id,
                  label: (
                    <Flex
                      align="center"
                      justify="space-between"
                      style={{ width: '100%' }}
                    >
                      <Space size={8}>
                        <Typography.Text strong>{r.name}</Typography.Text>
                        <Tag color={r.success ? 'success' : 'error'}>
                          {r.error
                            ? translate('ui.failed')
                            : `exit ${r.exitCode}`}
                        </Tag>
                        <Typography.Text
                          type="secondary"
                          style={{ fontSize: 12 }}
                        >
                          {r.durationMs} ms
                        </Typography.Text>
                        {r.timedOut && (
                          <Tag color="warning">
                            {translate('ui.node_batch_exec_timeout_tag')}
                          </Tag>
                        )}
                      </Space>
                      <Button
                        type="text"
                        size="small"
                        icon={<Copy size={13} />}
                        onClick={(e) => {
                          e.stopPropagation();
                          void copyOutput(r);
                        }}
                      />
                    </Flex>
                  ),
                  children: (
                    <div>
                      {r.error && (
                        <Alert
                          type="error"
                          showIcon
                          message={r.error}
                          style={{ marginBottom: 8 }}
                        />
                      )}
                      {r.stdout && (
                        <pre
                          style={{
                            margin: 0,
                            padding: 10,
                            borderRadius: 6,
                            background: 'rgba(128,128,128,0.08)',
                            fontFamily: MONO_FONT,
                            fontSize: 12,
                            maxHeight: 240,
                            overflow: 'auto',
                            whiteSpace: 'pre-wrap',
                            wordBreak: 'break-all',
                          }}
                        >
                          {r.stdout}
                        </pre>
                      )}
                      {r.stderr && (
                        <pre
                          style={{
                            margin: r.stdout ? '8px 0 0' : 0,
                            padding: 10,
                            borderRadius: 6,
                            background: 'rgba(255,77,79,0.08)',
                            color: '#ff4d4f',
                            fontFamily: MONO_FONT,
                            fontSize: 12,
                            maxHeight: 200,
                            overflow: 'auto',
                            whiteSpace: 'pre-wrap',
                            wordBreak: 'break-all',
                          }}
                        >
                          {r.stderr}
                        </pre>
                      )}
                      {!r.error && !r.stdout && !r.stderr && (
                        <Typography.Text type="secondary">
                          {translate('ui.node_batch_exec_empty_output')}
                        </Typography.Text>
                      )}
                    </div>
                  ),
                }))}
              />
            )}
          </>
        )}
      </Space>
    </Modal>
  );
}
