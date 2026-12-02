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
      void message.success(`已终止会话 ${pid}`);
      void query.refetch();
    } catch (e) {
      void message.error(e instanceof Error ? e.message : '终止会话失败');
    } finally {
      setKillingId(undefined);
    }
  };

  if (!running) {
    return (
      <Alert
        type="info"
        showIcon
        message="实例当前未运行，无法查看实时会话。"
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
            每 5 秒自动刷新，共 {query.data?.list?.length ?? 0} 个活动会话
          </Typography.Text>
          <Button
            icon={<RotateCw size={14} />}
            loading={query.isFetching}
            onClick={() => void query.refetch()}
          >
            刷新
          </Button>
        </div>
      )}
      {query.isError && (
        <Alert
          type="error"
          showIcon
          message={
            query.error instanceof Error ? query.error.message : '获取会话失败'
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
        locale={{ emptyText: '暂无活动会话' }}
        columns={[
          {
            title: 'PID',
            dataIndex: 'id',
            width: 80,
            render: (v: number) => <Typography.Text code>{v}</Typography.Text>,
          },
          { title: '用户', dataIndex: 'user', width: 100 },
          { title: '来源', dataIndex: 'host', width: 140, ellipsis: true },
          {
            title: '数据库',
            dataIndex: 'db',
            width: 110,
            render: (v: string) => v || '-',
          },
          {
            title: '状态',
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
            title: '耗时(秒)',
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
            title: 'SQL 查询',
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
            title: '操作',
            width: 96,
            fixed: 'right',
            render: (_, row) => (
              <Popconfirm
                title={`确认终止会话 ${row.id}？`}
                onConfirm={() => void handleKill(row.id)}
              >
                <Button
                  type="link"
                  danger
                  size="small"
                  style={{ padding: 0 }}
                  loading={killingId === row.id}
                >
                  终止(KILL)
                </Button>
              </Popconfirm>
            ),
          },
        ]}
      />
    </Space>
  );
}
