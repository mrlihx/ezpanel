import { t as translate } from '../../i18n';
import { confirmations } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Input,
  Modal,
  Segmented,
  Space,
  Switch,
  Tabs,
  Tooltip,
  Typography,
} from 'antd';
import { FileOutlined, FolderOutlined } from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { removeCachedRows } from '../../utils/removeCachedRows';
import ContentSizedTable from '../../components/ContentSizedTable';
import DatabaseTrash from '../database/DatabaseTrash';
import TaskDrawer from '../../components/TaskDrawer';
import {
  files,
  fileTask,
  type TrashConfig,
  type TrashEntry,
} from '../../api/file';
import { formatTime, formatSize } from '../../utils/format';
import { SPACING } from '../../styles/tokens';
type Props = {
  open: boolean;
  onClose: () => void;
  config?: TrashConfig;
  refresh?: () => void;
  onTask?: (id: string, retry?: () => void) => void;
  initialTab?: 'files' | 'database';
};
export default function TrashModal(props: Props) {
  const [tab, setTab] = useState(props.initialTab ?? 'files');
  const [task, setTask] = useState<string>();
  const client = useQueryClient();
  const config = useQuery({
    queryKey: ['trash-config'],
    queryFn: () => files<TrashConfig>('/trash/config'),
    enabled: props.open && tab === 'files',
    staleTime: 0,
  });
  const refresh = () => {
    props.refresh?.();
    void client.invalidateQueries({ queryKey: ['trash-config'] });
    void client.invalidateQueries({ queryKey: ['trash'] });
    void client.invalidateQueries({ queryKey: ['database-trash'] });
  };
  const onTask = (id: string, retry?: () => void) => {
    if (props.onTask) props.onTask(id, retry);
    else setTask(id);
  };
  return (
    <>
      <Modal
        open={props.open}
        onCancel={props.onClose}
        title={translate('ui.trash')}
        width={1000}
        footer={null}
        destroyOnHidden
      >
        <Tabs
          activeKey={tab}
          onChange={(value) => setTab(value as typeof tab)}
          destroyOnHidden
          items={[
            {
              key: 'files',
              label: translate('ui.documentbin'),
              children: (
                <>
                  {config.error && (
                    <Alert type="error" message={config.error.message} />
                  )}
                  <FileTrashBody
                    open={props.open && tab === 'files'}
                    config={config.data ?? props.config}
                    refresh={refresh}
                    onTask={onTask}
                  />
                </>
              ),
            },
            {
              key: 'database',
              label: translate('ui.database_trash'),
              children: <DatabaseTrash onTask={setTask} />,
            },
          ]}
        />
      </Modal>
      <TaskDrawer
        open={!!task}
        taskId={task ?? null}
        title={translate('ui.trash_tasks')}
        onClose={() => setTask(undefined)}
        onSettled={(finished) => {
          if (finished.action !== 'trash-delete') {
            refresh();
            return;
          }
          const removed = new Set(
            finished.batch?.results
              .filter((row) => row.code === 0)
              .map((row) => row.target),
          );
          void removeCachedRows<TrashEntry>(client, ['trash'], (row) =>
            removed.has(row.id),
          );
          void client.invalidateQueries({
            queryKey: ['trash-config'],
            refetchType: 'none',
          });
        }}
      />
    </>
  );
}
function FileTrashBody({
  open,
  config,
  refresh,
  onTask,
}: {
  open: boolean;
  config?: TrashConfig;
  refresh: () => void;
  onTask: (id: string, retry?: () => void) => void;
}) {
  const { modal } = App.useApp();
  const [type, setType] = useState('all');
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<React.Key[]>([]);
  const [switching, setSwitching] = useState(false);
  const [emptyOpen, setEmptyOpen] = useState(false);
  const [confirmation, setConfirmation] = useState('');
  const [emptying, setEmptying] = useState(false);
  const query = useQuery({
    queryKey: ['trash', type, keyword, page],
    enabled: open,
    staleTime: 0,
    queryFn: () =>
      files<{ list: TrashEntry[]; total: number }>('/trash', {
        params: { type, keyword, page, page_size: 20 },
      }),
  });
  const changed = () => {
    setSelected([]);
    refresh();
  };
  async function submit(
    action: string,
    ids?: React.Key[],
    confirmation?: string,
  ) {
    const r = await fileTask(
      action,
      ids ? { ids } : { confirmation },
      action === '/trash' ? 'DELETE' : 'POST',
    );
    onTask(r.taskId, () => {
      if (action === '/trash/empty') {
        setConfirmation('');
        setEmptyOpen(true);
      } else purge(ids ?? []);
    });
    setSelected([]);
  }
  function restore(ids: React.Key[]) {
    let overwrite = false;
    modal.confirm({
      title: translate('ui.revert_item', ids.length),
      content: (
        <Space direction="vertical">
          <Typography.Text>
            {translate('ui.saves_the_original_file_by_default_when_the')}
          </Typography.Text>
          <Switch
            checkedChildren={translate('ui.overwrite_regular_files')}
            unCheckedChildren={translate('ui.keep_existing_files')}
            onChange={(value) => {
              overwrite = value;
            }}
          />
        </Space>
      ),
      onOk: async () => {
        const r = await fileTask('/trash/restore', { ids, overwrite });
        onTask(r.taskId, () => restore(ids));
        changed();
      },
    });
  }
  function purge(ids: React.Key[]) {
    modal.confirm({
      title: translate('ui.delete_completely_what_s_wrong', ids.length),
      content: translate('ui.this_deletion_cannot_be_undone'),
      okButtonProps: { danger: true },
      onOk: () => submit('/trash', ids),
    });
  }
  return (
    <>
      <Space wrap style={{ marginBottom: SPACING.md }}>
        <Segmented
          value={type}
          options={[
            { label: translate('ui.all_2'), value: 'all' },
            { label: translate('ui.files'), value: 'file' },
            { label: translate('ui.contents_2'), value: 'dir' },
            { label: translate('ui.pictures'), value: 'image' },
            { label: translate('ui.document'), value: 'doc' },
          ]}
          onChange={(value) => {
            setType(value);
            setPage(1);
            setSelected([]);
          }}
        />
        <Input.Search
          placeholder={translate('ui.search_filename')}
          allowClear
          onSearch={(value) => {
            setKeyword(value);
            setPage(1);
            setSelected([]);
          }}
        />
        <Space>
          {translate('ui.documentbin')}
          <Switch
            checked={config?.enabled ?? true}
            loading={switching}
            onChange={async (enabled) => {
              setSwitching(true);
              try {
                await files('/trash/config', {
                  method: 'PUT',
                  data: { enabled },
                });
                refresh();
              } finally {
                setSwitching(false);
              }
            }}
          />
        </Space>
        <Button
          danger
          disabled={!config?.count}
          onClick={() => {
            setConfirmation('');
            setEmptyOpen(true);
          }}
        >
          {translate('ui.empty_trash')}
        </Button>
      </Space>
      <Space style={{ marginBottom: SPACING.md }}>
        <Button disabled={!selected.length} onClick={() => restore(selected)}>
          {translate('ui.bulk_restore')}
        </Button>
        <Button
          danger
          disabled={!selected.length}
          onClick={() => purge(selected)}
        >
          {translate('ui.bulk_deleted')}
        </Button>
        <Typography.Text type="secondary">
          {formatSize(config?.totalSize ?? 0)} /{' '}
          {formatSize(config?.maxSize ?? 0)}
        </Typography.Text>
      </Space>
      {query.error && (
        <Alert
          type="error"
          message={translate('ui.could_not_load_the_trash')}
          action={
            <Button onClick={() => void query.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
        />
      )}
      <ContentSizedTable<TrashEntry>
        legacySizing
        fillColumn="originalPath"
        size="small"
        rowKey="id"
        loading={query.isLoading}
        dataSource={query.data?.list ?? []}
        scroll={{ y: 400 }}
        rowSelection={{ selectedRowKeys: selected, onChange: setSelected }}
        pagination={{
          current: page,
          pageSize: 20,
          total: query.data?.total ?? 0,
          showSizeChanger: false,
          onChange: (p) => {
            setPage(p);
            setSelected([]);
          },
        }}
        columns={[
          {
            title: translate('ui.file_name'),
            dataIndex: 'name',
            render: (name: string, row) => (
              <Space>
                {row.isDir ? <FolderOutlined /> : <FileOutlined />}
                {name}
              </Space>
            ),
          },
          {
            title: translate('ui.original_path'),
            dataIndex: 'originalPath',
            ellipsis: true,
            width: 250,
            render: (p: string) => <Tooltip title={p}>{p}</Tooltip>,
          },
          {
            title: translate('ui.size'),
            dataIndex: 'size',
            align: 'right',
            render: formatSize,
          },
          {
            title: translate('ui.delete_time'),
            dataIndex: 'deletedAt',
            render: formatTime,
          },
          {
            title: translate('ui.actions_2'),
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  size="small"
                  onClick={() => restore([row.id])}
                >
                  {translate('ui.restore_3')}
                </Button>
                <Button
                  type="link"
                  danger
                  size="small"
                  onClick={() => purge([row.id])}
                >
                  {translate('ui.delete_permanently')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        open={emptyOpen}
        title={translate('ui.empty_filebin')}
        onCancel={() => setEmptyOpen(false)}
        confirmLoading={emptying}
        okButtonProps={{
          danger: true,
          disabled: confirmation !== confirmations.trash.label,
        }}
        onOk={async () => {
          setEmptying(true);
          try {
            await submit(
              '/trash/empty',
              undefined,
              confirmation === confirmations.trash.label
                ? confirmations.trash.code
                : '',
            );
            setEmptyOpen(false);
          } finally {
            setEmptying(false);
          }
        }}
      >
        <Typography.Paragraph>
          {translate(
            'ui.all_files_will_be_permanently_deleted_type_to',
            confirmations.trash.label,
          )}
        </Typography.Paragraph>
        <Input
          aria-label={translate('ui.confirm_empty_filebin')}
          value={confirmation}
          onChange={(e) => setConfirmation(e.target.value)}
        />
      </Modal>
    </>
  );
}
