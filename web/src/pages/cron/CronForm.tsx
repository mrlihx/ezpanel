import { bi, t as translate } from '../../i18n';
import { t } from '../../i18n';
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
import { alertChannelOptionLabel, alertChannels } from '../../api/alerts';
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
  python: translate('ui.python_projects'),
  go: translate('ui.go_projects'),
  nodejs: translate('ui.node_js_projects'),
  java: translate('ui.java_projects'),
  dotnet: bi('.NET 项目', '.NET Projects'),
  bun: bi('Bun 项目', 'Bun Projects'),
  php: translate('ui.php_projects'),
  proxy: translate('ui.reverse_proxy'),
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
  const stepOf = (value: string) =>
    /^\*\/\d+$/.test(value) ? Number(value.slice(2)) : 0;
  if (parts.length === 6) {
    const secStep = stepOf(parts[0]);
    if (
      secStep >= 3 &&
      secStep <= 59 &&
      parts[1] === '*' &&
      parts[2] === '*' &&
      parts[3] === '*' &&
      parts[4] === '*' &&
      parts[5] === '*'
    ) {
      return { ...fields, cycle: 'seconds', step: secStep };
    }
    return fields;
  }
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
  if (parts.length === 6) {
    const secs = parseCronField(parts[0], 0, 59);
    const mins = parseCronField(parts[1], 0, 59);
    const hours = parseCronField(parts[2], 0, 23);
    const doms = parseCronField(parts[3], 1, 31);
    const months = parseCronField(parts[4], 1, 12);
    const dows = parseCronField(parts[5], 0, 7, true);
    if (!secs || !mins || !hours || !doms || !months || !dows) return null;
    const domWild = parts[3] === '*';
    const dowWild = parts[5] === '*';
    const results: string[] = [];
    const cursor = new Date();
    cursor.setMilliseconds(0);
    cursor.setSeconds(cursor.getSeconds() + 1);
    const maxYear = cursor.getFullYear() + 4;
    let guard = 0;
    while (
      results.length < count &&
      cursor.getFullYear() <= maxYear &&
      guard < 50000
    ) {
      guard++;
      const m = cursor.getMonth() + 1;
      if (!months.has(m)) {
        cursor.setMonth(cursor.getMonth() + 1, 1);
        cursor.setHours(0, 0, 0, 0);
        continue;
      }
      const d = cursor.getDate();
      const w = cursor.getDay();
      const domMatch = doms.has(d);
      const dowMatch = dows.has(w);
      const dayMatch =
        domWild && dowWild
          ? true
          : domWild
            ? dowMatch
            : dowWild
              ? domMatch
              : domMatch || dowMatch;
      if (!dayMatch) {
        cursor.setDate(d + 1);
        cursor.setHours(0, 0, 0, 0);
        continue;
      }
      if (!hours.has(cursor.getHours())) {
        cursor.setHours(cursor.getHours() + 1, 0, 0, 0);
        continue;
      }
      if (!mins.has(cursor.getMinutes())) {
        cursor.setMinutes(cursor.getMinutes() + 1, 0, 0);
        continue;
      }
      if (!secs.has(cursor.getSeconds())) {
        cursor.setSeconds(cursor.getSeconds() + 1, 0);
        continue;
      }
      const pad = (n: number) => String(n).padStart(2, '0');
      results.push(
        `${cursor.getFullYear()}-${pad(m)}-${pad(d)} ${pad(cursor.getHours())}:${pad(cursor.getMinutes())}:${pad(cursor.getSeconds())}`,
      );
      cursor.setSeconds(cursor.getSeconds() + 1, 0);
    }
    return results.length > 0 ? results : null;
  }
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
  const alertOnFailure =
    Form.useWatch('alertOnFailure', form) ?? initial?.alertOnFailure ?? false;
  const alertChannelsQuery = useQuery({
    queryKey: ['alert-channels'],
    queryFn: alertChannels,
    enabled: Boolean(alertOnFailure),
  });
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
  if (type !== 'shell' && cycle === 'seconds') {
    setCycle('daily');
  }
  const expression = useMemo(() => {
    switch (cycle) {
      case 'seconds':
        return `*/${Math.max(3, Math.min(59, step))} * * * * *`;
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
        alertChannelIds: values.alertOnFailure
          ? (values.alertChannelIds ?? [])
          : [],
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
              alertChannelIds: initial.alertChannelIds ?? [],
              skipDisabledSite: initial.skipDisabledSite ?? false,
              retentionMode: initial.retentionMode ?? 'count',
              keepDaily: initial.keepDaily ?? 7,
              keepWeekly: initial.keepWeekly ?? 4,
              keepMonthly: initial.keepMonthly ?? 6,
            }
          : {
              type: project ? 'restart_project' : isAdmin ? 'shell' : 'url',
              name: project
                ? t('ui.restart_project', project.name).slice(0, 64)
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
              alertChannelIds: [],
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
        <Form.Item
          name="type"
          label={translate('ui.task_type')}
          rules={[{ required: true }]}
        >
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
          label={translate('ui.task_name')}
          rules={[{ required: true, max: 64 }]}
        >
          <Input
            placeholder={translate('ui.please_enter_the_name_of_the_task')}
            maxLength={64}
          />
        </Form.Item>
        <Form.Item label={translate('ui.implementation_cycle')}>
          <Flex
            vertical
            gap={SPACING.sm}
            style={{ width: '100%', minWidth: 0 }}
          >
            <Flex gap={SPACING.sm} wrap align="center">
              <Select
                value={cycle}
                aria-label={translate('ui.implementation_cycle')}
                className="cron-cycle-select"
                options={[
                  ...(type === 'shell'
                    ? [
                        {
                          value: 'seconds',
                          label: bi('每 N 秒', 'Every N seconds'),
                        },
                      ]
                    : []),
                  {
                    value: 'every_minute',
                    label: translate('ui.every_minute'),
                  },
                  { value: 'hourly', label: translate('ui.hourly') },
                  { value: 'daily', label: translate('ui.chile_2') },
                  { value: 'weekly', label: translate('ui.weekly') },
                  { value: 'monthly', label: translate('ui.monthly') },
                  { value: 'minutes', label: translate('ui.n_minutes') },
                  { value: 'hours', label: translate('ui.n_hours') },
                  { value: 'days', label: translate('ui.n_days') },
                  { value: 'custom', label: translate('ui.custom') },
                ]}
                onChange={(value) => {
                  setCycle(value);
                  if (value === 'seconds') setStep(10);
                  else if (value === 'days') setStep(3);
                  else if (value === 'hours') setStep(1);
                  else if (value === 'minutes') setStep(5);
                }}
              />
              {cycle === 'seconds' && (
                <InputNumber
                  aria-label={bi('间隔秒数', 'Interval (seconds)')}
                  className="cron-cycle-number"
                  min={3}
                  max={59}
                  precision={0}
                  value={step}
                  onChange={(value) => setStep(value ?? 10)}
                  suffix={bi('秒', 's')}
                />
              )}
              {cycle === 'days' && (
                <InputNumber
                  aria-label={translate('ui.number_of_days_between')}
                  className="cron-cycle-number"
                  min={1}
                  max={31}
                  precision={0}
                  value={step}
                  onChange={(value) => setStep(value ?? 1)}
                  suffix={translate('ui.days_3')}
                />
              )}
              {cycle === 'hours' && (
                <InputNumber
                  aria-label={translate('ui.interval_hours')}
                  className="cron-cycle-number"
                  min={1}
                  max={23}
                  precision={0}
                  value={step}
                  onChange={(value) => setStep(value ?? 1)}
                  suffix={translate('ui.time')}
                />
              )}
              {cycle === 'minutes' && (
                <InputNumber
                  aria-label={translate('ui.interval_minutes')}
                  className="cron-cycle-number"
                  min={1}
                  max={59}
                  precision={0}
                  value={step}
                  onChange={(value) => setStep(value ?? 1)}
                  suffix={translate('ui.min_3')}
                />
              )}
              {cycle === 'weekly' && (
                <Select
                  value={week}
                  aria-label={translate('ui.weeks')}
                  className="cron-cycle-number"
                  options={[0, 1, 2, 3, 4, 5, 6].map((value) => ({
                    value,
                    label: [
                      translate('ui.sunday'),
                      translate('ui.monday'),
                      translate('ui.tuesday'),
                      translate('ui.wednesday'),
                      translate('ui.thursday'),
                      translate('ui.friday'),
                      translate('ui.saturday'),
                    ][value],
                  }))}
                  onChange={setWeek}
                />
              )}
              {cycle === 'monthly' && (
                <InputNumber
                  aria-label={translate('ui.monthly_date')}
                  className="cron-cycle-number"
                  min={1}
                  max={31}
                  precision={0}
                  value={day}
                  onChange={(value) => setDay(value ?? 1)}
                  suffix={translate('ui.day')}
                />
              )}
              {['daily', 'days', 'weekly', 'monthly'].includes(cycle) && (
                <InputNumber
                  aria-label={translate('ui.hours_2')}
                  className="cron-cycle-number"
                  min={0}
                  max={23}
                  precision={0}
                  value={hour}
                  onChange={(value) => setHour(value ?? 0)}
                  suffix={translate('ui.time')}
                />
              )}
              {cycle !== 'custom' &&
                cycle !== 'seconds' &&
                cycle !== 'minutes' &&
                cycle !== 'every_minute' && (
                  <InputNumber
                    aria-label={translate('ui.min_4')}
                    className="cron-cycle-number"
                    min={0}
                    max={59}
                    precision={0}
                    value={minute}
                    onChange={(value) => setMinute(value ?? 0)}
                    suffix={translate('ui.min_3')}
                  />
                )}
              {cycle === 'custom' && (
                <Input
                  aria-label={translate('ui.cron_expression')}
                  value={custom}
                  style={{ width: 240, maxWidth: '100%' }}
                  onChange={(e) => setCustom(e.target.value)}
                  placeholder={translate('ui.day_and_week')}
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
                <Typography.Text type="secondary">
                  {translate('ui.expression')}
                </Typography.Text>
                <Tag color="blue" style={{ margin: 0 }}>
                  {expression}
                </Tag>
                <Typography.Text type="secondary">
                  {translate('ui.future_5_implementations')}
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
                  {translate(
                    'ui.the_cron_expression_format_is_not_valid_check',
                  )}
                </Typography.Text>
              )}
            </div>
            {cycle === 'monthly' && day >= 29 && (
              <Alert
                type="warning"
                message={translate(
                  'ui.it_will_not_be_implemented_in_the_months',
                )}
              />
            )}
            {cycle === 'custom' && (
              <Alert
                type="info"
                message={translate('ui.when_the_number_of_days_and_weeks_is')}
              />
            )}
          </Flex>
        </Form.Item>
        {type === 'shell' && (
          <>
            <Form.Item label={translate('ui.shell_script')}>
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
                    options={{ wordWrap: 'on' }}
                  />
                </Suspense>
              </div>
            </Form.Item>
            <Form.Item
              name="timeoutSec"
              label={translate('ui.timeout_seconds_2')}
            >
              <InputNumber min={1} max={86400} />
            </Form.Item>
          </>
        )}
        {type === 'backup_site' && (
          <Form.Item label={translate('ui.static_website')} required>
            <Flex align="center" gap={SPACING.md} wrap="nowrap">
              <Form.Item name="targetId" rules={[{ required: true }]} noStyle>
                <Select
                  style={{ flex: 1, minWidth: 0 }}
                  placeholder={translate(
                    'ui.please_select_the_website_to_be_backed_up',
                  )}
                  loading={sites.isFetching}
                  options={[
                    {
                      value: 'all',
                      label: translate('ui.all_static_websites'),
                    },
                    ...(sites.data ?? []).map((site) => ({
                      value: site.id,
                      label: site.name,
                    })),
                  ]}
                  onChange={(value) =>
                    form.setFieldValue(
                      'name',
                      t(
                        'ui.back_up_website',
                        value === 'all'
                          ? t('ui.all_static_websites')
                          : (sites.data?.find((s) => s.id === value)?.name ??
                              value),
                      ),
                    )
                  }
                />
              </Form.Item>
              <Form.Item
                name="skipDisabledSite"
                valuePropName="checked"
                noStyle
              >
                <Checkbox style={{ whiteSpace: 'nowrap' }}>
                  {translate('ui.stop_backup_when_website_is_disabled')}
                </Checkbox>
              </Form.Item>
            </Flex>
          </Form.Item>
        )}
        {type === 'restart_project' && (
          <Form.Item
            name="targetId"
            label={translate('ui.item_3')}
            rules={[{ required: true }]}
          >
            <Select
              placeholder={translate('ui.please_select_the_item_to_restart')}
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
              label={translate('ui.database_server')}
              rules={[{ required: true }]}
            >
              <Select
                placeholder={translate('ui.please_select_a_database_server')}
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
              label={translate('ui.databases_2')}
              rules={[{ required: true }]}
            >
              <Select
                placeholder={
                  target
                    ? translate('ui.please_select_a_database')
                    : translate('ui.please_select_a_database_server_first')
                }
                disabled={!target}
                loading={dbs.isFetching}
                options={[
                  {
                    value: allDatabasesValue,
                    label: translate('ui.all_application_databases'),
                  },
                  ...(dbs.data ?? [])
                    .filter((database) => !database.system)
                    .map((database) => ({ value: database.name })),
                ]}
                onChange={(value) =>
                  form.setFieldValue(
                    'name',
                    t(
                      'ui.back_up_database',
                      value === allDatabasesValue
                        ? t('ui.all_application_databases')
                        : value,
                    ),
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
              message={translate(
                'ui.could_not_load_the_target_list_reopen_the',
              )}
            />
          </Form.Item>
        )}
        {type === 'backup_directory' && (
          <Form.Item
            label={translate('ui.backup_directory')}
            required
            htmlFor="directoryPath"
          >
            <Space.Compact block>
              <Form.Item
                name="directoryPath"
                noStyle
                rules={[
                  {
                    required: true,
                    message: translate(
                      'ui.please_select_the_directory_to_back_up',
                    ),
                  },
                ]}
              >
                <Input
                  readOnly
                  placeholder={translate(
                    'ui.please_select_the_directory_to_back_up',
                  )}
                  onClick={() => setChoosingDirectory('directoryPath')}
                />
              </Form.Item>
              <Button
                icon={<FolderOpenOutlined />}
                aria-label={translate('ui.select_backup_directory')}
                onClick={() => setChoosingDirectory('directoryPath')}
              />
            </Space.Compact>
          </Form.Item>
        )}
        {isBackup && (
          <Form.Item
            name="backupStorageId"
            label={translate('ui.backup_location')}
            rules={[
              {
                required: true,
                message: translate('ui.please_select_the_backup_position'),
              },
            ]}
            validateStatus={storages.isError ? 'error' : undefined}
            help={storages.error?.message}
          >
            <Select
              loading={storages.isFetching}
              options={
                storages.data?.map((storage) => ({
                  value: storage.id,
                  label: storage.name,
                })) ?? [{ value: 'local', label: translate('ui.local_disk') }]
              }
            />
          </Form.Item>
        )}
        {isBackup && storage !== 'local' && (
          <Form.Item
            label={translate('ui.backup_settings')}
            name="keepLocal"
            valuePropName="checked"
          >
            <Checkbox>
              {translate('ui.keep_local_backups_at_the_same_time_similar')}
            </Checkbox>
          </Form.Item>
        )}
        {isBackup && showLocalBackup && (
          <Form.Item
            label={translate('ui.local_backup')}
            required
            htmlFor="backupDirectory"
          >
            <Space.Compact block>
              <Form.Item
                name="backupDirectory"
                noStyle
                rules={[
                  {
                    required: true,
                    whitespace: true,
                    message: translate(
                      'ui.please_select_a_local_backup_directory',
                    ),
                  },
                ]}
              >
                <Input
                  readOnly
                  onClick={() => setChoosingDirectory('backupDirectory')}
                  placeholder={
                    settings.isFetching
                      ? translate('ui.reading_default_backup_path')
                      : translate('ui.please_select_a_local_backup_directory')
                  }
                />
              </Form.Item>
              <Button
                icon={<FolderOpenOutlined />}
                aria-label={translate('ui.select_local_backup_directory')}
                onClick={() => setChoosingDirectory('backupDirectory')}
              />
            </Space.Compact>
          </Form.Item>
        )}
        {(type === 'backup_site' || type === 'backup_directory') && (
          <Form.Item
            name="excludeRules"
            label={translate('ui.exclusion_rules')}
          >
            <Input.TextArea
              rows={4}
              maxLength={8192}
              placeholder={translate(
                'ui.a_relative_path_or_wildcard_for_each_line',
              )}
            />
          </Form.Item>
        )}
        {isBackup && (
          <>
            <Form.Item
              name="retentionMode"
              label={translate('ui.retain_policy')}
            >
              <Radio.Group
                options={[
                  {
                    label: translate('ui.retainable_in_number_of_copies'),
                    value: 'count',
                  },
                  { label: translate('ui.gfs_rotation_reserve'), value: 'gfs' },
                ]}
                optionType="button"
                buttonStyle="solid"
              />
            </Form.Item>
            {retentionMode === 'gfs' ? (
              <>
                <Form.Item
                  name="keepDaily"
                  label={translate('ui.keep_daily')}
                  extra={translate(
                    'ui.keep_the_latest_n_day_backup_on_natural',
                  )}
                  rules={[
                    {
                      required: true,
                      message: translate(
                        'ui.please_enter_the_number_of_copies_to_be_2',
                      ),
                    },
                  ]}
                >
                  <InputNumber
                    min={0}
                    max={365}
                    precision={0}
                    suffix={translate('ui.days_3')}
                  />
                </Form.Item>
                <Form.Item
                  name="keepWeekly"
                  label={translate('ui.weekly_2')}
                  extra={translate('ui.keep_the_latest_backup_of_the_latest_n')}
                  rules={[
                    {
                      required: true,
                      message: translate(
                        'ui.please_enter_the_number_of_copies_to_be',
                      ),
                    },
                  ]}
                >
                  <InputNumber
                    min={0}
                    max={104}
                    precision={0}
                    suffix={translate('ui.week')}
                  />
                </Form.Item>
                <Form.Item
                  name="keepMonthly"
                  label={translate('ui.monthly_reserve')}
                  extra={translate(
                    'ui.keep_the_latest_n_month_backup_in_natural',
                  )}
                  rules={[
                    {
                      required: true,
                      message: translate(
                        'ui.please_enter_the_number_of_copies_to_be_3',
                      ),
                    },
                  ]}
                >
                  <InputNumber
                    min={0}
                    max={60}
                    precision={0}
                    suffix={translate('ui.month')}
                  />
                </Form.Item>
              </>
            ) : (
              <Form.Item
                name="keepCount"
                label={translate('ui.number_of_copies_retained')}
                extra={translate('ui.keep_only_the_latest_copies_of_this_plan')}
                rules={[
                  {
                    required: true,
                    message: translate(
                      'ui.please_enter_the_number_of_copies_to_keep',
                    ),
                  },
                ]}
              >
                <InputNumber
                  min={1}
                  max={100}
                  precision={0}
                  suffix={translate('ui.grandpa_2')}
                />
              </Form.Item>
            )}
          </>
        )}
        <Form.Item
          label={translate('ui.failure_to_report')}
          extra={translate('ui.you_can_send_a_warning_and_try_again')}
        >
          <Flex align="center" gap={SPACING.md} wrap="nowrap">
            <Form.Item name="alertOnFailure" valuePropName="checked" noStyle>
              <Switch
                checkedChildren={translate('ui.open_2')}
                unCheckedChildren={translate('ui.close_2')}
              />
            </Form.Item>
            {alertOnFailure && (
              <Form.Item name="alertChannelIds" noStyle>
                <Select
                  mode="multiple"
                  allowClear
                  maxTagCount="responsive"
                  style={{ flex: 1, minWidth: 180 }}
                  loading={alertChannelsQuery.isFetching}
                  optionFilterProp="label"
                  placeholder={bi(
                    '选择告警渠道（留空通知全部）',
                    'Select alert channels (empty = all)',
                  )}
                  options={(alertChannelsQuery.data?.list ?? []).map((ch) => ({
                    value: ch.id,
                    label: alertChannelOptionLabel(ch),
                  }))}
                />
              </Form.Item>
            )}
            <Space size={8} align="center" style={{ flexShrink: 0 }}>
              <span>{translate('ui.failed_to_try_again')}</span>
              <Form.Item name="retryCount" noStyle>
                <InputNumber
                  min={0}
                  max={5}
                  precision={0}
                  suffix={translate('ui.numbers_2')}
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
              message={translate(
                'ui.the_backup_of_database_sheet_services_does_not',
              )}
            />
          </Form.Item>
        )}
        {type === 'url' && <URLFields />}
        {type === 'renew_certificate' && (
          <Form.Item
            name="renewBeforeDays"
            label={translate('ui.extensions_early')}
            rules={[
              {
                required: true,
                type: 'number',
                min: 1,
                max: 90,
                message: translate('ui.enter_1_to_90_days'),
              },
            ]}
          >
            <InputNumber
              min={1}
              max={90}
              precision={0}
              suffix={translate('ui.days_3')}
              style={{ width: LAYOUT.cronTypeWidth, maxWidth: '100%' }}
            />
          </Form.Item>
        )}
        {type === 'free_memory' && (
          <Form.Item label=" ">
            <Alert
              type="warning"
              message={translate(
                'ui.execute_sync_and_clean_the_pagecache_dentries_and',
              )}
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
          {translate('ui.cancel_2')}
        </Button>
        <Button type="primary" htmlType="submit" loading={busy}>
          {initial?.id
            ? translate('ui.save_changes')
            : translate('ui.add_task')}
        </Button>
      </Flex>
    </Form>
  );
}
