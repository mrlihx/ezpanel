import { t as translate } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tag,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  alertChannels,
  alertRules,
  alertTargets,
  deleteAlertRule,
  saveAlertRule,
  setAlertRuleEnabled,
  type AlertChannel,
  type AlertRule,
  type AlertRuleInput,
  type AlertRuleKind,
} from '../../api/alerts';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import ContentSizedTable from '../../components/ContentSizedTable';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';

const kinds = {
  service: translate('ui.the_service_is_abnormal'),
  project: translate('ui.project_anomaly'),
  certificate: translate('ui.certificate_expiration'),
  plugin: translate('ui.plugin_test'),
};
const kindOptions = Object.entries(kinds).map(([value, label]) => ({
  value,
  label,
}));
const states = {
  pending: { label: translate('ui.pending_examination'), color: 'default' },
  normal: { label: translate('ui.normal'), color: 'success' },
  triggered: { label: translate('ui.trigger'), color: 'warning' },
  error: { label: translate('ui.check_failed'), color: 'error' },
  disabled: { label: translate('ui.disabled_2'), color: 'default' },
};

function AlertRuleEditor({
  rule,
  channels,
  saving,
  onClose,
  onSave,
  openChannels,
}: {
  rule: AlertRule | null;
  channels: AlertChannel[];
  saving: boolean;
  onClose: () => void;
  onSave: (data: AlertRuleInput) => void;
  openChannels: () => void;
}) {
  const [form] = Form.useForm<AlertRuleInput>();
  const kind = Form.useWatch('kind', form) ?? rule?.kind ?? 'service';
  const targets = useQuery({
    queryKey: ['settings-alerts', 'targets', kind],
    queryFn: () => alertTargets(kind),
  });
  const channelOptions = channels.map((channel) => ({
    value: channel.id,
    label: channel.enabled
      ? channel.name
      : translate('ui.disable', channel.name),
  }));
  const initialValues: Partial<AlertRuleInput> = rule
    ? { ...rule, days: rule.days || 7 }
    : {
        enabled: true,
        kind: 'service',
        channelIds: channels
          .filter((channel) => channel.enabled && channel.isDefault)
          .map((channel) => channel.id),
        intervalSeconds: 600,
        maxDaily: 1,
        days: 7,
      };
  return (
    <Modal
      title={
        rule
          ? translate('ui.modify_alarm_task')
          : translate('ui.add_alarm_task')
      }
      open
      width={LAYOUT.modalWidth}
      confirmLoading={saving}
      onCancel={onClose}
      onOk={() => form.submit()}
      okText={translate('ui.save_2')}
    >
      <ApplicationSettingsForm<AlertRuleInput>
        form={form}
        initialValues={initialValues}
        onValuesChange={(values) => {
          if (values.kind) form.setFieldValue('target', undefined);
        }}
        onFinish={(data) => onSave({ ...data, days: data.days ?? 7 })}
      >
        <Form.Item
          name="title"
          label={translate('ui.task_name')}
          rules={[{ required: true, whitespace: true }]}
        >
          <Input maxLength={64} />
        </Form.Item>
        <Form.Item
          name="kind"
          label={translate('ui.type_of_alarm')}
          rules={[{ required: true }]}
        >
          <Select options={kindOptions} />
        </Form.Item>
        <Form.Item
          name="target"
          label={
            kind === 'certificate'
              ? translate('ui.https_website')
              : translate('ui.check_object')
          }
          rules={[{ required: true }]}
          extra={
            targets.error && (
              <Button
                type="link"
                size="small"
                onClick={() => void targets.refetch()}
              >
                {targets.error.message}
                {translate('ui.click_to_try_again')}
              </Button>
            )
          }
        >
          <Select
            showSearch
            optionFilterProp="label"
            loading={targets.isFetching}
            placeholder={translate('ui.select_the_object_to_check')}
            notFoundContent={
              targets.isFetching
                ? translate('ui.loading_2')
                : translate('ui.no_available_targets')
            }
            options={targets.data?.list.map(({ id, name }) => ({
              value: id,
              label: name,
            }))}
          />
        </Form.Item>
        {kind === 'certificate' && (
          <Form.Item
            name="days"
            label={translate('ui.expiry_threshold')}
            rules={[{ required: true, type: 'integer', min: 1, max: 365 }]}
          >
            <InputNumber
              min={1}
              max={365}
              precision={0}
              addonAfter={translate('ui.days_3')}
            />
          </Form.Item>
        )}
        <Form.Item
          name="channelIds"
          label={translate('ui.the_way_to_warn')}
          rules={[{ required: true, type: 'array', min: 1 }]}
          extra={
            channelOptions.length === 0 && (
              <Button type="link" size="small" onClick={openChannels}>
                {translate('ui.go_to_the_alarm_configuration_channel')}
              </Button>
            )
          }
        >
          <Select
            mode="multiple"
            options={channelOptions}
            optionFilterProp="label"
            placeholder={translate('ui.select_the_channel_for_notification')}
          />
        </Form.Item>
        <Form.Item
          name="intervalSeconds"
          label={translate('ui.check_interval')}
          rules={[{ required: true, type: 'integer', min: 60, max: 86400 }]}
        >
          <InputNumber
            min={60}
            max={86400}
            precision={0}
            addonAfter={translate('ui.sec_3')}
          />
        </Form.Item>
        <Form.Item
          name="maxDaily"
          label={translate('ui.daily_notice_ceiling')}
          rules={[{ required: true, type: 'integer', min: 1, max: 100 }]}
        >
          <InputNumber
            min={1}
            max={100}
            precision={0}
            addonAfter={translate('ui.numbers_2')}
          />
        </Form.Item>
        <Form.Item
          name="enabled"
          label={translate('ui.enable_tasks')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
      </ApplicationSettingsForm>
    </Modal>
  );
}

export default function AlertRules({
  active,
  openLogs,
  openChannels,
}: {
  active: boolean;
  openLogs: (rule: AlertRule) => void;
  openChannels: () => void;
}) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const [editing, setEditing] = useState<AlertRule | null>();
  const [kind, setKind] = useState<AlertRuleKind>();
  const [status, setStatus] = useState<keyof typeof states>();
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(10);
  const rules = useQuery({
    queryKey: ['settings-alerts', 'rules', page, size, kind, status, keyword],
    queryFn: ({ signal }) =>
      alertRules(
        { page, page_size: size, kind, state: status, keyword },
        signal,
      ),
    enabled: active,
    refetchInterval: 15000,
  });
  const channels = useQuery({
    queryKey: ['settings-alerts', 'channels'],
    queryFn: alertChannels,
  });
  const channelList = channels.data?.list ?? [];
  const channelNames = new Map(channelList.map(({ id, name }) => [id, name]));
  const refresh = () =>
    client.invalidateQueries({ queryKey: ['settings-alerts', 'rules'] });
  const save = useMutation({
    mutationFn: (data: AlertRuleInput) => saveAlertRule(editing?.id, data),
    onSuccess: async () => {
      setEditing(undefined);
      void message.success(translate('ui.the_alarm_mission_has_been_saved'));
      await refresh();
    },
  });
  const toggle = useMutation({
    mutationFn: ({ id, enabled }: Pick<AlertRule, 'id' | 'enabled'>) =>
      setAlertRuleEnabled(id, enabled),
    onSuccess: refresh,
  });
  const error = rules.error ?? channels.error;
  return (
    <Flex vertical gap={SPACING.lg}>
      <Flex wrap gap={SPACING.md} justify="space-between">
        <Button
          type="primary"
          disabled={!channels.data}
          onClick={() => setEditing(null)}
        >
          {translate('ui.add_alarm_task')}
        </Button>
        <Flex wrap gap={SPACING.sm}>
          <Select
            aria-label={translate('ui.type_of_alarm')}
            style={{ width: 130 }}
            allowClear
            placeholder={translate('ui.all_types')}
            options={kindOptions}
            onChange={(value) => {
              setKind(value);
              setPage(1);
            }}
          />
          <Select
            aria-label={translate('ui.task_status')}
            style={{ width: 130 }}
            allowClear
            placeholder={translate('ui.all_status')}
            options={Object.entries(states).map(([value, { label }]) => ({
              value,
              label,
            }))}
            onChange={(value) => {
              setStatus(value);
              setPage(1);
            }}
          />
          <Input.Search
            aria-label={translate('ui.search_for_alarms')}
            placeholder={translate('ui.task_name_or_check_object')}
            style={{ width: 220, maxWidth: '100%' }}
            allowClear
            onSearch={(value) => {
              setKeyword(value.trim());
              setPage(1);
            }}
          />
        </Flex>
      </Flex>
      {error && (
        <Alert
          showIcon
          type="error"
          message={error.message}
          action={
            <Button
              size="small"
              onClick={() =>
                void (rules.error ? rules.refetch() : channels.refetch())
              }
            >
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <ContentSizedTable<AlertRule>
        fillColumn="title"
        rowKey="id"
        size="middle"
        loading={rules.isLoading}
        dataSource={rules.data?.list}
        locale={{
          emptyText:
            kind || status || keyword
              ? translate('ui.no_eligible_alert')
              : translate('ui.there_s_no_warning_mission'),
        }}
        pagination={{
          current: page,
          pageSize: size,
          total: rules.data?.total ?? 0,
          showSizeChanger: true,
          onChange(next, nextSize) {
            setPage(size === nextSize ? next : 1);
            setSize(nextSize);
          },
        }}
        columns={[
          { title: translate('ui.task_name'), dataIndex: 'title' },
          {
            title: translate('ui.status_3'),
            key: 'state',
            render: (_, row) => {
              const state = states[row.enabled ? row.state : 'disabled'];
              return (
                <Tag
                  color={state.color}
                  title={
                    row.lastCheckedAt
                      ? translate(
                          'ui.last_check',
                          formatTime(row.lastCheckedAt),
                        )
                      : undefined
                  }
                >
                  {state.label}
                </Tag>
              );
            },
          },
          {
            title: translate('ui.the_way_to_warn'),
            dataIndex: 'channelIds',
            render: (ids: string[]) =>
              ids
                .map((id) => channelNames.get(id))
                .filter(Boolean)
                .join('、') || '—',
          },
          {
            title: translate('ui.trigger_condition'),
            key: 'condition',
            render: (_, row) =>
              `${row.targetName || row.target} · ${row.kind === 'certificate' ? translate('ui.expires_in_days_or_less', row.days) : kinds[row.kind]}`,
          },
          {
            title: translate('ui.enable'),
            dataIndex: 'enabled',
            render: (enabled: boolean, row) => (
              <Switch
                aria-label={translate('ui.enable_1', row.title)}
                checked={enabled}
                disabled={toggle.isPending}
                loading={toggle.isPending && toggle.variables?.id === row.id}
                onChange={(value) =>
                  toggle.mutate({ id: row.id, enabled: value })
                }
              />
            ),
          },
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            render: (_, row) => (
              <Space size={SPACING.xs}>
                <Button type="link" size="small" onClick={() => openLogs(row)}>
                  {translate('ui.alert_history')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  onClick={() => setEditing(row)}
                >
                  {translate('ui.edit_2')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  onClick={() =>
                    modal.confirm({
                      title: translate('ui.delete_alarm_task', row.title),
                      okText: translate('ui.delete_3'),
                      okButtonProps: { danger: true },
                      onOk: async () => {
                        await deleteAlertRule(row.id);
                        await removeCachedRows(
                          client,
                          ['settings-alerts', 'rules'],
                          (item) => item.id === row.id,
                        );
                        void message.success(
                          translate('ui.alert_task_deleted'),
                        );
                      },
                    })
                  }
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      {editing !== undefined && (
        <AlertRuleEditor
          rule={editing}
          channels={channelList}
          saving={save.isPending}
          onClose={() => setEditing(undefined)}
          onSave={(data) => save.mutate(data)}
          openChannels={() => {
            setEditing(undefined);
            openChannels();
          }}
        />
      )}
    </Flex>
  );
}
