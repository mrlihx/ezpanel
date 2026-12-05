import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useState } from 'react';
import { Link } from 'react-router-dom';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Empty,
  Form,
  Input,
  Modal,
  Select,
  Skeleton,
  Space,
  Switch,
  Tabs,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { FolderOpen, Plus, RotateCw, Search } from 'lucide-react';
import ContentSizedTable from '../../components/ContentSizedTable';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import FilePicker from '../file/FilePicker';
import { formatTime } from '../../utils/format';
import {
  deleteHardeningRule,
  hardening,
  hardeningRuleAction,
  saveHardeningRule,
  scanHardening,
  setHardeningEnabled,
  type HardeningCategory,
  type HardeningEvent,
  type HardeningMode,
  type HardeningRule,
  type HardeningRuleInput,
  type HardeningState,
} from '../../api/hardening';
import './hardening.css';

const categories: Record<HardeningCategory, string> = {
  service: translate('ui.services_and_start_up'),
  environment: translate('ui.environment_and_login_configuration'),
  account: translate('ui.users_and_permissions'),
  critical: translate('ui.key_files_and_directories'),
  schedule: translate('ui.scheduled_tasks'),
};
const modes: Record<HardeningMode, string> = {
  monitor: translate('ui.monitoring'),
  immutable: translate('ui.ban_changes'),
  append: translate('ui.only_add'),
};
const states: Record<
  HardeningRule['status'],
  { label: string; status: 'default' | 'success' | 'warning' | 'error' }
> = {
  off: { label: translate('ui.the_total_switch_is_off'), status: 'default' },
  disabled: { label: translate('ui.rules_are_disabled'), status: 'default' },
  monitoring: { label: translate('ui.monitoring_2'), status: 'success' },
  protected: { label: translate('ui.protected_2'), status: 'success' },
  changed: { label: translate('ui.change_detected'), status: 'warning' },
  missing: { label: translate('ui.path_does_not_exist'), status: 'warning' },
  unsupported: {
    label: translate('ui.do_not_support_protection'),
    status: 'warning',
  },
  error: { label: translate('ui.implementation_failed'), status: 'error' },
  paused: { label: translate('ui.temporary_suspension'), status: 'default' },
};
const actionNames: Record<string, string> = {
  enable: translate('ui.open_for_reinforcement'),
  disable: translate('ui.close_and_reinforce'),
  create: translate('ui.add_rules'),
  save: translate('ui.save_rules'),
  check: translate('ui.checked_and_found_anomalies'),
  update: translate('ui.modification_of_rules'),
  delete: translate('ui.remove_rules'),
  baseline: translate('ui.update_of_baseline'),
  pause: translate('ui.pause_protection'),
  resume: translate('ui.restoring_protection'),
  scan: translate('ui.execute_inspections'),
  changed: translate('ui.change_detected'),
  error: translate('ui.implementation_failed'),
  protect: translate('ui.protection_2'),
  restore: translate('ui.unprotected'),
};
const queryKey = ['security-hardening'];

export default function Hardening() {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const query = useQuery({
    queryKey,
    queryFn: hardening,
    refetchInterval: 30000,
  });
  const mutation = useMutation({
    mutationFn: (operation: () => Promise<HardeningState>) => operation(),
    onSuccess: (data) => client.setQueryData(queryKey, data),
    onError: () => void query.refetch(),
  });
  const [tab, setTab] = useState('overview');
  const [category, setCategory] = useState<HardeningCategory | 'all'>('all');
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const [picking, setPicking] = useState(false);
  const [editing, setEditing] = useState<HardeningRule | 'new'>();
  const [pausing, setPausing] = useState<HardeningRule>();
  const [minutes, setMinutes] = useState(15);
  const [form] = Form.useForm<HardeningRuleInput>();
  const mode = Form.useWatch('mode', form) ?? 'monitor';
  const state = query.data;
  const working = mutation.isPending;
  const rules = state?.rules ?? [];
  const issues = rules.filter((row) =>
    ['changed', 'missing', 'unsupported', 'error'].includes(row.status),
  );
  const displayed = rules.filter(
    (row) =>
      (category === 'all' || row.category === category) &&
      `${row.path} ${row.remark}`.toLowerCase().includes(keyword.toLowerCase()),
  );
  const perform = async (
    operation: () => Promise<HardeningState>,
    text: string,
  ) => {
    await mutation.mutateAsync(operation);
    message.success(text);
  };
  const openEditor = (row: HardeningRule | 'new') => {
    setEditing(row);
    form.resetFields();
    form.setFieldsValue(
      row === 'new'
        ? {
            path: '',
            category: category === 'all' ? 'critical' : category,
            mode: 'monitor',
            enabled: true,
            recursive: false,
            permission: '',
            remark: '',
            exclusions: '',
          }
        : row,
    );
  };
  const save = async () => {
    const fields = await form.validateFields();
    const input = {
      ...fields,
      path: fields.path.trim(),
      permission: fields.permission?.trim() ?? '',
      remark: fields.remark?.trim() ?? '',
      exclusions: fields.exclusions?.trim() ?? '',
      recursive: fields.mode === 'monitor' && fields.recursive,
    };
    const submit = async () => {
      await perform(
        () =>
          saveHardeningRule(input, editing === 'new' ? undefined : editing?.id),
        state?.enabled
          ? translate('ui.rules_saved')
          : translate('ui.rules_are_saved_effective_when_the_switch_is'),
      );
      if (editing === 'new') {
        setPage(1);
        setKeyword('');
        setCategory('all');
      }
      setEditing(undefined);
    };
    if (input.enabled && input.mode !== 'monitor') {
      modal.confirm({
        title: translate('ui.setup_for_this_object', modes[input.mode]),
        content: (
          <Space direction="vertical">
            <Typography.Text className="hardening-path">
              {input.path}
            </Typography.Text>
            <Typography.Text>
              {translate(
                'ui.this_protection_affects_the_editing_deletion_and_software',
              )}
            </Typography.Text>
          </Space>
        ),
        onOk: submit,
      });
    } else await submit();
  };
  const updateRule = (
    row: HardeningRule,
    changes: Partial<Pick<HardeningRuleInput, 'mode' | 'enabled'>>,
  ) => {
    const input: HardeningRuleInput = {
      path: row.path,
      category: row.category,
      mode: row.mode,
      enabled: row.enabled,
      recursive: row.recursive,
      permission: row.permission,
      remark: row.remark,
      exclusions: row.exclusions ?? '',
      ...changes,
    };
    if (input.mode !== 'monitor') input.recursive = false;
    const submit = () =>
      perform(
        () => saveHardeningRule(input, row.id),
        changes.mode
          ? translate('ui.protection_mode_updated')
          : input.enabled
            ? translate('ui.rules_enabled')
            : translate('ui.rules_are_disabled'),
      );
    if (input.enabled && input.mode !== 'monitor' && state?.enabled)
      modal.confirm({
        title: translate('ui.enable_protection', modes[input.mode]),
        content: translate('ui.the_writing_operation_of_the_file_or_directory'),
        onOk: submit,
      });
    else void submit();
  };
  const columns = [
    {
      title: translate('ui.protected_path'),
      key: 'path',
      render: (_: unknown, row: HardeningRule) => (
        <>
          <Typography.Text className="hardening-path" copyable>
            {row.path}
          </Typography.Text>
          <Typography.Text type="secondary" className="hardening-table-detail">
            {categories[row.category]}
            {row.recursive ? translate('ui.include_subdirectories') : ''}
            {row.exclusions
              ? translate('ui.rules_for_exclusions_are_in_place')
              : ''}
            {row.remark ? ` · ${row.remark}` : ''}
          </Typography.Text>
        </>
      ),
    },
    {
      title: translate('ui.mode'),
      dataIndex: 'mode',
      render: (_: HardeningMode, row: HardeningRule) => (
        <Select
          aria-label={translate('ui.protection_mode', row.path)}
          value={row.mode}
          disabled={working}
          className="hardening-mode-select"
          options={Object.entries(modes).map(([value, label]) => ({
            value,
            label,
            disabled:
              (value !== 'monitor' && !state?.supported) ||
              (value === 'append' && !!row.directory),
          }))}
          onChange={(mode: HardeningMode) => updateRule(row, { mode })}
        />
      ),
    },
    {
      title: translate('ui.permissions_2'),
      key: 'permission',
      render: (_: unknown, row: HardeningRule) => (
        <>
          <span>{row.current?.permission ?? '—'}</span>
          {row.permission && (
            <Typography.Text
              type="secondary"
              className="hardening-table-detail"
            >
              {translate('ui.expectations')}
              {row.permission}
            </Typography.Text>
          )}
        </>
      ),
    },
    {
      title: translate('ui.status_2'),
      key: 'status',
      render: (_: unknown, row: HardeningRule) => (
        <>
          <Badge
            status={states[row.status].status}
            text={states[row.status].label}
          />
          {row.message && (
            <Typography.Text
              type="secondary"
              className="hardening-table-detail"
            >
              {row.message}
            </Typography.Text>
          )}
          {row.pausedUntil && (
            <Typography.Text
              type="secondary"
              className="hardening-table-detail"
            >
              {formatTime(row.pausedUntil)}
              {translate('ui.restore')}
            </Typography.Text>
          )}
        </>
      ),
    },
    {
      title: translate('ui.rule_switches_2'),
      key: 'enabled',
      render: (_: unknown, row: HardeningRule) => (
        <Switch
          size="small"
          aria-label={translate('ui.rule_switches', row.path)}
          checked={row.enabled}
          disabled={working}
          onChange={(enabled) => updateRule(row, { enabled })}
        />
      ),
    },
    {
      title: translate('ui.actions_2'),
      key: 'actions',
      render: (_: unknown, row: HardeningRule) => (
        <Space size={12} wrap>
          <Button
            type="link"
            size="small"
            disabled={working}
            onClick={() => openEditor(row)}
          >
            {translate('ui.edit_3')}
          </Button>
          <Button
            type="link"
            size="small"
            disabled={working || !row.current}
            onClick={() =>
              modal.confirm({
                title: translate(
                  'ui.sets_the_current_state_as_a_credible_baseline',
                ),
                content: translate(
                  'ui.this_is_confirmed_as_a_legal_change_and',
                ),
                onOk: () =>
                  perform(
                    () => hardeningRuleAction(row.id, 'baseline'),
                    t('ui.trusted_baseline_updated'),
                  ),
              })
            }
          >
            {translate('ui.update_of_baseline')}
          </Button>
          {row.enabled &&
            state?.enabled &&
            (row.pausedUntil ? (
              <Button
                type="link"
                size="small"
                disabled={working}
                onClick={() =>
                  void perform(
                    () => hardeningRuleAction(row.id, 'resume'),
                    t('ui.rule_restored'),
                  )
                }
              >
                {translate('ui.restore_2')}
              </Button>
            ) : (
              <Button
                type="link"
                size="small"
                disabled={working}
                onClick={() => {
                  setMinutes(15);
                  setPausing(row);
                }}
              >
                {translate('ui.temporary_suspension')}
              </Button>
            ))}
          <Button
            type="link"
            size="small"
            danger
            disabled={working}
            onClick={() =>
              modal.confirm({
                title: translate('ui.remove_this_protection'),
                content: translate(
                  'ui.removes_only_the_rules_and_removes_the_file',
                ),
                okButtonProps: { danger: true },
                onOk: () =>
                  perform(
                    () => deleteHardeningRule(row.id),
                    t('ui.rule_removed'),
                  ),
              })
            }
          >
            {translate('ui.remove')}
          </Button>
        </Space>
      ),
    },
  ];
  const eventsColumns = [
    {
      title: translate('ui.time_2'),
      dataIndex: 'time',
      render: (value: string) => formatTime(value),
    },
    {
      title: translate('ui.events'),
      dataIndex: 'action',
      render: (value: string) => actionNames[value] ?? value,
    },
    {
      title: translate('ui.object'),
      dataIndex: 'path',
      render: (value: string) => (
        <span className="hardening-path">
          {value || translate('ui.system_hardening')}
        </span>
      ),
    },
    { title: translate('ui.details_2'), dataIndex: 'message' },
  ];
  return (
    <Card className="hardening-page">
      {query.error && (
        <Alert
          type="error"
          message={query.error.message}
          action={
            <Button onClick={() => void query.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <div className="hardening-switch-row">
        <div className="hardening-switch-copy">
          <div className="hardening-switch-title">
            <Typography.Text strong>
              {translate('ui.system_hardening')}
            </Typography.Text>
            <Badge
              status={state?.enabled ? 'success' : 'default'}
              text={
                state?.enabled
                  ? translate('ui.enabled_3')
                  : translate('ui.closed')
              }
            />
          </div>
          <Typography.Text type="secondary">
            {state?.enabled
              ? translate(
                  'ui.enabled_rules_protect_files_and_run_checks_every',
                  state.intervalSeconds,
                )
              : translate(
                  'ui.general_switches_are_closed_without_file_protection_without',
                )}
          </Typography.Text>
        </div>
        <Switch
          aria-label={translate('ui.system_strengthening_master_switch')}
          checked={state?.enabled ?? false}
          disabled={!state || working}
          loading={working}
          onChange={(enabled) =>
            modal.confirm({
              title: enabled
                ? translate('ui.enable_system_hardening')
                : translate('ui.disable_system_hardening'),
              content: enabled
                ? translate(
                    'ui.enables_open_rules_and_time_checks_prohibition_of',
                  )
                : translate(
                    'ui.time_monitoring_will_be_discontinued_and_the_added',
                  ),
              onOk: () =>
                perform(
                  () => setHardeningEnabled(enabled),
                  enabled
                    ? t('ui.system_hardening_enabled')
                    : t('ui.system_hardening_disabled'),
                ),
            })
          }
        />
      </div>
      {state?.notice && (
        <Alert
          type="info"
          message={state.notice}
          style={{ marginBottom: 16 }}
        />
      )}
      {query.isPending ? (
        <Skeleton active />
      ) : (
        state && (
          <Tabs
            activeKey={tab}
            onChange={setTab}
            items={[
              {
                key: 'overview',
                label: translate('ui.overview_2'),
                children: (
                  <>
                    <div className="hardening-summary">
                      <span>
                        <strong>{rules.length}</strong>
                        {translate('ui.rule')}
                      </span>
                      <span>
                        <strong>
                          {
                            rules.filter((row) => row.status === 'protected')
                              .length
                          }
                        </strong>
                        {translate('ui.subject_protected')}
                      </span>
                      <span>
                        <strong>
                          {
                            rules.filter((row) => row.status === 'monitoring')
                              .length
                          }
                        </strong>
                        {translate('ui.under_monitoring')}
                      </span>
                      <span>
                        <strong>{issues.length}</strong>
                        {translate('ui.items_to_be_processed')}
                      </span>
                      <Typography.Text type="secondary">
                        {translate('ui.recent_inspections')}
                        {state.checkedAt
                          ? formatTime(state.checkedAt)
                          : translate('ui.not_yet_checked')}
                      </Typography.Text>
                    </div>
                    <div className="hardening-section-heading">
                      <Typography.Text strong>
                        {translate('ui.pending_items')}
                      </Typography.Text>
                      <Button
                        icon={<RotateCw size={14} />}
                        loading={working}
                        onClick={() =>
                          void perform(scanHardening, t('ui.check_completed'))
                        }
                      >
                        {translate('ui.check_immediately')}
                      </Button>
                    </div>
                    <Typography.Paragraph type="secondary">
                      {translate(
                        'ui.when_the_general_switch_is_closed_manual_checks',
                      )}
                    </Typography.Paragraph>
                    {issues.length ? (
                      <ContentSizedTable<HardeningRule>
                        rowKey="id"
                        fillColumn="path"
                        dataSource={issues}
                        columns={columns.filter((column) =>
                          ['path', 'status'].includes(column.key ?? ''),
                        )}
                        pagination={{ pageSize: 5, hideOnSinglePage: true }}
                      />
                    ) : (
                      <Empty
                        image={Empty.PRESENTED_IMAGE_SIMPLE}
                        description={
                          state.checkedAt
                            ? translate(
                                'ui.no_items_pending_at_the_latest_inspection',
                              )
                            : translate(
                                'ui.not_checked_yet_click_check_now_to_see',
                              )
                        }
                      />
                    )}
                    <div className="hardening-overview-notes">
                      <Typography.Paragraph type="secondary">
                        {translate(
                          'ui.monitoring_is_used_to_detect_changes_in_content',
                        )}
                      </Typography.Paragraph>
                      <Typography.Paragraph type="secondary">
                        {translate(
                          'ui.event_log_shows_this_function_check_and_results',
                        )}{' '}
                        <Link to="/tools/audit">
                          {translate('ui.command_auditing')}
                        </Link>
                        {translate('ui.configure_auditd')}
                      </Typography.Paragraph>
                      <Typography.Paragraph>
                        {translate(
                          'ui.this_machine_restores_command_executs_the_panel_after',
                        )}
                      </Typography.Paragraph>
                      <Typography.Paragraph code copyable>
                        {state.recoveryCommand ??
                          'ezpanel hardening-recover --install-dir /opt/ezpanel'}
                      </Typography.Paragraph>
                    </div>
                  </>
                ),
              },
              {
                key: 'rules',
                label: translate('ui.rules_of_protection'),
                children: (
                  <>
                    <div className="hardening-toolbar">
                      <Button
                        type="primary"
                        icon={<Plus size={14} />}
                        onClick={() => openEditor('new')}
                        disabled={working}
                      >
                        {translate('ui.add_rules')}
                      </Button>
                      <Select
                        aria-label={translate('ui.rule_classification')}
                        value={category}
                        onChange={(value) => {
                          setCategory(value);
                          setPage(1);
                        }}
                        options={[
                          {
                            value: 'all',
                            label: translate('ui.all_categories'),
                          },
                          ...Object.entries(categories).map(
                            ([value, label]) => ({ value, label }),
                          ),
                        ]}
                      />
                      <Input
                        aria-label={translate('ui.search_and_protection_rules')}
                        placeholder={translate('ui.search_path_or_comment')}
                        prefix={<Search size={14} />}
                        value={keyword}
                        allowClear
                        onChange={(event) => {
                          setKeyword(event.target.value);
                          setPage(1);
                        }}
                      />
                    </div>
                    {!state.enabled && (
                      <Typography.Paragraph type="secondary">
                        {translate(
                          'ui.the_total_switch_has_been_closed_and_the',
                        )}
                      </Typography.Paragraph>
                    )}
                    <ContentSizedTable<HardeningRule>
                      rowKey="id"
                      className="security-data-table"
                      fillColumn="path"
                      dataSource={displayed}
                      columns={columns}
                      pagination={{
                        current: page,
                        onChange: setPage,
                        pageSize: 15,
                        hideOnSinglePage: true,
                      }}
                      locale={{
                        emptyText: translate(
                          'ui.there_are_no_matching_rules_for_protection',
                        ),
                      }}
                    />
                  </>
                ),
              },
              {
                key: 'events',
                label: translate('ui.event_log'),
                children: (
                  <>
                    <div className="hardening-section-heading">
                      <Typography.Text type="secondary">
                        {translate(
                          'ui.keeps_the_most_recent_500_check_and_run',
                        )}
                      </Typography.Text>
                      <Button
                        icon={<RotateCw size={14} />}
                        loading={query.isFetching}
                        onClick={() => void query.refetch()}
                      >
                        {translate('ui.refresh_2')}
                      </Button>
                    </div>
                    <ContentSizedTable<HardeningEvent>
                      rowKey="id"
                      fillColumn="message"
                      dataSource={state.events}
                      columns={eventsColumns}
                      pagination={{ pageSize: 15, hideOnSinglePage: true }}
                      locale={{
                        emptyText: translate(
                          'ui.there_are_no_hardening_incidents',
                        ),
                      }}
                    />
                  </>
                ),
              },
            ]}
          />
        )
      )}
      <Modal
        open={!!editing}
        title={
          editing === 'new'
            ? translate('ui.add_protection_rules')
            : translate('ui.edit_protection_rules')
        }
        width={640}
        onCancel={() => setEditing(undefined)}
        onOk={() => void save()}
        confirmLoading={working}
        destroyOnHidden
      >
        <ApplicationSettingsForm
          form={form}
          className="hardening-rule-form"
          preserve={false}
        >
          <Form.Item
            name="path"
            label={translate('ui.protect_path')}
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.please_enter_a_full_path'),
              },
              {
                pattern: /^\//,
                message: translate(
                  'ui.please_enter_an_absolute_path_starting_with',
                ),
              },
            ]}
          >
            <Input
              readOnly
              placeholder={translate('ui.select_file_or_directory')}
              onClick={() => setPicking(true)}
              suffix={
                <Button
                  type="text"
                  size="small"
                  icon={<FolderOpen size={16} />}
                  aria-label={translate(
                    'ui.select_a_file_or_directory_to_protect',
                  )}
                  onClick={() => setPicking(true)}
                />
              }
            />
          </Form.Item>
          <Form.Item
            name="category"
            label={translate('ui.classification')}
            rules={[{ required: true }]}
          >
            <Select
              options={Object.entries(categories).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item
            name="mode"
            label={translate('ui.protection_mode_2')}
            rules={[{ required: true }]}
          >
            <Select
              options={Object.entries(modes).map(([value, label]) => ({
                value,
                label,
                disabled: value !== 'monitor' && !state?.supported,
              }))}
            />
          </Form.Item>
          {mode === 'monitor' ? (
            <Form.Item
              name="recursive"
              label={translate('ui.include_subdirectories_2')}
              valuePropName="checked"
              extra={translate(
                'ui.the_directory_defaults_to_check_the_name_and',
              )}
            >
              <Switch />
            </Form.Item>
          ) : (
            <Alert
              type="warning"
              message={
                mode === 'immutable'
                  ? translate(
                      'ui.supports_files_and_directories_paths_that_are_not',
                    )
                  : translate(
                      'ui.only_one_normal_file_is_supported_only_additions',
                    )
              }
            />
          )}
          {!state?.supported && (
            <Typography.Paragraph type="secondary">
              {translate(
                'ui.this_system_supports_monitoring_only_file_attribute_protection',
              )}
            </Typography.Paragraph>
          )}
          <Form.Item
            name="exclusions"
            label={translate('ui.exclusion_rules')}
            extra={translate('ui.directory_rules_are_available_one_in_one_row')}
          >
            <Input.TextArea
              rows={4}
              placeholder={'uploads/**\ncache/**\n*.log'}
              spellCheck={false}
            />
          </Form.Item>
          {mode === 'immutable' && state?.directoryNotice && (
            <Typography.Paragraph type="secondary">
              {state.directoryNotice}
            </Typography.Paragraph>
          )}
          <Form.Item
            name="permission"
            label={translate('ui.desired_permission')}
            extra={translate(
              'ui.optional_check_only_without_modifying_document_privileges_e',
            )}
            rules={[
              {
                pattern: /^[0-7]{3,4}$/,
                message: translate('ui.enter_3_or_4_bit_octal_permissions'),
              },
            ]}
          >
            <Input
              placeholder={translate(
                'ui.leave_space_for_access_to_credible_baselines',
              )}
              maxLength={4}
            />
          </Form.Item>
          <Form.Item name="remark" label={translate('ui.notes')}>
            <Input maxLength={200} />
          </Form.Item>
          <Form.Item
            name="enabled"
            label={translate('ui.enable_this_rule')}
            valuePropName="checked"
            extra={
              state?.enabled
                ? translate('ui.after_saving_enters_into_force_in_the_selected')
                : translate('ui.the_total_switch_is_currently_closed_and_is')
            }
          >
            <Switch />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>
      {picking && (
        <FilePicker
          title={translate('ui.select_a_file_or_directory_to_protect')}
          allowDirectories
          initialPath={
            form.getFieldValue('path')?.replace(/\/[^/]+\/?$/, '') || '/'
          }
          onSelect={(path) => {
            form.setFieldValue('path', path);
            setPicking(false);
          }}
          onClose={() => setPicking(false)}
        />
      )}
      <Modal
        open={!!pausing}
        title={translate('ui.temporary_suspension_rules')}
        onCancel={() => setPausing(undefined)}
        confirmLoading={working}
        onOk={async () => {
          if (!pausing) return;
          await perform(
            () => hardeningRuleAction(pausing.id, 'pause', minutes),
            t('ui.rule_temporarily_paused'),
          );
          setPausing(undefined);
        }}
        destroyOnHidden
      >
        <Typography.Paragraph className="hardening-path">
          {pausing?.path}
        </Typography.Paragraph>
        <Typography.Paragraph type="secondary">
          {translate(
            'ui.discharge_of_the_additional_document_protection_of_this',
          )}
        </Typography.Paragraph>
        <Select
          aria-label={translate('ui.timeout')}
          style={{ width: '100%' }}
          value={minutes}
          onChange={setMinutes}
          options={[5, 15, 30, 60].map((value) => ({
            value,
            label: translate('ui.min_2', value),
          }))}
        />
      </Modal>
    </Card>
  );
}
