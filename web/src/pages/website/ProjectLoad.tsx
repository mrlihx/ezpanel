import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Alert, Button, Descriptions, Select, Space, Typography } from 'antd';
import { useQuery } from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  runtimeLoad,
  type RuntimeConnection,
  type RuntimeOpenFile,
} from '../../api/website';
import { formatSize, formatTime } from '../../utils/format';

export default function ProjectLoad({ id }: { id: string }) {
  const [pid, setPid] = useState<number>();
  const query = useQuery({
    queryKey: ['project-load', id, pid],
    queryFn: ({ signal }) => runtimeLoad(id, pid, signal),
    refetchInterval: 5000,
  });
  const data = query.data;
  const process = data?.process;
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Space wrap>
        <Typography.Text strong>{translate('ui.process')}</Typography.Text>
        <Select
          aria-label={translate('ui.selection_process')}
          value={process?.pid}
          style={{ minWidth: 180 }}
          placeholder={translate('ui.no_process_currently_available')}
          options={data?.processes?.map(({ pid, name }) => ({
            value: pid,
            label: `${pid} · ${name}`,
          }))}
          loading={query.isPending}
          disabled={!data?.processes?.length}
          onChange={setPid}
        />
        <Button loading={query.isFetching} onClick={() => void query.refetch()}>
          {translate('ui.refresh_2')}
        </Button>
      </Space>
      {query.error && <Alert type="error" message={query.error.message} />}
      {data && !process && (
        <Alert
          type="info"
          message={translate(
            'ui.there_is_no_active_project_process_at_present',
          )}
        />
      )}
      {process && (
        <>
          <Descriptions
            title={translate('ui.basic_information_2')}
            size="small"
            bordered
            column={{ xs: 1, sm: 2, lg: 3 }}
            items={[
              {
                key: 'name',
                label: translate('ui.name'),
                children: process.name,
              },
              {
                key: 'status',
                label: translate('ui.status_3'),
                children: process.status?.join('、') || '—',
              },
              {
                key: 'user',
                label: translate('ui.user'),
                children: process.user || '—',
              },
              {
                key: 'started',
                label: translate('ui.start_time'),
                children: formatTime(new Date(process.started).toISOString()),
              },
              { key: 'pid', label: 'PID', children: process.pid },
              { key: 'ppid', label: 'PPID', children: process.parent },
              {
                key: 'threads',
                label: translate('ui.thread'),
                children: process.threads,
              },
              { key: 'sockets', label: 'Socket', children: process.sockets },
              {
                key: 'cpu',
                label: translate('ui.cpu_average_running_time'),
                children: `${process.cpu.toFixed(2)}%`,
              },
              {
                key: 'rss',
                label: translate('ui.memory'),
                children: formatSize(process.rss),
              },
              {
                key: 'read',
                label: translate('ui.i_o_read'),
                children: formatSize(process.read),
              },
              {
                key: 'write',
                label: translate('ui.i_o_writing'),
                children: formatSize(process.write),
              },
              {
                key: 'command',
                label: translate('ui.execute_command'),
                span: 'filled',
                children: (
                  <Typography.Text style={{ overflowWrap: 'anywhere' }}>
                    {process.command}
                  </Typography.Text>
                ),
              },
            ]}
          />
          <Typography.Text strong>{translate('ui.network_3')}</Typography.Text>
          {data?.connectionError && (
            <Alert type="warning" message={data.connectionError} />
          )}
          <ContentSizedTable<RuntimeConnection>
            fillColumn="remoteIP"
            rowKey={(row) =>
              `${row.fd}-${row.family}-${row.localaddr.port}-${row.remoteaddr.port}`
            }
            size="small"
            pagination={{ defaultPageSize: 10, showSizeChanger: true }}
            dataSource={data?.connections ?? []}
            locale={{
              emptyText: data?.connectionError
                ? translate('ui.could_not_read_network_connection_for_now')
                : translate('ui.no_network_connection_for_the_current_process'),
            }}
            columns={[
              {
                title: translate('ui.remote_address'),
                key: 'remoteIP',
                render: (_, row) => row.remoteaddr.ip || '—',
              },
              {
                title: translate('ui.remote_port_2'),
                render: (_, row) => row.remoteaddr.port || '—',
              },
              {
                title: translate('ui.agreements'),
                render: (_, row) =>
                  row.family === 1 ? 'UNIX' : row.type === 1 ? 'TCP' : 'UDP',
              },
              { title: 'FD', dataIndex: 'fd' },
              {
                title: translate('ui.local_address'),
                render: (_, row) => row.localaddr.ip || '—',
              },
              {
                title: translate('ui.local_port'),
                render: (_, row) => row.localaddr.port || '—',
              },
              { title: translate('ui.status_3'), dataIndex: 'status' },
            ]}
          />
          <Typography.Text strong>{translate('ui.open_file')}</Typography.Text>
          <ContentSizedTable<RuntimeOpenFile>
            fillColumn="path"
            rowKey="fd"
            size="small"
            pagination={{ defaultPageSize: 10, showSizeChanger: true }}
            dataSource={data?.openFiles ?? []}
            columns={[
              {
                title: translate('ui.files'),
                dataIndex: 'path',
                render: (path) => (
                  <Typography.Text style={{ overflowWrap: 'anywhere' }}>
                    {path}
                  </Typography.Text>
                ),
              },
              { title: translate('ui.mode'), dataIndex: 'mode' },
              { title: translate('ui.location'), dataIndex: 'position' },
              { title: translate('ui.tags'), dataIndex: 'flags' },
              { title: 'FD', dataIndex: 'fd' },
            ]}
          />
        </>
      )}
    </Space>
  );
}
