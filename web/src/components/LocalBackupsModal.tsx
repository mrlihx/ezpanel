import { t as translate } from '../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Grid,
  Modal,
  Space,
  Tooltip,
  Typography,
} from 'antd';
import { RotateCw } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { removeCachedRows } from '../utils/removeCachedRows';
import ContentSizedTable from './ContentSizedTable';
import { formatSize, formatTime } from '../utils/format';
import { LAYOUT } from '../styles/tokens';

export type LocalBackupRow = {
  fileName: string;
  size: number;
  createdAt: string;
  path: string;
};

export default function LocalBackupsModal({
  title,
  queryKey,
  allowCreate = true,
  createDisabledReason,
  fetchList,
  onCreate,
  onDelete,
  downloadUrl,
  onChanged,
  onClose,
}: {
  title: string;
  queryKey: unknown[];
  allowCreate?: boolean;
  createDisabledReason?: string;
  fetchList: (
    page: number,
    size: number,
    signal?: AbortSignal,
  ) => Promise<{ list: LocalBackupRow[]; total: number }>;
  onCreate: () => Promise<unknown>;
  onDelete: (fileName: string) => Promise<unknown>;
  downloadUrl: (fileName: string) => string;
  onChanged: (deleted?: number) => void;
  onClose: () => void;
}) {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [selected, setSelected] = useState<React.Key[]>([]);
  const [working, setWorking] = useState(false);

  const query = useQuery({
    queryKey: [...queryKey, page, size],
    queryFn: ({ signal }) => fetchList(page, size, signal),
  });

  const remove = (names: string[]) =>
    modal.confirm({
      title:
        names.length === 1
          ? translate('ui.remove_this_backup')
          : translate('ui.delete_the_selected_a_backup', names.length),
      content: translate('ui.only_backup_files_and_records_are_deleted_and'),
      okButtonProps: { danger: true },
      onOk: async () => {
        setWorking(true);
        try {
          const deleted: string[] = [];
          const failed: { name: string; message: string }[] = [];
          for (const name of names) {
            try {
              await onDelete(name);
              deleted.push(name);
            } catch (err) {
              failed.push({
                name,
                message:
                  err instanceof Error
                    ? err.message
                    : translate('ui.could_not_delete'),
              });
            }
          }
          setSelected((keys) =>
            keys.filter((key) => !deleted.includes(String(key))),
          );
          await removeCachedRows<LocalBackupRow>(client, queryKey, (row) =>
            deleted.includes(row.fileName),
          );
          if (deleted.length) onChanged(deleted.length);
          if (failed.length) {
            modal.error({
              title: translate(
                'ui.deleted_photo_by_flickr_user_dr_org_entries',
                deleted.length,
                failed.length,
              ),
              content: (
                <Space direction="vertical">
                  {failed.map((row) => (
                    <Typography.Text key={row.name}>
                      {row.name}：{row.message}
                    </Typography.Text>
                  ))}
                </Space>
              ),
            });
          } else {
            void message.success(translate('ui.backup_deleted'));
          }
        } finally {
          setWorking(false);
        }
      },
    });

  return (
    <Modal
      open
      title={title}
      width={LAYOUT.toolboxWidth}
      footer={null}
      maskClosable={false}
      onCancel={onClose}
    >
      {query.error && (
        <Alert
          type="error"
          message={query.error.message}
          style={{ marginBottom: 16 }}
        />
      )}
      <Space wrap style={{ marginBottom: 16, width: '100%' }}>
        <Tooltip
          title={
            !allowCreate
              ? createDisabledReason
              : translate('ui.manual_backup_fixed_to_local')
          }
        >
          <Button
            type="primary"
            disabled={!allowCreate}
            loading={working}
            onClick={async () => {
              setWorking(true);
              try {
                await onCreate();
                await query.refetch();
                onChanged();
                void message.success(translate('ui.backup_created'));
              } catch (err) {
                void message.error(
                  err instanceof Error
                    ? err.message
                    : translate('ui.backup_failed'),
                );
              } finally {
                setWorking(false);
              }
            }}
          >
            {translate('ui.manual_backup')}
          </Button>
        </Tooltip>
        <Button
          danger
          disabled={!selected.length || working}
          onClick={() => remove(selected.map(String))}
        >
          {translate('ui.batch_delete')}
          {selected.length ? `（${selected.length}）` : ''}
        </Button>
        <Button
          icon={<RotateCw size={15} strokeWidth={1.9} />}
          aria-label={translate('ui.refresh_backup_list')}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        />
      </Space>
      <ContentSizedTable<LocalBackupRow>
        fillColumn="fileName"
        rowKey="fileName"
        size="middle"
        loading={query.isLoading}
        dataSource={query.data?.list}
        rowSelection={{
          selectedRowKeys: selected,
          onChange: setSelected,
          preserveSelectedRowKeys: true,
        }}
        pagination={{
          current: page,
          pageSize: size,
          total: query.data?.total,
          showSizeChanger: true,
          pageSizeOptions: [10, 20, 50, 100],
          showTotal: (total) => translate('ui.entries', total),
          onChange: (next, nextSize) => {
            setPage(nextSize === size ? next : 1);
            setSize(nextSize);
          },
        }}
        columns={[
          {
            title: translate('ui.file_name_2'),
            dataIndex: 'fileName',
            width: 320,
            ellipsis: true,
            render: (name: string) => <Tooltip title={name}>{name}</Tooltip>,
          },
          {
            title: translate('ui.storage_location'),
            key: 'storageType',
            width: 100,
            render: () => translate('ui.local'),
          },
          {
            title: translate('ui.size'),
            dataIndex: 'size',
            width: 110,
            render: formatSize,
          },
          {
            title: translate('ui.backup_time'),
            dataIndex: 'createdAt',
            width: 170,
            render: formatTime,
          },
          {
            title: translate('ui.backup_method'),
            key: 'method',
            width: 110,
            render: () => translate('ui.manual_backup'),
          },
          {
            title: translate('ui.actions_2'),
            width: 130,
            fixed: fixedActions,
            render: (_, row) => (
              <Space size={0}>
                <Button
                  type="link"
                  size="small"
                  href={downloadUrl(row.fileName)}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  {translate('ui.download_3')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  disabled={working}
                  onClick={() => remove([row.fileName])}
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
    </Modal>
  );
}
