import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Empty,
  Flex,
  Form,
  Input,
  Modal,
  Radio,
  Select,
  Spin,
  Table,
  Tag,
  Typography,
  type TableColumnsType,
} from 'antd';
import { request } from '../../api/client';
import {
  pluginAction,
  pluginCredentials,
  type Plugin,
  type PluginEnv,
} from '../../api/plugin';
import TaskDrawer from '../../components/TaskDrawer';
import { SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';
import PluginEnvInput from './PluginEnvInput';
import '../apps/apps.css';

const scopeFields = {
  sites: 'siteIds',
  containers: 'containerIds',
  databases: 'databaseIds',
  certificates: 'certificateIds',
  compose: 'composeNames',
  apps: 'appIds',
} as const;
type ResourceKind = keyof typeof scopeFields;
type ResourceSelection = { mode: 'off' | 'all' | 'selected'; ids: string[] };
type Grant = {
  allResources?: ResourceKind[];
  siteIds?: string[];
  containerIds?: string[];
  databaseIds?: string[];
  certificateIds?: string[];
  composeNames?: string[];
  appIds?: string[];
  credentials?: Record<string, string>;
  channelId?: string;
  schedules?: Record<string, string>;
  events?: string[];
};
type GrantForm = Grant & {
  resources?: Partial<Record<ResourceKind, ResourceSelection>>;
};
type Option = { id: string; name: string; kind?: string };
type Scope = {
  kind: ResourceKind;
  label: string;
  options: Option[] | null;
  unavailable: boolean;
  disabled?: boolean;
  disabledPermissions?: string[];
};
type Job = {
  id: string;
  title: string;
  params?: PluginEnv[];
  webhook?: boolean;
};
type Run = {
  taskId: string;
  target: string;
  status: string;
  startedAt: string;
};
type Delivery = {
  id: string;
  eventName: string;
  status: string;
  attempts: number;
  lastError?: string;
  updatedAt: string;
};
type Capabilities = {
  grant: Grant;
  scopes: Scope[];
  channels: Option[] | null;
  credentialSlots: { id: string; title: string }[] | null;
  notifications: boolean;
  jobs: Job[] | null;
  events: string[] | null;
  tasks: Run[];
  deliveries: Delivery[];
  running: boolean;
  disabledPermissions?: string[];
};

const eventPrerequisites: Record<string, string> = {
  'site.backup.finished': 'backups.read',
  'certificate.renewal.finished': 'certificates.read',
  'site.project.finished': 'sites.read',
  'compose.task.finished': 'compose.read',
  'database.backup.finished': 'databases.backup',
};

const eventTitles: Record<string, string> = {
  'site.backup.finished': translate('ui.website_backup_complete'),
  'certificate.renewal.finished': translate('ui.certificate_renewal_complete'),
  'site.project.finished': translate(
    'ui.web_site_project_assignments_completed',
  ),
  'compose.task.finished': translate('ui.compose_task_accomplished'),
  'database.backup.finished': translate('ui.database_backup_completed'),
};
const statuses: Record<string, string> = {
  running: translate('ui.running_2'),
  success: translate('ui.success'),
  failed: translate('ui.failed'),
  interrupted: translate('ui.interrupted'),
  pending: translate('ui.pending'),
  sent: translate('ui.delivered'),
  skipped: translate('ui.skipped'),
};

export default function PluginCapabilities({ plugin }: { plugin: Plugin }) {
  const client = useQueryClient();
  const { message } = App.useApp();
  const [busy, setBusy] = useState(false);
  const [taskId, setTaskId] = useState<string | null>(null);
  const [runningJob, setRunningJob] = useState<string>();
  const [parameterJob, setParameterJob] = useState<Job>();
  const [form] = Form.useForm<GrantForm>();
  const endpoint = `/api/plugins/${encodeURIComponent(plugin.id)}/capabilities`;
  const query = useQuery({
    queryKey: ['plugins', 'capabilities', plugin.id],
    queryFn: ({ signal }) => request<Capabilities>(endpoint, { signal }),
  });
  const data = query.data;
  const disabledSet = new Set(data?.disabledPermissions ?? []);
  const credentialsDisabled = disabledSet.has('credentials.read');
  const notificationsDisabled = disabledSet.has('notifications.send');
  const eventsDisabled = disabledSet.has('events.subscribe');
  const jobsDisabled = disabledSet.has('jobs.run');
  const webhookDisabled = disabledSet.has('jobs.webhook');
  const hasSettings = !!(
    data?.scopes.length ||
    data?.credentialSlots?.length ||
    data?.events?.length ||
    data?.jobs?.length ||
    data?.notifications
  );
  const credentials = useQuery({
    queryKey: ['plugin-credentials'],
    queryFn: pluginCredentials,
    enabled: !!data?.credentialSlots?.length,
  });
  async function save({ resources, ...values }: GrantForm) {
    const allResources: ResourceKind[] = [];
    const grant: Grant = { ...values, allResources };
    for (const scope of data?.scopes ?? []) {
      const selection = resources?.[scope.kind];
      if (selection?.mode === 'all') allResources.push(scope.kind);
      grant[scopeFields[scope.kind]] =
        selection?.mode === 'selected' ? selection.ids : [];
    }
    setBusy(true);
    try {
      await request(endpoint, { method: 'PUT', data: grant });
      await query.refetch();
      await Promise.all([
        client.invalidateQueries({ queryKey: ['plugins', 'site-actions'] }),
        client.invalidateQueries({ queryKey: ['plugins', 'resource-actions'] }),
        client.invalidateQueries({
          queryKey: ['plugins', 'choices', plugin.id],
        }),
      ]);
      void message.success(translate('ui.plugin_authorization_and_plan_saved'));
    } catch {
      // 请求层已显示保存失败原因。
    } finally {
      setBusy(false);
    }
  }
  async function run(job: string, params?: Record<string, string>) {
    setRunningJob(job);
    try {
      const result = await pluginAction<{ taskId: string }>(
        plugin.id,
        `jobs/${encodeURIComponent(job)}/run`,
        params ? { params } : undefined,
      );
      setParameterJob(undefined);
      setTaskId(result.taskId);
      void query.refetch();
    } catch (error) {
      void message.error(
        error instanceof Error
          ? error.message
          : translate('ui.job_launch_failed'),
      );
    } finally {
      setRunningJob(undefined);
    }
  }
  const columns: TableColumnsType<Run> = [
    { title: translate('ui.tasks'), dataIndex: 'target' },
    {
      title: translate('ui.status_3'),
      dataIndex: 'status',
      render: (status: string) => statuses[status] ?? status,
    },
    {
      title: translate('ui.start_time_2'),
      dataIndex: 'startedAt',
      render: formatTime,
    },
    {
      title: translate('ui.actions_2'),
      render: (_, row) => (
        <Button type="link" onClick={() => setTaskId(row.taskId)}>
          {translate('ui.view_log')}
        </Button>
      ),
    },
  ];
  const deliveryColumns: TableColumnsType<Delivery> = [
    {
      title: translate('ui.events'),
      dataIndex: 'eventName',
      render: (name: string) => eventTitles[name] ?? name,
    },
    {
      title: translate('ui.status_3'),
      dataIndex: 'status',
      render: (status: string) => statuses[status] ?? status,
    },
    { title: translate('ui.number_of_attempts'), dataIndex: 'attempts' },
    {
      title: translate('ui.last_update'),
      dataIndex: 'updatedAt',
      render: formatTime,
    },
    { title: translate('ui.reason_for_failure'), dataIndex: 'lastError' },
  ];

  return (
    <>
      {query.error && <Alert type="error" message={query.error.message} />}
      {query.isPending && (
        <Flex justify="center">
          <Spin />
        </Flex>
      )}
      {data && !hasSettings && (
        <Empty
          description={translate(
            'ui.the_plugin_does_not_require_resource_authorization_or',
          )}
        />
      )}
      {data && hasSettings && (
        <div className="app-settings-stack">
          <Form
            form={form}
            disabled={busy}
            layout="horizontal"
            labelCol={{ flex: '128px' }}
            wrapperCol={{ flex: 1 }}
            labelAlign="left"
            colon={false}
            initialValues={{
              ...data.grant,
              resources: Object.fromEntries(
                data.scopes.map((scope) => {
                  const saved = data.grant[scopeFields[scope.kind]] ?? [];
                  const ids = scope.unavailable
                    ? saved
                    : saved.filter((id) =>
                        scope.options?.some((row) => row.id === id),
                      );
                  return [
                    scope.kind,
                    {
                      mode: data.grant.allResources?.includes(scope.kind)
                        ? 'all'
                        : ids.length
                          ? 'selected'
                          : 'off',
                      ids,
                    },
                  ];
                }),
              ),
              channelId: data.channels?.some(
                (channel) => channel.id === data.grant.channelId,
              )
                ? data.grant.channelId
                : undefined,
              events: data.grant.events?.filter((name) =>
                data.events?.includes(name),
              ),
            }}
            onFinish={save}
          >
            <div className="app-settings-stack">
              {data.scopes.length > 0 && (
                <div className="app-settings-section">
                  <div className="app-settings-section-title">
                    {translate('ui.resource_authorization')}
                  </div>
                  {data.scopes.map((scope, index) => (
                    <Form.Item
                      key={scope.kind}
                      label={scope.label}
                      name={['resources', scope.kind]}
                      extra={
                        scope.disabled
                          ? translate(
                              'ui.response_permissions_are_closed_please_start_on_the',
                            )
                          : scope.disabledPermissions?.length
                            ? translate(
                                'ui.some_of_the_capabilities_have_been_closed',
                                scope.disabledPermissions.join('、'),
                              )
                            : undefined
                      }
                      style={
                        index === data.scopes.length - 1
                          ? { marginBottom: 0 }
                          : undefined
                      }
                      rules={[
                        {
                          validator: (_, selection?: ResourceSelection) =>
                            !scope.disabled &&
                            selection?.mode === 'selected' &&
                            !selection.ids.length
                              ? Promise.reject(
                                  new Error(
                                    translate('ui.select', scope.label),
                                  ),
                                )
                              : Promise.resolve(),
                        },
                      ]}
                    >
                      <ResourceScopeInput scope={scope} />
                    </Form.Item>
                  ))}
                </div>
              )}
              {(!!data.credentialSlots?.length ||
                data.notifications ||
                !!data.events?.length) && (
                <div className="app-settings-section">
                  <div className="app-settings-section-title">
                    {translate('ui.evidence_notification_and_events')}
                  </div>
                  {data.credentialSlots?.map((slot) => (
                    <Form.Item
                      key={slot.id}
                      label={slot.title}
                      name={['credentials', slot.id]}
                      extra={
                        credentialsDisabled
                          ? translate(
                              'ui.access_to_external_sources_read_has_been_disabled',
                            )
                          : undefined
                      }
                    >
                      <Select
                        allowClear
                        disabled={credentialsDisabled}
                        style={{ maxWidth: 420 }}
                        loading={credentials.isFetching}
                        placeholder={translate(
                          'ui.select_external_credential_in_panel_settings',
                        )}
                        options={credentials.data?.map((item) => ({
                          value: item.id,
                          label: item.name,
                        }))}
                      />
                    </Form.Item>
                  ))}
                  {data.notifications && (
                    <Form.Item
                      label={translate('ui.channel_of_notification')}
                      name="channelId"
                      extra={
                        notificationsDisabled
                          ? translate(
                              'ui.send_notifications_send_permission_closed_please_start_on',
                            )
                          : undefined
                      }
                    >
                      <Select
                        allowClear
                        disabled={notificationsDisabled}
                        style={{ maxWidth: 420 }}
                        placeholder={translate(
                          'ui.selection_of_existing_channels_for_notification',
                        )}
                        options={data.channels?.map((channel) => ({
                          value: channel.id,
                          label: channel.name,
                        }))}
                      />
                    </Form.Item>
                  )}
                  {!!data.events?.length && (
                    <Form.Item
                      label={translate('ui.event_subscriptions')}
                      name="events"
                      extra={
                        eventsDisabled
                          ? translate(
                              'ui.subscription_to_panel_event_events_subscribe_permission_has',
                            )
                          : undefined
                      }
                      style={{ marginBottom: 0 }}
                    >
                      <Checkbox.Group
                        style={{
                          display: 'flex',
                          flexWrap: 'wrap',
                          gap: '8px 16px',
                          paddingTop: 5,
                        }}
                        options={data.events.map((name) => {
                          const prereq = eventPrerequisites[name];
                          const prereqDisabled =
                            !!prereq && disabledSet.has(prereq);
                          const title = eventTitles[name] ?? name;
                          return {
                            value: name,
                            disabled: eventsDisabled || prereqDisabled,
                            label: prereqDisabled
                              ? translate('ui.to_open', title, prereq)
                              : title,
                          };
                        })}
                      />
                    </Form.Item>
                  )}
                </div>
              )}
              {!!data.jobs?.length && (
                <div className="app-settings-section">
                  <div className="app-settings-section-title">
                    {translate('ui.time_job')}
                  </div>
                  {data.jobs.map((job, index) => (
                    <Form.Item
                      key={job.id}
                      label={job.title}
                      style={
                        index === data.jobs!.length - 1
                          ? { marginBottom: 0 }
                          : undefined
                      }
                      extra={
                        <>
                          {jobsDisabled
                            ? translate(
                                'ui.the_permission_to_exercise_the_plug_in_jobs',
                              )
                            : translate(
                                'ui.section_cron_panel_time_zone_leave_space_to',
                              )}
                          {job.webhook && (
                            <div>
                              Webhook{' '}
                              <code>{`/plugin-webhooks/${plugin.id}/${job.id}`}</code>
                              {webhookDisabled && (
                                <Tag style={{ marginInlineStart: 6 }}>
                                  {translate('ui.closed')}
                                </Tag>
                              )}
                            </div>
                          )}
                        </>
                      }
                    >
                      <Flex
                        align="center"
                        gap={SPACING.sm}
                        style={{ maxWidth: 420 }}
                      >
                        <Form.Item name={['schedules', job.id]} noStyle>
                          <Input
                            disabled={jobsDisabled}
                            style={{ flex: 1 }}
                            placeholder="0 8 * * *"
                            aria-label={translate(
                              'ui.implementation_plan',
                              job.title,
                            )}
                          />
                        </Form.Item>
                        <Button
                          disabled={
                            jobsDisabled || !data.running || !!runningJob
                          }
                          loading={runningJob === job.id}
                          onClick={() => {
                            if (job.params?.length) setParameterJob(job);
                            else void run(job.id);
                          }}
                        >
                          {translate('ui.run_now')}
                        </Button>
                      </Flex>
                    </Form.Item>
                  ))}
                </div>
              )}
              <Flex justify="flex-start">
                <Button type="primary" htmlType="submit" loading={busy}>
                  {translate('ui.save_permissions')}
                </Button>
              </Flex>
            </div>
          </Form>
          {(!!data.jobs?.length || data.tasks.length > 0) && (
            <div className="app-settings-section">
              <div className="app-settings-section-title">
                {translate('ui.mission_performance_records')}
              </div>
              <Table
                rowKey="taskId"
                size="small"
                columns={columns}
                dataSource={data.tasks}
                pagination={{ pageSize: 5, hideOnSinglePage: true }}
                scroll={{ x: true }}
                locale={{
                  emptyText: translate('ui.task_record_not_available'),
                }}
              />
            </div>
          )}
          {!!data.events?.length && (
            <div className="app-settings-section">
              <div className="app-settings-section-title">
                {translate('ui.event_delivery_record')}
              </div>
              <Table
                rowKey="id"
                size="small"
                columns={deliveryColumns}
                dataSource={data.deliveries}
                pagination={{ pageSize: 5, hideOnSinglePage: true }}
                scroll={{ x: true }}
                locale={{
                  emptyText: translate(
                    'ui.there_is_no_record_of_events_delivered',
                  ),
                }}
              />
            </div>
          )}
        </div>
      )}
      {parameterJob && (
        <Modal
          open
          title={parameterJob.title}
          footer={null}
          onCancel={() => setParameterJob(undefined)}
        >
          <Form<Record<string, string>>
            layout="horizontal"
            labelCol={{ span: 8 }}
            initialValues={Object.fromEntries(
              (parameterJob.params ?? []).map((field) => [
                field.key,
                field.default,
              ]),
            )}
            onFinish={(values) => void run(parameterJob.id, values)}
          >
            {parameterJob.params?.map((field) => (
              <Form.Item
                key={field.key}
                name={field.key}
                label={field.label || field.key}
                extra={field.help}
                rules={[{ required: field.required, max: 512 }]}
              >
                <PluginEnvInput field={field} />
              </Form.Item>
            ))}
            <Button type="primary" htmlType="submit" loading={!!runningJob}>
              {translate('ui.run')}
            </Button>
          </Form>
        </Modal>
      )}
      <TaskDrawer
        taskId={taskId}
        open={!!taskId}
        title={translate('ui.plugin_task')}
        onClose={() => setTaskId(null)}
        onSettled={() => void query.refetch()}
      />
    </>
  );
}

function ResourceScopeInput({
  scope,
  value = { mode: 'off', ids: [] },
  onChange,
}: {
  scope: Scope;
  value?: ResourceSelection;
  onChange?: (value: ResourceSelection) => void;
}) {
  const [open, setOpen] = useState(false);
  const [draftIds, setDraftIds] = useState<string[]>([]);
  const [keyword, setKeyword] = useState('');

  const options = (scope.options ?? []).map((row) => ({
    id: row.id,
    label:
      scope.kind === 'databases' && row.kind
        ? `${row.name}（${row.kind}）`
        : row.name,
  }));

  const openPicker = () => {
    setDraftIds(value.ids);
    setKeyword('');
    setOpen(true);
  };

  const normalizedKeyword = keyword.trim().toLowerCase();
  const filteredOptions = normalizedKeyword
    ? options.filter((opt) =>
        opt.label.toLowerCase().includes(normalizedKeyword),
      )
    : options;
  const draftSet = new Set(draftIds);

  const toggleItem = (id: string) => {
    setDraftIds((current) =>
      current.includes(id)
        ? current.filter((item) => item !== id)
        : [...current, id],
    );
  };

  return (
    <>
      <Flex align="center" gap={SPACING.sm} wrap>
        <Radio.Group
          disabled={scope.disabled}
          optionType="button"
          aria-label={translate('ui.scope_of_the_mandate', scope.label)}
          value={value.mode}
          onChange={(event) => {
            if (scope.disabled) return;
            const nextMode = event.target.value as ResourceSelection['mode'];
            if (nextMode === 'selected') {
              if (!open) openPicker();
              return;
            }
            onChange?.({
              ...value,
              mode: nextMode,
            });
          }}
        >
          <Radio.Button value="off">
            {translate('ui.unauthorized')}
          </Radio.Button>
          <Radio.Button value="all">{translate('ui.all_2')}</Radio.Button>
          <Radio.Button
            value="selected"
            onClick={() => {
              if (!scope.disabled && value.mode === 'selected') openPicker();
            }}
          >
            {translate('ui.assign')}
          </Radio.Button>
        </Radio.Group>
        {value.mode === 'all' && (
          <Typography.Text type="secondary">
            {translate('ui.include_current_and_future_additions')}
            {scope.label}
          </Typography.Text>
        )}
        {value.mode === 'selected' && (
          <Tag
            color={value.ids.length ? 'processing' : 'warning'}
            style={{
              cursor: scope.disabled ? 'not-allowed' : 'pointer',
              opacity: scope.disabled ? 0.6 : 1,
              marginInlineEnd: 0,
              userSelect: 'none',
            }}
            onClick={() => {
              if (!scope.disabled) openPicker();
            }}
          >
            {value.ids.length
              ? scope.disabled
                ? translate('ui.selected_item', value.ids.length)
                : translate(
                    'ui.selected_item_click_to_change',
                    value.ids.length,
                  )
              : translate('ui.click_to_check', scope.label)}
          </Tag>
        )}
      </Flex>
      <Modal
        open={open}
        title={translate('ui.select_the_authorized_person', scope.label)}
        width={520}
        okText={translate('ui.ok_2')}
        cancelText={translate('ui.cancel_2')}
        destroyOnHidden
        onCancel={() => setOpen(false)}
        onOk={() => {
          onChange?.({
            mode: draftIds.length ? 'selected' : 'off',
            ids: draftIds,
          });
          setOpen(false);
        }}
      >
        <Flex vertical gap={SPACING.sm}>
          {scope.unavailable && (
            <Alert
              type="warning"
              showIcon
              message={translate(
                'ui.part_the_choice_of_all_can_still_be',
                scope.label,
              )}
            />
          )}
          <Input
            allowClear
            placeholder={translate('ui.search_4', scope.label)}
            value={keyword}
            onChange={(event) => setKeyword(event.target.value)}
          />
          <Flex justify="space-between" align="center">
            <Typography.Text type="secondary">
              {translate('ui.selected')}
              {draftIds.length} / {options.length}
              {translate('ui.item')}
            </Typography.Text>
            <Flex gap={SPACING.xs}>
              <Button
                type="link"
                size="small"
                disabled={!filteredOptions.length}
                onClick={() =>
                  setDraftIds((current) => [
                    ...new Set([
                      ...current,
                      ...filteredOptions.map((item) => item.id),
                    ]),
                  ])
                }
              >
                {translate('ui.select_all')}
              </Button>
              <Button
                type="link"
                size="small"
                disabled={!draftIds.length}
                onClick={() => setDraftIds([])}
              >
                {translate('ui.clear_3')}
              </Button>
            </Flex>
          </Flex>
          <div
            style={{
              maxHeight: 'min(52dvh, 380px)',
              overflowY: 'auto',
              border: '1px solid var(--ant-color-border-secondary)',
              borderRadius: 8,
            }}
          >
            {filteredOptions.length === 0 ? (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={translate(
                  'ui.no_choice_at_this_time',
                  scope.label,
                )}
                style={{ marginBlock: SPACING.lg }}
              />
            ) : (
              filteredOptions.map((item, idx) => {
                const checked = draftSet.has(item.id);
                return (
                  <Flex
                    key={item.id}
                    align="center"
                    gap={SPACING.sm}
                    onClick={() => toggleItem(item.id)}
                    style={{
                      padding: '10px 12px',
                      cursor: 'pointer',
                      borderBottom:
                        idx === filteredOptions.length - 1
                          ? 'none'
                          : '1px solid var(--ant-color-border-secondary)',
                    }}
                  >
                    <Checkbox
                      checked={checked}
                      onClick={(event) => event.stopPropagation()}
                      onChange={() => toggleItem(item.id)}
                    />
                    <Typography.Text ellipsis>{item.label}</Typography.Text>
                  </Flex>
                );
              })
            )}
          </div>
        </Flex>
      </Modal>
    </>
  );
}
