import { bi, t as translate } from '../../i18n';
import LogPathLink from '../../components/LogPathLink';
import LogText from '../../components/LogText';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Descriptions,
  Grid,
  Modal,
  Segmented,
  Skeleton,
  Space,
  Switch,
  Tabs,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import {
  applicationGuard,
  saveApplicationGuard,
  applicationLogs,
  applicationSettings,
  saveApplicationSettings,
  type Application,
} from '../../api/software';
import { Fail2banIPList, Fail2banRules } from '../security/Fail2banProtection';
import NginxSettings from './NginxSettings';
import PHPSettings from './PHPSettings';
import PhpMyAdminSettings from './PhpMyAdminSettings';
import { SPACING } from '../../styles/tokens';
import {
  ClamAVHistory,
  ClamAVQuarantine,
  ClamAVSettings,
} from './ClamAVVisual';
import { FTPServiceSettings, FTPUsers } from './FTPVisual';
import RsyncVisual from './RsyncVisual';
import RsyncWorkspace from './RsyncWorkspace';
import {
  OpenRestyDefaultPagesPanel,
  OpenRestyDefaultSitePanel,
  OpenRestyLoadPanel,
  OpenRestyPerformancePanel,
  OpenRestyTLSPanel,
} from './OpenRestyAdvancedPanels';
import './apps.css';
const FRPSettings = lazy(() => import('./FRPSettings'));
const SyncthingSettings = lazy(() => import('./SyncthingSettings'));
const CloudflaredSettings = lazy(() => import('./CloudflaredSettings'));
const TailscaleSettings = lazy(() => import('./TailscaleSettings'));
const CodeEditor = lazy(() => import('../../components/CodeEditor'));
const SupervisorPrograms = lazy(() => import('./SupervisorPrograms'));
const SoftwareLogContent = lazy(() => import('./SoftwareLogContent'));

const toolSettings: Record<
  string,
  { label: string; help: string; extra?: { label: string; value: string }[] }
> = {
  ftp: {
    label: translate('ui.profile'),
    help: translate(
      'ui.modify_configuration_to_restart_pure_ftpd_application_the',
    ),
    extra: [
      { label: translate('ui.listening_address'), value: 'bind' },
      { label: translate('ui.passive_port'), value: 'passive' },
    ],
  },
  supervisor: {
    label: translate('ui.profile'),
    help: translate('ui.edits_the_supervisor_master_profile_the_daemons_can'),
  },
  clamav: {
    label: translate('ui.scan_settings'),
    help: translate('ui.configure_the_scan_threads_file_size_caps_and'),
    extra: [
      { label: translate('ui.virus_repository_update'), value: 'updates' },
    ],
  },
  rsync: {
    label: translate('ui.synchronization_module'),
    help: translate('ui.sets_the_synchronized_module_using_the_absolute_path'),
    extra: [
      { label: translate('ui.authentication_account'), value: 'credentials' },
    ],
  },
};
export const appSettingsModalStyles = {
  body: {
    height: 'clamp(480px, 72dvh, 760px)',
    display: 'flex',
    flexDirection: 'column' as const,
    overflow: 'hidden',
    paddingTop: 10,
  },
};
export type ApplicationSettingsProps = {
  app: Application;
  busy: boolean;
  control: (action: 'start' | 'stop' | 'restart' | 'reload') => void;
  uninstall: () => void;
  onClose: () => void;
  onAuthentication?: () => void;
};
export default function ApplicationSettings(props: ApplicationSettingsProps) {
  if (props.app.id === 'frp')
    return (
      <Suspense fallback={<Skeleton active />}>
        <FRPSettings {...props} />
      </Suspense>
    );
  if (props.app.id === 'syncthing')
    return (
      <Suspense fallback={<Skeleton active />}>
        <SyncthingSettings {...props} />
      </Suspense>
    );
  if (props.app.id === 'cloudflared')
    return (
      <Suspense fallback={<Skeleton active />}>
        <CloudflaredSettings {...props} />
      </Suspense>
    );
  if (props.app.id === 'tailscale')
    return (
      <Suspense fallback={<Skeleton active />}>
        <TailscaleSettings {...props} />
      </Suspense>
    );
  if (props.app.id === 'phpmyadmin') return <PhpMyAdminSettings {...props} />;
  if (props.app.id === 'nginx') return <NginxSettings {...props} />;
  if (props.app.id.startsWith('php-')) return <PHPSettings {...props} />;
  return <GenericSettings {...props} />;
}
function GenericSettings({
  app,
  busy,
  control,
  uninstall,
  onClose,
  onAuthentication,
}: ApplicationSettingsProps) {
  const { message, modal } = App.useApp();
  const fail2ban = app.id === 'fail2ban';
  const ftp = app.id === 'ftp';
  const clamav = app.id === 'clamav';
  const rsync = app.id === 'rsync';
  const canReload = ['openresty', 'fail2ban', 'supervisor'].includes(app.id);
  const { md } = Grid.useBreakpoint();
  const [tab, setTab] = useState(fail2ban ? 'rules' : 'service');
  const [configKind, setConfigKind] = useState('');
  const [draft, setDraft] = useState<string>();
  const [saving, setSaving] = useState(false);
  const [guardSaving, setGuardSaving] = useState(false);
  const tool = toolSettings[app.id];
  const showGuard =
    app.pkgManager !== 'Docker' && app.manageable && app.running !== null;
  const guard = useQuery({
    queryKey: ['app-guard', app.id],
    queryFn: () => applicationGuard(app.id),
    enabled: tab === 'service' && showGuard,
  });
  const config = useQuery({
    queryKey: ['app-settings', app.id, configKind],
    queryFn: () => applicationSettings(app.id, configKind),
    enabled: tab === 'config' && app.manageable,
  });
  const logs = useQuery({
    queryKey: ['app-logs', app.id],
    queryFn: () => applicationLogs(app.id),
    enabled: tab === 'logs' && app.manageable && app.id !== 'supervisor',
  });
  const dirty = draft !== undefined && draft !== config.data?.content;
  const close = () => {
    if (dirty)
      modal.confirm({
        title: translate('ui.discard_unsaved_settings'),
        onOk: onClose,
      });
    else onClose();
  };
  async function save() {
    if (!config.data) return;
    setSaving(true);
    try {
      await saveApplicationSettings(
        app.id,
        draft ?? config.data.content,
        config.data.revision,
        configKind,
      );
      setDraft(undefined);
      await config.refetch();
      message.success(
        app.id === 'supervisor'
          ? translate('ui.main_configuration_saved')
          : canReload
            ? translate(
                'ui.configuration_saved_effective_after_reloading_configuration',
              )
            : translate('ui.configure_saved'),
      );
    } finally {
      setSaving(false);
    }
  }
  return (
    <Modal
      open
      centered
      title={translate('ui.settings', app.name)}
      width={app.id === 'supervisor' ? 1280 : 1040}
      styles={appSettingsModalStyles}
      onCancel={close}
      footer={null}
      destroyOnHidden
      maskClosable={false}
    >
      <Tabs
        className="app-settings-tabs"
        tabPosition={md ? 'left' : 'top'}
        activeKey={tab}
        onChange={setTab}
        items={[
          ...(fail2ban
            ? [
                {
                  key: 'rules',
                  label: translate('ui.protection_of_services'),
                  children: <Fail2banRules />,
                },
                {
                  key: 'blacklist',
                  label: translate('ui.ip_blacklist'),
                  children: <Fail2banIPList list="blacklist" />,
                },
                {
                  key: 'whitelist',
                  label: translate('ui.ip_white_list'),
                  children: <Fail2banIPList list="whitelist" />,
                },
              ]
            : []),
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
                        children:
                          app.running === null ? (
                            <Badge
                              status="default"
                              text={translate('ui.no_independent_service')}
                            />
                          ) : (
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
                      ...(app.installDir
                        ? [
                            {
                              key: 'installDir',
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
                      ...(app.dataDir
                        ? [
                            {
                              key: 'dataDir',
                              label: translate('ui.data_directory'),
                              span: 2,
                              children: (
                                <Typography.Text code copyable>
                                  {app.dataDir}
                                </Typography.Text>
                              ),
                            },
                          ]
                        : []),
                    ]}
                  />
                </div>
                {app.reason && (
                  <Alert type="info" showIcon message={app.reason} />
                )}
                {((app.manageable && app.running !== null) ||
                  onAuthentication) && (
                  <div className="app-settings-section">
                    <div className="app-settings-section-title">
                      {translate('ui.service_control')}
                    </div>
                    <Space wrap>
                      {app.manageable && app.running !== null && (
                        <>
                          <Button
                            type={!app.running ? 'primary' : 'default'}
                            disabled={busy || app.running}
                            onClick={() => control('start')}
                          >
                            {translate('ui.start')}
                          </Button>
                          <Button
                            disabled={busy || !app.running}
                            onClick={() => control('stop')}
                          >
                            {translate('ui.stop')}
                          </Button>
                          <Button
                            disabled={busy}
                            onClick={() => control('restart')}
                          >
                            {translate('ui.restart')}
                          </Button>
                          {canReload && (
                            <Button
                              disabled={busy || !app.running}
                              onClick={() => control('reload')}
                            >
                              {translate('ui.reload_configuration')}
                            </Button>
                          )}
                        </>
                      )}
                      {onAuthentication && (
                        <Button onClick={onAuthentication}>
                          {translate('ui.local_authentication')}
                        </Button>
                      )}
                    </Space>
                  </div>
                )}
                {app.manageable && ftp && (
                  <div className="app-settings-section">
                    <FTPServiceSettings />
                  </div>
                )}
                {app.manageable && clamav && (
                  <div className="app-settings-section">
                    <ClamAVSettings tab="service" />
                  </div>
                )}
                {showGuard && (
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
                            message.success(
                              translate('ui.process_daemon_settings_saved'),
                            );
                          } finally {
                            setGuardSaving(false);
                          }
                        }}
                      />
                    </div>
                    {guard.error && (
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
          ...(app.manageable && app.id === 'supervisor'
            ? [
                {
                  key: 'programs',
                  label: translate('ui.process_management'),
                  children: (
                    <Suspense fallback={<Skeleton active />}>
                      <SupervisorPrograms
                        busy={busy}
                        active={tab === 'programs'}
                      />
                    </Suspense>
                  ),
                },
              ]
            : []),
          ...(app.manageable && ftp
            ? [
                {
                  key: 'ftp-users',
                  label: translate('ui.user_management'),
                  children: <FTPUsers />,
                },
              ]
            : []),
          ...(app.manageable && rsync
            ? [
                {
                  key: 'rsync-send',
                  label: translate('ui.send_task'),
                  children: <RsyncWorkspace section="send" busy={busy} />,
                },
                {
                  key: 'rsync-receive',
                  label: translate('ui.accept_tasks'),
                  children: (
                    <RsyncVisual
                      running={!!app.running}
                      busy={busy}
                      onToggle={() => control(app.running ? 'stop' : 'start')}
                    />
                  ),
                },
                {
                  key: 'rsync-rules',
                  label: translate('ui.exclusion_rules'),
                  children: <RsyncWorkspace section="rules" busy={busy} />,
                },
              ]
            : []),
          ...(app.manageable && clamav
            ? [
                {
                  key: 'clamav-scan',
                  label: translate('ui.virus_detection'),
                  children: <ClamAVSettings tab="scan" />,
                },
                {
                  key: 'clamav-quarantine',
                  label: translate('ui.segregation_directory'),
                  children: <ClamAVQuarantine />,
                },
                {
                  key: 'clamav-history',
                  label: translate('ui.test_logs'),
                  children: <ClamAVHistory />,
                },
              ]
            : []),
          ...(app.id === 'openresty'
            ? [
                {
                  key: 'default-pages',
                  label: bi('默认页面', 'Default Pages'),
                  disabled: !app.manageable,
                  children: <OpenRestyDefaultPagesPanel />,
                },
                {
                  key: 'default-site',
                  label: translate('ui.default_site'),
                  disabled: !app.manageable,
                  children: <OpenRestyDefaultSitePanel />,
                },
                {
                  key: 'tls',
                  label: translate('ui.tls_settings'),
                  disabled: !app.manageable,
                  children: <OpenRestyTLSPanel />,
                },
              ]
            : []),
          ...(!fail2ban
            ? [
                {
                  key: 'config',
                  label: tool?.label ?? translate('ui.configure_changes'),
                  disabled: !app.manageable || app.id === 'mysql-client',
                  children: (
                    <Space
                      direction="vertical"
                      size={SPACING.md}
                      style={{ width: '100%' }}
                    >
                      {tool && (
                        <Typography.Text type="secondary">
                          {tool.help}
                        </Typography.Text>
                      )}
                      {tool?.extra &&
                        (app.id !== 'ftp' || app.pkgManager === 'apt-get') && (
                          <Segmented
                            value={configKind}
                            disabled={saving}
                            options={[
                              { label: tool.label, value: '' },
                              ...tool.extra,
                            ]}
                            onChange={(kind) => {
                              const change = () => {
                                setDraft(undefined);
                                setConfigKind(kind);
                              };
                              if (dirty)
                                modal.confirm({
                                  title: translate(
                                    'ui.discard_unsaved_settings',
                                  ),
                                  onOk: change,
                                });
                              else change();
                            }}
                          />
                        )}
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
                              <Space>
                                <Button
                                  disabled={saving}
                                  onClick={() => {
                                    if (dirty)
                                      modal.confirm({
                                        title: translate(
                                          'ui.discard_unsaved_changes_and_reload_them',
                                        ),
                                        onOk: async () => {
                                          setDraft(undefined);
                                          await config.refetch();
                                        },
                                      });
                                    else void config.refetch();
                                  }}
                                >
                                  {translate('ui.reload')}
                                </Button>
                                <Button
                                  type="primary"
                                  loading={saving}
                                  disabled={
                                    (!dirty && !config.data.missing) || busy
                                  }
                                  onClick={() => void save()}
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
                              {app.id === 'supervisor'
                                ? translate(
                                    'ui.process_configuration_can_be_applied_by_loading_and',
                                  )
                                : canReload
                                  ? translate(
                                      'ui.save_and_click_on_the_reload_configuration_of',
                                    )
                                  : translate(
                                      'ui.after_saving_make_the_configuration_effective_as_required',
                                    )}
                            </Typography.Text>
                            {app.id === 'mysql' &&
                              app.pkgManager === '官方软件源' && (
                                <Alert
                                  type="info"
                                  message={translate(
                                    'ui.mysql_root_password_first_installed_saved_on_a',
                                    app.initialPasswordPath ??
                                      '/opt/ezpanel/apps/mysql/default/.state/root-password',
                                  )}
                                />
                              )}
                          </>
                        )
                      )}
                    </Space>
                  ),
                },
              ]
            : []),
          ...(app.id === 'openresty'
            ? [
                {
                  key: 'load',
                  label: translate('ui.load_status'),
                  disabled: !app.manageable,
                  children: <OpenRestyLoadPanel active={tab === 'load'} />,
                },
                {
                  key: 'performance',
                  label: translate('ui.performance_adjustment'),
                  disabled: !app.manageable,
                  children: <OpenRestyPerformancePanel />,
                },
              ]
            : []),
          {
            key: 'logs',
            label:
              app.id === 'supervisor'
                ? translate('ui.logs')
                : app.id === 'openresty'
                  ? translate('ui.error_logs')
                  : translate('ui.runtime_logs'),
            disabled: !app.manageable || app.running === null,
            children:
              app.id === 'supervisor' ? (
                <Suspense fallback={<Skeleton active />}>
                  {tab === 'logs' && (
                    <SoftwareLogContent url="/api/software/supervisor/log?kind=stdout" />
                  )}
                </Suspense>
              ) : (
                <Space
                  direction="vertical"
                  size={SPACING.md}
                  style={{ width: '100%' }}
                >
                  <div className="app-settings-toolbar">
                    <Typography.Text type="secondary">
                      {translate('ui.log_recent_24h_hint')}
                    </Typography.Text>
                    <Button
                      loading={logs.isFetching}
                      onClick={() => void logs.refetch()}
                    >
                      {translate('ui.refresh_logs')}
                    </Button>
                  </div>
                  <LogPathLink
                    path={logs.data?.path}
                    size={logs.data?.size}
                    onNavigate={onClose}
                  />
                  {logs.error && (
                    <Alert type="error" message={logs.error.message} />
                  )}
                  <LogText
                    downloadPath={logs.data?.path}
                    downloadSize={logs.data?.size}
                    style={{
                      height: 'max(360px, calc(72dvh - 125px))',
                      overflow: 'auto',
                      whiteSpace: 'pre-wrap',
                    }}
                  >
                    {logs.data?.content ||
                      translate('ui.no_service_log_for_now')}
                  </LogText>
                </Space>
              ),
          },
        ]}
      />
    </Modal>
  );
}
