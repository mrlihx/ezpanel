import { t as translate } from '../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Modal,
  Space,
  Tooltip,
  Typography,
  Grid,
} from 'antd';
import { RotateCw } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ContentSizedTable from './ContentSizedTable';
import {
  deleteBackupFiles,
  listBackups,
  manualBackup,
  type BackupFile,
  type BackupScope,
} from '../api/backup';
import { formatSize, formatTime } from '../utils/format';
import { withNodeQuery } from '../utils/nodeUrl';
import { removeCachedRows } from '../utils/removeCachedRows';
import { LAYOUT } from '../styles/tokens';

export default function BackupsModal({
  title,
  scope,
  allowCreate,
  createDisabledReason,
  onStarted,
  onClose,
}: {
  title: string;
  scope: BackupScope;
  allowCreate: boolean;
  createDisabledReason?: string;
  onStarted: (id: string) => void;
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
    queryKey: ['backups', scope, page, size],
    queryFn: () => listBackups(scope, page, size),
  });
  const remove = (ids: string[]) =>
    modal.confirm({
      title:
        ids.length === 1
          ? translate('ui.remove_this_backup')
          : translate('ui.delete_the_selected_a_backup', ids.length),
      content: translate('ui.only_backup_files_and_records_are_deleted_and'),
      okButtonProps: { danger: true },
      onOk: async () => {
        setWorking(true);
        try {
          const result: Awaited<ReturnType<typeof deleteBackupFiles>> = {
            deletedIds: [],
            failed: [],
          };
          // 跨页选择按接口批量上限分段提交，保留每份备份的处理结果。
          for (let offset = 0; offset < ids.length; offset += 100) {
            const batch = await deleteBackupFiles(
              scope.kind,
              ids.slice(offset, offset + 100),
            );
            result.deletedIds.push(...batch.deletedIds);
            result.failed.push(...batch.failed);
          }
          setSelected((keys) =>
            keys.filter((key) => !result.deletedIds.includes(String(key))),
          );
          const deleted = new Set(result.deletedIds);
          await Promise.all([
            removeCachedRows<BackupFile>(client, ['backups', scope], (row) =>
              deleted.has(row.id),
            ),
            client.invalidateQueries({
              queryKey: ['websites'],
              refetchType: 'none',
            }),
            client.invalidateQueries({
              queryKey: ['db-databases'],
              refetchType: 'none',
            }),
          ]);
          if (result.failed.length) {
            modal.error({
              title: translate(
                'ui.deleted_photo_by_flickr_user_dr_org_entries',
                result.deletedIds.length,
                result.failed.length,
              ),
              content: (
                <Space direction="vertical">
                  {result.failed.map((row) => (
                    <Typography.Text key={row.id}>
                      {query.data?.list.find((file) => file.id === row.id)
                        ?.fileName || row.id}
                      ：{row.message}
                    </Typography.Text>
                  ))}
                </Space>
              ),
            });
          } else message.success(translate('ui.backup_deleted'));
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
                const result = await manualBackup(scope);
                onStarted(result.taskId);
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
      <ContentSizedTable<BackupFile>
        fillColumn="fileName"
        rowKey="id"
        size="middle"
        loading={query.isFetching}
        dataSource={query.data?.list ?? []}
        rowSelection={{
          selectedRowKeys: selected,
          onChange: setSelected,
          preserveSelectedRowKeys: true,
        }}
        pagination={{
          current: page,
          pageSize: size,
          total: query.data?.total ?? 0,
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
            dataIndex: 'storageType',
            width: 100,
            render: (storage: string, row: BackupFile) =>
              row.localCopy
                ? translate('ui.local_and_remote')
                : storage === 'remote'
                  ? translate('ui.remote')
                  : translate('ui.local'),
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
            dataIndex: 'method',
            width: 110,
            render: (method: string) =>
              method === 'automatic'
                ? translate('ui.automatic_backup')
                : translate('ui.manual_backup'),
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
                  href={withNodeQuery(
                    `/api/backups/${scope.kind}/${row.id}/download`,
                  )}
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
                  onClick={() => remove([row.id])}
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
