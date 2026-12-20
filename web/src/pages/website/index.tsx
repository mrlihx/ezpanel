import { bi, t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Popover,
  Empty,
  Flex,
  Input,
  Modal,
  Skeleton,
  Space,
  Tooltip,
  Typography,
  type TableColumnsType,
  Grid,
} from 'antd';
import { Plus, RotateCw, Settings, Terminal } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import ContentSizedTable from '../../components/ContentSizedTable';
import ApplicationInstallGuide from '../../components/ApplicationInstallGuide';
import { request } from '../../api/client';
import ResourceActions, {
  useResourceActions,
} from '../../plugins/ResourceActions';
import {
  deleteWebsite,
  environment,
  website,
  websiteColumns,
  saveWebsiteColumns,
  saveWebsite,
  websites,
  type SiteInput,
  type Website,
} from '../../api/website';
import SectionTabs from '../../components/SectionTabs';
import { SiteWAFConfigModal } from '../waf/GlobalSettings';
import TaskDrawer from '../../components/TaskDrawer';
import { removeCachedRows } from '../../utils/removeCachedRows';
import BackupsModal from '../../components/BackupsModal';
import InlineRemark from '../../components/InlineRemark';
import WebsiteStatus from './WebsiteStatus';
import { LAYOUT, MONO_FONT, SPACING } from '../../styles/tokens';
import type { SiteDatabaseInput } from './SiteForm';
import { PhpAddModal, PhpSettingsModal } from './PhpProjectDialogs';
import { executableProjectDialogs } from './ExecutableProjectDialogs';
import { NodeAddModal, NodeSettingsModal } from './NodeProjectDialogs';
import { PythonAddModal, PythonSettingsModal } from './PythonProjectDialogs';
import { ProxyAddModal, ProxySettingsModal } from './ProxyProjectDialogs';
import PhpCliModal from './PhpCliModal';
import ApplicationServiceControl from '../apps/ApplicationServiceControl';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import { formatSize } from '../../utils/format';
import './website.css';
const errorText = (e: unknown) =>
  e instanceof Error ? e.message : translate('ui.request_failed');
const projectLabels = {
  php: translate('ui.php_projects'),
  proxy: translate('ui.reverse_proxy'),
  go: translate('ui.go_projects'),
  python: translate('ui.python_projects'),
  nodejs: translate('ui.node_js_projects'),
  java: translate('ui.java_projects'),
  dotnet: bi('.NET 项目', '.NET Projects'),
  bun: bi('Bun 项目', 'Bun Projects'),
};

const runtimeNames: Partial<Record<Website['projectType'], string>> = {
  go: 'Go',
  python: 'Python',
  nodejs: 'Node.js',
  java: 'Java',
  dotnet: '.NET',
  bun: 'Bun',
};

const projectDialogs = {
  php: { add: PhpAddModal, settings: PhpSettingsModal },
  go: executableProjectDialogs('go', 'Go'),
  nodejs: { add: NodeAddModal, settings: NodeSettingsModal },
  java: executableProjectDialogs('java', 'Java'),
  dotnet: executableProjectDialogs('dotnet', '.NET'),
  bun: executableProjectDialogs('bun', 'Bun'),
  python: { add: PythonAddModal, settings: PythonSettingsModal },
  proxy: { add: ProxyAddModal, settings: ProxySettingsModal },
};

export default function WebsitePage() {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const navigate = useNavigate();
  const pluginActions = useResourceActions('sites');
  const location = useLocation();
  const client = useQueryClient();
  const { message, modal } = App.useApp();
  const [searchParams] = useSearchParams();
  const { section, siteId, siteTab } = useParams();
  const route = useRoutedTab(
    'websites',
    '/websites',
    section,
    Object.keys(projectLabels),
    {
      keys: ['projectType'],
      tab: searchParams.get('projectType'),
    },
  );
  const projectType = route.tab as Website['projectType'];
  const addTitle = translate('ui.add_3', projectLabels[projectType]);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [keyword, setKeyword] = useState('');
  const [adding, setAdding] = useState<Website['projectType']>();
  const [wafSite, setWafSite] = useState<{ id: string; name: string }>();
  const [openedSettings, setSettings] = useState<{
    id: string;
    projectType: Website['projectType'];
    tab?: string;
  }>();
  const linkedSite = useQuery({
    queryKey: ['website', siteId],
    queryFn: () => website(siteId!),
    enabled: !!siteId && !route.invalid,
  });
  const settings = siteId
    ? {
        id: siteId,
        projectType: linkedSite.data?.projectType ?? projectType,
        tab: siteTab,
      }
    : openedSettings;
  useEffect(() => {
    const id = location.state?.openWebsiteSettings;
    if (typeof id !== 'string' || route.invalid || route.loading) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setSettings({ id, projectType, tab: 'runtime' });
      // 消费跨页打开请求，避免刷新或浏览器返回时再次打开窗口。
      void navigate(location.pathname + location.search, {
        replace: true,
        state: null,
      });
    });
    return () => {
      active = false;
    };
  }, [location, navigate, projectType, route.invalid, route.loading]);
  const AddProjectModal = adding ? projectDialogs[adding].add : undefined;
  const ProjectSettingsModal = settings
    ? projectDialogs[settings.projectType].settings
    : undefined;
  const [deleting, setDeleting] = useState<Website>();
  const [backups, setBackups] = useState<Website>();
  const [phpCliOpen, setPhpCliOpen] = useState(false);
  const [deleteFiles, setDeleteFiles] = useState(false);
  const [confirmName, setConfirmName] = useState('');
  const [error, setError] = useState('');
  const [pending, setPending] = useState(false);
  const [task, setTask] = useState<{
    id: string;
    title: string;
    kind: 'install' | 'delete' | 'backup';
  }>();
  const [closedTask, setClosedTask] = useState<string>();
  const env = useQuery({
    queryKey: ['website-env'],
    queryFn: environment,
  });
  const columnSettings = useQuery({
    queryKey: ['website-columns'],
    queryFn: websiteColumns,
    staleTime: Infinity,
  });
  const [columnDraft, setColumnDraft] = useState<string[]>();
  const [columnsOpen, setColumnsOpen] = useState(false);
  const [columnsSaving, setColumnsSaving] = useState(false);
  const columnOptions = [
    { value: 'name', label: translate('ui.website_name') },
    { value: 'status', label: translate('ui.status_3') },
    { value: 'backups', label: translate('ui.backup_2') },
    { value: 'root', label: translate('ui.root_directory') },
    { value: 'traffic', label: translate('ui.day_traffic') },
    { value: 'remark', label: translate('ui.notes') },
    { value: 'php', label: translate('ui.runtimes') },
    { value: 'ssl', label: translate('ui.ssl_certificate_2') },
    { value: 'actions', label: translate('ui.actions_2'), disabled: true },
  ];
  const visible =
    columnSettings.data?.columns ?? columnOptions.map((item) => item.value);
  const list = useQuery({
    queryKey: ['websites', page, size, keyword, projectType],
    queryFn: ({ signal }) => websites(page, size, keyword, signal, projectType),
    enabled: !!env.data?.installed && !route.invalid && !route.loading,
  });
  const refresh = () => {
    void client.invalidateQueries({ queryKey: ['backups'] });
    void client.invalidateQueries({ queryKey: ['security-firewall'] });
    void client.invalidateQueries({ queryKey: ['software-catalog'] });
    void client.invalidateQueries({ queryKey: ['runtime-environments'] });
    void env.refetch();
    if (env.data?.installed) void list.refetch();
  };
  const install = () => {
    if (env.data?.activeTaskId)
      setTask({
        id: env.data.activeTaskId,
        title: translate('ui.install_openresty'),
        kind: 'install',
      });
    else navigate('/apps?install=openresty');
  };
  const create = async (values: SiteInput, database?: SiteDatabaseInput) => {
    setPending(true);
    setError('');
    let ports = '';
    let notice = '';
    try {
      const site = await saveWebsite(undefined, values);
      ports = site.firewallPorts?.join('、') ?? '';
      notice = site.enabled
        ? translate('ui.site_added')
        : translate(
            'ui.item_added_save_startup_configuration_in_running_settings',
          );
    } catch (e) {
      setError(errorText(e));
      setPending(false);
      return;
    }
    // 站点已提交，后续数据库失败按部分成功处理，避免重新创建同一站点。
    if (database) {
      const { serverId, ...data } = database;
      try {
        await request(
          `/api/db/servers/${encodeURIComponent(serverId)}/databases`,
          {
            method: 'POST',
            data,
            silentError: true,
          },
        );
        void message.success(
          ports
            ? translate(
                'ui.sites_and_databases_created_configured_tcp_release_rules',
                ports,
              )
            : translate('ui.site_and_database_created'),
        );
      } catch (e) {
        modal.warning({
          title: translate('ui.site_created_database_created_failed'),
          content: translate(
            'ui.sites_are_kept_please_continue_to_create_on',
            errorText(e),
          ),
          okText: translate('ui.okay_3'),
        });
      }
    } else {
      void message.success(
        ports
          ? translate('ui.configured_tcp_release_rules', notice, ports)
          : notice,
      );
    }
    setAdding(undefined);
    setPending(false);
    refresh();
  };
  const remove = async () => {
    if (!deleting) return;
    setPending(true);
    setError('');
    try {
      const deletedId = deleting.id;
      const result = await deleteWebsite(deletedId, deleteFiles, confirmName);
      setDeleting(undefined);
      if (result.taskId)
        setTask({
          id: result.taskId,
          title: translate('ui.delete_website_and_its_directory'),
          kind: 'delete',
        });
      else {
        await removeCachedRows<Website>(
          client,
          ['websites'],
          (row) => row.id === deletedId,
        );
        void message.success(
          translate('ui.site_configuration_deleted_directory_maintained'),
        );
        void client.invalidateQueries({
          queryKey: ['software-catalog'],
          refetchType: 'none',
        });
        void client.invalidateQueries({
          queryKey: ['runtime-environments'],
          refetchType: 'none',
        });
      }
    } catch (e) {
      setError(errorText(e));
    } finally {
      setPending(false);
    }
  };
  const columns: TableColumnsType<Website> = [
    {
      key: 'name',
      title: translate('ui.website_name'),
      dataIndex: 'name',
      className: 'website-list-name',
      ellipsis: true,
      render: (_, row) => (
        <Tooltip title={row.domains.join('、')}>
          <Button
            type="link"
            style={{
              padding: 0,
              maxWidth: '100%',
              overflow: 'hidden',
              textOverflow: 'ellipsis',
            }}
            onClick={() =>
              setSettings({ id: row.id, projectType: row.projectType })
            }
          >
            {row.name}
          </Button>
        </Tooltip>
      ),
    },
    {
      key: 'status',
      title: translate('ui.status_3'),
      render: (_, row) => (
        <WebsiteStatus
          site={row}
          manageable={!!env.data?.manageable}
          onSettings={() =>
            setSettings({
              id: row.id,
              projectType: row.projectType,
              tab: 'runtime',
            })
          }
          onChanged={refresh}
        />
      ),
    },
    {
      key: 'backups',
      title: translate('ui.backup_2'),
      render: (_, row) => (
        <Button
          type="link"
          style={{ padding: 0 }}
          onClick={() => setBackups(row)}
        >
          {row.backupCount > 0
            ? translate('ui.grandpa', row.backupCount)
            : translate('ui.no_backup')}
        </Button>
      ),
    },
    {
      key: 'root',
      title: translate('ui.root_directory'),
      className: 'website-list-root',
      ellipsis: true,
      render: (_, row) =>
        row.root ? (
          <Tooltip title={row.root}>
            <Typography.Link
              onClick={() =>
                navigate(`/files?path=${encodeURIComponent(row.root)}`)
              }
            >
              {row.root}
            </Typography.Link>
          </Tooltip>
        ) : (
          <Tooltip
            title={row.proxyRoutes
              .map((rule) => `${rule.path} → ${rule.target}`)
              .join('\n')}
          >
            —
          </Tooltip>
        ),
    },
    {
      key: 'traffic',
      title: translate('ui.day_traffic'),
      render: (_, row) => (
        <Tooltip
          title={
            row.trafficNotice ||
            translate('ui.statistics_the_daily_response_byte_in_the_existing')
          }
        >
          {formatSize(row.dailyTraffic)}
        </Tooltip>
      ),
    },
    {
      key: 'remark',
      title: translate('ui.notes'),
      dataIndex: 'remark',
      className: 'website-list-remark',
      render: (_, row) => (
        <InlineRemark
          value={row.remark}
          label={translate('ui.edit_remarks', row.name)}
          maxLength={512}
          onSave={async (remark) => {
            await request(
              `/api/websites/${encodeURIComponent(row.id)}/remark`,
              {
                method: 'PUT',
                data: { remark },
              },
            );
            await client.invalidateQueries({ queryKey: ['websites'] });
          }}
        />
      ),
    },
    {
      key: 'php',
      title: translate('ui.runtimes'),
      render: (_, row) => (
        <Typography.Link
          onClick={() =>
            setSettings({
              id: row.id,
              projectType: row.projectType,
              tab: row.runtimeVersion
                ? 'runtime'
                : row.type === 'proxy'
                  ? 'proxy'
                  : 'php',
            })
          }
        >
          {row.runtimeLaunch === 'tomcat'
            ? row.runtimeVersion
            : runtimeNames[row.projectType]
              ? row.runtimeVersion
                ? `${runtimeNames[row.projectType]} ${row.runtimeVersion}`
                : '—'
              : row.type === 'proxy'
                ? projectLabels[row.projectType]
                : row.phpVersion || translate('ui.pure_static')}
        </Typography.Link>
      ),
    },
    {
      key: 'ssl',
      title: translate('ui.ssl_certificate_2'),
      render: (_, row) => (
        <Tooltip
          title={
            row.sslExpireAt
              ? translate(
                  'ui.expires',
                  new Date(row.sslExpireAt).toLocaleString(),
                )
              : ''
          }
        >
          <Typography.Link
            type={row.sslEnabled ? undefined : 'warning'}
            onClick={() =>
              setSettings({
                id: row.id,
                projectType: row.projectType,
                tab: 'ssl',
              })
            }
          >
            {row.sslEnabled
              ? translate('ui.deployed')
              : translate('ui.not_deployed')}
          </Typography.Link>
        </Tooltip>
      ),
    },
    {
      key: 'actions',
      title: translate('ui.actions_2'),
      fixed: fixedActions,
      render: (_, row) => (
        <Space size="small">
          <Button
            type="link"
            style={{ padding: 0 }}
            onClick={() => setWafSite({ id: row.id, name: row.name })}
          >
            WAF
          </Button>
          <Button
            type="link"
            style={{ padding: 0 }}
            onClick={() =>
              setSettings({ id: row.id, projectType: row.projectType })
            }
          >
            {translate('ui.settings_2')}
          </Button>
          <Button
            type="link"
            danger
            style={{ padding: 0 }}
            disabled={!env.data?.manageable}
            onClick={() => {
              setDeleting(row);
              setDeleteFiles(false);
              setConfirmName('');
              setError('');
            }}
          >
            {translate('ui.delete_3')}
          </Button>
          <ResourceActions items={pluginActions(row.id, row.name)} />
        </Space>
      ),
    },
  ];
  const errorAlert = error && (
    <Alert
      type="error"
      showIcon
      closable
      onClose={() => setError('')}
      message={translate('ui.operation_failed')}
      description={
        <pre
          style={{
            fontFamily: MONO_FONT,
            whiteSpace: 'pre-wrap',
            maxHeight: LAYOUT.errorMaxHeight,
            overflow: 'auto',
          }}
        >
          {error}
        </pre>
      }
      style={{ marginBottom: SPACING.lg }}
    />
  );
  if (route.invalid) return <RouteNotFound back="/websites" />;
  if (route.loading) return <Skeleton active />;
  return (
    <>
      <SectionTabs
        activeKey={projectType}
        style={{ marginBottom: SPACING.lg }}
        onChange={(key) => {
          setSettings(undefined);
          void route.selectTab(key);
          setPage(1);
        }}
        items={Object.entries(projectLabels).map(([key, label]) => ({
          key,
          label,
        }))}
      />
      {env.isError && env.data && (
        <Alert
          type="warning"
          showIcon
          message={translate(
            'ui.environmental_status_refreshing_failed_showing_last_test_results',
          )}
          description={errorText(env.error)}
          style={{ marginBottom: SPACING.lg }}
        />
      )}
      {env.isPending ? (
        <Skeleton active />
      ) : env.isError && !env.data ? (
        <Alert
          type="error"
          showIcon
          message={translate('ui.openresty_environment_test_failed')}
          description={errorText(env.error)}
          action={
            <Button onClick={() => void env.refetch()}>
              {translate('ui.retest')}
            </Button>
          }
        />
      ) : !env.data?.installed ? (
        <ApplicationInstallGuide
          name="OpenResty"
          install={install}
          onDetect={() => void env.refetch()}
          installText={
            env.data?.activeTaskId
              ? translate('ui.view_installation_progress')
              : undefined
          }
        />
      ) : (
        <>
          {!env.data.manageable && (
            <Alert
              type="warning"
              showIcon
              message={translate('ui.current_openretty_unmanageable')}
              description={translate(
                'ui.installations_or_unknown_services_that_are_not_managed',
              )}
              style={{ marginBottom: SPACING.lg }}
            />
          )}
          {env.data.activeTaskId && (
            <Alert
              type="info"
              message={translate('ui.openresty_installation_is_ongoing')}
              action={
                <Button
                  onClick={() =>
                    setTask({
                      id: env.data.activeTaskId!,
                      title: translate('ui.install_openresty'),
                      kind: 'install',
                    })
                  }
                >
                  {translate('ui.view_progress')}
                </Button>
              }
              style={{ marginBottom: SPACING.lg }}
            />
          )}
          {list.isError && (
            <Alert
              type="error"
              message={translate('ui.failed_to_refresh_list_of_sites')}
              description={errorText(list.error)}
              action={
                <Button onClick={() => void list.refetch()}>
                  {translate('ui.retry')}
                </Button>
              }
              style={{ marginBottom: SPACING.lg }}
            />
          )}
          {!adding && !deleting && errorAlert}
          <Card>
            <Flex
              justify="space-between"
              gap={SPACING.md}
              wrap
              style={{ marginBottom: SPACING.lg }}
            >
              <Space wrap>
                <Button
                  type="primary"
                  icon={<Plus size={16} strokeWidth={2} />}
                  disabled={!env.data.manageable}
                  onClick={() => {
                    setError('');
                    setAdding(projectType);
                  }}
                >
                  {addTitle}
                </Button>
                {projectType === 'php' && (
                  <Button
                    icon={<Terminal size={16} strokeWidth={1.9} />}
                    disabled={!env.data.manageable}
                    onClick={() => setPhpCliOpen(true)}
                  >
                    PHP CLI
                  </Button>
                )}
                <ApplicationServiceControl
                  app={env.data.application}
                  disabled={!!env.data.activeTaskId}
                  onUninstall={() => navigate('/apps')}
                  onChanged={refresh}
                />
              </Space>
              <Space wrap>
                <Input.Search
                  placeholder={translate('ui.search_for_name_or_domain')}
                  allowClear
                  onSearch={(value) => {
                    setKeyword(value);
                    setPage(1);
                  }}
                  style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
                />
                <Button
                  aria-label={translate('ui.refresh_sites')}
                  icon={<RotateCw size={16} strokeWidth={1.9} />}
                  loading={list.isFetching}
                  onClick={refresh}
                />
                <Popover
                  trigger="click"
                  placement="bottomRight"
                  open={columnsOpen}
                  onOpenChange={(value) => {
                    setColumnsOpen(value);
                    if (value) setColumnDraft(visible);
                  }}
                  content={
                    <Space direction="vertical" style={{ width: 180 }}>
                      <Checkbox.Group
                        options={columnOptions}
                        value={columnDraft ?? visible}
                        onChange={(values) =>
                          setColumnDraft([
                            ...new Set([...(values as string[]), 'actions']),
                          ])
                        }
                        style={{
                          display: 'flex',
                          flexDirection: 'column',
                          gap: SPACING.sm,
                        }}
                      />
                      {columnSettings.isError && (
                        <Alert
                          type="error"
                          message={columnSettings.error.message}
                        />
                      )}
                      <Space>
                        <Button
                          size="small"
                          onClick={() =>
                            setColumnDraft(
                              columnOptions.map((item) => item.value),
                            )
                          }
                        >
                          {translate('ui.select_all')}
                        </Button>
                        <Button
                          size="small"
                          type="primary"
                          loading={columnsSaving}
                          onClick={async () => {
                            setColumnsSaving(true);
                            try {
                              const result = await saveWebsiteColumns([
                                ...new Set([
                                  ...(columnDraft ?? visible),
                                  'actions',
                                ]),
                              ]);
                              client.setQueryData(['website-columns'], result);
                              setColumnsOpen(false);
                            } catch (e) {
                              setError(errorText(e));
                            } finally {
                              setColumnsSaving(false);
                            }
                          }}
                        >
                          {translate('ui.apply_2')}
                        </Button>
                      </Space>
                    </Space>
                  }
                >
                  <Button
                    aria-label={translate('ui.show_columns')}
                    title={translate('ui.show_columns')}
                    icon={<Settings size={16} strokeWidth={1.9} />}
                  />
                </Popover>
              </Space>
            </Flex>
            <ContentSizedTable<Website>
              fillColumn={
                projectType === 'proxy'
                  ? ['name', 'remark']
                  : ['root', 'name', 'remark']
              }
              growColumns={['name', 'remark']}
              rowKey="id"
              loading={list.isPending}
              dataSource={list.data?.list ?? []}
              locale={{
                emptyText: list.isError ? (
                  translate('ui.list_load_failed_try_again')
                ) : (
                  <Empty description={translate('ui.no_site_added_yet')} />
                ),
              }}
              pagination={{
                current: page,
                pageSize: size,
                total: list.data?.total ?? 0,
                showSizeChanger: true,
                onChange: (next, count) => {
                  setPage(next);
                  setSize(count);
                },
              }}
              columns={columns.filter(
                (column) =>
                  column.key === 'actions' ||
                  visible.includes(String(column.key)),
              )}
            />
          </Card>
        </>
      )}
      {AddProjectModal && (
        <AddProjectModal
          pending={pending}
          error={errorAlert}
          onClose={() => {
            setAdding(undefined);
            setError('');
          }}
          onCreate={(values, database) => void create(values, database)}
        />
      )}
      <Modal
        title={translate('ui.remove_site')}
        open={!!deleting}
        onCancel={() => {
          if (!pending) setDeleting(undefined);
        }}
        closable={!pending}
        keyboard={!pending}
        maskClosable={false}
        cancelButtonProps={{ disabled: pending }}
        onOk={() => void remove()}
        okButtonProps={{
          danger: true,
          disabled: confirmName !== deleting?.name,
        }}
        confirmLoading={pending}
        destroyOnHidden
      >
        {errorAlert}
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Text>
            {translate('ui.delete_8')}
            {deleting?.name}
            {translate(
              'ui.the_openresty_configuration_and_certificate_are_available_on',
            )}
          </Typography.Text>
          <Checkbox
            checked={deleteFiles}
            disabled={!deleting?.canDeleteFiles}
            onChange={(event) => setDeleteFiles(event.target.checked)}
          >
            {translate('ui.remove_site_directory')}
          </Checkbox>
          {!deleting?.canDeleteFiles && (
            <Typography.Text type="secondary">
              {deleting?.deleteFilesDisabledReason}
            </Typography.Text>
          )}
          {deleteFiles && (
            <Alert
              type="warning"
              message={translate(
                'ui.the_directory_is_permanently_deleted_if_the_directory',
              )}
            />
          )}
          <Typography.Text>
            {translate('ui.enter_a_website_name')}
            {deleting?.name}
            {translate('ui.confirmed_deleted')}
            {deleteFiles
              ? translate('ui.sites_and_directorys')
              : translate('ui.site_configuration_reserve_directory')}
            。
          </Typography.Text>
          <Input
            aria-label={translate('ui.confirmation_of_website_name')}
            placeholder={translate(
              'ui.enter_the_full_website_name_confirmation',
            )}
            value={confirmName}
            onChange={(event) => setConfirmName(event.target.value)}
          />
        </Space>
      </Modal>
      {settings && ProjectSettingsModal && (
        <ProjectSettingsModal
          key={`${settings.id}:${settings.tab ?? ''}`}
          id={settings.id}
          initialTab={settings.tab}
          manageable={!!env.data?.manageable}
          onClose={() => {
            setSettings(undefined);
            if (siteId) {
              void navigate(
                {
                  pathname: `/websites/${projectType}`,
                  search: location.search,
                },
                { replace: true },
              );
            }
          }}
          onChanged={refresh}
        />
      )}
      {backups && (
        <BackupsModal
          key={backups.id}
          title={translate('ui.web_site_backup', backups.name)}
          scope={{ kind: 'site', websiteId: backups.id }}
          allowCreate={!!backups.root}
          createDisabledReason={translate(
            'ui.this_reverse_proxy_site_has_no_local_directory',
          )}
          onClose={() => setBackups(undefined)}
          onStarted={(id) =>
            setTask({
              id,
              title: translate('ui.backup_website'),
              kind: 'backup',
            })
          }
        />
      )}
      {phpCliOpen && <PhpCliModal onClose={() => setPhpCliOpen(false)} />}
      <SiteWAFConfigModal
        siteId={wafSite?.id}
        siteName={wafSite?.name}
        open={wafSite != null}
        onClose={() => setWafSite(undefined)}
      />
      {task && (
        <TaskDrawer
          key={task.id}
          taskId={task.id}
          title={task.title}
          open={closedTask !== task.id}
          watchWhenClosed={task.kind === 'delete'}
          onClose={() => {
            if (task.kind === 'delete') setClosedTask(task.id);
            else setTask(undefined);
          }}
          onSettled={(finished) => {
            if (task.kind !== 'delete') {
              refresh();
              return;
            }
            const result = finished.result as { siteDeleted?: boolean } | null;
            if (finished.status === 'success' || result?.siteDeleted) {
              void removeCachedRows<Website>(
                client,
                ['websites'],
                (row) => row.id === finished.resourceId,
              );
              void client.invalidateQueries({
                queryKey: ['software-catalog'],
                refetchType: 'none',
              });
              void client.invalidateQueries({
                queryKey: ['runtime-environments'],
                refetchType: 'none',
              });
            }
          }}
          onRetry={
            task.kind === 'install'
              ? () => {
                  setTask(undefined);
                  install();
                }
              : undefined
          }
        />
      )}
    </>
  );
}
