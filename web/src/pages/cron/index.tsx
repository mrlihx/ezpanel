import { bi, t as translate } from '../../i18n';
import { t } from '../../i18n';
import { lazy, Suspense, useEffect, useState, type Key } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Dropdown,
  Flex,
  Modal,
  Select,
  Skeleton,
  Space,
  Tag,
  Checkbox,
  Popover,
  theme,
  type TableColumnsType,
  Tooltip,
  Typography,
  Grid,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { subscribeTaskChanges } from '../../api/task';
import { useNavigate, useParams } from 'react-router-dom';
import { Input } from 'antd';
import { Pause, Play, RotateCw, Settings } from 'lucide-react';
import ContentSizedTable from '../../components/ContentSizedTable';
import SectionTabs from '../../components/SectionTabs';
import { request } from '../../api/client';
import { cronTypes, getCron, listCrons, type Cron } from '../../api/cron';
import { useIsAdmin } from '../../stores/auth';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';
import CronForm from './CronForm';
import LogsDrawer from './LogsDrawer';
import './cron.css';

const DeployPage = lazy(() => import('../deploy'));

type StatusFilter = 'enabled' | 'disabled' | 'failed';

export default function CronPage() {
  const isAdmin = useIsAdmin();
  const navigate = useNavigate();
  const { section } = useParams();
  const activeTab = isAdmin && section === 'deploy' ? 'deploy' : 'tasks';

  return (
    <>
      {isAdmin && (
        <SectionTabs
          style={{ marginBottom: 16 }}
          activeKey={activeTab}
          onChange={(key) =>
            void navigate(key === 'deploy' ? '/crons/deploy' : '/crons')
          }
          items={[
            { key: 'tasks', label: bi('定时任务', 'Scheduled Tasks') },
            { key: 'deploy', label: bi('自动发布', 'Auto Deploy') },
          ]}
        />
      )}
      {activeTab === 'deploy' ? (
        <Suspense fallback={<Skeleton active />}>
          <DeployPage />
        </Suspense>
      ) : (
        <CronTasksPanel />
      )}
    </>
  );
}

function CronTasksPanel() {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const navigate = useNavigate();
  const { token } = theme.useToken();
  const columnOptions = [
    { value: 'name', label: translate('ui.task_name') },
    { value: 'type', label: translate('ui.type') },
    { value: 'status', label: translate('ui.status_3') },
    { value: 'backupTarget', label: translate('ui.backup_to') },
    { value: 'backupPath', label: translate('ui.backup_path') },
    { value: 'schedule', label: translate('ui.implementation_cycle') },
    { value: 'lastRun', label: translate('ui.last_executed') },
    { value: 'actions', label: translate('ui.actions_2'), disabled: true },
  ];
  const columnsQuery = useQuery({
    queryKey: ['cron-columns'],
    queryFn: () => request<{ columns: string[] }>('/api/crons/columns'),
  });
  const visible =
    columnsQuery.data?.columns ?? columnOptions.map((item) => item.value);
  const [columnsSaving, setColumnsSaving] = useState(false);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [keyword, setKeyword] = useState('');
  const [keywordInput, setKeywordInput] = useState('');
  const [type, setType] = useState<string>();
  const [status, setStatus] = useState<StatusFilter>();
  const [selected, setSelected] = useState<Key[]>([]);
  const [editing, setEditing] = useState<Cron>();
  const [logs, setLogs] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [creating, setCreating] = useState(false);
  const query = useQuery({
    queryKey: ['crons', page, size, keyword, type, status],
    queryFn: () => listCrons(page, size, keyword, type, status),
  });
  useEffect(
    () =>
      subscribeTaskChanges('cron', () => {
        void client.invalidateQueries({ queryKey: ['crons'] });
      }),
    [client],
  );
  const refresh = () => {
    void query.refetch();
  };
  const action = async (
    id: string,
    kind: string,
    reload = true,
    openLogs = true,
  ) => {
    if (kind === 'delete') {
      await request(`/api/crons/${id}`, { method: 'DELETE' });
      client.setQueryData<{ list: Cron[]; total: number }>(
        ['crons', page, size, keyword, type, status],
        (old) =>
          old
            ? {
                ...old,
                list: old.list.filter((item) => item.id !== id),
                total: Math.max(0, old.total - 1),
              }
            : old,
      );
      return;
    } else {
      await request<{ runId?: string }>(`/api/crons/${id}/${kind}`, {
        method: 'POST',
      });
      if (kind === 'run' && reload && openLogs) setLogs(id);
    }
    if (reload) refresh();
  };
  const batch = async (kind: string) => {
    setBusy(true);
    let successes = 0;
    const failures: string[] = [];
    for (const key of selected) {
      try {
        await action(String(key), kind, false);
        successes++;
      } catch (e) {
        failures.push(
          `${query.data?.list.find((r) => r.id === key)?.name ?? key}：${e instanceof Error ? e.message : translate('ui.failed')}`,
        );
      }
    }
    setBusy(false);
    setSelected([]);
    modal.info({
      title: translate(
        'ui.batch_processing_complete_successful_failure',
        successes,
        failures.length,
      ),
      content: failures.map((text) => <div key={text}>{text}</div>),
    });
    refresh();
  };
  const remove = (r: Cron) =>
    modal.confirm({
      title: translate('ui.delete_schedule', r.name),
      content: translate(
        'ui.deletes_the_associated_execution_record_and_script_and',
      ),
      onOk: () => action(r.id, 'delete'),
    });
  const toggle = (row: Cron) =>
    modal.confirm({
      title: translate(
        'ui.plan',
        row.enabled ? translate('ui.disable_3') : translate('ui.enable'),
        row.name,
      ),
      content: row.enabled
        ? translate('ui.no_automated_movement_after_disablement_and_no_ongoing')
        : translate('ui.confirms_that_when_enabled_it_will_run_automatically'),
      onOk: () => action(row.id, row.enabled ? 'disable' : 'enable'),
    });
  const duplicate = async (row: Cron) => {
    const source = await getCron(row.id);
    setEditing({
      ...source,
      id: '',
      name: t('ui.copy', source.name.slice(0, 61)),
    });
  };
  const columns: TableColumnsType<Cron> = [
    {
      key: 'name',
      title: translate('ui.task_name'),
      dataIndex: 'name',
      width: 220,
      ellipsis: true,
    },
    {
      key: 'type',
      title: translate('ui.type'),
      width: 130,
      render: (_, r) => (
        <Tag>{cronTypes.find((t) => t.value === r.type)?.label ?? r.type}</Tag>
      ),
    },
    {
      key: 'status',
      title: translate('ui.status_3'),
      width: 100,
      render: (_, row) => (
        <Tooltip
          title={
            row.disabledReason ||
            translate(
              'ui.click',
              row.enabled ? translate('ui.disable_3') : translate('ui.enable'),
            )
          }
        >
          <Button
            type="link"
            className="cron-status"
            style={{
              color: row.enabled ? token.colorSuccess : token.colorError,
            }}
            onClick={() => toggle(row)}
            iconPosition="end"
            icon={
              row.enabled ? (
                <Play size={12} strokeWidth={2.2} fill="currentColor" />
              ) : (
                <Pause size={12} strokeWidth={2.2} />
              )
            }
          >
            {row.scheduleInvalid
              ? translate('ui.schedule_invalid')
              : row.enabled
                ? translate('ui.normal')
                : translate('ui.disable_3')}
          </Button>
        </Tooltip>
      ),
    },
    {
      key: 'backupTarget',
      title: translate('ui.backup_to'),
      dataIndex: 'backupTarget',
      render: (target: string) => target || '—',
    },
    {
      key: 'backupPath',
      title: translate('ui.backup_path'),
      dataIndex: 'backupPath',
      width: 240,
      ellipsis: true,
      render: (path: string) =>
        path ? (
          <Tooltip title={path}>
            <Typography.Link
              onClick={() =>
                navigate(`/files?path=${encodeURIComponent(path)}`)
              }
            >
              {path}
            </Typography.Link>
          </Tooltip>
        ) : (
          '—'
        ),
    },
    {
      key: 'schedule',
      title: translate('ui.implementation_cycle'),
      width: 180,
      render: (_, r) => (
        <Tooltip title={`${r.schedule} · ${r.timezone}`}>
          <span>{r.scheduleDesc}</span>
        </Tooltip>
      ),
    },
    {
      key: 'lastRun',
      title: translate('ui.last_executed'),
      width: 240,
      render: (_, r) => (
        <>
          {r.lastRunAt
            ? formatTime(r.lastRunAt)
            : translate('ui.not_implemented')}{' '}
          {r.lastStatus && (
            <Tag
              color={
                r.lastStatus === 'success'
                  ? 'success'
                  : r.lastStatus === 'running'
                    ? 'processing'
                    : 'error'
              }
            >
              {{
                success: translate('ui.success'),
                running: translate('ui.in_progress'),
                failed: translate('ui.failed'),
                interrupted: translate('ui.interrupt'),
              }[r.lastStatus] ?? r.lastStatus}
            </Tag>
          )}
        </>
      ),
    },
    {
      key: 'actions',
      title: translate('ui.actions_2'),
      width: 240,
      fixed: fixedActions,
      render: (_, row) => (
        <Space className="cron-row-actions" size={12}>
          <Button
            type="link"
            disabled={row.lastStatus === 'running'}
            onClick={() => void action(row.id, 'run').catch(() => {})}
          >
            {translate('ui.implementation')}
          </Button>
          <Button
            type="link"
            disabled={row.lastStatus === 'running'}
            onClick={() =>
              void getCron(row.id)
                .then(setEditing)
                .catch(() => {})
            }
          >
            {translate('ui.edit_3')}
          </Button>
          <Button type="link" onClick={() => setLogs(row.id)}>
            {translate('ui.logs')}
          </Button>
          <Button
            type="link"
            onClick={() => void duplicate(row).catch(() => {})}
          >
            {translate('ui.copy_2')}
          </Button>
          <Button
            type="link"
            danger
            disabled={row.lastStatus === 'running'}
            onClick={() => remove(row)}
          >
            {translate('ui.delete_3')}
          </Button>
        </Space>
      ),
    },
  ];
  return (
    <>
      <Card className="cron-list-card" title={translate('ui.tasks_2')}>
        <Flex
          className="cron-toolbar"
          justify="space-between"
          gap={SPACING.md}
          wrap
          style={{ marginBottom: SPACING.lg }}
        >
          <Space wrap>
            <Button type="primary" onClick={() => setCreating(true)}>
              {translate('ui.add_task')}
            </Button>
            <Dropdown
              disabled={!selected.length || busy}
              menu={{
                items: [
                  {
                    key: 'enable',
                    label: translate('ui.enable_selected_tasks'),
                  },
                  {
                    key: 'disable',
                    label: translate('ui.disable_selected_tasks'),
                  },
                  { key: 'run', label: translate('ui.run_selected_tasks') },
                  {
                    key: 'delete',
                    label: translate('ui.delete_selected_tasks'),
                    danger: true,
                  },
                ],
                onClick: ({ key }) => {
                  if (key === 'delete')
                    modal.confirm({
                      title: translate(
                        'ui.delete_the_selected_a_mission',
                        selected.length,
                      ),
                      content: translate(
                        'ui.backup_files_are_kept_and_running_jobs_are',
                      ),
                      onOk: () => batch(key),
                    });
                  else void batch(key);
                },
              }}
            >
              <Button loading={busy} disabled={!selected.length}>
                {translate('ui.batch_operations')}
                {selected.length ? ` (${selected.length})` : ''}
              </Button>
            </Dropdown>
          </Space>
          <Space wrap>
            <Select
              allowClear
              placeholder={translate('ui.all_types')}
              style={{ width: 132, maxWidth: '100%' }}
              options={cronTypes}
              value={type}
              onChange={(value) => {
                setType(value);
                setPage(1);
              }}
            />
            <Select
              allowClear
              placeholder={translate('ui.all_status')}
              style={{ width: 120, maxWidth: '100%' }}
              options={[
                { value: 'enabled', label: translate('ui.enabled_2') },
                { value: 'disabled', label: translate('ui.disabled_2') },
                { value: 'failed', label: translate('ui.last_failed') },
              ]}
              value={status}
              onChange={(value) => {
                setStatus(value);
                setPage(1);
              }}
            />
            <Input.Search
              placeholder={translate('ui.search_by_task_name')}
              allowClear
              value={keywordInput}
              onChange={(event) => {
                setKeywordInput(event.target.value);
                if (!event.target.value) {
                  setKeyword('');
                  setPage(1);
                }
              }}
              onSearch={(value) => {
                setKeyword(value);
                setPage(1);
              }}
            />
            <Tooltip title={translate('ui.refresh_2')}>
              <Button
                aria-label={translate('ui.refresh_2')}
                icon={<RotateCw size={16} strokeWidth={1.9} />}
                onClick={refresh}
              />
            </Tooltip>
            <Popover
              trigger="click"
              placement="bottomRight"
              title={translate('ui.show_columns')}
              content={
                <Space direction="vertical">
                  {columnsQuery.error && (
                    <Alert type="error" message={columnsQuery.error.message} />
                  )}
                  <Checkbox.Group
                    value={visible}
                    options={columnOptions}
                    disabled={
                      columnsSaving ||
                      columnsQuery.isPending ||
                      columnsQuery.isError
                    }
                    style={{ display: 'flex', flexDirection: 'column', gap: 8 }}
                    onChange={async (values) => {
                      setColumnsSaving(true);
                      try {
                        const result = await request<{ columns: string[] }>(
                          '/api/crons/columns',
                          {
                            method: 'PUT',
                            data: {
                              columns: Array.from(
                                new Set([...values, 'actions']),
                              ),
                            },
                          },
                        );
                        client.setQueryData(['cron-columns'], result);
                      } finally {
                        setColumnsSaving(false);
                      }
                    }}
                  />
                </Space>
              }
            >
              <Button
                aria-label={translate('ui.show_columns')}
                title={translate('ui.show_columns')}
                icon={<Settings size={16} strokeWidth={1.9} />}
              />
            </Popover>
          </Space>
        </Flex>
        {query.error && (
          <Alert
            type="error"
            message={
              query.error instanceof Error
                ? query.error.message
                : translate('ui.could_not_read')
            }
          />
        )}
        <ContentSizedTable<Cron>
          fillColumn="name"
          growColumns={['backupPath']}
          rowKey="id"
          size="middle"
          loading={query.isLoading}
          dataSource={query.data?.list}
          rowSelection={{ selectedRowKeys: selected, onChange: setSelected }}
          pagination={{
            current: page,
            pageSize: size,
            total: query.data?.total,
            showSizeChanger: true,
            onChange: (p, s) => {
              setPage(p);
              setSize(s);
              setSelected([]);
            },
          }}
          columns={columns.filter(
            (column) =>
              column.key === 'actions' || visible.includes(String(column.key)),
          )}
        />
      </Card>
      <Modal
        open={creating || !!editing}
        title={
          editing?.id
            ? translate('ui.edit_schedule_tasks')
            : editing
              ? translate('ui.copy_scheduled_tasks')
              : translate('ui.add_scheduled_tasks')
        }
        width={LAYOUT.logDrawerWidth}
        centered
        styles={{
          content: {
            display: 'flex',
            flexDirection: 'column',
            maxHeight: `calc(100dvh - ${SPACING.xl * 2}px)`,
          },
          header: { flexShrink: 0 },
          body: { display: 'flex', minHeight: 0, overflow: 'hidden' },
        }}
        footer={null}
        onCancel={() => {
          setEditing(undefined);
          setCreating(false);
        }}
        destroyOnHidden
      >
        {(creating || editing) && (
          <CronForm
            key={editing?.id || 'new'}
            initial={editing}
            onCancel={() => {
              setEditing(undefined);
              setCreating(false);
            }}
            onSaved={() => {
              setEditing(undefined);
              setCreating(false);
              refresh();
              message.success(
                editing?.id
                  ? translate('ui.future_runs_rescheduled')
                  : translate('ui.task_added'),
              );
            }}
          />
        )}
      </Modal>
      {logs && (
        <LogsDrawer
          key={logs}
          id={logs}
          onRun={() => action(logs, 'run', true, false)}
          onClose={() => {
            setLogs(undefined);
            refresh();
          }}
        />
      )}
    </>
  );
}
