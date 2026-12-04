import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Input,
  Popconfirm,
  Space,
  Table,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import {
  createSiteSnapshot,
  restoreSiteSnapshot,
  siteSnapshots,
  type SiteSnapshot,
} from '../../api/website';
import { formatSize, formatTime } from '../../utils/format';
import { SPACING } from '../../styles/tokens';

type Props = {
  id: string;
  manageable: boolean;
  onRestored: () => void;
};

export default function SiteSnapshotsPanel({
  id,
  manageable,
  onRestored,
}: Props) {
  const { message } = App.useApp();
  const [note, setNote] = useState('');
  const [creating, setCreating] = useState(false);
  const [restoringId, setRestoringId] = useState<string>();
  const [page, setPage] = useState(1);

  const query = useQuery({
    queryKey: ['website-snapshots', id, page],
    queryFn: ({ signal }) => siteSnapshots(id, page, signal),
  });

  const handleCreate = async () => {
    setCreating(true);
    try {
      await createSiteSnapshot(id, note);
      setNote('');
      void message.success('配置快照已保存');
      if (page === 1) void query.refetch();
      else setPage(1);
    } catch (e) {
      void message.error(e instanceof Error ? e.message : '保存快照失败');
    } finally {
      setCreating(false);
    }
  };

  const handleRestore = async (snapId: string) => {
    setRestoringId(snapId);
    try {
      await restoreSiteSnapshot(id, snapId);
      void message.success('已还原配置并重载 OpenResty');
      onRestored();
      void query.refetch();
    } catch (e) {
      void message.error(e instanceof Error ? e.message : '还原失败');
    } finally {
      setRestoringId(undefined);
    }
  };

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      <Space wrap>
        <Input
          placeholder="快照备注（可选）"
          value={note}
          onChange={(e) => setNote(e.target.value)}
          style={{ width: 260 }}
          maxLength={200}
        />
        <Button
          type="primary"
          loading={creating}
          disabled={!manageable}
          onClick={() => void handleCreate()}
        >
          创建当前配置快照
        </Button>
      </Space>
      {query.isError && (
        <Alert
          type="error"
          showIcon
          message={
            query.error instanceof Error
              ? query.error.message
              : '快照列表加载失败'
          }
        />
      )}
      <Table<SiteSnapshot>
        rowKey="id"
        size="small"
        loading={query.isLoading}
        dataSource={query.data?.list ?? []}
        pagination={{
          current: page,
          pageSize: 8,
          total: query.data?.total,
          hideOnSinglePage: true,
          showSizeChanger: false,
          onChange: setPage,
        }}
        columns={[
          {
            title: '快照版本',
            dataIndex: 'id',
            render: (v: string) => <Typography.Text code>{v}</Typography.Text>,
          },
          {
            title: '备注',
            dataIndex: 'note',
            render: (v: string) =>
              v || <Typography.Text type="secondary">-</Typography.Text>,
          },
          {
            title: '大小',
            dataIndex: 'size',
            width: 90,
            render: (v: number) => formatSize(v),
          },
          {
            title: '创建时间',
            dataIndex: 'createdAt',
            width: 170,
            render: (v: string) => formatTime(v),
          },
          {
            title: '操作',
            width: 90,
            render: (_, row) => (
              <Popconfirm
                title="确认还原此配置快照？"
                description="还原前会自动备份当前配置，并执行 nginx -t 校验与重载。"
                onConfirm={() => void handleRestore(row.id)}
                disabled={!manageable}
              >
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  loading={restoringId === row.id}
                  disabled={!manageable}
                >
                  还原
                </Button>
              </Popconfirm>
            ),
          },
        ]}
      />
    </Space>
  );
}
