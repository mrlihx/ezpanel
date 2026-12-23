import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Descriptions,
  Grid,
  Modal,
  Popover,
  Skeleton,
  Space,
  Tabs,
  Typography,
  theme,
} from 'antd';
import { Pause, Play } from 'lucide-react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  databaseInstance,
  databaseInstanceAction,
  databaseInstanceSettings,
  saveDatabaseInstanceSettings,
} from '../../api/software';
import {
  DatabasePort,
  DatabaseOptions,
  DatabaseStatus,
  DatabaseLogs,
  PostgresExtensions,
} from './DatabaseInstancePanels';
import { appSettingsModalStyles } from '../apps/ApplicationSettings';
import DatabaseConnectionDetails from './DatabaseConnectionDetails';
import DatabaseReplicationPanel from './DatabaseReplicationPanel';
import RedisReplicationPanel from './RedisReplicationPanel';
import { DatabaseSessionsPanel } from './DatabaseSessionsModal';

const CodeEditor = lazy(() => import('../../components/CodeEditor'));
const actions = {
  start: translate('ui.start'),
  stop: translate('ui.stop'),
  restart: translate('ui.restart'),
};

const labels = {
  service: translate('ui.services_2'),
  replication: translate('ui.master_slave_replication'),
  config: translate('ui.profile'),
  status: t('ui.load_status'),
  sessions: translate('ui.real_time_session'),
  performance: translate('ui.performance_adjustment'),
  options: translate('ui.configure_item'),
  error: translate('ui.error_logs'),
  slow: translate('ui.slow_log'),
  binlog: translate('ui.binary_log'),
  log: translate('ui.logs'),
  extensions: translate('ui.extension_installation'),
};
type Section = keyof typeof labels;
const sections: Record<string, Section[]> = {
  mysql: [
    'service',
    'config',
    'replication',
    'status',
    'sessions',
    'performance',
    'error',
    'slow',
    'binlog',
  ],
  redis: ['service', 'performance', 'replication', 'config', 'status', 'log'],
  mongodb: ['service', 'options', 'config', 'log'],
  postgresql: [
    'service',
    'config',
    'status',
    'sessions',
    'performance',
    'log',
    'slow',
    'extensions',
  ],
  memcached: ['service', 'config', 'status', 'performance'],
};

export default function DatabaseInstanceControl({
  engine,
  instanceId,
  serverId,
  name,
  version,
  running,
  onChanged,
  onAuthentication,
  link = false,
  initialOpen = false,
}: {
  engine: string;
  instanceId: string;
  serverId?: string;
  name: string;
  version?: string;
  running: boolean;
  onChanged: () => void;
  onAuthentication?: () => void;
  link?: boolean;
  initialOpen?: boolean;
}) {
  const { message, modal } = App.useApp();
  const { token } = theme.useToken();
  const client = useQueryClient();
  const [open, setOpen] = useState(initialOpen);
  const [hover, setHover] = useState(false);
  const [tab, setTab] = useState<Section>('service');
  const { md } = Grid.useBreakpoint();
  const [draft, setDraft] = useState<string>();
  const queryKey = ['database-instance', engine, instanceId];
  const detail = useQuery({
    queryKey,
    queryFn: ({ signal }) => databaseInstance(engine, instanceId, signal),
    enabled: open,
  });
  const config = useQuery({
    queryKey: [...queryKey, 'settings'],
    queryFn: ({ signal }) =>
      databaseInstanceSettings(engine, instanceId, signal),
    enabled: open && tab === 'config',
  });
  const control = useMutation({
    mutationFn: (action: keyof typeof actions) =>
      databaseInstanceAction(engine, instanceId, action),
    onSuccess: async (_, action) => {
      void client.invalidateQueries({
        queryKey,
      });
      onChanged();
      void message.success(translate('ui.instance_already', actions[action]));
    },
  });
  const save = useMutation({
    mutationFn: () =>
      saveDatabaseInstanceSettings(
        engine,
        instanceId,
        draft ?? config.data!.content,
        config.data!.revision,
      ),
    onSuccess: (settings) => {
      client.setQueryData([...queryKey, 'settings'], settings);
      void client.invalidateQueries({ queryKey: [...queryKey, 'options'] });
      setDraft(undefined);
      void message.success(
        translate(
          'ui.configure_saved_instance_applied_after_startup_or_restart',
        ),
      );
    },
  });
  const active = open ? (detail.data?.running ?? running) : running;
  const action = active ? 'stop' : 'start';
  const perform = (value: keyof typeof actions) => {
    setHover(false);
    if (value === 'start') control.mutate(value);
    else
      modal.confirm({
        title: translate('ui.confirm_action_on_target', actions[value], name),
        onOk: () => control.mutateAsync(value),
      });
  };
  const dirty = draft !== undefined && draft !== config.data?.content;
  function close() {
    const finish = () => {
      setOpen(false);
      setDraft(undefined);
    };
    if (dirty)
      modal.confirm({
        title: translate('ui.discard_unsaved_settings'),
        onOk: finish,
      });
    else finish();
  }
  function show() {
    setHover(false);
    setTab('service');
    setOpen(true);
  }
  const controls = (
    <Space wrap>
      <Button
        type={!active ? 'primary' : 'default'}
        disabled={control.isPending}
        onClick={() => perform(action)}
      >
        {actions[action]}
      </Button>
      <Button
        disabled={!active || control.isPending}
        onClick={() => perform('restart')}
      >
        {translate('ui.restart')}
      </Button>
    </Space>
  );
  return (
    <>
      {link ? (
        <Button type="link" style={{ padding: 0 }} onClick={show}>
          {translate('ui.settings_2')}
        </Button>
      ) : (
        <Popover open={hover} onOpenChange={setHover} content={controls}>
          <Button
            loading={control.isPending}
            icon={
              active ? (
                <Play
                  size={13}
                  strokeWidth={2.2}
                  fill="currentColor"
                  style={{ color: token.colorSuccess }}
                />
              ) : (
                <Pause
                  size={13}
                  strokeWidth={2.2}
                  style={{ color: token.colorError }}
                />
              )
            }
            iconPosition="end"
            onClick={() => show()}
          >
            {name}
            {version ? ` ${version}` : ''}
          </Button>
        </Popover>
      )}
      <Modal
        open={open}
        centered
        title={translate('ui.instance_settings', name)}
        width={1040}
        styles={appSettingsModalStyles}
        footer={null}
        onCancel={close}
        destroyOnHidden
        maskClosable={false}
      >
        <Tabs
          className="app-settings-tabs"
          tabPosition={md ? 'left' : 'top'}
          activeKey={tab}
          onChange={(key) => setTab(key as Section)}
          items={(sections[engine] ?? ['service', 'config']).map((section) => ({
            key: section,
            label:
              section === 'status' &&
              (engine === 'mysql' || engine === 'postgresql')
                ? translate('ui.current_status')
                : labels[section],
            children:
              tab !== section ? null : section === 'service' ? (
                <div className="app-settings-stack">
                  {detail.isPending && (
                    <Skeleton active paragraph={{ rows: 2 }} />
                  )}
                  {detail.error && (
                    <Alert
                      type="error"
                      showIcon
                      message={detail.error.message}
                    />
                  )}
                  {detail.data && (
                    <>
                      <div className="app-settings-section">
                        <div className="app-settings-section-title">
                          {translate('ui.basic_information')}
                        </div>
                        <Descriptions
                          size="small"
                          column={2}
                          styles={{
                            label: {
                              width: 84,
                              color: 'var(--ez-text-secondary)',
                            },
                          }}
                          items={[
                            {
                              key: 'status',
                              label: translate('ui.service_status'),
                              children: (
                                <Badge
                                  status={active ? 'success' : 'default'}
                                  text={
                                    active
                                      ? translate('ui.running_2')
                                      : translate('ui.stopped')
                                  }
                                />
                              ),
                            },
                            {
                              key: 'version',
                              label: translate('ui.current_version'),
                              children: (
                                <Typography.Text strong>
                                  {detail.data.version}
                                </Typography.Text>
                              ),
                            },
                          ]}
                        />
                        {detail.data.dataDir && (
                          <Descriptions
                            size="small"
                            column={1}
                            style={{ marginTop: 8 }}
                            styles={{
                              label: {
                                width: 84,
                                color: 'var(--ez-text-secondary)',
                              },
                            }}
                            items={[
                              {
                                key: 'data',
                                label: translate('ui.data_directory'),
                                children: (
                                  <Typography.Text
                                    code
                                    copyable
                                    style={{ wordBreak: 'break-all' }}
                                  >
                                    {detail.data.dataDir}
                                  </Typography.Text>
                                ),
                              },
                            ]}
                          />
                        )}
                        <div style={{ marginTop: 12 }}>
                          <Space wrap>
                            {controls}
                            {onAuthentication && (
                              <Button
                                onClick={() => {
                                  close();
                                  onAuthentication();
                                }}
                              >
                                {translate('ui.connection_authentication')}
                              </Button>
                            )}
                          </Space>
                        </div>
                      </div>
                      <div className="app-settings-section">
                        <div className="app-settings-section-title">
                          {translate('ui.connection_details')}
                        </div>
                        <DatabaseConnectionDetails
                          instance={detail.data}
                          engine={engine}
                        />
                      </div>
                      <div className="app-settings-section">
                        <div className="app-settings-section-title">
                          {translate('ui.network_and_port')}
                        </div>
                        <DatabasePort engine={engine} instance={detail.data} />
                      </div>
                    </>
                  )}
                </div>
              ) : section === 'replication' ? (
                engine === 'redis' ? (
                  <RedisReplicationPanel
                    id={instanceId}
                    running={active}
                    onChanged={() => {
                      void client.invalidateQueries({ queryKey });
                      onChanged();
                    }}
                  />
                ) : (
                  <DatabaseReplicationPanel
                    id={instanceId}
                    running={active}
                    onChanged={() => {
                      void client.invalidateQueries({ queryKey });
                      onChanged();
                    }}
                  />
                )
              ) : section === 'config' ? (
                <Space
                  direction="vertical"
                  size="middle"
                  style={{ width: '100%' }}
                >
                  {config.isPending && <Skeleton active />}
                  {config.error && (
                    <Alert
                      type="error"
                      showIcon
                      message={config.error.message}
                      action={
                        <Button onClick={() => void config.refetch()}>
                          {translate('ui.retry')}
                        </Button>
                      }
                    />
                  )}
                  {config.data && (
                    <>
                      <div className="app-settings-toolbar">
                        <Typography.Text code copyable>
                          {config.data.path}
                        </Typography.Text>
                        <Space>
                          <Button
                            disabled={save.isPending}
                            onClick={() => {
                              const reload = () => {
                                setDraft(undefined);
                                void config.refetch();
                              };
                              if (dirty)
                                modal.confirm({
                                  title: translate(
                                    'ui.discard_unsaved_changes_and_reload_them',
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
                            loading={save.isPending}
                            disabled={!dirty && !config.data.missing}
                            onClick={() => save.mutate()}
                          >
                            {translate('ui.save_configuration')}
                          </Button>
                        </Space>
                      </div>
                      {engine === 'memcached' && (
                        <Typography.Text type="secondary">
                          {translate(
                            'ui.enter_a_parameter_or_parameter_value_for_each',
                          )}
                        </Typography.Text>
                      )}
                      <div className="app-settings-editor-box">
                        <Suspense fallback={<Skeleton active />}>
                          <CodeEditor
                            path={config.data.path}
                            language={engine === 'mongodb' ? 'yaml' : undefined}
                            value={draft ?? config.data.content}
                            onChange={setDraft}
                          />
                        </Suspense>
                      </div>
                      <Typography.Text type="secondary">
                        {translate(
                          'ui.after_configuration_saves_you_need_to_restart_the',
                        )}
                      </Typography.Text>
                    </>
                  )}
                </Space>
              ) : section === 'performance' || section === 'options' ? (
                <DatabaseOptions
                  engine={engine}
                  id={instanceId}
                  instance={detail.data}
                  running={active}
                  onRestart={() => perform('restart')}
                />
              ) : section === 'status' ? (
                <DatabaseStatus
                  engine={engine}
                  id={instanceId}
                  running={active}
                />
              ) : section === 'sessions' ? (
                <DatabaseSessionsPanel
                  serverId={
                    serverId ??
                    `${engine === 'postgresql' ? 'pg' : engine}:${instanceId}`
                  }
                  running={active}
                />
              ) : section === 'extensions' ? (
                <PostgresExtensions id={instanceId} running={active} />
              ) : (
                <DatabaseLogs engine={engine} id={instanceId} kind={section} />
              ),
          }))}
        />
      </Modal>
    </>
  );
}
