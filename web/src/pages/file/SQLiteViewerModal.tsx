import { useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Empty,
  Input,
  Modal,
  Space,
  Spin,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { Database, Eye, RefreshCw, Search, Table2 } from 'lucide-react';
import { useQuery } from '@tanstack/react-query';
import {
  getSQLiteRows,
  getSQLiteTables,
  type FileEntry,
  type SQLiteColumnInfo,
} from '../../api/file';
import { bi } from '../../i18n';
import { formatSize } from '../../utils/format';
import { LAYOUT, MONO_FONT } from '../../styles/tokens';

type Props = {
  entry: FileEntry;
  onClose: () => void;
};

export default function SQLiteViewerModal({ entry, onClose }: Props) {
  const { token } = theme.useToken();
  const [tableFilter, setTableFilter] = useState('');
  const [selectedTable, setSelectedTable] = useState<string>('');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(50);
  const [keywordInput, setKeywordInput] = useState('');
  const [keyword, setKeyword] = useState('');
  const [activeTab, setActiveTab] = useState<'data' | 'schema'>('data');

  const tablesQuery = useQuery({
    queryKey: ['file-sqlite-tables', entry.path],
    queryFn: ({ signal }) => getSQLiteTables(entry.path, signal),
    retry: false,
  });

  const tables = useMemo(
    () => tablesQuery.data?.tables ?? [],
    [tablesQuery.data?.tables],
  );
  const filteredTables = useMemo(() => {
    const q = tableFilter.trim().toLowerCase();
    if (!q) return tables;
    return tables.filter((item) => item.name.toLowerCase().includes(q));
  }, [tables, tableFilter]);

  const activeTable = useMemo(() => {
    if (selectedTable && tables.some((t) => t.name === selectedTable)) {
      return selectedTable;
    }
    return tables[0]?.name ?? '';
  }, [selectedTable, tables]);

  const rowsQuery = useQuery({
    enabled: Boolean(activeTable),
    queryKey: [
      'file-sqlite-rows',
      entry.path,
      activeTable,
      page,
      pageSize,
      keyword,
    ],
    queryFn: ({ signal }) =>
      getSQLiteRows(
        {
          path: entry.path,
          table: activeTable,
          page,
          page_size: pageSize,
          keyword: keyword || undefined,
        },
        signal,
      ),
    retry: false,
  });

  const dataColumns = useMemo<ColumnsType<Record<string, unknown>>>(() => {
    const cols = rowsQuery.data?.columns ?? [];
    return cols.map((col) => ({
      title: (
        <Space size={4}>
          <span>{col.name}</span>
          {col.pk > 0 && (
            <Tag color="gold" style={{ marginInlineEnd: 0, fontSize: 11 }}>
              PK
            </Tag>
          )}
        </Space>
      ),
      dataIndex: col.name,
      key: col.name,
      width: 160,
      ellipsis: true,
      render: (value: unknown) => {
        if (value === null || value === undefined) {
          return (
            <Typography.Text
              type="secondary"
              italic
              style={{ fontSize: 12, fontFamily: MONO_FONT }}
            >
              NULL
            </Typography.Text>
          );
        }
        const text = typeof value === 'string' ? value : JSON.stringify(value);
        if (text.length > 80) {
          return (
            <Tooltip
              title={
                <div
                  style={{
                    maxHeight: 280,
                    overflow: 'auto',
                    whiteSpace: 'pre-wrap',
                    wordBreak: 'break-all',
                    fontFamily: MONO_FONT,
                    fontSize: 12,
                  }}
                >
                  {text}
                </div>
              }
            >
              <span style={{ fontFamily: MONO_FONT, fontSize: 12 }}>
                {text}
              </span>
            </Tooltip>
          );
        }
        return (
          <span style={{ fontFamily: MONO_FONT, fontSize: 12 }}>{text}</span>
        );
      },
    }));
  }, [rowsQuery.data?.columns]);

  const schemaColumns: ColumnsType<SQLiteColumnInfo> = [
    { title: '#', dataIndex: 'cid', width: 56 },
    {
      title: bi('字段名', 'Column'),
      dataIndex: 'name',
      width: 180,
      render: (name: string) => (
        <span style={{ fontFamily: MONO_FONT, fontWeight: 500 }}>{name}</span>
      ),
    },
    {
      title: bi('类型', 'Type'),
      dataIndex: 'type',
      width: 140,
      render: (t: string) => (
        <Tag style={{ fontFamily: MONO_FONT }}>{t || 'ANY'}</Tag>
      ),
    },
    {
      title: bi('非空', 'Not Null'),
      dataIndex: 'notNull',
      width: 80,
      render: (v: boolean) => (v ? bi('是', 'Yes') : bi('否', 'No')),
    },
    {
      title: bi('主键', 'Primary Key'),
      dataIndex: 'pk',
      width: 80,
      render: (v: number) => (v > 0 ? <Tag color="gold">PK</Tag> : '-'),
    },
    {
      title: bi('默认值', 'Default'),
      dataIndex: 'defaultValue',
      render: (v: string | null) =>
        v === null ? (
          <Typography.Text type="secondary" italic>
            NULL
          </Typography.Text>
        ) : (
          <span style={{ fontFamily: MONO_FONT }}>{v}</span>
        ),
    },
  ];

  const dataSource = rowsQuery.data?.rows ?? [];

  function selectTable(name: string) {
    setSelectedTable(name);
    setPage(1);
    setKeyword('');
    setKeywordInput('');
  }

  return (
    <Modal
      open
      onCancel={onClose}
      footer={null}
      width={LAYOUT.fileDialogWidth}
      style={{ top: LAYOUT.fileDialogTop, paddingBottom: 0 }}
      destroyOnHidden
      styles={{
        content: {
          height: LAYOUT.fileDialogHeight,
          display: 'flex',
          flexDirection: 'column',
        },
        body: {
          flex: 1,
          minHeight: 0,
          display: 'flex',
          flexDirection: 'column',
          paddingTop: 12,
          overflow: 'hidden',
        },
      }}
      title={
        <Space size={8} wrap>
          <Database size={16} style={{ color: token.colorPrimary }} />
          <span>{entry.name}</span>
          {tablesQuery.data && (
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              ({formatSize(tablesQuery.data.size)})
            </Typography.Text>
          )}
          <Tag
            color="blue"
            icon={<Eye size={12} style={{ verticalAlign: -2 }} />}
          >
            {bi('只读浏览', 'Read-only')}
          </Tag>
        </Space>
      }
    >
      <Typography.Text
        type="secondary"
        ellipsis={{ tooltip: entry.path }}
        style={{
          display: 'block',
          marginBottom: 12,
          fontSize: 12,
          fontFamily: MONO_FONT,
        }}
      >
        {entry.path}
        {bi(
          '（仅支持查看表结构与数据，不支持修改）',
          ' (Read-only: view schema and data only, editing is not supported)',
        )}
      </Typography.Text>

      {tablesQuery.isError ? (
        <Alert
          type="error"
          showIcon
          message={bi(
            '无法打开 SQLite 数据库',
            'Unable to open SQLite database',
          )}
          description={
            tablesQuery.error instanceof Error
              ? tablesQuery.error.message
              : bi(
                  '请确认该文件为有效的 SQLite 3 数据库文件',
                  'Please verify that this is a valid SQLite 3 database file',
                )
          }
        />
      ) : tablesQuery.isLoading ? (
        <div
          style={{
            flex: 1,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
          }}
        >
          <Spin tip={bi('正在读取数据表...', 'Loading tables...')} />
        </div>
      ) : tables.length === 0 ? (
        <div
          style={{
            flex: 1,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
          }}
        >
          <Empty
            description={bi(
              '该数据库中没有用户数据表或视图',
              'No user tables or views found in this database',
            )}
          />
        </div>
      ) : (
        <div
          style={{
            flex: 1,
            minHeight: 0,
            display: 'flex',
            gap: 16,
            overflow: 'hidden',
          }}
        >
          {/* 左侧数据表列表 */}
          <div
            style={{
              width: 248,
              flexShrink: 0,
              display: 'flex',
              flexDirection: 'column',
              border: `1px solid ${token.colorBorderSecondary}`,
              borderRadius: token.borderRadiusLG,
              overflow: 'hidden',
              background: token.colorFillAlter,
            }}
          >
            <div
              style={{
                padding: 8,
                borderBottom: `1px solid ${token.colorBorderSecondary}`,
              }}
            >
              <Input
                size="small"
                allowClear
                prefix={<Search size={13} />}
                placeholder={bi(
                  `筛选表名 (${tables.length})`,
                  `Filter tables (${tables.length})`,
                )}
                value={tableFilter}
                onChange={(e) => setTableFilter(e.target.value)}
              />
            </div>
            <div style={{ flex: 1, overflowY: 'auto', padding: 6 }}>
              {filteredTables.length === 0 ? (
                <Empty
                  image={Empty.PRESENTED_IMAGE_SIMPLE}
                  description={bi('无匹配的表', 'No matching tables')}
                />
              ) : (
                filteredTables.map((item) => {
                  const active = item.name === activeTable;
                  return (
                    <div
                      key={item.name}
                      onClick={() => selectTable(item.name)}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 8,
                        padding: '7px 10px',
                        marginBottom: 2,
                        borderRadius: token.borderRadius,
                        cursor: 'pointer',
                        background: active
                          ? token.colorPrimaryBg
                          : 'transparent',
                        color: active ? token.colorPrimary : token.colorText,
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      <Space size={6} style={{ minWidth: 0, flex: 1 }}>
                        <Table2 size={14} style={{ flexShrink: 0 }} />
                        <Typography.Text
                          ellipsis={{ tooltip: item.name }}
                          style={{
                            color: 'inherit',
                            fontFamily: MONO_FONT,
                            fontSize: 12,
                          }}
                        >
                          {item.name}
                        </Typography.Text>
                      </Space>
                      <Tag
                        style={{
                          marginInlineEnd: 0,
                          fontSize: 11,
                          flexShrink: 0,
                        }}
                      >
                        {item.type === 'view'
                          ? 'VIEW'
                          : item.rowCount >= 0
                            ? item.rowCount
                            : '-'}
                      </Tag>
                    </div>
                  );
                })
              )}
            </div>
          </div>

          {/* 右侧数据 / 结构视图 */}
          <div
            style={{
              flex: 1,
              minWidth: 0,
              display: 'flex',
              flexDirection: 'column',
            }}
          >
            <Tabs
              activeKey={activeTab}
              onChange={(key) => setActiveTab(key as 'data' | 'schema')}
              size="small"
              tabBarExtraContent={
                <Space size={8}>
                  {activeTab === 'data' && (
                    <Input.Search
                      size="small"
                      allowClear
                      style={{ width: 220 }}
                      placeholder={bi(
                        '搜索当前表字段内容',
                        'Search current table values',
                      )}
                      value={keywordInput}
                      onChange={(e) => {
                        setKeywordInput(e.target.value);
                        if (!e.target.value) {
                          setKeyword('');
                          setPage(1);
                        }
                      }}
                      onSearch={(val) => {
                        setKeyword(val.trim());
                        setPage(1);
                      }}
                    />
                  )}
                  <Button
                    size="small"
                    icon={<RefreshCw size={13} />}
                    loading={rowsQuery.isFetching}
                    onClick={() => {
                      void tablesQuery.refetch();
                      void rowsQuery.refetch();
                    }}
                  >
                    {bi('刷新', 'Refresh')}
                  </Button>
                </Space>
              }
              items={[
                {
                  key: 'data',
                  label: `${bi('数据浏览', 'Data')}${rowsQuery.data ? ` (${rowsQuery.data.total})` : ''}`,
                  children: rowsQuery.isError ? (
                    <Alert
                      type="error"
                      showIcon
                      message={bi(
                        '读取表数据失败',
                        'Failed to load table data',
                      )}
                      description={
                        rowsQuery.error instanceof Error
                          ? rowsQuery.error.message
                          : ''
                      }
                    />
                  ) : (
                    <Table
                      size="small"
                      rowKey={(_, index) =>
                        `${(page - 1) * pageSize + (index ?? 0)}`
                      }
                      bordered
                      loading={rowsQuery.isLoading || rowsQuery.isFetching}
                      columns={dataColumns}
                      dataSource={dataSource}
                      scroll={{ x: 'max-content', y: 'calc(86dvh - 300px)' }}
                      pagination={{
                        current: page,
                        pageSize,
                        total: rowsQuery.data?.total ?? 0,
                        showSizeChanger: true,
                        pageSizeOptions: ['20', '50', '100', '200'],
                        showTotal: (total) =>
                          bi(`共 ${total} 条记录`, `${total} records`),
                        onChange: (nextPage, nextSize) => {
                          setPage(nextPage);
                          setPageSize(nextSize);
                        },
                      }}
                    />
                  ),
                },
                {
                  key: 'schema',
                  label: bi('表结构 / DDL', 'Schema / DDL'),
                  children: rowsQuery.isError ? (
                    <Alert
                      type="error"
                      showIcon
                      message={bi(
                        '读取表结构失败',
                        'Failed to load table schema',
                      )}
                      description={
                        rowsQuery.error instanceof Error
                          ? rowsQuery.error.message
                          : ''
                      }
                    />
                  ) : (
                    <div
                      style={{
                        overflowY: 'auto',
                        height: 'calc(86dvh - 230px)',
                      }}
                    >
                      <Table<SQLiteColumnInfo>
                        size="small"
                        rowKey="cid"
                        bordered
                        pagination={false}
                        loading={rowsQuery.isLoading || rowsQuery.isFetching}
                        columns={schemaColumns}
                        dataSource={rowsQuery.data?.columns ?? []}
                        style={{ marginBottom: 12 }}
                      />
                      {rowsQuery.data?.ddl && (
                        <div>
                          <Typography.Text
                            type="secondary"
                            style={{
                              display: 'block',
                              marginBottom: 6,
                              fontSize: 12,
                            }}
                          >
                            {bi('建表语句 (DDL)', 'Create Statement (DDL)')}
                          </Typography.Text>
                          <pre
                            style={{
                              margin: 0,
                              padding: 12,
                              borderRadius: token.borderRadius,
                              background: token.colorFillAlter,
                              border: `1px solid ${token.colorBorderSecondary}`,
                              fontFamily: MONO_FONT,
                              fontSize: 12,
                              whiteSpace: 'pre-wrap',
                              wordBreak: 'break-all',
                            }}
                          >
                            {rowsQuery.data.ddl}
                          </pre>
                        </div>
                      )}
                    </div>
                  ),
                },
              ]}
            />
          </div>
        </div>
      )}
    </Modal>
  );
}
