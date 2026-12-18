import { t as translate, language } from '../../i18n';
import { Alert, Button, Form, Select, Space, Tag, Typography } from 'antd';
import { request } from '../../api/client';
import { type TimeSyncResult } from '../../api/toolbox';
import type { ToolboxPageState } from './index';

export default function ToolTimePanel({
  busy,
  formProps,
  message,
  save,
  setBusy,
  time,
}: Pick<
  ToolboxPageState,
  'busy' | 'formProps' | 'message' | 'save' | 'setBusy' | 'time'
>) {
  const serverTimeLabel = translate('ui.server_time').replace(/[：:]\s*$/, '');

  return (
    <>
      {time.data && (
        <Space direction="vertical" size={16} style={{ width: '100%' }}>
          <Form
            {...formProps}
            initialValues={{ zone: time.data.zone }}
            key={time.dataUpdatedAt}
            onFinish={(v) => save('time', v)}
          >
            <Form.Item label={serverTimeLabel}>
              <Space wrap align="center" size={[8, 8]}>
                <Typography.Text strong>
                  {new Date(time.data.now).toLocaleString(language, {
                    timeZone: time.data.zone,
                  })}{' '}
                  ({time.data.zone})
                </Typography.Text>
                <Tag
                  color={time.data.synchronized ? 'success' : 'default'}
                  style={{ margin: 0 }}
                >
                  {time.data.synchronized
                    ? translate('ui.synchronized')
                    : translate('ui.not_synced_yet')}
                </Tag>
                <Typography.Text type="secondary">
                  {time.data.service
                    ? `${time.data.service}（${time.data.serviceActive ? translate('ui.running_2') : translate('ui.not_started')}）`
                    : translate('ui.ntp_service_not_detected')}
                </Typography.Text>
                <Button size="small" onClick={() => void time.refetch()}>
                  {translate('ui.refresh_2')}
                </Button>
                <Button
                  size="small"
                  loading={busy}
                  onClick={async () => {
                    setBusy(true);
                    try {
                      const r = await request<TimeSyncResult>(
                        '/api/toolbox/time/sync',
                        { method: 'POST' },
                      );
                      if (r.synchronized) message.success(r.message);
                      else message.warning(r.message);
                      await time.refetch();
                    } finally {
                      setBusy(false);
                    }
                  }}
                >
                  {translate('ui.sync_time')}
                </Button>
              </Space>
            </Form.Item>
            <Form.Item
              name="zone"
              label={translate('ui.set_timezone')}
              rules={[{ required: true }]}
            >
              <Select
                showSearch
                style={{ width: '100%', maxWidth: 320 }}
                options={time.data.zones.map((value) => ({
                  value,
                }))}
              />
            </Form.Item>
            <Form.Item label=" " style={{ marginBottom: 0 }}>
              <Button type="primary" htmlType="submit" loading={busy}>
                {translate('ui.ok_2')}
              </Button>
            </Form.Item>
          </Form>
          <Alert
            showIcon
            type="info"
            message={translate(
              'ui.beijing_time_select_asia_shanghai_sync_time_with',
            )}
          />
        </Space>
      )}
    </>
  );
}
