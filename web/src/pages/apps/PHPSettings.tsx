import { bi, t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import LogPathLink from '../../components/LogPathLink';
import LogText from '../../components/LogText';
import { lazy, Suspense, useEffect, useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Checkbox,
  Descriptions,
  Form,
  Input,
  Modal,
  Select,
  Skeleton,
  Space,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  Grid,
} from 'antd';
import {
  CheckOutlined,
  CloseOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import ContentSizedTable from '../../components/ContentSizedTable';
import { applicationLogs } from '../../api/software';
import {
  phpConfig,
  savePHPConfig,
  phpExtensions,
  changePHPExtension,
  phpLoad,
  phpCLI,
  setDefaultPHPCLI,
  type PHPConfigKind,
  type PHPExtensionOption,
  type PHPExtension,
} from '../../api/php';
import PHPInfoVisual from './PHPInfoVisual';
import {
  appSettingsModalStyles,
  type ApplicationSettingsProps,
} from './ApplicationSettings';
import { MONO_FONT, SPACING, TERMINAL_COLORS } from '../../styles/tokens';
import { useMessageBox } from '../../stores/messageBox';
import './PHPSettings.css';

const CodeEditor = lazy(() => import('../../components/CodeEditor'));
type ContentProps = {
  id: string;
  busy: boolean;
  onDirty: (dirty: boolean) => void;
};

export default function PHPSettings(props: ApplicationSettingsProps) {
  const { app, onClose } = props;
  const { modal } = App.useApp();
  const screens = Grid.useBreakpoint();
  const [tab, setTab] = useState('service');
  const [dirty, setDirty] = useState(false);
  const contentProps = { id: app.id, busy: props.busy, onDirty: setDirty };
  const discard = (next: () => void) => {
    if (dirty)
      modal.confirm({
        title: translate('ui.unsaved_changes'),
        onOk: () => {
          setDirty(false);
          next();
        },
      });
    else next();
  };
  return (
    <Modal
      open
      centered
      title={translate(
        'ui.management',
        app.name,
        app.version ? ` · ${app.version}` : '',
      )}
      width={1120}
      styles={appSettingsModalStyles}
      footer={null}
      maskClosable={false}
      onCancel={() => discard(onClose)}
      destroyOnHidden
    >
      <Tabs
        className={
          tab === 'extensions'
            ? 'app-settings-tabs php-extension-tabs'
            : 'app-settings-tabs'
        }
        tabPosition={screens.md ? 'left' : 'top'}
        activeKey={tab}
        onChange={(key) => discard(() => setTab(key))}
        destroyOnHidden
        items={[
          {
            key: 'service',
            label: translate('ui.services_2'),
            children: <PHPService {...props} />,
          },
          {
            key: 'extensions',
            label: translate('ui.installation_extension'),
            children: <Extensions {...contentProps} />,
          },
          {
            key: 'limits',
            label: translate('ui.limits'),
            children: <SettingsForm {...contentProps} kind="ini" />,
          },
          {
            key: 'ini',
            label: translate('ui.profile'),
            children: <ConfigEditor {...contentProps} kind="ini" />,
          },
          {
            key: 'fpm',
            label: translate('ui.fpm_profile'),
            children: <ConfigEditor {...contentProps} kind="fpm" />,
          },
          {
            key: 'functions',
            label: translate('ui.disable_functions'),
            children: <DisabledFunctions {...contentProps} />,
          },
          {
            key: 'performance',
            label: translate('ui.performance_adjustment'),
            children: <SettingsForm {...contentProps} kind="fpm" />,
          },
          {
            key: 'load',
            label: translate('ui.load_status'),
            children: <LoadStatus id={app.id} busy={props.busy} />,
          },
          {
            key: 'logs',
            label: translate('ui.runtime_logs'),
            children: <PHPLogs id={app.id} onNavigate={onClose} />,
          },
          {
            key: 'info',
            label: 'phpinfo',
            children: <PHPInfoVisual id={app.id} />,
          },
        ]}
      />
    </Modal>
  );
}
function PHPService({
  app,
  busy,
  control,
  uninstall,
  onClose,
}: ApplicationSettingsProps) {
  const { message } = App.useApp();
  const navigate = useNavigate();
  const client = useQueryClient();
  const [savingCLI, setSavingCLI] = useState(false);
  const usedSites = app.usedBySites ?? [];
  const inUse = usedSites.length > 0;
  const cli = useQuery({
    queryKey: ['php-cli'],
    queryFn: phpCLI,
  });
  const currentCLI = cli.data?.installed.find((item) => item.id === app.id);
  const isDefaultCLI = cli.data?.defaultId === app.id;
  async function updateDefaultCLI(targetId: string) {
    if (savingCLI || !targetId) return;
    setSavingCLI(true);
    try {
      const next = await setDefaultPHPCLI(targetId);
      client.setQueryData(['php-cli'], next);
      const picked = next.installed.find((item) => item.id === targetId);
      void message.success(
        translate(
          'ui.the_system_default_php_cli_has_been_switched',
          picked ? `PHP-${picked.branch}` : targetId,
        ),
      );
    } finally {
      setSavingCLI(false);
    }
  }
  return (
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
              key: 'status',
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
              children: app.version || translate('ui.not_recognized'),
            },
            ...(app.installDir
              ? [
                  {
                    key: 'directory',
                    label: translate('ui.install_directory'),
                    span: 2,
                    children: (
                      <Typography.Text code copyable>
                        {app.installDir}
                      </Typography.Text>
                    ),
                  },
                ]
              : []),
          ]}
        />
      </div>
      <div className="app-settings-section">
        <div className="app-settings-section-title">
          {translate('ui.service_control')}
        </div>
        <Space wrap>
          {!app.running && (
            <Button
              type="primary"
              disabled={busy}
              onClick={() => control('start')}
            >
              {translate('ui.start')}
            </Button>
          )}
          {app.running && (
            <Button disabled={busy} onClick={() => control('stop')}>
              {translate('ui.stop')}
            </Button>
          )}
          <Button disabled={busy} onClick={() => control('restart')}>
            {translate('ui.restart')}
          </Button>
          <Button
            disabled={busy || !app.running}
            onClick={() => control('reload')}
          >
            {translate('ui.reload_configuration')}
          </Button>
        </Space>
      </div>
      <div className="app-settings-section">
        <div className="app-settings-section-title">
          {translate('ui.command_line_cli')}
        </div>
        <Descriptions
          size="small"
          column={{ xs: 1, sm: 2 }}
          items={[
            {
              key: 'cmd',
              label: translate('ui.this_version_command'),
              children: currentCLI ? (
                <Space size={8} wrap>
                  <Typography.Text code copyable>
                    {currentCLI.command}
                  </Typography.Text>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {currentCLI.binPath}
                  </Typography.Text>
                </Space>
              ) : (
                <Typography.Text type="secondary">—</Typography.Text>
              ),
            },
            {
              key: 'default',
              label: translate('ui.system_default_php'),
              children: (
                <Space size={8} wrap>
                  {cli.data && cli.data.installed.length > 1 ? (
                    <Select
                      size="small"
                      style={{ width: 150 }}
                      value={cli.data.defaultId || undefined}
                      loading={savingCLI}
                      disabled={busy || savingCLI}
                      options={cli.data.installed.map((item) => ({
                        value: item.id,
                        label: `PHP-${item.branch} (${item.command})`,
                      }))}
                      onChange={(value) => void updateDefaultCLI(value)}
                    />
                  ) : isDefaultCLI ? (
                    <Tag color="success">
                      {translate('ui.current_version_2')}
                      {app.name}）
                    </Tag>
                  ) : (
                    <Typography.Text type="secondary">
                      {cli.data?.defaultId || translate('ui.not_set')}
                    </Typography.Text>
                  )}
                  {!isDefaultCLI && currentCLI && (
                    <Button
                      size="small"
                      type="primary"
                      loading={savingCLI}
                      disabled={busy || savingCLI}
                      onClick={() => void updateDefaultCLI(app.id)}
                    >
                      {translate('ui.set_system_default_cli')}
                    </Button>
                  )}
                  {isDefaultCLI && (
                    <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                      {translate('ui.default_cli')}
                    </Tag>
                  )}
                </Space>
              ),
            },
          ]}
        />
        <Typography.Text
          type="secondary"
          style={{ display: 'block', marginTop: 8, fontSize: 12 }}
        >
          {translate('ui.planned_tasks_or_terminals_run_directly')}{' '}
          <Typography.Text code>
            {translate('ui.php_apos_www_root_site_directory_script_php')}
          </Typography.Text>{' '}
          {translate('ui.or')}{' '}
          <Typography.Text code>
            {currentCLI?.command || 'php83'} ...
          </Typography.Text>
          {translate(
            'ui.automatically_executes_in_the_corresponding_php_container_as',
          )}
        </Typography.Text>
      </div>
      <div className="app-settings-section app-settings-danger">
        {inUse && (
          <Alert
            type="warning"
            showIcon
            style={{ marginBottom: 12 }}
            message={translate(
              'ui.it_s_been_website_used_uninstallable',
              app.name,
              usedSites.length,
            )}
            description={
              <Space direction="vertical" size={6} style={{ width: '100%' }}>
                <Space size={[4, 4]} wrap>
                  {usedSites.map((siteName) => (
                    <Tag key={siteName} color="warning">
                      {siteName}
                    </Tag>
                  ))}
                </Space>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {translate(
                    'ui.please_switch_or_change_to_pure_static_versions',
                  )}
                </Typography.Text>
              </Space>
            }
            action={
              <Button
                size="small"
                onClick={() => {
                  onClose();
                  navigate('/websites');
                }}
              >
                {translate('ui.go_to_website_management')}
              </Button>
            }
          />
        )}
        <div className="app-settings-row">
          <div className="app-settings-row-info">
            <span className="app-settings-row-title">
              {translate('ui.uninstall_app')}
            </span>
            <Typography.Text type="secondary">
              {translate('ui.remove_after_uninstalling')}
              {app.name}
              {translate('ui.runtime_and_process_pool_settings')}
            </Typography.Text>
          </div>
          <Tooltip
            title={
              inUse
                ? translate('ui.please_switch_or_change_to_pure_static_version')
                : undefined
            }
          >
            <Button
              danger
              disabled={busy || !app.uninstallable || inUse}
              onClick={uninstall}
            >
              {translate('ui.uninstall_app')}
            </Button>
          </Tooltip>
        </div>
      </div>
    </div>
  );
}
function ConfigEditor({
  id,
  kind,
  busy,
  onDirty,
}: ContentProps & { kind: PHPConfigKind }) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const query = useQuery({
    queryKey: ['php-config', id, kind],
    queryFn: () => phpConfig(id, kind),
  });
  const [draft, setDraft] = useState<string>();
  const [saving, setSaving] = useState(false);
  const dirty = draft !== undefined && draft !== query.data?.content;
  useEffect(() => {
    onDirty(dirty);
    return () => onDirty(false);
  }, [dirty, onDirty]);
  return (
    <Space direction="vertical" style={{ width: '100%' }} size="middle">
      {query.error && <Alert type="error" message={query.error.message} />}
      {query.isPending ? (
        <Skeleton active />
      ) : (
        query.data && (
          <>
            <div className="app-settings-toolbar">
              <Typography.Text code copyable>
                {query.data.path}
              </Typography.Text>
              <Space>
                <Button
                  disabled={saving}
                  onClick={() => {
                    const reload = () => {
                      setDraft(undefined);
                      void query.refetch();
                    };
                    if (dirty)
                      modal.confirm({
                        title: translate(
                          'ui.discard_changes_and_read_configurations',
                        ),
                        onOk: reload,
                      });
                    else reload();
                  }}
                >
                  {translate('ui.reload')}
                </Button>
                <Button
                  type="primary"
                  loading={saving}
                  disabled={busy || !dirty}
                  onClick={async () => {
                    setSaving(true);
                    try {
                      await savePHPConfig(id, kind, query.data!.revision, {
                        content: draft!,
                      });
                      setDraft(undefined);
                      await client.invalidateQueries({
                        queryKey: ['php-config', id],
                      });
                      message.success(
                        translate(
                          'ui.configuration_saved_reload_php_to_apply_it',
                        ),
                      );
                    } finally {
                      setSaving(false);
                    }
                  }}
                >
                  {translate('ui.save_configuration')}
                </Button>
              </Space>
            </div>
            <div className="app-settings-editor-box">
              <Suspense fallback={<Skeleton active />}>
                <CodeEditor
                  path={query.data.path}
                  value={draft ?? query.data.content}
                  onChange={setDraft}
                />
              </Suspense>
            </div>
            <Typography.Text type="secondary">
              {translate('ui.saves_the_original_file_and_checks_the_fpm')}
            </Typography.Text>
          </>
        )
      )}
    </Space>
  );
}
const limitFields = [
  [
    'upload_max_filesize',
    translate('ui.upload_file_maximum'),
    translate('ui.single_file_size_e_g_50m'),
  ],
  [
    'post_max_size',
    translate('ui.post_size_limit'),
    translate('ui.should_not_be_less_than_the_maximum_upload'),
  ],
  [
    'max_execution_time',
    translate('ui.execute_timeout'),
    translate('ui.seconds_zero_unlimited'),
  ],
  [
    'max_input_time',
    translate('ui.enter_timeout'),
    translate('ui.seconds_zero_unlimited'),
  ],
  [
    'memory_limit',
    translate('ui.memory_ceiling'),
    translate('ui.e_g_128m_1_unlimited'),
  ],
] as const;
const performanceFields = [
  [
    'pm.max_children',
    'max_children',
    translate('ui.maximum_number_of_subprocesses_allowed_to_be_created'),
  ],
  [
    'pm.start_servers',
    'start_servers',
    translate('ui.number_of_initial_processes_in_dynamic_mode'),
  ],
  [
    'pm.min_spare_servers',
    'min_spare_servers',
    translate('ui.minimal_free_processes_in_dynamic_mode'),
  ],
  [
    'pm.max_spare_servers',
    'max_spare_servers',
    translate('ui.maximum_number_of_free_processes_in_dynamic_mode'),
  ],
  [
    'pm.max_requests',
    'max_requests',
    translate('ui.single_process_processing_of_requests_no_limit'),
  ],
  [
    'pm.process_idle_timeout',
    translate('ui.free_recycling_time'),
    translate('ui.on_demand_e_g_10s'),
  ],
] as const;
const phpConcurrencyPresets = [
  {
    key: '512m',
    label: translate('ui.512mb_ram'),
    pm: 'ondemand',
    max_children: '15',
    start_servers: '5',
    min_spare_servers: '3',
    max_spare_servers: '10',
    max_requests: '500',
    process_idle_timeout: '10s',
  },
  {
    key: '1g',
    label: translate('ui.1gb_ram'),
    pm: 'dynamic',
    max_children: '25',
    start_servers: '6',
    min_spare_servers: '4',
    max_spare_servers: '15',
    max_requests: '500',
  },
  {
    key: '2g',
    label: translate('ui.2gb_ram'),
    pm: 'dynamic',
    max_children: '50',
    start_servers: '12',
    min_spare_servers: '8',
    max_spare_servers: '30',
    max_requests: '1000',
  },
  {
    key: '4g',
    label: translate('ui.4gb_ram'),
    pm: 'dynamic',
    max_children: '100',
    start_servers: '25',
    min_spare_servers: '15',
    max_spare_servers: '60',
    max_requests: '1000',
  },
  {
    key: '8g',
    label: translate('ui.8gb_ram'),
    pm: 'dynamic',
    max_children: '180',
    start_servers: '40',
    min_spare_servers: '25',
    max_spare_servers: '100',
    max_requests: '1000',
  },
  {
    key: '16g',
    label: bi('16GB 内存', '16GB RAM'),
    pm: 'dynamic',
    max_children: '300',
    start_servers: '60',
    min_spare_servers: '40',
    max_spare_servers: '160',
    max_requests: '1500',
  },
  {
    key: '32g',
    label: bi('32GB 内存', '32GB RAM'),
    pm: 'dynamic',
    max_children: '500',
    start_servers: '100',
    min_spare_servers: '60',
    max_spare_servers: '260',
    max_requests: '2000',
  },
  {
    key: '48g',
    label: bi('48GB 内存', '48GB RAM'),
    pm: 'dynamic',
    max_children: '700',
    start_servers: '140',
    min_spare_servers: '80',
    max_spare_servers: '360',
    max_requests: '2000',
  },
  {
    key: '64g',
    label: bi('64GB 内存', '64GB RAM'),
    pm: 'dynamic',
    max_children: '900',
    start_servers: '180',
    min_spare_servers: '100',
    max_spare_servers: '460',
    max_requests: '2500',
  },
  {
    key: '96g',
    label: bi('96GB 内存', '96GB RAM'),
    pm: 'dynamic',
    max_children: '1200',
    start_servers: '240',
    min_spare_servers: '140',
    max_spare_servers: '600',
    max_requests: '3000',
  },
  {
    key: '128g',
    label: bi('128GB 内存', '128GB RAM'),
    pm: 'dynamic',
    max_children: '1600',
    start_servers: '320',
    min_spare_servers: '180',
    max_spare_servers: '800',
    max_requests: '3000',
  },
] as const;

function SettingsForm({
  id,
  kind,
  busy,
  onDirty,
}: ContentProps & { kind: PHPConfigKind }) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<Record<string, string>>();
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const query = useQuery({
    queryKey: ['php-config', id, kind],
    queryFn: () => phpConfig(id, kind),
  });
  const mode = Form.useWatch('pm', form);
  useEffect(() => {
    onDirty(dirty);
    return () => onDirty(false);
  }, [dirty, onDirty]);
  const defaults =
    kind === 'ini'
      ? {
          upload_max_filesize: '2M',
          post_max_size: '8M',
          max_execution_time: '30',
          max_input_time: '60',
          memory_limit: '128M',
        }
      : {
          pm: 'ondemand',
          'pm.max_children': '10',
          'pm.start_servers': '5',
          'pm.min_spare_servers': '5',
          'pm.max_spare_servers': '10',
          'pm.max_requests': '500',
          'pm.process_idle_timeout': '10s',
        };
  return (
    <Space direction="vertical" style={{ width: '100%' }} size="middle">
      {query.error && <Alert type="error" message={query.error.message} />}
      {query.isPending ? (
        <Skeleton active />
      ) : (
        query.data && (
          <ApplicationSettingsForm
            key={query.data.revision}
            form={form}

            initialValues={{ ...defaults, ...query.data.values }}
            onValuesChange={() => setDirty(true)}
            onFinish={async (values) => {
              setSaving(true);
              try {
                await savePHPConfig(id, kind, query.data!.revision, { values });
                setDirty(false);
                await client.invalidateQueries({
                  queryKey: ['php-config', id],
                });
                message.success(
                  translate('ui.settings_saved_reloading_php_fpm'),
                );
              } finally {
                setSaving(false);
              }
            }}
          >
            {kind === 'fpm' && (
              <>
                <Form.Item label={translate('ui.convergence_programme')}>
                  <Select
                    placeholder={translate('ui.select_preset_by_memory')}
                    style={{ maxWidth: 350 }}
                    onChange={(key) => {
                      const preset = phpConcurrencyPresets.find(
                        (item) => item.key === key,
                      );
                      if (!preset) return;
                      form.setFieldsValue({
                        pm: preset.pm,
                        'pm.max_children': preset.max_children,
                        'pm.start_servers': preset.start_servers,
                        'pm.min_spare_servers': preset.min_spare_servers,
                        'pm.max_spare_servers': preset.max_spare_servers,
                        'pm.max_requests': preset.max_requests,
                        ...('process_idle_timeout' in preset
                          ? {
                              'pm.process_idle_timeout':
                                preset.process_idle_timeout,
                            }
                          : {}),
                      });
                      setDirty(true);
                    }}
                    options={phpConcurrencyPresets.map((item) => ({
                      value: item.key,
                      label: bi(
                        `${item.label}（最大 ${item.max_children} 进程）`,
                        `${item.label} (max ${item.max_children} workers)`,
                      ),
                    }))}
                  />
                </Form.Item>
                <Form.Item label={translate('ui.connection_details')}>
                  <Typography.Text code>
                    {query.data.values.listen || translate('ui.unconfigured')}
                  </Typography.Text>
                </Form.Item>
                <Form.Item
                  label={translate('ui.run_mode')}
                  name="pm"
                  rules={[{ required: true }]}
                >
                  <Select
                    style={{ maxWidth: 350 }}
                    options={[
                      {
                        value: 'ondemand',
                        label: translate('ui.needs_based_mode'),
                      },
                      { value: 'dynamic', label: translate('ui.dynamic_mode') },
                      { value: 'static', label: translate('ui.static_mode') },
                    ]}
                  />
                </Form.Item>
              </>
            )}
            {(kind === 'ini' ? limitFields : performanceFields).map(
              ([name, label, hint]) => {
                const isHidden =
                  kind === 'fpm' &&
                  (((name.includes('spare') || name === 'pm.start_servers') &&
                    mode !== 'dynamic') ||
                    (name === 'pm.process_idle_timeout' &&
                      mode !== 'ondemand'));
                return (
                  <Form.Item
                    key={name}
                    label={label}
                    name={name}
                    extra={hint}
                    hidden={isHidden}
                    rules={
                      isHidden
                        ? undefined
                        : [
                            {
                              required: true,
                              message: translate('ui.please_fill_in_this_box'),
                            },
                          ]
                    }
                  >
                    <Input style={{ maxWidth: 350 }} />
                  </Form.Item>
                );
              },
            )}
            <Form.Item className="application-settings-actions">
              <Space>
                <Button
                  type="primary"
                  htmlType="submit"
                  loading={saving}
                  disabled={busy || !dirty}
                >
                  {translate('ui.save_2')}
                </Button>
                <Button
                  disabled={saving}
                  onClick={() => {
                    form.resetFields();
                    setDirty(false);
                    void query.refetch();
                  }}
                >
                  {translate('ui.refresh_settings')}
                </Button>
              </Space>
            </Form.Item>
            {kind === 'fpm' && (
              <Typography.Paragraph type="secondary">
                {translate(
                  'ui.presets_the_actual_occupancy_based_on_an_estimate',
                )}
              </Typography.Paragraph>
            )}
          </ApplicationSettingsForm>
        )
      )}
    </Space>
  );
}
function DisabledFunctions({ id, busy }: ContentProps) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const query = useQuery({
    queryKey: ['php-config', id, 'ini'],
    queryFn: () => phpConfig(id, 'ini'),
  });
  const [name, setName] = useState('');
  const [saving, setSaving] = useState(false);
  const names = (query.data?.values.disable_functions || '')
    .split(',')
    .map((x) => x.trim())
    .filter(Boolean);
  const save = async (next: string[]) => {
    if (!query.data) return;
    setSaving(true);
    try {
      await savePHPConfig(id, 'ini', query.data.revision, {
        values: { disable_functions: next.join(',') },
      });
      setName('');
      await client.invalidateQueries({ queryKey: ['php-config', id] });
      message.success(
        translate('ui.disable_function_saved_php_fpm_reload_initiated'),
      );
    } finally {
      setSaving(false);
    }
  };
  return (
    <Space direction="vertical" style={{ width: '100%' }} size="middle">
      <ApplicationSettingsForm>
        <Form.Item
          label={translate('ui.function_name')}
          htmlFor="disabled-function"
        >
          <Space.Compact style={{ width: '100%', maxWidth: 550 }}>
            <Input
              id="disabled-function"
              placeholder={translate('ui.add_a_function_name_to_disable_e_g')}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
            <Button
              type="primary"
              disabled={busy || !name.trim() || !query.data}
              loading={saving}
              onClick={() =>
                void save([
                  ...new Set([
                    ...names,
                    ...name.split(/[\s,]+/).filter(Boolean),
                  ]),
                ])
              }
            >
              {translate('ui.save_2')}
            </Button>
          </Space.Compact>
        </Form.Item>
      </ApplicationSettingsForm>
      {query.error && <Alert type="error" message={query.error.message} />}
      <ContentSizedTable
        fillColumn="name"
        rowKey="name"
        size="small"
        loading={query.isLoading}
        pagination={false}
        dataSource={names.map((name) => ({ name }))}
        columns={[
          { title: translate('ui.name'), dataIndex: 'name' },
          {
            title: translate('ui.actions_2'),
            width: 90,
            render: (_, row) => (
              <Button
                type="link"
                disabled={busy || saving}
                onClick={() =>
                  modal.confirm({
                    title: translate('ui.restore_function_use', row.name),
                    onOk: () => save(names.filter((n) => n !== row.name)),
                  })
                }
              >
                {translate('ui.delete_3')}
              </Button>
            ),
          },
        ]}
      />
      <Typography.Text type="secondary">
        {translate('ui.disables_the_appointment_of_a_function_to_call')}
      </Typography.Text>
    </Space>
  );
}
function Extensions({ id, busy }: ContentProps) {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const [tab, setTab] = useState('list');
  const [working, setWorking] = useState(false);
  const [name, setName] = useState('');
  const [latestTask, setLatestTask] = useState<string>();
  const query = useQuery({
    queryKey: ['php-extensions', id],
    queryFn: () => phpExtensions(id),
  });
  const installed = new Map(
    (query.data?.installed ?? []).map((row) => [row.module, row]),
  );
  const change = (
    name: string,
    action: 'install' | 'uninstall',
    version = '',
    option?: PHPExtensionOption,
  ) => {
    let acceptedLicense = false;
    const loader = action === 'install' && option?.source === 'loader';
    const dialog = modal.confirm({
      title: translate(
        'ui.confirm_action_on_target',
        action === 'install'
          ? translate('ui.install')
          : translate('ui.uninstall'),
        name,
      ),
      okButtonProps: { disabled: loader },
      content: (
        <Space direction="vertical">
          <Typography.Text>
            {translate('ui.only_the_current_php_version_is_affected_please')}
          </Typography.Text>
          {option?.notice && <Typography.Text>{option.notice}</Typography.Text>}
          {loader && (
            <Checkbox
              onChange={(event) => {
                acceptedLicense = event.target.checked;
                dialog.update({
                  okButtonProps: { disabled: !acceptedLicense },
                });
              }}
            >
              {translate('ui.i_ve_read_it_and_agreed')}
              <Typography.Link
                href={
                  option.module === 'ioncube'
                    ? 'https://www.ioncube.com/loaders.php'
                    : 'https://www.sourceguardian.com/loaders.html'
                }
                target="_blank"
                rel="noopener noreferrer"
              >
                {translate('ui.vendor_loading_permit_terms')}
              </Typography.Link>
            </Checkbox>
          )}
        </Space>
      ),
      onOk: async () => {
        setWorking(true);
        try {
          const result = await changePHPExtension(
            id,
            name,
            action,
            version,
            acceptedLicense,
          );
          setLatestTask(result.taskId);
          useMessageBox.getState().show(result.taskId);
          await client.invalidateQueries({ queryKey: ['software-tasks'] });
        } finally {
          setWorking(false);
        }
      },
    });
  };
  const operation = (row: PHPExtension, option?: PHPExtensionOption) => (
    <Tooltip
      title={
        row.builtin
          ? translate('ui.php_inline_extension_cannot_be_uninstalled')
          : !row.managed
            ? translate(
                'ui.loaded_by_other_configurations_please_manage_in_configuration',
              )
            : translate(
                'ui.remove_the_current_version_s_extended_loading_profile',
              )
      }
    >
      <Button
        type="link"
        disabled={busy || working || row.builtin || !row.managed}
        onClick={() => change(row.module, 'uninstall', '', option)}
      >
        {translate('ui.uninstall')}
      </Button>
    </Tooltip>
  );
  const installedRows = query.data?.installed ?? [];
  const peclRows = installedRows.filter(
    (row) => row.source === 'pecl' && !row.builtin,
  );
  const installedColumns = [
    { title: translate('ui.extension_name'), dataIndex: 'name' },
    {
      title: translate('ui.version'),
      dataIndex: 'version',
      render: (value: string) => value || '—',
    },
    {
      title: translate('ui.type'),
      render: (_: unknown, row: PHPExtension) =>
        row.builtin
          ? translate('ui.inline_extension')
          : row.source === 'pecl'
            ? translate('ui.pecl_extension')
            : row.source === 'loader'
              ? translate('ui.vendor_loader')
              : translate('ui.dynamic_extensions'),
    },
    {
      title: translate('ui.actions_2'),
      width: 100,
      render: (_: unknown, row: PHPExtension) => operation(row),
    },
  ];
  const taskId = latestTask || query.data?.latestTaskId;
  return (
    <div className="php-extension-settings">
      <Tabs
        activeKey={tab}
        onChange={setTab}
        items={[
          { key: 'list', label: translate('ui.install_list') },
          { key: 'installed', label: translate('ui.installed_extensions') },
          { key: 'pecl', label: translate('ui.pecl_extension_2') },
        ]}
        tabBarExtraContent={
          <Tooltip title={translate('ui.refresh_extension_list')}>
            <Button
              icon={<ReloadOutlined />}
              aria-label={translate('ui.refresh_extension_list')}
              loading={query.isFetching}
              onClick={() => void query.refetch()}
            />
          </Tooltip>
        }
      />
      {query.error && <Alert type="error" message={query.error.message} />}
      {tab === 'pecl' && (
        <>
          <ApplicationSettingsForm
            onFinish={() => {
              const match = name
                .trim()
                .match(/^([a-zA-Z][a-zA-Z0-9_]*)(?:-([0-9][a-zA-Z0-9.]*))?$/);
              if (!match) {
                void message.info(
                  translate('ui.enter_a_pecl_extension_name_to_pin_a'),
                );
                return;
              }
              const option = query.data?.catalog.find(
                (row) =>
                  row.name.toLowerCase() === match[1].toLowerCase() ||
                  row.module === match[1].toLowerCase(),
              );
              if (option && option.source !== 'pecl') {
                void message.info(
                  translate(
                    'ui.install_this_extension_from_its_official_source_in',
                  ),
                );
                return;
              }
              change(match[1].toLowerCase(), 'install', match[2] || '', option);
            }}
          >
            <Form.Item
              label={translate('ui.extension_name')}
              htmlFor="pecl-extension-name"
            >
              <Input
                value={name}
                onChange={(event) => setName(event.target.value)}
                id="pecl-extension-name"
                placeholder={translate(
                  'ui.please_enter_an_extension_name_e_g_reis',
                )}
              />
            </Form.Item>
            <Form.Item className="application-settings-actions">
              <Space wrap>
                <Button
                  htmlType="submit"
                  type="primary"
                  disabled={busy || !name.trim()}
                  loading={working}
                >
                  {translate('ui.click_to_install')}
                </Button>

                <Button
                  disabled={!taskId}
                  onClick={() => useMessageBox.getState().show(taskId)}
                >
                  {translate('ui.install_log')}
                </Button>
              </Space>
            </Form.Item>
          </ApplicationSettingsForm>
          <ContentSizedTable<PHPExtension>
            fillColumn="name"
            rowKey="module"
            size="small"
            loading={query.isLoading}
            dataSource={peclRows}
            columns={installedColumns}
            pagination={false}
            scroll={{ y: '100%' }}
            locale={{ emptyText: translate('ui.no_data_2') }}
          />
          <Typography.Paragraph type="secondary" style={{ margin: 0 }}>
            <ul style={{ paddingLeft: 20, margin: 0 }}>
              <li>
                {translate('ui.the_same_extension_cannot_be_repeated_in_the')}
              </li>
              <li>
                {translate(
                  'ui.when_installation_anomalies_occur_see_the_installation_log',
                )}
              </li>
              <li>
                {translate(
                  'ui.install_parameters_use_default_values_when_no_version',
                )}
              </li>
              <li>
                {translate('ui.installs_a_log_button_to_show_the_current')}
              </li>
            </ul>
          </Typography.Paragraph>
        </>
      )}
      {tab === 'installed' && (
        <ContentSizedTable<PHPExtension>
          fillColumn="name"
          rowKey="module"
          size="small"
          loading={query.isLoading}
          dataSource={installedRows}
          columns={installedColumns}
          pagination={false}
          scroll={{ y: '100%' }}
        />
      )}
      {tab === 'list' && (
        <ContentSizedTable<PHPExtensionOption>
          fillColumn="description"
          rowKey="name"
          size="small"
          loading={query.isLoading}
          dataSource={query.data?.catalog ?? []}
          pagination={false}
          scroll={{ y: '100%' }}
          columns={[
            { title: translate('ui.name'), dataIndex: 'name', width: 125 },
            { title: translate('ui.type'), dataIndex: 'category', width: 95 },
            { title: translate('ui.description_2'), dataIndex: 'description' },
            {
              title: translate('ui.status_3'),
              width: 65,
              render: (_, row) =>
                installed.has(row.module) ? (
                  <CheckOutlined
                    style={{ color: 'var(--ant-color-success)' }}
                  />
                ) : (
                  <CloseOutlined />
                ),
            },
            {
              title: translate('ui.actions_2'),
              width: 90,
              fixed: fixedActions,
              render: (_, row) => {
                const loaded = installed.get(row.module);
                return loaded ? (
                  operation(loaded, row)
                ) : (
                  <Tooltip title={row.notice}>
                    <Button
                      type="link"
                      disabled={busy || working || row.disabled}
                      onClick={() => change(row.name, 'install', '', row)}
                    >
                      {translate('ui.install')}
                    </Button>
                  </Tooltip>
                );
              },
            },
          ]}
        />
      )}
    </div>
  );
}

const loadFields = [
  ['pool', translate('ui.apply_pool')],
  ['process manager', translate('ui.process_management_approach')],
  ['start time', translate('ui.start_time')],
  ['accepted conn', translate('ui.number_requested')],
  ['listen queue', translate('ui.request_queue')],
  ['max listen queue', translate('ui.maximum_waiting_queue')],
  ['idle processes', translate('ui.free_processes')],
  ['active processes', translate('ui.number_of_active_processes')],
  ['total processes', translate('ui.total_process')],
  ['max active processes', translate('ui.maximum_number_of_active_processes')],
  [
    'max children reached',
    translate('ui.maximum_number_of_times_process_reached'),
  ],
  ['slow requests', translate('ui.slow_request_2')],
] as const;
function LoadStatus({ id, busy }: { id: string; busy: boolean }) {
  const query = useQuery({
    queryKey: ['php-load', id],
    queryFn: () => phpLoad(id),
  });
  const [saving, setSaving] = useState(false);
  const { message } = App.useApp();
  return (
    <Space direction="vertical" style={{ width: '100%' }} size="middle">
      <Button
        icon={<ReloadOutlined />}
        loading={query.isFetching}
        onClick={() => void query.refetch()}
      >
        {translate('ui.refresh_status')}
      </Button>
      {query.error && <Alert type="error" message={query.error.message} />}
      {query.isPending ? (
        <Skeleton active />
      ) : query.data?.enabled === false ? (
        <Alert
          type="info"
          message={translate('ui.fpm_load_statistics_not_yet_enabled')}
          description={translate(
            'ui.enables_only_to_connect_to_this_machine_fastcgi',
          )}
          action={
            <Button
              disabled={busy}
              loading={saving}
              onClick={async () => {
                setSaving(true);
                try {
                  const config = await phpConfig(id, 'fpm');
                  await savePHPConfig(id, 'fpm', config.revision, {
                    values: { 'pm.status_path': '/__ezpanel_fpm_status' },
                  });
                  await query.refetch();
                  message.success(
                    translate('ui.configuration_saved_reloading_php_fpm'),
                  );
                } finally {
                  setSaving(false);
                }
              }}
            >
              {translate('ui.enable_and_reload_php')}
            </Button>
          }
        />
      ) : (
        query.data?.values && (
          <Descriptions
            bordered
            column={1}
            size="small"
            items={loadFields.map(([key, label]) => ({
              key,
              label: `${label} (${key})`,
              children:
                key === 'start time'
                  ? new Date(
                      Number(query.data!.values![key]) * 1000,
                    ).toLocaleString()
                  : (query.data!.values![key] ?? '—'),
            }))}
          />
        )
      )}
    </Space>
  );
}
function PHPLogs({ id, onNavigate }: { id: string; onNavigate?: () => void }) {
  const query = useQuery({
    queryKey: ['php-text', id, 'logs'],
    queryFn: () => applicationLogs(id),
  });
  return (
    <Space direction="vertical" style={{ width: '100%' }} size="middle">
      <div className="app-settings-toolbar">
        <Typography.Text type="secondary">
          {translate('ui.log_recent_24h_hint')}
        </Typography.Text>
        <Button
          icon={<ReloadOutlined />}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {translate('ui.refresh_2')}
        </Button>
      </div>
      <LogPathLink
        path={query.data?.path}
        size={query.data?.size}
        onNavigate={onNavigate}
      />
      {query.error && <Alert type="error" message={query.error.message} />}
      <LogText
        key="logs"
        follow
        downloadPath={query.data?.path}
        downloadSize={query.data?.size}
        aria-label={translate('ui.log_contents')}
        style={{
          fontFamily: MONO_FONT,
          background: TERMINAL_COLORS.background,
          color: TERMINAL_COLORS.foreground,
          padding: SPACING.md,
          height: 'max(360px, calc(72dvh - 135px))',
          overflow: 'auto',
          whiteSpace: 'pre-wrap',
          overflowWrap: 'anywhere',
        }}
      >
        {query.data?.content ||
          (query.isFetching
            ? translate('ui.reading_2')
            : translate('ui.no_data_2'))}
      </LogText>
    </Space>
  );
}
