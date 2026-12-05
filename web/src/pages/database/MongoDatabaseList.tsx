import { t as translate } from '../../i18n';
import { confirmations } from '../../i18n';
import { useDatabaseRowSelection } from './useDatabaseRowSelection';
import { useState } from 'react';
import ResourceActions, {
  useResourceActions,
} from '../../plugins/ResourceActions';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Tooltip,
  Typography,
  Grid,
} from 'antd';
import { Eye, EyeOff } from 'lucide-react';
import ContentSizedTable from '../../components/ContentSizedTable';
import { request } from '../../api/client';
import InlineRemark from '../../components/InlineRemark';
import BackupsModal from '../../components/BackupsModal';
import TaskDrawer from '../../components/TaskDrawer';
import { LAYOUT } from '../../styles/tokens';
import DatabaseSelectAll from './DatabaseSelectAll';

export type MongoDatabase = {
  name: string;
  size: number;
  system: boolean;
  createdAt?: string;
  users: string[];
  username: string;
  hasPassword: boolean;
  remark: string;
  backupCount: number;
  userNotice?: string;
  _connectionId?: string;
  _prefix?: string;
  _location?: string;
};
type Action = 'password' | 'backup' | 'delete';
export default function MongoDatabaseList({
  prefix,
  connectionId,
  locationLabel,
  rows,
  loading,
  page,
  size,
  total,
  onPageChange,
  onRemoved,
  onData,
  onDelete,
  onChanged,
}: {
  prefix: string;
  connectionId: string;
  locationLabel?: string;
  rows: MongoDatabase[];
  loading: boolean;
  page: number;
  size: number;
  total?: number;
  onPageChange: (page: number, size: number) => void;
  onRemoved: (id: string, names: string[]) => Promise<void>;
  onData: (name: string, connectionId?: string) => void;
  onDelete: (name: string, connectionId?: string) => void;
  onChanged: () => void;
}) {
  const pluginActions = useResourceActions('databases');
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const { message, modal } = App.useApp();
  const [action, setAction] = useState<Action>('password');
  const [operation, setOperation] = useState<{
    action: Action | 'createAccount';
    names: string[];
    targetPrefix: string;
  }>();
  const [verify, setVerify] = useState(false),
    [confirmation, setConfirmation] = useState('');
  const [busy, setBusy] = useState(false);
  const [backup, setBackup] = useState<{
    name: string;
    connectionId: string;
  }>();
  const [passwordRevision, setPasswordRevision] = useState(0);
  const [task, setTask] = useState<{ id: string; title: string }>();
  const [form] = Form.useForm();
  const rowKey = (row: MongoDatabase) =>
    (row._connectionId || connectionId) + ':' + row.name;
  const { selected, selectedRows, setSelected } = useDatabaseRowSelection(
    rows,
    rowKey,
  );
  async function submit(
    selectedAction: Action,
    databases: string[],
    values: Record<string, string> = {},
    targetPrefix?: string,
  ) {
    setBusy(true);
    try {
      const result = await request<{ taskId: string }>(
        `${targetPrefix || prefix}/batch`,
        {
          method: 'POST',
          data: { action: selectedAction, databases, ...values },
        },
      );
      setTask({
        id: result.taskId,
        title:
          selectedAction === 'password'
            ? translate('ui.modify_mongodb_password')
            : selectedAction === 'backup'
              ? translate('ui.backup_mongodb_database')
              : translate('ui.delete_mongodb_database'),
      });
      setOperation(undefined);
      setVerify(false);
      setSelected([]);
    } finally {
      setBusy(false);
    }
  }
  function open(
    selectedAction: Action | 'createAccount',
    databases: MongoDatabase[],
  ) {
    if (databases.length > 100) {
      message.info(translate('ui.select_up_to_100_databases_per_operation'));
      return;
    }
    const resolvedPrefix = databases[0]?._prefix || prefix;
    if (databases.some((row) => (row._prefix || prefix) !== resolvedPrefix)) {
      message.warning(
        translate('ui.batch_operation_only_supports_the_database_under_the'),
      );
      return;
    }
    const names = databases.map((row) => row.name);
    form.resetFields();
    setConfirmation('');
    setVerify(false);
    if (selectedAction === 'backup') {
      modal.confirm({
        title: translate(
          'ui.back_up_the_selected_databases_2',
          databases.length,
        ),
        content: translate(
          'ui.creates_a_local_bson_compression_archive_using_mongodump',
        ),
        onOk: () => submit('backup', names, {}, resolvedPrefix),
      });
    } else {
      setOperation({
        action: selectedAction,
        names,
        targetPrefix: resolvedPrefix,
      });
      if (databases.length === 1)
        form.setFieldValue(
          'username',
          selectedAction === 'createAccount'
            ? databases[0].name
            : databases[0].username,
        );
    }
  }
  const passwordRow =
    operation?.names.length === 1
      ? rows.find(
          (row) =>
            row.name === operation.names[0] &&
            (row._prefix || prefix) === operation.targetPrefix,
        )
      : undefined;
  return (
    <>
      <ContentSizedTable<MongoDatabase>
        fillColumn="name"
        growColumns={['username', 'remark']}
        rowKey={rowKey}
        loading={loading}
        dataSource={rows}
        rowSelection={{
          selectedRowKeys: selected,
          onChange: setSelected,
          preserveSelectedRowKeys: true,
        }}
        pagination={{
          current: page,
          total,
          pageSize: size,
          showSizeChanger: true,
          pageSizeOptions: [10, 20, 50, 100],
          showTotal: (total) => translate('ui.entries', total),
          onChange: onPageChange,
        }}
        footer={() => (
          <Flex align="center" gap={16} wrap>
            <DatabaseSelectAll
              pageKeys={rows.map(rowKey)}
              selected={selected}
              onChange={setSelected}
              disabled={busy}
            />
            <Select
              aria-label={translate('ui.batch_operations_type')}
              style={{ width: 144 }}
              value={action}
              onChange={setAction}
              options={[
                { value: 'password', label: translate('ui.change_password') },
                { value: 'backup', label: translate('ui.backup_database') },
                { value: 'delete', label: translate('ui.delete_database') },
              ]}
            />
            <Button
              disabled={!selectedRows.length || busy}
              onClick={() => open(action, selectedRows)}
            >
              {translate('ui.batch_operations_selected')}
              {selectedRows.length}
              {translate('ui.item_4')}
            </Button>
          </Flex>
        )}
        columns={[
          {
            title: translate('ui.database_name'),
            dataIndex: 'name',
            minWidth: 160,
            render: (name: string, row) => (
              <Button
                type="link"
                onClick={() => onData(name, row._connectionId || connectionId)}
              >
                {name}
              </Button>
            ),
          },
          {
            title: translate('ui.username'),
            key: 'username',
            minWidth: 136,
            render: (_, row) => (
              <Tooltip title={row.userNotice}>
                {row.userNotice
                  ? translate('ui.unable_to_read')
                  : row.username ||
                    row.users.join('、') ||
                    translate('ui.no_home_library_users')}
              </Tooltip>
            ),
          },
          {
            title: translate('ui.password'),
            minWidth: 120,
            render: (_, row) => (
              <MongoPassword
                key={`${row._connectionId || connectionId}-${row.name}-${row.hasPassword}-${row.username}-${passwordRevision}`}
                prefix={row._prefix || prefix}
                row={row}
              />
            ),
          },
          {
            title: translate('ui.backup_2'),
            minWidth: 102,
            render: (_, row) => (
              <Button
                type="link"
                style={{ padding: 0 }}
                onClick={() =>
                  setBackup({
                    name: row.name,
                    connectionId: row._connectionId || connectionId,
                  })
                }
              >
                {row.backupCount
                  ? translate('ui.backup', row.backupCount)
                  : translate('ui.no_backup')}
              </Button>
            ),
          },
          {
            title: translate('ui.database_location'),
            key: 'location',
            minWidth: 132,
            width: 150,
            ellipsis: true,
            render: (_, row) => row._location || locationLabel || 'MongoDB',
          },
          {
            title: translate('ui.notes'),
            key: 'remark',
            minWidth: 136,
            width: 220,
            render: (_, row) => (
              <InlineRemark
                key={`${row._connectionId || connectionId}-${row.name}-${row.remark}`}
                value={row.remark}
                label={translate('ui.edit_remarks', row.name)}
                onSave={async (remark) => {
                  await request(
                    `${row._prefix || prefix}/databases/${encodeURIComponent(row.name)}/metadata`,
                    { method: 'PUT', data: { remark } },
                  );
                  onChanged();
                }}
              />
            ),
          },
          {
            title: translate('ui.actions_2'),
            minWidth: 128,
            fixed: fixedActions,
            width: 180,
            render: (_, row) => (
              <Space size={4}>
                <Button
                  type="link"
                  size="small"
                  onClick={() =>
                    onData(row.name, row._connectionId || connectionId)
                  }
                >
                  {translate('ui.data')}
                </Button>
                <Tooltip title={row.userNotice}>
                  <Button
                    type="link"
                    size="small"
                    disabled={!!row.userNotice && !row.users.length}
                    onClick={() =>
                      open(row.users.length ? 'password' : 'createAccount', [
                        row,
                      ])
                    }
                  >
                    {row.users.length
                      ? translate('ui.change_password_2')
                      : translate('ui.completing_account_number')}
                  </Button>
                </Tooltip>
                <Button
                  type="link"
                  size="small"
                  danger
                  onClick={() =>
                    onDelete(row.name, row._connectionId || connectionId)
                  }
                >
                  {translate('ui.delete_3')}
                </Button>
                <ResourceActions
                  items={pluginActions(
                    row._connectionId || connectionId,
                    row.name,
                    'mongodb',
                  )}
                />
              </Space>
            ),
          },
        ]}
      />
      {backup && (
        <BackupsModal
          title={translate('ui.database_backup', backup.name)}
          scope={{
            kind: 'mongodb',
            connectionId: backup.connectionId,
            database: backup.name,
          }}
          allowCreate
          onStarted={(id) =>
            setTask({ id, title: translate('ui.backup_mongodb_database') })
          }
          onClose={() => setBackup(undefined)}
        />
      )}
      <Modal
        open={!!operation}
        title={
          operation?.action === 'password'
            ? translate('ui.modify_the_mongodb_database_password')
            : operation?.action === 'createAccount'
              ? translate('ui.completing_mongodb_account')
              : translate('ui.delete_mongodb_database')
        }
        width={LAYOUT.databaseModalWidth}
        maskClosable={false}
        confirmLoading={busy}
        onCancel={() => setOperation(undefined)}
        okButtonProps={{ danger: operation?.action === 'delete' }}
        onOk={async () => {
          if (!operation) return;
          if (operation.action === 'delete') {
            setVerify(true);
            return;
          }
          const values = await form.validateFields();
          if (operation.action === 'createAccount') {
            setBusy(true);
            try {
              await request(
                `${operation.targetPrefix}/databases/${encodeURIComponent(operation.names[0])}/account`,
                { method: 'POST', data: values },
              );
              setOperation(undefined);
              onChanged();
              message.success(translate('ui.dedicated_account_created'));
            } finally {
              setBusy(false);
            }
            return;
          }
          await submit(
            'password',
            operation.names,
            values,
            operation.targetPrefix,
          );
        }}
      >
        <Typography.Paragraph>
          {operation?.names.join('、')}
        </Typography.Paragraph>
        {operation?.action === 'delete' ? (
          <Alert
            type="warning"
            showIcon
            message={translate(
              'ui.all_data_in_the_database_will_be_permanently',
            )}
          />
        ) : (
          <Form form={form} layout="vertical">
            {operation?.action === 'createAccount' ? (
              <Form.Item
                name="username"
                label={translate('ui.dedicated_username')}
                rules={[{ required: true, max: 128 }]}
              >
                <Input autoComplete="off" />
              </Form.Item>
            ) : passwordRow ? (
              <Form.Item
                name="username"
                label={translate('ui.actual_username')}
                rules={[
                  {
                    required: true,
                    message: translate(
                      'ui.please_select_the_actual_user_of_this_library',
                    ),
                  },
                ]}
              >
                <Select
                  options={passwordRow.users.map((user) => ({
                    value: user,
                    label: user,
                  }))}
                />
              </Form.Item>
            ) : (
              <Alert
                type="info"
                style={{ marginBottom: 16 }}
                message={translate(
                  'ui.discrepancies_recorded_exclusive_users_that_still_exist_or',
                )}
              />
            )}
            <Form.Item
              name="password"
              label={translate('ui.new_password')}
              rules={[
                {
                  required: true,
                  message: translate('ui.please_enter_a_new_password'),
                },
                { max: 1024 },
              ]}
            >
              <Input.Password autoComplete="new-password" />
            </Form.Item>
          </Form>
        )}
      </Modal>
      <Modal
        open={verify}
        title={translate(
          'ui.secondary_authentication_of_information_delete_database',
        )}
        maskClosable={false}
        confirmLoading={busy}
        onCancel={() => setVerify(false)}
        okButtonProps={{
          danger: true,
          disabled: confirmation !== confirmations.database.label,
        }}
        onOk={() =>
          operation &&
          submit(
            'delete',
            operation.names,
            {
              confirmation:
                confirmation === confirmations.database.label
                  ? confirmations.database.code
                  : '',
            },
            operation.targetPrefix,
          )
        }
      >
        <Typography.Paragraph>
          {translate(
            'ui.type_to_permanently_delete_the_selected_databases',
            confirmations.database.label,
            operation?.names.length ?? 0,
          )}
        </Typography.Paragraph>
        <Input
          value={confirmation}
          onChange={(event) => setConfirmation(event.target.value)}
        />
      </Modal>
      <TaskDrawer
        taskId={task?.id ?? null}
        title={task?.title ?? translate('ui.mongodb_mission')}
        open={!!task}
        onClose={() => setTask(undefined)}
        onSettled={(finished) => {
          if (finished.action === 'delete') {
            const removed =
              finished.batch?.results
                .filter((item) => item.code === 0)
                .map((item) => item.target) ?? [];
            if (removed.length) void onRemoved(finished.resourceId, removed);
            return;
          }
          setPasswordRevision((value) => value + 1);
          onChanged();
        }}
      />
    </>
  );
}
function MongoPassword({
  prefix,
  row,
}: {
  prefix: string;
  row: MongoDatabase;
}) {
  const [value, setValue] = useState<string>();
  const [busy, setBusy] = useState(false);
  if (!row.hasPassword)
    return (
      <Tooltip
        title={translate('ui.only_the_unique_account_code_recorded_in_the')}
      >
        {translate('ui.not_recorded')}
      </Tooltip>
    );
  return (
    <Space size={0}>
      <Typography.Text copyable={value === undefined ? false : { text: value }}>
        {value === undefined ? '********' : value}
      </Typography.Text>
      <Button
        type="text"
        size="small"
        loading={busy}
        aria-label={
          value === undefined
            ? translate('ui.show_password')
            : translate('ui.hide_password')
        }
        icon={
          value === undefined ? (
            <Eye size={14} strokeWidth={1.9} />
          ) : (
            <EyeOff size={14} strokeWidth={1.9} />
          )
        }
        onClick={async () => {
          if (value !== undefined) {
            setValue(undefined);
            return;
          }
          setBusy(true);
          try {
            const result = await request<{ password: string }>(
              `${prefix}/databases/${encodeURIComponent(row.name)}/password/reveal`,
              { method: 'POST' },
            );
            setValue(result.password);
          } finally {
            setBusy(false);
          }
        }}
      />
    </Space>
  );
}
