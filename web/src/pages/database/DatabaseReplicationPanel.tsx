import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Checkbox,
  Collapse,
  Descriptions,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Segmented,
  Select,
  Skeleton,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  applyMySQLPairingToken,
  configureMySQLReplicationSource,
  connectMySQLSibling,
  controlMySQLReplication,
  createMySQLPairingToken,
  createMySQLReplicationUser,
  deleteMySQLPairingEntry,
  deleteMySQLReplicationUser,
  initMySQLReplicationTLS,
  inspectMySQLPairingToken,
  revealMySQLPairingToken,
  mysqlReplicationState,
  saveMySQLReplicationConfig,
  testMySQLReplicationSource,
  type MySQLDatabaseSummary,
  type MySQLPairingInspectResult,
  type MySQLPrimaryEntry,
  type MySQLReplicaStatus,
  type MySQLReplicationSourceTestResult,
  type MySQLReplicationState,
} from '../../api/database';
import { runNodeReplicationAction } from '../../api/node';
import { useIsAdmin } from '../../stores/auth';
import { useNodeStore } from '../../stores/node';
import { formatSize, formatTime } from '../../utils/format';

type ViewMode = 'primary' | 'replica' | 'advanced';
type ReplicaConnectMode = 'token' | 'sibling';

function randomPassword(length = 20): string {
  const chars =
    'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%^&*';
  const bytes = new Uint8Array(length);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => chars[b % chars.length]).join('');
}

function randomServerId(): number {
  const bytes = new Uint32Array(1);
  crypto.getRandomValues(bytes);
  return 100 + (bytes[0] % 9000);
}

function browserHostFallback(): string {
  if (typeof window === 'undefined') return '';
  const h = window.location.hostname;
  if (!h || h === 'localhost' || h === '127.0.0.1' || h === '::1') return '';
  return h;
}

function roleLabel(role: MySQLReplicationState['role']): {
  text: string;
  color: string;
} {
  switch (role) {
    case 'primary':
      return { text: translate('ui.repl_role_primary'), color: 'blue' };
    case 'replica':
      return { text: translate('ui.repl_role_replica'), color: 'purple' };
    case 'primary_and_replica':
      return { text: translate('ui.repl_role_chain'), color: 'geekblue' };
    default:
      return { text: translate('ui.repl_role_standalone'), color: 'default' };
  }
}

function DatabaseCheckboxSelector({
  databases,
  value,
  onChange,
  showOwner = false,
}: {
  databases: MySQLDatabaseSummary[];
  value: string[];
  onChange: (next: string[]) => void;
  showOwner?: boolean;
}) {
  const allSelected = databases.length > 0 && value.length === databases.length;
  const indeterminate = value.length > 0 && value.length < databases.length;

  return (
    <div
      style={{
        border: '1px solid var(--ez-border)',
        borderRadius: 6,
        padding: 10,
        maxHeight: 200,
        overflowY: 'auto',
      }}
    >
      {databases.length === 0 ? (
        <Typography.Text type="secondary">
          {translate('ui.repl_no_user_databases')}
        </Typography.Text>
      ) : (
        <>
          <div
            style={{
              paddingBottom: 8,
              marginBottom: 8,
              borderBottom: '1px solid var(--ez-border)',
            }}
          >
            <Checkbox
              checked={allSelected}
              indeterminate={indeterminate}
              onChange={(e) =>
                onChange(
                  e.target.checked ? databases.map((item) => item.name) : [],
                )
              }
            >
              {translate('ui.select_all')}
            </Checkbox>
          </div>
          <Checkbox.Group
            value={value}
            onChange={(vals) => onChange(vals as string[])}
            style={{ width: '100%' }}
          >
            <Space direction="vertical" style={{ width: '100%' }}>
              {databases.map((item) => (
                <Checkbox key={item.name} value={item.name}>
                  <Space size={8} wrap>
                    <Typography.Text strong>{item.name}</Typography.Text>
                    <Typography.Text type="secondary">
                      ({item.tables} {translate('ui.tables')},{' '}
                      {formatSize(item.sizeBytes)})
                    </Typography.Text>
                    {showOwner && item.username && <Tag>{item.username}</Tag>}
                  </Space>
                </Checkbox>
              ))}
            </Space>
          </Checkbox.Group>
        </>
      )}
    </div>
  );
}

export default function DatabaseReplicationPanel({
  id,
  running,
  onChanged,
}: {
  id: string;
  running: boolean;
  onChanged: () => void;
}) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const nodeId = useNodeStore((s) => s.activeNodeId);
  const isAdmin = useIsAdmin();
  const [viewOverride, setViewOverride] = useState<ViewMode>();
  const [caModalOpen, setCaModalOpen] = useState(false);

  const queryKey = ['mysql-replication', id];
  const stateQuery = useQuery({
    queryKey,
    queryFn: ({ signal }) => mysqlReplicationState(id, signal),
    refetchInterval: (query) => {
      const state = query.state.data;
      if (!state?.running || !state.replicas?.length) return false;
      if (state.replicas.some((ch) => ch.syncPhase === 'cloning')) return 2000;
      return state.replicas.some((ch) => ch.running) ? 5000 : false;
    },
  });

  const data = stateQuery.data;
  const view: ViewMode =
    viewOverride ?? (data?.role === 'replica' ? 'replica' : 'primary');
  const setView = (next: ViewMode) => setViewOverride(next);

  // Create Primary Replication modal state
  const [createModalOpen, setCreateModalOpen] = useState(false);
  const [entryName, setEntryName] = useState('');
  const [selectedDatabases, setSelectedDatabases] = useState<string[]>([]);
  const [advertiseHostDraft, setAdvertiseHost] = useState<string>();
  const [advertisePortDraft, setAdvertisePort] = useState<number>();
  const [allowedHost, setAllowedHost] = useState('%');
  const [enableRemoteOnPair, setEnableRemoteOnPair] = useState(true);
  const [activeTokenEntry, setActiveTokenEntry] = useState<
    (MySQLPrimaryEntry & { token: string }) | null
  >(null);

  const defaultPublicHost = data?.publicIp || browserHostFallback();
  const advertiseHost = advertiseHostDraft ?? defaultPublicHost;
  const advertisePort = advertisePortDraft ?? (data?.port || 3306);

  // Replica modal & pairing state
  const [createReplicaModalOpen, setCreateReplicaModalOpen] = useState(false);
  const [detailChannelKey, setDetailChannelKey] = useState<string | null>(null);
  const [replicaEntryName, setReplicaEntryName] = useState('');
  const [replicaMode, setReplicaMode] = useState<ReplicaConnectMode>('token');
  const [pairingTokenInput, setPairingTokenInput] = useState('');
  const [selectedSiblingId, setSelectedSiblingId] = useState<string>();
  const [siblingDbs, setSiblingDbs] = useState<string[]>([]);
  const [syncExistingData, setSyncExistingData] = useState(true);
  const [pairReadOnly, setPairReadOnly] = useState(true);
  const [pairPreview, setPairPreview] =
    useState<MySQLPairingInspectResult | null>(null);

  // Sibling primary state query (to list sibling's DBs when selected)
  const siblingTargetId =
    selectedSiblingId ?? data?.siblingInstances[0]?.id ?? '';
  const siblingStateQuery = useQuery({
    queryKey: ['mysql-replication', siblingTargetId],
    queryFn: ({ signal }) => mysqlReplicationState(siblingTargetId, signal),
    enabled:
      createReplicaModalOpen && replicaMode === 'sibling' && !!siblingTargetId,
  });

  // Advanced: Instance replication parameters draft state
  const [serverIdDraft, setServerId] = useState<number>();
  const [enableBinlogDraft, setEnableBinlog] = useState<boolean>();
  const [enableGtidDraft, setEnableGtid] = useState<boolean>();
  const [readOnlyDraft, setReadOnly] = useState<boolean>();

  const serverId =
    serverIdDraft ?? (data && data.serverId > 0 ? data.serverId : 1);
  const enableGtid = enableGtidDraft ?? data?.gtidMode.toUpperCase() === 'ON';
  const enableBinlog =
    enableGtid || (enableBinlogDraft ?? Boolean(data?.logBin));
  const readOnly = readOnlyDraft ?? Boolean(data?.readOnly);

  // Advanced: Create replication user form state
  const [userModalOpen, setUserModalOpen] = useState(false);
  const [newUsername, setNewUsername] = useState('repl');
  const [newPassword, setNewPassword] = useState(() => randomPassword());
  const [newHost, setNewHost] = useState('%');
  const [newRequireSsl, setNewRequireSsl] = useState(false);

  // Advanced: Manual replica source configuration draft state
  const [sourceChannel, setSourceChannel] = useState('');
  const [sourceHostDraft, setSourceHost] = useState<string>();
  const [sourcePortDraft, setSourcePort] = useState<number>();
  const [sourceUserDraft, setSourceUser] = useState<string>();
  const [sourcePassword, setSourcePassword] = useState('');
  const [syncModeDraft, setSyncMode] = useState<'gtid' | 'binlog'>();
  const [sourceLogFileDraft, setSourceLogFile] = useState<string>();
  const [sourceLogPosDraft, setSourceLogPos] = useState<number>();
  const [tlsModeDraft, setTlsMode] = useState<
    'disabled' | 'encrypted' | 'verify_ca' | 'verify_identity'
  >();
  const [caCert, setCaCert] = useState('');
  const [startAfter, setStartAfter] = useState(true);
  const [testResult, setTestResult] =
    useState<MySQLReplicationSourceTestResult | null>(null);

  const defaultReplica =
    data?.replicas.find((ch) => ch.channel === sourceChannel) ??
    data?.replicas[0];
  const sourceHost = sourceHostDraft ?? (defaultReplica?.sourceHost || '');
  const sourcePort = sourcePortDraft ?? (defaultReplica?.sourcePort || 3306);
  const sourceUser = sourceUserDraft ?? (defaultReplica?.sourceUser || 'repl');
  const syncMode: 'gtid' | 'binlog' =
    syncModeDraft ??
    (defaultReplica?.configured && !defaultReplica.autoPosition
      ? 'binlog'
      : 'gtid');
  const sourceLogFile =
    sourceLogFileDraft ?? (defaultReplica?.sourceLogFile || '');
  const sourceLogPos =
    sourceLogPosDraft ?? (Number(defaultReplica?.readSourceLogPos || '0') || 0);
  const tlsMode =
    tlsModeDraft ?? (defaultReplica?.caConfigured ? 'verify_ca' : 'encrypted');

  const updateState = (next: MySQLReplicationState) => {
    client.setQueryData(queryKey, next);
  };

  const invalidateInstance = () => {
    void client.invalidateQueries({
      queryKey: ['database-instance', 'mysql', id],
    });
    onChanged();
  };

  async function copyText(text: string) {
    if (!text) return;
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        void message.success(translate('ui.copied'));
        return;
      }
    } catch {
      // Fallback below for non-HTTPS or restricted clipboard contexts.
    }
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    try {
      if (document.execCommand('copy')) {
        void message.success(translate('ui.copied'));
      }
    } finally {
      document.body.removeChild(area);
    }
  }

  function openCreatePrimaryModal() {
    setEntryName('');
    setSelectedDatabases([]);
    setAdvertiseHost(undefined);
    setAdvertisePort(undefined);
    setAllowedHost('%');
    setEnableRemoteOnPair(true);
    setCreateModalOpen(true);
  }

  function openCreateReplicaModal() {
    setReplicaEntryName('');
    setReplicaMode('token');
    setPairingTokenInput('');
    setSelectedSiblingId(undefined);
    setSiblingDbs([]);
    setSyncExistingData(true);
    setPairReadOnly(true);
    setPairPreview(null);
    setCreateReplicaModalOpen(true);
  }

  const createPairingMutation = useMutation({
    mutationFn: () =>
      createMySQLPairingToken(id, {
        name: entryName.trim() || undefined,
        host: advertiseHost.trim(),
        port: advertisePort,
        allowedHost: allowedHost.trim() || '%',
        databases: selectedDatabases,
        enableRemoteAccess: enableRemoteOnPair,
      }),
    onSuccess: (res) => {
      updateState(res.state);
      setCreateModalOpen(false);
      setActiveTokenEntry({ ...res.entry, token: res.token });
      invalidateInstance();
      void message.success(translate('ui.repl_pair_generated'));
    },
  });

  const revealPairingMutation = useMutation({
    mutationFn: (entry: MySQLPrimaryEntry) =>
      revealMySQLPairingToken(id, entry.id),
    onSuccess: ({ token }, entry) => setActiveTokenEntry({ ...entry, token }),
  });

  const deleteEntryMutation = useMutation({
    mutationFn: (pairId: string) => deleteMySQLPairingEntry(id, pairId),
    onSuccess: (next) => {
      updateState(next);
      invalidateInstance();
      void message.success(translate('ui.repl_entry_deleted'));
    },
  });

  const inspectPairingMutation = useMutation({
    mutationFn: () => inspectMySQLPairingToken(id, pairingTokenInput),
    onSuccess: (res) => {
      setPairPreview(res);
      void message.success(translate('ui.repl_test_success'));
    },
  });

  const applyPairingMutation = useMutation({
    mutationFn: () =>
      applyMySQLPairingToken(id, {
        name: replicaEntryName.trim() || undefined,
        token: pairingTokenInput,
        syncExistingData,
        readOnly: pairReadOnly,
      }),
    onSuccess: (res) => {
      updateState(res.state);
      setCreateReplicaModalOpen(false);
      setReplicaEntryName('');
      setPairingTokenInput('');
      setPairPreview(null);
      invalidateInstance();
      if (res.async) {
        void message.success(
          res.merged
            ? translate('ui.repl_pair_async_merged')
            : translate('ui.repl_pair_async_started'),
        );
      } else {
        const count = res.clonedDatabases?.length ?? 0;
        void message.success(
          count > 0
            ? translate('ui.repl_pair_applied_with_clone', count)
            : translate('ui.repl_pair_applied'),
        );
      }
    },
  });

  const connectSiblingMutation = useMutation({
    mutationFn: () =>
      connectMySQLSibling(id, {
        name: replicaEntryName.trim() || undefined,
        sourceInstanceId: siblingTargetId,
        databases: siblingDbs,
        syncExistingData,
        readOnly: pairReadOnly,
      }),
    onSuccess: (res) => {
      updateState(res.state);
      setCreateReplicaModalOpen(false);
      setReplicaEntryName('');
      setSiblingDbs([]);
      void client.invalidateQueries({
        queryKey: ['mysql-replication', siblingTargetId],
      });
      invalidateInstance();
      if (res.async) {
        void message.success(
          res.merged
            ? translate('ui.repl_pair_async_merged')
            : translate('ui.repl_pair_async_started'),
        );
      } else {
        const count = res.clonedDatabases?.length ?? 0;
        void message.success(
          count > 0
            ? translate('ui.repl_pair_applied_with_clone', count)
            : translate('ui.repl_pair_applied'),
        );
      }
    },
  });

  const saveConfigMutation = useMutation({
    mutationFn: (restart: boolean) =>
      saveMySQLReplicationConfig(id, {
        revision: data?.configRevision ?? '',
        serverId,
        enableBinlog: enableGtid ? true : enableBinlog,
        enableGtid,
        readOnly,
        restart,
      }),
    onSuccess: (res) => {
      updateState(res.state);
      setServerId(undefined);
      setEnableBinlog(undefined);
      setEnableGtid(undefined);
      setReadOnly(undefined);
      invalidateInstance();
      void message.success(
        res.restarted
          ? translate('ui.repl_config_saved_restarted')
          : translate('ui.repl_config_saved'),
      );
    },
  });

  const initTlsMutation = useMutation({
    mutationFn: (restart: boolean) => initMySQLReplicationTLS(id, restart),
    onSuccess: (res) => {
      updateState(res.state);
      invalidateInstance();
      void message.success(
        res.restarted
          ? translate('ui.repl_tls_initialized_restarted')
          : translate('ui.repl_tls_initialized'),
      );
    },
  });

  const createUserMutation = useMutation({
    mutationFn: () =>
      createMySQLReplicationUser(id, {
        username: newUsername,
        password: newPassword,
        host: newHost,
        requireSsl: newRequireSsl,
      }),
    onSuccess: (next) => {
      updateState(next);
      setUserModalOpen(false);
      setNewPassword(randomPassword());
      void message.success(translate('ui.repl_user_created'));
    },
  });

  const deleteUserMutation = useMutation({
    mutationFn: (target: { username: string; host: string }) =>
      deleteMySQLReplicationUser(id, target),
    onSuccess: (next) => {
      updateState(next);
      void message.success(translate('ui.repl_user_deleted'));
    },
  });

  const testSourceMutation = useMutation({
    mutationFn: () =>
      testMySQLReplicationSource(id, {
        channel: sourceChannel.trim() || undefined,
        sourceHost,
        sourcePort,
        sourceUser,
        sourcePassword,
        tlsMode,
        caCert,
      }),
    onSuccess: (res) => {
      setTestResult(res);
      if (res.serverIdCollision) {
        void message.warning(translate('ui.repl_test_server_id_collision'));
      } else {
        void message.success(translate('ui.repl_test_success'));
      }
    },
  });

  const configureSourceMutation = useMutation({
    mutationFn: () =>
      configureMySQLReplicationSource(id, {
        channel: sourceChannel.trim() || undefined,
        sourceHost,
        sourcePort,
        sourceUser,
        sourcePassword,
        mode: syncMode,
        sourceLogFile: syncMode === 'binlog' ? sourceLogFile : undefined,
        sourceLogPos: syncMode === 'binlog' ? sourceLogPos : undefined,
        tlsMode,
        caCert,
        startAfter,
      }),
    onSuccess: (next) => {
      updateState(next);
      setSourceHost(undefined);
      setSourcePort(undefined);
      setSourceUser(undefined);
      setSyncMode(undefined);
      setSourceLogFile(undefined);
      setSourceLogPos(undefined);
      setTlsMode(undefined);
      setSourcePassword('');
      setCaCert('');
      setTestResult(null);
      invalidateInstance();
      void message.success(translate('ui.repl_source_configured'));
    },
  });

  const actionMutation = useMutation({
    mutationFn: async (payload: {
      action: 'start' | 'stop' | 'reset' | 'readonly' | 'readwrite';
      channel?: string;
    }) => {
      if (
        payload.action === 'reset' ||
        (isAdmin && (payload.action === 'start' || payload.action === 'stop'))
      ) {
        const result = await runNodeReplicationAction({
          engine: 'mysql',
          nodeId,
          instance: id,
          channel: payload.channel,
          action: payload.action === 'reset' ? 'delete' : payload.action,
        });
        return { refresh: true, cleanupSkipped: result?.cleanupSkipped };
      }
      return { next: await controlMySQLReplication(id, payload) };
    },
    onSuccess: ({ next, refresh, cleanupSkipped }, vars) => {
      if (next) updateState(next);
      if (refresh) void stateQuery.refetch();
      if (vars.action === 'reset') {
        setDetailChannelKey(null);
        setSourceHost(undefined);
        setSourcePort(undefined);
        setSourceUser(undefined);
        setSyncMode(undefined);
        setSourceLogFile(undefined);
        setSourceLogPos(undefined);
        setTlsMode(undefined);
        setSourcePassword('');
        setCaCert('');
        setTestResult(null);
        invalidateInstance();
      }
      if (cleanupSkipped) {
        void message.warning(translate('ui.repl_cleanup_skipped'));
      } else {
        void message.success(translate('ui.repl_action_done'));
      }
    },
  });

  function confirmSaveConfig() {
    if (data?.running ?? running) {
      modal.confirm({
        title: translate('ui.repl_save_restart_confirm_title'),
        content: translate('ui.repl_save_restart_confirm_desc'),
        onOk: () => saveConfigMutation.mutateAsync(true),
      });
    } else {
      saveConfigMutation.mutate(false);
    }
  }

  if (stateQuery.isPending) {
    return <Skeleton active paragraph={{ rows: 5 }} />;
  }
  if (stateQuery.error) {
    return (
      <Alert
        type="error"
        showIcon
        message={stateQuery.error.message}
        action={
          <Button onClick={() => void stateQuery.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );
  }
  if (!data) return null;

  const erroredReplicas = data.replicas.filter(
    (ch) =>
      ch.syncPhase === 'failed' ||
      Boolean(ch.syncError) ||
      Boolean(ch.lastIOError) ||
      Boolean(ch.lastSQLError),
  );
  const replicaRowKey = (ch: MySQLReplicaStatus) => `${ch.id}:${ch.channel}`;
  const detailChannel =
    detailChannelKey === null
      ? null
      : (data.replicas.find((ch) => replicaRowKey(ch) === detailChannelKey) ??
        null);
  const effectiveReplicaMode: ReplicaConnectMode =
    data.siblingInstances.length > 0 ? replicaMode : 'token';

  const badge = roleLabel(data.role);
  const gtidOn = data.gtidMode.toUpperCase() === 'ON';
  const sslOn = data.haveSsl.toUpperCase() === 'YES';

  return (
    <div className="app-settings-stack">
      {!data.running && (
        <Alert
          type="warning"
          showIcon
          message={translate('ui.repl_instance_stopped_notice')}
        />
      )}

      <div className="app-settings-section">
        <div className="app-settings-toolbar" style={{ marginBottom: 4 }}>
          <Space size={8} wrap>
            <span className="app-settings-section-title" style={{ margin: 0 }}>
              {translate('ui.repl_overview_title')}
            </span>
            <Tag color={badge.color}>{badge.text}</Tag>
            <Tag>ID: {data.serverId || '—'}</Tag>
            {gtidOn ? <Tag color="green">GTID ON</Tag> : <Tag>GTID OFF</Tag>}
            {sslOn ? (
              <Tag color="cyan">TLS READY</Tag>
            ) : (
              <Tag>TLS {data.haveSsl || 'OFF'}</Tag>
            )}
            <Tag color={data.readOnly ? 'orange' : 'green'}>
              {data.readOnly
                ? translate('ui.repl_mode_readonly')
                : translate('ui.repl_mode_readwrite')}
            </Tag>
          </Space>
          <Button
            size="small"
            loading={stateQuery.isFetching}
            onClick={() => void stateQuery.refetch()}
          >
            {translate('ui.refresh')}
          </Button>
        </div>

        {erroredReplicas.length > 0 && (
          <Space
            direction="vertical"
            size={8}
            style={{ width: '100%', marginTop: 10 }}
          >
            {erroredReplicas.map((ch) => (
              <Alert
                key={replicaRowKey(ch)}
                type="error"
                showIcon
                message={`${translate('ui.repl_sync_error_detected')} (${ch.name || `${ch.sourceHost}:${ch.sourcePort}`})`}
                description={
                  <Space direction="vertical" size={4}>
                    {ch.syncError && <div>{ch.syncError}</div>}
                    {ch.lastIOError && (
                      <div>
                        <strong>IO:</strong> {ch.lastIOError}
                      </div>
                    )}
                    {ch.lastSQLError && (
                      <div>
                        <strong>SQL:</strong> {ch.lastSQLError}
                      </div>
                    )}
                  </Space>
                }
              />
            ))}
          </Space>
        )}
      </div>

      <Segmented
        value={view}
        onChange={(v) => setView(v as ViewMode)}
        options={[
          { label: translate('ui.repl_tab_primary'), value: 'primary' },
          { label: translate('ui.repl_tab_replica'), value: 'replica' },
          { label: translate('ui.repl_tab_advanced'), value: 'advanced' },
        ]}
      />

      {view === 'primary' && (
        <>
          <div className="app-settings-section">
            <div className="app-settings-toolbar" style={{ marginBottom: 10 }}>
              <div
                className="app-settings-section-title"
                style={{ marginBottom: 0 }}
              >
                {translate('ui.repl_primary_list_title')}
              </div>
              <Button
                type="primary"
                disabled={!isAdmin || !data.running}
                onClick={openCreatePrimaryModal}
              >
                {translate('ui.repl_create_primary_btn')}
              </Button>
            </div>

            <Table<MySQLPrimaryEntry>
              size="small"
              rowKey="id"
              dataSource={data.primary.entries}
              pagination={false}
              locale={{
                emptyText: translate('ui.repl_primary_list_empty'),
              }}
              columns={[
                {
                  title: translate('ui.name'),
                  key: 'name',
                  render: (_, row, idx) => (
                    <Space direction="vertical" size={0}>
                      <Typography.Text strong>
                        {row.name ||
                          translate('ui.repl_default_entry_name', idx + 1)}
                      </Typography.Text>
                      <Typography.Text
                        type="secondary"
                        style={{ fontSize: 12 }}
                      >
                        {formatTime(row.createdAt)}
                      </Typography.Text>
                    </Space>
                  ),
                },
                {
                  title: translate('ui.repl_sync_scope'),
                  key: 'databases',
                  render: (_, row) =>
                    row.databases && row.databases.length > 0 ? (
                      <Space size={4} wrap>
                        {row.databases.map((dbName) => (
                          <Tag key={dbName} color="blue">
                            {dbName}
                          </Tag>
                        ))}
                      </Space>
                    ) : (
                      <Tag color="green">
                        {translate('ui.repl_sync_all_dbs')}
                      </Tag>
                    ),
                },
                {
                  title: translate('ui.repl_endpoint'),
                  key: 'endpoint',
                  render: (_, row) => (
                    <Typography.Text code>
                      {row.host}:{row.port}
                    </Typography.Text>
                  ),
                },
                {
                  title: translate('ui.status_3'),
                  key: 'status',
                  width: 90,
                  render: (_, row) =>
                    row.active ? (
                      <Tag color="green">{translate('ui.normal')}</Tag>
                    ) : (
                      <Tag color="red">{translate('ui.repl_revoked')}</Tag>
                    ),
                },
                {
                  title: translate('ui.actions_2'),
                  key: 'actions',
                  width: 140,
                  render: (_, row) => (
                    <Space size={8}>
                      <Button
                        type="link"
                        size="small"
                        style={{ padding: 0 }}
                        disabled={!isAdmin || !row.hasToken}
                        loading={
                          revealPairingMutation.isPending &&
                          revealPairingMutation.variables?.id === row.id
                        }
                        onClick={() => revealPairingMutation.mutate(row)}
                      >
                        {translate('ui.repl_view_code')}
                      </Button>
                      <Popconfirm
                        title={translate('ui.repl_delete_entry_confirm')}
                        description={translate(
                          'ui.repl_delete_entry_confirm_desc',
                        )}
                        okText={translate('ui.delete')}
                        cancelText={translate('ui.cancel')}
                        okButtonProps={{ danger: true }}
                        overlayStyle={{ maxWidth: 320 }}
                        onConfirm={() =>
                          deleteEntryMutation.mutateAsync(row.id)
                        }
                      >
                        <Button
                          type="link"
                          danger
                          size="small"
                          style={{ padding: 0 }}
                          loading={
                            deleteEntryMutation.isPending &&
                            deleteEntryMutation.variables === row.id
                          }
                        >
                          {translate('ui.delete')}
                        </Button>
                      </Popconfirm>
                    </Space>
                  ),
                },
              ]}
            />
          </div>

          {data.primary.replicas.length > 0 && (
            <div className="app-settings-section">
              <div className="app-settings-section-title">
                {translate('ui.repl_connected_replicas')}
              </div>
              <Table
                size="small"
                rowKey={(row, idx) =>
                  `${row.serverId}-${row.uuid}-${row.host}-${idx ?? 0}`
                }
                dataSource={data.primary.replicas}
                pagination={false}
                columns={[
                  { title: 'Server ID', dataIndex: 'serverId' },
                  {
                    title: translate('ui.address'),
                    dataIndex: 'host',
                    render: (v: string) => v || '—',
                  },
                  { title: translate('ui.port'), dataIndex: 'port' },
                  {
                    title: 'UUID',
                    dataIndex: 'uuid',
                    render: (v: string) => (
                      <Typography.Text code>{v || '—'}</Typography.Text>
                    ),
                  },
                ]}
              />
            </div>
          )}
        </>
      )}

      {view === 'replica' && (
        <div className="app-settings-section">
          <div className="app-settings-toolbar" style={{ marginBottom: 10 }}>
            <div
              className="app-settings-section-title"
              style={{ marginBottom: 0 }}
            >
              {translate('ui.repl_replica_list_title')}
            </div>
            <Button
              type="primary"
              disabled={!data.running}
              onClick={openCreateReplicaModal}
            >
              {translate('ui.repl_create_replica_btn')}
            </Button>
          </div>

          <Table<MySQLReplicaStatus>
            size="small"
            rowKey={replicaRowKey}
            dataSource={data.replicas}
            pagination={false}
            locale={{
              emptyText: translate('ui.repl_replica_list_empty'),
            }}
            columns={[
              {
                title: translate('ui.repl_source_endpoint'),
                key: 'source',
                render: (_, row) => (
                  <Space direction="vertical" size={0}>
                    <Typography.Text strong>
                      {row.name || `${row.sourceHost}:${row.sourcePort}`}
                    </Typography.Text>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      <code>
                        {row.sourceHost}:{row.sourcePort}
                      </code>{' '}
                      · {row.autoPosition ? 'GTID' : 'Binlog'}
                    </Typography.Text>
                  </Space>
                ),
              },
              {
                title: translate('ui.repl_sync_scope'),
                key: 'databases',
                render: (_, row) =>
                  row.replicateDoDbs && row.replicateDoDbs.length > 0 ? (
                    <Space size={4} wrap>
                      {row.replicateDoDbs.map((dbName) => (
                        <Tag key={dbName} color="blue">
                          {dbName}
                        </Tag>
                      ))}
                    </Space>
                  ) : (
                    <Tag color="green">{translate('ui.repl_sync_all_dbs')}</Tag>
                  ),
              },
              {
                title: translate('ui.repl_read_only_short'),
                key: 'readOnly',
                width: 90,
                render: (_, row) => (
                  <Switch
                    size="small"
                    checked={row.readOnly}
                    disabled={!data.running || row.syncPhase === 'cloning'}
                    loading={
                      actionMutation.isPending &&
                      actionMutation.variables?.channel === row.channel &&
                      (actionMutation.variables?.action === 'readonly' ||
                        actionMutation.variables?.action === 'readwrite')
                    }
                    onChange={(checked) =>
                      actionMutation.mutate({
                        action: checked ? 'readonly' : 'readwrite',
                        channel: row.channel,
                      })
                    }
                  />
                ),
              },
              {
                title: translate('ui.status_3'),
                key: 'status',
                render: (_, row) => (
                  <Space size={6} wrap>
                    <Badge
                      status={
                        row.syncPhase === 'cloning'
                          ? 'processing'
                          : row.syncPhase === 'failed'
                            ? 'error'
                            : row.running
                              ? 'success'
                              : row.lastIOError || row.lastSQLError
                                ? 'error'
                                : 'default'
                      }
                      text={
                        row.syncPhase === 'cloning'
                          ? translate('ui.repl_state_cloning')
                          : row.syncPhase === 'failed'
                            ? translate('ui.repl_state_clone_failed')
                            : row.running
                              ? translate('ui.repl_state_syncing')
                              : row.lastIOError || row.lastSQLError
                                ? translate('ui.repl_state_error')
                                : translate('ui.stopped')
                      }
                    />
                    {row.sslAllowed === 'Yes' && <Tag color="cyan">TLS</Tag>}
                    {row.secondsBehindSource !== null && (
                      <Tag>{row.secondsBehindSource}s</Tag>
                    )}
                  </Space>
                ),
              },
              {
                title: translate('ui.actions_2'),
                key: 'actions',
                width: 190,
                render: (_, row) => (
                  <Space size={8}>
                    {row.running ? (
                      <Button
                        type="link"
                        size="small"
                        style={{ padding: 0 }}
                        disabled={!data.running || row.syncPhase === 'cloning'}
                        loading={
                          actionMutation.isPending &&
                          actionMutation.variables?.channel === row.channel &&
                          actionMutation.variables?.action === 'stop'
                        }
                        onClick={() =>
                          actionMutation.mutate({
                            action: 'stop',
                            channel: row.channel,
                          })
                        }
                      >
                        {translate('ui.stop')}
                      </Button>
                    ) : (
                      <Button
                        type="link"
                        size="small"
                        style={{ padding: 0 }}
                        disabled={!data.running || row.syncPhase === 'cloning'}
                        loading={
                          actionMutation.isPending &&
                          actionMutation.variables?.channel === row.channel &&
                          actionMutation.variables?.action === 'start'
                        }
                        onClick={() =>
                          actionMutation.mutate({
                            action: 'start',
                            channel: row.channel,
                          })
                        }
                      >
                        {translate('ui.start')}
                      </Button>
                    )}
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0 }}
                      onClick={() => setDetailChannelKey(replicaRowKey(row))}
                    >
                      {translate('ui.details_2')}
                    </Button>
                    <Popconfirm
                      title={translate('ui.repl_reset_confirm_title')}
                      description={translate('ui.repl_reset_confirm_desc')}
                      okText={translate('ui.delete')}
                      cancelText={translate('ui.cancel')}
                      okButtonProps={{ danger: true }}
                      overlayStyle={{ maxWidth: 320 }}
                      onConfirm={() =>
                        actionMutation.mutateAsync({
                          action: 'reset',
                          channel: row.channel,
                        })
                      }
                    >
                      <Button
                        type="link"
                        danger
                        size="small"
                        style={{ padding: 0 }}
                        disabled={!isAdmin || !data.running}
                        loading={
                          actionMutation.isPending &&
                          actionMutation.variables?.channel === row.channel &&
                          actionMutation.variables?.action === 'reset'
                        }
                      >
                        {translate('ui.delete')}
                      </Button>
                    </Popconfirm>
                  </Space>
                ),
              },
            ]}
          />
        </div>
      )}

      {view === 'advanced' && (
        <Collapse
          defaultActiveKey={['params']}
          items={[
            {
              key: 'params',
              label: translate('ui.repl_params_title'),
              children: (
                <Form
                  layout="horizontal"
                  labelCol={{ flex: '165px' }}
                  wrapperCol={{ flex: '1' }}
                >
                  <Form.Item
                    label="Server ID"
                    extra={translate('ui.repl_server_id_hint')}
                  >
                    <Space>
                      <InputNumber
                        min={1}
                        max={4294967295}
                        precision={0}
                        value={serverId}
                        onChange={(v) => setServerId(v ?? 1)}
                      />
                      <Button onClick={() => setServerId(randomServerId())}>
                        {translate('ui.repl_random_server_id')}
                      </Button>
                    </Space>
                  </Form.Item>
                  <Form.Item
                    label={translate('ui.repl_enable_binlog')}
                    extra={translate('ui.repl_enable_binlog_hint')}
                  >
                    <Switch
                      checked={enableBinlog}
                      disabled={enableGtid}
                      onChange={setEnableBinlog}
                    />
                  </Form.Item>
                  <Form.Item
                    label={translate('ui.repl_enable_gtid')}
                    extra={translate('ui.repl_enable_gtid_hint')}
                  >
                    <Switch
                      checked={enableGtid}
                      onChange={(checked) => {
                        setEnableGtid(checked);
                        if (checked) setEnableBinlog(true);
                      }}
                    />
                  </Form.Item>
                  <Form.Item
                    label={translate('ui.repl_read_only')}
                    extra={translate('ui.repl_global_read_only_hint')}
                  >
                    <Switch checked={readOnly} onChange={setReadOnly} />
                  </Form.Item>
                  <Button
                    type="primary"
                    loading={saveConfigMutation.isPending}
                    onClick={confirmSaveConfig}
                  >
                    {data.running
                      ? translate('ui.repl_save_and_restart')
                      : translate('ui.save_configuration')}
                  </Button>
                </Form>
              ),
            },
            {
              key: 'primary-manual',
              label: translate('ui.repl_primary_coordinates'),
              children: (
                <Space direction="vertical" size={12} style={{ width: '100%' }}>
                  <Space>
                    {data.tlsCaCert && (
                      <Button size="small" onClick={() => setCaModalOpen(true)}>
                        {translate('ui.repl_view_ca_cert')}
                      </Button>
                    )}
                    {(!sslOn || !data.tlsCaCert) && (
                      <Button
                        size="small"
                        loading={initTlsMutation.isPending}
                        onClick={() => {
                          if (data.running) {
                            modal.confirm({
                              title: translate(
                                'ui.repl_save_restart_confirm_title',
                              ),
                              content: translate(
                                'ui.repl_save_restart_confirm_desc',
                              ),
                              onOk: () => initTlsMutation.mutateAsync(true),
                            });
                          } else {
                            initTlsMutation.mutate(false);
                          }
                        }}
                      >
                        {translate('ui.repl_init_tls_btn')}
                      </Button>
                    )}
                    <Button
                      type="primary"
                      size="small"
                      disabled={!data.running}
                      onClick={() => {
                        setNewUsername('repl');
                        setNewPassword(randomPassword());
                        setNewHost('%');
                        setNewRequireSsl(true);
                        setUserModalOpen(true);
                      }}
                    >
                      {translate('ui.repl_add_user')}
                    </Button>
                  </Space>
                  <Descriptions
                    size="small"
                    column={1}
                    items={[
                      {
                        key: 'file',
                        label: 'Binlog File',
                        children: data.primary.binlogFile || '—',
                      },
                      {
                        key: 'pos',
                        label: 'Position',
                        children: data.primary.binlogPosition || '—',
                      },
                      {
                        key: 'gtid',
                        label: 'Executed GTID Set',
                        children: data.primary.executedGtidSet || '—',
                      },
                    ]}
                  />
                  <Table
                    size="small"
                    rowKey={(row) => `${row.username}@${row.host}`}
                    dataSource={data.primary.users}
                    pagination={false}
                    columns={[
                      {
                        title: translate('ui.username'),
                        dataIndex: 'username',
                      },
                      {
                        title: translate('ui.repl_allowed_host'),
                        dataIndex: 'host',
                      },
                      {
                        title: 'TLS',
                        dataIndex: 'sslType',
                        render: (v: string) =>
                          v ? (
                            <Tag color="cyan">{v}</Tag>
                          ) : (
                            <Tag>{translate('ui.repl_tls_optional')}</Tag>
                          ),
                      },
                      {
                        title: translate('ui.actions_2'),
                        width: 80,
                        render: (_, row) => (
                          <Popconfirm
                            title={translate(
                              'ui.repl_delete_user_confirm',
                              `${row.username}@${row.host}`,
                            )}
                            onConfirm={() =>
                              deleteUserMutation.mutateAsync({
                                username: row.username,
                                host: row.host,
                              })
                            }
                          >
                            <Button
                              type="link"
                              danger
                              size="small"
                              style={{ padding: 0 }}
                              loading={
                                deleteUserMutation.isPending &&
                                deleteUserMutation.variables?.username ===
                                  row.username &&
                                deleteUserMutation.variables?.host === row.host
                              }
                            >
                              {translate('ui.delete')}
                            </Button>
                          </Popconfirm>
                        ),
                      },
                    ]}
                  />
                </Space>
              ),
            },
            {
              key: 'replica-manual',
              label: translate('ui.repl_configure_source_title'),
              children: (
                <Form
                  layout="horizontal"
                  size="middle"
                  labelCol={{ flex: '130px' }}
                  wrapperCol={{ flex: '1' }}
                >
                  <Form.Item label={translate('ui.repl_channel_name')}>
                    <Input
                      value={sourceChannel}
                      placeholder="default"
                      onChange={(e) => {
                        setSourceChannel(e.target.value);
                        setSourceHost(undefined);
                        setSourcePort(undefined);
                        setSourceUser(undefined);
                        setSyncMode(undefined);
                        setSourceLogFile(undefined);
                        setSourceLogPos(undefined);
                        setTlsMode(undefined);
                        setTestResult(null);
                      }}
                    />
                  </Form.Item>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: '2fr 1fr',
                      gap: 12,
                    }}
                  >
                    <Form.Item
                      label={translate('ui.repl_source_host')}
                      required
                    >
                      <Input
                        value={sourceHost}
                        onChange={(e) => setSourceHost(e.target.value)}
                      />
                    </Form.Item>
                    <Form.Item
                      label={translate('ui.repl_source_port')}
                      required
                    >
                      <InputNumber
                        min={1}
                        max={65535}
                        precision={0}
                        style={{ width: '100%' }}
                        value={sourcePort}
                        onChange={(v) => setSourcePort(v ?? 3306)}
                      />
                    </Form.Item>
                  </div>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: '1fr 1fr',
                      gap: 12,
                    }}
                  >
                    <Form.Item label={translate('ui.repl_user')} required>
                      <Input
                        value={sourceUser}
                        onChange={(e) => setSourceUser(e.target.value)}
                      />
                    </Form.Item>
                    <Form.Item label={translate('ui.password')} required>
                      <Input.Password
                        value={sourcePassword}
                        onChange={(e) => setSourcePassword(e.target.value)}
                      />
                    </Form.Item>
                  </div>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: '1fr 1fr',
                      gap: 12,
                    }}
                  >
                    <Form.Item label={translate('ui.repl_position_mode')}>
                      <Select
                        value={syncMode}
                        onChange={setSyncMode}
                        options={[
                          {
                            value: 'gtid',
                            label: translate('ui.repl_mode_gtid'),
                          },
                          {
                            value: 'binlog',
                            label: translate('ui.repl_mode_binlog'),
                          },
                        ]}
                      />
                    </Form.Item>
                    <Form.Item label={translate('ui.repl_tls_mode')}>
                      <Select
                        value={tlsMode}
                        onChange={setTlsMode}
                        options={[
                          {
                            value: 'disabled',
                            label: translate('ui.repl_tls_disabled'),
                          },
                          {
                            value: 'encrypted',
                            label: translate('ui.repl_tls_encrypted'),
                          },
                          {
                            value: 'verify_ca',
                            label: translate('ui.repl_tls_verify_ca'),
                          },
                          {
                            value: 'verify_identity',
                            label: translate('ui.repl_tls_verify_identity'),
                          },
                        ]}
                      />
                    </Form.Item>
                  </div>
                  {syncMode === 'binlog' && (
                    <div
                      style={{
                        display: 'grid',
                        gridTemplateColumns: '2fr 1fr',
                        gap: 12,
                      }}
                    >
                      <Form.Item
                        label={translate('ui.repl_binlog_file')}
                        required
                      >
                        <Input
                          value={sourceLogFile}
                          onChange={(e) => setSourceLogFile(e.target.value)}
                        />
                      </Form.Item>
                      <Form.Item
                        label={translate('ui.repl_binlog_pos')}
                        required
                      >
                        <InputNumber
                          min={0}
                          precision={0}
                          style={{ width: '100%' }}
                          value={sourceLogPos}
                          onChange={(v) => setSourceLogPos(v ?? 0)}
                        />
                      </Form.Item>
                    </div>
                  )}
                  {(tlsMode === 'verify_ca' ||
                    tlsMode === 'verify_identity') && (
                    <Form.Item label={translate('ui.repl_ca_cert_pem')}>
                      <Input.TextArea
                        rows={3}
                        value={caCert}
                        placeholder="-----BEGIN CERTIFICATE-----"
                        onChange={(e) => setCaCert(e.target.value)}
                      />
                    </Form.Item>
                  )}
                  <Form.Item label={translate('ui.repl_start_after_save')}>
                    <Switch checked={startAfter} onChange={setStartAfter} />
                  </Form.Item>
                  {testResult && (
                    <Alert
                      type={
                        testResult.serverIdCollision ? 'warning' : 'success'
                      }
                      showIcon
                      style={{ marginBottom: 12 }}
                      message={translate(
                        'ui.repl_test_summary',
                        testResult.version,
                        testResult.serverId,
                        testResult.gtidMode || 'OFF',
                        testResult.haveSsl || 'OFF',
                      )}
                    />
                  )}
                  <Space wrap>
                    <Button
                      disabled={!data.running}
                      loading={testSourceMutation.isPending}
                      onClick={() => testSourceMutation.mutate()}
                    >
                      {translate('ui.repl_test_connection')}
                    </Button>
                    <Button
                      type="primary"
                      disabled={!data.running}
                      loading={configureSourceMutation.isPending}
                      onClick={() => configureSourceMutation.mutate()}
                    >
                      {translate('ui.repl_save_source')}
                    </Button>
                  </Space>
                </Form>
              ),
            },
          ]}
        />
      )}

      <Modal
        open={createModalOpen}
        centered
        width={620}
        title={translate('ui.repl_create_primary_btn')}
        okText={translate('ui.repl_generate_pair_btn')}
        cancelText={translate('ui.cancel')}
        okButtonProps={{
          disabled: !advertiseHost.trim() || selectedDatabases.length === 0,
        }}
        confirmLoading={createPairingMutation.isPending}
        onCancel={() => setCreateModalOpen(false)}
        onOk={() => createPairingMutation.mutate()}
      >
        <Form
          layout="horizontal"
          labelCol={{ flex: '125px' }}
          wrapperCol={{ flex: '1' }}
        >
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 12 }}
            message={translate('ui.repl_primary_simple_desc')}
          />
          <Form.Item label={translate('ui.name')}>
            <Input
              value={entryName}
              placeholder={translate('ui.repl_entry_name_placeholder')}
              onChange={(e) => setEntryName(e.target.value)}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.repl_select_databases')}
            extra={translate('ui.repl_select_databases_hint')}
            required
          >
            <DatabaseCheckboxSelector
              databases={data.databases}
              value={selectedDatabases}
              onChange={setSelectedDatabases}
              showOwner
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.repl_advertise_host')}
            extra={translate('ui.repl_advertise_host_hint')}
            required
          >
            <Input
              value={advertiseHost}
              placeholder="e.g. 192.168.10.97"
              onChange={(e) => setAdvertiseHost(e.target.value)}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.repl_whitelist_ip')}
            extra={translate('ui.repl_whitelist_ip_hint')}
          >
            <Input
              value={allowedHost}
              placeholder="% (e.g. 192.168.10.20, 192.168.10.%)"
              onChange={(e) => setAllowedHost(e.target.value)}
            />
          </Form.Item>
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: !data.remoteAccess ? '1fr 1fr' : '1fr',
              gap: 12,
            }}
          >
            <Form.Item
              label={translate('ui.repl_advertise_port')}
              required
              style={{ marginBottom: 0 }}
            >
              <InputNumber
                min={1}
                max={65535}
                precision={0}
                style={{ width: '100%' }}
                value={advertisePort}
                onChange={(v) => setAdvertisePort(v ?? 3306)}
              />
            </Form.Item>
            {!data.remoteAccess && (
              <Form.Item
                label={translate('ui.repl_auto_remote_access')}
                style={{ marginBottom: 0 }}
              >
                <Switch
                  checked={enableRemoteOnPair}
                  onChange={setEnableRemoteOnPair}
                />
              </Form.Item>
            )}
          </div>
        </Form>
      </Modal>

      <Modal
        open={createReplicaModalOpen}
        centered
        width={640}
        title={translate('ui.repl_create_replica_btn')}
        okText={translate('ui.repl_generate_pair_btn')}
        cancelText={translate('ui.cancel')}
        okButtonProps={{
          disabled:
            !data.running ||
            (effectiveReplicaMode === 'token'
              ? !pairingTokenInput.trim() ||
                Boolean(pairPreview?.conflictingChannels?.length)
              : !siblingTargetId || siblingDbs.length === 0),
        }}
        confirmLoading={
          effectiveReplicaMode === 'token'
            ? applyPairingMutation.isPending
            : connectSiblingMutation.isPending
        }
        onCancel={() => setCreateReplicaModalOpen(false)}
        onOk={() => {
          if (effectiveReplicaMode === 'token') {
            applyPairingMutation.mutate();
          } else {
            connectSiblingMutation.mutate();
          }
        }}
      >
        <Form
          layout="horizontal"
          labelCol={{ flex: '148px' }}
          wrapperCol={{ flex: '1' }}
        >
          <Form.Item label={translate('ui.name')} style={{ marginBottom: 14 }}>
            <Input
              value={replicaEntryName}
              placeholder={translate('ui.repl_replica_name_placeholder')}
              onChange={(e) => setReplicaEntryName(e.target.value)}
            />
          </Form.Item>
          {data.siblingInstances.length > 0 && (
            <Form.Item
              label={translate('ui.repl_connection_mode')}
              style={{ marginBottom: 14 }}
            >
              <Segmented
                value={replicaMode}
                onChange={(val) => setReplicaMode(val as ReplicaConnectMode)}
                options={[
                  {
                    label: translate('ui.repl_connect_by_token'),
                    value: 'token',
                  },
                  {
                    label: translate('ui.repl_connect_by_sibling'),
                    value: 'sibling',
                  },
                ]}
              />
            </Form.Item>
          )}

          {effectiveReplicaMode === 'token' ? (
            <>
              <Form.Item
                label={translate('ui.repl_paste_pair_code')}
                required
                style={{ marginBottom: 14 }}
              >
                <Space direction="vertical" style={{ width: '100%' }} size={8}>
                  <Input.TextArea
                    rows={4}
                    value={pairingTokenInput}
                    placeholder="EZREPL1:..."
                    style={{ fontFamily: 'monospace', fontSize: 12 }}
                    onChange={(e) => {
                      setPairingTokenInput(e.target.value);
                      setPairPreview(null);
                    }}
                  />
                  <Button
                    size="small"
                    disabled={!data.running || !pairingTokenInput.trim()}
                    loading={inspectPairingMutation.isPending}
                    onClick={() => inspectPairingMutation.mutate()}
                  >
                    {translate('ui.repl_inspect_pair_btn')}
                  </Button>
                  {pairPreview && (
                    <Space
                      direction="vertical"
                      size={6}
                      style={{ width: '100%', marginTop: 2 }}
                    >
                      <Alert
                        type="success"
                        showIcon
                        style={{ padding: '6px 10px' }}
                        message={`${pairPreview.host}:${pairPreview.port} · MySQL ${pairPreview.version} · TLS (${pairPreview.haveSsl})`}
                        description={
                          pairPreview.databases?.length
                            ? `${translate('ui.repl_sync_scope')}: ${pairPreview.databases.join(', ')}`
                            : `${translate('ui.repl_sync_scope')}: ${translate('ui.repl_sync_all_dbs')} (${pairPreview.remoteDatabases?.length ?? 0})`
                        }
                      />
                      {pairPreview.versionWarning && (
                        <Alert
                          type="warning"
                          showIcon
                          style={{ padding: '6px 10px' }}
                          message={translate(
                            'ui.repl_version_warning',
                            pairPreview.versionWarning,
                          )}
                        />
                      )}
                      {pairPreview.mergeChannel && (
                        <Alert
                          type="info"
                          showIcon
                          style={{ padding: '6px 10px' }}
                          message={translate(
                            'ui.repl_pair_merge_hint',
                            pairPreview.mergeChannelName ||
                              pairPreview.mergeChannel,
                          )}
                        />
                      )}
                      {(pairPreview.conflictingChannels?.length ?? 0) > 0 && (
                        <Alert
                          type="error"
                          showIcon
                          style={{ padding: '6px 10px' }}
                          message={translate(
                            'ui.repl_channel_conflict_error',
                            pairPreview.conflictingChannels!.join(', '),
                          )}
                        />
                      )}
                      {(pairPreview.conflictingDatabases?.length ?? 0) > 0 &&
                        syncExistingData && (
                          <Alert
                            type="warning"
                            showIcon
                            style={{ padding: '6px 10px' }}
                            message={translate(
                              'ui.repl_conflict_db_warning',
                              pairPreview.conflictingDatabases!.join(', '),
                            )}
                          />
                        )}
                    </Space>
                  )}
                </Space>
              </Form.Item>
            </>
          ) : (
            <>
              <Form.Item label={translate('ui.repl_select_sibling')} required>
                <Select
                  value={siblingTargetId}
                  onChange={(val) => {
                    setSelectedSiblingId(val);
                    setSiblingDbs([]);
                  }}
                  options={data.siblingInstances.map((item) => ({
                    value: item.id,
                    label: `${item.name} (:${item.port} · ${item.version})`,
                  }))}
                />
              </Form.Item>

              <Form.Item
                label={translate('ui.repl_select_databases')}
                extra={translate('ui.repl_select_databases_hint')}
                required
              >
                {siblingStateQuery.isLoading ? (
                  <Skeleton active paragraph={{ rows: 2 }} title={false} />
                ) : siblingStateQuery.error ? (
                  <Alert
                    type="error"
                    showIcon
                    message={siblingStateQuery.error.message}
                  />
                ) : (
                  <DatabaseCheckboxSelector
                    databases={siblingStateQuery.data?.databases ?? []}
                    value={siblingDbs}
                    onChange={setSiblingDbs}
                  />
                )}
              </Form.Item>
            </>
          )}

          <Form.Item
            label={translate('ui.repl_clone_existing_data')}
            extra={
              <>
                {translate('ui.repl_clone_existing_data_hint')}
                <Typography.Text type="danger">
                  {translate('ui.repl_clone_reset_warning')}
                </Typography.Text>
              </>
            }
          >
            <Switch checked={syncExistingData} onChange={setSyncExistingData} />
          </Form.Item>
          <Form.Item
            label={translate('ui.repl_read_only')}
            extra={translate('ui.repl_read_only_hint')}
            style={{ marginBottom: 0 }}
          >
            <Switch checked={pairReadOnly} onChange={setPairReadOnly} />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!detailChannel}
        centered
        width={620}
        title={
          detailChannel?.name ||
          (detailChannel
            ? `${translate('ui.repl_replica_details')} (${detailChannel.sourceHost}:${detailChannel.sourcePort})`
            : translate('ui.repl_replica_details'))
        }
        footer={
          <Button onClick={() => setDetailChannelKey(null)}>
            {translate('ui.close')}
          </Button>
        }
        onCancel={() => setDetailChannelKey(null)}
      >
        {detailChannel && (
          <Descriptions
            size="small"
            column={2}
            bordered
            items={[
              {
                key: 'source',
                label: translate('ui.repl_source_endpoint'),
                children: `${detailChannel.sourceHost}:${detailChannel.sourcePort}`,
              },
              {
                key: 'channel',
                label: translate('ui.repl_channel_name'),
                children: detailChannel.channel || 'default',
              },
              {
                key: 'user',
                label: translate('ui.repl_user'),
                children: detailChannel.sourceUser || '—',
              },
              {
                key: 'readonly',
                label: translate('ui.repl_read_only_short'),
                children: detailChannel.readOnly
                  ? translate('ui.repl_mode_readonly')
                  : translate('ui.repl_mode_readwrite'),
              },
              {
                key: 'io',
                label: 'IO Running',
                children: detailChannel.ioRunning || '—',
              },
              {
                key: 'sql',
                label: 'SQL Running',
                children: detailChannel.sqlRunning || '—',
              },
              {
                key: 'lag',
                label: translate('ui.repl_lag_seconds'),
                children:
                  detailChannel.secondsBehindSource !== null
                    ? `${detailChannel.secondsBehindSource}s`
                    : '—',
              },
              {
                key: 'tls',
                label: 'TLS',
                children: detailChannel.sslAllowed || '—',
              },
              {
                key: 'logFile',
                label: translate('ui.repl_binlog_file'),
                children: detailChannel.sourceLogFile || '—',
              },
              {
                key: 'logPos',
                label: translate('ui.repl_binlog_pos'),
                children: detailChannel.readSourceLogPos || '—',
              },
              {
                key: 'retrievedGtid',
                label: 'Retrieved GTID Set',
                span: 2,
                children: (
                  <Typography.Text code style={{ wordBreak: 'break-all' }}>
                    {detailChannel.retrievedGtidSet || '—'}
                  </Typography.Text>
                ),
              },
              {
                key: 'executedGtid',
                label: 'Executed GTID Set',
                span: 2,
                children: (
                  <Typography.Text code style={{ wordBreak: 'break-all' }}>
                    {detailChannel.executedGtidSet || '—'}
                  </Typography.Text>
                ),
              },
              ...(detailChannel.syncError
                ? [
                    {
                      key: 'syncErr',
                      label: translate('ui.repl_state_clone_failed'),
                      span: 2,
                      children: (
                        <Typography.Text type="danger">
                          {detailChannel.syncError}
                        </Typography.Text>
                      ),
                    },
                  ]
                : []),
              ...(detailChannel.lastIOError
                ? [
                    {
                      key: 'ioErr',
                      label: 'Last IO Error',
                      span: 2,
                      children: (
                        <Typography.Text type="danger">
                          {detailChannel.lastIOError}
                        </Typography.Text>
                      ),
                    },
                  ]
                : []),
              ...(detailChannel.lastSQLError
                ? [
                    {
                      key: 'sqlErr',
                      label: 'Last SQL Error',
                      span: 2,
                      children: (
                        <Typography.Text type="danger">
                          {detailChannel.lastSQLError}
                        </Typography.Text>
                      ),
                    },
                  ]
                : []),
            ]}
          />
        )}
      </Modal>

      <Modal
        open={!!activeTokenEntry}
        centered
        width={600}
        title={translate('ui.repl_pair_ready_title')}
        footer={
          <Space>
            <Button
              type="primary"
              onClick={() => {
                if (activeTokenEntry?.token) {
                  void copyText(activeTokenEntry.token);
                }
              }}
            >
              {translate('ui.repl_copy_pair_code')}
            </Button>
            <Button onClick={() => setActiveTokenEntry(null)}>
              {translate('ui.close')}
            </Button>
          </Space>
        }
        onCancel={() => setActiveTokenEntry(null)}
      >
        <Space direction="vertical" style={{ width: '100%' }} size={10}>
          <Alert
            type="success"
            showIcon
            message={translate('ui.repl_pair_ready_desc')}
          />
          {activeTokenEntry && (
            <Descriptions size="small" column={1}>
              <Descriptions.Item label={translate('ui.connection')}>
                <code style={{ whiteSpace: 'nowrap' }}>
                  {activeTokenEntry.host}:{activeTokenEntry.port}
                </code>
              </Descriptions.Item>
              <Descriptions.Item label={translate('ui.repl_sync_scope')}>
                {activeTokenEntry.databases?.length
                  ? activeTokenEntry.databases.join(', ')
                  : translate('ui.repl_sync_all_dbs')}
              </Descriptions.Item>
              <Descriptions.Item label={translate('ui.repl_whitelist_ip')}>
                <Space size={4} wrap>
                  {(activeTokenEntry.allowedHost || '%')
                    .split(',')
                    .map((host) => (
                      <Tag key={host}>{host.trim()}</Tag>
                    ))}
                </Space>
              </Descriptions.Item>
            </Descriptions>
          )}
          <Input.TextArea
            readOnly
            rows={5}
            value={activeTokenEntry?.token ?? ''}
            style={{ fontFamily: 'monospace', fontSize: 12 }}
          />
        </Space>
      </Modal>

      <Modal
        open={userModalOpen}
        centered
        title={translate('ui.repl_add_user')}
        onCancel={() => setUserModalOpen(false)}
        onOk={() => createUserMutation.mutate()}
        okButtonProps={{
          disabled: !newUsername.trim() || !newPassword.trim(),
        }}
        confirmLoading={createUserMutation.isPending}
      >
        <Form
          layout="horizontal"
          labelCol={{ flex: '130px' }}
          wrapperCol={{ flex: '1' }}
        >
          <Form.Item label={translate('ui.username')} required>
            <Input
              value={newUsername}
              onChange={(e) => setNewUsername(e.target.value)}
            />
          </Form.Item>
          <Form.Item label={translate('ui.password')} required>
            <Space.Compact style={{ width: '100%' }}>
              <Input
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
              />
              <Button onClick={() => setNewPassword(randomPassword())}>
                {translate('ui.repl_generate_password')}
              </Button>
            </Space.Compact>
          </Form.Item>
          <Form.Item
            label={translate('ui.repl_allowed_host')}
            extra={translate('ui.repl_allowed_host_hint')}
          >
            <Input
              value={newHost}
              placeholder="%"
              onChange={(e) => setNewHost(e.target.value)}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.repl_require_ssl_label')}
            extra={translate('ui.repl_require_ssl_hint')}
          >
            <Switch checked={newRequireSsl} onChange={setNewRequireSsl} />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={caModalOpen}
        centered
        title={translate('ui.repl_view_ca_cert')}
        footer={
          <Space>
            <Button
              type="primary"
              onClick={() => {
                if (data.tlsCaCert) {
                  void copyText(data.tlsCaCert);
                }
              }}
            >
              {translate('ui.copy_2')}
            </Button>
            <Button onClick={() => setCaModalOpen(false)}>
              {translate('ui.close')}
            </Button>
          </Space>
        }
        onCancel={() => setCaModalOpen(false)}
      >
        <Space direction="vertical" style={{ width: '100%' }} size={8}>
          <Typography.Text type="secondary">
            {translate('ui.repl_ca_modal_desc')}
          </Typography.Text>
          <Input.TextArea
            readOnly
            rows={10}
            value={data.tlsCaCert ?? ''}
            style={{ fontFamily: 'monospace', fontSize: 12 }}
          />
        </Space>
      </Modal>
    </div>
  );
}
