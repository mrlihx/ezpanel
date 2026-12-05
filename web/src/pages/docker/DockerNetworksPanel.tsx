import { t as translate } from '../../i18n';
import { Button, Flex, Space } from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import { formatTime } from '../../utils/format';

import type { DockerPageState } from './useDockerPage';

export default function DockerNetworksPanel({
  destroy,
  filter,
  fixedActions,
  match,
  networkList,
  online,
  open,
  prune,
}: Pick<
  DockerPageState,
  | 'destroy'
  | 'filter'
  | 'fixedActions'
  | 'match'
  | 'networkList'
  | 'online'
  | 'open'
  | 'prune'
>) {
  return (
    <>
      <Flex justify="space-between" gap={12} wrap style={{ marginBottom: 16 }}>
        <Space wrap>
          <Button
            type="primary"
            disabled={!online}
            onClick={() => open({ kind: 'network' })}
          >
            {translate('ui.add_network')}
          </Button>
          <Button disabled={!online} onClick={() => prune('networks')}>
            {translate('ui.clear_unused_network')}
          </Button>
        </Space>
        {filter}
      </Flex>
      <ContentSizedTable
        fillColumn="Name"
        rowKey="Id"
        dataSource={networkList.data?.filter((r) => match(r.Name + ' ' + r.Id))}
        loading={networkList.isLoading}
        columns={[
          {
            title: translate('ui.network_name'),
            dataIndex: 'Name',
            width: 180,
            ellipsis: true,
          },
          { title: translate('ui.driver'), dataIndex: 'Driver', width: 110 },
          {
            title: translate('ui.ipv4_subnet'),
            width: 220,
            ellipsis: true,
            render: (_, row) =>
              row.IPAM.Config?.flatMap(({ Subnet }) =>
                Subnet && !Subnet.includes(':') ? [Subnet] : [],
              ).join(', ') || '—',
          },
          {
            title: translate('ui.ipv4_gateway'),
            width: 180,
            ellipsis: true,
            render: (_, row) =>
              row.IPAM.Config?.flatMap(({ Gateway }) =>
                Gateway && !Gateway.includes(':') ? [Gateway] : [],
              ).join(', ') || '—',
          },
          { title: translate('ui.message'), dataIndex: 'Scope', width: 110 },
          {
            title: translate('ui.created'),
            dataIndex: 'Created',
            width: 185,
            render: (value?: string) =>
              value && !value.startsWith('0001-') ? formatTime(value) : '—',
          },
          {
            title: translate('ui.actions_2'),
            fixed: fixedActions,
            width: 210,
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  onClick={() => open({ kind: 'connect', id: row.Id })}
                >
                  {translate('ui.connect_disconnect')}
                </Button>
                <Button
                  type="link"
                  danger
                  disabled={[
                    'bridge',
                    'host',
                    'none',
                    'ezpanel-network',
                  ].includes(row.Name)}
                  onClick={() => destroy('networks', row.Id, row.Name)}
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
