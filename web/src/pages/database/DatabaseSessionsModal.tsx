import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Popconfirm,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import { RotateCw } from 'lucide-react';
import {
  databaseSessions,
  killDatabaseSession,
  type DBSession,
} from '../../api/database';
import { MONO_FONT, SPACING } from '../../styles/tokens';

type PanelProps = {
  serverId: string;
  running?: boolean;
  showToolbar?: boolean;
};

export function DatabaseSessionsPanel({
  serverId,
  running = true,
  showToolbar = true,
}: PanelProps) {
  const { message } = App.useApp();
  const [killingId, setKillingId] = useState<number>();

  const query = useQuery({
    queryKey: ['database-sessions', serverId],
    queryFn: () => databaseSessions(serverId),
    enabled: running && !!serverId,
    refetchInterval: running ? 5000 : false,
  });

  const handleKill = async (pid: number) => {
    setKillingId(pid);
    try {
      await killDatabaseSession(serverId, pid);
      void message.success(translate('ui.terminated_session', pid));
      void query.refetch();
    } catch (e) {
      void message.error(
        e instanceof Error ? e.message : translate('ui.abort_session_failed'),
      );
    } finally {
      setKillingId(undefined);
    }
  };

  if (!running) {
    return (
      <Alert
        type="info"
        showIcon
        message={translate(
          'ui.the_instance_is_currently_not_running_and_cannot',
        )}
      />
    );
  }

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {showToolbar && (
        <div
          className="app-settings-toolbar"
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: SPACING.sm,
            flexWrap: 'wrap',
          }}
        >
          <Typography.Text type="secondary">
            {translate('ui.automatically_refresh_every_5_seconds_all')}
            {query.data?.list?.length ?? 0}
            {translate('ui.an_event_session')}
          </Typography.Text>
          <Button
            icon={<RotateCw size={14} />}
            loading={query.isFetching}
            onClick={() => void query.refetch()}
          >
            {translate('ui.refresh_2')}
          </Button>
        </div>
      )}
      {query.isError && (
        <Alert
          type="error"
          showIcon
          message={
            query.error instanceof Error
              ? query.error.message
              : translate('ui.failed_to_fetch_session')
          }
        />
      )}
      <Table<DBSession>
        rowKey="id"
        size="small"
        loading={query.isLoading}
        dataSource={query.data?.list ?? []}
        scroll={{ x: 760 }}
        pagination={{ pageSize: 12, hideOnSinglePage: true }}
        locale={{ emptyText: translate('ui.no_active_session') }}
        columns={[
          {
            title: 'PID',
            dataIndex: 'id',
            width: 80,
            render: (v: number) => <Typography.Text code>{v}</Typography.Text>,
          },
          { title: translate('ui.user'), dataIndex: 'user', width: 100 },
          {
            title: translate('ui.source'),
            dataIndex: 'host',
            width: 140,
            ellipsis: true,
          },
          {
            title: translate('ui.databases_2'),
            dataIndex: 'db',
            width: 110,
            render: (v: string) => v || '-',
          },
          {
            title: translate('ui.status_3'),
            dataIndex: 'command',
            width: 110,
            render: (v: string, row) => (
              <Tag
                color={v === 'Sleep' || v === 'idle' ? 'default' : 'processing'}
              >
                {row.state || v || '-'}
              </Tag>
            ),
          },
          {
            title: translate('ui.duration_s'),
            dataIndex: 'time',
            width: 85,
            sorter: (a, b) => a.time - b.time,
            render: (v: number) => (
              <Typography.Text type={v >= 30 ? 'danger' : undefined}>
                {v}s
              </Typography.Text>
            ),
          },
          {
            title: translate('ui.sql_query'),
            dataIndex: 'info',
            ellipsis: true,
            render: (v: string) =>
              v ? (
                <Typography.Text
                  style={{ fontFamily: MONO_FONT, fontSize: 12 }}
                  ellipsis={{ tooltip: v }}
                >
                  {v}
                </Typography.Text>
              ) : (
                <Typography.Text type="secondary">-</Typography.Text>
              ),
          },
          {
            title: translate('ui.actions_2'),
            width: 96,
            fixed: 'right',
            render: (_, row) => (
              <Popconfirm
                title={translate('ui.confirm_terminating_session', row.id)}
                onConfirm={() => void handleKill(row.id)}
              >
                <Button
                  type="link"
                  danger
                  size="small"
                  style={{ padding: 0 }}
                  loading={killingId === row.id}
                >
                  {translate('ui.kill_sigkill')}
                </Button>
              </Popconfirm>
            ),
          },
        ]}
      />
    </Space>
  );
}
