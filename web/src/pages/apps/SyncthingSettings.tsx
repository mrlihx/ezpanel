import { lazy, Suspense, useEffect, useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Descriptions,
  Form,
  Grid,
  Input,
  InputNumber,
  Modal,
  Skeleton,
  Space,
  Switch,
  Tabs,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { Github } from 'lucide-react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import ContentSizedTable from '../../components/ContentSizedTable';
import { applicationGuard, saveApplicationGuard } from '../../api/software';
import {
  createSyncthingDevice,
  createSyncthingFolder,
  deleteSyncthingDevice,
  deleteSyncthingFolder,
  dismissSyncthingPendingDevice,
  dismissSyncthingPendingFolder,
  saveSyncthingOptions,
  SYNCTHING_LOG_URL,
  syncthingDevices,
  syncthingFolderAction,
  syncthingFolders,
  syncthingOverview,
  syncthingPending,
  toggleSyncthingDevice,
  updateSyncthingDevice,
  updateSyncthingFolder,
  type SyncthingDevice,
  type SyncthingFolder,
  type SyncthingOptions,
} from '../../api/syncthing';
import { t as translate } from '../../i18n';
import { useNodeStore } from '../../stores/node';
import { formatSize } from '../../utils/format';
import {
  appSettingsModalStyles,
  type ApplicationSettingsProps,
} from './ApplicationSettings';
import SyncthingDeviceModal from './SyncthingDeviceModal';
import {
  SyncthingConflictsModal,
  SyncthingFolderModal,
  SyncthingIgnoresModal,
} from './SyncthingFolderModal';

const SoftwareLogContent = lazy(() => import('./SoftwareLogContent'));

function renderFolderState(folder: SyncthingFolder) {
  if (folder.paused || folder.state === 'paused') {
    return <Tag color="default">{translate('ui.syncthing_state_paused')}</Tag>;
  }
  if (folder.error || folder.state === 'error') {
    return <Tag color="error">{translate('ui.syncthing_state_error')}</Tag>;
  }
  if (folder.state === 'scanning') {
    return (
      <Tag color="processing">{translate('ui.syncthing_state_scanning')}</Tag>
    );
  }
  if (folder.state === 'syncing' || (folder.needFiles ?? 0) > 0) {
    const pct = Math.round(folder.completion ?? 0);
    return (
      <Tag color="processing">
        {translate('ui.syncthing_state_syncing')} {pct}%
      </Tag>
    );
  }
  return <Tag color="success">{translate('ui.syncthing_state_idle')}</Tag>;
}

function renderFolderType(type: SyncthingFolder['type']) {
  if (type === 'sendonly') {
    return <Tag color="blue">{translate('ui.syncthing_type_sendonly')}</Tag>;
  }
  if (type === 'receiveonly') {
    return (
      <Tag color="purple">{translate('ui.syncthing_type_receiveonly')}</Tag>
    );
  }
  return <Tag color="cyan">{translate('ui.syncthing_type_sendreceive')}</Tag>;
}

export default function SyncthingSettings({
  app,
  busy,
  control,
  uninstall,
  onClose,
}: ApplicationSettingsProps) {
  const { modal, message } = App.useApp();
  const { md } = Grid.useBreakpoint();
  const client = useQueryClient();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const [tab, setTab] = useState('service');
  const [guardSaving, setGuardSaving] = useState(false);

  const [folderEditor, setFolderEditor] = useState<{
    value: SyncthingFolder;
    editing: boolean;
  }>();
  const [ignoresFolder, setIgnoresFolder] = useState<SyncthingFolder>();
  const [conflictsFolder, setConflictsFolder] = useState<SyncthingFolder>();
  const [deviceEditor, setDeviceEditor] = useState<{
    value: SyncthingDevice;
    editing: boolean;
  }>();

  const overview = useQuery({
    queryKey: ['syncthing-overview', activeNodeId],
    queryFn: ({ signal }) => syncthingOverview(signal),
    refetchInterval: app.running ? 8000 : false,
  });

  const isRunning = overview.data?.running ?? !!app.running;

  const folders = useQuery({
    queryKey: ['syncthing-folders', activeNodeId],
    queryFn: ({ signal }) => syncthingFolders(signal),
    enabled: isRunning && tab === 'folders',
    refetchInterval: isRunning && tab === 'folders' ? 5000 : false,
  });

  const devices = useQuery({
    queryKey: ['syncthing-devices', activeNodeId],
    queryFn: ({ signal }) => syncthingDevices(signal),
    enabled: isRunning && (tab === 'devices' || tab === 'folders'),
    refetchInterval: isRunning && tab === 'devices' ? 5000 : false,
  });

  const pending = useQuery({
    queryKey: ['syncthing-pending', activeNodeId],
    queryFn: ({ signal }) => syncthingPending(signal),
    enabled: isRunning && (tab === 'devices' || tab === 'folders'),
  });

  const guard = useQuery({
    queryKey: ['app-guard', app.id, activeNodeId],
    queryFn: () => applicationGuard(app.id),
    enabled: tab === 'service' && app.manageable,
  });

  useEffect(() => {
    void client.invalidateQueries({
      queryKey: ['syncthing-overview', activeNodeId],
    });
    void client.invalidateQueries({
      queryKey: ['syncthing-folders', activeNodeId],
    });
    void client.invalidateQueries({
      queryKey: ['syncthing-devices', activeNodeId],
    });
    void client.invalidateQueries({
      queryKey: ['syncthing-pending', activeNodeId],
    });
  }, [app.running, busy, client, activeNodeId]);

  const dismissPendingFolderMutation = useMutation({
    mutationFn: (vars: { folderId: string; deviceId: string }) =>
      dismissSyncthingPendingFolder(vars.folderId, vars.deviceId),
    onSuccess: () => void refreshAll(),
  });

  const dismissPendingDeviceMutation = useMutation({
    mutationFn: (deviceId: string) => dismissSyncthingPendingDevice(deviceId),
    onSuccess: () => void refreshAll(),
  });

  const refreshAll = async () => {
    await Promise.all([
      client.invalidateQueries({
        queryKey: ['syncthing-overview', activeNodeId],
      }),
      client.invalidateQueries({
        queryKey: ['syncthing-folders', activeNodeId],
      }),
      client.invalidateQueries({
        queryKey: ['syncthing-devices', activeNodeId],
      }),
      client.invalidateQueries({
        queryKey: ['syncthing-pending', activeNodeId],
      }),
    ]);
  };

  const saveFolder = useMutation({
    mutationFn: ({
      value,
      editing,
    }: {
      value: SyncthingFolder;
      editing: boolean;
    }) =>
      editing
        ? updateSyncthingFolder(value.id, value)
        : createSyncthingFolder(value),
    onSuccess: async () => {
      setFolderEditor(undefined);
      void message.success(translate('ui.configure_saved'));
      await refreshAll();
    },
  });

  const removeFolder = useMutation({
    mutationFn: deleteSyncthingFolder,
    onSuccess: async () => {
      void message.success(translate('ui.done'));
      await refreshAll();
    },
  });

  const folderAction = useMutation({
    mutationFn: ({
      id,
      action,
    }: {
      id: string;
      action: 'scan' | 'override' | 'revert' | 'pause' | 'resume';
    }) => syncthingFolderAction(id, action),
    onSuccess: async () => {
      void message.success(translate('ui.done'));
      await refreshAll();
    },
  });

  const saveDevice = useMutation({
    mutationFn: ({
      value,
      editing,
    }: {
      value: SyncthingDevice;
      editing: boolean;
    }) =>
      editing
        ? updateSyncthingDevice(value.deviceId, value)
        : createSyncthingDevice(value),
    onSuccess: async () => {
      setDeviceEditor(undefined);
      void message.success(translate('ui.configure_saved'));
      await refreshAll();
    },
  });

  const removeDevice = useMutation({
    mutationFn: deleteSyncthingDevice,
    onSuccess: async () => {
      void message.success(translate('ui.done'));
      await refreshAll();
    },
  });

  const toggleDevice = useMutation({
    mutationFn: ({ id, paused }: { id: string; paused: boolean }) =>
      toggleSyncthingDevice(id, paused),
    onSuccess: async () => {
      void message.success(translate('ui.done'));
      await refreshAll();
    },
  });

  const saveOptions = useMutation({
    mutationFn: saveSyncthingOptions,
    onSuccess: async (res) => {
      void message.success(
        res.restarted
          ? translate('ui.syncthing_options_restarted')
          : translate('ui.syncthing_options_saved'),
      );
      await refreshAll();
    },
  });

  const deviceList = devices.data?.list ?? [];
  const folderList = folders.data?.list ?? [];
  const pendingDevices = pending.data?.devices ?? [];
  const pendingFolders = pending.data?.folders ?? [];

  return (
    <>
      <Modal
        open
        centered
        title={translate('ui.syncthing_service_settings')}
        width={1040}
        styles={appSettingsModalStyles}
        footer={null}
        maskClosable={false}
        onCancel={onClose}
        destroyOnHidden
      >
        <Tabs
          className="app-settings-tabs"
          tabPosition={md ? 'left' : 'top'}
          activeKey={tab}
          onChange={setTab}
          destroyOnHidden
          items={[
            {
              key: 'service',
              label: translate('ui.syncthing_tab_service'),
              children: (
                <div className="app-settings-stack">
                  <div className="app-settings-toolbar">
                    <Typography.Text type="secondary">
                      {translate('ui.syncthing_service_desc')}
                    </Typography.Text>
                    <Button
                      onClick={() => void refreshAll()}
                      loading={overview.isFetching}
                    >
                      {translate('ui.refresh_2')}
                    </Button>
                  </div>

                  {overview.error && (
                    <Alert
                      type="error"
                      showIcon
                      message={overview.error.message}
                    />
                  )}

                  {(overview.data?.pendingDevices ?? 0) > 0 ||
                  (overview.data?.pendingFolders ?? 0) > 0 ? (
                    <Alert
                      type="info"
                      showIcon
                      message={translate(
                        'ui.syncthing_pending_alert',
                        overview.data?.pendingDevices ?? 0,
                        overview.data?.pendingFolders ?? 0,
                      )}
                    />
                  ) : null}

                  <div className="app-settings-section">
                    <div className="app-settings-row">
                      <Space size="small" wrap>
                        <Badge
                          status={isRunning ? 'success' : 'default'}
                          text={
                            isRunning
                              ? translate('ui.running_2')
                              : translate('ui.stopped_2')
                          }
                        />
                        {(overview.data?.version || app.version) && (
                          <>
                            <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                              v{overview.data?.version || app.version}
                            </Tag>
                            <Tooltip title="https://github.com/syncthing/syncthing">
                              <Button
                                type="text"
                                size="small"
                                icon={<Github size={14} />}
                                href="https://github.com/syncthing/syncthing"
                                target="_blank"
                                rel="noopener noreferrer"
                                aria-label="Syncthing GitHub"
                              />
                            </Tooltip>
                          </>
                        )}
                        {isRunning && overview.data && (
                          <>
                            <Tag color="green">
                              {translate('ui.syncthing_active_connections')}:{' '}
                              {overview.data.activeConnections}/
                              {overview.data.totalConnections}
                            </Tag>
                            {overview.data.totalConflicts > 0 && (
                              <Tag color="warning">
                                {translate('ui.syncthing_conflict_total')}:{' '}
                                {overview.data.totalConflicts}
                              </Tag>
                            )}
                          </>
                        )}
                      </Space>
                      <Space wrap>
                        {isRunning ? (
                          <>
                            <Button
                              disabled={busy}
                              onClick={() => control('restart')}
                            >
                              {translate('ui.restart')}
                            </Button>
                            <Button
                              disabled={busy}
                              onClick={() => control('stop')}
                            >
                              {translate('ui.stop')}
                            </Button>
                          </>
                        ) : (
                          <Button
                            type="primary"
                            disabled={busy}
                            onClick={() => control('start')}
                          >
                            {translate('ui.start')}
                          </Button>
                        )}
                      </Space>
                    </div>

                    {overview.isPending ? (
                      <Skeleton active />
                    ) : (
                      overview.data && (
                        <Descriptions size="small" column={1} bordered>
                          <Descriptions.Item
                            label={translate('ui.syncthing_device_id')}
                          >
                            {overview.data.deviceId ? (
                              <Typography.Text copyable code>
                                {overview.data.deviceId}
                              </Typography.Text>
                            ) : (
                              '—'
                            )}
                          </Descriptions.Item>
                          <Descriptions.Item
                            label={translate('ui.syncthing_device_name')}
                          >
                            {overview.data.deviceName || '—'}
                          </Descriptions.Item>
                          <Descriptions.Item
                            label={translate('ui.syncthing_gui_addr')}
                          >
                            <Typography.Text code>
                              {overview.data.guiAddress || '—'}
                            </Typography.Text>
                          </Descriptions.Item>
                          <Descriptions.Item
                            label={translate('ui.syncthing_home_dir')}
                          >
                            <Typography.Text copyable>
                              {overview.data.homeDir}
                            </Typography.Text>
                          </Descriptions.Item>
                          <Descriptions.Item
                            label={translate('ui.syncthing_log_path')}
                          >
                            <Typography.Text copyable>
                              {overview.data.logPath}
                            </Typography.Text>
                          </Descriptions.Item>
                        </Descriptions>
                      )
                    )}
                  </div>

                  {app.manageable && (
                    <div className="app-settings-section">
                      <div className="app-settings-row">
                        <div className="app-settings-row-info">
                          <span className="app-settings-row-title">
                            {translate('ui.process_guardian')}
                          </span>
                          <Typography.Text type="secondary">
                            {translate(
                              'ui.the_service_is_automatically_drawn_from_systemd_after',
                            )}
                          </Typography.Text>
                        </div>
                        <Switch
                          aria-label={translate('ui.process_guardian')}
                          checked={guard.data?.enabled ?? false}
                          loading={guard.isPending || guardSaving}
                          disabled={busy || !guard.data}
                          onChange={async (enabled) => {
                            setGuardSaving(true);
                            try {
                              await saveApplicationGuard(
                                app.id,
                                enabled,
                                guard.data!.restartSeconds,
                              );
                              await guard.refetch();
                              void message.success(
                                translate('ui.process_daemon_settings_saved'),
                              );
                            } catch {
                              // Error toast is handled by API client.
                            } finally {
                              setGuardSaving(false);
                            }
                          }}
                        />
                      </div>
                      {guard.error && (
                        <Alert
                          type="error"
                          showIcon
                          style={{ marginTop: 8 }}
                          message={guard.error.message}
                        />
                      )}
                    </div>
                  )}

                  <div className="app-settings-section app-settings-danger">
                    <div className="app-settings-row">
                      <div className="app-settings-row-info">
                        <span className="app-settings-row-title">
                          {translate('ui.uninstall_app')}
                        </span>
                        <Typography.Text type="secondary">
                          {translate('ui.uninstall_will_stop_and_remove')}
                          {app.name}
                          {translate('ui.services_and_process_documents')}
                        </Typography.Text>
                      </div>
                      <Button
                        danger
                        disabled={busy || !app.uninstallable}
                        onClick={uninstall}
                      >
                        {translate('ui.uninstall_app')}
                      </Button>
                    </div>
                  </div>
                </div>
              ),
            },
            {
              key: 'folders',
              label: translate('ui.syncthing_tab_folders'),
              children: !isRunning ? (
                <Alert
                  type="warning"
                  showIcon
                  message={translate('ui.syncthing_not_running_tip')}
                  action={
                    <Button
                      type="primary"
                      size="small"
                      disabled={busy}
                      onClick={() => control('start')}
                    >
                      {translate('ui.start')}
                    </Button>
                  }
                />
              ) : (
                <Space
                  direction="vertical"
                  size="middle"
                  style={{ width: '100%' }}
                >
                  {pendingFolders.length > 0 && (
                    <div className="app-settings-section">
                      <span className="app-settings-section-title">
                        {translate('ui.syncthing_pending_folders')}
                      </span>
                      {pendingFolders.map((inv) => (
                        <div
                          key={`${inv.folderId}:${inv.deviceId}`}
                          className="app-settings-row"
                        >
                          <Space wrap>
                            <Typography.Text strong>
                              {inv.label || inv.folderId}
                            </Typography.Text>
                            <Tag>{inv.folderId}</Tag>
                            <Typography.Text type="secondary">
                              {deviceList.find(
                                (d) => d.deviceId === inv.deviceId,
                              )?.name || inv.deviceId.slice(0, 15)}
                            </Typography.Text>
                          </Space>
                          <Space>
                            <Button
                              size="small"
                              type="primary"
                              onClick={() =>
                                setFolderEditor({
                                  editing: false,
                                  value: {
                                    id: inv.folderId,
                                    label: inv.label || inv.folderId,
                                    path:
                                      inv.path || `/www/sync/${inv.folderId}`,
                                    type: 'sendreceive',
                                    paused: false,
                                    rescanIntervalS: 3600,
                                    fsWatcherEnabled: true,
                                    fsWatcherDelayS: 5,
                                    ignorePerms: false,
                                    maxConflicts: 10,
                                    devices: [{ deviceId: inv.deviceId }],
                                    versioning: { type: 'trashcan' },
                                    writePreset: true,
                                  },
                                })
                              }
                            >
                              {translate('ui.syncthing_accept')}
                            </Button>
                            <Button
                              size="small"
                              loading={
                                dismissPendingFolderMutation.isPending &&
                                dismissPendingFolderMutation.variables
                                  ?.folderId === inv.folderId &&
                                dismissPendingFolderMutation.variables
                                  ?.deviceId === inv.deviceId
                              }
                              onClick={() =>
                                dismissPendingFolderMutation.mutate({
                                  folderId: inv.folderId,
                                  deviceId: inv.deviceId,
                                })
                              }
                            >
                              {translate('ui.syncthing_dismiss')}
                            </Button>
                          </Space>
                        </div>
                      ))}
                    </div>
                  )}

                  <div className="app-settings-toolbar">
                    <Button
                      type="primary"
                      onClick={() =>
                        setFolderEditor({
                          editing: false,
                          value: {
                            id: '',
                            label: '',
                            path: '',
                            type: 'sendreceive',
                            paused: false,
                            rescanIntervalS: 3600,
                            fsWatcherEnabled: true,
                            fsWatcherDelayS: 5,
                            ignorePerms: false,
                            maxConflicts: 10,
                            devices: [],
                            versioning: { type: 'trashcan' },
                            writePreset: true,
                          },
                        })
                      }
                    >
                      {translate('ui.syncthing_add_folder')}
                    </Button>
                    <Button
                      onClick={() => {
                        void folders.refetch();
                        void pending.refetch();
                      }}
                      loading={folders.isFetching || pending.isFetching}
                    >
                      {translate('ui.refresh_2')}
                    </Button>
                  </div>

                  {folders.error && (
                    <Alert
                      type="error"
                      showIcon
                      message={folders.error.message}
                    />
                  )}

                  <ContentSizedTable<SyncthingFolder>
                    rowKey="id"
                    fillColumn={['label', 'path']}
                    loading={folders.isPending}
                    dataSource={folderList}
                    pagination={false}
                    scroll={{ x: 'max-content' }}
                    columns={[
                      {
                        key: 'label',
                        title: translate('ui.syncthing_folder_label'),
                        render: (_, row) => (
                          <Space direction="vertical" size={0}>
                            <Typography.Text strong>
                              {row.label || row.id}
                            </Typography.Text>
                            <Typography.Text
                              type="secondary"
                              style={{ fontSize: 12 }}
                            >
                              {row.id}
                            </Typography.Text>
                          </Space>
                        ),
                      },
                      {
                        key: 'path',
                        title: translate('ui.syncthing_folder_path'),
                        dataIndex: 'path',
                      },
                      {
                        title: translate('ui.syncthing_sync_direction'),
                        render: (_, row) => renderFolderType(row.type),
                      },
                      {
                        title: translate('ui.status_3'),
                        render: (_, row) => (
                          <Space direction="vertical" size={2}>
                            {renderFolderState(row)}
                            <Typography.Text
                              type="secondary"
                              style={{ fontSize: 12 }}
                            >
                              {row.localFiles ?? 0}/{row.globalFiles ?? 0} (
                              {formatSize(row.localBytes ?? 0)})
                            </Typography.Text>
                          </Space>
                        ),
                      },
                      {
                        title: translate('ui.syncthing_conflicts'),
                        render: (_, row) =>
                          (row.conflictCount ?? 0) > 0 ? (
                            <Button
                              type="link"
                              size="small"
                              danger
                              onClick={() => setConflictsFolder(row)}
                            >
                              {row.conflictCount}
                            </Button>
                          ) : (
                            <Button
                              type="link"
                              size="small"
                              onClick={() => setConflictsFolder(row)}
                            >
                              0
                            </Button>
                          ),
                      },
                      {
                        title: translate('ui.actions_2'),
                        render: (_, row) => (
                          <Space wrap>
                            <Button
                              type="link"
                              size="small"
                              loading={
                                folderAction.isPending &&
                                folderAction.variables?.id === row.id &&
                                folderAction.variables?.action === 'scan'
                              }
                              onClick={() =>
                                folderAction.mutate({
                                  id: row.id,
                                  action: 'scan',
                                })
                              }
                            >
                              {translate('ui.syncthing_rescan')}
                            </Button>
                            <Button
                              type="link"
                              size="small"
                              onClick={() => setIgnoresFolder(row)}
                            >
                              {translate('ui.syncthing_ignores')}
                            </Button>
                            {row.type === 'sendonly' && (
                              <Button
                                type="link"
                                size="small"
                                loading={
                                  folderAction.isPending &&
                                  folderAction.variables?.id === row.id &&
                                  folderAction.variables?.action === 'override'
                                }
                                onClick={() =>
                                  modal.confirm({
                                    zIndex: 1100,
                                    title: `${translate('ui.syncthing_override')}: ${row.label || row.id}`,
                                    okButtonProps: { danger: true },
                                    onOk: () =>
                                      folderAction.mutateAsync({
                                        id: row.id,
                                        action: 'override',
                                      }),
                                  })
                                }
                              >
                                {translate('ui.syncthing_override')}
                              </Button>
                            )}
                            {row.type === 'receiveonly' && (
                              <Button
                                type="link"
                                size="small"
                                loading={
                                  folderAction.isPending &&
                                  folderAction.variables?.id === row.id &&
                                  folderAction.variables?.action === 'revert'
                                }
                                onClick={() =>
                                  modal.confirm({
                                    zIndex: 1100,
                                    title: `${translate('ui.syncthing_revert')}: ${row.label || row.id}`,
                                    okButtonProps: { danger: true },
                                    onOk: () =>
                                      folderAction.mutateAsync({
                                        id: row.id,
                                        action: 'revert',
                                      }),
                                  })
                                }
                              >
                                {translate('ui.syncthing_revert')}
                              </Button>
                            )}
                            <Button
                              type="link"
                              size="small"
                              loading={
                                folderAction.isPending &&
                                folderAction.variables?.id === row.id &&
                                (folderAction.variables?.action === 'pause' ||
                                  folderAction.variables?.action === 'resume')
                              }
                              onClick={() =>
                                folderAction.mutate({
                                  id: row.id,
                                  action: row.paused ? 'resume' : 'pause',
                                })
                              }
                            >
                              {row.paused
                                ? translate('ui.syncthing_resume')
                                : translate('ui.syncthing_pause')}
                            </Button>
                            <Button
                              type="link"
                              size="small"
                              onClick={() =>
                                setFolderEditor({ value: row, editing: true })
                              }
                            >
                              {translate('ui.edit_3')}
                            </Button>
                            <Button
                              type="link"
                              size="small"
                              danger
                              loading={
                                removeFolder.isPending &&
                                removeFolder.variables === row.id
                              }
                              onClick={() =>
                                modal.confirm({
                                  zIndex: 1100,
                                  title: translate(
                                    'ui.syncthing_delete_folder_confirm',
                                    row.label || row.id,
                                  ),
                                  okButtonProps: { danger: true },
                                  onOk: () => removeFolder.mutateAsync(row.id),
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
                </Space>
              ),
            },
            {
              key: 'devices',
              label: translate('ui.syncthing_tab_devices'),
              children: !isRunning ? (
                <Alert
                  type="warning"
                  showIcon
                  message={translate('ui.syncthing_not_running_tip')}
                  action={
                    <Button
                      type="primary"
                      size="small"
                      disabled={busy}
                      onClick={() => control('start')}
                    >
                      {translate('ui.start')}
                    </Button>
                  }
                />
              ) : (
                <Space
                  direction="vertical"
                  size="middle"
                  style={{ width: '100%' }}
                >
                  {pendingDevices.length > 0 && (
                    <div className="app-settings-section">
                      <span className="app-settings-section-title">
                        {translate('ui.syncthing_pending_devices')}
                      </span>
                      {pendingDevices.map((dev) => (
                        <div key={dev.deviceId} className="app-settings-row">
                          <Space direction="vertical" size={0}>
                            <Typography.Text strong>
                              {dev.name || dev.address || dev.deviceId}
                            </Typography.Text>
                            <Typography.Text code style={{ fontSize: 12 }}>
                              {dev.deviceId}
                            </Typography.Text>
                          </Space>
                          <Space>
                            <Button
                              size="small"
                              type="primary"
                              onClick={() =>
                                setDeviceEditor({
                                  editing: false,
                                  value: {
                                    deviceId: dev.deviceId,
                                    name: dev.name || '',
                                    addresses: ['dynamic'],
                                    compression: 'metadata',
                                    introducer: false,
                                    autoAcceptFolders: false,
                                    paused: false,
                                  },
                                })
                              }
                            >
                              {translate('ui.syncthing_accept')}
                            </Button>
                            <Button
                              size="small"
                              loading={
                                dismissPendingDeviceMutation.isPending &&
                                dismissPendingDeviceMutation.variables ===
                                  dev.deviceId
                              }
                              onClick={() =>
                                dismissPendingDeviceMutation.mutate(
                                  dev.deviceId,
                                )
                              }
                            >
                              {translate('ui.syncthing_dismiss')}
                            </Button>
                          </Space>
                        </div>
                      ))}
                    </div>
                  )}

                  <div className="app-settings-toolbar">
                    <Button
                      type="primary"
                      onClick={() =>
                        setDeviceEditor({
                          editing: false,
                          value: {
                            deviceId: '',
                            name: '',
                            addresses: ['dynamic'],
                            compression: 'metadata',
                            introducer: false,
                            autoAcceptFolders: false,
                            paused: false,
                          },
                        })
                      }
                    >
                      {translate('ui.syncthing_add_device')}
                    </Button>
                    <Button
                      onClick={() => {
                        void devices.refetch();
                        void pending.refetch();
                      }}
                      loading={devices.isFetching || pending.isFetching}
                    >
                      {translate('ui.refresh_2')}
                    </Button>
                  </div>

                  {devices.error && (
                    <Alert
                      type="error"
                      showIcon
                      message={devices.error.message}
                    />
                  )}

                  <ContentSizedTable<SyncthingDevice>
                    rowKey="deviceId"
                    fillColumn={['name', 'addresses']}
                    loading={devices.isPending}
                    dataSource={deviceList}
                    pagination={false}
                    scroll={{ x: 'max-content' }}
                    columns={[
                      {
                        key: 'name',
                        title: translate('ui.syncthing_device_name'),
                        render: (_, row) => (
                          <Space direction="vertical" size={0}>
                            <Typography.Text strong>
                              {row.name || '—'}
                            </Typography.Text>
                            <Typography.Text
                              copyable
                              code
                              style={{ fontSize: 12 }}
                            >
                              {row.deviceId}
                            </Typography.Text>
                          </Space>
                        ),
                      },
                      {
                        title: translate('ui.status_3'),
                        render: (_, row) =>
                          row.paused ? (
                            <Tag color="default">
                              {translate('ui.syncthing_state_paused')}
                            </Tag>
                          ) : row.connected ? (
                            <Tag color="success">
                              {translate('ui.syncthing_conn_connected')} (
                              {Math.round(row.completion ?? 100)}%)
                            </Tag>
                          ) : (
                            <Tag color="warning">
                              {translate('ui.syncthing_conn_disconnected')}
                            </Tag>
                          ),
                      },
                      {
                        key: 'addresses',
                        title: translate('ui.syncthing_device_addresses'),
                        render: (_, row) =>
                          row.remoteAddress ||
                          row.addresses?.join(', ') ||
                          'dynamic',
                      },
                      {
                        title: translate('ui.traffic'),
                        render: (_, row) =>
                          row.inBytesTotal || row.outBytesTotal
                            ? `↑${formatSize(row.outBytesTotal ?? 0)} / ↓${formatSize(row.inBytesTotal ?? 0)}`
                            : '—',
                      },
                      {
                        title: translate('ui.actions_2'),
                        render: (_, row) => (
                          <Space>
                            <Button
                              type="link"
                              size="small"
                              loading={
                                toggleDevice.isPending &&
                                toggleDevice.variables?.id === row.deviceId
                              }
                              onClick={() =>
                                toggleDevice.mutate({
                                  id: row.deviceId,
                                  paused: !row.paused,
                                })
                              }
                            >
                              {row.paused
                                ? translate('ui.syncthing_resume')
                                : translate('ui.syncthing_pause')}
                            </Button>
                            <Button
                              type="link"
                              size="small"
                              onClick={() =>
                                setDeviceEditor({ value: row, editing: true })
                              }
                            >
                              {translate('ui.edit_3')}
                            </Button>
                            <Button
                              type="link"
                              size="small"
                              danger
                              loading={
                                removeDevice.isPending &&
                                removeDevice.variables === row.deviceId
                              }
                              onClick={() =>
                                modal.confirm({
                                  zIndex: 1100,
                                  title: translate(
                                    'ui.syncthing_delete_device_confirm',
                                    row.name || row.deviceId,
                                  ),
                                  okButtonProps: { danger: true },
                                  onOk: () =>
                                    removeDevice.mutateAsync(row.deviceId),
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
                </Space>
              ),
            },
            {
              key: 'options',
              label: translate('ui.syncthing_tab_options'),
              children: !isRunning ? (
                <Alert
                  type="warning"
                  showIcon
                  message={translate('ui.syncthing_not_running_tip')}
                  action={
                    <Button
                      type="primary"
                      size="small"
                      disabled={busy}
                      onClick={() => control('start')}
                    >
                      {translate('ui.start')}
                    </Button>
                  }
                />
              ) : overview.error ? (
                <Alert type="error" showIcon message={overview.error.message} />
              ) : overview.data?.options ? (
                <SyncthingOptionsForm
                  key={activeNodeId}
                  initial={overview.data.options}
                  saving={saveOptions.isPending}
                  onSave={(opts) => saveOptions.mutateAsync(opts)}
                />
              ) : (
                <Skeleton active />
              ),
            },
            {
              key: 'logs',
              label: translate('ui.syncthing_tab_logs'),
              children: (
                <div
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    height: '100%',
                    minHeight: 0,
                    overflow: 'hidden',
                  }}
                >
                  <Suspense fallback={<Skeleton active />}>
                    <SoftwareLogContent minHeight={0} url={SYNCTHING_LOG_URL} />
                  </Suspense>
                </div>
              ),
            },
          ]}
        />
      </Modal>

      {folderEditor && (
        <SyncthingFolderModal
          key={folderEditor.value.id || 'new'}
          folder={folderEditor.value}
          editing={folderEditor.editing}
          devices={deviceList}
          saving={saveFolder.isPending}
          onClose={() => setFolderEditor(undefined)}
          onSave={(value) =>
            saveFolder.mutateAsync({
              value,
              editing: folderEditor.editing,
            })
          }
        />
      )}

      {ignoresFolder && (
        <SyncthingIgnoresModal
          key={ignoresFolder.id}
          folder={ignoresFolder}
          onClose={() => setIgnoresFolder(undefined)}
        />
      )}

      {conflictsFolder && (
        <SyncthingConflictsModal
          key={conflictsFolder.id}
          folder={conflictsFolder}
          onClose={() => setConflictsFolder(undefined)}
        />
      )}

      {deviceEditor && (
        <SyncthingDeviceModal
          key={deviceEditor.value.deviceId || 'new'}
          device={deviceEditor.value}
          editing={deviceEditor.editing}
          saving={saveDevice.isPending}
          onClose={() => setDeviceEditor(undefined)}
          onSave={(value) =>
            saveDevice.mutateAsync({
              value,
              editing: deviceEditor.editing,
            })
          }
        />
      )}
    </>
  );
}

function SyncthingOptionsForm({
  initial,
  saving,
  onSave,
}: {
  initial: SyncthingOptions;
  saving: boolean;
  onSave: (value: SyncthingOptions) => Promise<unknown>;
}) {
  const [form] = Form.useForm<
    Omit<SyncthingOptions, 'listenAddresses'> & { listenAddressesText: string }
  >();

  useEffect(() => {
    if (form.isFieldsTouched()) return;
    form.setFieldsValue({
      ...initial,
      listenAddressesText: (initial.listenAddresses?.length
        ? initial.listenAddresses
        : ['default']
      ).join(', '),
    });
  }, [form, initial]);

  return (
    <div className="app-settings-section">
      <ApplicationSettingsForm
        form={form}
        initialValues={{
          ...initial,
          listenAddressesText: (initial.listenAddresses?.length
            ? initial.listenAddresses
            : ['default']
          ).join(', '),
        }}
        disabled={saving}
        onFinish={async (values) => {
          const listenAddresses = values.listenAddressesText
            .split(/[\n,]/)
            .map((item) => item.trim())
            .filter(Boolean);
          try {
            await onSave({
              deviceName: values.deviceName.trim(),
              listenAddresses:
                listenAddresses.length > 0 ? listenAddresses : ['default'],
              maxSendKbps: values.maxSendKbps ?? 0,
              maxRecvKbps: values.maxRecvKbps ?? 0,
              globalAnnounceEnabled: values.globalAnnounceEnabled,
              localAnnounceEnabled: values.localAnnounceEnabled,
              relaysEnabled: values.relaysEnabled,
              natEnabled: values.natEnabled,
            });
          } catch {
            // Error toast is handled by API client.
          }
        }}
      >
        <Form.Item
          name="deviceName"
          label={translate('ui.syncthing_device_name')}
          rules={[{ required: true, whitespace: true, max: 128 }]}
        >
          <Input maxLength={128} />
        </Form.Item>
        <Form.Item
          name="listenAddressesText"
          label={translate('ui.syncthing_listen_addresses')}
          extra={translate('ui.syncthing_listen_tip')}
        >
          <Input placeholder="default" />
        </Form.Item>
        <Form.Item
          name="maxSendKbps"
          label={translate('ui.syncthing_max_send_kbps')}
          extra={translate('ui.represents_no_speed_limit')}
        >
          <InputNumber min={0} precision={0} addonAfter="KB/s" />
        </Form.Item>
        <Form.Item
          name="maxRecvKbps"
          label={translate('ui.syncthing_max_recv_kbps')}
          extra={translate('ui.represents_no_speed_limit')}
        >
          <InputNumber min={0} precision={0} addonAfter="KB/s" />
        </Form.Item>
        <Form.Item
          name="globalAnnounceEnabled"
          label={translate('ui.syncthing_global_discovery')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item
          name="localAnnounceEnabled"
          label={translate('ui.syncthing_local_discovery')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item
          name="relaysEnabled"
          label={translate('ui.syncthing_relays')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item
          name="natEnabled"
          label={translate('ui.syncthing_nat')}
          valuePropName="checked"
        >
          <Switch />
        </Form.Item>
        <Form.Item>
          <Button type="primary" htmlType="submit" loading={saving}>
            {translate('ui.save_configuration')}
          </Button>
        </Form.Item>
      </ApplicationSettingsForm>
    </div>
  );
}
