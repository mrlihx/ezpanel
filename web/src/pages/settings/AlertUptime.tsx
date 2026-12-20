import { bi, t as translate } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { Activity, Plus, RotateCw } from 'lucide-react';
import {
  alertChannelOptionLabel,
  alertChannels,
  checkUptimeTarget,
  deleteUptimeTarget,
  saveUptimeTarget,
  uptimeTargetHistory,
  uptimeTargets,
  type UptimeCheck,
  type UptimeTarget,
  type UptimeTargetInput,
  type UptimeTargetType,
} from '../../api/alerts';
import { useIsAdmin } from '../../stores/auth';
import { formatTime } from '../../utils/format';

const TYPE_LABELS: Record<UptimeTargetType, { label: string; color: string }> =
  {
    http: { label: 'HTTP/HTTPS', color: 'blue' },
    tcp: { label: translate('ui.tcp_port'), color: 'purple' },
    ping: { label: 'ICMP Ping', color: 'cyan' },
  };

const TARGET_PLACEHOLDERS: Record<UptimeTargetType, string> = {
  http: 'https://example.com',
  tcp: '127.0.0.1:3306',
  ping: '8.8.8.8',
};

export default function AlertUptime({ active }: { active: boolean }) {
  const { message } = App.useApp();
  const isAdmin = useIsAdmin();
  const client = useQueryClient();
  const [editing, setEditing] = useState<UptimeTarget | 'new'>();
  const [saving, setSaving] = useState(false);
  const [checkingId, setCheckingId] = useState<string>();
  const [historyTarget, setHistoryTarget] = useState<UptimeTarget>();
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [historyPage, setHistoryPage] = useState(1);
  const [form] = Form.useForm<UptimeTargetInput>();
  const probeType = (Form.useWatch('type', form) ?? 'http') as UptimeTargetType;

  const listQuery = useQuery({
    queryKey: ['alert-uptime-targets', page, size],
    queryFn: ({ signal }) => uptimeTargets(page, size, signal),
    enabled: active,
    refetchInterval: active ? 15000 : false,
  });

  const channelsQuery = useQuery({
    queryKey: ['alert-channels'],
    queryFn: alertChannels,
    enabled: isAdmin && (active || !!editing),
  });

  const historyQuery = useQuery({
    queryKey: ['alert-uptime-history', historyTarget?.id, historyPage],
    queryFn: ({ signal }) =>
      uptimeTargetHistory(historyTarget!.id, historyPage, signal),
    enabled: !!historyTarget,
  });

  function openCreate() {
    form.resetFields();
    form.setFieldsValue({
      name: '',
      type: 'http',
      target: '',
      intervalSeconds: 60,
      timeoutSeconds: 10,
      expectedStatus: 200,
      certWarnDays: 14,
      enabled: true,
      channelIds: [],
    });
    setEditing('new');
  }

  function openEdit(row: UptimeTarget) {
    form.resetFields();
    form.setFieldsValue({
      name: row.name,
      type: row.type,
      target: row.target,
      intervalSeconds: row.intervalSeconds,
      timeoutSeconds: row.timeoutSeconds,
      expectedStatus: row.expectedStatus,
      certWarnDays: row.certWarnDays,
      enabled: row.enabled,
      channelIds: row.channelIds ?? [],
    });
    setEditing(row);
  }

  async function handleSave() {
    const values = await form.validateFields();
    setSaving(true);
    try {
      const id = editing && editing !== 'new' ? editing.id : undefined;
      await saveUptimeTarget(id, {
        ...values,
        expectedStatus:
          values.type === 'http' ? (values.expectedStatus ?? 200) : 0,
        certWarnDays: values.type === 'http' ? (values.certWarnDays ?? 14) : 0,
        channelIds: values.channelIds ?? [],
      });
      message.success(
        id
          ? translate('ui.check_target_updated')
          : translate('ui.dial_target_added'),
      );
      setEditing(undefined);
      void client.invalidateQueries({ queryKey: ['alert-uptime-targets'] });
    } finally {
      setSaving(false);
    }
  }

  async function handleCheck(row: UptimeTarget) {
    setCheckingId(row.id);
    try {
      const res = await checkUptimeTarget(row.id);
      if (res.status === 'up') {
        message.success(
          translate(
            'ui.testing_online_performance_ms',
            row.name,
            res.latencyMs,
          ),
        );
      } else {
        message.warning(
          translate(
            'ui.detect_offline',
            row.name,
            res.error || translate('ui.connection_failed'),
          ),
        );
      }
      void client.invalidateQueries({ queryKey: ['alert-uptime-targets'] });
      if (historyTarget?.id === row.id) {
        void client.invalidateQueries({
          queryKey: ['alert-uptime-history', row.id],
        });
      }
    } finally {
      setCheckingId(undefined);
    }
  }

  async function handleDelete(id: string) {
    await deleteUptimeTarget(id);
    await removeCachedRows(
      client,
      ['alert-uptime-targets'],
      (row) => row.id === id,
    );
    message.success(translate('ui.check_target_deleted'));
  }

  const channelOptions = (channelsQuery.data?.list ?? []).map((ch) => ({
    value: ch.id,
    label: alertChannelOptionLabel(ch),
  }));

  return (
    <Card>
      <Flex
        justify="space-between"
        align="center"
        wrap
        gap={12}
        style={{ marginBottom: 16 }}
      >
        <Space>
          {isAdmin && (
            <Button
              type="primary"
              icon={<Plus size={15} />}
              onClick={openCreate}
            >
              {translate('ui.new_additional_targets')}
            </Button>
          )}
          <Typography.Text type="secondary">
            {translate('ui.dialup_for_automatic_schedule_due_every_15_seconds')}
          </Typography.Text>
        </Space>
        <Button
          icon={<RotateCw size={15} />}
          loading={listQuery.isFetching}
          onClick={() => void listQuery.refetch()}
          aria-label={translate('ui.refresh_dial_list')}
        />
      </Flex>

      {listQuery.error && (
        <Alert
          type="error"
          showIcon
          style={{ marginBottom: 16 }}
          message={listQuery.error.message}
        />
      )}

      <Table<UptimeTarget>
        size="middle"
        tableLayout="fixed"
        rowKey="id"
        loading={listQuery.isPending}
        dataSource={listQuery.data?.list ?? []}
        pagination={{
          current: page,
          pageSize: size,
          total: listQuery.data?.total ?? 0,
          hideOnSinglePage: true,
          showSizeChanger: true,
          onChange(next, nextSize) {
            setPage(size === nextSize ? next : 1);
            setSize(nextSize);
          },
        }}
        locale={{
          emptyText: (
            <Empty description={translate('ui.target_not_available_for_now')} />
          ),
        }}
        columns={[
          {
            title: `${translate('ui.name')} / ${translate('ui.objective')}`,
            dataIndex: 'name',
            width: '32%',
            ellipsis: true,
            render: (name: string, row) => {
              const info = TYPE_LABELS[row.type] ?? {
                label: row.type,
                color: 'default',
              };
              return (
                <div style={{ minWidth: 0 }}>
                  <Flex align="center" gap={6} style={{ minWidth: 0 }}>
                    <Typography.Text
                      strong
                      ellipsis={{ tooltip: name }}
                      style={{ minWidth: 0 }}
                    >
                      {name}
                    </Typography.Text>
                    <Tag
                      color={info.color}
                      style={{ marginInlineEnd: 0, flexShrink: 0 }}
                    >
                      {info.label}
                    </Tag>
                    {!row.enabled && (
                      <Tag style={{ marginInlineEnd: 0, flexShrink: 0 }}>
                        {translate('ui.paused')}
                      </Tag>
                    )}
                  </Flex>
                  <div style={{ marginTop: 2 }}>
                    <Typography.Text
                      type="secondary"
                      ellipsis={{ tooltip: row.target }}
                      style={{
                        fontSize: 12,
                        fontFamily:
                          'ui-monospace, SFMono-Regular, Menlo, monospace',
                        display: 'block',
                      }}
                    >
                      {row.target}
                    </Typography.Text>
                  </div>
                </div>
              );
            },
          },
          {
            title: `${translate('ui.status_3')} / ${translate('ui.delay')}`,
            dataIndex: 'lastStatus',
            width: 96,
            render: (status: UptimeTarget['lastStatus'], row) => {
              const tag =
                status === 'up' ? (
                  <Tag color="success" style={{ marginInlineEnd: 0 }}>
                    {translate('ui.online')}
                  </Tag>
                ) : status === 'down' ? (
                  <Tag color="error" style={{ marginInlineEnd: 0 }}>
                    {translate('ui.offline')}
                  </Tag>
                ) : (
                  <Tag style={{ marginInlineEnd: 0 }}>
                    {translate('ui.pending_check')}
                  </Tag>
                );
              return (
                <div>
                  <div>
                    {row.lastError ? (
                      <Tooltip title={row.lastError}>{tag}</Tooltip>
                    ) : (
                      tag
                    )}
                  </div>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {row.lastCheckedAt ? `${row.lastLatencyMs} ms` : '—'}
                  </Typography.Text>
                </div>
              );
            },
          },
          {
            title: bi('证书', 'SSL'),
            dataIndex: 'lastCertDays',
            width: 72,
            render: (days: number | null, row) => {
              if (days === null || days === undefined) return '—';
              const color =
                days <= 0
                  ? 'error'
                  : row.certWarnDays > 0 && days <= row.certWarnDays
                    ? 'warning'
                    : 'success';
              return (
                <Tag color={color} style={{ marginInlineEnd: 0 }}>
                  {days}
                  {translate('ui.days')}
                </Tag>
              );
            },
          },
          {
            title: translate('ui.recent_test_time'),
            dataIndex: 'lastCheckedAt',
            width: 148,
            render: (val: string | null) => (
              <Typography.Text style={{ fontSize: 12 }}>
                {val ? formatTime(val) : '—'}
              </Typography.Text>
            ),
          },
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            width: 210,
            render: (_, row) => (
              <Space size={6} style={{ whiteSpace: 'nowrap' }}>
                {isAdmin && (
                  <Tooltip title={translate('ui.check_now')}>
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0 }}
                      loading={checkingId === row.id}
                      onClick={() => void handleCheck(row)}
                    >
                      {bi('检测', 'Check')}
                    </Button>
                  </Tooltip>
                )}
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  onClick={() => {
                    setHistoryPage(1);
                    setHistoryTarget(row);
                  }}
                >
                  {translate('ui.history')}
                </Button>
                {isAdmin && (
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={() => openEdit(row)}
                  >
                    {translate('ui.edit_3')}
                  </Button>
                )}
                <Popconfirm
                  title={translate('ui.delete_uptime_check', row.name)}
                  description={translate(
                    'ui.meanwhile_the_historical_test_records_of_the_target',
                  )}
                  okText={translate('ui.delete_3')}
                  okButtonProps={{ danger: true }}
                  cancelText={translate('ui.cancel_2')}
                  onConfirm={() => void handleDelete(row.id)}
                >
                  <Button
                    type="link"
                    size="small"
                    danger
                    style={{ padding: 0 }}
                  >
                    {translate('ui.delete_3')}
                  </Button>
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />

      <Modal
        open={isAdmin && !!editing}
        title={
          editing === 'new'
            ? translate('ui.new_additional_targets')
            : translate('ui.edit_dial_targets')
        }
        width={560}
        okText={translate('ui.save_2')}
        cancelText={translate('ui.cancel_2')}
        confirmLoading={saving}
        destroyOnHidden
        onCancel={() => {
          if (!saving) setEditing(undefined);
        }}
        onOk={() => void handleSave()}
      >
        <Form<UptimeTargetInput>
          form={form}
          layout="horizontal"
          labelCol={{ span: 6 }}
          wrapperCol={{ span: 18 }}
          colon={false}
          style={{ marginTop: 16 }}
        >
          <Form.Item
            label={translate('ui.name')}
            name="name"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_a_dial_name'),
              },
            ]}
          >
            <Input
              placeholder={translate('ui.for_example_database_port')}
              maxLength={128}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.type_of_dialup')}
            name="type"
            rules={[{ required: true }]}
          >
            <Select
              options={[
                { value: 'http', label: translate('ui.http_https_site') },
                { value: 'tcp', label: translate('ui.tcp_port_connectivity') },
                { value: 'ping', label: translate('ui.icmp_ping_host') },
              ]}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.uptime_check_target')}
            name="target"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_dial_target'),
              },
            ]}
          >
            <Input placeholder={TARGET_PLACEHOLDERS[probeType]} />
          </Form.Item>
          <Form.Item
            label={translate('ui.detection_interval_sec')}
            name="intervalSeconds"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_detection_interval'),
              },
            ]}
          >
            <InputNumber min={15} max={86400} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item
            label={translate('ui.timeout_seconds')}
            name="timeoutSeconds"
            rules={[
              { required: true, message: translate('ui.please_enter_timeout') },
            ]}
          >
            <InputNumber min={1} max={60} style={{ width: '100%' }} />
          </Form.Item>
          {probeType === 'http' && (
            <>
              <Form.Item
                label={translate('ui.expectation_status_code')}
                name="expectedStatus"
                extra={translate('ui.filling_0_to_accept_any_2xx_3xx_status')}
              >
                <InputNumber min={0} max={599} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item
                label={translate('ui.days_of_early_warning_for_certificates')}
                name="certWarnDays"
                extra={translate(
                  'ui.start_early_warning_when_the_remaining_days_of',
                )}
              >
                <InputNumber min={0} max={365} style={{ width: '100%' }} />
              </Form.Item>
            </>
          )}
          <Form.Item
            label={translate('ui.the_alarm_tunnel')}
            name="channelIds"
            extra={translate(
              'ui.leave_space_and_notify_all_activated_alarm_channels',
            )}
          >
            <Select
              mode="multiple"
              allowClear
              placeholder={translate(
                'ui.select_the_alarm_channel_for_receiving_notifications',
              )}
              options={channelOptions}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.enable_dialup')}
            name="enabled"
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!historyTarget}
        title={
          <Space>
            <Activity size={16} />
            <span>
              {translate('ui.check_history')}
              {historyTarget?.name}
            </span>
          </Space>
        }
        width={760}
        footer={null}
        onCancel={() => setHistoryTarget(undefined)}
        destroyOnHidden
      >
        <Table<UptimeCheck>
          size="small"
          rowKey="id"
          loading={historyQuery.isLoading}
          dataSource={historyQuery.data?.list ?? []}
          pagination={{
            current: historyPage,
            pageSize: 20,
            total: historyQuery.data?.total ?? 0,
            hideOnSinglePage: true,
            showSizeChanger: false,
            onChange: setHistoryPage,
          }}
          scroll={{ y: 400 }}
          locale={{
            emptyText: (
              <Empty description={translate('ui.there_s_no_record')} />
            ),
          }}
          columns={[
            {
              title: translate('ui.test_time'),
              dataIndex: 'checkedAt',
              width: 170,
              render: (val: string) => formatTime(val),
            },
            {
              title: translate('ui.status_3'),
              dataIndex: 'status',
              width: 80,
              render: (status: 'up' | 'down') =>
                status === 'up' ? (
                  <Tag color="success">{translate('ui.online')}</Tag>
                ) : (
                  <Tag color="error">{translate('ui.offline')}</Tag>
                ),
            },
            {
              title: translate('ui.status_code'),
              dataIndex: 'statusCode',
              width: 80,
              render: (code: number) => (code > 0 ? code : '—'),
            },
            {
              title: translate('ui.delay'),
              dataIndex: 'latencyMs',
              width: 90,
              render: (ms: number) => `${ms} ms`,
            },
            {
              title: translate('ui.certificate_validity_remaining'),
              dataIndex: 'certDays',
              width: 96,
              render: (days: number | null) =>
                days === null || days === undefined
                  ? '—'
                  : translate('ui.days_2', days),
            },
            {
              title: translate('ui.error_message'),
              dataIndex: 'error',
              ellipsis: true,
              render: (err?: string) => err || '—',
            },
          ]}
        />
      </Modal>
    </Card>
  );
}
