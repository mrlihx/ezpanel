import { t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import { Alert, App, Button, Space, Typography } from 'antd';
import { request } from '../../api/client';
import { openEventStream } from '../../api/eventStream';
import type { TextLog } from '../../api/oplog';
import LogText from '../../components/LogText';
import { withNodeRoute } from '../../utils/nodeUrl';
import './software-log.css';

export default function SoftwareLogContent({
  url,
  minHeight = 280,
}: {
  url: string;
  minHeight?: number;
}) {
  const { modal, message } = App.useApp();
  const [text, setText] = useState<TextLog>();
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  useEffect(
    () =>
      openEventStream(
        `${url}&stream=true`,
        {
          logs(data) {
            setText(data as TextLog);
            setError('');
          },
        },
        (message) => setError(message),
      ),
    [url, attempt],
  );
  return (
    <div className="software-log-content">
      <div className="app-settings-toolbar">
        <Space wrap>
          <Button onClick={() => setAttempt((value) => value + 1)}>
            {translate('ui.refresh_logs')}
          </Button>
          <Button
            disabled={!text?.clearable}
            onClick={() =>
              modal.confirm({
                title: translate('ui.clear_the_current_logs'),
                okButtonProps: { danger: true },
                onOk: async () => {
                  await request(url, { method: 'DELETE' });
                  message.success(translate('ui.logs_cleared'));
                  setAttempt((value) => value + 1);
                },
              })
            }
          >
            {translate('ui.clear_log')}
          </Button>
        </Space>
        {text?.path && (
          <Button
            href={withNodeRoute(
              `/files?path=${encodeURIComponent(text.path.slice(0, text.path.lastIndexOf('/')) || '/')}`,
            )}
            target="_blank"
          >
            {translate('ui.open_log_directory')}
          </Button>
        )}
      </div>
      {text?.path && (
        <Typography.Text code copyable>
          {text.path}
        </Typography.Text>
      )}
      {error && <Alert type="error" message={error} />}
      {text?.truncated && (
        <Typography.Text type="secondary">
          {translate('ui.show_the_latest_1_mib_log')}
        </Typography.Text>
      )}
      <LogText style={{ height: '100%', minHeight }}>
        {text?.content || translate('ui.no_log_currently_available')}
      </LogText>
    </div>
  );
}
