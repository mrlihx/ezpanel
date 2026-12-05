import { t as translate } from '../../i18n';
import { Descriptions, Modal, Space, Tag, Typography } from 'antd';
import { LAYOUT, MONO_FONT } from '../../styles/tokens';

import type { FirewallPageState } from './Firewall';

function listenerProcessLabel(
  command: string,
  pid: number,
  fallback?: string,
): string {
  const token = command.trim().split(/\s+/)[0] ?? '';
  const name = token.split('/').pop() || token;
  if (name) {
    return pid ? `${name} (${pid})` : name;
  }
  return fallback || '';
}

export default function FirewallPortDetail({
  detail,
  listening,
  setDetail,
}: Pick<FirewallPageState, 'detail' | 'listening' | 'setDetail'>) {
  return (
    <Modal
      open={!!detail}
      title={translate('ui.port_listening_details')}
      width={LAYOUT.shellWidth}
      footer={null}
      onCancel={() => setDetail(undefined)}
    >
      <Space direction="vertical" size={12} style={{ width: '100%' }}>
        {(detail ? (listening(detail) ?? []) : []).map((row) => {
          const processLabel = listenerProcessLabel(
            row.command,
            row.pid,
            detail?.listeningProcess,
          );
          return (
            <div
              key={`${row.protocol}:${row.address}:${row.port}:${row.pid}`}
              style={{
                padding: '12px 16px',
                borderRadius: 14,
                border: '1px solid rgba(128, 128, 136, 0.14)',
                background: 'rgba(118, 118, 128, 0.04)',
              }}
            >
              <Descriptions
                column={1}
                size="small"
                styles={{
                  label: {
                    width: 76,
                    color: 'var(--ant-color-text-secondary)',
                  },
                  content: { overflowWrap: 'anywhere', minWidth: 0 },
                }}
                items={[
                  {
                    key: 'protocol',
                    label: translate('ui.agreements'),
                    children: row.protocol.toUpperCase(),
                  },
                  {
                    key: 'address',
                    label: translate('ui.listening_address'),
                    children: row.address,
                  },
                  {
                    key: 'port',
                    label: translate('ui.port'),
                    children: row.port,
                  },
                  {
                    key: 'process',
                    label: translate('ui.listening_process'),
                    children: processLabel ? (
                      <Tag
                        color={
                          processLabel.includes('docker') ? 'cyan' : 'green'
                        }
                        style={{ margin: 0 }}
                      >
                        {processLabel}
                      </Tag>
                    ) : (
                      '—'
                    ),
                  },
                  {
                    key: 'pid',
                    label: 'PID',
                    children: row.pid || '—',
                  },
                  {
                    key: 'command',
                    label: translate('ui.start_command'),
                    children: row.command ? (
                      <Typography.Paragraph
                        copyable
                        style={{
                          fontFamily: MONO_FONT,
                          whiteSpace: 'pre-wrap',
                          overflowWrap: 'anywhere',
                          marginBottom: 0,
                        }}
                      >
                        {row.command}
                      </Typography.Paragraph>
                    ) : (
                      translate('ui.unable_to_read')
                    ),
                  },
                ]}
              />
            </div>
          );
        })}
      </Space>
    </Modal>
  );
}
