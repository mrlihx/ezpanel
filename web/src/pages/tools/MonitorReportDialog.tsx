import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Modal,
  Select,
  Skeleton,
  Switch,
  TimePicker,
  Typography,
} from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { alertChannelOptionLabel, alertChannels } from '../../api/alerts';
import { request } from '../../api/client';
import { t } from '../../i18n';
import { LAYOUT } from '../../styles/tokens';

const endpoint = '/api/toolbox/monitor/report';
type ReportSettings = {
  enabled: boolean;
  cycle: 'daily' | 'weekly' | 'monthly';
  time: string;
  channelIds: string[];
};

export default function MonitorReportDialog({
  onClose,
}: {
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<ReportSettings>();
  const report = useQuery({
    queryKey: ['system-monitor-report'],
    queryFn: ({ signal }) =>
      request<{ settings: ReportSettings; timezone: string }>(endpoint, {
        signal,
        silentError: true,
      }),
  });
  const channels = useQuery({
    queryKey: ['alert-channels'],
    queryFn: alertChannels,
  });
  const save = useMutation({
    mutationFn: (values: ReportSettings) =>
      request<ReportSettings>(endpoint, { method: 'PUT', data: values }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['system-monitor-report'] });
      void message.success(t('ui.settings_saved'));
      onClose();
    },
  });
  const test = useMutation({
    mutationFn: (values: ReportSettings) =>
      request(endpoint + '/test', { method: 'POST', data: values }),
    onSuccess: () => void message.success(t('ui.monitor_report_test_sent')),
  });
  const working = save.isPending || test.isPending;

  return (
    <Modal
      open
      title={t('ui.monitor_report_title')}
      width={520}
      onCancel={working ? undefined : onClose}
      footer={
        <Flex justify="space-between" gap={8}>
          <Button
            loading={test.isPending}
            disabled={!report.data || save.isPending}
            onClick={() => {
              void form.validateFields().then(
                (values) => {
                  if (!values.channelIds?.length) {
                    form.setFields([
                      {
                        name: 'channelIds',
                        errors: [t('ui.monitor_report_channels_required')],
                      },
                    ]);
                    return;
                  }
                  test.mutate(values);
                },
                () => {},
              );
            }}
          >
            {t('ui.monitor_report_test')}
          </Button>
          <Flex gap={8}>
            <Button disabled={working} onClick={onClose}>
              {t('ui.cancel')}
            </Button>
            <Button
              type="primary"
              loading={save.isPending}
              disabled={!report.data || test.isPending}
              onClick={() => form.submit()}
            >
              {t('ui.save')}
            </Button>
          </Flex>
        </Flex>
      }
    >
      {report.isPending ? (
        <Skeleton active />
      ) : !report.data ? (
        <Alert
          type="error"
          message={report.error.message}
          action={
            <Button
              size="small"
              loading={report.isFetching}
              onClick={() => void report.refetch()}
            >
              {t('ui.retry')}
            </Button>
          }
        />
      ) : (
        <Form
          form={form}
          layout="horizontal"
          labelAlign="left"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1, style: { minWidth: 0 } }}
          colon={false}
          initialValues={report.data.settings}
          onFinish={(values) => save.mutate(values)}
          disabled={working}
        >
          <Form.Item
            name="enabled"
            label={t('ui.monitor_report_enabled')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          <Form.Item name="cycle" label={t('ui.monitor_report_cycle')}>
            <Select
              options={[
                { value: 'daily', label: t('ui.monitor_report_daily') },
                { value: 'weekly', label: t('ui.monitor_report_weekly') },
                { value: 'monthly', label: t('ui.monitor_report_monthly') },
              ]}
            />
          </Form.Item>
          <Form.Item label={t('ui.monitor_report_time')}>
            <Flex align="center" gap={8} wrap>
              <Form.Item
                noStyle
                name="time"
                rules={[{ required: true }]}
                getValueProps={(value?: string) => ({
                  value: value ? dayjs('2000-01-01T' + value) : null,
                })}
                getValueFromEvent={(value: Dayjs | null) =>
                  value?.format('HH:mm')
                }
              >
                <TimePicker
                  aria-label={t('ui.monitor_report_time')}
                  format="HH:mm"
                  allowClear={false}
                  needConfirm={false}
                />
              </Form.Item>
              <Typography.Text type="secondary">
                {t('ui.monitor_report_system_timezone', report.data.timezone)}
              </Typography.Text>
            </Flex>
          </Form.Item>
          <Form.Item
            name="channelIds"
            label={t('ui.monitor_report_channels')}
            dependencies={['enabled']}
            rules={[
              ({ getFieldValue }) => ({
                validator: (_, value?: string[]) =>
                  getFieldValue('enabled') && !value?.length
                    ? Promise.reject(
                        new Error(t('ui.monitor_report_channels_required')),
                      )
                    : Promise.resolve(),
              }),
            ]}
          >
            <Select
              mode="multiple"
              allowClear
              optionFilterProp="label"
              loading={channels.isFetching}
              status={channels.isError ? 'error' : undefined}
              options={(channels.data?.list ?? []).map((channel) => ({
                value: channel.id,
                label: alertChannelOptionLabel(channel),
                disabled: !channel.enabled,
              }))}
            />
          </Form.Item>
        </Form>
      )}
    </Modal>
  );
}
