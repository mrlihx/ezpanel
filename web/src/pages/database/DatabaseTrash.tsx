import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Alert, Button, Input, Modal, Space, Typography, Grid } from 'antd';
import { RotateCw } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { removeCachedRows } from '../../utils/removeCachedRows';
import ContentSizedTable from '../../components/ContentSizedTable';
import { request } from '../../api/client';
import { formatTime } from '../../utils/format';
import { withNodeQuery } from '../../utils/nodeUrl';
type Entry = {
  id: string;
  backupId: string;
  serverId: string | null;
  serverName: string;
  name: string;
  deletedAt: string;
  state: string;
};
export default function DatabaseTrash({
  onTask,
}: {
  onTask: (id: string) => void;
}) {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const client = useQueryClient();
  const [page, setPage] = useState(1);
  const [operation, setOperation] = useState<{
    kind: 'restore' | 'purge' | 'empty';
    row?: Entry;
  }>();
  const [confirmation, setConfirmation] = useState('');
  const [busy, setBusy] = useState(false);
  const query = useQuery({
    queryKey: ['database-trash', page],
    queryFn: () =>
      request<{ list: Entry[]; total: number }>('/api/db/trash', {
        params: { page, page_size: 20 },
      }),
  });
  const expected =
    operation?.kind === 'empty'
      ? translate('ui.confirm_emptying_the_database_trash')
      : (operation?.row?.name ?? '');
  const begin = (kind: 'restore' | 'purge' | 'empty', row?: Entry) => {
    setConfirmation('');
    setOperation({ kind, row });
  };
  return (
    <>
      <Alert
        type="info"
        showIcon
        message={translate(
          'ui.the_databasebin_supports_mysql_logical_backup_restoration_mongodb',
        )}
        style={{ marginBottom: 16 }}
      />
      <Space style={{ marginBottom: 16 }}>
        <Button
          danger
          disabled={!query.data?.total}
          onClick={() => begin('empty')}
        >
          {translate('ui.empty_trash')}
        </Button>
        <Button
          aria-label={translate('ui.refresh_2')}
          icon={<RotateCw size={16} strokeWidth={1.9} />}
          onClick={() => void query.refetch()}
        />
      </Space>
      {query.error && <Alert type="error" message={query.error.message} />}
      <ContentSizedTable<Entry>
        fillColumn="name"
        rowKey="id"
        dataSource={query.data?.list}
        loading={query.isLoading}
        pagination={{
          current: page,
          pageSize: 20,
          total: query.data?.total,
          showSizeChanger: false,
          onChange: setPage,
        }}
        columns={[
          {
            title: translate('ui.database_name'),
            dataIndex: 'name',
            width: 180,
            ellipsis: true,
          },
          {
            title: translate('ui.database_location'),
            dataIndex: 'serverName',
            width: 220,
            ellipsis: true,
          },
          {
            title: translate('ui.delete_time'),
            dataIndex: 'deletedAt',
            render: formatTime,
            width: 185,
          },
          {
            title: translate('ui.status_3'),
            render: (_, row) =>
              ({
                recycled: translate('ui.in_trash'),
                importing: translate('ui.import_in_progress_or_interrupted'),
                import_failed: translate(
                  'ui.import_failed_check_the_target_database',
                ),
                registration_pending: translate(
                  'ui.sql_imported_registration_pending',
                ),
              })[row.state] ??
              translate('ui.backup_saved_check_the_original_database'),
            width: 170,
          },
          {
            title: translate('ui.actions_2'),
            fixed: fixedActions,
            width: 230,
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  href={withNodeQuery(
                    `/api/db/backups/${row.backupId}/download`,
                  )}
                >
                  {translate('ui.download_3')}
                </Button>
                <Button
                  type="link"
                  disabled={!row.serverId}
                  onClick={() => begin('restore', row)}
                >
                  {row.state === 'registration_pending'
                    ? translate('ui.supplementary_registration')
                    : translate('ui.restore_2')}
                </Button>
                <Button type="link" danger onClick={() => begin('purge', row)}>
                  {translate('ui.delete_permanently')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        open={!!operation}
        title={
          operation?.kind === 'restore'
            ? translate('ui.restore_database')
            : operation?.kind === 'empty'
              ? translate('ui.empty_database_trash')
              : translate('ui.remove_recovery_backup_completely')
        }
        onCancel={() => setOperation(undefined)}
        confirmLoading={busy}
        okButtonProps={{
          danger: operation?.kind !== 'restore',
          disabled: confirmation !== expected,
        }}
        onOk={async () => {
          setBusy(true);
          try {
            if (operation?.kind === 'restore') {
              const result = await request<{ taskId: string }>(
                `/api/db/trash/${operation.row!.id}/restore`,
                { method: 'POST', data: { confirmName: confirmation } },
              );
              onTask(result.taskId);
            } else {
              await request(
                operation?.kind === 'empty'
                  ? '/api/db/trash/empty'
                  : `/api/db/trash/${operation?.row?.id}`,
                {
                  method: operation?.kind === 'empty' ? 'POST' : 'DELETE',
                  data:
                    operation?.kind === 'empty'
                      ? { confirmation }
                      : { confirmName: confirmation },
                },
              );
              if (operation?.kind === 'empty') {
                const filters = { queryKey: ['database-trash'] };
                await client.cancelQueries(filters);
                client.setQueriesData<{ list: Entry[]; total: number }>(
                  filters,
                  () => ({
                    list: [],
                    total: 0,
                  }),
                );
                void client.invalidateQueries({
                  ...filters,
                  refetchType: 'none',
                });
              } else if (operation?.row) {
                const id = operation.row.id;
                await removeCachedRows<Entry>(
                  client,
                  ['database-trash'],
                  (row) => row.id === id,
                );
              }
            }
            setOperation(undefined);
          } finally {
            setBusy(false);
          }
        }}
      >
        <Typography.Paragraph>
          {operation?.kind === 'restore'
            ? operation.row?.state === 'registration_pending'
              ? translate('ui.sql_has_been_imported_this_time_only_the')
              : translate('ui.restore_to_the_original_server_if_a_database')
            : translate('ui.backup_will_be_permanently_deleted_and_cannot_be')}
        </Typography.Paragraph>
        <Input
          aria-label={translate('ui.confirm_the_file')}
          value={confirmation}
          placeholder={translate('ui.input_confirmed', expected)}
          onChange={(e) => setConfirmation(e.target.value)}
        />
      </Modal>
    </>
  );
}
