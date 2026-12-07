import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { App, Descriptions, Space, Switch, Tag, Typography } from 'antd';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import {
  saveDatabaseInstanceRemoteAccess,
  type DatabaseInstance,
} from '../../api/software';
import { getActiveNodeOrigin, useNodeStore } from '../../stores/node';

const unspecifiedHost = t('ui.server_ip');

function externalHost(origin: string) {
  if (typeof window === 'undefined') return unspecifiedHost;
  let host = window.location.hostname;
  if (origin) {
    try {
      host = new URL(origin).hostname;
    } catch {
      // Fallback to browser hostname if malformed.
    }
  }
  if (!host || host === '127.0.0.1' || host === 'localhost' || host === '::1') {
    return unspecifiedHost;
  }
  return host.includes(':') ? `[${host}]` : host;
}

export default function DatabaseConnectionDetails({
  instance,
  engine,
  showRemoteToggle = false,
}: {
  instance: DatabaseInstance;
  engine: string;
  showRemoteToggle?: boolean;
}) {
  useNodeStore((s) => s.activeNodeId);
  useNodeStore((s) => s.nodes);
  const host = externalHost(getActiveNodeOrigin());
  const externalAddr = instance.port ? `${host}:${instance.port}` : '';
  const externalCopyable =
    Boolean(instance.remoteAccess) &&
    Boolean(instance.port) &&
    host !== unspecifiedHost;

  return (
    <Descriptions
      size="small"
      column={1}
      styles={{ label: { width: 112, color: 'var(--ez-text-secondary)' } }}
      items={[
        {
          key: 'container',
          label: translate('ui.container_connection_address'),
          children: (
            <Space direction="vertical" size={2}>
              <Space size={8} wrap>
                <Typography.Text code copyable={instance.networkReady}>
                  {`${instance.containerHost}:${instance.containerPort}`}
                </Typography.Text>
                <Tag color={instance.networkReady ? 'blue' : 'default'}>
                  {instance.networkReady
                    ? 'ezpanel-network'
                    : translate('ui.not_connected_to_the_intranet')}
                </Tag>
              </Space>
              {instance.networkReady && engine === 'mysql' && (
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {translate(
                    'ui.for_the_same_packaging_the_database_account_number',
                  )}
                </Typography.Text>
              )}
            </Space>
          ),
        },
        {
          key: 'host',
          label: translate('ui.host_connection_address'),
          children: instance.port ? (
            <Typography.Text code copyable>
              {`127.0.0.1:${instance.port}`}
            </Typography.Text>
          ) : (
            <Typography.Text type="secondary">
              {translate('ui.unmapped_port')}
            </Typography.Text>
          ),
        },
        {
          key: 'external',
          label: translate('ui.external_connection_address'),
          children:
            instance.remoteAccess && instance.port ? (
              <Space direction="vertical" size={2}>
                <Space size={8} wrap>
                  <Typography.Text code copyable={externalCopyable}>
                    {externalAddr}
                  </Typography.Text>
                  <Tag color="success">{translate('ui.open')}</Tag>
                </Space>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {translate('ui.mapd_to_0_0_0_0')}
                  {instance.port}
                  {translate('ui.the_scope_of_the_visit_is_determined_by')}
                </Typography.Text>
              </Space>
            ) : (
              <Space size={8} wrap>
                <Tag>{translate('ui.unopen')}</Tag>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {instance.port
                    ? engine === 'memcached'
                      ? translate(
                          'ui.memcached_only_supports_access_to_the_inner_network',
                        )
                      : translate('ui.this_is_only_a_listening_machine_127_0')
                    : translate('ui.no_map_port')}
                </Typography.Text>
              </Space>
            ),
        },
        ...(showRemoteToggle &&
        instance.port &&
        (engine !== 'memcached' || instance.remoteAccess)
          ? [
              {
                key: 'remoteToggle',
                label: translate('ui.allow_remote_access'),
                children: (
                  <DatabaseRemoteAccess engine={engine} instance={instance} />
                ),
              },
            ]
          : []),
      ]}
    />
  );
}

export function DatabaseRemoteAccess({
  engine,
  instance,
}: {
  engine: string;
  instance: DatabaseInstance;
}) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const remote = useMutation({
    mutationFn: (enabled: boolean) =>
      saveDatabaseInstanceRemoteAccess(engine, instance.id, enabled),
    onSuccess: async (updated, enabled) => {
      client.setQueryData(['database-instance', engine, instance.id], updated);
      await Promise.all([
        client.invalidateQueries({ queryKey: ['database-instances', engine] }),
        client.invalidateQueries({ queryKey: ['firewall'] }),
      ]);
      void message.success(
        updated.pendingRemoteAccess !== undefined
          ? translate('ui.saved_to_apply_to_the_next_start_of')
          : enabled
            ? translate('ui.remote_access_enabled')
            : translate('ui.closed_remote_access'),
      );
    },
  });
  function change(enabled: boolean) {
    if (!enabled) {
      remote.mutate(false);
      return;
    }
    modal.confirm({
      title: translate('ui.start_remote_access_to_the_database'),
      content: translate('ui.the_instance_will_map_the_port_for_all'),
      okText: translate('ui.confirm_open'),
      onOk: () => remote.mutateAsync(true),
    });
  }
  return (
    <Space wrap>
      <Switch
        aria-label={translate('ui.allow_remote_access')}
        checked={instance.pendingRemoteAccess ?? instance.remoteAccess}
        loading={remote.isPending}
        onChange={change}
      />
      {instance.pendingRemoteAccess !== undefined && (
        <Typography.Text type="secondary">
          {translate('ui.apply_next_startup')}
        </Typography.Text>
      )}
    </Space>
  );
}
