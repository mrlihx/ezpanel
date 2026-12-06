import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Button, Descriptions, Flex, Modal, Space, Tabs } from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import { formatTime } from '../../utils/format';
import { request } from '../../api/client';
import type { Volume } from '../../api/docker';
import { LAYOUT, SPACING } from '../../styles/tokens';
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
  | 'volumeList'
>) {
  const [detail, setDetail] = useState<Volume>();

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
                    run(async () => {
                      const volume = await request<Volume>(
                        `/api/docker/volumes/${encodeURIComponent(row.Name)}`,
                      );
                      setDetail(volume);
                    })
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
      <Modal
        open={!!detail}
        title={detail?.Name}
        width={LAYOUT.shellWidth}
        footer={null}
        onCancel={() => setDetail(undefined)}
        destroyOnHidden
      >
        {detail && (
          <Tabs
            size="small"
            defaultActiveKey="visual"
            items={[
              {
                key: 'visual',
                label: translate('ui.docker_volume_visual'),
                children: (
                  <div style={{ maxHeight: '65dvh', overflow: 'auto' }}>
                    <Descriptions
                      bordered
                      size="small"
                      column={1}
                      styles={{
                        content: {
                          whiteSpace: 'pre-wrap',
                          overflowWrap: 'anywhere',
                        },
                      }}
                      items={[
                        {
                          key: 'name',
                          label: translate('ui.name'),
                          children: detail.Name,
                        },
                        {
                          key: 'driver',
                          label: translate('ui.driver'),
                          children: detail.Driver,
                        },
                        {
                          key: 'mount',
                          label: translate('ui.mount_point'),
                          children: detail.Mountpoint || '—',
                        },
                        {
                          key: 'scope',
                          label: translate('ui.docker_volume_scope'),
                          children: detail.Scope || '—',
                        },
                        {
                          key: 'created',
                          label: translate('ui.created'),
                          children: detail.CreatedAt
                            ? formatTime(detail.CreatedAt)
                            : '—',
                        },
                        ...(
                          [
                            ['labels', translate('ui.label'), detail.Labels],
                            [
                              'options',
                              translate('ui.docker_volume_options'),
                              detail.Options,
                            ],
                          ] as const
                        ).map(([key, label, entries]) => ({
                          key,
                          label,
                          children:
                            Object.entries(entries ?? {})
                              .map(([name, value]) => `${name}=${value}`)
                              .join('\n') || '—',
                        })),
                      ]}
                    />
                  </div>
                ),
              },
              {
                key: 'file',
                label: translate('ui.docker_volume_original'),
                children: (
                  <pre
                    style={{
                      margin: 0,
                      padding: SPACING.sm,
                      maxHeight: '65dvh',
                      overflow: 'auto',
                      whiteSpace: 'pre-wrap',
                      overflowWrap: 'anywhere',
                    }}
                  >
                    {JSON.stringify(detail, null, 2)}
                  </pre>
                ),
              },
            ]}
          />
        )}
      </Modal>
    </>
  );
}
