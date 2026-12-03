import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Checkbox,
  Flex,
  Form,
  Input,
  InputNumber,
  Radio,
  Select,
  Skeleton,
  Space,
  Switch,
  Tag,
  Typography,
  theme,
} from 'antd';
import { FolderOpenOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  cronTypes,
  backupStorages,
  saveCron,
  cronSites,
  type Cron,
  type CronInput,
} from '../../api/cron';
import { servers, databaseList } from '../../api/database';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { panelSettings } from '../../api/settings';
import type { Website } from '../../api/website';
import DirectoryPicker from '../file/DirectoryPicker';
import URLFields from './URLFields';
import { useIsAdmin } from '../../stores/auth';
import './cron.css';
const CodeEditor = lazy(() => import('../../components/CodeEditor'));
const allDatabasesValue = ':all';
const projectLabels: Record<Website['projectType'], string> = {
  python: 'Python项目',
  go: 'Go项目',
  nodejs: 'Node.js项目',
  java: 'Java项目',
  php: 'PHP项目',
  proxy: '反向代理',
};

function scheduleFields(expression?: string) {
  const fields = {
    cycle: expression ? 'custom' : 'daily',
    minute: 0,
    hour: 3,
    step: 1,
    week: 1,
    day: 1,
  };
  if (!expression) return fields;
  const parts = expression.trim().split(/\s+/);
  if (parts.length !== 5) return fields;
  const [minute, hour, day, month, week] = parts;
  if (
    minute === '*' &&
    hour === '*' &&
    day === '*' &&
    month === '*' &&
    week === '*'
  ) {
    return { ...fields, cycle: 'every_minute' };
  }
  const between = (value: string, min: number, max: number) =>
    /^\d+$/.test(value) && Number(value) >= min && Number(value) <= max;
  const stepOf = (value: string) =>
    /^\*\/\d+$/.test(value) ? Number(value.slice(2)) : 0;
  const minuteStep = stepOf(minute);
  const hourStep = stepOf(hour);
  const dayStep = stepOf(day);
  if (month !== '*' || !between(minute, 0, 59)) {
    if (
      hour === '*' &&
      day === '*' &&
      month === '*' &&
      week === '*' &&
      minuteStep >= 1 &&
      minuteStep <= 59
    ) {
      return { ...fields, cycle: 'minutes', step: minuteStep };
    }
    return fields;
  }
  fields.minute = Number(minute);
  if (day === '*' && week === '*') {
    if (hour === '*') return { ...fields, cycle: 'hourly' };
    if (hourStep >= 1 && hourStep <= 23)
      return { ...fields, cycle: 'hours', step: hourStep };
  }
  if (!between(hour, 0, 23)) return fields;
  fields.hour = Number(hour);
  if (day === '*' && week === '*') return { ...fields, cycle: 'daily' };
  if (week === '*' && dayStep >= 1 && dayStep <= 31)
    return { ...fields, cycle: 'days', step: dayStep };
  if (day === '*' && between(week, 0, 6))
    return { ...fields, cycle: 'weekly', week: Number(week) };
  if (week === '*' && between(day, 1, 31))
    return { ...fields, cycle: 'monthly', day: Number(day) };
  return fields;
}

function parseCronField(
  token: string,
  min: number,
  max: number,
  isDow = false,
): Set<number> | null {
  const out = new Set<number>();
  for (const part of token.split(',')) {
    const seg = part.trim();
    if (!seg) return null;
    const [rangePart, stepPart] = seg.split('/');
    const step = stepPart !== undefined ? Number(stepPart) : 1;
    if (!Number.isInteger(step) || step <= 0) return null;

    let start = min;
    let end = max;
    if (rangePart !== '*') {
      if (rangePart.includes('-')) {
        const [a, b] = rangePart.split('-').map(Number);
        if (!Number.isInteger(a) || !Number.isInteger(b)) return null;
        start = a;
        end = b;
      } else {
        const v = Number(rangePart);
        if (!Number.isInteger(v)) return null;
        start = v;
        end = stepPart !== undefined ? max : v;
      }
    }
    if (isDow) {
      if (start === 7) start = 0;
      if (end === 7) end = 0;
    }
    if (start < min || end > max || start > end) return null;
    for (let v = start; v <= end; v += step) {
      out.add(isDow && v === 7 ? 0 : v);
    }
  }
  return out.size > 0 ? out : null;
}

function computeNextRuns(expression: string, count = 5): string[] | null {
  const parts = expression.trim().split(/\s+/);
  if (parts.length !== 5) return null;
  const mins = parseCronField(parts[0], 0, 59);
  const hours = parseCronField(parts[1], 0, 23);
  const doms = parseCronField(parts[2], 1, 31);
  const months = parseCronField(parts[3], 1, 12);
  const dows = parseCronField(parts[4], 0, 7, true);
  if (!mins || !hours || !doms || !months || !dows) return null;

  const domWild = parts[2] === '*';
  const dowWild = parts[4] === '*';

  const results: string[] = [];
  const cursor = new Date();
  cursor.setSeconds(0, 0);
  cursor.setMinutes(cursor.getMinutes() + 1);

  const maxIter = 60 * 24 * 366;
  for (let i = 0; i < maxIter && results.length < count; i++) {
    const m = cursor.getMonth() + 1;
    if (!months.has(m)) {
      cursor.setMonth(cursor.getMonth() + 1, 1);
      cursor.setHours(0, 0, 0, 0);
      continue;
    }
    const d = cursor.getDate();
    const dow = cursor.getDay();
    const dayMatch =
      domWild && dowWild
        ? true
        : domWild
          ? dows.has(dow)
          : dowWild
            ? doms.has(d)
            : doms.has(d) || dows.has(dow);
    if (!dayMatch) {
      cursor.setDate(cursor.getDate() + 1);
      cursor.setHours(0, 0, 0, 0);
      continue;
    }
    const h = cursor.getHours();
    if (!hours.has(h)) {
      cursor.setHours(h + 1, 0, 0, 0);
      continue;
    }
    const min = cursor.getMinutes();
    if (mins.has(min)) {
      const pad = (n: number) => String(n).padStart(2, '0');
      results.push(
        `${cursor.getFullYear()}-${pad(m)}-${pad(d)} ${pad(h)}:${pad(min)}:00`,
      );
    }
    cursor.setMinutes(min + 1);
  }
  return results;
}
export default function CronForm({
  initial,
  project,
  onSaved,
  onCancel,
}: {
  initial?: Cron;
  project?: Pick<Website, 'id' | 'name' | 'projectType'>;
  onSaved: () => void;
  onCancel: () => void;
}) {
  const isAdmin = useIsAdmin();
  const typeOptions = isAdmin
    ? cronTypes
    : cronTypes.filter(
        ({ value }) => value !== 'shell' && value !== 'backup_directory',
      );
  const [form] = Form.useForm<CronInput>();
  const { token } = theme.useToken();
  const [savedCycle] = useState(() => scheduleFields(initial?.schedule));
  const [cycle, setCycle] = useState(savedCycle.cycle);
  const [hour, setHour] = useState(savedCycle.hour);
  const [minute, setMinute] = useState(savedCycle.minute);
  const [step, setStep] = useState(savedCycle.step);
  const [week, setWeek] = useState(savedCycle.week);
  const [day, setDay] = useState(savedCycle.day);
  const [custom, setCustom] = useState(initial?.schedule ?? '0 3 * * *');
  const [script, setScript] = useState(initial?.script ?? '#!/bin/bash\n');
  const [busy, setBusy] = useState(false);
  const [choosingDirectory, setChoosingDirectory] = useState<
    'directoryPath' | 'backupDirectory'
  >();
  const type =
    Form.useWatch('type', form) ??
    initial?.type ??
    (project ? 'restart_project' : 'shell');
  const target = Form.useWatch('targetId', form);
  const storage =
    Form.useWatch('backupStorageId', form) ??
    initial?.backupStorageId ??
    'local';
  const keepLocal =
    Form.useWatch('keepLocal', form) ?? initial?.keepLocal ?? false;
  const retentionMode =
    Form.useWatch('retentionMode', form) ?? initial?.retentionMode ?? 'count';
  const showLocalBackup = storage === 'local' || keepLocal;
  const isBackup = ['backup_site', 'backup_db', 'backup_directory'].includes(
    type,
  );
  const storages = useQuery({
    queryKey: ['backup-storages'],
    queryFn: backupStorages,
    enabled: isBackup,
  });
  const settings = useQuery({
    queryKey: ['panel-settings'],
    queryFn: panelSettings,
    enabled: isBackup && showLocalBackup,
  });
  const defaultBackupRoot = settings.data?.backupRoot;
  useEffect(() => {
    if (
      isBackup &&
      showLocalBackup &&
      defaultBackupRoot &&
      !form.getFieldValue('backupDirectory')
    )
      form.setFieldValue('backupDirectory', defaultBackupRoot);
  }, [isBackup, showLocalBackup, defaultBackupRoot, form]);
  const sites = useQuery({
    queryKey: ['cron-site-targets', type],
    queryFn: () => cronSites(type === 'restart_project'),
    enabled: !project && (type === 'backup_site' || type === 'restart_project'),
  });
  const dbServers = useQuery({
    queryKey: ['db-servers'],
    queryFn: servers,
    enabled: type === 'backup_db',
  });
  const dbs = useQuery({
    queryKey: ['cron-db-targets', target],
    queryFn: () => databaseList(target!),
    enabled: type === 'backup_db' && !!target,
  });
  const expression = useMemo(() => {
    switch (cycle) {
      case 'every_minute':
        return '* * * * *';
      case 'daily':
        return `${minute} ${hour} * * *`;
      case 'days':
        return `${minute} ${hour} */${step} * *`;
      case 'hourly':
        return `${minute} * * * *`;
      case 'hours':
        return `${minute} */${step} * * *`;
      case 'minutes':
        return `*/${step} * * * *`;
      case 'weekly':
        return `${minute} ${hour} * * ${week}`;
      case 'monthly':
        return `${minute} ${hour} ${day} * *`;
      default:
        return custom;
    }
  }, [cycle, minute, hour, step, week, day, custom]);
  const nextRuns = useMemo(() => computeNextRuns(expression, 5), [expression]);
  const submit = async (values: CronInput) => {
    setBusy(true);
    try {
      const data: CronInput = {
        name: values.name,
        type: values.type,
        schedule: expression,
        retryCount: values.retryCount ?? 0,
        alertOnFailure: Boolean(values.alertOnFailure),
      };
      if (type === 'shell') {
        data.script = script;
        data.timeoutSec = values.timeoutSec;
      } else if (type === 'backup_site') {
        data.allSites = values.targetId === 'all';
        if (!data.allSites) data.targetId = values.targetId;
        data.skipDisabledSite = Boolean(values.skipDisabledSite);
        data.keepCount = values.keepCount;
      } else if (type === 'backup_db') {
        data.targetId = values.targetId;
        data.allDatabases = values.targetName === allDatabasesValue;
        if (!data.allDatabases) data.targetName = values.targetName;
        data.keepCount = values.keepCount;
      } else if (type === 'backup_directory') {
        data.directoryPath = values.directoryPath;
        data.keepCount = values.keepCount;
      } else if (type === 'restart_project') {
        data.targetId = values.targetId;
      } else if (type === 'url') {
        data.url = values.url;
        data.urlMethod = values.urlMethod;
        data.userAgent = values.userAgent;
        if (values.urlMethod === 'POST') data.urlParams = values.urlParams;
      } else if (type === 'renew_certificate')
        data.renewBeforeDays = values.renewBeforeDays;
      if (isBackup) {
        data.backupStorageId = values.backupStorageId;
        data.keepLocal = values.backupStorageId !== 'local' && values.keepLocal;
        if (values.backupStorageId === 'local' || data.keepLocal)
          data.backupDirectory = values.backupDirectory;
        if (type !== 'backup_db') data.excludeRules = values.excludeRules;
        data.retentionMode = values.retentionMode ?? 'count';
        if (data.retentionMode === 'gfs') {
          data.keepDaily = values.keepDaily ?? 7;
          data.keepWeekly = values.keepWeekly ?? 4;
          data.keepMonthly = values.keepMonthly ?? 6;
        }
      }
      await saveCron(initial?.id, data);
      onSaved();
    } finally {
      setBusy(false);
    }
  };
  return (
    <Form
      className="cron-form"
      form={form}
      layout="horizontal"
      labelCol={{ flex: '100px' }}
      wrapperCol={{ flex: 1, style: { minWidth: 0 } }}
      colon={false}
      scrollToFirstError={{ block: 'nearest' }}
      style={{
        display: 'flex',
        flexDirection: 'column',
        minHeight: 0,
        width: '100%',
      }}
      onFinish={(values) => void submit(values).catch(() => {})}
      initialValues={
        initial
          ? {
              ...initial,
              targetId: initial.allSites ? 'all' : initial.targetId,
              targetName: initial.allDatabases
                ? allDatabasesValue
                : initial.targetName,
              renewBeforeDays: initial.renewBeforeDays ?? 15,
              backupStorageId: initial.backupStorageId || 'local',
              urlMethod: initial.urlMethod || 'GET',
              urlParams: initial.urlParams ?? [],
              retryCount: initial.retryCount ?? 0,
              alertOnFailure: initial.alertOnFailure ?? false,
              skipDisabledSite: initial.skipDisabledSite ?? false,
              retentionMode: initial.retentionMode ?? 'count',
              keepDaily: initial.keepDaily ?? 7,
              keepWeekly: initial.keepWeekly ?? 4,
              keepMonthly: initial.keepMonthly ?? 6,
            }
          : {
              type: project ? 'restart_project' : isAdmin ? 'shell' : 'url',
              name: project
                ? `重启项目[${project.name}]`.slice(0, 64)
                : undefined,
              targetId: project?.id,
              keepCount: 3,
              timeoutSec: 3600,
              renewBeforeDays: 15,
              backupStorageId: 'local',
              urlMethod: 'GET',
              urlParams: [],
              retryCount: 0,
              alertOnFailure: false,
              skipDisabledSite: false,
              retentionMode: 'count',
              keepDaily: 7,
              keepWeekly: 4,
              keepMonthly: 6,
            }
      }
    >
      <div
        style={{ overflowY: 'auto', minHeight: 0, paddingRight: SPACING.xs }}
      >
        <Form.Item name="type" label="任务类型" rules={[{ required: true }]}>
          <Select
            style={{ width: LAYOUT.cronTypeWidth, maxWidth: '100%' }}
            disabled={!!project}
            options={typeOptions}
            onChange={(value) => {
              // 切换类型后只保留通用字段，避免带入上一个任务的目标和校验错误。
              form.setFields([
                {
                  name: 'name',
                  value: cronTypes.find((item) => item.value === value)?.label,
                  errors: [],
                },
                { name: 'targetId', value: undefined, errors: [] },
                { name: 'targetName', value: undefined, errors: [] },
                { name: 'url', value: undefined, errors: [] },
                { name: 'urlMethod', value: 'GET', errors: [] },
                { name: 'userAgent', value: undefined, errors: [] },
                { name: 'urlParams', value: [], errors: [] },
                {
                  name: 'backupDirectory',
                  value: defaultBackupRoot,
                  errors: [],
                },
                { name: 'keepLocal', value: false, errors: [] },
                { name: 'skipDisabledSite', value: false, errors: [] },
                { name: 'excludeRules', value: undefined, errors: [] },
                { name: 'keepCount', value: 3, errors: [] },
                { name: 'timeoutSec', value: 3600, errors: [] },
                { name: 'renewBeforeDays', value: 15, errors: [] },
                { name: 'directoryPath', value: undefined, errors: [] },
                { name: 'backupStorageId', value: 'local', errors: [] },
              ]);
              setScript('#!/bin/bash\n');
            }}
          />
        </Form.Item>
        <Form.Item
          name="name"
          label="任务名称"
          rules={[{ required: true, max: 64 }]}
        >
          <Input placeholder="请输入任务名称" maxLength={64} />
        </Form.Item>
        <Form.Item label="执行周期">
          <Flex
            vertical
            gap={SPACING.sm}
            style={{ width: '100%', minWidth: 0 }}
          >
            <Flex gap={SPACING.sm} wrap align="center">
              <Select
                value={cycle}
                aria-label="执行周期"
                className="cron-cycle-select"
                options={[
                  { value: 'every_minute', label: '每分钟' },
                  { value: 'hourly', label: '每小时' },
                  { value: 'daily', label: '每天' },
                  { value: 'weekly', label: '每周' },
                  { value: 'monthly', label: '每月' },
                  { value: 'minutes', label: 'N 分钟' },
                  { value: 'hours', label: 'N 小时' },
                  { value: 'days', label: 'N 天' },
                  { value: 'custom', label: '自定义' },
                ]}
                onChange={(value) => {
                  setCycle(value);
                  if (value === 'days') setStep(3);
                  else if (value === 'hours') setStep(1);
                  else if (value === 'minutes') setStep(5);
                }}
              />
              {cycle === 'days' && (
                <InputNumber
                  aria-label="间隔天数"
                  className="cron-cycle-number"
                  min={1}
                  max={31}
                  precision={0}
                  value={step}
                  onChange={(value) => setStep(value ?? 1)}
                  suffix="天"
                />
              )}
              {cycle === 'hours' && (
                <InputNumber
                  aria-label="间隔小时"
                  className="cron-cycle-number"
                  min={1}
                  max={23}
                  precision={0}
                  value={step}
                  onChange={(value) => setStep(value ?? 1)}
                  suffix="时"
                />
              )}
              {cycle === 'minutes' && (
                <InputNumber
                  aria-label="间隔分钟"
                  className="cron-cycle-number"
                  min={1}
                  max={59}
                  precision={0}
                  value={step}
                  onChange={(value) => setStep(value ?? 1)}
                  suffix="分"
                />
              )}
              {cycle === 'weekly' && (
                <Select
                  value={week}
                  aria-label="星期"
                  className="cron-cycle-number"
                  options={[0, 1, 2, 3, 4, 5, 6].map((value) => ({
                    value,
                    label: [
                      '周日',
                      '周一',
                      '周二',
                      '周三',
                      '周四',
                      '周五',
                      '周六',
                    ][value],
                  }))}
                  onChange={setWeek}
                />
              )}
              {cycle === 'monthly' && (
                <InputNumber
                  aria-label="每月日期"
                  className="cron-cycle-number"
                  min={1}
                  max={31}
                  precision={0}
                  value={day}
                  onChange={(value) => setDay(value ?? 1)}
                  suffix="日"
                />
              )}
              {['daily', 'days', 'weekly', 'monthly'].includes(cycle) && (
                <InputNumber
                  aria-label="小时"
                  className="cron-cycle-number"
                  min={0}
                  max={23}
                  precision={0}
                  value={hour}
                  onChange={(value) => setHour(value ?? 0)}
                  suffix="时"
                />
              )}
              {cycle !== 'custom' &&
                cycle !== 'minutes' &&
                cycle !== 'every_minute' && (
                  <InputNumber
                    aria-label="分钟"
                    className="cron-cycle-number"
                    min={0}
                    max={59}
                    precision={0}
                    value={minute}
                    onChange={(value) => setMinute(value ?? 0)}
                    suffix="分"
                  />
                )}
              {cycle === 'custom' && (
                <Input
                  aria-label="Cron 表达式"
                  value={custom}
                  style={{ width: 240, maxWidth: '100%' }}
                  onChange={(e) => setCustom(e.target.value)}
                  placeholder="分 时 日 月 周"
                />
              )}
            </Flex>
            <div
              style={{
                padding: '8px 10px',
                borderRadius: token.borderRadius,
                background: token.colorFillAlter,
                border: `1px solid ${token.colorBorderSecondary}`,
                fontSize: 12,
              }}
            >
              <Space size={6} wrap style={{ marginBottom: 4 }}>
                <Typography.Text type="secondary">表达式：</Typography.Text>
                <Tag color="blue" style={{ margin: 0 }}>
                  {expression}
                </Tag>
                <Typography.Text type="secondary">
                  未来 5 次执行时间：
                </Typography.Text>
              </Space>
              {nextRuns && nextRuns.length > 0 ? (
                <Flex gap={6} wrap>
                  {nextRuns.map((timeStr, idx) => (
                    <Tag key={idx} style={{ margin: 0 }}>
                      {timeStr}
                    </Tag>
                  ))}
                </Flex>
              ) : (
                <Typography.Text type="danger">
                  Cron 表达式格式无效，请检查（5 位：分 时 日 月 周）
                </Typography.Text>
              )}
            </div>
            {cycle === 'monthly' && day >= 29 && (
              <Alert
                type="warning"
                message="29至31日在没有该日期的月份不会执行。"
              />
            )}
            {cycle === 'custom' && (
              <Alert
                type="info"
                message="日与周同时限制时，满足任一条件即可执行；保存时按服务器时区校验。"
              />
            )}
          </Flex>
        </Form.Item>
        {type === 'shell' && (
          <>
            <Form.Item label="Shell 脚本">
              <div
                className="cron-script-editor"
                style={{
                  height: LAYOUT.cronEditorHeight,
                  border: `1px solid ${token.colorBorder}`,
                  borderRadius: token.borderRadius,
                  overflow: 'hidden',
                }}
              >
                <Suspense fallback={<Skeleton active />}>
                  <CodeEditor
                    path={`cron-${initial?.id ?? 'new'}.sh`}
                    value={script}
                    onChange={setScript}
                  />
                </Suspense>
              </div>
            </Form.Item>
            <Form.Item name="timeoutSec" label="超时秒数">
              <InputNumber min={1} max={86400} />
            </Form.Item>
          </>
        )}
        {type === 'backup_site' && (
          <>
            <Form.Item
              name="targetId"
              label="静态网站"
              rules={[{ required: true }]}
            >
              <Select
                placeholder="请选择要备份的网站"
                loading={sites.isFetching}
                options={[
                  { value: 'all', label: '所有静态网站' },
                  ...(sites.data ?? []).map((site) => ({
                    value: site.id,
                    label: site.name,
                  })),
                ]}
                onChange={(value) =>
                  form.setFieldValue(
                    'name',
                    `备份网站[${value === 'all' ? '所有静态网站' : (sites.data?.find((s) => s.id === value)?.name ?? value)}]`,
                  )
                }
              />
            </Form.Item>
            <Form.Item
              name="skipDisabledSite"
              label="停用处理"
              valuePropName="checked"
            >
              <Checkbox>网站停用时停止备份</Checkbox>
            </Form.Item>
          </>
        )}
        {type === 'restart_project' && (
          <Form.Item name="targetId" label="项目" rules={[{ required: true }]}>
            <Select
              placeholder="请选择要重启的项目"
              disabled={!!project}
              loading={sites.isFetching}
              options={(project ? [project] : (sites.data ?? [])).map(
                (site) => ({
                  value: site.id,
                  label: `[${projectLabels[site.projectType]}] ${site.name}`,
                }),
              )}
            />
          </Form.Item>
        )}
        {type === 'backup_db' && (
          <>
            <Form.Item
              name="targetId"
              label="数据库服务器"
              rules={[{ required: true }]}
            >
              <Select
                placeholder="请选择数据库服务器"
                loading={dbServers.isFetching}
                options={dbServers.data?.map((s) => ({
                  value: s.id,
                  label: s.name,
                }))}
                onChange={() =>
                  form.setFields([
                    { name: 'targetName', value: undefined, errors: [] },
                  ])
                }
              />
            </Form.Item>
            <Form.Item
              name="targetName"
              label="数据库"
              rules={[{ required: true }]}
            >
              <Select
                placeholder={target ? '请选择数据库' : '请先选择数据库服务器'}
                disabled={!target}
                loading={dbs.isFetching}
                options={[
                  { value: allDatabasesValue, label: '所有业务数据库' },
                  ...(dbs.data ?? [])
                    .filter((database) => !database.system)
                    .map((database) => ({ value: database.name })),
                ]}
                onChange={(value) =>
                  form.setFieldValue(
                    'name',
                    `备份数据库[${value === allDatabasesValue ? '所有业务数据库' : value}]`,
                  )
                }
              />
            </Form.Item>
          </>
        )}
        {(((type === 'backup_site' || type === 'restart_project') &&
          sites.error) ||
          (type === 'backup_db' && (dbServers.error || dbs.error))) && (
          <Form.Item label=" ">
            <Alert
              type="error"
              message="目标列表读取失败，请重新打开表单重试。"
            />
          </Form.Item>
        )}
        {type === 'backup_directory' && (
          <Form.Item label="备份目录" required htmlFor="directoryPath">
            <Space.Compact block>
              <Form.Item
                name="directoryPath"
                noStyle
                rules={[{ required: true, message: '请选择要备份的目录' }]}
              >
                <Input
                  readOnly
                  placeholder="请选择要备份的目录"
                  onClick={() => setChoosingDirectory('directoryPath')}
                />
              </Form.Item>
              <Button
                icon={<FolderOpenOutlined />}
                aria-label="选择备份目录"
                onClick={() => setChoosingDirectory('directoryPath')}
              />
            </Space.Compact>
          </Form.Item>
        )}
        {isBackup && (
          <Form.Item
            name="backupStorageId"
            label="备份位置"
            rules={[{ required: true, message: '请选择备份位置' }]}
            validateStatus={storages.isError ? 'error' : undefined}
            help={storages.error?.message}
          >
            <Select
              loading={storages.isFetching}
              options={
                storages.data?.map((storage) => ({
                  value: storage.id,
                  label: storage.name,
                })) ?? [{ value: 'local', label: '本地磁盘' }]
              }
            />
          </Form.Item>
        )}
        {isBackup && storage !== 'local' && (
          <Form.Item label="备份设置" name="keepLocal" valuePropName="checked">
            <Checkbox>同时保留本地备份（与远程保留份数一致）</Checkbox>
          </Form.Item>
        )}
        {isBackup && showLocalBackup && (
          <Form.Item label="本地备份" required htmlFor="backupDirectory">
            <Space.Compact block>
              <Form.Item
                name="backupDirectory"
                noStyle
                rules={[
                  {
                    required: true,
                    whitespace: true,
                    message: '请选择本地备份目录',
                  },
                ]}
              >
                <Input
                  readOnly
                  onClick={() => setChoosingDirectory('backupDirectory')}
                  placeholder={
                    settings.isFetching
                      ? '正在读取默认备份路径'
                      : '请选择本地备份目录'
                  }
                />
              </Form.Item>
              <Button
                icon={<FolderOpenOutlined />}
                aria-label="选择本地备份目录"
                onClick={() => setChoosingDirectory('backupDirectory')}
              />
            </Space.Compact>
          </Form.Item>
        )}
        {(type === 'backup_site' || type === 'backup_directory') && (
          <Form.Item name="excludeRules" label="排除规则">
            <Input.TextArea
              rows={4}
              maxLength={8192}
              placeholder={
                '每行一条相对路径或通配符，目录末尾不加斜杠\ndata/config.php\nstatic/upload\n*.log'
              }
            />
          </Form.Item>
        )}
        {isBackup && (
          <>
            <Form.Item name="retentionMode" label="保留策略">
              <Radio.Group
                options={[
                  { label: '按份数保留', value: 'count' },
                  { label: 'GFS 轮转保留', value: 'gfs' },
                ]}
                optionType="button"
                buttonStyle="solid"
              />
            </Form.Item>
            {retentionMode === 'gfs' ? (
              <>
                <Form.Item
                  name="keepDaily"
                  label="每日保留"
                  extra="按自然日保留最近 N 天的最新备份"
                  rules={[{ required: true, message: '请输入每日保留份数' }]}
                >
                  <InputNumber min={0} max={365} precision={0} suffix="天" />
                </Form.Item>
                <Form.Item
                  name="keepWeekly"
                  label="每周保留"
                  extra="按自然周保留最近 N 周的最新备份"
                  rules={[{ required: true, message: '请输入每周保留份数' }]}
                >
                  <InputNumber min={0} max={104} precision={0} suffix="周" />
                </Form.Item>
                <Form.Item
                  name="keepMonthly"
                  label="每月保留"
                  extra="按自然月保留最近 N 月的最新备份"
                  rules={[{ required: true, message: '请输入每月保留份数' }]}
                >
                  <InputNumber min={0} max={60} precision={0} suffix="月" />
                </Form.Item>
              </>
            ) : (
              <Form.Item
                name="keepCount"
                label="保留份数"
                extra="仅保留本计划、本目标最新备份份数"
                rules={[{ required: true, message: '请输入保留份数' }]}
              >
                <InputNumber min={1} max={100} precision={0} suffix="份" />
              </Form.Item>
            )}
          </>
        )}
        <Form.Item
          label="失败告警"
          extra="任务执行失败后可发送告警通知并自动重试（0 表示不重试，最多 5 次）"
        >
          <Flex align="center" gap={SPACING.lg} wrap="nowrap">
            <Form.Item name="alertOnFailure" valuePropName="checked" noStyle>
              <Switch checkedChildren="开启" unCheckedChildren="关闭" />
            </Form.Item>
            <Space size={8} align="center">
              <span>失败重试</span>
              <Form.Item name="retryCount" noStyle>
                <InputNumber
                  min={0}
                  max={5}
                  precision={0}
                  suffix="次"
                  style={{ width: 96 }}
                />
              </Form.Item>
            </Space>
          </Flex>
        </Form.Item>
        {type === 'backup_db' && (
          <Form.Item label=" ">
            <Alert
              type="info"
              message="数据库单事务备份不保证非事务表或备份期间DDL的一致性；不包含账号权限、存储过程与事件。"
            />
          </Form.Item>
        )}
        {type === 'url' && <URLFields />}
        {type === 'renew_certificate' && (
          <Form.Item
            name="renewBeforeDays"
            label="提前续签"
            rules={[
              {
                required: true,
                type: 'number',
                min: 1,
                max: 90,
                message: '请输入1至90天',
              },
            ]}
          >
            <InputNumber
              min={1}
              max={90}
              precision={0}
              suffix="天"
              style={{ width: LAYOUT.cronTypeWidth, maxWidth: '100%' }}
            />
          </Form.Item>
        )}
        {type === 'free_memory' && (
          <Form.Item label=" ">
            <Alert
              type="warning"
              message="执行 sync 并清理 PageCache、dentries 和 inodes 缓存，仅清理可回收缓存，不保证提高性能或降低进程内存，不建议默认周期执行。"
            />
          </Form.Item>
        )}
      </div>
      {choosingDirectory && (
        <DirectoryPicker
          initialPath={
            form.getFieldValue(choosingDirectory) ||
            (choosingDirectory === 'backupDirectory'
              ? defaultBackupRoot
              : settings.data?.siteRoot) ||
            '/'
          }
          onSelect={(path) => {
            form.setFieldValue(choosingDirectory, path);
            setChoosingDirectory(undefined);
          }}
          onClose={() => setChoosingDirectory(undefined)}
        />
      )}
      <Flex
        justify="flex-end"
        gap={SPACING.sm}
        style={{
          flexShrink: 0,
          marginTop: SPACING.lg,
          paddingTop: SPACING.lg,
          borderTop: `${token.lineWidth}px ${token.lineType} ${token.colorSplit}`,
        }}
      >
        <Button onClick={onCancel} disabled={busy}>
          取消
        </Button>
        <Button type="primary" htmlType="submit" loading={busy}>
          {initial?.id ? '保存修改' : '添加任务'}
        </Button>
      </Flex>
    </Form>
  );
}
