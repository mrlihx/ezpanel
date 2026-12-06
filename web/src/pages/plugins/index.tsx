import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useState, type ReactNode } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  App,
  Alert,
  Button,
  Card,
  Checkbox,
  Flex,
  Form,
  Modal,
  Popconfirm,
  Space,
  Tag,
  Tooltip,
  Typography,
  Upload,
} from 'antd';
import { useQueryClient } from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  inspectPlugin,
  pluginAction,
  pluginDetail,
  pluginStatusLabel,
  usePluginList,
  type Detail,
  type Inspection,
  type Plugin,
} from '../../api/plugin';
import { request } from '../../api/client';
import TaskDrawer from '../../components/TaskDrawer';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';
import PluginSettings from './PluginSettings';
import PluginAccessReview from './PluginAccessReview';

type Mode = 'install' | 'enable' | 'uninstall';
export default function PluginsPage({
  keyword = '',
  renderList,
}: {
  keyword?: string;
  renderList?: (
    rows: Plugin[],
    actions: (p: Plugin) => ReactNode,
    importApp: () => void,
  ) => ReactNode;
}) {
  const { message, modal } = App.useApp();
  const navigate = useNavigate();
  const client = useQueryClient();
  const query = usePluginList(false, true);
  const [mode, setMode] = useState<Mode>();
  const [selected, setSelected] = useState<Plugin>();
  const [detail, setDetail] = useState<Detail>();
  const [inspection, setInspection] = useState<Inspection>();
  const [confirmedUploadId, setConfirmedUploadId] = useState<string>();
  const [signature, setSignature] = useState<File>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [settingsPluginId, setSettingsPluginId] = useState<string>();
  const [task, setTask] = useState<{
    id: string;
    action: string;
    pluginId?: string;
  }>();
  const [installed, setInstalled] = useState<string>();
  const [form] = Form.useForm();
  const existingPlugin =
    mode === 'install' && inspection
      ? query.data?.find((item) => item.id === inspection.manifest.id)
      : undefined;
  const isUpgrade = Boolean(
    mode === 'install' &&
    inspection &&
    (inspection.installedVersion || existingPlugin),
  );
  const currentVersion =
    inspection?.installedVersion || existingPlugin?.version || '';
  const needsRiskConfirmation = mode === 'install';
  const riskConfirmed =
    !!inspection && inspection.uploadId === confirmedUploadId;
  const refresh = () => client.invalidateQueries({ queryKey: ['plugins'] });
  const open = async (next: Mode, plugin?: Plugin) => {
    setMode(next);
    setSelected(plugin);
    setDetail(undefined);
    setInspection(undefined);
    setConfirmedUploadId(undefined);
    setSignature(undefined);
    setError('');
    form.resetFields();
    if (plugin) {
      setBusy(true);
      try {
        setDetail(await pluginDetail(plugin.id));
      } catch (e) {
        setError(
          e instanceof Error
            ? e.message
            : translate('ui.loading_details_failed'),
        );
      } finally {
        setBusy(false);
      }
    }
  };
  const inspect = async (file: File) => {
    setBusy(true);
    setError('');
    setInspection(undefined);
    setConfirmedUploadId(undefined);
    setDetail(undefined);
    setSelected(undefined);
    try {
      const result = await inspectPlugin(file, signature);
      const existing = query.data?.find(
        (item) => item.id === result.manifest.id,
      );
      if (result.installedVersion || existing) {
        setSelected(existing);
      }
      setInspection(result);
    } catch (e) {
      setError(e instanceof Error ? e.message : translate('ui.check_failed'));
    } finally {
      setBusy(false);
    }
  };
  const submit = async (values: { purgeData?: boolean }) => {
    if (!mode || busy || (needsRiskConfirmation && !riskConfirmed)) return;
    setBusy(true);
    setError('');
    try {
      if (mode === 'enable') {
        await pluginAction(selected!.id, 'enable');
        await refresh();
        setMode(undefined);
        message.success(translate('ui.plugin_rund'));
      } else {
        const data =
          mode === 'uninstall'
            ? { purgeData: !!values.purgeData }
            : { uploadId: inspection!.uploadId };
        const targetId = inspection?.manifest.id ?? selected?.id ?? '';
        const result =
          mode === 'install'
            ? isUpgrade
              ? await pluginAction<{ taskId: string }>(
                  targetId,
                  'upgrade',
                  data,
                )
              : await request<{ taskId: string }>('/api/plugins/install', {
                  method: 'POST',
                  data,
                  silentError: true,
                })
            : await pluginAction<{ taskId: string }>(selected!.id, mode, data);
        setTask({
          id: result.taskId,
          action: isUpgrade ? 'upgrade' : mode,
          pluginId: targetId,
        });
        void refresh();
        setMode(undefined);
      }
    } catch (e) {
      setError(
        e instanceof Error ? e.message : translate('ui.operation_failed'),
      );
      if (mode === 'enable' && selected?.type === 'process') {
        const tail = await request<{ content: string }>(
          `/api/plugins/${selected.id}/logs`,
          { params: { lines: 30 }, silentError: true },
        ).catch(() => null);
        if (tail?.content) setError((current) => `${current}\n${tail.content}`);
      }
    } finally {
      setBusy(false);
    }
  };
  const disable = async (plugin: Plugin) => {
    try {
      await pluginAction(plugin.id, 'disable');
      await refresh();
      message.success(translate('ui.plugin_disabled'));
    } catch (e) {
      message.error(
        e instanceof Error ? e.message : translate('ui.disable_failed'),
      );
    }
  };
  const settingsPlugin = query.data?.find(
    (plugin) => plugin.id === settingsPluginId,
  );
  const rollback = async (plugin: Plugin) => {
    try {
      const previous = await request<{
        version: string;
        revokedGrants?: string[];
      }>(`/api/plugins/${encodeURIComponent(plugin.id)}/rollback`, {
        silentError: true,
      });
      modal.confirm({
        title: translate(
          'ui.restore_and_i_m_not_sure_if_i',
          plugin.name,
          previous.version,
        ),
        content: (
          <>
            <p>
              {translate(
                'ui.private_data_will_be_returned_with_snapshot_plugins',
              )}
            </p>
            {!!previous.revokedGrants?.length && (
              <p>
                {translate(
                  'ui.items_that_require_re_authorization_or_creation_2',
                )}
                {previous.revokedGrants.join('、')}
              </p>
            )}
          </>
        ),
        okText: translate('ui.restore_2'),
        okButtonProps: { danger: true },
        onOk: async () => {
          try {
            const result = await pluginAction<{ taskId: string }>(
              plugin.id,
              'rollback',
              { version: previous.version },
            );
            setTask({
              id: result.taskId,
              action: translate('ui.restore_plugin_version'),
              pluginId: plugin.id,
            });
            void refresh();
          } catch (error) {
            void message.error(
              error instanceof Error
                ? error.message
                : translate('ui.restore_failed'),
            );
            throw error;
          }
        },
      });
    } catch (error) {
      void message.error(
        error instanceof Error
          ? error.message
          : translate('ui.failed_to_read_snapshot'),
      );
    }
  };
  const reviewed = mode === 'enable' ? detail : inspection;
  const permissionChanges = inspection?.permissionChanges;
  const hasPermissionChanges = !!(
    permissionChanges?.permissions?.length ||
    permissionChanges?.execAllow?.length ||
    permissionChanges?.fsRoots?.length ||
    inspection?.revokedGrants?.length
  );
  const pluginControls = (p: Plugin) => {
    const disabledByTask = !!p.activeTaskId;
    return (
      <Space wrap>
        {p.activeTaskId && (
          <Button
            onClick={() =>
              setTask({
                id: p.activeTaskId,
                action: t('ui.plugin_task'),
              })
            }
          >
            {translate('ui.view_tasks')}
          </Button>
        )}
        {p.runtimeStatus === 'running' && (
          <Button
            disabled={disabledByTask}
            onClick={() => {
              const target = `/p/${encodeURIComponent(p.id)}`;
              if (p.openMode === 'new_tab') {
                window.open(target, '_blank', 'noopener,noreferrer');
              } else {
                setSettingsPluginId(undefined);
                navigate(target);
              }
            }}
          >
            {translate('ui.open_3')}
          </Button>
        )}
        {p.enabled ? (
          <Popconfirm
            title={translate(
              'ui.confirm_to_stop_plugins_and_disconnect_their_connections',
            )}
            onConfirm={() => disable(p)}
          >
            <Button disabled={disabledByTask}>{translate('ui.stop')}</Button>
          </Popconfirm>
        ) : (
          <Button
            type="primary"
            disabled={disabledByTask}
            onClick={() => void open('enable', p)}
          >
            {translate('ui.start')}
          </Button>
        )}
        {p.type === 'process' && (
          <Button
            disabled={disabledByTask || !p.enabled}
            onClick={() =>
              modal.confirm({
                title:
                  p.runtimeStatus === 'failed'
                    ? translate('ui.confirm_retry_start_plugin')
                    : translate('ui.confirm_restart_plugin'),
                onOk: async () => {
                  try {
                    await pluginAction(p.id, 'restart');
                    await refresh();
                    message.success(translate('ui.plugin_restarted'));
                  } catch (e) {
                    message.error(
                      e instanceof Error
                        ? e.message
                        : translate('ui.restart_failed'),
                    );
                  }
                },
              })
            }
          >
            {p.runtimeStatus === 'failed'
              ? translate('ui.retry_start')
              : translate('ui.restart')}
          </Button>
        )}
        <Button disabled={disabledByTask} onClick={() => void rollback(p)}>
          {translate('ui.restore_history_version')}
        </Button>
        <Button
          danger
          disabled={disabledByTask}
          onClick={() => void open('uninstall', p)}
        >
          {translate('ui.uninstall')}
        </Button>
      </Space>
    );
  };
  const actions = (plugin: Plugin) => (
    <Space size={12}>
      <Button
        type="link"
        style={{ padding: 0 }}
        onClick={() => setSettingsPluginId(plugin.id)}
      >
        {translate('ui.settings_2')}
      </Button>
      <Button
        type="link"
        danger
        style={{ padding: 0 }}
        disabled={!!plugin.activeTaskId}
        onClick={() => void open('uninstall', plugin)}
      >
        {translate('ui.uninstall')}
      </Button>
    </Space>
  );
  return (
    <>
      {!renderList && (
        <Flex
          justify="space-between"
          align="center"
          style={{ marginBottom: SPACING.lg }}
        >
          <Button type="primary" onClick={() => void open('install')}>
            {translate('ui.import_extension_application')}
          </Button>
        </Flex>
      )}
      {query.error && (
        <Alert
          type="error"
          message={query.error.message}
          action={
            <Button onClick={() => void query.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
          style={{ marginBottom: SPACING.lg }}
        />
      )}
      {installed && (
        <Alert
          type="success"
          message={translate('ui.installed_not_yet_enabled')}
          action={
            <Button
              onClick={() => {
                const p = query.data?.find((row) => row.id === installed);
                if (p) void open('enable', p);
              }}
            >
              {translate('ui.enable_plugins')}
            </Button>
          }
          closable
          onClose={() => setInstalled(undefined)}
          style={{ marginBottom: SPACING.lg }}
        />
      )}
      {renderList ? (
        renderList(query.data ?? [], actions, () => void open('install'))
      ) : (
        <Card>
          <ContentSizedTable<Plugin>
            fillColumn="description"
            growColumns={['name']}
            rowKey="id"
            dataSource={(query.data ?? []).filter((item) =>
              `${item.name} ${item.id} ${item.description}`
                .toLowerCase()
                .includes(keyword.toLowerCase()),
            )}
            loading={query.isPending}
            pagination={false}
            locale={{ emptyText: translate('ui.plugin_not_installed_yet') }}
            columns={[
              {
                title: translate('ui.name_id'),
                key: 'name',
                render: (_, p) => (
                  <>
                    <Typography.Text strong>{p.name}</Typography.Text>
                    <br />
                    <Typography.Text type="secondary">{p.id}</Typography.Text>
                  </>
                ),
              },
              { title: translate('ui.version'), dataIndex: 'version' },
              {
                title: translate('ui.status_4'),
                key: 'status',
                render: (_, p) => (
                  <Tooltip title={p.runtimeError}>
                    <Tag
                      color={
                        p.runtimeStatus === 'running'
                          ? 'success'
                          : p.runtimeStatus === 'failed'
                            ? 'error'
                            : 'default'
                      }
                    >
                      {pluginStatusLabel[p.runtimeStatus] ?? p.runtimeStatus}
                    </Tag>
                  </Tooltip>
                ),
              },
              { title: translate('ui.description'), dataIndex: 'description' },
              {
                title: translate('ui.installation_time'),
                dataIndex: 'installedAt',
                render: formatTime,
              },
              {
                title: translate('ui.actions_2'),
                key: 'actions',
                render: (_, p) => actions(p),
              },
            ]}
          />
        </Card>
      )}
      <Modal
        title={
          mode === 'install'
            ? isUpgrade
              ? translate(
                  'ui.upgrade_plugin',
                  currentVersion,
                  inspection?.manifest.version ??
                    translate('ui.pending_examination'),
                )
              : translate('ui.import_extension_application')
            : mode === 'enable'
              ? translate('ui.enable_plugins')
              : translate('ui.uninstall_plugin')
        }
        open={!!mode}
        onCancel={() => {
          if (!busy) setMode(undefined);
        }}
        centered
        footer={
          <Flex
            align="center"
            wrap
            gap={SPACING.sm}
            style={{ textAlign: 'start' }}
          >
            {needsRiskConfirmation && inspection && (
              <Checkbox
                checked={riskConfirmed}
                disabled={busy}
                onChange={(event) =>
                  setConfirmedUploadId(
                    event.target.checked ? inspection.uploadId : undefined,
                  )
                }
              >
                {translate('ui.i_have_checked_plugin_privileges_and_risk_tips')}
              </Checkbox>
            )}
            <Button
              type="primary"
              danger={mode === 'uninstall'}
              htmlType="submit"
              form="plugin-operation-form"
              loading={busy}
              disabled={
                (needsRiskConfirmation && !riskConfirmed) ||
                (mode === 'enable' && !detail)
              }
              style={{ marginInlineStart: 'auto' }}
            >
              {translate('ui.confirm_2')}
              {mode === 'enable'
                ? translate('ui.enable')
                : mode === 'uninstall'
                  ? translate('ui.uninstall')
                  : isUpgrade
                    ? translate('ui.upgrade')
                    : translate('ui.install')}
            </Button>
          </Flex>
        }
        destroyOnHidden
        width={
          mode === 'uninstall' ? LAYOUT.modalWidth : LAYOUT.databaseModalWidth
        }
        styles={{
          body: {
            maxHeight: 'min(68dvh, calc(100dvh - 150px))',
            overflowY: 'auto',
          },
        }}
      >
        <Form
          id="plugin-operation-form"
          form={form}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          colon={false}
          onFinish={submit}
        >
          {error && (
            <Alert
              type="error"
              showIcon
              message={
                <pre style={{ whiteSpace: 'pre-wrap', margin: 0 }}>{error}</pre>
              }
              style={{ marginBottom: SPACING.lg }}
            />
          )}
          {mode === 'install' && (
            <Space wrap>
              <Upload
                beforeUpload={(file) => {
                  setSignature(file);
                  setInspection(undefined);
                  setError('');
                  return false;
                }}
                accept=".sig"
                showUploadList={false}
                disabled={busy}
              >
                <Button>{translate('ui.select_sign_file_optional')}</Button>
              </Upload>
              {signature && (
                <Tag
                  closable={!busy}
                  onClose={() => {
                    setSignature(undefined);
                    setInspection(undefined);
                    setError('');
                  }}
                >
                  {signature.name}
                </Tag>
              )}
              <Upload
                beforeUpload={(file) => {
                  void inspect(file);
                  return false;
                }}
                accept=".zip"
                showUploadList={false}
                disabled={busy}
              >
                <Button loading={busy}>
                  {translate('ui.select_zip_and_check')}
                </Button>
              </Upload>
              {inspection?.signatureVerified && (
                <Tag color="success">{translate('ui.signature_verified')}</Tag>
              )}
            </Space>
          )}
          {inspection && isUpgrade && (
            <Alert
              type="info"
              showIcon
              message={translate(
                'ui.is_already_installed_version_importing_will_upgrade_it',
                inspection.manifest.name,
                currentVersion,
              )}
              style={{ marginTop: SPACING.md, marginBottom: SPACING.md }}
            />
          )}
          {reviewed && (
            <PluginAccessReview
              manifest={reviewed.manifest}
              preview={reviewed.accessPreview}
              startCollapsed={needsRiskConfirmation}
            />
          )}
          {inspection && isUpgrade && hasPermissionChanges && (
            <Alert
              type="info"
              message={translate('ui.change_of_mandate')}
              description={
                <>
                  {!!permissionChanges?.permissions?.length && (
                    <div>
                      <Typography.Text strong>
                        {translate('ui.add_permissions')}
                      </Typography.Text>{' '}
                      {permissionChanges.permissions
                        ?.map(
                          (code) =>
                            inspection.accessPreview.permissions.find(
                              (item) => item.code === code,
                            )?.label ?? code,
                        )
                        .join('、')}
                    </div>
                  )}
                  {!!permissionChanges?.execAllow?.length && (
                    <div>
                      <Typography.Text strong>
                        {translate('ui.add_command')}
                      </Typography.Text>{' '}
                      {permissionChanges.execAllow.join('、')}
                    </div>
                  )}
                  {!!permissionChanges?.fsRoots?.length && (
                    <div>
                      <Typography.Text strong>
                        {translate('ui.added_or_expanded_directory')}
                      </Typography.Text>{' '}
                      {permissionChanges.fsRoots.join('、')}
                    </div>
                  )}
                  {!!inspection.revokedGrants?.length && (
                    <div>
                      {translate(
                        'ui.items_that_require_re_authorization_or_creation',
                      )}{' '}
                      {inspection.revokedGrants.join('、')}
                    </div>
                  )}
                </>
              }
              style={{ marginBottom: SPACING.lg }}
            />
          )}
          {inspection && isUpgrade && (
            <Typography.Text type="secondary">
              {translate(
                'ui.upgrade_snapshots_only_for_plugins_configurations_and_data',
              )}
            </Typography.Text>
          )}
          {mode === 'uninstall' && (
            <>
              <Alert
                type="warning"
                showIcon
                message={translate(
                  'ui.confirm_uninstall_custom_application',
                  selected?.name ?? selected?.id,
                )}
                description={translate(
                  'ui.only_the_panel_hosting_configuration_and_kv_are',
                )}
                style={{ marginBottom: SPACING.lg }}
              />
              <Form.Item
                name="purgeData"
                valuePropName="checked"
                initialValue={false}
              >
                <Checkbox>
                  {translate(
                    'ui.also_remove_plugin_private_data_non_recoverable',
                  )}
                </Checkbox>
              </Form.Item>
            </>
          )}
        </Form>
      </Modal>
      {settingsPlugin && (
        <PluginSettings
          key={`${settingsPlugin.id}:${settingsPlugin.version}`}
          plugin={settingsPlugin}
          serviceActions={pluginControls(settingsPlugin)}
          onClose={() => setSettingsPluginId(undefined)}
          onChanged={refresh}
        />
      )}
      <TaskDrawer
        taskId={task?.id ?? null}
        open={!!task}
        title={task?.action ?? translate('ui.plugin_task')}
        onClose={() => setTask(undefined)}
        onSettled={() => void refresh()}
        onSuccess={() => {
          if (task?.action === 'install') {
            setInstalled(task.pluginId);
            message.success(translate('ui.installed_not_yet_enabled'));
          } else {
            if (
              task?.action === 'uninstall' &&
              task.pluginId === settingsPluginId
            )
              setSettingsPluginId(undefined);
            message.success(translate('ui.plugin_task_completed'));
          }
        }}
      />
    </>
  );
}
