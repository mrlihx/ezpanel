import { bi, t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  AutoComplete,
  Button,
  Checkbox,
  Flex,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Switch,
  theme,
} from 'antd';
import { FolderOpenOutlined } from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  applicationVersions,
  installApplication,
  javaMajorVersion,
  runtimeEnvironments,
  runtimeEnvironmentLabel,
  runtimeVersionLabel,
  type RuntimeEnvironment,
} from '../../api/software';
import { waitForTask } from '../../api/task';
import { useMessageBox } from '../../stores/messageBox';
import {
  nodePackages,
  tomcatRuntimes,
  type ProjectRuntime,
  type RuntimeLaunch,
} from '../../api/website';
import ProjectEntryPicker from './ProjectEntryPicker';

const goBinaryCommand = 'exec "$PROJECT_FILE"';
const goSourceCommand =
  'GO111MODULE="${GO111MODULE:-auto}" exec go run "${PROJECT_FILE%/*}"';
export default function RuntimeFields({
  runtime,
  projectRoot,
  siteId,
  savedEnvironment,
}: {
  runtime: ProjectRuntime;
  projectRoot?: string;
  siteId?: string;
  savedEnvironment?: string;
}) {
  const form = Form.useFormInstance();
  const { token } = theme.useToken();
  const watchedRuntimePort = Form.useWatch('runtimePort', form);
  const client = useQueryClient();
  const [version, setVersion] = useState<string>();
  const [selectingEntry, setSelectingEntry] = useState(false);
  const selectedEnvironment = Form.useWatch<string | undefined>(
    'runtimeEnvironment',
    form,
  );
  const launch =
    Form.useWatch<RuntimeLaunch>('runtimeLaunch', form) || 'command';
  const tomcat = runtime === 'java' && launch === 'tomcat';
  const autoPort = runtime === 'python' && launch === 'command';
  const configuredRoot = Form.useWatch<string>('root', form);
  const entryRoot = configuredRoot || projectRoot;
  const canPickFile =
    runtime !== 'java' ||
    (!!siteId &&
      !!projectRoot &&
      entryRoot?.replace(/\/+$/, '') === projectRoot);
  const goFile = Form.useWatch<string>('runtimeFile', form);
  function selectGoFile(file: string) {
    const command = form.getFieldValue('runtimeCommand')?.trim();
    form.setFieldValue('runtimeFile', file);
    if (
      !command ||
      command === goBinaryCommand ||
      command === goSourceCommand
    ) {
      const defaultCommand = file.endsWith('.go')
        ? goSourceCommand
        : goBinaryCommand;
      form.setFieldValue('runtimeCommand', file ? defaultCommand : '');
    }
  }
  const manifest = useQuery({
    queryKey: ['node-project-manifest', siteId],
    queryFn: ({ signal }) => nodePackages(siteId!, signal),
    enabled: !!siteId && runtime === 'nodejs',
  });
  useEffect(() => {
    if (
      manifest.data?.packageManager &&
      !form.getFieldValue('runtimePackageManager')
    ) {
      form.setFieldValue('runtimePackageManager', manifest.data.packageManager);
    }
  }, [form, manifest.data?.packageManager]);
  const [submitting, setSubmitting] = useState(false);
  const [taskId, setTaskId] = useState<string>();
  const applied = useRef<string>();
  const environments = useQuery({
    queryKey: ['runtime-environments', runtime],
    queryFn: ({ signal }) => runtimeEnvironments(runtime, signal),
    enabled: !tomcat,
  });
  const releases = useQuery({
    queryKey: ['app-versions', runtime, 'official', ''],
    queryFn: ({ signal }) =>
      applicationVersions(runtime, false, { source: 'official' }, signal),
    enabled: !tomcat,
  });
  const tomcatVersions = useQuery({
    queryKey: ['runtime-environments', 'tomcat', 'project'],
    queryFn: ({ signal }) => tomcatRuntimes(signal),
    enabled: tomcat,
  });
  const progress = useQuery({
    queryKey: ['runtime-install-task', taskId],
    queryFn: ({ signal }) => waitForTask(taskId!, signal),
    enabled: Boolean(taskId),
  });
  const task = progress.data;
  useEffect(() => {
    if (!task || task.status !== 'success' || applied.current === task.taskId)
      return;
    const result = task.result as { environmentId: string; version: string };
    applied.current = task.taskId;
    client.setQueryData<{ list: RuntimeEnvironment[] }>(
      ['runtime-environments', runtime],
      (previous) => ({
        list: [
          ...(previous?.list.filter((env) => env.id !== result.environmentId) ??
            []),
          { id: result.environmentId, version: result.version, projects: [] },
        ],
      }),
    );
    form.setFieldValue('runtimeEnvironment', result.environmentId);
    void client.invalidateQueries({
      queryKey: ['runtime-environments', runtime],
    });
    void client.invalidateQueries({ queryKey: ['software-catalog'] });
  }, [client, form, runtime, task]);
  const running =
    submitting ||
    Boolean(
      taskId && (!task || task.status === 'running') && !progress.isError,
    );
  const items = environments.data?.list ?? [];
  const versionKey =
    runtime === 'java' ? javaMajorVersion : (value: string) => value;
  const installed = new Set(items.map((item) => versionKey(item.version)));
  const downloadOptions = releases.data?.list ?? [];
  const activeVersion =
    version ?? items.find((item) => item.id === selectedEnvironment)?.version;
  const activeKey = activeVersion && versionKey(activeVersion);
  const selectedRelease = downloadOptions.find(
    (item) => versionKey(item.version) === activeKey,
  );
  const [major, minor] = (activeVersion ?? '').split('.').map(Number);
  const supportsUwsgi =
    !activeVersion || (major === 3 && minor >= 8 && minor <= 14);
  const choices = items.filter(
    (item) => versionKey(item.version) === activeKey,
  );
  const options = new Map(
    downloadOptions.map((item) => {
      const value = versionKey(item.version);
      const label = runtimeVersionLabel(runtime, item.version);
      return [
        value,
        {
          value,
          label: item.unavailableReason
            ? `${label} · ${item.unavailableReason}`
            : label,
          disabled: Boolean(item.unavailableReason) && !installed.has(value),
        },
      ];
    }),
  );
  for (const item of items) {
    const value = versionKey(item.version);
    if (!options.has(value))
      options.set(value, {
        value,
        label: runtimeVersionLabel(runtime, item.version),
        disabled: false,
      });
  }
  const versionOptions = [...options.values()].sort((a, b) =>
    b.value.localeCompare(a.value, 'en', { numeric: true }),
  );
  const createVersion = selectedRelease?.version ?? choices[0]?.version;
  const commands = {
    nodejs: 'npm ci && npm start',
    python: 'pip install -r requirements.txt && python app.py',
    go: './server',
    java: 'exec java -jar app.jar',
    dotnet: 'exec dotnet MyApp.dll',
    bun: 'bun install && bun run start',
  };

  async function createEnvironment() {
    if (!createVersion) return;
    setSubmitting(true);
    try {
      const result = await installApplication(runtime, createVersion, {
        source: 'official',
      });
      setTaskId(result.taskId);
      void client.invalidateQueries({ queryKey: ['software-tasks'] });
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <>
      {runtime === 'java' && (
        <Form.Item
          name="runtimeLaunch"
          label={translate('ui.start_mode')}
          rules={[{ required: true }]}
        >
          <Select<RuntimeLaunch>
            disabled={running}
            options={[
              { value: 'file', label: translate('ui.executable_jar') },
              { value: 'tomcat', label: translate('ui.tomcat_deploy') },
              { value: 'command', label: translate('ui.command_line_start') },
            ]}
            onChange={(value) => {
              if ((value === 'tomcat') !== tomcat) {
                form.setFieldsValue({
                  runtimeEnvironment: undefined,
                  runtimeFile: undefined,
                  runtimeEntry: undefined,
                  runtimeCommand: undefined,
                });
                setVersion(undefined);
              }
            }}
          />
        </Form.Item>
      )}
      {tomcat ? (
        <>
          <Form.Item
            name="runtimeEnvironment"
            label={translate('ui.tomcat_version')}
            rules={[
              {
                required: true,
                message: translate('ui.please_select_tomcat_version'),
              },
            ]}
            extra={translate(
              'ui.select_to_use_the_installed_environment_or_prepare',
            )}
          >
            <Select
              loading={tomcatVersions.isFetching}
              options={
                tomcatVersions.data && [
                  ...(tomcatVersions.data.installed.length
                    ? [
                        {
                          label: translate('ui.installed_environment'),
                          options: tomcatVersions.data.installed.map(
                            (item) => ({
                              value: item.id,
                              label: runtimeEnvironmentLabel(item, 'tomcat'),
                            }),
                          ),
                        },
                      ]
                    : []),
                  {
                    label: translate('ui.prepare_for_initial_startup'),
                    options: tomcatVersions.data.presets
                      .filter(
                        (item) =>
                          item.id === savedEnvironment ||
                          item.version.split('.').length === 3,
                      )
                      .map((item) => ({
                        value: item.id,
                        label: runtimeVersionLabel('tomcat', item.version),
                      })),
                  },
                ]
              }
            />
          </Form.Item>
          {tomcatVersions.error && (
            <Alert
              showIcon
              type="error"
              message={tomcatVersions.error.message}
              action={
                <Button
                  size="small"
                  onClick={() => void tomcatVersions.refetch()}
                >
                  {translate('ui.retry')}
                </Button>
              }
            />
          )}
        </>
      ) : (
        <Form.Item label={translate('ui.runtimes')} required>
          <Space direction="vertical" style={{ width: '100%' }}>
            <Space.Compact style={{ width: '100%' }}>
              <Select
                style={{ flex: 1 }}
                aria-label={translate('ui.run_environment_version')}
                placeholder={translate('ui.please_select_a_version')}
                value={activeKey}
                options={versionOptions}
                showSearch
                optionFilterProp="label"
                loading={releases.isFetching || environments.isFetching}
                disabled={running}
                onChange={(value) => {
                  setVersion(value);
                  const available = items.filter(
                    (item) => versionKey(item.version) === value,
                  );
                  form.setFieldValue(
                    'runtimeEnvironment',
                    available.length === 1 ? available[0].id : undefined,
                  );
                }}
              />
              <Button
                type="primary"
                loading={running}
                disabled={
                  !createVersion ||
                  !!selectedRelease?.unavailableReason ||
                  environments.isPending
                }
                onClick={() => void createEnvironment()}
              >
                {choices.length
                  ? translate('ui.create_a_new_environment')
                  : translate('ui.create_an_environment')}
              </Button>
            </Space.Compact>
            <Form.Item
              name="runtimeEnvironment"
              noStyle
              rules={[
                {
                  required: true,
                  message: translate(
                    'ui.please_select_or_create_a_running_environment',
                  ),
                },
              ]}
            >
              {choices.length ? (
                <Select
                  style={{ width: '100%' }}
                  aria-label={translate('ui.existing_environments')}
                  placeholder={translate(
                    'ui.please_select_an_existing_environment',
                  )}
                  disabled={running}
                  showSearch
                  optionFilterProp="label"
                  options={choices.map((item) => {
                    const projects = item.projects
                      .map((project) => project.name)
                      .join('、');
                    const label = projects
                      ? t(
                          'ui.linked_project',
                          runtimeEnvironmentLabel(item, runtime),
                          projects,
                        )
                      : runtimeEnvironmentLabel(item, runtime);
                    return { value: item.id, label, title: label };
                  })}
                />
              ) : (
                <input type="hidden" />
              )}
            </Form.Item>
            {(environments.error || releases.error) && (
              <Alert
                showIcon
                type="error"
                message={(environments.error || releases.error)?.message}
              />
            )}
            {progress.error && (
              <Alert
                showIcon
                type="error"
                message={
                  progress.error.message ||
                  translate('ui.failed_to_access_environment_creation_progress')
                }
                action={
                  <Button size="small" onClick={() => void progress.refetch()}>
                    {translate('ui.retry')}
                  </Button>
                }
              />
            )}
            {task && task.status !== 'running' && (
              <Alert
                showIcon
                type={task.status === 'success' ? 'success' : 'error'}
                message={
                  task.status === 'success'
                    ? translate('ui.environment_created_and_selected')
                    : task.errorMsg ||
                      translate('ui.failed_to_create_environment')
                }
                action={
                  task.status !== 'success' && (
                    <Button
                      size="small"
                      onClick={() => useMessageBox.getState().show(task.taskId)}
                    >
                      {translate('ui.view_log')}
                    </Button>
                  )
                }
              />
            )}
          </Space>
        </Form.Item>
      )}
      {projectRoot && (
        <>
          {runtime === 'python' && (
            <Form.Item
              name="runtimeLaunch"
              label={translate('ui.start_mode')}
              rules={[
                { required: true },
                {
                  validator: (_, value) =>
                    value === 'uwsgi' && !supportsUwsgi
                      ? Promise.reject(
                          new Error(
                            translate(
                              'ui.uwsgi_supports_python_3_8_through_3_14',
                            ),
                          ),
                        )
                      : Promise.resolve(),
                },
              ]}
            >
              <Select
                options={[
                  {
                    value: 'command',
                    label: translate('ui.command_line_start'),
                  },
                  {
                    value: 'uwsgi',
                    label: supportsUwsgi ? 'uWSGI' : 'uWSGI（Python 3.8–3.14）',
                    disabled: !supportsUwsgi,
                  },
                  { value: 'gunicorn', label: 'Gunicorn' },
                ]}
              />
            </Form.Item>
          )}
          {runtime === 'nodejs' && (
            <>
              <Form.Item
                name="runtimeLaunch"
                label={translate('ui.start_mode')}
                rules={[{ required: true }]}
              >
                <Select
                  options={[
                    {
                      value: 'script',
                      label: translate('ui.run_package_json_script'),
                    },
                    { value: 'file', label: translate('ui.run_entry_files') },
                    {
                      value: 'command',
                      label: translate('ui.command_line_start'),
                    },
                  ]}
                />
              </Form.Item>
              <Form.Item
                name="runtimePackageManager"
                label={translate('ui.package_manager')}
                extra={
                  manifest.data?.packageManager
                    ? translate(
                        'ui.project_detected',
                        manifest.data.packageManager,
                      )
                    : undefined
                }
              >
                <Select
                  placeholder={manifest.data?.packageManager || 'npm'}
                  options={[
                    { value: 'npm', label: 'npm' },
                    { value: 'pnpm', label: 'pnpm' },
                    { value: 'yarn', label: 'Yarn' },
                  ]}
                />
              </Form.Item>
            </>
          )}
          {runtime === 'nodejs' && launch === 'script' && (
            <Form.Item
              name="runtimeScript"
              label={translate('ui.start_script')}
              rules={[{ required: true, whitespace: true }]}
            >
              <AutoComplete
                placeholder={translate('ui.like_what_start')}
                options={manifest.data?.scripts.map((value) => ({ value }))}
              />
            </Form.Item>
          )}
          {(runtime === 'go' ||
            runtime === 'dotnet' ||
            runtime === 'bun' ||
            ((runtime === 'nodejs' || runtime === 'java') &&
              launch === 'file') ||
            tomcat ||
            (runtime === 'python' && !autoPort)) && (
            <Form.Item
              label={
                tomcat
                  ? translate('ui.war_file')
                  : runtime === 'go'
                    ? translate('ui.project_implementation_documents')
                    : runtime === 'dotnet'
                      ? bi('DLL 入口文件', 'DLL Entry File')
                      : runtime === 'java'
                        ? translate('ui.jar_file')
                        : translate('ui.entry_file')
              }
              required={
                runtime !== 'go' && runtime !== 'dotnet' && runtime !== 'bun'
              }
            >
              <Space.Compact style={{ width: '100%' }}>
                <Form.Item
                  name={
                    runtime === 'python' ? 'runtimeEntryFile' : 'runtimeFile'
                  }
                  noStyle
                  getValueProps={
                    runtime === 'go'
                      ? (file?: string) => {
                          const path =
                            file && entryRoot
                              ? `${entryRoot.replace(/\/+$/, '')}/${file}`
                              : (file ?? '');
                          return { value: path, title: path };
                        }
                      : undefined
                  }
                  rules={[
                    {
                      required:
                        runtime !== 'go' &&
                        runtime !== 'dotnet' &&
                        runtime !== 'bun',
                      message:
                        runtime === 'java'
                          ? translate(
                              'ui.please_fill_in_the_relative_path_of_the',
                            )
                          : translate('ui.please_select_the_entry_file'),
                    },
                  ]}
                >
                  <Input
                    readOnly={
                      runtime !== 'java' &&
                      runtime !== 'dotnet' &&
                      runtime !== 'bun'
                    }
                    placeholder={
                      runtime === 'java'
                        ? translate(
                            'ui.for_example_target_app',
                            tomcat ? 'war' : 'jar',
                          )
                        : runtime === 'dotnet'
                          ? bi(
                              '选填，例如 MyApp.dll（也可直接在下方填启动命令）',
                              'Optional, e.g. MyApp.dll (or enter startup command below)',
                            )
                          : runtime === 'bun'
                            ? bi(
                                '选填，例如 index.ts（也可直接在下方填启动命令）',
                                'Optional, e.g. index.ts (or enter startup command below)',
                              )
                            : translate('ui.select_file_from_project_directory')
                    }
                  />
                </Form.Item>
                {canPickFile && (
                  <Button
                    icon={<FolderOpenOutlined />}
                    onClick={() => setSelectingEntry(true)}
                  >
                    {translate('ui.select_file')}
                  </Button>
                )}
                {(runtime === 'go' ||
                  runtime === 'dotnet' ||
                  runtime === 'bun') &&
                  goFile && (
                    <Button
                      onClick={() => {
                        if (runtime === 'go') {
                          selectGoFile('');
                        } else {
                          form.setFieldValue('runtimeFile', '');
                        }
                      }}
                    >
                      {translate('ui.clear_4')}
                    </Button>
                  )}
              </Space.Compact>
            </Form.Item>
          )}
          {tomcat && (
            <Form.Item
              name="runtimeEntry"
              label={translate('ui.access_path')}
              rules={[
                {
                  pattern: /^(?!\/ROOT\/?$)(?:\/|(?:\/[a-zA-Z0-9_-]+)+)$/,
                  message: translate('ui.please_fill_in_the_access_path_to_or'),
                },
              ]}
              extra={translate('ui.tomcat_container_uses_8080_port')}
            >
              <Input placeholder="/" maxLength={128} />
            </Form.Item>
          )}
          {(runtime === 'go' ||
            runtime === 'dotnet' ||
            runtime === 'bun' ||
            launch === 'command') && (
            <Form.Item
              name="runtimeCommand"
              label={
                runtime === 'go'
                  ? translate('ui.project_execution_orders')
                  : translate('ui.start_command')
              }
              rules={[
                {
                  required:
                    !(runtime === 'go' && goFile) &&
                    !(runtime === 'dotnet' && goFile) &&
                    !(runtime === 'bun' && goFile),
                  whitespace: true,
                },
              ]}
              extra={
                autoPort
                  ? translate('ui.please_start_the_service_and_listen_to_0')
                  : runtime === 'go'
                    ? translate('ui.go_files_are_compiled_and_run_by_default')
                    : translate(
                        'ui.the_command_is_executed_in_the_project_directory',
                      )
              }
            >
              <Input placeholder={commands[runtime]} maxLength={8192} />
            </Form.Item>
          )}
          {runtime === 'python' && !autoPort && (
            <Form.Item
              name="runtimeCallable"
              label={translate('ui.apply_object')}
              rules={[
                {
                  required: true,
                  whitespace: true,
                  pattern: /^[A-Za-z_]\w*$/,
                  message: translate(
                    'ui.please_fill_in_the_application_object_e_g',
                  ),
                },
              ]}
            >
              <Input
                placeholder={translate('ui.example_app_or_appliance')}
                maxLength={128}
              />
            </Form.Item>
          )}
          {selectingEntry && canPickFile && (
            <ProjectEntryPicker
              root={entryRoot || projectRoot}
              runtime={runtime}
              siteId={runtime === 'java' ? siteId : undefined}
              war={tomcat}
              onClose={() => setSelectingEntry(false)}
              onSelect={(file) => {
                if (runtime === 'python') {
                  form.setFieldsValue({
                    runtimeEntryFile: file,
                    runtimeCallable:
                      file.split('/').at(-1) === 'wsgi.py'
                        ? 'application'
                        : 'app',
                  });
                } else if (runtime === 'go') {
                  selectGoFile(file);
                } else if (runtime === 'dotnet') {
                  form.setFieldValue('runtimeFile', file);
                  const cur = String(
                    form.getFieldValue('runtimeCommand') ?? '',
                  ).trim();
                  if (!cur || cur === 'exec dotnet "$PROJECT_FILE"') {
                    form.setFieldValue(
                      'runtimeCommand',
                      'exec dotnet "$PROJECT_FILE"',
                    );
                  }
                } else if (runtime === 'bun') {
                  form.setFieldValue('runtimeFile', file);
                  const cur = String(
                    form.getFieldValue('runtimeCommand') ?? '',
                  ).trim();
                  if (!cur || cur === 'exec bun run "$PROJECT_FILE"') {
                    form.setFieldValue(
                      'runtimeCommand',
                      'exec bun run "$PROJECT_FILE"',
                    );
                  }
                } else {
                  form.setFieldValue('runtimeFile', file);
                }
                setSelectingEntry(false);
              }}
            />
          )}
          <Form.Item
            label={translate('ui.project_port')}
            required={!autoPort}
            htmlFor="runtimePort"
          >
            <Space wrap align="start">
              <Form.Item
                name="runtimePort"
                style={{ marginBottom: 0 }}
                dependencies={['runtimeExposePort']}
                rules={[
                  ({ getFieldValue }) => ({
                    required: !autoPort || !!getFieldValue('runtimeExposePort'),
                    type: 'number',
                    min: 1,
                    max: 65535,
                  }),
                ]}
              >
                <InputNumber
                  min={1}
                  max={65535}
                  precision={0}
                  placeholder={
                    autoPort ? translate('ui.automatic_recognition') : undefined
                  }
                />
              </Form.Item>
              <Flex gap="small" align="start">
                <label
                  htmlFor="runtimeHostPort"
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    height: token.controlHeight,
                  }}
                >
                  {translate('ui.project_host_port')}
                </label>
                <Form.Item
                  name="runtimeHostPort"
                  style={{ marginBottom: 0 }}
                  rules={[{ type: 'number', min: 1, max: 65535 }]}
                >
                  <InputNumber
                    min={1}
                    max={65535}
                    precision={0}
                    disabled={autoPort && !watchedRuntimePort}
                    placeholder={translate('ui.project_host_port_random')}
                  />
                </Form.Item>
              </Flex>
              <Form.Item
                name="runtimeExposePort"
                valuePropName="checked"
                noStyle
              >
                <Checkbox
                  style={{ height: token.controlHeight, alignItems: 'center' }}
                >
                  {translate('ui.project_allow_port')}
                </Checkbox>
              </Form.Item>
            </Space>
          </Form.Item>
          <Form.Item
            name="runtimeEnv"
            label={translate('ui.environmental_variables')}
            extra={
              tomcat
                ? translate('ui.sets_jvm_parameters_through_catalina_opts')
                : undefined
            }
          >
            <Input.TextArea
              placeholder={translate('ui.one_per_row')}
              autoSize={{ minRows: 2, maxRows: 6 }}
              maxLength={32768}
            />
          </Form.Item>
          <Form.Item
            name="runtimeAutoStart"
            label={translate('ui.start_on_the_switch')}
            valuePropName="checked"
            extra={translate('ui.starts_the_enabled_item_on_the_server')}
          >
            <Switch />
          </Form.Item>
        </>
      )}
    </>
  );
}
