import { t as translate } from '../i18n';
import { useCallback, useEffect, useRef, useState } from 'react';
import {
  useQuery,
  useQueryClient,
  type UseQueryResult,
} from '@tanstack/react-query';
import { Alert, Button, Empty, Flex, Grid, Modal, Spin, Tabs, Tag } from 'antd';
import { RotateCw } from 'lucide-react';
import ContentSizedTable from './ContentSizedTable';
import { listTasks, type TaskSummary } from '../api/task';
import { TaskCancelButton, TaskContent } from './TaskDrawer';
import { useMessageBox } from '../stores/messageBox';
import { useNodeStore } from '../stores/node';
import { LAYOUT, SPACING } from '../styles/tokens';
import { formatTime } from '../utils/format';
import './MessageBox.css';
const actions: Record<string, string> = {
  install: translate('ui.install'),
  update: translate('ui.update'),
  uninstall: translate('ui.uninstall'),
  switch: translate('ui.switch_version'),
  reinstall: translate('ui.reinstall'),
  start: translate('ui.start'),
  stop: translate('ui.stop'),
  restart: translate('ui.restart'),
  reload: translate('ui.reload_configuration'),
  'rsync-send': translate('ui.rsync_send'),
  'tomcat-start': translate('ui.start_tomcat_project'),
  'tomcat-restart': translate('ui.restart_tomcat_project'),
};
const applications: Record<string, string> = {
  nginx: 'Nginx',
  mysql: 'MySQL',
  mariadb: 'MariaDB',
  redis: 'Redis',
  docker: 'Docker',
  frp: translate('ui.frp_service'),
  'mysql-client': translate('ui.mysql_client'),
};
const statuses = {
  running: { label: translate('ui.in_progress'), color: 'processing' },
  success: { label: translate('ui.success'), color: 'success' },
  failed: { label: translate('ui.failed'), color: 'error' },
  interrupted: { label: translate('ui.interrupted'), color: 'warning' },
};
const messagePageSize = 10;
const runningPageSize = 20;

export default function MessageBox({
  running,
}: {
  running: UseQueryResult<{ list: TaskSummary[]; total: number }, Error>;
}) {
  const box = useMessageBox();
  const client = useQueryClient();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const { md } = Grid.useBreakpoint();
  const [page, setPage] = useState(1);
  const [runningPage, setRunningPage] = useState(1);
  const [logTaskId, setLogTaskId] = useState<string>();
  const refreshedTasks = useRef(new Set<string>());
  const previousRunning = useRef(new Set<string>());
  const lastRunningPage = Math.max(
    1,
    Math.ceil((running.data?.total ?? 0) / runningPageSize),
  );
  const activeRunningPage = Math.min(runningPage, lastRunningPage);
  const otherRunningPage = useQuery({
    queryKey: ['message-box-tasks', 'running', activeNodeId, activeRunningPage],
    queryFn: ({ signal }) =>
      listTasks(
        {
          scope: 'message-box',
          status: 'running',
          page: activeRunningPage,
          page_size: runningPageSize,
        },
        signal,
      ),
    enabled: box.open && box.tab === 'tasks' && activeRunningPage > 1,
  });
  const runningTasks = activeRunningPage === 1 ? running : otherRunningPage;
  const messages = useQuery({
    queryKey: ['message-box-tasks', 'finished', activeNodeId, page],
    queryFn: ({ signal }) =>
      listTasks(
        {
          scope: 'message-box',
          status: 'finished',
          page,
          page_size: messagePageSize,
        },
        signal,
      ),
    enabled: box.open,
    staleTime: 0,
  });
  const history = useQuery({
    queryKey: ['message-box-tasks', 'history', activeNodeId],
    queryFn: ({ signal }) =>
      listTasks(
        { scope: 'message-box', status: 'finished', page_size: 1 },
        signal,
      ),
    enabled: box.open && box.tab === 'logs' && !box.taskId,
  });
  const refreshApplications = useCallback(
    (taskIds: string[]) => {
      const refreshed = refreshedTasks.current;
      const pending = taskIds.filter((id) => !refreshed.has(id));
      if (!pending.length) return;
      for (const id of pending) refreshed.add(id);
      for (const key of [
        'frp-services',
        'app-sources',
        'software-catalog',
        'sysinfo-summary',
        'website-env',
        'websites',
        'project-service',
        'project-logs',
        'website-php-versions',
        'runtime-environments',
        'database-instances',
        'db-env',
        'db-servers',
        'nosql-env',
        'nosql-connections',
        'php-extensions',
        'php-config',
        'clamav-visual',
        'clamav-history',
        'clamav-quarantine',
        'software-tasks',
      ])
        void client.invalidateQueries({ queryKey: [key] });
    },
    [client],
  );
  useEffect(() => {
    if (!running.data) return;
    const current = new Set(running.data.list.map((task) => task.taskId));
    const finished = [...previousRunning.current].filter(
      (id) => !current.has(id),
    );
    previousRunning.current = current;
    refreshApplications(finished);
  }, [running.data, refreshApplications]);
  const columns = (showLog: (taskId: string) => void) => [
    {
      title: translate('ui.apply_item'),
      dataIndex: 'target',
      render: (value: string, row: TaskSummary) =>
        row.module === 'software' ? (applications[value] ?? value) : value,
    },
    {
      title: translate('ui.task_type'),
      dataIndex: 'action',
      render: (value: string) => actions[value] ?? value,
    },
    {
      title: translate('ui.status_3'),
      dataIndex: 'status',
      render: (value: TaskSummary['status']) => (
        <Tag color={statuses[value].color}>{statuses[value].label}</Tag>
      ),
    },
    {
      title: translate('ui.start_time_2'),
      dataIndex: 'startedAt',
      render: (value: string) => formatTime(value),
    },
    {
      title: translate('ui.duration'),
      dataIndex: 'durationMs',
      render: (value: number | null) => {
        if (value == null) return '—';
        if (value < 1000) return value + translate('ui.milliseconds');
        if (value < 60000)
          return (value / 1000).toFixed(1) + translate('ui.sec');
        const seconds = Math.floor(value / 1000);
        return (
          Math.floor(seconds / 60) +
          translate('ui.min') +
          (seconds % 60) +
          translate('ui.sec')
        );
      },
    },
    {
      title: translate('ui.actions_2'),
      key: 'view',
      render: (_: unknown, row: TaskSummary) => (
        <Flex align="center">
          <Button type="link" onClick={() => showLog(row.taskId)}>
            {translate('ui.execution_logs')}
          </Button>
          {row.cancellable && <TaskCancelButton taskId={row.taskId} link />}
        </Flex>
      ),
    },
  ];
  const [logRefresh, setLogRefresh] = useState(0);
  const taskId = box.taskId ?? history.data?.list[0]?.taskId;
  return (
    <>
      <Modal
        title={translate('ui.message_center')}
        open={box.open}
        centered
        className="panel-message-box"
        onCancel={() => {
          setLogTaskId(undefined);
          box.close();
        }}
        footer={null}
        width={LAYOUT.messageBoxWidth}
        styles={{
          body: {
            height: `min(${LAYOUT.messageBoxHeight}, max(0px, calc(100dvh - 116px - env(safe-area-inset-top, 0px) - env(safe-area-inset-bottom, 0px))))`,
          },
        }}
        destroyOnHidden
      >
        <Tabs
          className="message-box-tabs"
          activeKey={box.tab}
          onChange={box.selectTab}
          tabPosition={md ? 'left' : 'top'}
          items={[
            {
              key: 'tasks',
              label: translate('ui.tasks_3', running.data?.total ?? '—'),
              children: (
                <div className="message-box-list-pane">
                  {runningTasks.error && (
                    <Alert
                      type="error"
                      message={runningTasks.error.message}
                      action={
                        <Button onClick={() => void runningTasks.refetch()}>
                          {translate('ui.retry')}
                        </Button>
                      }
                    />
                  )}
                  {(running.data?.total ?? 0) > 0 ? (
                    <ContentSizedTable<TaskSummary>
                      fillColumn="target"
                      rowKey="taskId"
                      size="small"
                      columns={columns(box.show)}
                      dataSource={runningTasks.data?.list}
                      loading={runningTasks.isPending}
                      pagination={{
                        current: activeRunningPage,
                        pageSize: runningPageSize,
                        total: running.data?.total,
                        hideOnSinglePage: true,
                        showSizeChanger: false,
                        onChange: setRunningPage,
                      }}
                    />
                  ) : (
                    !runningTasks.error && (
                      <Flex
                        align="center"
                        justify="center"
                        style={{ height: '100%' }}
                      >
                        {runningTasks.isPending ? (
                          <Spin />
                        ) : (
                          <Empty
                            description={translate(
                              'ui.no_tasks_currently_performed',
                            )}
                          />
                        )}
                      </Flex>
                    )
                  )}
                </div>
              ),
            },
            {
              key: 'messages',
              label: translate('ui.messages', messages.data?.total ?? '—'),
              children: (
                <div className="message-box-list-pane">
                  {messages.error && (
                    <Alert
                      type="error"
                      message={messages.error.message}
                      action={
                        <Button onClick={() => void messages.refetch()}>
                          {translate('ui.retry')}
                        </Button>
                      }
                    />
                  )}
                  <ContentSizedTable<TaskSummary>
                    fillColumn="target"
                    rowKey="taskId"
                    size="small"
                    columns={columns(setLogTaskId)}
                    loading={messages.isPending}
                    dataSource={messages.data?.list}
                    pagination={{
                      current: page,
                      pageSize: messagePageSize,
                      total: messages.data?.total,
                      showSizeChanger: false,
                      onChange: setPage,
                    }}
                    locale={{
                      emptyText: (
                        <Empty
                          description={translate('ui.can_not_open_message_3')}
                        />
                      ),
                    }}
                  />
                </div>
              ),
            },
            {
              key: 'logs',
              label: translate('ui.execution_logs'),
              children: (
                <Flex
                  vertical
                  gap={SPACING.md}
                  className="message-box-log-pane"
                >
                  <Button
                    icon={<RotateCw size={15} strokeWidth={1.9} />}
                    loading={!taskId && history.isFetching}
                    style={{ alignSelf: 'flex-start', flexShrink: 0 }}
                    onClick={() => {
                      if (taskId) {
                        if (!box.taskId) box.show(taskId);
                        setLogRefresh((count) => count + 1);
                      } else {
                        void history.refetch();
                      }
                    }}
                  >
                    {translate('ui.refresh_logs')}
                  </Button>
                  {!taskId && history.error && (
                    <Alert type="error" message={history.error.message} />
                  )}
                  {taskId ? (
                    <TaskContent
                      key={`${taskId}-${logRefresh}`}
                      taskId={taskId}
                      onSettled={(task) => refreshApplications([task.taskId])}
                      logsOnly
                      fit
                    />
                  ) : (
                    !history.isPending && (
                      <Empty
                        description={translate('ui.no_execution_log_yet')}
                      />
                    )
                  )}
                </Flex>
              ),
            },
          ]}
        />
        <Modal
          title={translate('ui.execution_logs')}
          open={!!logTaskId}
          onCancel={() => setLogTaskId(undefined)}
          footer={null}
          width={LAYOUT.messageBoxWidth}
          centered
          destroyOnHidden
        >
          {logTaskId && (
            <Flex
              vertical
              style={{
                height: `min(${LAYOUT.messageBoxHeight}, calc(100dvh - 100px))`,
              }}
            >
              <TaskContent key={logTaskId} taskId={logTaskId} logsOnly fit />
            </Flex>
          )}
        </Modal>
      </Modal>
    </>
  );
}
