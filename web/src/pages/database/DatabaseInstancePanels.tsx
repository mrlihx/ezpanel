import LogPathLink from '../../components/LogPathLink';
import { bi, t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Descriptions,
  Form,
  Input,
  InputNumber,
  Segmented,
  Select,
  Skeleton,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  databaseDiagnostics,
  getRedisInstancePassword,
  purgeMySQLBinaryLog,
  updateRedisInstancePassword,
  type BinaryLog,
  type DatabaseMetrics,
} from '../../api/database';
import {
  pgExtensions,
  pgInstallExtension,
  pgUninstallExtension,
  type PGExtension,
} from '../../api/postgres';
import {
  clearMySQLInstanceErrorLog,
  databaseInstanceLog,
  databaseInstanceOptions,
  saveDatabaseInstanceOptions,
  saveDatabaseInstancePort,
  type DatabaseInstance,
} from '../../api/software';
import type { TextLog } from '../../api/oplog';
import { formatSize, formatTime } from '../../utils/format';
import WebsiteLogContent from '../website/WebsiteLogContent';
import DatabaseLiveMetrics from './DatabaseLiveMetrics';
import DatabaseTuningModal from './DatabaseTuningModal';
import MySQLPerformancePanel from './MySQLPerformancePanel';
import SlowQueryAnalysis from './SlowQueryAnalysis';

type Target = { engine: string; id: string };
type Values = Record<string, string>;

import { DatabaseRemoteAccess } from './DatabaseConnectionDetails';

const fill = { width: '100%' };
const appliesOnRestart = translate(
  'ui.effective_next_time_to_start_or_restart_instance',
);

export function DatabasePort({
  engine,
  instance,
}: {
  engine: string;
  instance: DatabaseInstance;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [port, setPort] = useState<number | null>();
  const current = instance.pendingPort ?? instance.port;
  const save = useMutation({
    mutationFn: (value: number) =>
      saveDatabaseInstancePort(engine, instance.id, value),
    onSuccess: async () => {
      await client.invalidateQueries({
        queryKey: ['database-instance', engine, instance.id],
        exact: true,
      });
      setPort(undefined);
      void message.success(appliesOnRestart);
    },
  });
  const value = port === undefined ? current : port;
  return (
    <ApplicationSettingsForm style={fill}>
      <Form.Item
        label={translate('ui.port_of_this_machine')}
        extra={
          instance.pendingPort
            ? translate(
                'ui.port_to_be_applied_current_port',
                instance.pendingPort,
                instance.port,
              )
            : undefined
        }
      >
        <Space wrap>
          <InputNumber
            aria-label={translate('ui.port_of_this_machine')}
            min={1}
            max={65535}
            precision={0}
            value={value}
            onChange={setPort}
          />
          <Button
            disabled={!value || value === current}
            loading={save.isPending}
            onClick={() => value && save.mutate(value)}
          >
            {translate('ui.save_port')}
          </Button>
        </Space>
      </Form.Item>
      {(engine !== 'memcached' || instance.remoteAccess) && (
        <Form.Item
          label={translate('ui.allow_remote_access')}
          style={{ marginBottom: 0 }}
        >
          <DatabaseRemoteAccess engine={engine} instance={instance} />
        </Form.Item>
      )}
    </ApplicationSettingsForm>
  );
}

type Option = { key: string; label: string; hint?: string; min?: number };
const tuning: Record<string, Option[]> = {
  mysql: [
    { key: 'table_open_cache', label: translate('ui.open_the_watch_cache') },
    { key: 'thread_cache_size', label: translate('ui.thread_cache'), min: 0 },
    {
      key: 'key_buffer_size',
      label: translate('ui.myisam_index_buffer'),
      hint: translate('ui.bytes_2'),
    },
    {
      key: 'tmp_table_size',
      label: translate('ui.memory_temporary_table_size'),
      hint: translate('ui.bytes_2'),
    },
    {
      key: 'innodb_buffer_pool_size',
      label: translate('ui.innodb_buffer_size'),
      hint: translate('ui.bytes_2'),
    },
    {
      key: 'innodb_log_buffer_size',
      label: translate('ui.innodb_log_buffer'),
      hint: translate('ui.bytes_2'),
    },
    {
      key: 'max_connections',
      label: translate('ui.maximum_number_of_connections'),
    },
    {
      key: 'sort_buffer_size',
      label: translate('ui.sort_buffers'),
      hint: translate('ui.every_connection_bytes'),
    },
    {
      key: 'read_buffer_size',
      label: translate('ui.read_buffers_sequentially'),
      hint: translate('ui.every_connection_bytes'),
    },
    {
      key: 'read_rnd_buffer_size',
      label: translate('ui.randomly_read_buffers'),
      hint: translate('ui.every_connection_bytes'),
    },
    {
      key: 'join_buffer_size',
      label: translate('ui.united_buffer_zone'),
      hint: translate('ui.every_connection_bytes'),
    },
    {
      key: 'thread_stack',
      label: translate('ui.thread_stack_size'),
      hint: translate('ui.bytes_2'),
    },
    {
      key: 'binlog_cache_size',
      label: translate('ui.binary_log_cache'),
      hint: translate('ui.bytes_multiple_of_4096'),
    },
  ],
  redis: [
    {
      key: 'timeout',
      label: translate('ui.free_connection_timed_out'),
      hint: translate('ui.sec_0_means_unlimited'),
      min: 0,
    },
    { key: 'maxclients', label: translate('ui.maximum_number_of_clients') },
    { key: 'databases', label: translate('ui.number_of_logical_databases') },
    {
      key: 'maxmemory',
      label: translate('ui.maximum_memory'),
      hint: translate('ui.bytes_0_means_unlimited'),
      min: 0,
    },
    {
      key: 'tcp-keepalive',
      label: translate('ui.tcp_lifetime'),
      hint: translate('ui.sec_3'),
      min: 0,
    },
  ],
  memcached: [
    { key: 'm', label: translate('ui.maximum_cache_capacity'), hint: 'MiB' },
    { key: 'c', label: translate('ui.maximum_number_of_connections') },
    { key: 't', label: translate('ui.number_of_worklines') },
  ],
  mongodb: [
    {
      key: 'maxIncomingConnections',
      label: translate('ui.maximum_number_of_connections'),
    },
    {
      key: 'verbosity',
      label: translate('ui.log_level_2'),
      hint: '0–5',
      min: 0,
    },
    {
      key: 'slowOpThresholdMs',
      label: translate('ui.quickquery_threshold'),
      hint: translate('ui.milliseconds_default_100'),
      min: 0,
    },
  ],
  postgresql: [],
};

type PGOption = {
  key: string;
  label: string;
  unit?: 'MB' | 'GB';
  hint: string;
  min?: number;
  defaultVal: number;
};

const pgTuningOptions: PGOption[] = [
  {
    key: 'shared_buffers',
    label: 'shared_buffers',
    unit: 'MB',
    defaultVal: 128,
    min: 1,
    hint: translate('ui.mb_postgresql_uses_shared_buffers_to_communicate_with'),
  },
  {
    key: 'work_mem',
    label: 'work_mem',
    unit: 'MB',
    defaultVal: 4,
    min: 1,
    hint: translate('ui.mb_add_work_mem_to_help_improve_the'),
  },
  {
    key: 'effective_cache_size',
    label: 'effective_cache_size',
    unit: 'GB',
    defaultVal: 4,
    min: 1,
    hint: translate('ui.gb_pgsql_can_use_the_maximum_cache_such'),
  },
  {
    key: 'temp_buffers',
    label: 'temp_buffers',
    unit: 'MB',
    defaultVal: 8,
    min: 1,
    hint: translate('ui.mb_sets_the_maximum_number_of_temporary_buffer'),
  },
  {
    key: 'max_connections',
    label: 'max_connections',
    defaultVal: 100,
    min: 1,
    hint: translate('ui.maximum_number_of_connections'),
  },
  {
    key: 'max_prepared_transactions',
    label: 'max_prepared_transactions',
    defaultVal: 0,
    min: 0,
    hint: translate('ui.sets_the_maximum_number_of_matters_that_can'),
  },
  {
    key: 'max_stack_depth',
    label: 'max_stack_depth',
    unit: 'MB',
    defaultVal: 2,
    min: 1,
    hint: translate('ui.mb_the_maximum_security_depth_of_the_specified'),
  },
  {
    key: 'bgwriter_lru_maxpages',
    label: 'bgwriter_lru_maxpages',
    defaultVal: 100,
    min: 0,
    hint: translate('ui.how_many_dirty_pages_do_you_write_in'),
  },
  {
    key: 'max_worker_processes',
    label: 'max_worker_processes',
    defaultVal: 8,
    min: 1,
    hint: translate('ui.if_you_want_to_use_a_worker_process'),
  },
];

function parsePGUnitNumber(raw: string | undefined, unit?: 'MB' | 'GB') {
  if (!raw) return undefined;
  const trimmed = raw.trim();
  const m = /^([0-9]+)\s*([kmg]b?)?$/i.exec(trimmed);
  if (!m) return undefined;
  const num = Number(m[1]);
  const u = (m[2] ?? '').toLowerCase();
  if (!unit) return num;
  if (unit === 'GB') {
    if (u.startsWith('m')) return Math.max(1, Math.round(num / 1024));
    return num;
  }
  if (unit === 'MB') {
    if (u.startsWith('g')) return num * 1024;
    if (u.startsWith('k')) return Math.max(1, Math.round(num / 1024));
    return num;
  }
  return num;
}
const evictionPolicies = [
  'noeviction',
  'allkeys-lru',
  'allkeys-lfu',
  'allkeys-random',
  'volatile-lru',
  'volatile-lfu',
  'volatile-random',
  'volatile-ttl',
];

function useOptionEditor({ engine, id }: Target) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const key = ['database-instance', engine, id];
  const config = useQuery({
    queryKey: [...key, 'options'],
    queryFn: ({ signal }) => databaseInstanceOptions(engine, id, signal),
  });
  const save = useMutation({
    mutationFn: (values: Values) =>
      saveDatabaseInstanceOptions(engine, id, config.data!.revision, values),
    onSuccess: (result, variables) => {
      client.setQueryData([...key, 'options'], result);
      void client.invalidateQueries({ queryKey: [...key, 'settings'] });
      void message.success(
        engine === 'redis' &&
          Object.keys(variables).every((key) => key === 'appendonly')
          ? bi('AOF 状态已更新并保存', 'AOF state updated and saved')
          : appliesOnRestart,
      );
    },
  });
  return { config, save };
}

function parseConfiguredNumber(raw: string | undefined) {
  if (!raw) return undefined;
  const [, digits, unit] = /^([0-9]+)([kmg]b?)?$/i.exec(raw.trim()) ?? [];
  if (!digits) return undefined;
  return (
    Number(digits) *
    1024 ** (unit ? 'kmg'.indexOf(unit[0].toLowerCase()) + 1 : 0)
  );
}

export function DatabaseOptions({
  engine,
  id,
  instance,
  running,
  onRestart,
}: Target & {
  instance?: DatabaseInstance;
  running: boolean;
  onRestart: () => void;
}) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const { config, save } = useOptionEditor({ engine, id });
  const live = useQuery({
    queryKey: ['database-instance', engine, id, 'performance'],
    queryFn: ({ signal }) =>
      databaseDiagnostics<DatabaseMetrics>(engine, id, 'performance', signal),
    enabled: running && engine !== 'mongodb' && engine !== 'postgresql',
  });
  const redisPasswordQuery = useQuery({
    queryKey: ['database-instance', 'redis', id, 'password'],
    queryFn: ({ signal }) => getRedisInstancePassword(id, signal),
    enabled: engine === 'redis',
  });
  const saveRedisPassword = useMutation({
    mutationFn: (password: string) => updateRedisInstancePassword(id, password),
    onSuccess: (res) => {
      client.setQueryData(['database-instance', 'redis', id, 'password'], res);
      void client.invalidateQueries({ queryKey: ['redis-replication', id] });
      void client.invalidateQueries({
        queryKey: ['node-replication-overview'],
      });
    },
  });
  const [draft, setDraft] = useState<Values>({});
  const [redisPasswordDraft, setRedisPasswordDraft] = useState<string | null>(
    null,
  );
  if (config.isPending) return <Skeleton active />;
  if (config.error)
    return <Alert type="error" showIcon message={config.error.message} />;
  const variables = live.data?.variables ?? {};
  const defaults: Values =
    engine === 'memcached'
      ? {
          m: String(Number(variables.maxbytes ?? 67108864) / 1048576),
          c: variables.maxconns ?? '1024',
          t: variables.num_threads ?? '4',
        }
      : variables;
  const original = { ...defaults, ...config.data?.values };
  const value = (key: string) => draft[key] ?? original[key];
  const change = (key: string, next: string) =>
    setDraft((previous) => ({ ...previous, [key]: next }));
  const currentRedisPassword = redisPasswordQuery.data?.password ?? '';
  const redisPasswordValue = redisPasswordDraft ?? currentRedisPassword;
  const redisPasswordChanged =
    engine === 'redis' &&
    redisPasswordDraft !== null &&
    redisPasswordDraft !== currentRedisPassword;
  const finish = () => {
    const changes = Object.fromEntries(
      Object.entries(draft).filter(
        ([key, val]) =>
          val !== (original[key] ?? '') &&
          (val !== '' || key === 'cacheSizeGB'),
      ),
    );
    const hasOptionChanges = Object.keys(changes).length > 0;
    if (!hasOptionChanges && !redisPasswordChanged) return;
    const commit = async () => {
      if (redisPasswordChanged) {
        await saveRedisPassword.mutateAsync(redisPasswordDraft ?? '');
        setRedisPasswordDraft(null);
        if (!hasOptionChanges) {
          void message.success(
            bi('Redis 密码已更新并立即生效', 'Redis password updated'),
          );
        }
      }
      if (hasOptionChanges) {
        await save.mutateAsync(changes, { onSuccess: () => setDraft({}) });
      }
    };
    if (changes.authorization === 'disabled') {
      modal.confirm({
        title: translate('ui.close_mongodb_security_clearance'),
        content: translate('ui.when_restarted_the_client_who_can_connect_to'),
        onOk: commit,
      });
    } else if (engine === 'redis' && changes.appendonly === 'no') {
      modal.confirm({
        title: bi('关闭 AOF 并重启 Redis？', 'Disable AOF and restart Redis?'),
        content: bi(
          'Redis 会在停止写入后保存最终快照，再以 RDB 模式启动。期间会短暂中断连接。',
          'Redis will take a final snapshot after writes stop, then start in RDB mode. Connections will briefly disconnect.',
        ),
        onOk: commit,
      });
    } else {
      void commit().catch(() => undefined);
    }
  };
  if (engine === 'mysql') {
    return (
      <Space direction="vertical" size="middle" style={fill}>
        {live.error && (
          <Alert type="warning" showIcon message={live.error.message} />
        )}
        <MySQLPerformancePanel
          key={`${config.data?.revision ?? 'mysql'}-${live.dataUpdatedAt}`}
          original={original}
          saving={save.isPending}
          onSave={(byteValues) => save.mutateAsync(byteValues)}
          onRestart={onRestart}
        />
      </Space>
    );
  }
  return (
    <Space direction="vertical" size="middle" style={fill}>
      {live.error && (
        <Alert type="warning" showIcon message={live.error.message} />
      )}
      {engine === 'redis' && (
        <DatabaseTuningModal
          engine={engine}
          id={id}
          name={instance?.name}
          current={original}
          redisUsed={running ? live.data?.metrics?.used_memory : undefined}
          onApply={(values) =>
            save.mutateAsync(values, {
              onSuccess: () =>
                setDraft((draft) =>
                  Object.fromEntries(
                    Object.entries(draft).filter(([key]) => !(key in values)),
                  ),
                ),
            })
          }
        />
      )}
      <ApplicationSettingsForm onFinish={finish}>
        {engine === 'mongodb' && (
          <>
            <Form.Item label={translate('ui.container_listening_address')}>
              <Typography.Text>{original.bindIp}</Typography.Text>
            </Form.Item>
            <Form.Item label={translate('ui.packaging_data_catalogue')}>
              <Typography.Text>{original.dbPath}</Typography.Text>
            </Form.Item>
          </>
        )}
        {engine === 'memcached' && (
          <Form.Item label={translate('ui.the_address_of_this_machine')}>
            <Typography.Text>127.0.0.1</Typography.Text>
          </Form.Item>
        )}
        {tuning[engine]?.map(({ key, label, hint, min }) => (
          <Form.Item
            key={key}
            label={label}
            htmlFor={key}
            extra={
              engine === 'mysql'
                ? [key, hint].filter(Boolean).join(' · ')
                : hint
            }
          >
            <InputNumber
              id={key}
              min={min ?? 1}
              max={key === 'verbosity' ? 5 : undefined}
              precision={0}
              value={parseConfiguredNumber(value(key)) ?? null}
              onChange={(next) => change(key, next == null ? '' : String(next))}
              style={{ width: 230, maxWidth: '100%' }}
            />
          </Form.Item>
        ))}
        {engine === 'postgresql' && (
          <>
            {pgTuningOptions.map(
              ({ key, label, unit, hint, min, defaultVal }) => (
                <Form.Item key={key} label={label} htmlFor={key} extra={hint}>
                  <InputNumber
                    id={key}
                    min={min ?? 1}
                    precision={0}
                    suffix={unit}
                    value={parsePGUnitNumber(value(key), unit) ?? defaultVal}
                    onChange={(next) =>
                      change(key, next == null ? '' : `${next}${unit ?? ''}`)
                    }
                    style={{ width: 230, maxWidth: '100%' }}
                  />
                </Form.Item>
              ),
            )}
            <Form.Item label="listen_addresses">
              <Select
                aria-label="listen_addresses"
                value={
                  (value('listen_addresses') || '*').replace(
                    /^['"]|['"]$/g,
                    '',
                  ) === 'localhost'
                    ? 'localhost'
                    : '*'
                }
                onChange={(next) => change('listen_addresses', next)}
                options={[
                  { label: translate('ui.localhost'), value: 'localhost' },
                  { label: translate('ui.all_addresses_2'), value: '*' },
                ]}
                style={{ width: 230, maxWidth: '100%' }}
              />
            </Form.Item>
          </>
        )}
        {engine === 'redis' && (
          <>
            <Form.Item label={translate('ui.memory_phase_out_strategy')}>
              <Select
                aria-label={translate('ui.memory_phase_out_strategy')}
                value={value('maxmemory-policy')}
                onChange={(next) => change('maxmemory-policy', next)}
                options={evictionPolicies.map((policy) => ({
                  label: policy,
                  value: policy,
                }))}
                style={{ width: 230, maxWidth: '100%' }}
              />
            </Form.Item>
            <Form.Item
              label={bi('AOF 持久化', 'AOF Persistence')}
              extra={bi(
                '开启时等待 AOF 重写完成。关闭前须已启用 RDB 自动快照。保存关闭操作时会短暂停机，完成快照后重启 Redis。',
                'Enabling waits for the AOF rewrite. Disabling requires scheduled RDB snapshots and briefly stops Redis to take a final snapshot before restarting.',
              )}
            >
              <Switch
                aria-label={bi('AOF 持久化', 'AOF Persistence')}
                checked={(value('appendonly') || 'no') === 'yes'}
                disabled={!running}
                onChange={(checked) =>
                  change('appendonly', checked ? 'yes' : 'no')
                }
              />
            </Form.Item>
            {(value('appendonly') || 'no') === 'yes' && (
              <Form.Item label={bi('AOF 刷盘策略', 'AOF Fsync Policy')}>
                <Select
                  aria-label={bi('AOF 刷盘策略', 'AOF Fsync Policy')}
                  value={value('appendfsync') || 'everysec'}
                  onChange={(next) => change('appendfsync', next)}
                  options={[
                    {
                      value: 'everysec',
                      label: bi(
                        '每秒同步 (everysec · 推荐)',
                        'Every second (everysec · Recommended)',
                      ),
                    },
                    {
                      value: 'always',
                      label: bi(
                        '每次写入同步 (always · 最安全)',
                        'Every write (always · Safest)',
                      ),
                    },
                    {
                      value: 'no',
                      label: bi(
                        '由系统决定 (no · 性能最高)',
                        'OS managed (no · Fastest)',
                      ),
                    },
                  ]}
                  style={{ width: 260, maxWidth: '100%' }}
                />
              </Form.Item>
            )}
            <Form.Item
              label={bi('Redis 密码', 'Redis Password')}
              extra={bi(
                '开启远程访问或主从复制前必须设置访问密码；保存后立即生效并持久化',
                'Required for remote access and replication; takes effect immediately',
              )}
            >
              <Space>
                <Input.Password
                  aria-label={bi('Redis 密码', 'Redis Password')}
                  value={redisPasswordValue}
                  onChange={(e) => setRedisPasswordDraft(e.target.value)}
                  placeholder={bi('无密码', 'No password')}
                  style={{ width: 230, maxWidth: '100%' }}
                />
                <Button
                  onClick={() => {
                    const chars =
                      'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%^&*';
                    const bytes = new Uint8Array(20);
                    crypto.getRandomValues(bytes);
                    const generated = Array.from(
                      bytes,
                      (b) => chars[b % chars.length],
                    ).join('');
                    setRedisPasswordDraft(generated);
                  }}
                >
                  {bi('随机生成', 'Generate')}
                </Button>
              </Space>
            </Form.Item>
          </>
        )}
        {engine === 'mongodb' && (
          <>
            <Form.Item
              label={translate('ui.wiredtiger_cache_cap')}
              extra={translate('ui.unit_gb_support_decimals_e_g_0_5')}
            >
              <InputNumber
                aria-label={translate('ui.wiredtiger_cache_cap')}
                min={0.25}
                max={1024}
                step={0.25}
                placeholder={translate('ui.default')}
                value={parseConfiguredNumber(value('cacheSizeGB')) ?? null}
                onChange={(next) =>
                  change('cacheSizeGB', next == null ? '' : String(next))
                }
                style={{ width: 230, maxWidth: '100%' }}
              />
            </Form.Item>
            <Form.Item label={translate('ui.slow_query_analysis')}>
              <Select
                aria-label={translate('ui.slow_query_analysis')}
                value={value('profilingMode') || 'off'}
                onChange={(next) => change('profilingMode', next)}
                options={[
                  { label: translate('ui.close_off'), value: 'off' },
                  {
                    label: translate('ui.record_slow_query_only_slowop'),
                    value: 'slowOp',
                  },
                  {
                    label: translate('ui.record_all_operations_all'),
                    value: 'all',
                  },
                ]}
                style={{ width: 230, maxWidth: '100%' }}
              />
            </Form.Item>
            <Form.Item label={translate('ui.security_certification')}>
              <Switch
                aria-label={translate('ui.security_certification')}
                checked={value('authorization') !== 'disabled'}
                onChange={(enabled) =>
                  change('authorization', enabled ? 'enabled' : 'disabled')
                }
              />
            </Form.Item>
          </>
        )}
        <Form.Item className="application-settings-actions">
          <Space wrap>
            <Button
              type="primary"
              htmlType="submit"
              loading={save.isPending || saveRedisPassword.isPending}
              disabled={
                !redisPasswordChanged &&
                !Object.keys(draft).some(
                  (key) => draft[key] !== (original[key] ?? ''),
                )
              }
            >
              {translate('ui.save_configuration')}
            </Button>
            {running && (
              <Button onClick={onRestart}>
                {translate('ui.resume_instance')}
              </Button>
            )}
            <Typography.Text type="secondary">
              {appliesOnRestart}
            </Typography.Text>
          </Space>
        </Form.Item>
      </ApplicationSettingsForm>
    </Space>
  );
}

function ratio(value: number, total: number) {
  return total > 0 ? `${((value / total) * 100).toFixed(2)}%` : '—';
}
const redisMetrics = [
  ['uptime_in_days', translate('ui.number_of_days_running')],
  ['tcp_port', translate('ui.container_listening_port')],
  ['connected_clients', translate('ui.current_clients')],
  ['used_memory_rss_human', translate('ui.deposits_in_the_actual_system')],
  ['used_memory_human', translate('ui.current_allocated_memory')],
  ['used_memory_peak_human', translate('ui.historical_distribution_peak')],
  ['mem_fragmentation_ratio', translate('ui.memory_debris_ratio')],
  ['total_connections_received', translate('ui.cumulative_client_connection')],
  ['total_commands_processed', translate('ui.cumulative_enforcement_orders')],
  ['instantaneous_ops_per_sec', translate('ui.commands_per_second')],
  ['keyspace_hits', translate('ui.number_of_hits_2')],
  ['keyspace_misses', translate('ui.number_of_failed_keys')],
  ['hit', translate('ui.key_hit_rate')],
  ['latest_fork_usec', translate('ui.last_fork_time_microseconds')],
];
const memcachedMetrics = [
  ['bind', translate('ui.the_address_of_this_machine')],
  ['host_port', translate('ui.port_of_this_machine')],
  ['limit_maxbytes', translate('ui.maximum_cache_capacity')],
  ['maxconns', translate('ui.maximum_number_of_connections')],
  ['curr_connections', translate('ui.current_number_of_connections')],
  ['cmd_get', translate('ui.get_request')],
  ['get_hits', translate('ui.get_hits')],
  ['get_misses', translate('ui.get_uncut')],
  ['hit', translate('ui.get_hit_rate')],
  ['curr_items', translate('ui.current_cache_entry_number')],
  ['evictions', translate('ui.number_of_cumulative_phase_out_entries')],
  ['bytes', translate('ui.cache_capacity_used')],
  ['bytes_read', translate('ui.cumulative_receipt')],
  ['bytes_written', translate('ui.cumulative_send')],
];
function bytes(value: string | undefined) {
  return value == null ? '—' : formatSize(Number(value));
}
export function DatabaseStatus({
  engine,
  id,
  running,
}: Target & { running: boolean }) {
  const realtime = engine === 'mysql' || engine === 'redis';
  const [live, setLive] = useState(true);
  const query = useQuery({
    queryKey: ['database-instance', engine, id, 'status'],
    queryFn: ({ signal }) =>
      databaseDiagnostics<DatabaseMetrics>(engine, id, 'status', signal),
    enabled: running,
    refetchInterval: (observer) =>
      realtime && live && running && !observer.state.error ? 3000 : false,
    refetchOnWindowFocus: realtime && live,
    retry: false,
  });
  const values = query.data?.metrics ?? {};
  const n = (key: string) => Number(values[key] ?? 0);
  const uptime = n('uptime');
  const paired = (key: string, max: string) =>
    `${values[key] ?? '—'} / ${values[max] ?? '—'}`;
  const mysql = engine === 'mysql';
  const display =
    engine === 'redis'
      ? {
          ...values,
          hit: ratio(
            n('keyspace_hits'),
            n('keyspace_hits') + n('keyspace_misses'),
          ),
        }
      : {
          ...values,
          bind: '127.0.0.1',
          maxconns: query.data?.variables?.maxconns,
          hit: ratio(n('get_hits'), n('get_hits') + n('get_misses')),
          limit_maxbytes: bytes(values.limit_maxbytes),
          bytes: bytes(values.bytes),
          bytes_read: bytes(values.bytes_read),
          bytes_written: bytes(values.bytes_written),
        };
  const rows = mysql
    ? [
        [
          translate('ui.active_peak_connections'),
          paired('threads_connected', 'max_used_connections'),
          'threads_connected / max_used_connections',
        ],
        [
          translate('ui.thread_cache_fate_rate'),
          ratio(n('connections') - n('threads_created'), n('connections')),
          'thread_cache_size',
        ],
        [
          translate('ui.myisam_index_hit_rate'),
          ratio(
            n('key_read_requests') - n('key_reads'),
            n('key_read_requests'),
          ),
          'key_buffer_size',
        ],
        [
          translate('ui.innodb_buffer_pool_hit_rate'),
          ratio(
            n('innodb_buffer_pool_read_requests') -
              n('innodb_buffer_pool_reads'),
            n('innodb_buffer_pool_read_requests'),
          ),
          'innodb_buffer_pool_size',
        ],
        [
          translate('ui.ratio_of_disk_to_temporary_table'),
          ratio(n('created_tmp_disk_tables'), n('created_tmp_tables')),
          'created_tmp_disk_tables / created_tmp_tables',
        ],
        [translate('ui.opened_table'), values.open_tables, 'open_tables'],
        [
          translate('ui.number_of_index_scans_not_used'),
          values.select_scan,
          'select_scan',
        ],
        [
          translate('ui.number_of_unindexed_joint_tables'),
          values.select_full_join,
          'select_full_join',
        ],
        [
          translate('ui.sort_number_of_mergers'),
          values.sort_merge_passes,
          'sort_merge_passes',
        ],
      ]
    : engine === 'postgresql'
      ? [
          [
            translate(
              'ui.number_of_processes_currently_associated_with_postgresql',
            ),
            values.processCount,
            translate('ui.postgres_processes'),
          ],
          [
            translate('ui.total_number_of_connections'),
            values.connections,
            'pg_stat_activity',
          ],
          [
            translate('ui.database_occupancy_space'),
            values.sizeKB,
            translate('ui.total_of_all_databases'),
          ],
          [
            translate('ui.start_time'),
            values.startTime ? formatTime(values.startTime) : '—',
            'pg_postmaster_start_time',
          ],
          [
            translate('ui.database_process_numberpid'),
            values.pid,
            translate('ui.main_process_pid'),
          ],
          [translate('ui.database_occupancy_memory'), values.VmRSS, 'VmRSS'],
          [
            translate('ui.the_size_of_the_locked_physical_memory_of'),
            values.VmLck,
            'VmLck',
          ],
          [
            translate('ui.the_peak_of_the_database_assigned_to_physical'),
            values.VmHWM,
            'VmHWM',
          ],
          [
            translate('ui.size_of_the_process_data_section'),
            values.VmData,
            'VmData',
          ],
          [translate('ui.size_of_process_stack'), values.VmStk, 'VmStk'],
          [translate('ui.process_code_size'), values.VmExe, 'VmExe'],
          [
            translate('ui.size_of_the_lib_library_used_by_the'),
            values.VmLib,
            'VmLib',
          ],
          [
            translate('ui.process_takes_the_size_of_swap'),
            values.VmSwap,
            'VmSwap',
          ],
          [translate('ui.size_of_occupied_table'), values.VmPTE, 'VmPTE'],
          [
            translate('ui.number_of_current_signals_to_process'),
            values.SigQ,
            'SigQ',
          ],
        ]
      : (engine === 'redis' ? redisMetrics : memcachedMetrics).map(
          ([key, label]) => [
            key.replace(/_human$/, ''),
            display[key as keyof typeof display],
            label,
          ],
        );
  return (
    <Space direction="vertical" style={fill}>
      <Space wrap>
        <Button
          disabled={!running}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {translate('ui.refresh_status')}
        </Button>
        {realtime && running && (
          <label>
            <Space>
              <Switch
                size="small"
                aria-label={translate('ui.refresh_in_real_time')}
                checked={live}
                onChange={(active) => {
                  setLive(active);
                  if (active) void query.refetch();
                }}
              />
              {translate('ui.refresh_in_real_time')}
            </Space>
          </label>
        )}
        {running && query.data?.sampledAt && (
          <Typography.Text type="secondary">
            {translate('ui.recent_samples')}
            {new Date(query.data.sampledAt).toLocaleTimeString()}
          </Typography.Text>
        )}
      </Space>
      {!running && (
        <Alert
          type="info"
          showIcon
          message={translate('ui.starts_the_instance_and_you_can_view_the')}
        />
      )}
      {query.error && (
        <Alert type="error" showIcon message={query.error.message} />
      )}
      {running && query.isPending && <Skeleton active />}
      {running && query.data && (
        <>
          {realtime && query.data.sampledAt && (
            <DatabaseLiveMetrics
              key={`${engine}:${id}`}
              mysql={mysql}
              sample={{ at: query.data.sampledAt, values }}
            />
          )}
          {mysql && (
            <Descriptions
              bordered
              size="small"
              column={{ xs: 1, sm: 2 }}
              items={[
                {
                  label: translate('ui.start_time'),
                  children: uptime
                    ? formatTime(
                        new Date(
                          query.dataUpdatedAt - uptime * 1000,
                        ).toISOString(),
                      )
                    : '—',
                },
                {
                  label: translate('ui.total_number_of_connections_2'),
                  children: values.connections ?? '—',
                },
                {
                  label: translate('ui.send'),
                  children: bytes(values.bytes_sent),
                },
                {
                  label: translate('ui.received'),
                  children: bytes(values.bytes_received),
                },
                {
                  label: translate('ui.search_on_average_seconds'),
                  children: uptime ? (n('questions') / uptime).toFixed(2) : '—',
                },
                {
                  label: translate(
                    'ui.an_average_of_two_second_visible_submissions_and',
                  ),
                  children: uptime
                    ? ((n('com_commit') + n('com_rollback')) / uptime).toFixed(
                        2,
                      )
                    : '—',
                },
                {
                  label: translate('ui.binary_log'),
                  children: query.data.binlogFile || '—',
                },
                {
                  label: translate('ui.writing_location'),
                  children: query.data.binlogPosition || '—',
                },
              ]}
            />
          )}
          <Table
            size="small"
            rowKey="key"
            scroll={{ x: 'max-content' }}
            pagination={false}
            dataSource={rows.map(([key, value, description]) => ({
              key,
              value,
              description,
            }))}
            columns={[
              { title: translate('ui.fields'), dataIndex: 'key' },
              {
                title: translate('ui.current_value_p'),
                dataIndex: 'value',
                render: (val: string | undefined) => val ?? '—',
              },
              {
                title: translate('ui.description_2'),
                dataIndex: 'description',
              },
            ]}
          />
        </>
      )}
    </Space>
  );
}

type SlowLog = { enabled: boolean; seconds: string; log: TextLog };
type Binlogs = { enabled: boolean; files: BinaryLog[] };
type LogKind = 'error' | 'slow' | 'binlog' | 'log';

export function DatabaseLogs({ engine, id, kind }: Target & { kind: LogKind }) {
  const { modal, message } = App.useApp();
  const [slowView, setSlowView] = useState<'log' | 'analysis'>('log');
  const analyzing = kind === 'slow' && slowView === 'analysis';
  const query = useQuery({
    queryKey: ['database-instance', engine, id, kind],
    queryFn: async ({
      signal,
    }): Promise<{ log?: TextLog; slow?: SlowLog; binlog?: Binlogs }> => {
      if (kind === 'slow') {
        const slow = await databaseDiagnostics<SlowLog>(
          engine,
          id,
          kind,
          signal,
        );
        return { log: slow.log, slow };
      }
      if (kind === 'binlog') {
        return {
          binlog: await databaseDiagnostics<Binlogs>(engine, id, kind, signal),
        };
      }
      const log =
        engine === 'redis'
          ? await databaseDiagnostics<TextLog>(engine, id, kind, signal)
          : await databaseInstanceLog(engine, id, signal);
      return { log };
    },
    enabled: !analyzing,
  });
  const clear = useMutation({
    mutationFn: () => clearMySQLInstanceErrorLog(id),
    onSuccess: () => {
      void query.refetch();
      void message.success(translate('ui.error_log_cleared'));
    },
  });
  const purge = useMutation({
    mutationFn: (name: string) => purgeMySQLBinaryLog(id, name),
    onSuccess: () => {
      void query.refetch();
      void message.success(translate('ui.selected_history_log_cleared'));
    },
  });
  const { log, slow, binlog } = query.data ?? {};
  const slowTabs = kind === 'slow' && engine === 'mysql' && (
    <Segmented
      aria-label={translate('ui.slow_log_view')}
      options={[
        { value: 'log', label: translate('ui.original_log') },
        { value: 'analysis', label: translate('ui.aggregation_analysis') },
      ]}
      value={slowView}
      onChange={setSlowView}
    />
  );
  if (analyzing) {
    return (
      <Space direction="vertical" size="middle" style={fill}>
        {slowTabs}
        <SlowQueryAnalysis id={id} />
      </Space>
    );
  }
  return (
    <Space direction="vertical" size="middle" style={fill}>
      {slowTabs}
      <Space wrap>
        <Button loading={query.isFetching} onClick={() => void query.refetch()}>
          {translate('ui.refresh_logs')}
        </Button>
        {kind === 'error' && log?.clearable && (
          <Button
            danger
            loading={clear.isPending}
            onClick={() =>
              modal.confirm({
                title: translate('ui.empty_the_wrong_log_for_this_instance'),
                onOk: () => clear.mutateAsync(),
              })
            }
          >
            {translate('ui.clear_logs')}
          </Button>
        )}
        {log?.path && <LogPathLink path={log.path} size={log.size} />}
      </Space>
      {query.error && (
        <Alert type="error" showIcon message={query.error.message} />
      )}
      {query.isPending && <Skeleton active />}
      {slow && engine === 'mysql' && (
        <MySQLLogSettings
          engine={engine}
          id={id}
          kind="slow"
          enabled={slow.enabled}
          seconds={slow.seconds}
        />
      )}
      {slow && engine === 'postgresql' && (
        <PostgresSlowLogSettings
          id={id}
          enabled={slow.enabled}
          duration={slow.seconds}
        />
      )}
      {binlog && (
        <>
          <MySQLLogSettings
            engine={engine}
            id={id}
            kind="binlog"
            enabled={binlog.enabled}
          />
          <Typography.Text type="secondary">
            {translate('ui.total_log_size')}{' '}
            {formatSize(
              binlog.files.reduce((total, file) => total + file.size, 0),
            )}
          </Typography.Text>
          <Table
            rowKey="name"
            size="small"
            scroll={{ x: 'max-content' }}
            pagination={false}
            dataSource={binlog.files}
            locale={{ emptyText: translate('ui.there_is_no_binary_log') }}
            columns={[
              { title: translate('ui.file_name'), dataIndex: 'name' },
              {
                title: translate('ui.size'),
                dataIndex: 'size',
                render: (size: number) => formatSize(size),
              },
              {
                title: translate('ui.last_modified_time'),
                dataIndex: 'updatedAt',
                render: (time?: string) => (time ? formatTime(time) : '—'),
              },
              {
                title: translate('ui.actions_2'),
                align: 'right',
                render: (_, file, index) =>
                  index >= binlog.files.length - 1 ? (
                    <Typography.Text type="secondary">
                      {translate('ui.writing')}
                    </Typography.Text>
                  ) : (
                    <Button
                      type="link"
                      danger
                      size="small"
                      disabled={purge.isPending}
                      onClick={() =>
                        modal.confirm({
                          title: translate('ui.clear_to', file.name),
                          content: translate(
                            'ui.this_document_and_earlier_binary_log_will_be',
                          ),
                          okButtonProps: { danger: true },
                          onOk: () => purge.mutateAsync(file.name),
                        })
                      }
                    >
                      {translate('ui.clear_to_this_point')}
                    </Button>
                  ),
              },
            ]}
          />
        </>
      )}
      {log && (
        <>
          {log.truncated && (
            <Typography.Text type="secondary">
              {translate('ui.shows_only_the_latest_log')}
            </Typography.Text>
          )}
          <WebsiteLogContent
            content={log.content}
            downloadPath={log.path}
            downloadSize={log.size}
            loading={query.isFetching}
            dark
            height={
              kind === 'slow'
                ? 'max(260px, calc(72dvh - 300px))'
                : 'max(380px, calc(72dvh - 130px))'
            }
          >
            {slow && !slow.enabled
              ? translate('ui.slow_log_not_enabled')
              : translate('ui.no_logs')}
          </WebsiteLogContent>
        </>
      )}
    </Space>
  );
}

function MySQLLogSettings({
  engine,
  id,
  kind,
  enabled,
  seconds,
}: Target & {
  kind: 'slow' | 'binlog';
  enabled: boolean;
  seconds?: string;
}) {
  const { config, save } = useOptionEditor({ engine, id });
  const [draft, setDraft] = useState<boolean>();
  const [time, setTime] = useState<number | null>();
  if (config.isPending) return <Skeleton active paragraph={false} />;
  if (config.error)
    return <Alert type="error" showIcon message={config.error.message} />;
  const key = kind === 'slow' ? 'slow_query_log' : 'binlog';
  const values = config.data?.values ?? {};
  const stored =
    values[key] === undefined
      ? enabled
      : ['on', 'true', '1', ''].includes(values[key].toLowerCase());
  const currentTime = Number(values.long_query_time ?? seconds ?? 10);
  const commit = () => {
    const changes: Values = {};
    if (draft !== undefined && draft !== stored)
      changes[key] = draft ? '1' : '0';
    if (kind === 'slow' && time != null && time !== currentTime)
      changes.long_query_time = String(time);
    save.mutate(changes, {
      onSuccess: () => {
        setDraft(undefined);
        setTime(undefined);
      },
    });
  };
  const label =
    kind === 'slow'
      ? translate('ui.slow_query_log')
      : translate('ui.binary_log');
  return (
    <ApplicationSettingsForm style={fill}>
      <Form.Item
        label={label}
        extra={translate(
          'ui.current_5',
          enabled ? translate('ui.enabled_2') : translate('ui.disabled_2'),
          appliesOnRestart,
        )}
      >
        <Switch
          aria-label={label}
          checked={draft ?? stored}
          onChange={setDraft}
        />
      </Form.Item>
      {kind === 'slow' && (
        <Form.Item label={translate('ui.quickquery_threshold')}>
          <InputNumber
            aria-label={translate('ui.quickquery_threshold')}
            min={0}
            max={31536000}
            suffix={translate('ui.sec_3')}
            value={time === undefined ? currentTime : time}
            onChange={setTime}
          />
        </Form.Item>
      )}
      <Form.Item className="application-settings-actions">
        <Button
          loading={save.isPending}
          onClick={commit}
          disabled={
            (draft === undefined || draft === stored) &&
            (time == null || time === currentTime)
          }
        >
          {translate('ui.save_2')}
        </Button>
      </Form.Item>
    </ApplicationSettingsForm>
  );
}

function PostgresSlowLogSettings({
  id,
  enabled,
  duration,
}: {
  id: string;
  enabled: boolean;
  duration?: string;
}) {
  const { config, save } = useOptionEditor({ engine: 'postgresql', id });
  const raw = config.data?.values.log_min_duration_statement;
  const parsed = raw !== undefined ? Number(raw) : enabled ? 1000 : -1;
  const currentEnabled = Number.isFinite(parsed) && parsed >= 0;
  const currentMs = currentEnabled ? parsed : 1000;
  const [draftEnabled, setDraftEnabled] = useState<boolean>();
  const [draftMs, setDraftMs] = useState<number | null>();

  if (config.isPending || config.error) return null;

  const activeEnabled = draftEnabled ?? currentEnabled;
  const activeMs = draftMs ?? currentMs;
  const dirty =
    (draftEnabled !== undefined && draftEnabled !== currentEnabled) ||
    (activeEnabled && draftMs != null && draftMs !== currentMs);

  const commit = () => {
    const val = activeEnabled
      ? String(Math.max(0, Math.round(activeMs)))
      : '-1';
    void save.mutateAsync(
      { log_min_duration_statement: val },
      {
        onSuccess: () => {
          setDraftEnabled(undefined);
          setDraftMs(undefined);
        },
      },
    );
  };

  return (
    <ApplicationSettingsForm style={fill}>
      <Form.Item
        label={translate('ui.slow_query_log')}
        extra={translate(
          'ui.current_5',
          enabled
            ? translate('ui.enabled_1', duration || '0ms')
            : translate('ui.disabled_2'),
          appliesOnRestart,
        )}
      >
        <Switch
          aria-label={translate('ui.slow_query_log')}
          checked={activeEnabled}
          onChange={setDraftEnabled}
        />
      </Form.Item>
      {activeEnabled && (
        <Form.Item label={translate('ui.quickquery_threshold')}>
          <InputNumber
            aria-label={translate('ui.quickquery_threshold')}
            min={0}
            max={3600000}
            precision={0}
            suffix="ms"
            value={activeMs}
            onChange={setDraftMs}
          />
        </Form.Item>
      )}
      <Form.Item className="application-settings-actions">
        <Button loading={save.isPending} onClick={commit} disabled={!dirty}>
          {translate('ui.save_2')}
        </Button>
      </Form.Item>
    </ApplicationSettingsForm>
  );
}

export function PostgresExtensions({
  id,
  running,
}: {
  id: string;
  running: boolean;
}) {
  const { message, modal } = App.useApp();
  const [dbName, setDbName] = useState('postgres');
  const [keyword, setKeyword] = useState('');

  const query = useQuery({
    queryKey: ['database-instance', 'postgresql', id, 'extensions', dbName],
    queryFn: ({ signal }) => pgExtensions(id, dbName, signal),
    enabled: running,
  });

  const install = useMutation({
    mutationFn: (name: string) => pgInstallExtension(id, dbName, name),
    onSuccess: (_data, name) => {
      void query.refetch();
      void message.success(translate('ui.extension_installed', name));
    },
  });

  const uninstall = useMutation({
    mutationFn: (name: string) => pgUninstallExtension(id, dbName, name),
    onSuccess: (_data, name) => {
      void query.refetch();
      void message.success(translate('ui.extension_uninstalled', name));
    },
  });

  const list = (query.data?.list ?? []).filter((item) => {
    const q = keyword.trim().toLowerCase();
    if (!q) return true;
    return (
      item.name.toLowerCase().includes(q) ||
      item.comment.toLowerCase().includes(q)
    );
  });

  return (
    <Space direction="vertical" size="middle" style={fill}>
      {!running && (
        <Alert
          type="info"
          showIcon
          message={translate(
            'ui.manages_postgresql_extensions_after_the_instance_is_started',
          )}
        />
      )}
      {query.error && (
        <Alert type="error" showIcon message={query.error.message} />
      )}
      <Space wrap>
        <Select
          aria-label={translate('ui.target_database')}
          style={{ width: 200 }}
          value={dbName}
          disabled={!running}
          options={(query.data?.databases ?? ['postgres']).map((db) => ({
            value: db,
            label: db,
          }))}
          onChange={setDbName}
        />
        <Input.Search
          allowClear
          placeholder={translate('ui.search_for_extension_name_or_description')}
          onSearch={setKeyword}
          onChange={(e) => setKeyword(e.target.value)}
          style={{ width: 240, maxWidth: '100%' }}
        />
        <Button
          disabled={!running}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {translate('ui.refresh_2')}
        </Button>
      </Space>
      {running && (
        <Table<PGExtension>
          size="small"
          rowKey="name"
          loading={query.isLoading}
          dataSource={list}
          scroll={{ x: 640, y: 'calc(72dvh - 210px)' }}
          pagination={{
            pageSize: 20,
            showTotal: (t) => translate('ui.extensions', t),
          }}
          columns={[
            {
              title: translate('ui.extension_name'),
              dataIndex: 'name',
              width: 170,
              ellipsis: true,
              render: (v: string) => (
                <Typography.Text strong>{v}</Typography.Text>
              ),
            },
            {
              title: translate('ui.version'),
              width: 90,
              render: (_, row) =>
                row.installedVersion || row.defaultVersion || '—',
            },
            {
              title: translate('ui.status_3'),
              width: 85,
              render: (_, row) =>
                row.installedVersion ? (
                  <Tag color="success">{translate('ui.installed')}</Tag>
                ) : (
                  <Tag>{translate('ui.not_installed')}</Tag>
                ),
            },
            {
              title: translate('ui.description_2'),
              dataIndex: 'comment',
              width: 240,
              ellipsis: true,
            },
            {
              title: translate('ui.actions_2'),
              width: 80,
              fixed: 'right',
              render: (_, row) =>
                row.installedVersion ? (
                  <Button
                    type="link"
                    danger
                    size="small"
                    style={{ padding: 0 }}
                    loading={uninstall.isPending}
                    onClick={() =>
                      modal.confirm({
                        title: translate('ui.uninstall_extension', row.name),
                        content: translate(
                          'ui.from_database_remove_this_extension',
                          dbName,
                        ),
                        okButtonProps: { danger: true },
                        onOk: () => uninstall.mutateAsync(row.name),
                      })
                    }
                  >
                    {translate('ui.uninstall')}
                  </Button>
                ) : (
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    loading={install.isPending}
                    onClick={() => install.mutate(row.name)}
                  >
                    {translate('ui.install')}
                  </Button>
                ),
            },
          ]}
        />
      )}
    </Space>
  );
}
