import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Badge, Button, Input, Modal, Space } from 'antd';
import {
  databaseInstanceAction,
  databaseInstances,
  applicationVersions as fetchAppReleases,
  type Application,
  type DatabaseInstance,
} from '../../api/software';
import ContentSizedTable from '../../components/ContentSizedTable';
import { LAYOUT } from '../../styles/tokens';
import DatabaseInstanceControl from '../database/DatabaseInstanceControl';
import DatabaseConnectionDetails from '../database/DatabaseConnectionDetails';

export default function DatabaseInstances({
  app,
  initialInstance,
  busy,
  onClose,
  onCreate,
  onUpdate,
}: {
  app: Application;
  initialInstance?: string;
  busy: boolean;
  onClose: () => void;
  onCreate: () => void;
  onUpdate: (instance: DatabaseInstance) => void;
}) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const [connectionId, setConnectionId] = useState<string>();
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(10);
  const instances = useQuery({
    queryKey: ['database-instances', app.id, initialInstance, page, size],
    queryFn: ({ signal }) =>
      databaseInstances(app.id, signal, {
        page,
        page_size: size,
        focus: initialInstance,
      }),
  });
  const rows = instances.data?.list;
  const connection = rows?.find((row) => row.id === connectionId);
  function refresh() {
    void instances.refetch();
    for (const queryKey of [
      ['software-catalog'],
      ['db-env'],
      ['db-servers'],
      ['nosql-env', app.id],
      ['nosql-connections', app.id],
    ])
      void client.invalidateQueries({ queryKey });
  }
  const [checkingVersion, setCheckingVersion] = useState(false);
  async function checkVersion() {
    if (checkingVersion) return;
    setCheckingVersion(true);
    try {
      await fetchAppReleases(app.id, true);
      refresh();
      void message.success(translate('ui.checked_available_updates', app.name));
    } finally {
      setCheckingVersion(false);
    }
  }
  function remove(instance: DatabaseInstance) {
    let name = '';
    modal.confirm({
      title: translate('ui.uninstall_4', instance.name),
      content: (
        <Space direction="vertical">
          <span>
            {app.id === 'memcached'
              ? translate('ui.the_container_of_the_instance_will_be_removed')
              : app.id === 'redis'
                ? translate('ui.please_empty_all_the_keys_in_the_logical')
                : translate(
                    'ui.please_remove_all_user_databases_while_the_instance',
                  )}
          </span>
          <Input
            placeholder={translate('ui.input_confirmed', instance.name)}
            onChange={(event) => {
              name = event.target.value;
            }}
          />
        </Space>
      ),
      okButtonProps: { danger: true },
      onOk: async () => {
        if (name !== instance.name) {
          void message.error(
            translate('ui.please_enter_the_full_instance_name'),
          );
          throw new Error(translate('ui.instances_name_does_not_match'));
        }
        await databaseInstanceAction(app.id, instance.id, 'remove');
        refresh();
        void message.success(translate('ui.instance_uninstalled'));
      },
    });
  }
  return (
    <Modal
      open
      centered
      title={translate('ui.case_management', app.name)}
      width={LAYOUT.databaseModalWidth}
      onCancel={onClose}
      footer={null}
    >
      <Space direction="vertical" style={{ width: '100%' }}>
        <Button type="primary" disabled={busy} onClick={onCreate}>
          {translate('ui.new_instance')}
        </Button>
        {instances.error && (
          <Alert
            type="error"
            message={instances.error.message}
            action={
              <Button onClick={() => void instances.refetch()}>
                {translate('ui.retry')}
              </Button>
            }
          />
        )}
        <ContentSizedTable<DatabaseInstance>
          fillColumn="name"
          rowKey="id"
          loading={instances.isPending}
          dataSource={rows}
          locale={{
            emptyText: translate('ui.no_instances_of_deployment_at_this_time'),
          }}
          pagination={{
            current: page,
            pageSize: size,
            total: instances.data?.total,
            showSizeChanger: true,
            onChange(next, nextSize) {
              setPage(nextSize === size ? next : 1);
              setSize(nextSize);
            },
          }}
          columns={[
            { title: translate('ui.instance_name'), dataIndex: 'name' },
            {
              title: translate('ui.version'),
              dataIndex: 'version',
              render: (version: string, row) => (
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  loading={checkingVersion}
                  title={translate('ui.click_to_check_for_updates')}
                  onClick={() => void checkVersion()}
                >
                  {version}
                  {row.updateVersion ? ` → ${row.updateVersion}` : ''}
                </Button>
              ),
            },
            {
              title: translate('ui.port_of_this_machine'),
              dataIndex: 'port',
              render: (port: number) => port || '—',
            },
            {
              title: translate('ui.status_3'),
              key: 'status',
              render: (_, row) => (
                <Badge
                  status={row.running ? 'success' : 'default'}
                  text={
                    row.running
                      ? translate('ui.running_2')
                      : translate('ui.stopped')
                  }
                />
              ),
            },
            {
              title: translate('ui.actions_2'),
              render: (_, row) => (
                <Space size={8} wrap>
                  <Button type="link" onClick={() => setConnectionId(row.id)}>
                    {translate('ui.connection_details')}
                  </Button>
                  <DatabaseInstanceControl
                    link
                    initialOpen={row.id === initialInstance}
                    engine={app.id}
                    instanceId={row.id}
                    name={row.name}
                    running={row.running}
                    onChanged={refresh}
                  />
                  {row.updateVersion && (
                    <Button
                      type="link"
                      disabled={busy}
                      onClick={() => onUpdate(row)}
                    >
                      {translate('ui.upgrade')}
                    </Button>
                  )}
                  <Button
                    type="link"
                    danger
                    style={{ padding: 0 }}
                    disabled={busy}
                    onClick={() => remove(row)}
                  >
                    {translate('ui.uninstall')}
                  </Button>
                </Space>
              ),
            },
          ]}
        />
      </Space>
      {connection && (
        <Modal
          open
          centered
          title={translate('ui.connect_information', connection.name)}
          footer={null}
          onCancel={() => setConnectionId(undefined)}
        >
          <DatabaseConnectionDetails
            instance={connection}
            engine={app.id}
            showRemoteToggle
          />
        </Modal>
      )}
    </Modal>
  );
}
