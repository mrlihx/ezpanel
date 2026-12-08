import { t as translate } from '../../i18n';
import { lazy, Suspense, useEffect, useState } from 'react';
import {
  Alert,
  App,
  AutoComplete,
  Badge,
  Button,
  Card,
  Descriptions,
  Form,
  Grid,
  Modal,
  Select,
  Skeleton,
  Space,
  Tabs,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ApplicationInstallGuide from '../../components/ApplicationInstallGuide';
import {
  applicationSources,
  applicationVersions,
  DEFAULT_GITHUB_MIRRORS,
  GITHUB_PROXY_PATTERN,
} from '../../api/software';
import {
  frpAction,
  frpServices,
  type FRPRole,
  type FRPService,
} from '../../api/frp';
import { useMessageBox } from '../../stores/messageBox';
import { LOCAL_NODE_ID, useNodeStore } from '../../stores/node';
import {
  appSettingsModalStyles,
  type ApplicationSettingsProps,
} from './ApplicationSettings';
import FRPConfiguration from './FRPConfiguration';
import './frp.css';
const SoftwareLogContent = lazy(() => import('./SoftwareLogContent'));

export default function FRPSettings({
  app,
  busy,
  onClose,
}: ApplicationSettingsProps) {
  const { modal, message } = App.useApp();
  const { md } = Grid.useBreakpoint();
  const client = useQueryClient();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const [tab, setTab] = useState('service');
  const [logRole, setLogRole] = useState<FRPRole>('frps');
  const [dirty, setDirty] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [installing, setInstalling] = useState<FRPRole>();
  const [version, setVersion] = useState<string>();
  const [githubProxy, setGithubProxy] = useState('');
  const nodeSuffix =
    activeNodeId && activeNodeId !== LOCAL_NODE_ID ? `.${activeNodeId}` : '';
  const frpProxyStorageKey = `ezpanel.install-source${nodeSuffix}.frp.githubProxy`;
  const services = useQuery({
    queryKey: ['frp-services'],
    queryFn: frpServices,
  });
  const sources = useQuery({
    queryKey: ['app-sources', 'frp', activeNodeId],
    queryFn: () => applicationSources('frp'),
    enabled: !!installing,
  });
  const versions = useQuery({
    queryKey: ['app-versions', 'frp', 'official', ''],
    queryFn: () => applicationVersions('frp'),
    enabled: !!installing,
  });
  useEffect(() => {
    void client.invalidateQueries({ queryKey: ['frp-services'] });
  }, [
    app.installed,
    app.instanceCount,
    app.version,
    app.running,
    busy,
    client,
  ]);
  const discard = (next: () => void) => {
    if (dirty)
      modal.confirm({
        title: translate('ui.discard_unsaved_settings'),
        onOk: () => {
          setDirty(false);
          next();
        },
      });
    else next();
  };
  async function action(
    role: FRPRole,
    operation: string,
    selectedVersion?: string,
    selectedProxy?: string,
  ) {
    setSubmitting(true);
    try {
      const result = await frpAction(
        role,
        operation,
        selectedVersion,
        selectedProxy,
      );
      if ('taskId' in result) {
        setInstalling(undefined);
        useMessageBox.getState().show(result.taskId);
        await client.invalidateQueries({ queryKey: ['software-tasks'] });
      } else {
        client.setQueryData(['frp-services'], result);
        await client.invalidateQueries({ queryKey: ['software-catalog'] });
        const labels: Record<string, string> = {
          start: translate('ui.started'),
          stop: translate('ui.stopped'),
          restart: translate('ui.restarted'),
          reload: translate('ui.remounted_configuration'),
        };
        message.success(`${role} ${labels[operation]}`);
      }
    } finally {
      setSubmitting(false);
    }
  }
  const showInstall = (role: FRPRole) => {
    setVersion(app.version ?? undefined);
    setGithubProxy(localStorage.getItem(frpProxyStorageKey) ?? '');
    setInstalling(role);
  };
  const trimmedProxy = githubProxy.trim();
  const proxyInvalid =
    trimmedProxy !== '' && !GITHUB_PROXY_PATTERN.test(trimmedProxy);
  const githubMirrors = sources.data?.githubMirrors ?? [
    ...DEFAULT_GITHUB_MIRRORS,
  ];
  const rows = services.data?.list ?? [];
  const unavailable = busy || submitting;
  return (
    <>
      <Modal
        open
        centered
        title={translate('ui.frp_service_settings')}
        width={1040}
        styles={appSettingsModalStyles}
        footer={null}
        maskClosable={false}
        onCancel={() => discard(onClose)}
        destroyOnHidden
      >
        <Tabs
          className="app-settings-tabs frp-settings-tabs"
          tabPosition={md ? 'left' : 'top'}
          activeKey={tab}
          onChange={(key) => discard(() => setTab(key))}
          destroyOnHidden
          items={[
            {
              key: 'service',
              label: translate('ui.services_2'),
              children: (
                <div className="frp-service-content">
                  <div className="app-settings-toolbar">
                    <Typography.Text type="secondary">
                      {translate(
                        'ui.the_default_installed_frps_frpc_can_be_installed',
                      )}
                    </Typography.Text>
                    <Button
                      onClick={() => {
                        void services.refetch();
                        void client.invalidateQueries({
                          queryKey: ['software-catalog'],
                        });
                      }}
                      loading={services.isFetching}
                    >
                      {translate('ui.refresh_2')}
                    </Button>
                  </div>
                  {services.error && (
                    <Alert type="error" message={services.error.message} />
                  )}
                  {services.isPending ? (
                    <Skeleton active />
                  ) : (
                    <div className="frp-service-grid">
                      {rows.map((row) => (
                        <ServiceCard
                          key={row.role}
                          service={row}
                          busy={unavailable}
                          onAction={(operation) => {
                            if (operation === 'install') {
                              showInstall(row.role);
                              return;
                            }
                            if (
                              operation === 'uninstall' ||
                              operation === 'reinstall'
                            )
                              modal.confirm({
                                title:
                                  operation === 'uninstall'
                                    ? translate(
                                        'ui.uninstall_service',
                                        row.role,
                                      )
                                    : translate(
                                        'ui.reinstall_2',
                                        row.role,
                                        row.version,
                                      ),
                                content: translate(
                                  'ui.keeps_the_profile_file_and_log_re_installation',
                                ),
                                okButtonProps: {
                                  danger: operation === 'uninstall',
                                },
                                onOk: () =>
                                  action(
                                    row.role,
                                    operation,
                                    undefined,
                                    operation === 'reinstall'
                                      ? localStorage
                                          .getItem(frpProxyStorageKey)
                                          ?.trim() || undefined
                                      : undefined,
                                  ),
                              });
                            else if (
                              operation === 'restart' ||
                              operation === 'stop'
                            )
                              modal.confirm({
                                title: translate(
                                  'ui.confirm_action_on_target',
                                  operation === 'restart'
                                    ? translate('ui.restart')
                                    : translate('ui.stop'),
                                  row.role,
                                ),
                                content: translate(
                                  'ui.the_existing_penetrator_connection_will_be_broken',
                                ),
                                onOk: () => action(row.role, operation),
                              });
                            else void action(row.role, operation);
                          }}
                        />
                      ))}
                    </div>
                  )}
                </div>
              ),
            },
            ...(['frps', 'frpc'] as const).map((role) => ({
              key: role,
              label:
                role === 'frps'
                  ? translate('ui.frp_server')
                  : translate('ui.frp_client'),
              children: services.isPending ? (
                <Skeleton active />
              ) : services.isError ? (
                <Alert
                  showIcon
                  type="error"
                  message={services.error.message}
                  action={
                    <Button onClick={() => void services.refetch()}>
                      {translate('ui.retest')}
                    </Button>
                  }
                />
              ) : rows.find((row) => row.role === role)?.installed ? (
                <FRPConfiguration
                  role={role}
                  busy={unavailable}
                  onDirty={setDirty}
                />
              ) : (
                <div style={{ height: '100%', overflowY: 'auto' }}>
                  <ApplicationInstallGuide
                    name={role}
                    install={() => showInstall(role)}
                    onDetect={() => void services.refetch()}
                    installDisabled={unavailable}
                    description={translate(
                      'ui.select_the_official_version_to_install_and_keep',
                    )}
                  />
                </div>
              ),
            })),
            {
              key: 'logs',
              label: translate('ui.logs'),
              children: (
                <div className="frp-logs">
                  <Tabs
                    activeKey={logRole}
                    onChange={(key) => setLogRole(key as FRPRole)}
                    items={[
                      { key: 'frps', label: 'frps' },
                      { key: 'frpc', label: 'frpc' },
                    ]}
                  />
                  <Suspense fallback={<Skeleton active />}>
                    <SoftwareLogContent
                      key={logRole}
                      minHeight={0}
                      url={`/api/software/frp/services/${logRole}/log?source=file`}
                    />
                  </Suspense>
                </div>
              ),
            },
          ]}
        />
      </Modal>
      <Modal
        open={!!installing}
        title={translate('ui.install_2', installing ?? '')}
        confirmLoading={submitting}
        okButtonProps={{
          disabled:
            !(version ?? versions.data?.list[0]?.version) ||
            versions.isFetching ||
            proxyInvalid,
        }}
        onCancel={() => setInstalling(undefined)}
        onOk={() => {
          if (!installing || proxyInvalid) return;
          if (trimmedProxy) {
            localStorage.setItem(frpProxyStorageKey, trimmedProxy);
          } else {
            localStorage.removeItem(frpProxyStorageKey);
          }
          return action(
            installing,
            'install',
            version ?? versions.data?.list[0]?.version,
            trimmedProxy || undefined,
          );
        }}
      >
        <Typography.Paragraph>
          {translate(
            'ui.installs_the_selected_service_from_an_official_source',
          )}
        </Typography.Paragraph>
        {versions.error && (
          <Alert
            type="error"
            message={versions.error.message}
            style={{ marginBottom: 12 }}
          />
        )}
        <Form layout="vertical">
          <Form.Item label={translate('ui.install_version')}>
            <Select
              aria-label={translate('ui.install_version')}
              style={{ width: '100%' }}
              loading={versions.isFetching}
              value={version ?? versions.data?.list[0]?.version}
              onChange={setVersion}
              options={versions.data?.list.map((row) => ({
                value: row.version,
                label: row.version,
              }))}
            />
          </Form.Item>
          <Form.Item
            label={translate('ui.github_accelerate_address')}
            validateStatus={proxyInvalid ? 'error' : undefined}
            help={
              proxyInvalid
                ? translate('ui.please_enter_https_address')
                : translate('ui.github_accelerate_tip')
            }
          >
            <AutoComplete
              allowClear
              aria-label={translate('ui.github_accelerate_address')}
              style={{ width: '100%' }}
              value={githubProxy}
              onChange={setGithubProxy}
              options={githubMirrors.map((address) => ({ value: address }))}
              filterOption={false}
              placeholder={DEFAULT_GITHUB_MIRRORS[0]}
            />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
function ServiceCard({
  service: row,
  busy,
  onAction,
}: {
  service: FRPService;
  busy: boolean;
  onAction: (action: string) => void;
}) {
  return (
    <Card
      title={
        row.role === 'frps'
          ? translate('ui.frps_server')
          : translate('ui.frpc_client')
      }
      extra={
        <Badge
          status={
            !row.installed ? 'default' : row.running ? 'success' : 'error'
          }
          text={
            !row.installed
              ? translate('ui.not_installed')
              : row.running
                ? translate('ui.running_2')
                : translate('ui.stopped')
          }
        />
      }
    >
      <Descriptions
        size="small"
        column={1}
        items={[
          {
            key: 'version',
            label: translate('ui.version'),
            children: row.version || '—',
          },
          {
            key: 'config',
            label: translate('ui.profile'),
            children: (
              <Typography.Text className="frp-path" copyable>
                {row.configPath}
              </Typography.Text>
            ),
          },
          {
            key: 'log',
            label: translate('ui.log_file'),
            children: (
              <Typography.Text className="frp-path" copyable>
                {row.logPath}
              </Typography.Text>
            ),
          },
        ]}
      />
      <Space wrap className="frp-service-actions">
        {!row.installed ? (
          <Button
            type="primary"
            disabled={busy}
            onClick={() => onAction('install')}
          >
            {translate('ui.install')}
          </Button>
        ) : (
          <>
            <Button
              type="primary"
              disabled={busy}
              onClick={() => onAction(row.running ? 'stop' : 'start')}
            >
              {row.running ? translate('ui.stop') : translate('ui.start')}
            </Button>
            <Button
              disabled={busy || !row.running}
              onClick={() => onAction('restart')}
            >
              {translate('ui.restart')}
            </Button>
            {row.role === 'frpc' && (
              <Button
                disabled={busy || !row.running}
                onClick={() => onAction('reload')}
              >
                {translate('ui.reload_configuration')}
              </Button>
            )}
            <Button disabled={busy} onClick={() => onAction('reinstall')}>
              {translate('ui.reinstall')}
            </Button>
            <Button
              danger
              disabled={busy}
              onClick={() => onAction('uninstall')}
            >
              {translate('ui.uninstall')}
            </Button>
          </>
        )}
      </Space>
    </Card>
  );
}
