import { t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import LogPathLink from '../../components/LogPathLink';
import LogText from '../../components/LogText';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Descriptions,
  Empty,
  Form,
  Grid,
  Input,
  InputNumber,
  Modal,
  Popover,
  Select,
  Skeleton,
  Space,
  Switch,
  Tabs,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  applicationSettings,
  saveApplicationSettings,
  type Application,
} from '../../api/software';
import {
  nginxErrorLog,
  nginxGuard,
  nginxLoad,
  nginxPerformance,
  saveNginxGuard,
  saveNginxPerformance,
  type NginxPerformanceValues,
} from '../../api/nginx';
import { appSettingsModalStyles } from './ApplicationSettings';
import { MONO_FONT, SPACING, TERMINAL_COLORS } from '../../styles/tokens';

const CodeEditor = lazy(() => import('../../components/CodeEditor'));
const performanceFields = [
  {
    name: 'worker_processes',
    label: translate('ui.work_process'),
    hint: translate('ui.auto_or_1_1024'),
  },
  {
    name: 'worker_connections',
    label: translate('ui.single_process_connection_ceiling'),
    hint: translate('ui.1_10_485_76_subject_to_the_upper'),
  },
  {
    name: 'keepalive_timeout',
    label: translate('ui.long_connection_timed_out'),
    hint: translate('ui.if_65_or_65s_0_close_long_connections'),
  },
  {
    name: 'client_max_body_size',
    label: translate('ui.maximum_size_of_request'),
    hint: translate('ui.e_g_1m_100m_no_units_as_bytes'),
  },
  {
    name: 'gzip',
    label: translate('ui.gzip_compression'),
    hint: translate('ui.gzip_command_for_http_block'),
  },
  {
    name: 'sendfile',
    label: 'Sendfile',
    hint: translate('ui.sendfile_command_for_http_block'),
  },
] as const;

export default function NginxSettings({
  app,
  busy,
  control,
  uninstall,
  onClose,
}: {
  app: Application;
  busy: boolean;
  control: (action: 'start' | 'stop' | 'restart' | 'reload') => void;
  uninstall: () => void;
  onClose: () => void;
}) {
  const { message, modal } = App.useApp();
  const screens = Grid.useBreakpoint();
  const client = useQueryClient();
  const [tab, setTab] = useState('service');
  const [draft, setDraft] = useState<string>();
  const [performanceDirty, setPerformanceDirty] = useState(false);
  const [performanceReload, setPerformanceReload] = useState(0);
  const [guardOpen, setGuardOpen] = useState(false);
  const config = useQuery({
    queryKey: ['app-settings', 'nginx'],
    queryFn: () => applicationSettings('nginx'),
    enabled: tab === 'config' && app.manageable,
  });
  const guard = useQuery({
    queryKey: ['nginx-guard'],
    queryFn: nginxGuard,
    enabled: tab === 'service' && app.manageable,
  });
  const load = useQuery({
    queryKey: ['nginx-load'],
    queryFn: nginxLoad,
    enabled: tab === 'load' && app.manageable,
    refetchInterval: tab === 'load' ? 5000 : false,
  });
  const performance = useQuery({
    queryKey: ['nginx-performance'],
    queryFn: nginxPerformance,
    enabled: tab === 'performance' && app.manageable,
  });
  const logs = useQuery({
    queryKey: ['nginx-error-log'],
    queryFn: nginxErrorLog,
    enabled: tab === 'logs' && app.manageable,
  });
  const dirty = draft !== undefined && draft !== config.data?.content;
  const saveConfig = useMutation({
    mutationFn: () =>
      saveApplicationSettings('nginx', draft!, config.data!.revision),
    onSuccess: async () => {
      setDraft(undefined);
      await client.invalidateQueries({ queryKey: ['app-settings', 'nginx'] });
      await client.invalidateQueries({ queryKey: ['nginx-performance'] });
      message.success(
        translate(
          'ui.configuration_saved_and_checked_for_pass_effective_after',
        ),
      );
    },
  });
  const saveGuard = useMutation({
    mutationFn: (values: { enabled: boolean; restartSeconds: number }) =>
      saveNginxGuard(values.enabled, values.restartSeconds),
    onSuccess: async () => {
      await guard.refetch();
      setGuardOpen(false);
      message.success(translate('ui.process_daemon_settings_saved'));
    },
  });
  const savePerformance = useMutation({
    mutationFn: (values: NginxPerformanceValues) =>
      saveNginxPerformance(values, performance.data!.revision),
    onSuccess: async () => {
      setPerformanceDirty(false);
      await performance.refetch();
      await client.invalidateQueries({ queryKey: ['app-settings', 'nginx'] });
      message.success(
        translate(
          'ui.performance_configuration_saved_and_checked_for_pass_effective',
        ),
      );
    },
  });
  const saving = saveConfig.isPending || savePerformance.isPending;
  const close = () => {
    if (saving || saveGuard.isPending) return;
    if (dirty || performanceDirty)
      modal.confirm({
        title: translate('ui.discard_unsaved_settings'),
        onOk: onClose,
      });
    else onClose();
  };
  const stack = { width: '100%' };
  const logStyle = {
    height: 'max(360px, calc(72dvh - 175px))',
    overflow: 'auto',
    whiteSpace: 'pre-wrap' as const,
    overflowWrap: 'anywhere' as const,
    background: TERMINAL_COLORS.background,
    color: TERMINAL_COLORS.foreground,
    padding: SPACING.md,
    borderRadius: 14,
    fontFamily: MONO_FONT,
  };
  return (
    <Modal
      open
      centered
      title={translate('ui.nginx_settings')}
      width={1040}
      styles={appSettingsModalStyles}
      onCancel={close}
      footer={null}
      destroyOnHidden
      maskClosable={false}
    >
      <Tabs
        className="app-settings-tabs"
        tabPosition={screens.md ? 'left' : 'top'}
        activeKey={tab}
        onChange={setTab}
        items={[
          {
            key: 'service',
            label: translate('ui.services_2'),
            children: (
              <div className="app-settings-stack">
                <div className="app-settings-section">
                  <div className="app-settings-section-title">
                    {translate('ui.basic_information')}
                  </div>
                  <Descriptions
                    size="small"
                    column={{ xs: 1, sm: 2 }}
                    items={[
                      {
                        key: 'state',
                        label: translate('ui.service_status'),
                        children: (
                          <Badge
                            status={app.running ? 'success' : 'default'}
                            text={
                              app.running
                                ? translate('ui.running_2')
                                : translate('ui.stopped')
                            }
                          />
                        ),
                      },
                      {
                        key: 'version',
                        label: translate('ui.current_version'),
                        children: app.version ?? translate('ui.not_recognized'),
                      },
                      {
                        key: 'source',
                        label: translate('ui.install_source'),
                        children: app.pkgManagerLabel || app.pkgManager,
                      },
                    ]}
                  />
                </div>
                {app.reason && (
                  <Alert type="info" showIcon message={app.reason} />
                )}
                <div className="app-settings-section">
                  <div className="app-settings-section-title">
                    {translate('ui.service_control')}
                  </div>
                  <Space wrap>
                    {!app.running && (
                      <Button
                        type="primary"
                        disabled={busy || !app.manageable}
                        onClick={() => control('start')}
                      >
                        {translate('ui.start')}
                      </Button>
                    )}
                    {!!app.running && (
                      <Button
                        disabled={busy || !app.manageable}
                        onClick={() => control('stop')}
                      >
                        {translate('ui.stop')}
                      </Button>
                    )}
                    <Button
                      disabled={busy || !app.manageable}
                      onClick={() => control('restart')}
                    >
                      {translate('ui.restart')}
                    </Button>
                    <Button
                      disabled={busy || !app.manageable || !app.running}
                      onClick={() => control('reload')}
                    >
                      {translate('ui.reload_configuration')}
                    </Button>
                  </Space>
                  <Typography.Text type="secondary">
                    {translate(
                      'ui.reloads_check_the_configuration_first_and_then_smooth',
                    )}
                  </Typography.Text>
                </div>
                <div className="app-settings-section">
                  {guard.error ? (
                    <Alert
                      type="error"
                      message={guard.error.message}
                      action={
                        <Button
                          size="small"
                          onClick={() => void guard.refetch()}
                        >
                          {translate('ui.retry')}
                        </Button>
                      }
                    />
                  ) : (
                    <div className="app-settings-row">
                      <div className="app-settings-row-info">
                        <span className="app-settings-row-title">
                          {translate('ui.process_guardian')}
                        </span>
                        <Typography.Text type="secondary">
                          {translate(
                            'ui.automatically_pulls_up_the_service_through_systemd_after',
                          )}
                          {guard.data &&
                            translate(
                              'ui.current_strategy_interest',
                              guard.data.policy,
                              guard.data.delay,
                            )}
                        </Typography.Text>
                      </div>
                      <Space size={SPACING.sm}>
                        <Switch
                          checked={guard.data?.enabled ?? false}
                          loading={guard.isFetching || saveGuard.isPending}
                          disabled={busy || !app.manageable || !guard.data}
                          checkedChildren={translate('ui.open_2')}
                          unCheckedChildren={translate('ui.close_2')}
                          onChange={(enabled) =>
                            saveGuard.mutate({
                              enabled,
                              restartSeconds: guard.data!.restartSeconds,
                            })
                          }
                        />
                        <Popover
                          title={translate('ui.process_daemon_settings')}
                          trigger="click"
                          open={guardOpen}
                          onOpenChange={setGuardOpen}
                          content={
                            <ApplicationSettingsForm
                              key={`${guard.data?.enabled}-${guard.data?.delay}`}
                              initialValues={{
                                restartSeconds: guard.data?.restartSeconds ?? 5,
                              }}
                              onFinish={(values: { restartSeconds: number }) =>
                                saveGuard.mutate({
                                  enabled: guard.data!.enabled,
                                  restartSeconds: values.restartSeconds,
                                })
                              }
                            >
                              <Form.Item
                                name="restartSeconds"
                                label={translate('ui.restart_interval')}
                                rules={[
                                  {
                                    required: true,
                                    message: translate(
                                      'ui.please_enter_a_restart_interval',
                                    ),
                                  },
                                ]}
                              >
                                <InputNumber
                                  min={1}
                                  max={300}
                                  precision={0}
                                  addonAfter={translate('ui.sec_3')}
                                />
                              </Form.Item>
                              <Form.Item className="application-settings-actions">
                                <Button
                                  type="primary"
                                  htmlType="submit"
                                  loading={saveGuard.isPending}
                                  disabled={busy}
                                >
                                  {translate('ui.save_settings')}
                                </Button>
                              </Form.Item>
                            </ApplicationSettingsForm>
                          }
                        >
                          <Button
                            size="small"
                            disabled={
                              busy || !guard.data || saveGuard.isPending
                            }
                          >
                            {translate('ui.interval_settings')}
                          </Button>
                        </Popover>
                      </Space>
                    </div>
                  )}
                </div>
                <div className="app-settings-section app-settings-danger">
                  <div className="app-settings-row">
                    <div className="app-settings-row-info">
                      <span className="app-settings-row-title">
                        {translate('ui.uninstall_nginx')}
                      </span>
                      <Typography.Text type="secondary">
                        {translate(
                          'ui.the_nginx_service_will_be_stopped_and_removed',
                        )}
                      </Typography.Text>
                    </div>
                    <Button
                      danger
                      disabled={busy || !app.uninstallable}
                      onClick={uninstall}
                    >
                      {translate('ui.uninstall_nginx')}
                    </Button>
                  </div>
                </div>
              </div>
            ),
          },
          {
            key: 'config',
            label: translate('ui.profile'),
            disabled: !app.manageable,
            children: (
              <Space direction="vertical" size={SPACING.md} style={stack}>
                {config.error && (
                  <Alert
                    type="error"
                    message={config.error.message}
                    action={
                      <Button onClick={() => void config.refetch()}>
                        {translate('ui.retry')}
                      </Button>
                    }
                  />
                )}
                {config.isPending ? (
                  <Skeleton active />
                ) : (
                  config.data && (
                    <>
                      <div className="app-settings-toolbar">
                        <Typography.Text code copyable>
                          {config.data.path}
                        </Typography.Text>
                        <Space wrap>
                          <Button
                            disabled={saving || busy}
                            onClick={() => {
                              const refresh = async () => {
                                setDraft(undefined);
                                await config.refetch();
                              };
                              if (dirty)
                                modal.confirm({
                                  title: translate(
                                    'ui.discard_unsaved_changes_and_reload_them',
                                  ),
                                  onOk: refresh,
                                });
                              else void refresh();
                            }}
                          >
                            {translate('ui.reload')}
                          </Button>
                          <Button
                            disabled={busy || saving || !app.running || dirty}
                            onClick={() => control('reload')}
                          >
                            {translate('ui.reload_configuration')}
                          </Button>
                          <Button
                            type="primary"
                            loading={saveConfig.isPending}
                            disabled={
                              !dirty || busy || savePerformance.isPending
                            }
                            onClick={() => saveConfig.mutate()}
                          >
                            {translate('ui.save_configuration')}
                          </Button>
                        </Space>
                      </div>
                      <div className="app-settings-editor-box">
                        <Suspense fallback={<Skeleton active />}>
                          <CodeEditor
                            path={config.data.path}
                            value={draft ?? config.data.content}
                            onChange={setDraft}
                          />
                        </Suspense>
                      </div>
                      <Typography.Text type="secondary">
                        {translate(
                          'ui.saves_the_backup_while_executing_nginx_t_and',
                        )}
                      </Typography.Text>
                    </>
                  )
                )}
              </Space>
            ),
          },
          {
            key: 'load',
            label: translate('ui.load_status'),
            disabled: !app.manageable,
            children: (
              <Space direction="vertical" size={SPACING.lg} style={stack}>
                <Button
                  loading={load.isFetching}
                  onClick={() => void load.refetch()}
                >
                  {translate('ui.refresh_status')}
                </Button>
                {load.error && (
                  <Alert type="error" message={load.error.message} />
                )}
                {load.isPending ? (
                  <Skeleton active />
                ) : (
                  load.data && (
                    <>
                      <Descriptions
                        column={screens.md ? 2 : 1}
                        items={[
                          {
                            key: 'pid',
                            label: translate('ui.main_process_pid'),
                            children: load.data.pid || translate('ui.not_run'),
                          },
                          {
                            key: 'processes',
                            label: translate('ui.number_of_processes'),
                            children: load.data.processes,
                          },
                          {
                            key: 'memory',
                            label: translate('ui.stay_ram'),
                            children:
                              load.data.residentBytes === null
                                ? translate('ui.unknown')
                                : `${(load.data.residentBytes / 1048576).toFixed(1)} MiB`,
                          },
                          {
                            key: 'cpu',
                            label: translate('ui.cumulative_cpu_time'),
                            children:
                              load.data.cpuSeconds === null
                                ? translate('ui.unknown')
                                : translate(
                                    'ui.sec_2',
                                    load.data.cpuSeconds.toFixed(2),
                                  ),
                          },
                          {
                            key: 'connections',
                            label: translate('ui.tcp_established_connection'),
                            children:
                              load.data.connections ?? translate('ui.unknown'),
                          },
                          {
                            key: 'listeners',
                            label: translate('ui.tcp_listening_address'),
                            children:
                              load.data.listeners ?? translate('ui.unknown'),
                          },
                          {
                            key: 'uptime',
                            label: translate('ui.main_process_running_time'),
                            children:
                              load.data.uptimeSeconds === null
                                ? translate('ui.unknown')
                                : translate(
                                    'ui.min_2',
                                    Math.floor(load.data.uptimeSeconds / 60),
                                  ),
                          },
                        ]}
                      />
                      <Typography.Paragraph type="secondary">
                        {load.data.notice}
                        {translate('ui.refresh_every_5_seconds')}
                      </Typography.Paragraph>
                    </>
                  )
                )}
              </Space>
            ),
          },
          {
            key: 'performance',
            label: translate('ui.performance_adjustment'),
            disabled: !app.manageable,
            children: (
              <Space direction="vertical" size={SPACING.lg} style={stack}>
                <Typography.Paragraph type="secondary" style={{ margin: 0 }}>
                  {translate(
                    'ui.adjusts_the_commonly_used_commands_in_the_main',
                  )}
                </Typography.Paragraph>
                {performance.error && (
                  <Alert
                    type="error"
                    message={performance.error.message}
                    action={
                      <Button onClick={() => void performance.refetch()}>
                        {translate('ui.retry')}
                      </Button>
                    }
                  />
                )}
                {performance.isPending ? (
                  <Skeleton active />
                ) : (
                  performance.data && (
                    <ApplicationSettingsForm
                      key={`${performance.data.revision}-${performanceReload}`}

                      initialValues={Object.fromEntries(
                        performanceFields.map(({ name }) => [
                          name,
                          performance.data.values[name] ?? '',
                        ]),
                      )}
                      onValuesChange={() => setPerformanceDirty(true)}
                      onFinish={(values: NginxPerformanceValues) =>
                        savePerformance.mutate(values)
                      }
                    >
                      {performanceFields.map(({ name, label, hint }) => (
                        <Form.Item
                          key={name}
                          name={name}
                          label={label}
                          extra={`${name} · ${hint}`}
                        >
                          {name === 'gzip' || name === 'sendfile' ? (
                            <Select
                              options={[
                                { value: '', label: translate('ui.not_set') },
                                { value: 'on', label: translate('ui.open_2') },
                                {
                                  value: 'off',
                                  label: translate('ui.close_2'),
                                },
                              ]}
                            />
                          ) : (
                            <Input
                              placeholder={translate(
                                'ui.not_set_in_master_configuration',
                              )}
                              maxLength={32}
                            />
                          )}
                        </Form.Item>
                      ))}
                      <Form.Item className="application-settings-actions">
                        <Space wrap>
                          <Button
                            type="primary"
                            htmlType="submit"
                            loading={savePerformance.isPending}
                            disabled={
                              busy || saveConfig.isPending || !performanceDirty
                            }
                          >
                            {translate('ui.save_adjustments')}
                          </Button>
                          <Button
                            disabled={
                              busy || saving || performanceDirty || !app.running
                            }
                            onClick={() => control('reload')}
                          >
                            {translate('ui.reload_configuration')}
                          </Button>
                          <Button
                            disabled={busy || saving}
                            onClick={() => {
                              const refresh = async () => {
                                await performance.refetch();
                                setPerformanceDirty(false);
                                setPerformanceReload((value) => value + 1);
                              };
                              if (performanceDirty)
                                modal.confirm({
                                  title: translate(
                                    'ui.discard_unsaved_performance_adjustments',
                                  ),
                                  onOk: refresh,
                                });
                              else void refresh();
                            }}
                          >
                            {translate('ui.reload')}
                          </Button>
                        </Space>
                      </Form.Item>
                    </ApplicationSettingsForm>
                  )
                )}
                <Typography.Text type="secondary">
                  {translate(
                    'ui.backup_before_saving_and_check_configuration_and_then',
                  )}
                </Typography.Text>
              </Space>
            ),
          },
          {
            key: 'logs',
            label: translate('ui.error_logs'),
            disabled: !app.manageable,
            children: (
              <Space direction="vertical" size={SPACING.md} style={stack}>
                <Button
                  loading={logs.isFetching}
                  onClick={() => void logs.refetch()}
                >
                  {translate('ui.refresh_logs')}
                </Button>
                {logs.error && (
                  <Alert type="error" message={logs.error.message} />
                )}
                {logs.isPending ? (
                  <Skeleton active />
                ) : (
                  logs.data && (
                    <>
                      <Typography.Paragraph
                        type="secondary"
                        style={{ margin: 0 }}
                      >
                        {logs.data.notice}
                      </Typography.Paragraph>
                      {logs.data.files.length === 0 && (
                        <Empty
                          image={Empty.PRESENTED_IMAGE_SIMPLE}
                          description={translate(
                            'ui.no_readable_main_error_log',
                          )}
                        />
                      )}
                      {logs.data.files.map((file, index) => (
                        <Space
                          key={`${file.path}-${index}`}
                          direction="vertical"
                          size={SPACING.sm}
                          style={stack}
                        >
                          <LogPathLink path={file.path} onNavigate={onClose} />
                          <Typography.Text type="secondary">
                            {file.notice}
                          </Typography.Text>
                          <LogText style={logStyle}>
                            {file.content ||
                              translate('ui.there_is_no_error_log')}
                          </LogText>
                        </Space>
                      ))}
                    </>
                  )
                )}
              </Space>
            ),
          },
        ]}
      />
    </Modal>
  );
}
