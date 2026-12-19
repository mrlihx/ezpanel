import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useSectionRefresh } from '../../hooks/useSectionRefresh';
import {
  Alert,
  App,
  AutoComplete,
  Badge,
  Button,
  Card,
  Empty,
  Flex,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Tabs,
  Tag,
  Skeleton,
  Tooltip,
  Typography,
  Grid,
  type TableColumnsType,
} from 'antd';
import { ArrowUpOutlined } from '@ant-design/icons';
import { LayoutGrid, RotateCw, Search } from 'lucide-react';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  catalog,
  installApplication,
  updateApplication,
  checkApplicationUpdates,
  uninstallApplication,
  applicationService,
  applicationVersions,
  applicationSources,
  DEFAULT_GITHUB_MIRRORS,
  GITHUB_PROXY_PATTERN,
  runtimeVersionLabel,
  type Application,
  type Release,
} from '../../api/software';
import { listTasks } from '../../api/task';
import { registries } from '../../api/docker';
import { pluginStatusLabel, type Plugin } from '../../api/plugin';
import PluginsPage from '../plugins';
import { useMessageBox } from '../../stores/messageBox';
import { LOCAL_NODE_ID, useNodeStore } from '../../stores/node';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import SectionTabs from '../../components/SectionTabs';
import ApplicationSettings from './ApplicationSettings';
import RuntimeEnvironments from './RuntimeEnvironments';
import DatabaseInstances from './DatabaseInstances';
import { LAYOUT, SPACING } from '../../styles/tokens';
import './apps.css';
const categories: Record<string, string> = {
  web: translate('ui.runtimes'),
  database: translate('ui.databases_2'),
  tools: translate('ui.tools'),
};
type AppRow = Application & { plugin?: Plugin };
const runtimeApps = [
  'python',
  'nodejs',
  'go',
  'java',
  'tomcat',
  'bun',
  'dotnet',
];
export default function AppStorePage() {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const query = useQuery({
    queryKey: ['software-catalog'],
    queryFn: ({ signal }) => catalog(signal),
  });
  const running = useQuery({
    queryKey: ['software-tasks', 'running'],
    queryFn: ({ signal }) =>
      listTasks({ module: 'software', status: 'running' }, signal),
  });
  const activeTasks = running.data?.list ?? query.data?.activeTasks ?? [];
  const [params, setParams] = useSearchParams();
  const [view, setView] = useState('all');
  const [runtimeList, setRuntimeList] = useState<string>();
  const [serviceList, setServiceList] = useState<string>();
  const [keyword, setKeyword] = useState('');
  const [selected, setSelected] = useState<Application>();
  const [manualOperation, setManualOperation] = useState<{
    app: Application;
    action: 'install' | 'uninstall' | 'update';
    version?: string;
    environmentId?: string;
    instanceId?: string;
    newInstance?: boolean;
  }>();
  const [working, setWorking] = useState(false);
  const [confirmedMirror, setConfirmedMirror] = useState('');
  const manualVersions = useRef({ version: false, target: false });
  const [form] = Form.useForm<{
    confirmName: string;
    version: string;
    targetVersion: string;
    source: string;
    mirror: string;
    extensionMirror: string;
    githubProxy: string;
    registry: string;
    instanceName: string;
  }>();
  const requestedApp = query.data?.list.find(
    (item) => item.id === params.get('install'),
  );
  const settingsApp = query.data?.list.find(
    (item) => item.id === params.get('settings'),
  );
  const { section } = useParams();
  const navigate = useNavigate();
  const {
    tab: activeCategory,
    loading: navigationLoading,
    invalid,
    selectTab,
  } = useRoutedTab(
    'apps',
    '/apps',
    section,
    Object.keys(categories),
    {
      keys: ['tab'],
      tab: settingsApp?.category ?? requestedApp?.category ?? params.get('tab'),
    },
    !section &&
      query.isPending &&
      (params.has('install') || params.has('settings')),
  );
  useSectionRefresh(`${activeCategory}:${view}`, query.refetch);
  const applications = query.data?.list ?? [];
  const phpApps = applications.filter((app) => app.id.startsWith('php-'));
  const phpInstalled = phpApps.filter((app) => app.installed);
  const runtimeApp = applications.find((app) => app.id === runtimeList);
  const databaseApp = applications.find(
    (app) =>
      app.id === (serviceList ?? settingsApp?.id) &&
      app.category === 'database',
  );
  const taskFor = (id: string) =>
    activeTasks.find((task) =>
      id === 'php'
        ? task.resourceId.startsWith('php-')
        : task.resourceId === id,
    );
  const operation = useMemo<typeof manualOperation>(
    () =>
      manualOperation ??
      (requestedApp &&
      (runtimeApps.includes(requestedApp.id)
        ? requestedApp.installable
        : !requestedApp.installed ||
          Boolean(requestedApp.updateable && requestedApp.updateVersion))
        ? {
            app: requestedApp,
            action:
              requestedApp.installed && !runtimeApps.includes(requestedApp.id)
                ? ('update' as const)
                : ('install' as const),
            version: undefined,
          }
        : undefined),
    [manualOperation, requestedApp],
  );
  function setOperation(value: typeof manualOperation) {
    manualVersions.current = { version: false, target: false };
    setManualOperation(value);
    if (params.has('install')) {
      const next = new URLSearchParams(params);
      next.delete('install');
      setParams(next, { replace: true });
    }
  }
  function resetVersions() {
    manualVersions.current = { version: false, target: false };
    form.resetFields(['version', 'targetVersion']);
  }
  const source = Form.useWatch('source', form) ?? 'official';
  const mirror = Form.useWatch('mirror', form) ?? '';
  const registry = Form.useWatch('registry', form) ?? '';
  const sources = useQuery({
    queryKey: ['app-sources', operation?.app.id],
    queryFn: () => applicationSources(operation!.app.id),
    enabled: !!operation && operation.action !== 'uninstall',
  });
  const containerInstall = sources.data?.container === true;
  const phpInstall =
    operation?.action === 'install' && operation.app.id.startsWith('php-');
  const nodeSuffix =
    activeNodeId && activeNodeId !== LOCAL_NODE_ID ? `.${activeNodeId}` : '';
  const sourcePreference = `ezpanel.install-source${nodeSuffix}.${containerInstall ? 'docker' : operation?.app.id}`;
  const registryList = useQuery({
    queryKey: ['docker-registries'],
    queryFn: registries,
    enabled: !!operation && containerInstall && source === 'registry',
  });
  useEffect(() => {
    if (
      !operation ||
      !sources.data ||
      sources.isFetching ||
      operation.action === 'uninstall' ||
      form.isFieldTouched('source')
    )
      return;
    const { list, current, mirrors } = sources.data;
    const remember =
      operation.action === 'install' || operation.action === 'update';
    const previous = remember
      ? localStorage.getItem(`${sourcePreference}.type`)
      : null;
    const preferredSource = list.some((item) => item.value === previous)
      ? previous
      : current.source;
    const preferredMirror = remember
      ? localStorage.getItem(`${sourcePreference}.mirror`)
      : null;
    const preferredGithubProxy = remember
      ? localStorage.getItem(`${sourcePreference}.githubProxy`)
      : null;
    form.setFieldsValue({
      source: preferredSource ?? current.source,
      mirror:
        preferredMirror ||
        (current.source === 'custom' ? current.mirror : '') ||
        mirrors?.[0] ||
        '',
      registry: remember
        ? (localStorage.getItem(`${sourcePreference}.registry`) ?? '')
        : '',
      githubProxy:
        preferredGithubProxy ??
        (sources.data.githubProxy ? (current.githubProxy ?? '') : ''),
    });
  }, [sources.data, sources.isFetching, operation, form, sourcePreference]);
  const sourceReady =
    source === 'registry'
      ? !!registry.trim()
      : source !== 'custom' ||
        (/^https:\/\//.test(mirror.trim()) &&
          (containerInstall ||
            mirror.trim() === confirmedMirror ||
            (sources.data?.current.source === 'custom' &&
              mirror.trim() === sources.data.current.mirror)));
  const versionSource = containerInstall ? 'official' : source;
  const versionMirror = versionSource === 'custom' ? mirror.trim() : '';
  const versionKey = [
    'app-versions',
    operation?.app.id,
    versionSource,
    versionMirror,
  ];
  const versions = useQuery({
    queryKey: versionKey,
    queryFn: ({ signal }) =>
      applicationVersions(
        operation!.app.id,
        false,
        { source: versionSource, mirror: versionMirror },
        signal,
      ),
    enabled:
      !!operation &&
      operation.action !== 'uninstall' &&
      !!sources.data &&
      !sources.isFetching &&
      (containerInstall || sourceReady),
  });
  const releaseList = useMemo(() => {
    const rows = versions.data?.list ?? [];
    if (
      operation?.action !== 'install' ||
      source !== 'official' ||
      operation.app.id === 'java' ||
      !runtimeApps.includes(operation.app.id)
    )
      return rows;
    return [
      ...rows,
      ...(operation.app.installedVersions ?? [])
        .filter((version) => !rows.some((row) => row.version === version))
        .map((version): Release => ({
          version,
          source: '已有镜像',
          method: 'docker',
        })),
    ];
  }, [versions.data, operation, source]);
  const installVersionOptions = runtimeApps.includes(operation?.app.id ?? '')
    ? [...releaseList].sort((a, b) =>
        b.version.localeCompare(a.version, 'en', { numeric: true }),
      )
    : releaseList;
  const upgradeTarget = useMemo(() => {
    const app = operation?.app;
    const appVersion = app?.version;
    if (!app || !appVersion || !versions.data?.list.length) return undefined;
    const candidates = versions.data.list.filter((release) => {
      if (
        release.method === 'package' ||
        app.id === 'frp' ||
        app.id === 'syncthing'
      ) {
        return app.updateVersion
          ? release.version === app.updateVersion
          : release.version.localeCompare(appVersion, 'en', {
              numeric: true,
            }) > 0;
      }
      const current = appVersion.split('.');
      // PostgreSQL 10 起首段即主版本，9.x 仍以前两段区分。
      const branchLength =
        app.id === 'postgresql' && current[0] !== '9' ? 1 : 2;
      return (
        release.version.split('.').slice(0, branchLength).join('.') ===
          current.slice(0, branchLength).join('.') &&
        release.version.localeCompare(appVersion, 'en', { numeric: true }) > 0
      );
    });
    return [...candidates].sort((a, b) =>
      b.version.localeCompare(a.version, 'en', { numeric: true }),
    )[0];
  }, [versions.data, operation]);
  useEffect(() => {
    if (
      !operation ||
      operation.action === 'uninstall' ||
      sources.isFetching ||
      versions.isFetching ||
      form.getFieldValue('source') !== source ||
      (source === 'custom' && form.getFieldValue('mirror') !== mirror)
    )
      return;
    const patch: Record<string, string> = {};
    if (!manualVersions.current.version) {
      const value =
        operation.action === 'install'
          ? releaseList.find((release) => !release.unavailableReason)?.version
          : operation.app.version;
      if (value) patch.version = value;
    }
    const target = upgradeTarget;
    if (target && !manualVersions.current.target)
      patch.targetVersion = target.version;
    if (Object.keys(patch).length) form.setFieldsValue(patch);
  }, [
    operation,
    versions.data,
    upgradeTarget,
    form,
    sources.isFetching,
    versions.isFetching,
    source,
    mirror,
    releaseList,
  ]);
  const appBusy = (app: Application) =>
    working ||
    activeTasks.some(
      (task) =>
        task.resourceId === app.id ||
        ((app.id === 'mysql' || app.id === 'mariadb') &&
          (task.resourceId === 'mysql' || task.resourceId === 'mariadb')),
    );
  function closeLinkedSettings() {
    if (!params.has('settings')) return;
    const next = new URLSearchParams(params);
    next.delete('settings');
    next.delete('instance');
    setParams(next, { replace: true });
  }
  const current =
    query.data?.list.find((app) => app.id === selected?.id) ??
    selected ??
    (settingsApp?.category !== 'database' ? settingsApp : undefined) ??
    (requestedApp?.installed &&
    !requestedApp.updateVersion &&
    !runtimeApps.includes(requestedApp.id)
      ? requestedApp
      : undefined);
  const refresh = () => {
    for (const key of [
      'software-catalog',
      'sysinfo-summary',
      'website-env',
      'website-php-versions',
      'runtime-environments',
      'database-instances',
      'db-env',
    ])
      void client.invalidateQueries({ queryKey: [key] });
  };
  function openOperation(
    app: Application,
    action: 'install' | 'uninstall' | 'update',
    version?: string,
    options?: {
      environmentId?: string;
      instanceId?: string;
      newInstance?: boolean;
    },
  ) {
    if (
      action === 'uninstall' &&
      app.usedBySites &&
      app.usedBySites.length > 0
    ) {
      modal.warning({
        title: translate('ui.unable_to_uninstall', app.name),
        content: (
          <Space direction="vertical" size={8} style={{ width: '100%' }}>
            <div>
              {translate('ui.currently_there_is')}
              {app.usedBySites.length}
              {translate('ui.a_website_is_in_use')}
              {app.name}
              {translate('ui.could_not_directly_uninstall')}
            </div>
            <Space size={[4, 4]} wrap>
              {app.usedBySites.map((siteName) => (
                <Tag key={siteName} color="warning">
                  {siteName}
                </Tag>
              ))}
            </Space>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {translate('ui.please_switch_the_php_versions_of_these_websites')}
            </Typography.Text>
          </Space>
        ),
        okText: translate('ui.go_to_website_management'),
        cancelText: translate('ui.close_2'),
        okCancel: true,
        onOk: () => {
          setServiceList(undefined);
          setSelected(undefined);
          navigate('/websites');
        },
      });
      return;
    }
    form.resetFields();
    setConfirmedMirror('');
    setOperation({ app, action, version, ...options });
  }
  async function perform() {
    if (!operation) return;
    const { app, action } = operation;
    const values = await form.validateFields();
    const selection = {
      source: values.source,
      mirror: (values.source === 'registry'
        ? values.registry
        : values.mirror
      )?.trim(),
      extensionMirror: phpInstall ? values.extensionMirror : undefined,
      githubProxy: sources.data?.githubProxy
        ? (values.githubProxy?.trim() ?? '')
        : undefined,
    };
    setWorking(true);
    try {
      const result =
        action === 'update'
          ? await updateApplication(
              app.id,
              values.targetVersion,
              selection,
              operation.instanceId,
            )
          : action === 'install'
            ? await installApplication(
                app.id,
                values.version,
                selection,
                operation.newInstance
                  ? { newInstance: true, instanceName: values.instanceName }
                  : undefined,
              )
            : await uninstallApplication(
                app.id,
                values.confirmName === app.name
                  ? (app.confirmationName ?? app.name)
                  : values.confirmName,
                operation.environmentId,
              );
      if (action === 'install' || action === 'update') {
        localStorage.setItem(`${sourcePreference}.type`, selection.source);
        if (
          selection.mirror &&
          (selection.source === 'custom' || selection.source === 'registry')
        ) {
          const key = selection.source === 'registry' ? 'registry' : 'mirror';
          localStorage.setItem(`${sourcePreference}.${key}`, selection.mirror);
        }
        if (sources.data?.githubProxy) {
          if (selection.githubProxy) {
            localStorage.setItem(
              `${sourcePreference}.githubProxy`,
              selection.githubProxy,
            );
          } else {
            localStorage.removeItem(`${sourcePreference}.githubProxy`);
          }
        }
      }
      useMessageBox.getState().show(result.taskId);
      void client.invalidateQueries({ queryKey: ['software-tasks'] });
      setOperation(undefined);
      refresh();
    } finally {
      setWorking(false);
    }
  }
  function control(
    app: Application,
    action: 'start' | 'stop' | 'restart' | 'reload',
  ) {
    const text = {
      start: translate('ui.start'),
      stop: translate('ui.stop'),
      restart: translate('ui.restart'),
      reload: translate('ui.reload_configuration'),
    }[action];
    modal.confirm({
      title: translate('ui.confirm_action_on_target', text, app.name),
      content:
        action === 'reload' && app.id === 'supervisor'
          ? translate('ui.the_managed_process_with_a_change_in_configuration')
          : action === 'stop' || action === 'restart'
            ? translate('ui.services_that_rely_on_this_application_during_the')
            : undefined,
      onOk: async () => {
        setWorking(true);
        try {
          await applicationService(app.id, action);
          if (app.id === 'fail2ban')
            void client.invalidateQueries({
              queryKey: ['fail2ban-protection'],
            });
          message.success(
            action === 'reload' && app.id.startsWith('php-')
              ? translate('ui.launched_php_fpm_reloading')
              : translate('ui.operation_completed', text),
          );
          refresh();
        } finally {
          setWorking(false);
        }
      },
    });
  }
  function systemActions(app: AppRow) {
    return app.installed ? (
      <Space size={12}>
        {app.updateable && app.updateVersion && (
          <Button
            type="link"
            style={{ padding: 0 }}
            disabled={appBusy(app)}
            onClick={() => openOperation(app, 'update')}
          >
            {translate('ui.update')}
          </Button>
        )}
        {app.composeMissing && (
          <Button
            type="link"
            style={{ padding: 0 }}
            disabled={appBusy(app)}
            onClick={() =>
              modal.confirm({
                title: translate('ui.docker_compose'),
                onOk: async () => {
                  const result = await installApplication(app.id);
                  useMessageBox.getState().show(result.taskId);
                  void client.invalidateQueries({
                    queryKey: ['software-tasks'],
                  });
                  refresh();
                },
              })
            }
          >
            {translate('ui.compose')}
          </Button>
        )}
        <Button
          type="link"
          style={{ padding: 0 }}
          onClick={() => setSelected(app)}
        >
          {translate('ui.settings_2')}
        </Button>
        <Button
          type="link"
          style={{ padding: 0 }}
          danger
          disabled={!app.uninstallable || appBusy(app)}
          onClick={() => openOperation(app, 'uninstall')}
        >
          {translate('ui.uninstall')}
        </Button>
      </Space>
    ) : (
      <Tooltip title={app.reason}>
        <Button
          type="link"
          disabled={!app.installable || appBusy(app)}
          onClick={() => openOperation(app, 'install')}
        >
          {runtimeApps.includes(app.id)
            ? translate('ui.install_version')
            : translate('ui.install')}
        </Button>
      </Tooltip>
    );
  }
  function listActions(app: AppRow) {
    if (app.id === 'php') {
      return (
        <Button type="link" onClick={() => setServiceList('php')}>
          {app.installed
            ? translate('ui.version_management')
            : translate('ui.install_version')}
        </Button>
      );
    }
    if (app.category === 'database') {
      return app.instanceCount > 0 ? (
        <Button type="link" onClick={() => setServiceList(app.id)}>
          {translate('ui.case_management_2')}
        </Button>
      ) : (
        <Tooltip title={app.reason}>
          <Button
            type="link"
            disabled={!app.installable || appBusy(app)}
            onClick={() => openOperation(app, 'install')}
          >
            {translate('ui.new_instance')}
          </Button>
        </Tooltip>
      );
    }
    if (app.installed && runtimeApps.includes(app.id)) {
      return (
        <Button type="link" onClick={() => setRuntimeList(app.id)}>
          {translate('ui.environmental_management_2')}
        </Button>
      );
    }
    return systemActions(app);
  }
  const toolbar = (showCheckUpdates: boolean) => (
    <Space>
      {showCheckUpdates && (
        <Button
          loading={working}
          onClick={async () => {
            setWorking(true);
            try {
              const r = await checkApplicationUpdates('tools');
              void client.invalidateQueries({ queryKey: ['app-versions'] });
              refresh();
              const errors = r.list.filter((item) => item.notice);
              if (errors.length)
                modal.info({
                  title: translate(
                    'ui.part_of_the_software_could_not_update_the',
                  ),
                  content: errors.map((item) => (
                    <div key={item.id}>
                      {item.id}：{item.notice}
                    </div>
                  )),
                });
              else
                message.success(
                  translate(
                    'ui.checked_the_current_download_source_for_updates',
                  ),
                );
            } finally {
              setWorking(false);
            }
          }}
        >
          {translate('ui.check_for_updates')}
        </Button>
      )}
      <Button
        icon={<RotateCw size={16} strokeWidth={1.9} />}
        loading={query.isFetching}
        onClick={refresh}
        aria-label={translate('ui.refresh_application')}
        title={translate('ui.refresh_application')}
      />
    </Space>
  );
  const [
    nameColumn,
    versionColumn,
    descriptionColumn,
    ,
    statusColumn,
  ]: TableColumnsType<AppRow> = [
    {
      title: translate('ui.software_name'),
      key: 'name',
      className: 'app-catalog-name',
      render: (_, app) => {
        const name = <Typography.Text strong>{app.name}</Typography.Text>;
        return (
          <Space>
            <span className="apple-app-icon">
              <LayoutGrid size={15} strokeWidth={1.9} />
            </span>
            {app.id === 'php' ||
            (app.instanceCount > 0 && app.category === 'database') ? (
              <Button
                type="link"
                style={{ paddingInline: 0 }}
                onClick={() => setServiceList(app.id)}
              >
                {app.name}
              </Button>
            ) : app.installed && runtimeApps.includes(app.id) ? (
              <Button
                type="link"
                style={{ paddingInline: 0 }}
                onClick={() => setRuntimeList(app.id)}
              >
                {app.name}
              </Button>
            ) : app.installed && !app.plugin ? (
              <Button
                type="link"
                style={{ paddingInline: 0 }}
                onClick={() => setSelected(app)}
              >
                {app.name}
              </Button>
            ) : (
              name
            )}
          </Space>
        );
      },
    },
    {
      title: translate('ui.version'),
      key: 'version',
      className: 'app-catalog-version',
      render: (_, app) => {
        const displayVersion = (version: string) =>
          app.category === 'tools'
            ? (version.match(/^(?:\d+:)?(\d+(?:\.\d+)+)/)?.[1] ?? version)
            : runtimeVersionLabel(app.id, version);
        if (!app.installed)
          return app.version ? displayVersion(app.version) : '—';
        const versions =
          app.id === 'php'
            ? phpInstalled.map((branch) => ({
                key: branch.id,
                version: branch.version ?? branch.id.slice(4),
                updateVersion: branch.updateable
                  ? branch.updateVersion
                  : undefined,
              }))
            : (app.installedVersions?.length
                ? app.installedVersions
                : app.version
                  ? [app.version]
                  : []
              ).map((version) => ({
                key: version,
                version,
                updateVersion:
                  app.updateable && version === app.version
                    ? app.updateVersion
                    : undefined,
              }));
        if (!versions.length) return translate('ui.not_recognized');
        return (
          <Space wrap size={[4, 4]}>
            {versions.map(({ key, version, updateVersion }) => (
              <Tooltip
                key={key}
                title={
                  updateVersion &&
                  translate('ui.upgrade_to', displayVersion(updateVersion))
                }
              >
                <Tag
                  color={updateVersion ? 'red' : undefined}
                  icon={updateVersion ? <ArrowUpOutlined /> : undefined}
                  style={{ marginInlineEnd: 0 }}
                >
                  {displayVersion(version)}
                </Tag>
              </Tooltip>
            ))}
          </Space>
        );
      },
    },
    {
      title: translate('ui.description_2'),
      dataIndex: 'description',
      className: 'app-catalog-description',
      render: (description: string, app) =>
        app.plugin ? (
          <span className="app-plugin-description">{description}</span>
        ) : (
          description
        ),
    },
    {
      title: translate('ui.install_source'),
      key: 'source',
      className: 'app-catalog-source',
      render: (_, app) =>
        app.installed
          ? app.pkgManagerLabel ||
            app.pkgManager ||
            translate('ui.not_recognized')
          : '',
    },
    {
      title: translate('ui.status_3'),
      key: 'status',
      className: 'app-catalog-status',
      render: (_, app) => {
        const task = taskFor(app.id);
        if (task)
          return (
            <Button
              type="link"
              onClick={() => useMessageBox.getState().show(task.taskId)}
            >
              <Badge
                status="processing"
                text={
                  (
                    {
                      install: translate('ui.installing'),
                      update: translate('ui.updating'),
                      uninstall: translate('ui.uninstalling'),
                      switch: translate('ui.switching'),
                    } as Record<string, string>
                  )[task.action] ?? translate('ui.processing')
                }
              />
            </Button>
          );
        if (app.plugin) {
          const { runtimeStatus, runtimeError } = app.plugin;
          return (
            <Tooltip title={runtimeError}>
              <Badge
                status={
                  runtimeStatus === 'running'
                    ? 'success'
                    : runtimeStatus === 'failed'
                      ? 'error'
                      : 'default'
                }
                text={pluginStatusLabel[runtimeStatus] ?? runtimeStatus}
              />
            </Tooltip>
          );
        }
        if (app.category === 'database' && app.instanceCount) {
          const running = app.runningInstances ?? 0;
          return (
            <Badge
              status={running ? 'success' : 'default'}
              text={translate('ui.running', running)}
            />
          );
        }
        if (app.installed && runtimeApps.includes(app.id)) {
          const running = query.data?.projectRunningCounts[app.id] ?? 0;
          return (
            <Badge
              status={running ? 'success' : 'default'}
              text={translate('ui.running', running)}
            />
          );
        }
        return (
          <Tooltip title={app.reason}>
            <Badge
              status={
                app.id === 'php' &&
                phpInstalled.some((php) => php.running === true)
                  ? 'success'
                  : !app.installed
                    ? 'default'
                    : app.running === true
                      ? 'success'
                      : app.running === false
                        ? 'warning'
                        : 'processing'
              }
              text={
                app.id === 'php' && phpInstalled.length
                  ? translate(
                      'ui.running',
                      phpInstalled.filter((php) => php.running === true).length,
                    )
                  : !app.installed
                    ? translate('ui.not_installed')
                    : app.running === true
                      ? translate('ui.running_2')
                      : app.running === false
                        ? translate('ui.stopped')
                        : translate('ui.installed')
              }
            />
          </Tooltip>
        );
      },
    },
  ];
  const columnsByCategory: Record<string, TableColumnsType<AppRow>> = {
    web: [
      { ...nameColumn, title: translate('ui.runtimes') },
      { ...versionColumn, title: translate('ui.installed_version') },
      {
        title: translate('ui.number_of_environments'),
        key: 'instances',
        render: (_, app) =>
          app.id === 'php'
            ? phpInstalled.length
            : runtimeApps.includes(app.id)
              ? (app.instanceCount ?? 0)
              : Number(app.installed),
      },
      {
        title: translate('ui.instances_of_projects'),
        key: 'projects',
        render: (_, app) =>
          runtimeApps.includes(app.id)
            ? (query.data?.projectInstanceCounts?.[app.id] ?? 0)
            : '—',
      },
      descriptionColumn,
      statusColumn,
    ],
    database: [
      { ...nameColumn, title: translate('ui.database_services') },
      { ...versionColumn, title: translate('ui.deployed_version') },
      descriptionColumn,
      {
        title: translate('ui.number_of_instances'),
        key: 'instances',
        render: (_, app) => app.instanceCount,
      },
      { ...statusColumn, title: translate('ui.status_4') },
    ],
    tools: [
      { ...nameColumn, title: translate('ui.tools') },
      versionColumn,
      descriptionColumn,
      statusColumn,
    ],
  };
  if (invalid) return <RouteNotFound back="/apps" />;
  if (navigationLoading) return <Skeleton active />;
  return (
    <Space direction="vertical" size={SPACING.lg} style={{ width: '100%' }}>
      {query.error && (
        <Alert
          type="error"
          message={translate('ui.failed_to_apply_directory_reading')}
          description={query.error.message}
          action={
            <Button onClick={() => void query.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <SectionTabs
        activeKey={activeCategory}
        onChange={(key) => {
          void selectTab(key);
          setView('all');
        }}
        items={Object.entries(categories).map(([key, label]) => ({
          key,
          label,
        }))}
      />
      <PluginsPage
        renderList={(plugins, pluginActions, importApp) => {
          const rows: AppRow[] = applications.filter(
            (app) =>
              app.category === activeCategory &&
              app.id !== 'docker' &&
              !app.id.startsWith('php-'),
          );
          if (activeCategory === 'web' && phpApps.length > 0) {
            rows.unshift({
              ...phpApps[0],
              id: 'php',
              name: 'PHP',
              description: translate(
                'ui.runs_php_sites_like_wordpress_through_php_fpm',
              ),
              installed: phpInstalled.length > 0,
              installedVersions: phpInstalled.map(
                (app) => app.version ?? app.id.slice(4),
              ),
              version: null,
              running: null,
              updateVersion: phpInstalled.find(
                (app) => app.updateable && app.updateVersion,
              )?.updateVersion,
              updateable: true,
              reason: '',
            });
          } else if (activeCategory === 'tools') {
            rows.push(
              ...plugins.map((p) => ({
                id: `plugin:${p.id}`,
                name: p.name,
                description: p.description,
                category: 'tools',
                version: p.version,
                installed: true,
                instanceCount: 0,
                running: p.runtimeStatus === 'running',
                manageable: true,
                installable: false,
                uninstallable: true,
                reason: p.enabled ? '' : t('ui.not_enabled'),
                pkgManager: t('ui.imported_app'),
                plugin: p,
              })),
            );
          }
          return (
            <Card>
              <Flex
                justify="space-between"
                align="center"
                gap={SPACING.md}
                wrap
                style={{ marginBottom: SPACING.lg }}
              >
                <Tabs
                  size="small"
                  activeKey={view}
                  onChange={(next) => setView(next as typeof view)}
                  tabBarStyle={{ marginBottom: 0 }}
                  items={[
                    { key: 'all', label: translate('ui.all_statuss') },
                    { key: 'installed', label: translate('ui.installed') },
                    {
                      key: 'uninstalled',
                      label: translate('ui.not_installed'),
                    },
                    { key: 'upgradable', label: translate('ui.upgradeable') },
                  ]}
                />
                <Space wrap>
                  <Input
                    allowClear
                    prefix={<Search size={15} strokeWidth={1.9} />}
                    aria-label={translate('ui.search_applications')}
                    placeholder={translate(
                      'ui.search_for_application_name_or_description',
                    )}
                    value={keyword}
                    onChange={(e) => setKeyword(e.target.value)}
                    style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
                  />
                  {activeCategory === 'tools' && (
                    <Button onClick={importApp}>
                      {translate('ui.imported_app')}
                    </Button>
                  )}
                  {toolbar(activeCategory === 'tools')}
                </Space>
              </Flex>
              <ContentSizedTable<AppRow>
                key={activeCategory}
                className={
                  activeCategory === 'database'
                    ? 'app-database-catalog'
                    : undefined
                }
                fillColumn={
                  activeCategory === 'database' ? 'name' : 'description'
                }
                growColumns={
                  activeCategory === 'database' ? ['version'] : ['name']
                }
                size="middle"
                rowKey="id"
                loading={query.isPending}
                dataSource={rows.filter(
                  (app) =>
                    (view !== 'installed' ||
                      app.installed ||
                      app.instanceCount > 0 ||
                      !!taskFor(app.id)) &&
                    (view !== 'uninstalled' ||
                      (!app.installed && !app.instanceCount)) &&
                    (view !== 'upgradable' ||
                      (app.installed &&
                        app.updateable &&
                        !!app.updateVersion)) &&
                    `${app.name} ${app.id} ${app.description} ${app.installedVersions?.join(' ') ?? ''} ${app.version ?? ''}`
                      .toLowerCase()
                      .includes(keyword.toLowerCase()),
                )}
                pagination={{ defaultPageSize: 20, showSizeChanger: true }}
                locale={{
                  emptyText: (
                    <Empty
                      description={translate(
                        'ui.applications_not_eligible_at_this_time',
                      )}
                    />
                  ),
                }}
                columns={[
                  ...columnsByCategory[activeCategory],
                  {
                    title: translate('ui.actions_2'),
                    fixed: fixedActions,
                    render: (_, app) =>
                      app.plugin ? pluginActions(app.plugin) : listActions(app),
                  },
                ]}
              />
            </Card>
          );
        }}
      />
      {serviceList === 'php' && (
        <Modal
          open
          centered
          title={translate('ui.php_version_management')}
          width={LAYOUT.databaseModalWidth}
          onCancel={() => setServiceList(undefined)}
          footer={null}
        >
          <ContentSizedTable<AppRow>
            fillColumn="name"
            rowKey="id"
            pagination={false}
            dataSource={phpApps}
            columns={[
              {
                title: translate('ui.php_branch'),
                key: 'name',
                render: (_, app) => app.id.slice(4),
              },
              {
                title: translate('ui.installed_version'),
                key: 'version',
                render: (_, app) =>
                  app.installed && app.version ? (
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0 }}
                      title={translate('ui.click_to_check_for_updates')}
                      onClick={async () => {
                        await applicationVersions(app.id, true);
                        await client.invalidateQueries({
                          queryKey: ['software'],
                        });
                        void message.success(
                          translate('ui.checked_available_updates', app.name),
                        );
                      }}
                    >
                      {app.version}
                      {app.updateable && app.updateVersion
                        ? ` → ${app.updateVersion}`
                        : ''}
                    </Button>
                  ) : (
                    '—'
                  ),
              },
              statusColumn,
              {
                title: translate('ui.actions_2'),
                render: (_, app) => systemActions(app),
              },
            ]}
          />
        </Modal>
      )}
      {databaseApp && (
        <DatabaseInstances
          app={databaseApp}
          busy={appBusy(databaseApp)}
          initialInstance={
            settingsApp?.id === databaseApp.id
              ? params.get('instance') || 'default'
              : undefined
          }
          onClose={() => {
            setServiceList(undefined);
            closeLinkedSettings();
          }}
          onUpdate={(row) => {
            openOperation(
              {
                ...databaseApp,
                name: row.name,
                version: row.version,
                updateVersion: row.updateVersion,
              },
              'update',
              undefined,
              { instanceId: row.id },
            );
          }}
          onCreate={() =>
            openOperation(databaseApp, 'install', undefined, {
              newInstance: true,
            })
          }
        />
      )}
      {runtimeApp && (
        <RuntimeEnvironments
          app={runtimeApp}
          busy={appBusy(runtimeApp)}
          onClose={() => setRuntimeList(undefined)}
          onInstall={() => openOperation(runtimeApp, 'install')}
          onUninstall={(environment) =>
            openOperation(runtimeApp, 'uninstall', environment.version, {
              environmentId: environment.id,
            })
          }
        />
      )}
      {current && (
        <ApplicationSettings
          key={current.id}
          app={current}
          busy={appBusy(current)}
          control={(action) => control(current, action)}
          uninstall={() => {
            setSelected(undefined);
            openOperation(current, 'uninstall');
          }}
          onClose={() => {
            setSelected(undefined);
            if (params.has('install')) setParams({}, { replace: true });
            else closeLinkedSettings();
          }}
        />
      )}
      <Modal
        title={
          operation
            ? `${operation.action === 'install' ? translate('ui.install') : operation.action === 'update' ? translate('ui.update') : translate('ui.uninstall')} ${operation.app.name}${operation.version ? ` ${operation.version}` : ''}`
            : ''
        }
        open={!!operation}
        onCancel={() => {
          if (!working) setOperation(undefined);
        }}
        onOk={() => void perform()}
        confirmLoading={working}
        okText={
          operation?.action === 'uninstall'
            ? translate('ui.confirm_uninstall')
            : operation?.action === 'update'
              ? translate('ui.build_and_switch')
              : translate('ui.install_now')
        }
        okButtonProps={{
          danger: operation?.action === 'uninstall',
          disabled:
            operation?.action !== 'uninstall' &&
            (!sourceReady ||
              sources.isFetching ||
              !releaseList.some((item) => !item.unavailableReason) ||
              versions.isFetching ||
              (operation?.action === 'update' && !upgradeTarget)),
        }}
        destroyOnHidden
      >
        {operation && (
          <ApplicationSettingsForm
            form={form}

            colon={false}
            initialValues={{
              source: 'official',
              mirror: '',
              extensionMirror: 'default',
            }}
          >
            {operation.action !== 'uninstall' ? (
              <>
                {operation.newInstance && (
                  <Form.Item
                    label={translate('ui.instance_name')}
                    name="instanceName"
                  >
                    <Input
                      maxLength={100}
                      placeholder={translate('ui.autoname_if_empty')}
                    />
                  </Form.Item>
                )}
                <Form.Item
                  label={translate('ui.software_version')}
                  name="version"
                  rules={[
                    {
                      required: true,
                      message: translate(
                        'ui.please_select_the_version_to_install',
                      ),
                    },
                  ]}
                >
                  <Select
                    showSearch
                    optionFilterProp="label"
                    onChange={() => {
                      manualVersions.current.version = true;
                    }}
                    disabled={operation.action === 'update'}
                    loading={versions.isFetching}
                    placeholder={translate('ui.please_select_a_version')}
                    options={installVersionOptions.map((r) => ({
                      value: r.version,
                      disabled: !!r.unavailableReason,
                      label: containerInstall
                        ? [
                            runtimeVersionLabel(operation.app.id, r.version),
                            r.unavailableReason ||
                              r.platform ||
                              (r.source === '已有镜像'
                                ? t('ui.existing_image')
                                : undefined),
                          ]
                            .filter(Boolean)
                            .join(' · ')
                        : r.version,
                    }))}
                  />
                </Form.Item>
                {operation.action === 'update' && (
                  <Form.Item
                    name="targetVersion"
                    label={translate('ui.update_target')}
                    rules={[{ required: true }]}
                  >
                    <Select
                      onChange={() => {
                        manualVersions.current.target = true;
                      }}
                      options={
                        upgradeTarget
                          ? [
                              {
                                value: upgradeTarget.version,
                                label: upgradeTarget.version,
                              },
                            ]
                          : []
                      }
                      placeholder={translate(
                        'ui.no_new_version_of_the_same_series_was',
                      )}
                    />
                  </Form.Item>
                )}
                <Form.Item
                  label={translate('ui.download_source')}
                  name="source"
                  rules={[{ required: true }]}
                >
                  <Select
                    loading={sources.isFetching}
                    options={sources.data?.list}
                    onChange={(value) => {
                      if (!containerInstall) resetVersions();
                      else if (
                        value === 'custom' &&
                        !form.getFieldValue('mirror')
                      )
                        form.setFieldValue(
                          'mirror',
                          sources.data?.mirrors?.[0] ?? '',
                        );
                    }}
                  />
                </Form.Item>
                {source === 'custom' && (
                  <Form.Item
                    label={
                      containerInstall
                        ? translate('ui.accelerate_address')
                        : translate('ui.download_directory')
                    }
                    name="mirror"
                    rules={[
                      { required: true },
                      {
                        pattern: /^https:\/\//,
                        message: translate('ui.please_enter_https_address'),
                      },
                    ]}
                    extra={
                      containerInstall
                        ? translate(
                            'ui.you_can_select_the_acceleration_address_saved_in',
                          )
                        : operation.app.id === 'mariadb'
                          ? translate(
                              'ui.the_directory_must_contain_a_motorb_version_source',
                            )
                          : translate(
                              'ui.the_directory_shall_include_the_corresponding_software_source',
                            )
                    }
                  >
                    {containerInstall ? (
                      <AutoComplete
                        style={{ width: '100%' }}
                        options={sources.data?.mirrors?.map((address) => ({
                          value: address,
                        }))}
                        placeholder="https://mirror.example.com"
                      />
                    ) : (
                      <Input
                        placeholder="https://mirror.example.com/releases/"
                        onChange={() => {
                          setConfirmedMirror('');
                          resetVersions();
                        }}
                      />
                    )}
                  </Form.Item>
                )}
                {source === 'registry' && (
                  <Form.Item
                    label={translate('ui.warehouse_address')}
                    name="registry"
                    rules={[{ required: true, whitespace: true }]}
                    extra={translate(
                      'ui.ports_and_path_prefixes_are_available_and_the',
                    )}
                  >
                    <AutoComplete
                      style={{ width: '100%' }}
                      options={registryList.data
                        ?.filter((item) => !item.hasPassword)
                        .map((item) => ({ value: item.address }))}
                      placeholder="registry.example.com:5000"
                    />
                  </Form.Item>
                )}
                {sources.data?.githubProxy && (
                  <Form.Item
                    label={translate('ui.github_accelerate_address')}
                    name="githubProxy"
                    rules={[
                      {
                        pattern: GITHUB_PROXY_PATTERN,
                        message: translate('ui.please_enter_https_address'),
                      },
                    ]}
                    extra={translate('ui.github_accelerate_tip')}
                  >
                    <AutoComplete
                      allowClear
                      style={{ width: '100%' }}
                      options={(
                        sources.data.githubMirrors ?? [
                          ...DEFAULT_GITHUB_MIRRORS,
                        ]
                      ).map((address) => ({
                        value: address,
                      }))}
                      filterOption={false}
                      placeholder={DEFAULT_GITHUB_MIRRORS[0]}
                    />
                  </Form.Item>
                )}
                {phpInstall && (
                  <Form.Item
                    label={translate('ui.extension_mirror')}
                    name="extensionMirror"
                    rules={[{ required: true }]}
                  >
                    <Select
                      showSearch
                      optionFilterProp="label"
                      loading={sources.isFetching}
                      options={sources.data?.extensionMirrors}
                    />
                  </Form.Item>
                )}
                {source === 'custom' && !containerInstall && (
                  <Form.Item className="application-settings-actions">
                    <Button
                      onClick={() =>
                        void form
                          .validateFields(['source', 'mirror'])
                          .then((values) =>
                            setConfirmedMirror(values.mirror.trim()),
                          )
                      }
                    >
                      {translate('ui.get_version')}
                    </Button>
                  </Form.Item>
                )}
                {sources.error && (
                  <Alert
                    type="error"
                    message={sources.error.message}
                    action={
                      <Button onClick={() => void sources.refetch()}>
                        {translate('ui.retry')}
                      </Button>
                    }
                  />
                )}
                {versions.data?.notice && (
                  <Alert type="warning" message={versions.data.notice} />
                )}
                {!containerInstall && (
                  <Form.Item label={translate('ui.version_directory_2')}>
                    <Button
                      size="small"
                      loading={versions.isFetching}
                      disabled={!sourceReady}
                      onClick={() =>
                        void applicationVersions(operation.app.id, true, {
                          source,
                          mirror:
                            source === 'custom' ? mirror?.trim() : undefined,
                        })
                          .then((data) => client.setQueryData(versionKey, data))
                          .catch((e) =>
                            message.error(
                              e instanceof Error
                                ? e.message
                                : translate(
                                    'ui.could_not_refresh_the_version_catalog',
                                  ),
                            ),
                          )
                      }
                    >
                      {translate('ui.refresh_version_directory')}
                    </Button>
                  </Form.Item>
                )}
                {versions.error && (
                  <Alert type="error" message={versions.error.message} />
                )}
                {operation.action === 'update' && (
                  <Alert
                    type="info"
                    message={
                      operation.app.id.startsWith('php-')
                        ? translate(
                            'ui.validate_new_versions_of_php_fpm_and_extensions',
                          )
                        : operation.app.category === 'database' &&
                            operation.app.id !== 'memcached'
                          ? translate(
                              'ui.the_upgrade_requires_the_maintenance_window_an_old',
                            )
                          : translate(
                              'ui.a_new_version_is_being_prepared_in_the',
                            )
                    }
                  />
                )}
              </>
            ) : (
              <>
                <Alert
                  type="warning"
                  message={
                    operation.environmentId
                      ? translate(
                          'ui.this_removes_the_runtime_docker_images_and_other',
                        )
                      : operation.app.id === 'rsync'
                        ? translate(
                            'ui.uninstalling_will_stop_receiving_services_and_keep_tasks',
                          )
                        : translate(
                            'ui.uninstalling_will_stop_the_service_configure_maintain_the',
                          )
                  }
                  style={{ marginBottom: SPACING.lg }}
                />
                <Form.Item
                  name="confirmName"
                  label={translate('ui.software_name')}
                  extra={translate(
                    'ui.enter_confirm_uninstall',
                    operation.app.name,
                  )}
                  rules={[
                    { required: true },
                    {
                      validator: (_, value) =>
                        value === operation.app.name
                          ? Promise.resolve()
                          : Promise.reject(
                              new Error(
                                translate(
                                  'ui.the_software_name_must_match_exactly',
                                ),
                              ),
                            ),
                    },
                  ]}
                >
                  <Input autoComplete="off" />
                </Form.Item>
              </>
            )}
          </ApplicationSettingsForm>
        )}
      </Modal>
    </Space>
  );
}
