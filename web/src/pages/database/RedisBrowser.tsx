import { t as translate } from '../../i18n';
import { useState } from 'react';
import { createPortal } from 'react-dom';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Tabs,
  Tooltip,
  Typography,
  Grid,
} from 'antd';
import { RotateCw } from 'lucide-react';
import {
  useInfiniteQuery,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import { request } from '../../api/client';
import TaskDrawer from '../../components/TaskDrawer';
import { LAYOUT } from '../../styles/tokens';
type RedisKey = {
  name: string;
  value: string;
  type: string;
  length: number | null;
  ttl: number;
};
export default function RedisBrowser({
  prefix,
  toolbar,
  editing,
  onEdit,
}: {
  prefix: string;
  toolbar: HTMLDivElement | null;
  editing: string | null;
  onEdit: (key: string | null) => void;
}) {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const { modal } = App.useApp();
  const client = useQueryClient();
  const [database, setDatabase] = useState(0);
  const [pattern, setPattern] = useState('*');
  const [task, setTask] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [batchAction, setBatchAction] = useState('delete');
  const [selected, setSelected] = useState<React.Key[]>([]);
  const dbs = useQuery({
    queryKey: ['nosql-databases', 'redis', prefix],
    queryFn: () =>
      request<{ list: { index: number; keys: number }[] }>(
        `${prefix}/databases`,
      ),
  });
  const keyQuery = ['redis-keys', prefix, database, pattern] as const;
  const keys = useInfiniteQuery({
    queryKey: keyQuery,
    initialPageParam: '0',
    queryFn: ({ pageParam }) =>
      request<{ nextCursor: string; list: RedisKey[] }>(`${prefix}/key-list`, {
        params: { database, pattern, cursor: pageParam },
      }),
    getNextPageParam: (last) =>
      last.nextCursor === '0' ? undefined : last.nextCursor,
    refetchOnWindowFocus: false,
  });
  const rows = [
    ...new Map(
      keys.data?.pages.flatMap((part) =>
        part.list.map((row) => [row.name, row] as const),
      ),
    ).values(),
  ];
  const refresh = () => {
    void client.resetQueries({ queryKey: keyQuery, exact: true });
    void client.invalidateQueries({ queryKey: ['nosql-databases', 'redis'] });
    setSelected([]);
  };
  const remove = (names: string[]) =>
    modal.confirm({
      title: translate('ui.delete_a_key', names.length),
      content: translate('ui.this_deletion_cannot_be_undone_2'),
      okButtonProps: { danger: true },
      onOk: async () => {
        setBusy(true);
        try {
          const result = await request<{ taskId: string }>(
            `${prefix}/key-list`,
            {
              method: 'DELETE',
              params: { database },
              data: { keys: names },
            },
          );
          setTask(result.taskId);
          setSelected([]);
        } finally {
          setBusy(false);
        }
      },
    });
  const list = (
    <>
      {keys.error && <Alert type="error" message={keys.error.message} />}
      <ContentSizedTable<RedisKey>
        fillColumn="value"
        growColumns={['name']}
        rowKey="name"
        loading={keys.isPending}
        dataSource={rows}
        rowSelection={{ selectedRowKeys: selected, onChange: setSelected }}
        pagination={false}
        footer={() => {
          const count = rows.filter((row) =>
            selected.includes(row.name),
          ).length;
          return (
            <Flex align="center" gap={16} wrap>
              <Checkbox
                checked={rows.length > 0 && count === rows.length}
                indeterminate={count > 0 && count < rows.length}
                disabled={!rows.length || busy}
                onChange={(event) =>
                  setSelected(
                    event.target.checked ? rows.map((row) => row.name) : [],
                  )
                }
              >
                {translate('ui.select_all')}
              </Checkbox>
              <Select
                aria-label={translate('ui.batch_operations_type')}
                style={{ width: 144 }}
                value={batchAction}
                onChange={setBatchAction}
                options={[
                  { value: 'delete', label: translate('ui.delete_key') },
                ]}
              />
              <Button
                disabled={!selected.length || busy}
                onClick={() => remove(selected.map(String))}
              >
                {translate('ui.batch_operations_selected')}
                {selected.length}
                {translate('ui.item_4')}
              </Button>
              <Typography.Text type="secondary">
                {translate('ui.loaded')}
                {rows.length}
                {translate('ui.article')}
              </Typography.Text>
              {keys.hasNextPage && (
                <Button
                  loading={keys.isFetchingNextPage}
                  onClick={() => void keys.fetchNextPage()}
                >
                  {translate('ui.keep_scanning')}
                </Button>
              )}
            </Flex>
          );
        }}
        columns={[
          {
            title: translate('ui.keys'),
            dataIndex: 'name',
            width: 260,
            ellipsis: true,
          },
          {
            title: translate('ui.value_2'),
            dataIndex: 'value',
            width: 340,
            ellipsis: true,
            render: (value: string) => <Tooltip title={value}>{value}</Tooltip>,
          },
          { title: translate('ui.data_type'), dataIndex: 'type', width: 130 },
          {
            title: translate('ui.data_length'),
            dataIndex: 'length',
            width: 120,
            render: (value: number | null) => value ?? '—',
          },
          {
            title: translate('ui.valid_period'),
            dataIndex: 'ttl',
            width: 210,
            render: (seconds: number) =>
              seconds === -1
                ? translate('ui.permanent')
                : seconds < 0
                  ? translate('ui.expired_2')
                  : translate(
                      'ui.d_h_m_s',
                      Math.floor(seconds / 86400),
                      Math.floor((seconds % 86400) / 3600),
                      Math.floor((seconds % 3600) / 60),
                      seconds % 60,
                    ),
          },
          {
            title: translate('ui.actions_2'),
            fixed: fixedActions,
            width: 130,
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  style={{ padding: 0 }}
                  onClick={() => onEdit(row.name)}
                >
                  {translate('ui.edit_3')}
                </Button>
                <Button
                  type="link"
                  danger
                  style={{ padding: 0 }}
                  onClick={() => remove([row.name])}
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
    </>
  );
  return (
    <>
      {toolbar &&
        createPortal(
          <Space>
            <Input.Search
              key={database}
              allowClear
              placeholder={translate('ui.please_enter_a_key_name')}
              style={{ width: LAYOUT.databaseSelectWidth }}
              onSearch={(value) => {
                setPattern(value || '*');
                setSelected([]);
              }}
            />
            <Button
              aria-label={translate('ui.refresh_list_of_keys')}
              title={translate('ui.refresh_2')}
              icon={<RotateCw size={16} strokeWidth={1.9} />}
              onClick={refresh}
            />
          </Space>,
          toolbar,
        )}
      {dbs.error && <Alert type="error" message={dbs.error.message} />}
      <Tabs
        type="card"
        activeKey={String(database)}
        onChange={(value) => {
          setDatabase(Number(value));
          setPattern('*');
          setSelected([]);
        }}
        items={(dbs.data?.list ?? [{ index: 0, keys: 0 }]).map((db) => ({
          key: String(db.index),
          label: `DB${db.index}【${db.keys}】`,
          children: list,
        }))}
      />
      <TaskDrawer
        taskId={task ?? null}
        title={translate('ui.redis_delete')}
        open={!!task}
        onClose={() => setTask(undefined)}
        onSettled={async (finished) => {
          const removed = new Set(
            finished.batch?.results
              .filter((row) => row.code === 0)
              .map((row) => row.target),
          );
          if (!removed.size) return;
          const filters = { queryKey: ['redis-keys', prefix, database] };
          await client.cancelQueries(filters);
          client.setQueriesData<typeof keys.data>(
            filters,
            (data) =>
              data && {
                ...data,
                pages: data.pages.map((part) => ({
                  ...part,
                  list: part.list.filter((row) => !removed.has(row.name)),
                })),
              },
          );
          setSelected((values) =>
            values.filter((key) => !removed.has(String(key))),
          );
          if (editing && removed.has(editing)) onEdit(null);
          void client.invalidateQueries({ ...filters, refetchType: 'none' });
          void client.invalidateQueries({
            queryKey: ['nosql-databases', 'redis', prefix],
            refetchType: 'none',
          });
        }}
      />
      {editing !== null && (
        <RedisEditor
          key={`${database}:${editing}`}
          prefix={prefix}
          database={database}
          name={editing}
          onClose={() => onEdit(null)}
          onSaved={refresh}
        />
      )}
    </>
  );
}
function RedisEditor({
  prefix,
  database,
  name,
  onClose,
  onSaved,
}: {
  prefix: string;
  database: number;
  name: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [form] = Form.useForm();
  const [busy, setBusy] = useState(false);
  const value = useQuery({
    queryKey: ['redis-value', prefix, database, name],
    queryFn: () =>
      request<{ type: string; value: unknown; ttl: number; notice?: string }>(
        `${prefix}/value`,
        { params: { database, key: name } },
      ),
    enabled: !!name,
  });
  const editable = !name || value.data?.type === 'string';
  return (
    <Modal
      open
      title={name ? translate('ui.edit_key') : translate('ui.add_key')}
      width={LAYOUT.databaseModalWidth}
      onCancel={onClose}
      confirmLoading={busy}
      okButtonProps={{
        disabled: !editable || (!!name && (!value.data || value.isError)),
      }}
      onOk={() => form.submit()}
    >
      {value.error && <Alert type="error" message={value.error.message} />}
      {name && value.isPending ? (
        <div>{translate('ui.reading_key_values')}</div>
      ) : editable ? (
        <Form
          key={value.dataUpdatedAt}
          form={form}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          colon={false}
          initialValues={{
            key: name,
            value: value.data?.value ?? '',
            ttl: Math.max(0, value.data?.ttl ?? 0),
          }}
          onFinish={async (fields) => {
            setBusy(true);
            try {
              await request(`${prefix}/value`, {
                method: 'PUT',
                params: { database },
                data: fields,
              });
              onSaved();
              onClose();
            } finally {
              setBusy(false);
            }
          }}
        >
          <Form.Item
            name="key"
            label={translate('ui.keys')}
            rules={[{ required: true }]}
          >
            <Input disabled={!!name} />
          </Form.Item>
          <Form.Item name="value" label={translate('ui.value_2')}>
            <Input.TextArea rows={8} />
          </Form.Item>
          <Form.Item
            name="ttl"
            label={translate('ui.valid_period')}
            extra={translate('ui.unit_seconds_0_means_permanent')}
          >
            <InputNumber min={0} precision={0} />
          </Form.Item>
        </Form>
      ) : (
        <>
          <Alert
            type="info"
            message={translate('ui.this_type_is_read_only_in_the_panel')}
          />
          <pre
            style={{ maxHeight: 400, overflow: 'auto', whiteSpace: 'pre-wrap' }}
          >
            {JSON.stringify(value.data, null, 2)}
          </pre>
        </>
      )}
    </Modal>
  );
}
