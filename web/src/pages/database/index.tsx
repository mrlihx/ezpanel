import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useState } from 'react';
import {
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
  Navigate,
} from 'react-router-dom';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Empty,
  Checkbox,
  Popover,
  Tooltip,
  type TableColumnsType,
  Form,
  Flex,
  Input,
  Modal,
  Select,
  Skeleton,
  Space,
  Tag,
  Typography,
  Grid,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { RotateCw, Settings, Trash2 } from 'lucide-react';
import ContentSizedTable from '../../components/ContentSizedTable';
import ApplicationInstallGuide from '../../components/ApplicationInstallGuide';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import SectionTabs from '../../components/SectionTabs';
import ApplicationServiceControl from '../apps/ApplicationServiceControl';
import RootPasswordModal from './RootPasswordModal';
import BackupsModal from '../../components/BackupsModal';
import RemoteDatabases from './RemoteDatabases';
import DeleteDatabaseModal from './DeleteDatabaseModal';
import TrashModal from '../file/TrashModal';
import { request } from '../../api/client';
import ResourceActions, {
  useResourceActions,
} from '../../plugins/ResourceActions';
import {
  databaseCatalog,
  databaseList,
  environment,
  servers,
  userList,
  type Database,
  type DBUser,
  type Server,
} from '../../api/database';
import TaskDrawer from '../../components/TaskDrawer';
import { LAYOUT, SPACING } from '../../styles/tokens';
import ServerForm from './ServerForm';
import NoSQL from './NoSQL';
import PostgresPage from './PostgresPage';
import SqlitePage from './SqlitePage';
import DatabaseInstanceControl from './DatabaseInstanceControl';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useDatabaseRowSelection } from './useDatabaseRowSelection';
import { useDatabaseSelection } from './useDatabaseSelection';
import DatabasePassword from './DatabasePassword';
import InlineRemark from '../../components/InlineRemark';
import CreateDatabaseModal from './CreateDatabaseModal';
import DatabaseAccessModal from './DatabaseAccessModal';
import DatabasePasswordModal from './DatabasePasswordModal';
import DatabaseImportModal from './DatabaseImportModal';
import PhpMyAdminButton from './PhpMyAdminButton';
import DatabaseBatchModal, {
  type DatabaseBatchAction,
} from './DatabaseBatchModal';
import DatabaseSelectAll from './DatabaseSelectAll';
import DatabaseInstancesStatus from './DatabaseInstancesStatus';
import TableBackupModal from './TableBackupModal';
type Operation = { kind: 'database' | 'user' | 'password'; user?: DBUser };
export default function DatabasePage() {
  const { engine: requested, section } = useParams();
  const route = useRoutedTab(
    'databases',
    '/databases',
    requested,
    ['mysql', 'postgresql', 'mongodb', 'redis', 'sqlite'],
    { keys: ['instance'] },
  );
  const engine = route.tab;
  if (requested === 'memcached')
    return <Navigate to="/apps/database" replace />;
  if (
    route.invalid ||
    (section && (engine !== 'mysql' || !['users', 'backups'].includes(section)))
  )
    return <RouteNotFound back="/databases" />;
  if (route.loading) return <Skeleton active />;
  return (
    <SectionTabs
      activeKey={engine}
      onChange={route.selectTab}
      destroyOnHidden
      items={[
        { key: 'mysql', label: 'MySQL', children: <MySQLPage /> },
        {
          key: 'postgresql',
          label: 'PostgreSQL',
          children: <PostgresPage />,
        },
        {
          key: 'mongodb',
          label: 'MongoDB',
          children: <NoSQL engine="mongodb" />,
        },
        { key: 'redis', label: 'Redis', children: <NoSQL engine="redis" /> },
        { key: 'sqlite', label: 'SQLite', children: <SqlitePage /> },
      ]}
    />
  );
}

function MySQLPage() {
  const pluginActions = useResourceActions('databases');
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const { message, modal } = App.useApp();
  const [keyword, setKeyword] = useState('');
  const [batchAction, setBatchAction] = useState<
    DatabaseBatchAction | 'backup'
  >('access');
  const [batchModal, setBatchModal] = useState<{
    action: DatabaseBatchAction;
    serverId: string;
    databases: Database[];
    recyclable: boolean;
  }>();
  const [serverForm, setServerForm] = useState<{
    server?: Server;
  }>();
  const [credentials, setCredentials] = useState(false);
  const client = useQueryClient();
  const [remoteOpen, setRemoteOpen] = useState(false);
  const [trashOpen, setTrashOpen] = useState(false);
  const [tableBackupTarget, setTableBackupTarget] = useState<{
    serverId: string;
    database: string;
  }>();
  const [deleting, setDeleting] = useState<{
    name: string;
    serverId: string;
  }>();
  const [databaseSettings, setDatabaseSettings] = useState<{
    kind: 'access' | 'password';
    database: Database & { _serverId?: string };
  }>();
  const columnOptions = [
    { value: 'name', label: translate('ui.database_name') },
    { value: 'username', label: translate('ui.username') },
    { value: 'password', label: translate('ui.password') },
    { value: 'backups', label: translate('ui.backup_2') },
    { value: 'location', label: translate('ui.database_location') },
    { value: 'remark', label: translate('ui.notes') },
    { value: 'actions', label: translate('ui.actions_2'), disabled: true },
  ];
  const columns = useQuery({
    queryKey: ['database-columns'],
    queryFn: () => request<{ columns: string[] }>('/api/db/columns'),
  });
  const visible =
    columns.data?.columns ?? columnOptions.map((item) => item.value);
  const [columnsSaving, setColumnsSaving] = useState(false);
  const navigate = useNavigate();
  const location = useLocation();
  const { section } = useParams();
  const [params] = useSearchParams();
  const tab = section ?? 'databases';
  const backupFilter =
    tab === 'backups' ? (params.get('database') ?? undefined) : undefined;
  function setTab(next: string, database?: string, serverId?: string) {
    const query = new URLSearchParams(location.search);
    if (database) query.set('database', database);
    else query.delete('database');
    if (serverId) query.set('serverId', serverId);
    else query.delete('serverId');
    const search = query.toString();
    const pathname =
      next === 'databases' ? '/databases/mysql' : `/databases/mysql/${next}`;
    if (
      `${pathname}${search ? `?${search}` : ''}` !==
      location.pathname + location.search
    )
      void navigate({ pathname, search });
  }
  const [importDatabase, setImportDatabase] = useState<{
    name: string;
    serverId: string;
    serverName: string;
  }>();
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [op, setOp] = useState<Operation>();
  const [form] = Form.useForm();
  const [confirmation, setConfirmation] = useState<{
    title: string;
    name: string;
    warning: string;
    run: () => Promise<unknown>;
  }>();
  const [confirmName, setConfirmName] = useState('');
  const [busy, setBusy] = useState(false);
  const [task, setTask] = useState<{
    id: string;
    title: string;
    removedDatabase?: { serverId: string; name: string };
  }>();
  const env = useQuery({
    queryKey: ['db-env'],
    queryFn: environment,
  });
  const list = useQuery({ queryKey: ['db-servers'], queryFn: servers });
  const { selected, setSid } = useDatabaseSelection('mysql', list.data);
  const [allMode, setAllMode] = useState(true);
  const mysqlLabel = (s: Server) =>
    s.local && !s.instanceId ? 'MySQL' : s.name.replace(/^本机\s+/, '');
  const localApplication = env.data?.application;
  const dockerInstance =
    selected?.instanceId ??
    (selected?.local &&
    localApplication?.installed &&
    localApplication.pkgManager === 'Docker'
      ? 'default'
      : undefined);
  const id = selected?.id;
  const backupServerId = params.get('serverId') ?? id;
  const backupServer = list.data?.find(
    (server) => server.id === backupServerId,
  );
  const canCreateBackup =
    !!backupServer &&
    (!!backupServer.containerClient || !!env.data?.backupClientInstalled);
  const targetServers = allMode
    ? (list.data ?? []).filter((s) => s.running !== false)
    : selected && selected.running !== false
      ? [selected]
      : [];
  type DatabaseRow = Database & { _serverId?: string; _location?: string };
  type CatalogRow = Database & { instanceId: string };
  const serverIds = targetServers.map((server) => server.id);
  const catalog = useQuery({
    queryKey: ['db-databases', 'catalog', serverIds, page, size, keyword],
    queryFn: ({ signal }) =>
      databaseCatalog<Database>(
        'mysql',
        serverIds,
        page,
        size,
        keyword,
        signal,
      ),
    enabled: serverIds.length > 0,
  });
  const pageDatabases: DatabaseRow[] = (catalog.data?.list ?? []).map(
    (row) => ({
      ...row,
      _serverId: row.instanceId,
      _location: mysqlLabel(
        targetServers.find((server) => server.id === row.instanceId)!,
      ),
    }),
  );
  const rowKey = (row: DatabaseRow) => row._serverId + ':' + row.name;
  const {
    selected: selectedDBs,
    selectedRows: selectedDatabases,
    setSelected: setSelectedDBs,
  } = useDatabaseRowSelection(pageDatabases, rowKey);
  const removeDatabaseRow = (removed: { serverId: string; name: string }) =>
    removeCachedRows<CatalogRow>(
      client,
      ['db-databases', 'catalog'],
      (row) => row.instanceId === removed.serverId && row.name === removed.name,
    );
  const databases = {
    data: pageDatabases,
    isLoading: catalog.isLoading,
    error:
      catalog.error ??
      (catalog.data?.failed.length
        ? new Error(
            catalog.data.failed
              .map(
                (item) =>
                  (list.data?.find((server) => server.id === item.instanceId)
                    ?.name ?? item.instanceId) +
                  '：' +
                  item.message,
              )
              .join('；'),
          )
        : null),
    dataUpdatedAt: catalog.dataUpdatedAt,
    refetch: catalog.refetch,
  };
  const [previousId, setPreviousId] = useState(id);
  if (previousId !== id) {
    setPreviousId(id);
    setDeleting(undefined);
    setDatabaseSettings(undefined);
    setBatchModal(undefined);
    setImportDatabase(undefined);
    setOp(undefined);
    setPage(1);
    setSelectedDBs([]);
  }
  const users = useQuery({
    queryKey: ['db-users', id],
    queryFn: () => userList(id!),
    enabled: !!id && selected?.running !== false && tab === 'users',
  });
  const grants = useQuery({
    queryKey: ['db-grant-targets', id],
    queryFn: () => databaseList(id!),
    enabled: !!id && selected?.running !== false && op?.kind === 'user',
  });
  const refresh = () => {
    void client.invalidateQueries({ queryKey: ['database-trash'] });
    void list.refetch();
    void env.refetch();
    if (id && selected?.running !== false) void databases.refetch();
    if (id && selected?.running !== false && tab === 'users')
      void users.refetch();
    void client.invalidateQueries({ queryKey: ['backups'] });
  };
  const perform = async (job: () => Promise<unknown>, reload = true) => {
    setBusy(true);
    try {
      await job();
      if (reload) refresh();
    } finally {
      setBusy(false);
    }
  };
  const confirm = (
    title: string,
    name: string,
    warning: string,
    run: () => Promise<unknown>,
  ) => {
    setConfirmName('');
    setConfirmation({ title, name, warning, run });
  };
  const submit = async () => {
    const values = await form.validateFields();
    await perform(async () => {
      await request(
        `/api/db/servers/${id}/users${op?.kind === 'password' ? '/password' : ''}`,
        {
          method: op?.kind === 'password' ? 'PUT' : 'POST',
          data: {
            ...values,
            ...(op?.user
              ? { username: op.user.username, host: op.user.host }
              : {}),
          },
        },
      );
      setOp(undefined);
    });
  };
  const openOperation = (operation: Operation) => {
    form.resetFields();
    form.setFieldsValue({
      host: 'localhost',
      privilege: 'readonly',
      ...operation.user,
    });
    setOp(operation);
  };
  const batchServerId = selectedDatabases[0]?._serverId ?? id;
  const batchServer = list.data?.find((server) => server.id === batchServerId);
  const canBackup =
    !!batchServer?.containerClient || !!env.data?.backupClientInstalled;
  const openBatch = () => {
    if (!selectedDatabases.length || !batchServerId) return;
    if (selectedDatabases.length > 100) {
      message.error(translate('ui.select_up_to_100_databases_per_operation'));
      return;
    }
    if (
      selectedDatabases.some((database) => database._serverId !== batchServerId)
    ) {
      void message.warning(
        translate('ui.please_select_a_database_under_the_same_mysql'),
      );
      return;
    }
    if (batchAction !== 'backup') {
      setBatchModal({
        action: batchAction,
        serverId: batchServerId,
        databases: selectedDatabases,
        recyclable:
          !!batchServer?.containerClient || !!env.data?.clientInstalled,
      });
      return;
    }
    modal.confirm({
      title: translate(
        'ui.back_up_the_selected_databases',
        selectedDatabases.length,
      ),
      content: translate('ui.creates_a_local_backup_in_order_which_can'),
      onOk: () =>
        perform(async () => {
          const result = await request<{ taskId: string }>(
            `/api/db/servers/${encodeURIComponent(batchServerId)}/backups/batch`,
            {
              method: 'POST',
              data: {
                databases: selectedDatabases.map((database) => database.name),
              },
            },
          );
          setTask({
            id: result.taskId,
            title: translate('ui.batch_backup_database'),
          });
          setSelectedDBs([]);
        }),
    });
  };
  const databaseColumns: TableColumnsType<DatabaseRow> = [
    {
      key: 'name',
      title: translate('ui.database_name'),
      dataIndex: 'name',
      width: 180,
      ellipsis: true,
    },
    {
      key: 'username',
      title: translate('ui.username'),
      dataIndex: 'username',
      width: 150,
      ellipsis: true,
      render: (value: string, row) =>
        value ? (
          <Typography.Text
            title={
              row.localAccess
                ? translate('ui.local_server', value)
                : `${value}@${(row.userHosts ?? [row.userHost]).join('、')}`
            }
            copyable
          >
            {value}
          </Typography.Text>
        ) : (
          translate('ui.not_recorded')
        ),
    },
    {
      key: 'password',
      title: translate('ui.password'),
      width: 210,
      render: (_, row) => {
        const rowSid = (row as DatabaseRow)._serverId ?? id!;
        return (
          <DatabasePassword
            key={`${rowSid}:${row.name}:${databases.dataUpdatedAt}`}
            serverId={rowSid}
            name={row.name}
            recorded={row.hasPassword}
          />
        );
      },
    },
    {
      key: 'backups',
      title: translate('ui.backup_2'),
      width: 160,
      render: (_, row) => {
        const rowSid = row._serverId ?? id;
        const rowSrv =
          list.data?.find((item) => item.id === rowSid) ?? selected;
        return (
          <Space size={SPACING.xs}>
            <Button
              type="link"
              style={{ padding: 0 }}
              disabled={row.system}
              onClick={() => setTab('backups', row.name, rowSid)}
            >
              {row.backupCount > 0
                ? translate('ui.backup', row.backupCount)
                : translate('ui.no_backup')}
            </Button>
            {!row.system && rowSrv && (
              <>
                <Typography.Text type="secondary" aria-hidden="true">
                  |
                </Typography.Text>
                <Button
                  type="link"
                  style={{ padding: 0 }}
                  onClick={() =>
                    setImportDatabase({
                      name: row.name,
                      serverId: rowSrv.id,
                      serverName: rowSrv.name,
                    })
                  }
                >
                  {translate('ui.import_2')}
                </Button>
              </>
            )}
          </Space>
        );
      },
    },
    {
      key: 'location',
      title: translate('ui.database_location'),
      width: 190,
      ellipsis: true,
      render: (_, row) =>
        (row as Database & { _location?: string })._location ||
        (selected ? mysqlLabel(selected) : 'MySQL'),
    },
    {
      key: 'remark',
      title: translate('ui.notes'),
      width: 200,
      render: (_, row) => {
        const rowSid = (row as DatabaseRow)._serverId ?? id;
        return row.system ? (
          translate('ui.system_database')
        ) : (
          <InlineRemark
            value={row.remark || ''}
            label={translate('ui.edit_remarks', row.name)}
            maxLength={512}
            onSave={async (value) => {
              await request(
                `/api/db/servers/${rowSid}/databases/${encodeURIComponent(row.name)}/metadata`,
                {
                  method: 'PUT',
                  data: { remark: value },
                },
              );
              await client.invalidateQueries({
                queryKey: ['db-databases'],
              });
            }}
          />
        );
      },
    },
    {
      key: 'actions',
      title: translate('ui.actions_2'),
      width: 220,
      fixed: fixedActions,
      render: (_, row) => {
        const rowSid = (row as DatabaseRow)._serverId ?? id!;
        return (
          <Space size="small">
            <PhpMyAdminButton serverId={rowSid} database={row.name} />
            <Button
              type="link"
              style={{ padding: 0 }}
              disabled={!row.username || row.system}
              onClick={() =>
                setDatabaseSettings({ kind: 'access', database: row })
              }
            >
              {translate('ui.permissions_2')}
            </Button>
            <Button
              type="link"
              style={{ padding: 0 }}
              disabled={!row.username || row.system}
              onClick={() =>
                setDatabaseSettings({ kind: 'password', database: row })
              }
            >
              {translate('ui.change_password_2')}
            </Button>
            <Button
              type="link"
              style={{ padding: 0 }}
              disabled={row.system}
              onClick={() =>
                setTableBackupTarget({ serverId: rowSid, database: row.name })
              }
            >
              {translate('ui.table_backup')}
            </Button>
            <Button
              type="link"
              danger
              style={{ padding: 0 }}
              disabled={row.system}
              onClick={() => setDeleting({ name: row.name, serverId: rowSid })}
            >
              {translate('ui.delete_3')}
            </Button>
            <ResourceActions items={pluginActions(rowSid, row.name, 'mysql')} />
          </Space>
        );
      },
    },
  ];
  const queryError =
    list.error ??
    env.error ??
    (tab === 'users' ? users.error : databases.error);
  const needsInstallation =
    !!env.data &&
    !env.data.localInstalled &&
    !!list.data &&
    list.data.length === 0;
  const activeInstallTask = env.data?.activeTaskId;
  return (
    <>
      {queryError && (
        <Alert
          showIcon
          type="error"
          message={
            queryError instanceof Error
              ? queryError.message
              : translate('ui.could_not_read')
          }
          action={<Button onClick={refresh}>{translate('ui.retry')}</Button>}
        />
      )}
      {needsInstallation ? (
        <ApplicationInstallGuide
          name="MySQL"
          install={
            activeInstallTask
              ? () =>
                  setTask({
                    id: activeInstallTask,
                    title: translate('ui.install_mysql'),
                  })
              : 'mysql'
          }
          installText={
            activeInstallTask
              ? translate('ui.view_installation_progress')
              : undefined
          }
          onDetect={refresh}
          extra={
            <Button onClick={() => setRemoteOpen(true)}>
              {translate('ui.add_remote_database')}
            </Button>
          }
        />
      ) : (
        <div style={{ minHeight: 500 }}>
          <Card style={{ marginBottom: SPACING.lg }}>
            <Flex justify="space-between" align="center" gap={SPACING.md} wrap>
              <Space wrap>
                <Button
                  type="primary"
                  disabled={!id || selected?.running === false}
                  onClick={() => {
                    setTab('databases');
                    openOperation({ kind: 'database' });
                  }}
                >
                  {translate('ui.add_database')}
                </Button>
                <Button
                  disabled={
                    !id ||
                    selected?.running === false ||
                    ((!selected?.local || !!dockerInstance) &&
                      selected?.username !== 'root')
                  }
                  onClick={() => setCredentials(true)}
                >
                  {translate('ui.root_password')}
                </Button>

                <Button onClick={() => setRemoteOpen(true)}>
                  {translate('ui.remote_database_2')}
                </Button>
                <Button
                  icon={<Trash2 size={15} strokeWidth={1.9} />}
                  onClick={() => setTrashOpen(true)}
                >
                  {translate('ui.trash')}
                </Button>
                {allMode && list.data && list.data.length > 1 ? (
                  <DatabaseInstancesStatus
                    engine="mysql"
                    instances={list.data.map((server) => ({
                      id: server.id,
                      name: mysqlLabel(server),
                      version: server.version,
                      running: server.local
                        ? (server.running ?? !!localApplication?.running)
                        : server.running,
                      instanceId:
                        server.instanceId ??
                        (server.local &&
                        localApplication?.pkgManager === 'Docker'
                          ? 'default'
                          : undefined),
                      native: server.local && !!localApplication?.manageable,
                    }))}
                    onChanged={refresh}
                  />
                ) : dockerInstance && selected ? (
                  <DatabaseInstanceControl
                    key={id}
                    engine="mysql"
                    instanceId={dockerInstance}
                    serverId={selected.id}
                    name={selected.name}
                    version={
                      selected.version ?? localApplication?.version ?? undefined
                    }
                    running={selected.running ?? !!localApplication?.running}
                    onChanged={refresh}
                  />
                ) : (
                  (!selected || selected.local) &&
                  env.data?.application && (
                    <ApplicationServiceControl
                      app={env.data.application}
                      onChanged={refresh}
                    />
                  )
                )}
                {env.data?.activeTaskId && (
                  <Button
                    onClick={() =>
                      setTask({
                        id: env.data!.activeTaskId!,
                        title: translate('ui.database_installer_task'),
                      })
                    }
                  >
                    {translate('ui.view_installation_tasks')}
                  </Button>
                )}
              </Space>
              <Space wrap>
                <Select
                  placeholder={translate('ui.select_mysql_instance')}
                  style={{
                    width: LAYOUT.databaseSelectWidth,
                    maxWidth: '100%',
                  }}
                  value={allMode ? '__all__' : id}
                  options={[
                    { value: '__all__', label: translate('ui.all_2') },
                    ...(list.data?.map((s) => ({
                      value: s.id,
                      label: `${mysqlLabel(s)}${s.running === false ? translate('ui.stopped_2') : ''}`,
                    })) ?? []),
                  ]}
                  onChange={(v) => {
                    if (v === '__all__') {
                      setAllMode(true);
                    } else {
                      setAllMode(false);
                      setSid(v);
                    }
                    setDeleting(undefined);
                    setDatabaseSettings(undefined);
                    setBatchModal(undefined);
                    setPage(1);
                    setSelectedDBs([]);
                  }}
                />
                <Input.Search
                  allowClear
                  placeholder={translate('ui.please_enter_a_database_name')}
                  onSearch={(value) => {
                    setKeyword(value);
                    setPage(1);
                    setSelectedDBs([]);
                  }}
                  style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
                />
                <Tooltip title={translate('ui.refresh_2')}>
                  <Button
                    aria-label={translate('ui.refresh_2')}
                    icon={<RotateCw size={16} strokeWidth={1.9} />}
                    onClick={refresh}
                  />
                </Tooltip>
                <Popover
                  trigger="click"
                  title={translate('ui.show_columns')}
                  content={
                    <Space direction="vertical">
                      {columns.error && (
                        <Alert type="error" message={columns.error.message} />
                      )}
                      <Checkbox.Group
                        options={columnOptions}
                        value={visible}
                        disabled={
                          columnsSaving || columns.isPending || columns.isError
                        }
                        style={{
                          display: 'flex',
                          flexDirection: 'column',
                          gap: 8,
                        }}
                        onChange={async (values) => {
                          setColumnsSaving(true);
                          try {
                            const result = await request<{ columns: string[] }>(
                              '/api/db/columns',
                              {
                                method: 'PUT',
                                data: {
                                  columns: Array.from(
                                    new Set([...values, 'actions']),
                                  ),
                                },
                              },
                            );
                            client.setQueryData(['database-columns'], result);
                          } finally {
                            setColumnsSaving(false);
                          }
                        }}
                      />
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
          </Card>
          {!allMode && selected?.running === false ? (
            <Card>
              <Empty description={translate('ui.selected_instance_stopped')} />
            </Card>
          ) : !selected && !allMode ? (
            <Card>
              <Empty
                description={translate(
                  'ui.identifying_database_retrying_if_loading_failed',
                )}
              >
                <Button type="primary" onClick={() => setServerForm({})}>
                  {translate('ui.add_remote_database')}
                </Button>
              </Empty>
            </Card>
          ) : (
            <Card>
              <>
                <ContentSizedTable<DatabaseRow>
                  fillColumn={[
                    'name',
                    translate('ui.database_name'),
                    'location',
                    translate('ui.database_location'),
                    'username',
                    'remark',
                  ]}
                  growColumns={['username', 'remark']}
                  rowKey={rowKey}
                  rowSelection={{
                    selectedRowKeys: selectedDBs,
                    onChange: setSelectedDBs,
                    preserveSelectedRowKeys: true,
                    getCheckboxProps: (row) => ({ disabled: row.system }),
                  }}
                  pagination={{
                    current: page,
                    total: catalog.data?.total,
                    pageSize: size,
                    showSizeChanger: true,
                    onChange: (p, s) => {
                      setPage(s === size ? p : 1);
                      setSize(s);
                    },
                  }}
                  loading={databases.isLoading}
                  dataSource={pageDatabases}
                  footer={() => (
                    <Flex align="center" gap={SPACING.md} wrap>
                      <DatabaseSelectAll
                        pageKeys={pageDatabases.map(rowKey)}
                        selected={selectedDBs}
                        onChange={setSelectedDBs}
                        disabled={busy}
                      />
                      <Select
                        aria-label={translate('ui.batch_operations_type')}
                        value={batchAction}
                        style={{ width: 144, maxWidth: '100%' }}
                        onChange={setBatchAction}
                        options={[
                          {
                            value: 'access',
                            label: translate('ui.set_permissions'),
                          },
                          {
                            value: 'password',
                            label: translate('ui.change_password'),
                          },
                          {
                            value: 'backup',
                            label: translate('ui.backup_database'),
                            disabled: !canBackup,
                          },
                          {
                            value: 'delete',
                            label: translate('ui.delete_database'),
                          },
                        ]}
                      />
                      <Button
                        disabled={
                          !selectedDatabases.length ||
                          busy ||
                          (batchAction === 'backup' && !canBackup)
                        }
                        onClick={openBatch}
                      >
                        {translate('ui.batch_operations_selected')}
                        {selectedDatabases.length}
                        {translate('ui.item_4')}
                      </Button>
                    </Flex>
                  )}
                  columns={databaseColumns.filter(
                    (column) =>
                      column.key === 'actions' ||
                      visible.includes(String(column.key)),
                  )}
                />
              </>
            </Card>
          )}
        </div>
      )}
      <Modal
        open={tab === 'users' && !!id}
        title={translate('ui.database_users')}
        width={LAYOUT.trashModalWidth}
        onCancel={() => setTab('databases')}
        footer={null}
      >
        <>
          <Button
            type="primary"
            onClick={() => openOperation({ kind: 'user' })}
          >
            {translate('ui.create_user')}
          </Button>
          <ContentSizedTable<DBUser>
            fillColumn="username"
            rowKey={(u) => `${u.username}@${u.host}`}
            pagination={false}
            dataSource={users.data}
            loading={users.isLoading}
            columns={[
              { title: translate('ui.username'), dataIndex: 'username' },
              { title: translate('ui.host'), dataIndex: 'host' },
              {
                title: translate('ui.permissions'),
                render: (_, u) => (
                  <Button
                    type="link"
                    onClick={() =>
                      modal.info({
                        title: translate('ui.mandates', u.username, u.host),
                        width: LAYOUT.logDrawerWidth,
                        content: (
                          <Descriptions
                            column={1}
                            items={u.grants.map((g, i) => ({
                              key: i,
                              children: (
                                <Typography.Text code>{g}</Typography.Text>
                              ),
                            }))}
                          />
                        ),
                      })
                    }
                  >
                    {translate('ui.view_permissions')}
                  </Button>
                ),
              },
              {
                title: translate('ui.actions_2'),
                render: (_, u) => (
                  <Space>
                    <Button
                      type="link"
                      disabled={!u.editable}
                      onClick={() =>
                        openOperation({ kind: 'password', user: u })
                      }
                    >
                      {translate('ui.change_password_2')}
                    </Button>
                    <Button
                      type="link"
                      danger
                      disabled={!u.editable}
                      onClick={() =>
                        modal.confirm({
                          title: translate('ui.delete_6', u.username, u.host),
                          onOk: () =>
                            perform(async () => {
                              await request(`/api/db/servers/${id}/users`, {
                                method: 'DELETE',
                                data: {
                                  username: u.username,
                                  host: u.host,
                                },
                              });
                              client.setQueryData<DBUser[]>(
                                ['db-users', id],
                                (rows) =>
                                  rows?.filter(
                                    (item) =>
                                      !(
                                        item.username === u.username &&
                                        item.host === u.host
                                      ),
                                  ),
                              );
                            }, false),
                        })
                      }
                    >
                      {translate('ui.delete_3')}
                    </Button>
                    {!u.editable && (
                      <Tag>{translate('ui.read_account_only')}</Tag>
                    )}
                  </Space>
                ),
              },
            ]}
          />
        </>
      </Modal>
      {tab === 'backups' && backupServerId && (
        <BackupsModal
          key={`${backupServerId}:${backupFilter ?? ''}`}
          title={
            backupFilter
              ? translate(
                  'ui.back_up_of_database',
                  backupFilter,
                  backupServer ? ` · ${mysqlLabel(backupServer)}` : '',
                )
              : translate('ui.database_backup_2')
          }
          scope={{
            kind: 'database',
            serverId: backupServerId,
            database: backupFilter,
          }}
          allowCreate={!!backupFilter && canCreateBackup}
          createDisabledReason={
            !backupServer
              ? translate(
                  'ui.the_database_instance_for_this_backup_is_unavailable',
                )
              : backupFilter
                ? translate('ui.install_the_database_backup_client_first')
                : translate('ui.use_the_backup_column_to_select_the_database')
          }
          onClose={() => setTab('databases')}
          onStarted={(taskId) =>
            setTask({ id: taskId, title: translate('ui.backup_database') })
          }
        />
      )}
      {importDatabase && (
        <DatabaseImportModal
          serverId={importDatabase.serverId}
          serverName={importDatabase.serverName}
          database={importDatabase.name}
          onClose={() => setImportDatabase(undefined)}
          onTask={(id) =>
            setTask({ id, title: translate('ui.import_database') })
          }
        />
      )}
      {credentials && id && (
        <RootPasswordModal
          serverId={id}
          local={selected?.local && !dockerInstance}
          onTask={(id) =>
            setTask({ id, title: translate('ui.reset_root_password') })
          }
          onClose={() => setCredentials(false)}
          onSaved={refresh}
        />
      )}
      {remoteOpen && (
        <RemoteDatabases
          label="MySQL"
          rows={list.data?.filter((row) => !row.local) ?? []}
          onClose={() => setRemoteOpen(false)}
          onAdd={() => setServerForm({})}
          onEdit={(server) => setServerForm({ server })}
          onDelete={(server) =>
            confirm(
              t('ui.remove_remote_database'),
              server.name,
              t('ui.server_data_is_kept_removing_this_connection_disables'),
              () =>
                perform(async () => {
                  await request(`/api/db/servers/${server.id}`, {
                    method: 'DELETE',
                  });
                  client.setQueryData<Server[]>(['db-servers'], (rows) =>
                    rows?.filter((row) => row.id !== server.id),
                  );
                  if (id === server.id) setSid(undefined);
                }, false),
            )
          }
        />
      )}
      {deleting &&
        (() => {
          const delSrv =
            list.data?.find((item) => item.id === deleting.serverId) ??
            selected;
          const delRow = databases.data?.find(
            (row) =>
              row.name === deleting.name &&
              (row._serverId ?? id) === deleting.serverId,
          );
          const delRecyclable =
            (delSrv?.containerClient ?? false) || !!env.data?.clientInstalled;
          return (
            <DeleteDatabaseModal
              name={deleting.name}
              size={delRow?.size}
              createdAt={delRow?.createdAt}
              location={
                delSrv?.local && !delSrv.instanceId
                  ? t('ui.local_database')
                  : `${delSrv?.name}（${delSrv?.host}:${delSrv?.port}）`
              }
              url={`/api/db/servers/${deleting.serverId}/databases/${encodeURIComponent(deleting.name)}`}
              recyclable={delRecyclable}
              onClose={() => setDeleting(undefined)}
              onDeleted={(result) => {
                if (result.taskId) {
                  setTask({
                    id: result.taskId,
                    title: translate('ui.delete_database'),
                    removedDatabase: deleting,
                  });
                } else {
                  void removeDatabaseRow(deleting);
                  setSelectedDBs((keys) =>
                    keys.filter(
                      (key) => key !== deleting.serverId + ':' + deleting.name,
                    ),
                  );
                }
              }}
            />
          );
        })()}
      {trashOpen && (
        <TrashModal
          open
          initialTab="database"
          onClose={() => setTrashOpen(false)}
          refresh={refresh}
          onTask={(id) => setTask({ id, title: translate('ui.trash_tasks') })}
        />
      )}
      {serverForm && (
        <ServerForm
          {...serverForm}
          onClose={() => setServerForm(undefined)}
          onSaved={(v) => {
            setSid(v);
            setServerForm(undefined);
            refresh();
            message.success(translate('ui.connection_saved'));
          }}
        />
      )}
      {op?.kind === 'database' && (
        <CreateDatabaseModal
          servers={list.data || []}
          initialServer={id}
          onClose={() => setOp(undefined)}
          onRemote={() => setRemoteOpen(true)}
          onCreated={async (server) => {
            const queryKey = ['db-databases'];
            await client.invalidateQueries({ queryKey });
            setSid(server);
            setPage(1);
            setSelectedDBs([]);
            void client.invalidateQueries({ queryKey: ['db-users', server] });
          }}
        />
      )}
      {databaseSettings?.kind === 'access' &&
        (databaseSettings.database._serverId ?? id) && (
          <DatabaseAccessModal
            serverId={(databaseSettings.database._serverId ?? id)!}
            database={databaseSettings.database}
            onClose={() => setDatabaseSettings(undefined)}
            onSaved={refresh}
          />
        )}
      {batchModal && (
        <DatabaseBatchModal
          {...batchModal}
          onClose={() => setBatchModal(undefined)}
          onStarted={(taskId) => {
            setTask({
              id: taskId,
              title: translate('ui.database_batch_operations'),
            });
            setSelectedDBs([]);
          }}
        />
      )}
      {databaseSettings?.kind === 'password' &&
        (databaseSettings.database._serverId ?? id) && (
          <DatabasePasswordModal
            serverId={(databaseSettings.database._serverId ?? id)!}
            database={databaseSettings.database}
            onClose={() => setDatabaseSettings(undefined)}
            onSaved={refresh}
          />
        )}
      <Modal
        title={
          op?.kind === 'database'
            ? translate('ui.create_database')
            : op?.kind === 'password'
              ? translate('ui.change_password')
              : translate('ui.create_database_user')
        }
        open={!!op && op.kind !== 'database'}
        onCancel={() => setOp(undefined)}
        confirmLoading={busy}
        onOk={() => void submit()}
        width={LAYOUT.databaseModalWidth}
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          colon={false}
        >
          <>
            {op?.kind === 'user' && (
              <>
                <Form.Item
                  name="username"
                  label={translate('ui.username')}
                  rules={[{ required: true, pattern: /^[a-zA-Z0-9_]{1,32}$/ }]}
                >
                  <Input />
                </Form.Item>
                <Form.Item
                  name="host"
                  label={translate('ui.access_rights')}
                  extra={translate('ui.fill_in_localhost_hostname_ip_or')}
                  rules={[{ required: true }]}
                >
                  <Input />
                </Form.Item>
              </>
            )}
            <Form.Item
              name="password"
              label={translate('ui.password')}
              rules={[{ required: true }]}
            >
              <Input.Password autoComplete="new-password" />
            </Form.Item>
            {op?.kind === 'user' && (
              <>
                <Form.Item
                  name="databases"
                  label={translate('ui.authorized_database')}
                  rules={[{ required: true }]}
                >
                  <Select
                    mode="multiple"
                    loading={grants.isFetching}
                    options={grants.data
                      ?.filter((d) => !d.system)
                      .map((d) => ({ value: d.name }))}
                  />
                </Form.Item>
                <Form.Item
                  name="privilege"
                  label={translate('ui.permissions_2')}
                >
                  <Select
                    options={[
                      {
                        value: 'readonly',
                        label: translate('ui.read_only_select_show_view'),
                      },
                      {
                        value: 'all',
                        label: translate(
                          'ui.specifies_all_library_privileges_no_grant_option',
                        ),
                      },
                    ]}
                  />
                </Form.Item>
              </>
            )}
          </>
        </Form>
      </Modal>
      <Modal
        open={!!confirmation}
        title={confirmation?.title}
        onCancel={() => setConfirmation(undefined)}
        confirmLoading={busy}
        okButtonProps={{
          danger: true,
          disabled: confirmName !== confirmation?.name,
        }}
        onOk={() =>
          void perform(async () => {
            await confirmation!.run();
            setConfirmation(undefined);
          })
        }
      >
        <Alert type="warning" message={confirmation?.warning} />
        <Typography.Paragraph>
          {translate('ui.enter_name')}
          {confirmation?.name}
          {translate('ui.reconfirmed')}
        </Typography.Paragraph>
        <Input
          value={confirmName}
          onChange={(e) => setConfirmName(e.target.value)}
        />
      </Modal>
      {tableBackupTarget && (
        <TableBackupModal
          serverId={tableBackupTarget.serverId}
          database={tableBackupTarget.database}
          onClose={() => setTableBackupTarget(undefined)}
          onBackedUp={refresh}
        />
      )}
      <TaskDrawer
        taskId={task?.id ?? null}
        title={task?.title ?? translate('ui.database_tasks')}
        open={!!task}
        onClose={() => setTask(undefined)}
        onSettled={(finished) => {
          if (finished.action === 'delete' && finished.batch) {
            const removed = new Set(
              finished.batch.results
                .filter((row) => row.code === 0)
                .map((row) => row.target),
            );
            void removeCachedRows<CatalogRow>(
              client,
              ['db-databases', 'catalog'],
              (row) =>
                row.instanceId === finished.resourceId && removed.has(row.name),
            );
            void client.invalidateQueries({
              queryKey: ['database-trash'],
              refetchType: 'none',
            });
            return;
          }
          if (!task?.removedDatabase) {
            refresh();
            return;
          }
          if (finished.status === 'success') {
            const removed = task.removedDatabase;
            void removeDatabaseRow(removed);
            setSelectedDBs((keys) =>
              keys.filter(
                (key) => key !== removed.serverId + ':' + removed.name,
              ),
            );
            void client.invalidateQueries({
              queryKey: ['database-trash'],
              refetchType: 'none',
            });
          }
        }}
      />
    </>
  );
}
