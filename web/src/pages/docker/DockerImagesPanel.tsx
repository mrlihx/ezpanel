import { t as translate } from '../../i18n';
import { Button, Dropdown, Flex, Input, Space, Tabs, Tag } from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import { type Image } from '../../api/docker';
import { formatSize, formatTime } from '../../utils/format';

import type { DockerPageState } from './useDockerPage';

export default function DockerImagesPanel({
  containerList,
  containersByImage,
  destroy,
  filter,
  imageList,
  imageView,
  itemName,
  match,
  online,
  open,
  prune,
  search,
  setImageTask,
  imageRoute,
  setTerm,
}: Pick<
  DockerPageState,
  | 'containerList'
  | 'containersByImage'
  | 'destroy'
  | 'filter'
  | 'imageList'
  | 'imageView'
  | 'itemName'
  | 'match'
  | 'online'
  | 'open'
  | 'prune'
  | 'search'
  | 'setImageTask'
  | 'imageRoute'
  | 'setTerm'
>) {
  return (
    <Tabs
      size="small"
      activeKey={imageView}
      onChange={imageRoute.selectTab}
      items={[
        {
          key: 'local',
          label: translate('ui.local_image'),
          children: (
            <>
              <Flex
                justify="space-between"
                gap={12}
                wrap
                style={{ marginBottom: 16 }}
              >
                <Space wrap>
                  <Button
                    type="primary"
                    disabled={!online}
                    onClick={() => open({ kind: 'pull' })}
                  >
                    {translate('ui.pull_the_image')}
                  </Button>
                  <Button
                    disabled={!online}
                    onClick={() => setImageTask('load')}
                  >
                    {translate('ui.import_image')}
                  </Button>
                  <Button
                    disabled={!online}
                    onClick={() => setImageTask('build')}
                  >
                    {translate('ui.build_images')}
                  </Button>
                  <Button disabled={!online} onClick={() => prune('images')}>
                    {translate('ui.clear_image')}
                  </Button>
                </Space>
                {filter}
              </Flex>
              <ContentSizedTable<Image>
                fillColumn={translate('ui.image_name_tab')}
                rowKey="Id"
                dataSource={imageList.data?.filter((r) =>
                  match(`${(r.RepoTags ?? []).join(' ')} ${r.Id}`),
                )}
                loading={imageList.isLoading}
                columns={[
                  {
                    title: translate('ui.image_id'),
                    render: (_, r) => r.Id.slice(7, 19),
                  },
                  {
                    title: translate('ui.image_name_tab'),
                    render: (_, r) =>
                      r.RepoTags?.join(', ') || translate('ui.untagged_image'),
                  },
                  {
                    title: translate('ui.containers_using_images'),
                    key: 'containers',
                    width: 245,
                    render: (_, r) => {
                      const usage = containersByImage.get(r.Id);
                      return usage?.length ? (
                        <Space size={[4, 4]} wrap>
                          {usage.map((row) => (
                            <Tag
                              key={row.Id}
                              color={
                                row.State === 'running' ? 'success' : 'default'
                              }
                            >
                              {itemName(row)}
                            </Tag>
                          ))}
                        </Space>
                      ) : containerList.isError ? (
                        translate('ui.could_not_read')
                      ) : containerList.isPending ? (
                        translate('ui.reading_4')
                      ) : (
                        '—'
                      );
                    },
                  },
                  {
                    title: translate('ui.size'),
                    dataIndex: 'Size',
                    render: formatSize,
                  },
                  {
                    title: translate('ui.created'),
                    render: (_, r) =>
                      formatTime(new Date(r.Created * 1000).toISOString()),
                  },
                  {
                    title: translate('ui.actions_2'),
                    render: (_, r) => (
                      <Space>
                        <Button
                          type="link"
                          onClick={() =>
                            open({
                              kind: 'container',
                              values: {
                                image: r.RepoTags?.[0] ?? r.Id,
                              },
                            })
                          }
                        >
                          {translate('ui.create_container')}
                        </Button>
                        <Dropdown
                          trigger={['click']}
                          menu={{
                            items: [
                              {
                                key: 'tag',
                                label: translate('ui.manage_tabs'),
                              },
                              {
                                key: 'push',
                                label: translate('ui.send_images'),
                              },
                              {
                                key: 'delete',
                                label: translate('ui.delete_image'),
                                danger: true,
                              },
                            ],
                            onClick: ({ key }) => {
                              if (key === 'tag')
                                open({ kind: 'tag', id: r.Id });
                              else if (key === 'push')
                                open({
                                  kind: 'push',
                                  values: {
                                    image: r.RepoTags?.[0] ?? '',
                                  },
                                });
                              else
                                destroy(
                                  'images',
                                  r.Id,
                                  r.RepoTags?.[0] ?? r.Id,
                                );
                            },
                          }}
                        >
                          <Button type="link">{translate('ui.more')}</Button>
                        </Dropdown>
                      </Space>
                    ),
                  },
                ]}
              />
            </>
          ),
        },
        {
          key: 'search',
          label: translate('ui.search_images'),
          children: (
            <>
              <Space wrap style={{ marginBottom: 16 }}>
                <Input.Search
                  style={{ width: 360, maxWidth: '100%' }}
                  placeholder={translate(
                    'ui.search_for_docker_hub_images_e_g_nginx',
                  )}
                  onSearch={setTerm}
                />
                <Button
                  type="primary"
                  disabled={!online}
                  onClick={() => open({ kind: 'pull' })}
                >
                  {translate('ui.assign_address_ripping')}
                </Button>
              </Space>
              <ContentSizedTable
                fillColumn="description"
                rowKey="name"
                loading={search.isLoading}
                dataSource={search.data}
                locale={{
                  emptyText: translate(
                    'ui.enter_a_keyword_search_or_use_the_full',
                  ),
                }}
                columns={[
                  { title: translate('ui.image_name'), dataIndex: 'name' },
                  {
                    title: translate('ui.description_2'),
                    dataIndex: 'description',
                  },
                  { title: translate('ui.catalog'), dataIndex: 'star_count' },
                  {
                    title: translate('ui.official'),
                    render: (_, r) =>
                      r.is_official ? translate('ui.yes') : '—',
                  },
                  {
                    title: translate('ui.actions_2'),
                    render: (_, r) => (
                      <Space>
                        <Button
                          type="link"
                          onClick={() =>
                            open({
                              kind: 'pull',
                              values: {
                                image: r.name + ':latest',
                              },
                            })
                          }
                        >
                          {translate('ui.select_version_pull')}
                        </Button>
                        <Button
                          type="link"
                          onClick={() =>
                            open({
                              kind: 'container',
                              values: {
                                image: r.name + ':latest',
                              },
                            })
                          }
                        >
                          {translate('ui.create_container')}
                        </Button>
                      </Space>
                    ),
                  },
                ]}
              />
            </>
          ),
        },
      ]}
    />
  );
}
