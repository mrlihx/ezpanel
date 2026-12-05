import { t as translate } from '../../i18n';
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
      void message.success(translate('ui.configure_snapshot_saved'));
      if (page === 1) void query.refetch();
      else setPage(1);
    } catch (e) {
      void message.error(
        e instanceof Error
          ? e.message
          : translate('ui.failed_to_save_snapshot'),
      );
    } finally {
      setCreating(false);
    }
  };

  const handleRestore = async (snapId: string) => {
    setRestoringId(snapId);
    try {
      await restoreSiteSnapshot(id, snapId);
      void message.success(
        translate('ui.restored_configuration_and_reloading_openretty'),
      );
      onRestored();
      void query.refetch();
    } catch (e) {
      void message.error(
        e instanceof Error ? e.message : translate('ui.failed_to_restore'),
      );
    } finally {
      setRestoringId(undefined);
    }
  };

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      <Space wrap>
        <Input
          placeholder={translate('ui.suspended_remarks_optional')}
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
          {translate('ui.create_current_configuration_snapshot')}
        </Button>
      </Space>
      {query.isError && (
        <Alert
          type="error"
          showIcon
          message={
            query.error instanceof Error
              ? query.error.message
              : translate('ui.failed_to_load_snapshot_list')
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
            title: translate('ui.quick_copy'),
            dataIndex: 'id',
            render: (v: string) => <Typography.Text code>{v}</Typography.Text>,
          },
          {
            title: translate('ui.notes'),
            dataIndex: 'note',
            render: (v: string) =>
              v || <Typography.Text type="secondary">-</Typography.Text>,
          },
          {
            title: translate('ui.size'),
            dataIndex: 'size',
            width: 90,
            render: (v: number) => formatSize(v),
          },
          {
            title: translate('ui.created'),
            dataIndex: 'createdAt',
            width: 170,
            render: (v: string) => formatTime(v),
          },
          {
            title: translate('ui.actions_2'),
            width: 90,
            render: (_, row) => (
              <Popconfirm
                title={translate('ui.confirm_this_configuration_snapshot')}
                description={translate(
                  'ui.the_panel_backs_up_the_current_configuration_checks',
                )}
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
                  {translate('ui.restore_3')}
                </Button>
              </Popconfirm>
            ),
          },
        ]}
      />
    </Space>
  );
}
