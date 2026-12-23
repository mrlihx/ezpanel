import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { databaseCatalog } from '../../api/database';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '../../api/client';
import { RotateCw } from 'lucide-react';
import type { Application } from '../../api/software';
import ApplicationInstallGuide from '../../components/ApplicationInstallGuide';
import ApplicationServiceControl from '../apps/ApplicationServiceControl';
import RemoteDatabases from './RemoteDatabases';
import DeleteDatabaseModal from './DeleteDatabaseModal';
import RedisBrowser from './RedisBrowser';
import RootPasswordModal from './RootPasswordModal';
import DatabaseInstanceControl from './DatabaseInstanceControl';
import DatabaseInstancesStatus from './DatabaseInstancesStatus';
import { useDatabaseSelection } from './useDatabaseSelection';
import MongoDataModal from './MongoDataModal';
import { LAYOUT, SPACING } from '../../styles/tokens';
import MongoDatabaseList, { type MongoDatabase } from './MongoDatabaseList';
type Connection = {
  local: boolean;
  instanceId?: string;
  version?: string;
  running?: boolean;
  id: string;
  name: string;
  host: string;
  port: number;
  username: string;
  hasPassword: boolean;
  tls: boolean;
  authSource: string;
};
export default function NoSQL({ engine }: { engine: 'mongodb' | 'redis' }) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const [rootOpen, setRootOpen] = useState(false);
  const [keyword, setKeyword] = useState('');
  const [mongoPage, setMongoPage] = useState(1);
  const [mongoSize, setMongoSize] = useState(20);
  const [remoteOpen, setRemoteOpen] = useState(false);
  const [deleting, setDeleting] = useState<string>();
  const [editing, setEditing] = useState<Partial<Connection>>();
  const [busy, setBusy] = useState(false);
  const [creating, setCreating] = useState(false);
  const [selected, setSelected] = useState('');
  const [redisEditor, setRedisEditor] = useState<string | null>(null);
  const [redisToolbar, setRedisToolbar] = useState<HTMLDivElement | null>(null);
  const [form] = Form.useForm();
  const [operation] = Form.useForm();
  const base = `/api/db/nosql/${engine}`;
  const revealedPassword = useQuery({
    queryKey: ['nosql-connection-password', engine, editing?.id],
    enabled: Boolean(editing?.id && editing.hasPassword),
    staleTime: 0,
    gcTime: 0,
    queryFn: () =>
      request<{ password: string }>(
        `${base}/connections/${editing!.id}/password/reveal`,
        { method: 'POST', silentError: true },
      ),
  });
  const passwordLoading = Boolean(
    editing?.id && editing.hasPassword && revealedPassword.isFetching,
  );
  const passwordLoaded = Boolean(
    editing?.id && (!editing.hasPassword || revealedPassword.isSuccess),
  );
  useEffect(() => {
    if (editing?.id && revealedPassword.data) {
      form.setFieldValue('password', revealedPassword.data.password ?? '');
    }
  }, [editing?.id, revealedPassword.data, form]);
  const environment = useQuery({
    queryKey: ['nosql-env', engine],
    queryFn: () => request<{ application: Application }>(`${base}/env`),
  });
  const label = engine === 'mongodb' ? 'MongoDB' : 'Redis';
  const [allMode, setAllMode] = useState(engine === 'mongodb');
  const [activeConnId, setActiveConnId] = useState<string>('');
  const connLabel = (row: Connection) =>
    row.local && !row.instanceId ? label : row.name.replace(/^本机\s+/, '');
  const connections = useQuery({
    queryKey: ['nosql-connections', engine],
    queryFn: () => request<Connection[]>(`${base}/connections`),
  });
  const { selected: current, setSid } = useDatabaseSelection(
    engine,
    connections.data,
  );
  const isAllMongo = engine === 'mongodb' && allMode;
  const mongoCreateTarget =
    current && current.running !== false
      ? current
      : isAllMongo
        ? connections.data?.find((row) => row.running !== false)
        : undefined;
  const mongoTargets =
    engine === 'mongodb'
      ? isAllMongo
        ? (connections.data ?? []).filter((c) => c.running !== false)
        : current && current.running !== false
          ? [current]
          : []
      : [];
  const instanceIds = mongoTargets.map((connection) => connection.id);
  const mongoCatalog = useQuery({
    queryKey: [
      'nosql-databases',
      'mongodb',
      'catalog',
      instanceIds,
      mongoPage,
      mongoSize,
      keyword,
    ],
    queryFn: ({ signal }) =>
      databaseCatalog<MongoDatabase>(
        'mongodb',
        instanceIds,
        mongoPage,
        mongoSize,
        keyword,
        signal,
      ),
    enabled: instanceIds.length > 0,
  });
  const mongoRows: MongoDatabase[] = (mongoCatalog.data?.list ?? []).map(
    (row) => ({
      ...row,
      _connectionId: row.instanceId,
      _prefix: base + '/connections/' + row.instanceId,
      _location: connLabel(
        mongoTargets.find((connection) => connection.id === row.instanceId)!,
      ),
    }),
  );
  const removeMongoRows = (id: string, names: string[]) =>
    removeCachedRows<MongoDatabase & { instanceId: string }>(
      client,
      ['nosql-databases', 'mongodb', 'catalog'],
      (row) => row.instanceId === id && names.includes(row.name),
    );
  const [previousId, setPreviousId] = useState(current?.id);
  if (previousId !== current?.id) {
    setPreviousId(current?.id);
    setDeleting(undefined);
    setMongoPage(1);
    setSelected('');
    setRedisEditor(null);
  }
  const localApplication = environment.data?.application;
  const dockerInstance =
    current?.instanceId ??
    (current?.local &&
    localApplication?.installed &&
    localApplication.pkgManager === 'Docker'
      ? 'default'
      : undefined);
  const prefix = `${base}/connections/${current?.id}`;
  const activeMongoPrefix = `${base}/connections/${activeConnId || current?.id}`;
  const dbs = {
    data: mongoRows,
    isLoading: mongoCatalog.isLoading,
    error:
      mongoCatalog.error ??
      (mongoCatalog.data?.failed.length
        ? new Error(
            mongoCatalog.data.failed
              .map(
                (item) =>
                  (connections.data?.find(
                    (connection) => connection.id === item.instanceId,
                  )?.name ?? item.instanceId) +
                  '：' +
                  item.message,
              )
              .join('；'),
          )
        : null),
    refetch: () =>
      client.invalidateQueries({ queryKey: ['nosql-databases', engine] }),
  };
  const refresh = () => {
    for (const queryKey of [
      ['nosql-connections', engine],
      ['nosql-env', engine],
      ['backups'],
      ['nosql-databases', engine],
      ['mongo-collections'],
      ['mongo-documents'],
      ['redis-keys'],
      ['redis-value'],
    ])
      void client.invalidateQueries({ queryKey });
  };
  async function run(job: () => Promise<unknown>) {
    setBusy(true);
    try {
      await job();
      refresh();
      message.success(translate('ui.operation_completed_2'));
    } finally {
      setBusy(false);
    }
  }
  function open(kind: 'database' | 'key') {
    operation.resetFields();
    if (kind === 'database') {
      operation.setFieldsValue({ serverId: mongoCreateTarget?.id });
      setCreating(true);
    }
    if (kind === 'key') {
      setRedisEditor('');
    }
  }
  const errors = [environment.error, connections.error, dbs.error].filter(
    Boolean,
  );
  const needsInstallation =
    environment.isSuccess &&
    !environment.data.application.installed &&
    connections.isSuccess &&
    connections.data.length === 0;
  return (
    <>
      {needsInstallation ? (
        <ApplicationInstallGuide
          name={label}
          install={engine}
          onDetect={refresh}
          extra={
            <Button onClick={() => setRemoteOpen(true)}>
              {translate('ui.add_remote_database')}
            </Button>
          }
        />
      ) : (
        <div style={{ minHeight: 500 }}>
          <Card style={{ marginBottom: SPACING.lg }}>
            <Flex justify="space-between" align="center" gap={SPACING.md} wrap>
              <Space wrap>
                {engine === 'redis' && (
                  <Button
                    type="primary"
                    disabled={!current || current.running === false}
                    onClick={() => open('key')}
                  >
                    {translate('ui.add_key')}
                  </Button>
                )}
                {engine === 'mongodb' && (
                  <Button
                    type="primary"
                    disabled={!mongoCreateTarget}
                    onClick={() => open('database')}
                  >
                    {translate('ui.add_database')}
                  </Button>
                )}

                {engine === 'mongodb' && (
                  <Button
                    disabled={!current || current.running === false}
                    onClick={() => setRootOpen(true)}
                  >
                    {translate('ui.root_password')}
                  </Button>
                )}
                <Button onClick={() => setRemoteOpen(true)}>
                  {translate('ui.remote_database_2')}
                </Button>
                {(engine === 'redis' || isAllMongo) &&
                connections.data &&
                connections.data.length > 1 ? (
                  <DatabaseInstancesStatus
                    engine={engine}
                    instances={connections.data.map((connection) => ({
                      id: connection.id,
                      name: connLabel(connection),
                      version: connection.version,
                      running: connection.local
                        ? (connection.running ?? !!localApplication?.running)
                        : connection.running,
                      instanceId:
                        connection.instanceId ??
                        (connection.local &&
                        localApplication?.pkgManager === 'Docker'
                          ? 'default'
                          : undefined),
                      native:
                        connection.local && !!localApplication?.manageable,
                      onAuthentication: () => setEditing(connection),
                    }))}
                    onChanged={refresh}
                  />
                ) : dockerInstance && current ? (
                  <DatabaseInstanceControl
                    key={current.id}
                    engine={engine}
                    instanceId={dockerInstance}
                    name={current.name}
                    version={
                      current.version ?? localApplication?.version ?? undefined
                    }
                    running={current.running ?? !!localApplication?.running}
                    onAuthentication={() => setEditing(current)}
                    onChanged={refresh}
                  />
                ) : (
                  (!current || current.local) &&
                  environment.data?.application && (
                    <ApplicationServiceControl
                      app={environment.data.application}
                      onAuthentication={
                        current?.local ? () => setEditing(current) : undefined
                      }
                      onChanged={refresh}
                    />
                  )
                )}
              </Space>
              <Space wrap>
                <Select
                  style={{
                    width: LAYOUT.databaseSelectWidth,
                    maxWidth: '100%',
                  }}
                  placeholder={translate('ui.selection_instance', label)}
                  value={isAllMongo ? '__all__' : current?.id}
                  options={[
                    ...(engine === 'mongodb'
                      ? [{ value: '__all__', label: translate('ui.all_2') }]
                      : []),
                    ...(connections.data?.map((row) => ({
                      value: row.id,
                      label: `${connLabel(row)}${row.running === false ? translate('ui.stopped_2') : ''}`,
                    })) ?? []),
                  ]}
                  onChange={(v) => {
                    if (v === '__all__') {
                      setAllMode(true);
                    } else {
                      setAllMode(false);
                      setSid(v);
                    }
                    setDeleting(undefined);
                    setMongoPage(1);
                    setSelected('');
                    setRedisEditor(null);
                  }}
                />
                {engine === 'mongodb' ? (
                  <>
                    <Input.Search
                      allowClear
                      placeholder={translate(
                        'ui.please_enter_a_database_name_2',
                      )}
                      onSearch={(value) => {
                        setKeyword(value);
                        setMongoPage(1);
                      }}
                    />
                    <Button
                      aria-label={translate('ui.refresh_2')}
                      title={translate('ui.refresh_2')}
                      icon={<RotateCw size={16} strokeWidth={1.9} />}
                      onClick={refresh}
                    />
                  </>
                ) : (
                  current &&
                  current.running !== false && <div ref={setRedisToolbar} />
                )}
              </Space>
            </Flex>
          </Card>
          <Card>
            {errors.map((err, i) => (
              <Alert
                key={i}
                type="error"
                message={err?.message}
                style={{ marginBottom: 12 }}
              />
            ))}
            {!isAllMongo && current?.running === false ? (
              <Empty description={translate('ui.selected_instance_stopped')} />
            ) : !current && !isAllMongo ? (
              <Empty
                description={translate(
                  'ui.add_manage_the_database_after_connecting',
                  label,
                )}
              />
            ) : engine === 'mongodb' ? (
              <>
                <MongoDatabaseList
                  key={(isAllMongo ? '__all__' : current?.id) + ':' + keyword}
                  prefix={prefix}
                  connectionId={current?.id ?? ''}
                  locationLabel={current ? connLabel(current) : label}
                  loading={dbs.isLoading}
                  rows={dbs.data}
                  page={mongoPage}
                  size={mongoSize}
                  total={mongoCatalog.data?.total}
                  onPageChange={(next, nextSize) => {
                    setMongoPage(nextSize === mongoSize ? next : 1);
                    setMongoSize(nextSize);
                  }}
                  onRemoved={removeMongoRows}
                  onData={(name, cid) => {
                    setActiveConnId(cid || current?.id || '');
                    setSelected(name);
                  }}
                  onDelete={(name, cid) => {
                    setActiveConnId(cid || current?.id || '');
                    setDeleting(name);
                  }}
                  onChanged={refresh}
                />
                {selected && (
                  <MongoDataModal
                    key={`${activeConnId || current?.id}-${selected}`}
                    prefix={activeMongoPrefix}
                    database={selected}
                    readOnly={
                      dbs.data?.find((row) => row.name === selected)?.system ??
                      false
                    }
                    onClose={() => setSelected('')}
                    onChanged={() => void dbs.refetch()}
                  />
                )}
              </>
            ) : (
              <RedisBrowser
                key={current!.id}
                prefix={prefix}
                toolbar={redisToolbar}
                editing={redisEditor}
                onEdit={setRedisEditor}
              />
            )}
          </Card>
        </div>
      )}
      {rootOpen && current && (
        <RootPasswordModal
          base={prefix}
          onClose={() => setRootOpen(false)}
          onSaved={refresh}
        />
      )}
      {remoteOpen && (
        <RemoteDatabases
          label={label}
          rows={connections.data?.filter((row) => !row.local) ?? []}
          onClose={() => setRemoteOpen(false)}
          onAdd={() => {
            form.resetFields();
            setEditing({
              port: engine === 'mongodb' ? 27017 : 6379,
              username: '',
              tls: false,
              authSource: 'admin',
            });
          }}
          onEdit={(row) => {
            form.resetFields();
            setEditing(row);
          }}
          onDelete={(row) =>
            modal.confirm({
              title: translate('ui.remove_remote_database_2', row.name),
              content: translate(
                'ui.only_removes_connections_and_keeps_server_data',
              ),
              onOk: () =>
                run(async () => {
                  await request(`${base}/connections/${row.id}`, {
                    method: 'DELETE',
                  });
                  client.setQueryData<Connection[]>(
                    ['nosql-connections', engine],
                    (rows) => rows?.filter((item) => item.id !== row.id),
                  );
                  if (current?.id === row.id) setSid(undefined);
                }),
            })
          }
        />
      )}
      {deleting &&
        (() => {
          const targetConnId = activeConnId || current?.id;
          const targetConn =
            connections.data?.find((c) => c.id === targetConnId) ?? current;
          const targetRow = dbs.data?.find(
            (row) =>
              row.name === deleting &&
              (row._connectionId || current?.id) === targetConnId,
          );
          return (
            <DeleteDatabaseModal
              name={deleting}
              size={targetRow?.size}
              createdAt={targetRow?.createdAt}
              location={
                targetConn?.local && !targetConn.instanceId
                  ? t('ui.local_database')
                  : `${targetConn?.name}（${targetConn?.host}:${targetConn?.port}）`
              }
              url={`${activeMongoPrefix}/databases/${encodeURIComponent(deleting)}`}
              recyclable={false}
              onClose={() => setDeleting(undefined)}
              onDeleted={() => {
                const removed = deleting;
                if (targetConnId) {
                  void removeMongoRows(targetConnId, [removed]);
                }
                setSelected('');
              }}
            />
          );
        })()}
      <Modal
        open={!!editing}
        title={
          editing?.local
            ? translate('ui.on_site_certification', label)
            : translate(
                'ui.remote_database',
                editing?.id ? translate('ui.edit_3') : translate('ui.add_2'),
                label,
              )
        }
        width={LAYOUT.databaseModalWidth}
        onCancel={() => setEditing(undefined)}
        confirmLoading={busy}
        onOk={async () => {
          const values = await form.validateFields();
          const submittedPassword =
            values.password !== undefined && values.password !== ''
              ? values.password
              : editing && !passwordLoaded && editing.hasPassword
                ? undefined
                : '';
          await run(async () => {
            await request(`${base}/connections`, {
              method: 'POST',
              data: {
                ...values,
                username: engine === 'redis' ? '' : (values.username ?? ''),
                name: values.name?.trim() || `${values.host}:${values.port}`,
                tls: editing?.tls ?? false,
                authSource: editing?.authSource ?? 'admin',
                id: editing?.id,
                password: submittedPassword,
              },
            });
            setEditing(undefined);
            await connections.refetch();
            if (engine === 'redis') {
              await client.invalidateQueries({
                queryKey: ['nosql-databases', 'redis'],
              });
              await client.invalidateQueries({ queryKey: ['redis-keys'] });
            }
          });
        }}
        destroyOnHidden
      >
        <Form
          key={editing?.id ?? 'new'}
          form={form}
          preserve={false}
          initialValues={editing}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          colon={false}
        >
          <Form.Item
            name="host"
            label={translate('ui.server_address')}
            rules={[{ required: true }]}
          >
            <Input disabled={editing?.local} />
          </Form.Item>
          <Form.Item
            name="port"
            label={translate('ui.database_port')}
            rules={[{ required: true }]}
          >
            <InputNumber min={1} max={65535} disabled={editing?.local} />
          </Form.Item>
          {engine !== 'redis' && (
            <Form.Item
              name="username"
              label={translate('ui.administrator_s_name')}
            >
              <Input
                placeholder={translate('ui.leave_empty_without_authentication')}
              />
            </Form.Item>
          )}
          <Form.Item
            name="password"
            label={
              engine === 'redis'
                ? translate('ui.password')
                : translate('ui.administrator_password')
            }
          >
            <Input.Password
              disabled={passwordLoading}
              placeholder={
                passwordLoading
                  ? translate('ui.reading_current_password')
                  : editing?.hasPassword && !passwordLoaded
                    ? translate('ui.leave_empty_for_original_password')
                    : translate('ui.leave_empty_without_authentication')
              }
            />
          </Form.Item>
          <Form.Item
            name="name"
            label={translate('ui.notes')}
            rules={[{ max: 64 }]}
          >
            <Input disabled={editing?.local} />
          </Form.Item>
        </Form>
      </Modal>
      <Modal
        open={creating}
        title={translate('ui.add_mongodb_database')}
        maskClosable={false}
        width={LAYOUT.databaseModalWidth}
        onCancel={() => setCreating(false)}
        confirmLoading={busy}
        onOk={async () => {
          const values = await operation.validateFields();
          await run(async () => {
            await request(`${base}/connections/${values.serverId}/databases`, {
              method: 'POST',
              data: { name: values.name },
            });
            setMongoPage(1);
            setSid(values.serverId);
            setSelected('');
            setCreating(false);
          });
        }}
        destroyOnHidden
      >
        <Form
          form={operation}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          colon={false}
        >
          <Form.Item
            name="name"
            label={translate('ui.database_name_2')}
            rules={[{ required: true, pattern: /^[a-zA-Z0-9_-]{1,63}$/ }]}
            extra={translate(
              'ui.automatically_creates_an_account_number_with_the_same',
            )}
          >
            <Input />
          </Form.Item>
          <Form.Item
            name="serverId"
            label={translate('ui.add_to')}
            rules={[{ required: true }]}
          >
            <Select
              options={connections.data?.map((row) => ({
                value: row.id,
                disabled: row.running === false,
                label: `${row.name}（${row.host}:${row.port}）`,
              }))}
            />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
