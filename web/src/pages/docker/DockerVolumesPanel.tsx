import { t as translate } from '../../i18n';
import { Button, Flex, Space } from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import { formatTime } from '../../utils/format';
import { request } from '../../api/client';

import type { DockerPageState } from './useDockerPage';

export default function DockerVolumesPanel({
  containerList,
  destroy,
  filter,
  fixedActions,
  itemName,
  match,
  online,
  open,
  prune,
  run,
  setJsonDetail,
  volumeList,
}: Pick<
  DockerPageState,
  | 'containerList'
  | 'destroy'
  | 'filter'
  | 'fixedActions'
  | 'itemName'
  | 'match'
  | 'online'
  | 'open'
  | 'prune'
  | 'run'
  | 'setJsonDetail'
  | 'volumeList'
>) {
  return (
    <>
      <Flex justify="space-between" gap={12} wrap style={{ marginBottom: 16 }}>
        <Space wrap>
          <Button
            type="primary"
            disabled={!online}
            onClick={() => open({ kind: 'volume' })}
          >
            {translate('ui.add_a_memory_scroll')}
          </Button>
          <Button disabled={!online} onClick={() => prune('volumes')}>
            {translate('ui.cleanup_of_unused_memory')}
          </Button>
        </Space>
        {filter}
      </Flex>
      <ContentSizedTable
        fillColumn="Name"
        rowKey="Name"
        dataSource={volumeList.data?.Volumes?.filter((r) => match(r.Name))}
        loading={volumeList.isLoading}
        columns={[
          {
            title: translate('ui.storage_volume'),
            dataIndex: 'Name',
            width: 200,
            ellipsis: true,
          },
          {
            title: translate('ui.mount_point'),
            dataIndex: 'Mountpoint',
            width: 184,
            ellipsis: true,
          },
          {
            title: translate('ui.consignment'),
            width: 220,
            ellipsis: true,
            render: (_, row) =>
              containerList.data
                ?.filter((container) =>
                  container.Mounts?.some(
                    (mount) =>
                      mount.Type === 'volume' && mount.Name === row.Name,
                  ),
                )
                .map(itemName)
                .join(', ') ||
              (containerList.data
                ? translate('ui.unused')
                : containerList.isError
                  ? translate('ui.could_not_read')
                  : translate('ui.loading_2')),
          },
          { title: translate('ui.driver'), dataIndex: 'Driver', width: 100 },
          {
            title: translate('ui.created'),
            dataIndex: 'CreatedAt',
            width: 185,
            render: (value?: string) => (value ? formatTime(value) : '—'),
          },
          {
            title: translate('ui.label'),
            width: 220,
            ellipsis: true,
            render: (_, row) =>
              Object.entries(row.Labels ?? {})
                .map(([key, value]) => `${key}=${value}`)
                .join(', ') || '—',
          },
          {
            title: translate('ui.actions_2'),
            fixed: fixedActions,
            width: 150,
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  onClick={() =>
                    run(async () =>
                      setJsonDetail({
                        title: row.Name,
                        content: await request(
                          `/api/docker/volumes/${encodeURIComponent(row.Name)}`,
                        ),
                      }),
                    )
                  }
                >
                  {translate('ui.details_2')}
                </Button>
                <Button
                  type="link"
                  danger
                  onClick={() => destroy('volumes', row.Name, row.Name)}
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
    </>
  );
}
