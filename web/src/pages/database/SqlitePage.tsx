import { t as translate } from '../../i18n';
import { useState } from 'react';
import { removeCachedRows } from '../../utils/removeCachedRows';
import ResourceActions, {
  useResourceActions,
} from '../../plugins/ResourceActions';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Empty,
  Flex,
  Form,
  Grid,
  Input,
  Modal,
  Select,
  Skeleton,
  Space,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { FolderOpenOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Database as DatabaseIcon, Plus, RotateCw } from 'lucide-react';
import {
  sqliteAddFile,
  sqliteBackups,
  sqliteCreateBackup,
  sqliteDeleteBackup,
  sqliteDeleteRow,
  sqliteDownloadBackupUrl,
  sqliteFiles,
  sqliteInsertRow,
  sqliteQuery,
  sqliteRemoveFile,
  sqliteTableRows,
  sqliteTables,
  sqliteUpdateRow,
  type SQLiteRow,
  type SQLiteFile,
  type SQLiteQueryResult,
  type SQLiteTable,
} from '../../api/sqlite';
import { formatSize } from '../../utils/format';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { useIsAdmin } from '../../stores/auth';
import { useNodeSiteRoot } from '../../hooks/useNodeSiteRoot';
import ContentSizedTable from '../../components/ContentSizedTable';
import LocalBackupsModal from '../../components/LocalBackupsModal';
import FilePicker from '../file/FilePicker';
import { useDatabaseBatchActions } from './useDatabaseBatchActions';

function parentDir(filePath: string): string {
  const idx = filePath.lastIndexOf('/');
  return idx > 0 ? filePath.slice(0, idx) : '/';
}

function formatCell(val: unknown): string {
  if (val === null || val === undefined) return 'NULL';
  if (typeof val === 'object') return JSON.stringify(val);
  return String(val);
}

function SQLiteExplorerModal({
  file,
  onClose,
}: {
  file: SQLiteFile;
  onClose: () => void;
}) {
  const { message, modal } = App.useApp();
  const isAdmin = useIsAdmin();
  const isDesktop = Grid.useBreakpoint().md;
  const [selected, setSelected] = useState<SQLiteTable | null>(null);
  const [page, setPage] = useState(1);
  const [editingRow, setEditingRow] = useState<SQLiteRow | null>(null);
  const [insertOpen, setInsertOpen] = useState(false);
  const [rowForm] = Form.useForm();
  const [sqlText, setSqlText] = useState(
    "SELECT name, type FROM sqlite_master WHERE type IN ('table', 'view');",
  );
  const [queryResult, setQueryResult] = useState<SQLiteQueryResult | null>(
    null,
  );

  const tablesQuery = useQuery({
    queryKey: ['sqlite-tables', file.id],
    queryFn: ({ signal }) => sqliteTables(file.id, signal),
  });

  const activeTable = selected ?? tablesQuery.data?.list[0] ?? null;

  const rowsQuery = useQuery({
    queryKey: ['sqlite-rows', file.id, activeTable?.name, page],
    enabled: Boolean(activeTable),
    queryFn: ({ signal }) =>
      sqliteTableRows(file.id, activeTable!.name, page, 50, signal),
  });

  const columns = rowsQuery.data?.columns ?? [];

  const insertMutation = useMutation({
    mutationFn: (values: Record<string, unknown>) =>
      sqliteInsertRow(file.id, activeTable!.name, values),
    onSuccess: () => {
      setInsertOpen(false);
      rowForm.resetFields();
      void rowsQuery.refetch();
      void tablesQuery.refetch();
      void message.success(translate('ui.new_record'));
    },
  });

  const updateMutation = useMutation({
    mutationFn: (values: Record<string, unknown>) =>
      sqliteUpdateRow(file.id, activeTable!.name, editingRow!.key, values),
    onSuccess: () => {
      setEditingRow(null);
      rowForm.resetFields();
      void rowsQuery.refetch();
      void message.success(translate('ui.records_updated'));
    },
  });

  const runSQL = useMutation({
    mutationFn: (sql: string) => sqliteQuery(file.id, sql),
    onSuccess: (res) => {
      setQueryResult(res);
      void tablesQuery.refetch();
      if (activeTable) void rowsQuery.refetch();
    },
  });

  const openEdit = (row: SQLiteRow) => {
    setEditingRow(row);
    const initial: Record<string, string> = {};
    for (const col of columns) {
      const val = row.values[col.name];
      initial[col.name] = val === null || val === undefined ? '' : String(val);
    }
    rowForm.setFieldsValue(initial);
  };

  const openInsert = () => {
    setInsertOpen(true);
    rowForm.resetFields();
  };

  const tables = tablesQuery.data?.list ?? [];

  return (
    <Modal
      open
      centered
      width="min(1080px, calc(100vw - 24px))"
      title={translate('ui.sqlite_management', file.name)}
      footer={null}
      onCancel={onClose}
    >
      <Typography.Text
        code
        ellipsis
        style={{
          display: 'inline-block',
          maxWidth: '100%',
          marginBottom: 12,
        }}
      >
        {file.path}
      </Typography.Text>
      <Tabs
        items={[
          {
            key: 'data',
            label: translate('ui.data_browse'),
            children: (
              <Flex
                vertical={!isDesktop}
                gap={16}
                style={{ minHeight: isDesktop ? 460 : undefined }}
              >
                {isDesktop ? (
                  <div
                    style={{
                      width: 220,
                      flexShrink: 0,
                      borderRight: '1px solid var(--ez-border-light)',
                      paddingRight: 12,
                      maxHeight: 500,
                      overflowY: 'auto',
                    }}
                  >
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{ marginBottom: 8 }}
                    >
                      <Typography.Text strong>
                        {translate('ui.data_tables')}
                      </Typography.Text>
                      <Button
                        size="small"
                        type="text"
                        icon={<RotateCw size={13} />}
                        onClick={() => void tablesQuery.refetch()}
                      />
                    </Flex>
                    {tablesQuery.isPending ? (
                      <Skeleton active paragraph={{ rows: 5 }} />
                    ) : !tables.length ? (
                      <Empty
                        image={Empty.PRESENTED_IMAGE_SIMPLE}
                        description={translate('ui.data_sheet_not_available')}
                      />
                    ) : (
                      <Space
                        direction="vertical"
                        size={4}
                        style={{ width: '100%' }}
                      >
                        {tables.map((t) => {
                          const isActive = activeTable?.name === t.name;
                          return (
                            <Button
                              key={t.name}
                              type={isActive ? 'primary' : 'text'}
                              block
                              style={{
                                justifyContent: 'space-between',
                                textAlign: 'left',
                              }}
                              onClick={() => {
                                setSelected(t);
                                setPage(1);
                              }}
                            >
                              <span
                                style={{
                                  overflow: 'hidden',
                                  textOverflow: 'ellipsis',
                                }}
                              >
                                {t.name}
                              </span>
                              <Typography.Text
                                type={isActive ? undefined : 'secondary'}
                                style={{
                                  fontSize: 12,
                                  color: isActive ? '#fff' : undefined,
                                }}
                              >
                                {t.rowCount}
                              </Typography.Text>
                            </Button>
                          );
                        })}
                      </Space>
                    )}
                  </div>
                ) : (
                  <Flex gap={8} align="center">
                    <Select
                      style={{ flex: 1 }}
                      placeholder={translate('ui.select_data_sheet')}
                      value={activeTable?.name}
                      options={tables.map((t) => ({
                        value: t.name,
                        label: `${t.name} (${t.rowCount})`,
                      }))}
                      onChange={(val) => {
                        const found = tables.find((t) => t.name === val);
                        if (found) {
                          setSelected(found);
                          setPage(1);
                        }
                      }}
                    />
                    <Button
                      icon={<RotateCw size={14} />}
                      onClick={() => void tablesQuery.refetch()}
                    />
                  </Flex>
                )}
                <div style={{ flex: 1, minWidth: 0 }}>
                  {activeTable ? (
                    <Space
                      direction="vertical"
                      size="small"
                      style={{ width: '100%' }}
                    >
                      <Flex justify="space-between" align="center">
                        <Space>
                          <Typography.Text strong>
                            {activeTable.name}
                          </Typography.Text>
                          <Tag>{activeTable.type}</Tag>
                        </Space>
                        <Space>
                          {activeTable.type === 'table' && (
                            <Button
                              size="small"
                              type="primary"
                              icon={<Plus size={13} />}
                              onClick={openInsert}
                            >
                              {translate('ui.new_row')}
                            </Button>
                          )}
                          <Button
                            size="small"
                            onClick={() => void rowsQuery.refetch()}
                          >
                            {translate('ui.refresh_2')}
                          </Button>
                        </Space>
                      </Flex>
                      <Table
                        size="small"
                        loading={rowsQuery.isLoading}
                        scroll={{ x: 'max-content', y: 390 }}
                        dataSource={(rowsQuery.data?.rows ?? []).map(
                          (row, index) => ({
                            ...row,
                            displayKey: row.key || String(index),
                          }),
                        )}
                        rowKey="displayKey"
                        columns={[
                          ...columns.map((col) => ({
                            title: (
                              <Space size={4}>
                                <span>{col.name}</span>
                                {col.primaryKey && (
                                  <Tag color="gold" style={{ margin: 0 }}>
                                    PK
                                  </Tag>
                                )}
                              </Space>
                            ),
                            dataIndex: ['values', col.name],
                            ellipsis: true,
                            width: 150,
                            render: (v: unknown) => (
                              <Typography.Text
                                type={v === null ? 'secondary' : undefined}
                              >
                                {formatCell(v)}
                              </Typography.Text>
                            ),
                          })),
                          ...(activeTable.type === 'table'
                            ? [
                                {
                                  title: translate('ui.actions_2'),
                                  fixed: 'right' as const,
                                  width: 110,
                                  render: (_: unknown, row: SQLiteRow) => (
                                    <Space size={8}>
                                      <Button
                                        type="link"
                                        size="small"
                                        style={{ padding: 0 }}
                                        disabled={!row.key}
                                        onClick={() => openEdit(row)}
                                      >
                                        {translate('ui.edit_3')}
                                      </Button>
                                      <Button
                                        type="link"
                                        size="small"
                                        danger
                                        style={{ padding: 0 }}
                                        disabled={!row.key}
                                        onClick={() =>
                                          modal.confirm({
                                            title: translate(
                                              'ui.delete_the_line_record',
                                            ),
                                            okButtonProps: { danger: true },
                                            onOk: async () => {
                                              await sqliteDeleteRow(
                                                file.id,
                                                activeTable.name,
                                                row.key,
                                              );
                                              await rowsQuery.refetch();
                                              await tablesQuery.refetch();
                                              void message.success(
                                                translate('ui.record_deleted'),
                                              );
                                            },
                                          })
                                        }
                                      >
                                        {translate('ui.delete_3')}
                                      </Button>
                                    </Space>
                                  ),
                                },
                              ]
                            : []),
                        ]}
                        pagination={{
                          current: page,
                          pageSize: 50,
                          total: rowsQuery.data?.total ?? 0,
                          showSizeChanger: false,
                          onChange: setPage,
                        }}
                      />
                    </Space>
                  ) : (
                    <Empty
                      image={Empty.PRESENTED_IMAGE_SIMPLE}
                      description={translate('ui.select_the_left_data_table')}
                    />
                  )}
                </div>
              </Flex>
            ),
          },
          {
            key: 'schema',
            label: translate('ui.table_structure'),
            children: activeTable ? (
              <Space
                direction="vertical"
                size="middle"
                style={{ width: '100%' }}
              >
                <Table
                  size="small"
                  rowKey="name"
                  pagination={false}
                  dataSource={columns}
                  columns={[
                    { title: translate('ui.field_name'), dataIndex: 'name' },
                    {
                      title: translate('ui.type'),
                      dataIndex: 'type',
                      width: 140,
                    },
                    {
                      title: translate('ui.primary_key'),
                      dataIndex: 'primaryKey',
                      width: 80,
                      render: (v: boolean) =>
                        v ? <Tag color="gold">PK</Tag> : '—',
                    },
                    {
                      title: translate('ui.non_empty'),
                      dataIndex: 'notNull',
                      width: 80,
                      render: (v: boolean) =>
                        v ? translate('ui.yes') : translate('ui.no'),
                    },
                    {
                      title: translate('ui.default_value'),
                      dataIndex: 'defaultValue',
                      render: (v: string) => v || '—',
                    },
                  ]}
                />
                {activeTable.sql && (
                  <pre
                    style={{
                      margin: 0,
                      padding: 12,
                      borderRadius: 8,
                      background: 'var(--ez-bg-subtle)',
                      overflowX: 'auto',
                      fontSize: 12,
                    }}
                  >
                    {activeTable.sql}
                  </pre>
                )}
              </Space>
            ) : (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={translate('ui.select_the_data_sheet_first')}
              />
            ),
          },
          ...(isAdmin
            ? [
                {
                  key: 'sql',
                  label: translate('ui.sql_query'),
                  children: (
                    <Space
                      direction="vertical"
                      size="middle"
                      style={{ width: '100%' }}
                    >
                      <Input.TextArea
                        rows={5}
                        value={sqlText}
                        onChange={(e) => setSqlText(e.target.value)}
                        placeholder={translate('ui.enter_sqlite_sql_statement')}
                        style={{ fontFamily: 'monospace' }}
                      />
                      <Flex justify="space-between" align="center">
                        <Button
                          type="primary"
                          loading={runSQL.isPending}
                          onClick={() => runSQL.mutate(sqlText)}
                        >
                          {translate('ui.execute_sql')}
                        </Button>
                        {queryResult?.message && (
                          <Typography.Text type="secondary">
                            {queryResult.message}
                          </Typography.Text>
                        )}
                      </Flex>
                      {queryResult && queryResult.columns.length > 0 && (
                        <Table
                          size="small"
                          scroll={{ x: 'max-content', y: 320 }}
                          dataSource={queryResult.rows.map((r, i) => ({
                            ...r,
                            __key: i,
                          }))}
                          rowKey="__key"
                          columns={queryResult.columns.map((col) => ({
                            title: col,
                            dataIndex: col,
                            ellipsis: true,
                            width: 160,
                            render: (v: unknown) => formatCell(v),
                          }))}
                          pagination={{ pageSize: 50 }}
                        />
                      )}
                    </Space>
                  ),
                },
              ]
            : []),
        ]}
      />

      <Modal
        open={insertOpen || Boolean(editingRow)}
        centered
        width="min(560px, calc(100vw - 24px))"
        title={
          insertOpen
            ? translate('ui.add_rows', activeTable?.name)
            : translate('ui.edit_line', activeTable?.name)
        }
        onCancel={() => {
          setInsertOpen(false);
          setEditingRow(null);
        }}
        onOk={() => rowForm.submit()}
        confirmLoading={insertMutation.isPending || updateMutation.isPending}
      >
        <Form
          form={rowForm}
          layout="horizontal"
          labelCol={{ flex: isDesktop ? '140px' : '100px' }}
          wrapperCol={{ flex: 1 }}
          colon={false}
          onFinish={(values) => {
            if (insertOpen) {
              insertMutation.mutate(values);
              return;
            }
            if (!editingRow) return;
            const changed = Object.fromEntries(
              Object.entries(values).filter(
                ([name, value]) =>
                  value !== String(editingRow.values[name] ?? ''),
              ),
            );
            if (Object.keys(changed).length === 0) {
              setEditingRow(null);
              return;
            }
            updateMutation.mutate(changed);
          }}
        >
          {columns.map((col) => (
            <Form.Item
              key={col.name}
              name={col.name}
              label={`${col.name}${col.type ? ` (${col.type})` : ''}`}
            >
              <Input
                placeholder={col.defaultValue || translate('ui.leave_space')}
              />
            </Form.Item>
          ))}
        </Form>
      </Modal>
    </Modal>
  );
}

export default function SqlitePage() {
  const pluginActions = useResourceActions('databases');
  const navigate = useNavigate();
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const siteRoot = useNodeSiteRoot();
  const [keyword, setKeyword] = useState('');
  const [listPage, setListPage] = useState(1);
  const [listSize, setListSize] = useState(20);
  const [addOpen, setAddOpen] = useState(false);
  const [pickingFile, setPickingFile] = useState(false);
  const [explorer, setExplorer] = useState<SQLiteFile | null>(null);
  const [backupTarget, setBackupTarget] = useState<SQLiteFile | null>(null);
  const [form] = Form.useForm();

  const listQuery = useQuery({
    queryKey: ['sqlite-files', listPage, listSize, keyword],
    queryFn: ({ signal }) => sqliteFiles(listPage, listSize, keyword, signal),
  });

  const addMutation = useMutation({
    mutationFn: (values: { name?: string; path: string }) =>
      sqliteAddFile(values),
    onSuccess: () => {
      setAddOpen(false);
      form.resetFields();
      void client.invalidateQueries({ queryKey: ['sqlite-files'] });
      void message.success(translate('ui.sqlite_database_added'));
    },
  });

  const pickerInitialDir = () => {
    const current = String(form.getFieldValue('path') || '').trim();
    if (current.startsWith('/')) {
      const idx = current.lastIndexOf('/');
      return idx > 0 ? current.slice(0, idx) : '/';
    }
    return siteRoot;
  };

  const filteredFiles = listQuery.data?.list ?? [];
  const batch = useDatabaseBatchActions({
    rows: filteredFiles,
    serverPagination: {
      current: listPage,
      pageSize: listSize,
      total: listQuery.data?.total,
      onChange(next, size) {
        setListPage(size === listSize ? next : 1);
        setListSize(size);
      },
    },
    rowKey: (row) => row.id,
    describe: (row) => `${row.name}（${row.path}）`,
    deleteNotice: translate('ui.removes_the_records_from_the_panel_list_keeps'),
    operate: (row, action) =>
      action === 'backup'
        ? sqliteCreateBackup(row.id, true)
        : sqliteRemoveFile(row.id, true),
    onChanged: (action, completed) => {
      if (action === 'delete') {
        void removeCachedRows<SQLiteFile>(client, ['sqlite-files'], (row) =>
          completed.includes(row.id),
        );
        return;
      }
      void listQuery.refetch();
      void client.invalidateQueries({ queryKey: ['sqlite-backups'] });
    },
  });

  return (
    <div style={{ position: 'relative', minHeight: 500 }}>
      <Card style={{ marginBottom: SPACING.lg }}>
        <Flex justify="space-between" align="center" gap={SPACING.md} wrap>
          <Space wrap>
            <Button type="primary" onClick={() => setAddOpen(true)}>
              {translate('ui.add_database_file')}
            </Button>
          </Space>
          <Space wrap>
            <Input.Search
              allowClear
              placeholder={translate('ui.enter_a_database_name_or_path')}
              onSearch={(value) => {
                setKeyword(value);
                batch.reset();
              }}
              style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
            />
            <Tooltip title={translate('ui.refresh_2')}>
              <Button
                aria-label={translate('ui.refresh_2')}
                icon={<RotateCw size={16} strokeWidth={1.9} />}
                onClick={() => void listQuery.refetch()}
              />
            </Tooltip>
          </Space>
        </Flex>
      </Card>

      <Card>
        {listQuery.isLoadingError ? (
          <Alert
            type="error"
            showIcon
            message={
              listQuery.error?.message ||
              translate('ui.failed_to_read_sqlite_list')
            }
            action={
              <Button size="small" onClick={() => void listQuery.refetch()}>
                {translate('ui.retry')}
              </Button>
            }
          />
        ) : (
          <ContentSizedTable<SQLiteFile>
            rowKey="id"
            fillColumn="path"
            loading={listQuery.isLoading}
            dataSource={filteredFiles}
            rowSelection={batch.rowSelection}
            pagination={batch.pagination}
            footer={batch.footer}
            locale={{
              emptyText: (
                <Empty
                  image={Empty.PRESENTED_IMAGE_SIMPLE}
                  description={translate(
                    'ui.local_sqlite_database_file_has_not_been_added',
                  )}
                />
              ),
            }}
            columns={[
              {
                title: translate('ui.name'),
                dataIndex: 'name',
                minWidth: 164,
                width: 180,
                render: (v: string) => (
                  <Space>
                    <DatabaseIcon size={14} />
                    <Typography.Text strong>{v}</Typography.Text>
                  </Space>
                ),
              },
              {
                title: translate('ui.path'),
                dataIndex: 'path',
                minWidth: 240,
                ellipsis: true,
                render: (v: string) => (
                  <Tooltip title={v}>
                    <Typography.Link
                      onClick={() =>
                        navigate(
                          `/files?path=${encodeURIComponent(parentDir(v))}`,
                        )
                      }
                    >
                      {v}
                    </Typography.Link>
                  </Tooltip>
                ),
              },
              {
                title: translate('ui.backup_2'),
                dataIndex: 'backupCount',
                minWidth: 105,
                width: 120,
                render: (v: number | undefined, row) => (
                  <Button
                    type="link"
                    style={{ padding: 0 }}
                    onClick={() => setBackupTarget(row)}
                  >
                    {v && v > 0
                      ? translate('ui.backup', v)
                      : translate('ui.no_backup')}
                  </Button>
                ),
              },
              {
                title: translate('ui.status_3'),
                minWidth: 90,
                width: 90,
                render: (_, row) => (
                  <Badge
                    status={row.exists ? 'success' : 'error'}
                    text={
                      row.exists
                        ? translate('ui.normal')
                        : translate('ui.missing')
                    }
                  />
                ),
              },
              {
                title: translate('ui.size'),
                dataIndex: 'size',
                minWidth: 100,
                width: 105,
                render: (v: number, row) => (row.exists ? formatSize(v) : '—'),
              },
              {
                title: translate('ui.actions_2'),
                minWidth: 120,
                width: 130,
                render: (_, row) => (
                  <Space>
                    <Button
                      type="link"
                      style={{ padding: 0 }}
                      disabled={!row.exists}
                      onClick={() => setExplorer(row)}
                    >
                      {translate('ui.management_2')}
                    </Button>
                    <Button
                      type="link"
                      danger
                      style={{ padding: 0 }}
                      onClick={() =>
                        modal.confirm({
                          title: translate('ui.remove_2', row.name),
                          content: translate(
                            'ui.removes_only_the_records_from_the_panel_list',
                          ),
                          onOk: async () => {
                            await sqliteRemoveFile(row.id);
                            await removeCachedRows<SQLiteFile>(
                              client,
                              ['sqlite-files'],
                              (item) => item.id === row.id,
                            );
                            void message.success(
                              translate('ui.removed_from_the_list'),
                            );
                          },
                        })
                      }
                    >
                      {translate('ui.remove')}
                    </Button>
                    <ResourceActions
                      items={pluginActions(row.id, row.name, 'sqlite')}
                    />
                  </Space>
                ),
              },
            ]}
          />
        )}
      </Card>

      {explorer && (
        <SQLiteExplorerModal
          file={explorer}
          onClose={() => setExplorer(null)}
        />
      )}

      {backupTarget && (
        <LocalBackupsModal
          title={translate('ui.database_backup', backupTarget.name)}
          queryKey={['sqlite-backups', backupTarget.id]}
          allowCreate={backupTarget.exists}
          createDisabledReason={translate(
            'ui.the_database_file_is_missing_and_cannot_be',
          )}
          fetchList={(page, size, signal) =>
            sqliteBackups(backupTarget.id, page, size, signal)
          }
          onCreate={() => sqliteCreateBackup(backupTarget.id)}
          onDelete={(fileName) => sqliteDeleteBackup(backupTarget.id, fileName)}
          downloadUrl={(fileName) =>
            sqliteDownloadBackupUrl(backupTarget.id, fileName)
          }
          onChanged={(deleted) => {
            if (!deleted) {
              void listQuery.refetch();
              return;
            }
            client.setQueriesData<typeof listQuery.data>(
              { queryKey: ['sqlite-files'] },
              (data) =>
                data && {
                  ...data,
                  list: data.list.map((row) =>
                    row.id === backupTarget.id
                      ? {
                          ...row,
                          backupCount: Math.max(
                            0,
                            (row.backupCount ?? 0) - deleted,
                          ),
                        }
                      : row,
                  ),
                },
            );
          }}
          onClose={() => setBackupTarget(null)}
        />
      )}

      <Modal
        open={addOpen}
        centered
        title={translate('ui.add_sqlite_database')}
        cancelText={translate('ui.cancel_2')}
        okText={translate('ui.confirm_2')}
        onCancel={() => setAddOpen(false)}
        onOk={() => form.submit()}
        confirmLoading={addMutation.isPending}
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          colon={false}
          onFinish={(v) => addMutation.mutate(v)}
        >
          <Form.Item
            name="path"
            label={translate('ui.path')}
            rules={[
              {
                required: true,
                message: translate(
                  'ui.please_select_or_enter_a_local_sqlite_file',
                ),
              },
            ]}
            extra={translate(
              'ui.only_sqlite_3_database_files_except_protected_system',
            )}
          >
            <Input
              placeholder={translate(
                'ui.please_select_or_enter_a_local_sqlite_file',
              )}
              addonAfter={
                <Button
                  type="text"
                  size="small"
                  aria-label={translate('ui.select_file')}
                  icon={<FolderOpenOutlined />}
                  onClick={() => setPickingFile(true)}
                />
              }
            />
          </Form.Item>
          <Form.Item name="name" label={translate('ui.name')}>
            <Input
              placeholder={translate('ui.leave_empty_default_file_name')}
            />
          </Form.Item>
        </Form>
      </Modal>

      {pickingFile && (
        <FilePicker
          title={translate('ui.select_sqlite_database_file')}
          initialPath={pickerInitialDir()}
          onSelect={(selectedPath) => {
            form.setFieldValue('path', selectedPath);
            setPickingFile(false);
          }}
          onClose={() => setPickingFile(false)}
        />
      )}
    </div>
  );
}
