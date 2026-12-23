import { bi, t as translate } from '../i18n';
import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  Button,
  Drawer,
  Flex,
  Tag,
  Typography,
  List,
  Popconfirm,
} from 'antd';
import { useMutation } from '@tanstack/react-query';
import { cancelTask, subscribeTask, type Task } from '../api/task';
import LogText from './LogText';
import { LAYOUT, SPACING } from '../styles/tokens';
import { formatTime } from '../utils/format';
const states = {
  running: { label: translate('ui.in_progress'), color: 'processing' },
  success: { label: translate('ui.success'), color: 'success' },
  failed: { label: translate('ui.failed'), color: 'error' },
  interrupted: { label: translate('ui.interrupted'), color: 'warning' },
};
type Props = {
  taskId: string | null;
  title: string;
  open: boolean;
  watchWhenClosed?: boolean;
  forceLocal?: boolean;
  onClose: () => void;
  onSuccess?: () => void;
  onSettled?: (task: Task) => void;
  onRetry?: () => void;
};
export default function TaskDrawer(props: Props) {
  const [notified] = useState(() => new Set<string>());
  return (
    <Drawer
      title={props.title}
      width={LAYOUT.drawerWidth}
      open={props.open}
      onClose={props.onClose}
      styles={{
        body: {
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        },
      }}
    >
      {(props.open || props.watchWhenClosed) && props.taskId && (
        <TaskContent
          key={props.taskId}
          {...props}
          taskId={props.taskId}
          notified={notified}
          fit
        />
      )}
    </Drawer>
  );
}
export function TaskCancelButton({
  taskId,
  link = false,
  forceLocal = false,
}: {
  taskId: string;
  link?: boolean;
  forceLocal?: boolean;
}) {
  const cancel = useMutation({
    mutationFn: () => cancelTask(taskId, forceLocal),
  });
  return (
    <Popconfirm
      title={translate('ui.cancel_this_task')}
      description={translate('ui.changes_already_made_may_remain_in_effect')}
      okText={translate('ui.cancel_task')}
      okButtonProps={{ danger: true }}
      cancelText={translate('ui.continue_running')}
      onConfirm={() => cancel.mutate()}
    >
      <Button
        type={link ? 'link' : 'default'}
        size="small"
        danger
        loading={cancel.isPending}
        disabled={cancel.isSuccess}
      >
        {cancel.isSuccess
          ? translate('ui.canceling')
          : link
            ? translate('ui.cancel_2')
            : translate('ui.cancel_task')}
      </Button>
    </Popconfirm>
  );
}
export function TaskContent({
  taskId,
  onSuccess,
  onSettled,
  onRetry,
  notified,
  logsOnly = false,
  fit = false,
  forceLocal = false,
}: Pick<Props, 'onSuccess' | 'onSettled' | 'onRetry' | 'forceLocal'> & {
  taskId: string;
  notified?: Set<string>;
  logsOnly?: boolean;
  fit?: boolean;
}) {
  const [task, setTask] = useState<Task>();
  const [logs, setLogs] = useState<string[]>([]);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const callbacks = useRef({ onSuccess, onSettled });
  useEffect(() => {
    callbacks.current = { onSuccess, onSettled };
  }, [onSuccess, onSettled]);
  useEffect(
    () =>
      subscribeTask(
        taskId,
        (next, finished) => {
          setError('');
          setTask(next);
          if (next.logs.length)
            setLogs((previous) => [...previous, ...next.logs]);
          if (finished && !notified?.has(taskId)) {
            notified?.add(taskId);
            if (next.status === 'success') callbacks.current.onSuccess?.();
            callbacks.current.onSettled?.(next);
          }
        },
        setError,
        true,
        forceLocal,
      ),
    [taskId, attempt, forceLocal, notified],
  );
  const loadError = error && (
    <Alert
      type="error"
      message={error}
      action={
        <Button
          size="small"
          onClick={() => {
            setTask(undefined);
            setLogs([]);
            setError('');
            setAttempt(attempt + 1);
          }}
        >
          {translate('ui.reconnect')}
        </Button>
      }
    />
  );
  const output = (
    <LogText
      key={`${taskId}:${attempt}`}
      aria-label={translate('ui.task_log')}
      hostStyle={
        fit
          ? { flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }
          : undefined
      }
      style={{
        padding: SPACING.lg,
        paddingTop: 42,
        height: fit
          ? undefined
          : logsOnly
            ? LAYOUT.messageBoxHeight
            : LAYOUT.taskLogHeight,
        flex: fit ? 1 : undefined,
        minHeight: fit ? 0 : undefined,
      }}
    >
      {logs.join('\n') ||
        (logsOnly && !task && !error
          ? translate('ui.loading_logs')
          : translate('ui.no_logs'))}
    </LogText>
  );
  if (logsOnly) {
    return (
      <Flex
        vertical
        gap={SPACING.md}
        style={fit ? { flex: 1, minHeight: 0 } : undefined}
      >
        {loadError}
        {task?.errorMsg && (
          <Alert
            type={task.status === 'interrupted' ? 'warning' : 'error'}
            showIcon
            message={task.errorMsg}
          />
        )}
        {output}
      </Flex>
    );
  }
  const status = task ? states[task.status] : undefined;
  return (
    <Flex
      vertical
      gap={SPACING.lg}
      style={fit ? { flex: 1, minHeight: 0 } : undefined}
    >
      <Flex align="center" justify="space-between" wrap="wrap" gap={8}>
        <Typography.Text type="secondary">
          {translate('ui.continue_task_after_closing_window')}
        </Typography.Text>
        {task?.cancellable && (
          <TaskCancelButton taskId={taskId} forceLocal={forceLocal} />
        )}
      </Flex>
      {status && <Tag color={status.color}>{status.label}</Tag>}
      {task && (
        <Typography.Text type="secondary">
          {translate('ui.start_time_3')}
          {formatTime(task.startedAt)}
          {translate('ui.server_time_zone')}
          {task.exitCode !== null && translate('ui.exit_code', task.exitCode)}
        </Typography.Text>
      )}
      {loadError}
      {task?.errorMsg && (
        <Alert
          type={task.status === 'interrupted' ? 'warning' : 'error'}
          message={task.errorMsg}
          description={
            task.status === 'interrupted'
              ? translate('ui.the_task_has_been_interrupted_and_the_target')
              : undefined
          }
        />
      )}{' '}
      {task?.logTruncated && (
        <Alert
          type="warning"
          message={translate(
            'ui.log_has_reached_its_maximum_and_subsequent_output',
          )}
        />
      )}
      {output}
      {task?.batch && (
        <>
          <Typography.Text strong>
            {translate('ui.operation_result_success')}
            {task.batch.successCount}
            {translate('ui.item_failed')} {task.batch.failedCount}
            {translate('ui.item')}
            {!!task.batch.skippedCount &&
              bi(
                `，跳过 ${task.batch.skippedCount} 项`,
                `, skipped ${task.batch.skippedCount}`,
              )}
          </Typography.Text>
          <List
            dataSource={task.batch.results.filter(
              (item) => item.code !== 0 || item.skipped,
            )}
            renderItem={(item) => (
              <List.Item>
                <Alert
                  type={item.skipped ? 'info' : 'error'}
                  message={item.target}
                  description={item.msg}
                />
              </List.Item>
            )}
          />
        </>
      )}
      {task?.metadata && (
        <>
          <Typography.Text strong>
            {translate('ui.operation_results')}
          </Typography.Text>
          <List
            dataSource={task.metadata}
            renderItem={(item) => (
              <List.Item>
                <Typography.Text>{item}</Typography.Text>
              </List.Item>
            )}
          />
        </>
      )}
      {task &&
        (task.status === 'failed' || task.status === 'interrupted') &&
        onRetry && (
          <Button onClick={onRetry}>
            {translate('ui.reconfirm_and_try_again')}
          </Button>
        )}
    </Flex>
  );
}
