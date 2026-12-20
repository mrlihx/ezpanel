import { bi, t as translate } from '../../i18n';
import { useMemo, useState } from 'react';
import {
  Button,
  Divider,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Typography,
} from 'antd';
import { SPACING } from '../../styles/tokens';

type MySQLFieldUnit = 'count' | 'MB' | 'KB';

type MySQLFieldDef = {
  key: keyof MySQLNumericValues;
  unit: MySQLFieldUnit;
  hint: string;
  min: number;
  step?: number;
};

type MySQLNumericValues = {
  table_open_cache: number;
  thread_cache_size: number;
  key_buffer_size: number;
  tmp_table_size: number;
  innodb_buffer_pool_size: number;
  innodb_log_buffer_size: number;
  max_connections: number;
  sort_buffer_size: number;
  read_buffer_size: number;
  read_rnd_buffer_size: number;
  join_buffer_size: number;
  thread_stack: number;
  binlog_cache_size: number;
};

const mysqlFields: MySQLFieldDef[] = [
  {
    key: 'table_open_cache',
    unit: 'count',
    hint: bi('表缓存', 'Table open cache'),
    min: 1,
  },
  {
    key: 'thread_cache_size',
    unit: 'count',
    hint: bi('线程池大小', 'Thread cache size'),
    min: 0,
  },
  {
    key: 'key_buffer_size',
    unit: 'MB',
    hint: bi('MB，用于索引的缓冲区大小', 'MB, MyISAM index buffer size'),
    min: 1,
  },
  {
    key: 'tmp_table_size',
    unit: 'MB',
    hint: bi('MB，临时表缓存大小', 'MB, in-memory temporary table size'),
    min: 1,
  },
  {
    key: 'innodb_buffer_pool_size',
    unit: 'MB',
    hint: bi('MB，InnoDB 缓冲区大小', 'MB, InnoDB buffer pool size'),
    min: 5,
  },
  {
    key: 'innodb_log_buffer_size',
    unit: 'MB',
    hint: bi('MB，InnoDB 日志缓冲区大小', 'MB, InnoDB log buffer size'),
    min: 1,
  },
  {
    key: 'max_connections',
    unit: 'count',
    hint: bi('最大连接数', 'Max concurrent connections'),
    min: 1,
  },
  {
    key: 'sort_buffer_size',
    unit: 'KB',
    hint: bi(
      'KB * 连接数，每个线程排序的缓冲大小',
      'KB per connection, sort buffer size',
    ),
    min: 32,
  },
  {
    key: 'read_buffer_size',
    unit: 'KB',
    hint: bi(
      'KB * 连接数，读入缓冲区大小',
      'KB per connection, sequential read buffer size',
    ),
    min: 8,
  },
  {
    key: 'read_rnd_buffer_size',
    unit: 'KB',
    hint: bi(
      'KB * 连接数，随机读取缓冲区大小',
      'KB per connection, random read buffer size',
    ),
    min: 1,
  },
  {
    key: 'join_buffer_size',
    unit: 'KB',
    hint: bi(
      'KB * 连接数，关联表缓存大小',
      'KB per connection, join buffer size',
    ),
    min: 1,
  },
  {
    key: 'thread_stack',
    unit: 'KB',
    hint: bi(
      'KB * 连接数，每个线程的堆栈大小',
      'KB per connection, thread stack size',
    ),
    min: 128,
  },
  {
    key: 'binlog_cache_size',
    unit: 'KB',
    hint: bi(
      'KB * 连接数，二进制日志缓存大小（4 的倍数）',
      'KB per connection, binary log cache size (multiple of 4)',
    ),
    min: 4,
    step: 4,
  },
];

const mysqlPresets: {
  key: string;
  label: string;
  values: MySQLNumericValues;
}[] = [
  {
    key: '1-2g',
    label: '1–2GB',
    values: {
      table_open_cache: 128,
      thread_cache_size: 16,
      key_buffer_size: 16,
      tmp_table_size: 32,
      innodb_buffer_pool_size: 128,
      innodb_log_buffer_size: 8,
      max_connections: 100,
      sort_buffer_size: 256,
      read_buffer_size: 256,
      read_rnd_buffer_size: 256,
      join_buffer_size: 256,
      thread_stack: 256,
      binlog_cache_size: 32,
    },
  },
  {
    key: '2-4g',
    label: '2–4GB',
    values: {
      table_open_cache: 256,
      thread_cache_size: 32,
      key_buffer_size: 32,
      tmp_table_size: 64,
      innodb_buffer_pool_size: 256,
      innodb_log_buffer_size: 16,
      max_connections: 200,
      sort_buffer_size: 512,
      read_buffer_size: 512,
      read_rnd_buffer_size: 256,
      join_buffer_size: 256,
      thread_stack: 256,
      binlog_cache_size: 32,
    },
  },
  {
    key: '4-8g',
    label: '4–8GB',
    values: {
      table_open_cache: 512,
      thread_cache_size: 64,
      key_buffer_size: 64,
      tmp_table_size: 128,
      innodb_buffer_pool_size: 512,
      innodb_log_buffer_size: 16,
      max_connections: 300,
      sort_buffer_size: 1024,
      read_buffer_size: 1024,
      read_rnd_buffer_size: 256,
      join_buffer_size: 256,
      thread_stack: 256,
      binlog_cache_size: 32,
    },
  },
  {
    key: '8-16g',
    label: '8–16GB',
    values: {
      table_open_cache: 1024,
      thread_cache_size: 128,
      key_buffer_size: 128,
      tmp_table_size: 256,
      innodb_buffer_pool_size: 2048,
      innodb_log_buffer_size: 32,
      max_connections: 500,
      sort_buffer_size: 1024,
      read_buffer_size: 1024,
      read_rnd_buffer_size: 512,
      join_buffer_size: 512,
      thread_stack: 256,
      binlog_cache_size: 64,
    },
  },
  {
    key: '16-32g',
    label: '16–32GB',
    values: {
      table_open_cache: 2048,
      thread_cache_size: 256,
      key_buffer_size: 256,
      tmp_table_size: 256,
      innodb_buffer_pool_size: 4096,
      innodb_log_buffer_size: 64,
      max_connections: 800,
      sort_buffer_size: 2048,
      read_buffer_size: 2048,
      read_rnd_buffer_size: 1024,
      join_buffer_size: 1024,
      thread_stack: 256,
      binlog_cache_size: 64,
    },
  },
  {
    key: '32-48g',
    label: '32–48GB',
    values: {
      table_open_cache: 2048,
      thread_cache_size: 256,
      key_buffer_size: 256,
      tmp_table_size: 512,
      innodb_buffer_pool_size: 8192,
      innodb_log_buffer_size: 64,
      max_connections: 1000,
      sort_buffer_size: 2048,
      read_buffer_size: 2048,
      read_rnd_buffer_size: 1024,
      join_buffer_size: 1024,
      thread_stack: 256,
      binlog_cache_size: 128,
    },
  },
  {
    key: '48-64g',
    label: '48–64GB',
    values: {
      table_open_cache: 4096,
      thread_cache_size: 256,
      key_buffer_size: 512,
      tmp_table_size: 512,
      innodb_buffer_pool_size: 12288,
      innodb_log_buffer_size: 64,
      max_connections: 1500,
      sort_buffer_size: 2048,
      read_buffer_size: 2048,
      read_rnd_buffer_size: 1024,
      join_buffer_size: 1024,
      thread_stack: 256,
      binlog_cache_size: 128,
    },
  },
  {
    key: '64-96g',
    label: '64–96GB',
    values: {
      table_open_cache: 4096,
      thread_cache_size: 512,
      key_buffer_size: 512,
      tmp_table_size: 1024,
      innodb_buffer_pool_size: 16384,
      innodb_log_buffer_size: 128,
      max_connections: 2000,
      sort_buffer_size: 2048,
      read_buffer_size: 2048,
      read_rnd_buffer_size: 1024,
      join_buffer_size: 1024,
      thread_stack: 256,
      binlog_cache_size: 128,
    },
  },
  {
    key: '96-128g',
    label: '96–128GB',
    values: {
      table_open_cache: 4096,
      thread_cache_size: 512,
      key_buffer_size: 512,
      tmp_table_size: 1024,
      innodb_buffer_pool_size: 24576,
      innodb_log_buffer_size: 128,
      max_connections: 2500,
      sort_buffer_size: 4096,
      read_buffer_size: 2048,
      read_rnd_buffer_size: 1024,
      join_buffer_size: 2048,
      thread_stack: 256,
      binlog_cache_size: 128,
    },
  },
  {
    key: '128-256g',
    label: '128–256GB',
    values: {
      table_open_cache: 4096,
      thread_cache_size: 512,
      key_buffer_size: 1024,
      tmp_table_size: 2048,
      innodb_buffer_pool_size: 32768,
      innodb_log_buffer_size: 256,
      max_connections: 3000,
      sort_buffer_size: 4096,
      read_buffer_size: 2048,
      read_rnd_buffer_size: 2048,
      join_buffer_size: 2048,
      thread_stack: 256,
      binlog_cache_size: 256,
    },
  },
];

function parseBytesToUnit(
  raw: string | undefined,
  unit: MySQLFieldUnit,
  fallback: number,
): number {
  if (!raw) return fallback;
  const trimmed = raw.trim();
  const m = /^([0-9]+)\s*([kmg]b?)?$/i.exec(trimmed);
  if (!m) return fallback;
  let bytes = Number(m[1]);
  const suffix = (m[2] ?? '').toLowerCase();
  if (suffix.startsWith('g')) bytes *= 1024 ** 3;
  else if (suffix.startsWith('m')) bytes *= 1024 ** 2;
  else if (suffix.startsWith('k')) bytes *= 1024;
  if (unit === 'MB') return Math.max(1, Math.round(bytes / (1024 * 1024)));
  if (unit === 'KB') return Math.max(1, Math.round(bytes / 1024));
  return Math.round(bytes);
}

function unitToBytes(val: number, unit: MySQLFieldUnit): string {
  const n = Math.max(0, Math.round(val));
  if (unit === 'MB') return String(n * 1024 * 1024);
  if (unit === 'KB') return String(n * 1024);
  return String(n);
}

function calcMaxMemoryMB(v: MySQLNumericValues): string {
  const globalMB =
    (v.key_buffer_size || 0) +
    (v.tmp_table_size || 0) +
    (v.innodb_buffer_pool_size || 0) +
    (v.innodb_log_buffer_size || 0);
  const perConnKB =
    (v.sort_buffer_size || 0) +
    (v.read_buffer_size || 0) +
    (v.read_rnd_buffer_size || 0) +
    (v.join_buffer_size || 0) +
    (v.thread_stack || 0) +
    (v.binlog_cache_size || 0);
  const total = globalMB + ((v.max_connections || 0) * perConnKB) / 1024;
  return String(Number(total.toFixed(3)));
}

export default function MySQLPerformancePanel({
  original,
  saving,
  onSave,
  onRestart,
}: {
  original: Record<string, string>;
  saving: boolean;
  onSave: (byteValues: Record<string, string>) => Promise<unknown>;
  onRestart: () => void;
}) {
  const fallback = mysqlPresets[1].values;
  const initialValues = useMemo<MySQLNumericValues>(() => {
    const out = { ...fallback };
    for (const f of mysqlFields) {
      out[f.key] = parseBytesToUnit(original[f.key], f.unit, fallback[f.key]);
    }
    return out;
  }, [original, fallback]);

  const [values, setValues] = useState<MySQLNumericValues>(initialValues);

  const matchedPreset = useMemo(() => {
    const hit = mysqlPresets.find((p) =>
      mysqlFields.every((f) => p.values[f.key] === values[f.key]),
    );
    return hit ? hit.key : 'custom';
  }, [values]);

  const maxMemoryMB = useMemo(() => calcMaxMemoryMB(values), [values]);

  const handleSave = async () => {
    const payload: Record<string, string> = {};
    for (const f of mysqlFields) {
      let val = values[f.key];
      if (f.key === 'binlog_cache_size') {
        val = Math.max(4, Math.round(val / 4) * 4);
      }
      payload[f.key] = unitToBytes(val, f.unit);
    }
    await onSave(payload);
  };

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      <Space align="center" size={SPACING.lg} wrap>
        <Space align="center" size={SPACING.sm}>
          <Typography.Text>{bi('优化方案', 'Preset')}</Typography.Text>
          <Select
            style={{ width: 150 }}
            value={matchedPreset}
            onChange={(key) => {
              const preset = mysqlPresets.find((p) => p.key === key);
              if (preset) setValues({ ...preset.values });
            }}
            options={[
              { value: 'custom', label: bi('自定义', 'Custom') },
              ...mysqlPresets.map((p) => ({ value: p.key, label: p.label })),
            ]}
          />
        </Space>
        <Space align="center" size={SPACING.sm}>
          <Typography.Text>
            {bi('最大使用内存', 'Est. Max Memory')}
          </Typography.Text>
          <Input
            readOnly
            value={maxMemoryMB}
            addonAfter="MB"
            style={{ width: 170 }}
          />
        </Space>
      </Space>
      <Divider style={{ margin: '4px 0' }} />
      <Form
        layout="horizontal"
        labelCol={{ flex: '210px' }}
        wrapperCol={{ flex: 'auto' }}
        colon={false}
        style={{ maxWidth: 740 }}
      >
        {mysqlFields.map((field) => (
          <Form.Item
            key={field.key}
            label={field.key}
            style={{ marginBottom: SPACING.sm }}
          >
            <Space align="center" size={SPACING.md}>
              <InputNumber
                style={{ width: 150 }}
                min={field.min}
                step={field.step ?? 1}
                precision={0}
                value={values[field.key]}
                onChange={(next) => {
                  if (typeof next === 'number' && !Number.isNaN(next)) {
                    setValues((prev) => ({ ...prev, [field.key]: next }));
                  }
                }}
              />
              <Typography.Text type="secondary" style={{ fontSize: 13 }}>
                {field.hint}
              </Typography.Text>
            </Space>
          </Form.Item>
        ))}
        <Form.Item label=" " style={{ marginTop: SPACING.md, marginBottom: 0 }}>
          <Space align="center" wrap size={SPACING.md}>
            <Button
              type="primary"
              loading={saving}
              onClick={() => void handleSave()}
            >
              {translate('ui.save_2')}
            </Button>
            <Button onClick={onRestart}>
              {bi('重启数据库', 'Restart Database')}
            </Button>
            <Typography.Text type="secondary" style={{ fontSize: 13 }}>
              {bi(
                '* 修改配置后，需重启数据库生效',
                '* Restart the database after saving for changes to take effect',
              )}
            </Typography.Text>
          </Space>
        </Form.Item>
      </Form>
    </Space>
  );
}
