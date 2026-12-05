import { t as translate } from '../../i18n';
import { Button, Dropdown, Flex, Space, Tooltip, Typography } from 'antd';
import { ChevronDown, Pause, Play, Plus } from 'lucide-react';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { request } from '../../api/client';
import ContentSizedTable from '../../components/ContentSizedTable';
import { inspectContainer, type Container } from '../../api/docker';
import { formatTime } from '../../utils/format';
import { useResourceActions } from '../../plugins/ResourceActions';

import { containerOwnership } from './containerOwnership';
import ContainerFilesModal from './ContainerFilesModal';
import type { DockerPageState } from './useDockerPage';

function ContainerMoreActions({
  row,
  onSelect,
}: {
  row: Container;
  onSelect: (tab: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const pluginActions = useResourceActions('containers')(
    row.Id,
    row.Names?.[0]?.replace(/^\//, ''),
  );
  const owner = containerOwnership(row.Labels, row.Names?.[0] ?? '');
  const detail = useQuery({
    queryKey: ['docker-container-detail', row.Id],
    queryFn: ({ signal }) => inspectContainer(row.Id, signal),
    enabled: open && !owner && row.State !== 'paused',
  });
  const editable =
    !owner &&
    row.State !== 'paused' &&
    detail.data &&
    !detail.data.HostConfig.AutoRemove &&
    !detail.data.State.Paused;
  return (
    <Dropdown
      trigger={['click']}
      open={open}
      onOpenChange={setOpen}
      menu={{
        items: [
          ...(editable
            ? [{ key: 'edit', label: translate('ui.edit_configuration') }]
            : []),
          {
            key: 'restart',
            label: translate('ui.resources_and_restart_policy'),
          },
          ...(!owner ? [{ key: 'rename', label: translate('ui.rename') }] : []),
          { key: 'logs', label: translate('ui.logs') },
          { key: 'stats', label: translate('ui.real_time_monitoring') },
          ...pluginActions,
        ],
        onClick: ({ key }) => {
          setOpen(false);
          if (!key.startsWith('plugin-')) onSelect(key);
        },
      }}
    >
      <Button type="link" style={{ padding: 0 }}>
        {translate('ui.more')}
      </Button>
    </Dropdown>
  );
}

export default function DockerContainersPanel({
  action,
  actions,
  busy,
  containerImageName,
  containerList,
  destroy,
  filter,
  fixedActions,
  itemName,
  match,
  modal,
  online,
  open,
  prune,
  run,
  selected,
  setDetail,
  setSelected,
  setTerminal,
  token,
}: Pick<
  DockerPageState,
  | 'action'
  | 'actions'
  | 'busy'
  | 'containerImageName'
  | 'containerList'
  | 'destroy'
  | 'filter'
  | 'fixedActions'
  | 'itemName'
  | 'match'
  | 'modal'
  | 'online'
  | 'open'
  | 'prune'
  | 'run'
  | 'selected'
  | 'setSelected'
  | 'setTerminal'
  | 'token'
> & {
  setDetail: (detail: { id: string; name: string; tab: string }) => void;
}) {
  const [filesTarget, setFilesTarget] = useState<{
    id: string;
    name: string;
  }>();
  return (
    <>
      <Flex justify="space-between" gap={12} wrap style={{ marginBottom: 16 }}>
        <Space wrap>
          <Button
            type="primary"
            icon={<Plus size={16} strokeWidth={2} />}
            disabled={!online}
            onClick={() => open({ kind: 'container' })}
          >
            {translate('ui.create_container')}
          </Button>
          <Dropdown
            disabled={!online || !selected.length || busy}
            menu={{
              items: [
                { key: 'start', label: translate('ui.batch_start') },
                { key: 'stop', label: translate('ui.batch_stopped') },
                { key: 'restart', label: translate('ui.batch_restart') },
              ],
              onClick: ({ key }) =>
                modal.confirm({
                  title: translate(
                    'ui.yeah_packaging_execution',
                    selected.length,
                    key,
                  ),
                  onOk: () =>
                    run(async () => {
                      const failures: {
                        id: (typeof selected)[number];
                        message: string;
                      }[] = [];
                      for (const id of selected) {
                        try {
                          await request(`/api/docker/containers/${id}/action`, {
                            method: 'POST',
                            data: { action: key },
                            silentError: true,
                          });
                        } catch (error) {
                          failures.push({
                            id,
                            message:
                              error instanceof Error
                                ? error.message
                                : translate('ui.operation_failed'),
                          });
                        }
                      }
                      setSelected(failures.map(({ id }) => id));
                      if (failures.length) {
                        modal.warning({
                          title: translate(
                            'ui.success_item_failed_item',
                            selected.length - failures.length,
                            failures.length,
                          ),
                          content: (
                            <ul
                              style={{
                                maxHeight: 240,
                                overflow: 'auto',
                                overflowWrap: 'anywhere',
                              }}
                            >
                              {failures.map(({ id, message }) => {
                                const row = containerList.data?.find(
                                  (container) => container.Id === id,
                                );
                                return (
                                  <li key={id}>
                                    {row ? itemName(row) : String(id)}：
                                    {message}
                                  </li>
                                );
                              })}
                            </ul>
                          ),
                        });
                      }
                    }),
                }),
            }}
          >
            <Button>
              {translate('ui.batch_operations_bulk_operations')}
              {selected.length}）
            </Button>
          </Dropdown>
          <Button onClick={() => prune('containers')} disabled={!online}>
            {translate('ui.cleaning_of_stopped_stand_alone_containers')}
          </Button>
        </Space>
        {filter}
      </Flex>
      <ContentSizedTable<Container>
        fillColumn="Names"
        growColumns={['Image']}
        rowKey="Id"
        loading={containerList.isLoading}
        rowSelection={{
          selectedRowKeys: selected,
          onChange: setSelected,
          getCheckboxProps: () => ({ disabled: busy }),
        }}
        dataSource={containerList.data?.filter((r) =>
          match(`${itemName(r)} ${r.Id} ${r.Image} ${containerImageName(r)}`),
        )}
        columns={[
          {
            title: translate('ui.name_of_container'),
            key: 'Names',
            width: 220,
            ellipsis: true,
            render: (_, r) => (
              <Button
                type="link"
                title={itemName(r)}
                style={{ paddingInline: 0 }}
                onClick={() =>
                  setDetail({
                    id: r.Id,
                    name: itemName(r),
                    tab: 'status',
                  })
                }
              >
                {itemName(r)}
              </Button>
            ),
          },
          {
            title: translate('ui.container_id_2'),
            width: 135,
            responsive: ['md'],
            render: (_, row) => (
              <Tooltip title={row.Id}>
                <Typography.Text copyable={{ text: row.Id }}>
                  {row.Id.slice(0, 12)}
                </Typography.Text>
              </Tooltip>
            ),
          },
          {
            title: translate('ui.status_3'),
            width: 108,
            render: (_, row) => (
              <Dropdown
                trigger={['click']}
                menu={{
                  items: actions(row),
                  onClick: ({ key }) =>
                    modal.confirm({
                      title: translate(
                        'ui.containers',
                        (
                          {
                            start: translate('ui.start'),
                            stop: translate('ui.stop'),
                            restart: translate('ui.restart'),
                            kill: translate('ui.force_stop'),
                            pause: translate('ui.pause'),
                            unpause: translate('ui.restore_2'),
                          } as Record<string, string>
                        )[key],
                        itemName(row),
                      ),
                      okButtonProps: { danger: key === 'kill' },
                      onOk: () => action(row, key),
                    }),
                }}
              >
                <Tooltip title={row.Status}>
                  <Button
                    type="link"
                    style={{
                      padding: 0,
                      color:
                        row.State === 'running'
                          ? token.colorSuccess
                          : row.State === 'paused'
                            ? token.colorWarning
                            : token.colorError,
                    }}
                    iconPosition="end"
                    icon={
                      row.State === 'running' ? (
                        <Play size={12} strokeWidth={2.2} fill="currentColor" />
                      ) : row.State === 'paused' ? (
                        <Pause size={12} strokeWidth={2.2} />
                      ) : (
                        <ChevronDown size={13} strokeWidth={2} />
                      )
                    }
                  >
                    {(
                      {
                        running: translate('ui.running_2'),
                        paused: translate('ui.paused'),
                        restarting: translate('ui.restarting_2'),
                        created: translate('ui.created_2'),
                        exited: translate('ui.stopped'),
                        dead: translate('ui.stopped'),
                        removing: translate('ui.deleting'),
                      } as Record<string, string>
                    )[row.State] ?? row.State}
                  </Button>
                </Tooltip>
              </Dropdown>
            ),
          },
          {
            title: translate('ui.image_name_tab'),
            dataIndex: 'Image',
            width: 260,
            ellipsis: true,
            render: (_, row) => {
              const name = containerImageName(row);
              return <span title={name}>{name}</span>;
            },
          },
          {
            title: translate('ui.port'),
            width: 192,
            ellipsis: true,
            render: (_, r) =>
              r.Ports?.map(
                (p) =>
                  `${p.IP || ''}${p.PublicPort ? ':' + p.PublicPort + ' → ' : ''}${p.PrivatePort}/${p.Type}`,
              ).join(', '),
          },
          {
            title: translate('ui.created'),
            width: 160,
            responsive: ['lg'],
            render: (_, r) =>
              formatTime(new Date(r.Created * 1000).toISOString()),
          },
          {
            title: translate('ui.actions_2'),
            width: 240,
            fixed: fixedActions,
            render: (_, row) => (
              <Space size={12}>
                <Button
                  type="link"
                  style={{ padding: 0 }}
                  onClick={() =>
                    setDetail({
                      id: row.Id,
                      name: itemName(row),
                      tab: 'status',
                    })
                  }
                >
                  {translate('ui.management_2')}
                </Button>
                <Button
                  type="link"
                  style={{ padding: 0 }}
                  disabled={row.State !== 'running'}
                  onClick={() => setTerminal(row.Id)}
                >
                  {translate('ui.terminal')}
                </Button>
                <Button
                  type="link"
                  style={{ padding: 0 }}
                  disabled={row.State !== 'running'}
                  onClick={() =>
                    setFilesTarget({ id: row.Id, name: itemName(row) })
                  }
                >
                  {translate('ui.files')}
                </Button>
                <Button
                  type="link"
                  danger
                  style={{ padding: 0 }}
                  onClick={() =>
                    destroy(
                      'containers',
                      row.Id,
                      itemName(row),
                      containerOwnership(row.Labels, row.Names?.[0] ?? ''),
                    )
                  }
                >
                  {translate('ui.delete_3')}
                </Button>
                <ContainerMoreActions
                  row={row}
                  onSelect={(tab) =>
                    setDetail({ id: row.Id, name: itemName(row), tab })
                  }
                />
              </Space>
            ),
          },
        ]}
      />
      {filesTarget && (
        <ContainerFilesModal
          containerId={filesTarget.id}
          containerName={filesTarget.name}
          onClose={() => setFilesTarget(undefined)}
        />
      )}
    </>
  );
}
