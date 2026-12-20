import { t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import { Alert, App, Button, Space, Typography } from 'antd';
import { request } from '../../api/client';
import { openEventStream } from '../../api/eventStream';
import type { TextLog } from '../../api/oplog';
import LogPathLink from '../../components/LogPathLink';
import LogText from '../../components/LogText';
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
      </div>
      <LogPathLink path={text?.path} size={text?.size} />
      {error && <Alert type="error" message={error} />}
      {text?.truncated && (
        <Typography.Text type="secondary">
          {translate('ui.log_recent_24h_truncated_hint')}
        </Typography.Text>
      )}
      <LogText
        downloadPath={text?.path}
        downloadSize={text?.size}
        style={{ height: '100%', minHeight }}
      >
        {text?.content || translate('ui.no_log_currently_available')}
      </LogText>
    </div>
  );
}
