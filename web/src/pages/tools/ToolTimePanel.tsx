import { t as translate } from '../../i18n';
import { language } from '../../i18n';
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
  return (
    <>
      {time.data && (
        <>
          <Space wrap>
            <Typography.Text>
              {translate('ui.server_time')}
              {new Date(time.data.now).toLocaleString(language, {
                timeZone: time.data.zone,
              })}{' '}
              ({time.data.zone})
            </Typography.Text>
            <Tag color={time.data.synchronized ? 'success' : 'default'}>
              {time.data.synchronized
                ? translate('ui.synchronized')
                : translate('ui.not_synced_yet')}
            </Tag>
            <Typography.Text type="secondary">
              {time.data.service
                ? `${time.data.service}（${time.data.serviceActive ? translate('ui.running_2') : translate('ui.not_started')}）`
                : translate('ui.ntp_service_not_detected')}
            </Typography.Text>
            <Button onClick={() => void time.refetch()}>
              {translate('ui.refresh_2')}
            </Button>
            <Button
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
          <Form
            {...formProps}
            initialValues={{ zone: time.data.zone }}
            key={time.dataUpdatedAt}
            onFinish={(v) => save('time', v)}
          >
            <Form.Item
              name="zone"
              label={translate('ui.set_timezone')}
              rules={[{ required: true }]}
            >
              <Select
                showSearch
                options={time.data.zones.map((value) => ({
                  value,
                }))}
              />
            </Form.Item>
            <Form.Item label=" ">
              <Button type="primary" htmlType="submit" loading={busy}>
                {translate('ui.ok_2')}
              </Button>
            </Form.Item>
          </Form>
          <Alert
            type="info"
            message={translate(
              'ui.beijing_time_select_asia_shanghai_sync_time_with',
            )}
          />
        </>
      )}
    </>
  );
}
