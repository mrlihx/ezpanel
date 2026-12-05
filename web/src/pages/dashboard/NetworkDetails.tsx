import { t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Descriptions,
  Drawer,
  Flex,
  Input,
  Skeleton,
  Space,
  Tooltip,
  Typography,
  Grid,
} from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  networkProcessDetail,
  networkProcesses,
  type MonitorNetworkFeed,
  type MonitorNetworkFilter,
  type NetworkConnection,
  type NetworkProcess,
} from '../../api/sysinfo';
import { useIsAdmin } from '../../stores/auth';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { bytes } from './format';

const rate = (value: number | null) =>
  value == null ? '--' : `${bytes(value)}/s`;

export default function NetworkDetails({
  live,
  onFilter,
  feed,
}: {
  live: boolean;
  onFilter: (filter: MonitorNetworkFilter) => void;
  feed?: MonitorNetworkFeed;
}) {
  const isAdmin = useIsAdmin();
  const fixedActions: 'right' | undefined = Grid.useBreakpoint().lg
    ? 'right'
    : undefined;
  const [keyword, setKeyword] = useState('');
  const [pagination, setPagination] = useState({ page: 1, pageSize: 20 });
  const [selected, setSelected] = useState<NetworkProcess | null>(null);
  const [detailPagination, setDetailPagination] = useState({
    page: 1,
    pageSize: 50,
  });
  const pid = isAdmin ? (selected?.pid ?? 0) : 0;
  const started = isAdmin ? (selected?.started ?? 0) : 0;
  useEffect(() => {
    onFilter({
      keyword,
      page: pagination.page,
      pageSize: pagination.pageSize,
      pid,
      started,
      detailPage: detailPagination.page,
      detailPageSize: detailPagination.pageSize,
    });
  }, [onFilter, keyword, pagination, pid, started, detailPagination]);
  const list = useQuery({
    queryKey: ['network-processes', keyword, pagination],
    queryFn: ({ signal }) =>
      networkProcesses(keyword, pagination.page, pagination.pageSize, signal),
    enabled: !live,
  });
  const detail = useQuery({
    queryKey: [
      'network-process-detail',
      selected?.pid,
      selected?.started,
      detailPagination,
    ],
    queryFn: ({ signal }) =>
      networkProcessDetail(
        selected!.pid,
        selected!.started,
        detailPagination.page,
        detailPagination.pageSize,
        signal,
      ),
    enabled: isAdmin && selected !== null && !live,
  });
  const search = (value: string) => {
    setKeyword(value.trim());
    setPagination((previous) => ({ ...previous, page: 1 }));
  };
  const data = detail.data;
  const matches =
    live &&
    feed &&
    feed.filter.keyword === keyword &&
    feed.filter.page === pagination.page &&
    feed.filter.pageSize === pagination.pageSize;
  const matchDetail =
    matches &&
    feed.filter.pid === pid &&
    feed.filter.started === started &&
    feed.filter.detailPage === detailPagination.page &&
    feed.filter.detailPageSize === detailPagination.pageSize;
  const listError =
    (matches && feed.error) || (live ? undefined : list.error?.message);
  const detailError =
    (matchDetail && (feed.detailError || feed.error)) ||
    (live ? undefined : detail.error?.message);

  return (
    <Space direction="vertical" size={SPACING.lg} style={{ width: '100%' }}>
      <Flex justify="space-between" align="center" gap={SPACING.md} wrap>
        <Input.Search
          placeholder={translate('ui.search_pid_process_ip_or_port')}
          aria-label={translate('ui.search_network_process')}
          allowClear
          maxLength={256}
          onSearch={search}
          onChange={(event) => {
            if (!event.target.value) search('');
          }}
          style={{
            width: LAYOUT.dashboardProcessSearchWidth,
            maxWidth: '100%',
          }}
        />
        <Button loading={list.isFetching} onClick={() => void list.refetch()}>
          {translate('ui.refresh_2')}
        </Button>
      </Flex>
      <Typography.Text type="secondary">
        {translate(
          'ui.connection_and_ip_counts_reflect_the_connections_currently',
        )}
      </Typography.Text>
      {list.data?.notice && <Alert type="info" message={list.data.notice} />}
      {listError && (
        <Alert
          type="error"
          message={
            list.data
              ? translate(
                  'ui.network_details_update_failed_to_display_last_data',
                )
              : translate('ui.network_details_loaded_failed')
          }
          description={listError}
          action={
            <Button onClick={() => void list.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <ContentSizedTable<NetworkProcess>
        fillColumn="name"
        growColumns={['listenIPs']}
        size="small"
        rowKey={(process) => `${process.pid}:${process.started}`}
        loading={list.isPending && !listError}
        dataSource={list.data?.list}
        scroll={{ y: LAYOUT.taskLogHeight }}
        pagination={
          list.data
            ? {
                current: pagination.page,
                pageSize: pagination.pageSize,
                total: list.data?.total,
                showSizeChanger: true,
                pageSizeOptions: [20, 50, 100],
                showTotal: (total) => translate('ui.processes', total),
                onChange: (page, pageSize) => setPagination({ page, pageSize }),
              }
            : false
        }
        columns={[
          {
            title: 'PID',
            dataIndex: 'pid',
            align: 'right',
            render: (value: number) => (
              <Tooltip
                title={
                  value > 0
                    ? undefined
                    : translate('ui.unable_to_read_process_pid')
                }
              >
                {value > 0 ? value : '--'}
              </Tooltip>
            ),
          },
          {
            title: translate('ui.name'),
            dataIndex: 'name',
            ellipsis: true,
            className: 'network-process-name',
            render: (value: string) => (
              <Tooltip
                title={value || translate('ui.process_name_not_readable')}
              >
                {value || '--'}
              </Tooltip>
            ),
          },
          {
            title: translate('ui.listening_ip'),
            dataIndex: 'listenIPs',
            ellipsis: true,
            className: 'network-process-ips',
            render: (value: string[]) => (
              <Tooltip
                title={
                  value.length
                    ? value.join(', ')
                    : translate('ui.no_listening_address_found_2')
                }
              >
                {value.join(', ') || '--'}
              </Tooltip>
            ),
          },
          {
            title: translate('ui.port'),
            dataIndex: 'ports',
            render: (value: string[]) => (
              <Tooltip
                title={
                  value.length
                    ? undefined
                    : translate('ui.no_visible_port_found_2')
                }
              >
                {value.join(', ') || '--'}
              </Tooltip>
            ),
          },
          {
            title: translate('ui.unique_ips'),
            dataIndex: 'ipCount',
            align: 'right',
          },
          {
            title: translate('ui.connections'),
            dataIndex: 'connectionCount',
            align: 'right',
          },
          {
            title: translate('ui.upload_rate'),
            dataIndex: 'upload',
            align: 'right',
            render: (value: number | null, process) => (
              <Tooltip title={process.rateNote}>{rate(value)}</Tooltip>
            ),
          },
          {
            title: translate('ui.download_rate'),
            dataIndex: 'download',
            align: 'right',
            render: (value: number | null, process) => (
              <Tooltip title={process.rateNote}>{rate(value)}</Tooltip>
            ),
          },
          ...(isAdmin
            ? [
                {
                  title: translate('ui.actions_2'),
                  fixed: fixedActions,
                  render: (_: unknown, process: NetworkProcess) => (
                    <Tooltip
                      title={
                        process.pid > 0 && process.started > 0
                          ? undefined
                          : translate(
                              'ui.could_not_confirm_pid_or_startup_time_could',
                            )
                      }
                    >
                      <span>
                        <Button
                          type="link"
                          size="small"
                          disabled={process.pid <= 0 || process.started <= 0}
                          onClick={() => {
                            setDetailPagination({ page: 1, pageSize: 50 });
                            setSelected(process);
                          }}
                        >
                          {translate('ui.details_2')}
                        </Button>
                      </span>
                    </Tooltip>
                  ),
                },
              ]
            : []),
        ]}
      />
      {list.data?.sampledAt && (
        <Typography.Text type="secondary">
          {translate('ui.sample_time_2')}
          {new Date(list.data.sampledAt).toLocaleString()}
        </Typography.Text>
      )}
      <Drawer
        title={
          selected
            ? translate('ui.network_details_pid', selected.pid)
            : translate('ui.network_details')
        }
        open={isAdmin && selected !== null}
        onClose={() => setSelected(null)}
        width={LAYOUT.logDrawerWidth}
        extra={
          <Button
            loading={detail.isFetching}
            onClick={() => void detail.refetch()}
          >
            {translate('ui.refresh_2')}
          </Button>
        }
      >
        <Space direction="vertical" size={SPACING.lg} style={{ width: '100%' }}>
          {detailError && (
            <Alert
              type="error"
              message={
                data
                  ? translate(
                      'ui.connection_information_update_failed_to_display_last_data',
                    )
                  : translate('ui.connection_information_loaded_failed')
              }
              description={detailError}
              action={
                <Button onClick={() => void detail.refetch()}>
                  {translate('ui.retry')}
                </Button>
              }
            />
          )}
          {detail.isPending && !detailError ? (
            <Skeleton active />
          ) : data ? (
            <>
              <Descriptions
                column={1}
                size="small"
                styles={{ content: { overflowWrap: 'anywhere' } }}
                items={[
                  {
                    key: 'name',
                    label: translate('ui.name'),
                    children:
                      data.process.name ||
                      translate('ui.procedure_name_not_readable'),
                  },
                  { key: 'pid', label: 'PID', children: data.process.pid },
                  {
                    key: 'ips',
                    label: translate('ui.listening_ip'),
                    children:
                      data.process.listenIPs.join(', ') ||
                      translate('ui.no_listening_address_found'),
                  },
                  {
                    key: 'ports',
                    label: translate('ui.port'),
                    children:
                      data.process.ports.join(', ') ||
                      translate('ui.no_visible_port_found'),
                  },
                  {
                    key: 'rate',
                    label: translate('ui.upload_download'),
                    children: `${rate(data.process.upload)} / ${rate(data.process.download)}`,
                  },
                  {
                    key: 'scope',
                    label: translate('ui.sample_range'),
                    children: data.process.rateNote,
                  },
                  {
                    key: 'sampledAt',
                    label: translate('ui.sample_time'),
                    children: new Date(data.sampledAt).toLocaleString(),
                  },
                ]}
              />
              <Typography.Text type="secondary">
                {translate('ui.the_rate_is_derived_only_from_a_continuous')}
              </Typography.Text>
              {data.notice && <Alert type="info" message={data.notice} />}
              <ContentSizedTable<NetworkConnection>
                fillColumn="remoteIP"
                size="small"
                rowKey={(_, index) => String(index)}
                loading={detail.isLoading}
                dataSource={data.connections}
                pagination={{
                  current: detailPagination.page,
                  pageSize: detailPagination.pageSize,
                  total: data.total,
                  showSizeChanger: true,
                  pageSizeOptions: [20, 50, 100],
                  showTotal: (total) =>
                    translate('ui.connections_and_listeners', total),
                  onChange: (page, pageSize) =>
                    setDetailPagination({ page, pageSize }),
                }}
                columns={[
                  { title: translate('ui.agreements'), dataIndex: 'protocol' },
                  {
                    title: translate('ui.local_ip'),
                    dataIndex: 'localIP',
                    render: (value: string) => (
                      <Tooltip
                        title={
                          value
                            ? undefined
                            : translate('ui.local_address_not_readable')
                        }
                      >
                        {value || '--'}
                      </Tooltip>
                    ),
                  },
                  {
                    title: translate('ui.local_port'),
                    dataIndex: 'localPort',
                    align: 'right',
                  },
                  {
                    title: translate('ui.connect_ip'),
                    dataIndex: 'remoteIP',
                    render: (value: string, connection) => (
                      <Tooltip
                        title={
                          connection.remotePort > 0
                            ? undefined
                            : translate('ui.listen_or_do_not_connect_to_remote')
                        }
                      >
                        {connection.remotePort > 0 ? value || '--' : '--'}
                      </Tooltip>
                    ),
                  },
                  {
                    title: translate('ui.remote_port_2'),
                    dataIndex: 'remotePort',
                    align: 'right',
                    render: (value: number) => (
                      <Tooltip
                        title={
                          value > 0
                            ? undefined
                            : translate('ui.listen_or_do_not_connect_to_remote')
                        }
                      >
                        {value > 0 ? value : '--'}
                      </Tooltip>
                    ),
                  },
                  {
                    title: translate('ui.status_3'),
                    dataIndex: 'state',
                    render: (value: string) => (
                      <Tooltip
                        title={
                          value
                            ? undefined
                            : translate(
                                'ui.unreadable_without_connection_status_or_status',
                              )
                        }
                      >
                        {value || '--'}
                      </Tooltip>
                    ),
                  },
                  {
                    title: translate('ui.upload_rate'),
                    dataIndex: 'upload',
                    align: 'right',
                    render: rate,
                  },
                  {
                    title: translate('ui.download_rate'),
                    dataIndex: 'download',
                    align: 'right',
                    render: rate,
                  },
                ]}
              />
            </>
          ) : null}
        </Space>
      </Drawer>
    </Space>
  );
}
