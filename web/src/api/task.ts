import { panelTaskSubmitted, request } from './client';
import { openEventStream } from './eventStream';
import { PANEL_NODE_CHANGED_EVENT } from '../utils/nodeUrl';
export type Task = {
  taskId: string;
  module: string;
  action: string;
  target: string;
  resourceId: string;
  status: 'running' | 'success' | 'failed' | 'interrupted';
  cancellable: boolean;
  exitCode: number | null;
  startedAt: string;
  finishedAt: string | null;
  durationMs: number | null;
  errorCode: number;
  errorMsg: string;
  result: unknown;
  batch?: {
    successCount: number;
    failedCount: number;
    skippedCount?: number;
    results: { target: string; code: number; msg: string; skipped?: boolean }[];
  };
  metadata?: string[];
  logs: string[];
  nextOffset: number;
  logTruncated: boolean;
};
export type TaskSummary = Pick<
  Task,
  | 'taskId'
  | 'module'
  | 'action'
  | 'target'
  | 'resourceId'
  | 'status'
  | 'cancellable'
  | 'startedAt'
  | 'finishedAt'
  | 'durationMs'
  | 'exitCode'
  | 'errorMsg'
>;
export const listTasks = (
  params: {
    module?: string;
    scope?: 'message-box';
    status?: 'running' | 'finished';
    page?: number;
    page_size?: number;
  },
  signal?: AbortSignal,
) =>
  request<{ list: TaskSummary[]; total: number }>('/api/tasks', {
    params,
    signal,
    silentError: true,
  });
export const cancelTask = (id: string, forceLocal = false) =>
  request(`/api/tasks/${encodeURIComponent(id)}/cancel`, {
    method: 'POST',
    headers: forceLocal ? { 'X-Panel-Node': 'local' } : undefined,
  });

function describeTask(task: Task): Task {
  const result = task.result;
  if (result && typeof result === 'object') {
    if (
      'successCount' in result &&
      typeof result.successCount === 'number' &&
      'failedCount' in result &&
      typeof result.failedCount === 'number' &&
      'results' in result &&
      Array.isArray(result.results)
    ) {
      const rows: unknown[] = result.results;
      const items = rows.flatMap((item) =>
        item &&
        typeof item === 'object' &&
        'target' in item &&
        typeof item.target === 'string' &&
        'code' in item &&
        typeof item.code === 'number' &&
        'msg' in item &&
        typeof item.msg === 'string'
          ? [
              {
                target: item.target,
                code: item.code,
                msg: item.msg,
                skipped: 'skipped' in item && item.skipped === true,
              },
            ]
          : [],
      );
      task.batch = {
        successCount: result.successCount,
        failedCount: result.failedCount,
        skippedCount:
          'skippedCount' in result && typeof result.skippedCount === 'number'
            ? result.skippedCount
            : undefined,
        results: items,
      };
    } else {
      task.metadata = Object.entries(result).map(
        ([key, value]) =>
          `${key}：${typeof value === 'object' ? JSON.stringify(value) : String(value)}`,
      );
    }
  } else if (result != null) {
    task.metadata = [String(result)];
  }
  return task;
}

export function subscribeTask(
  id: string,
  onUpdate: (task: Task, finished: boolean) => void,
  onError: (message: string, reconnecting: boolean) => void,
  logs = true,
  forceLocal = false,
) {
  const close = openEventStream(
    `/api/tasks/${encodeURIComponent(id)}/stream?logs=${logs}`,
    {
      task: (data) => onUpdate(describeTask(data as Task), false),
      done: (data) => {
        close();
        onUpdate(describeTask(data as Task), true);
      },
    },
    onError,
    forceLocal,
  );
  return close;
}

export function waitForTask(id: string, signal?: AbortSignal): Promise<Task> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(signal.reason);
      return;
    }
    const abort = () => {
      cleanup();
      reject(signal?.reason);
    };
    const close = subscribeTask(
      id,
      (task, finished) => {
        if (!finished) return;
        cleanup();
        resolve(task);
      },
      (message, reconnecting) => {
        if (reconnecting) return;
        cleanup();
        reject(new Error(message));
      },
      false,
    );
    function cleanup() {
      close();
      signal?.removeEventListener('abort', abort);
    }
    signal?.addEventListener('abort', abort, { once: true });
  });
}

type TaskChangeModule = 'software' | 'cron' | 'website' | 'docker';
type TaskChangeListener = {
  module: TaskChangeModule;
  onChange: () => void;
  revision?: string;
};
type ModuleTaskState = { revision: string; running: number };
const taskChangeListeners = new Set<TaskChangeListener>();
let taskChangeTimer: number | undefined;
let taskChangeRequest: AbortController | undefined;
let taskChangesRunning = false;
let taskChangesRefreshPending = false;

function refreshTaskChanges() {
  window.clearTimeout(taskChangeTimer);
  if (document.hidden || taskChangeListeners.size === 0) {
    taskChangesRefreshPending = false;
    taskChangeRequest?.abort();
    return;
  }
  if (taskChangeRequest) {
    taskChangesRefreshPending = true;
    return;
  }
  taskChangeTimer = window.setTimeout(pollTaskChanges, 0);
}

async function pollTaskChanges() {
  const controller = new AbortController();
  taskChangeRequest = controller;
  try {
    const states = await request<
      Partial<Record<TaskChangeModule, ModuleTaskState>>
    >('/api/tasks/changes/revisions', {
      params: { includeRunning: 1 },
      signal: controller.signal,
      silentError: true,
      timeout: 5000,
    });
    taskChangesRunning = false;
    for (const listener of taskChangeListeners) {
      const state = states[listener.module];
      const revision = state?.revision;
      taskChangesRunning ||= (state?.running ?? 0) > 0;
      const changed = revision !== undefined && revision !== listener.revision;
      listener.revision = revision;
      if (changed) listener.onChange();
    }
  } catch {
    // 连接恢复时重新同步列表。
    if (!controller.signal.aborted)
      for (const listener of taskChangeListeners) listener.revision = undefined;
  } finally {
    taskChangeRequest = undefined;
    if (taskChangesRefreshPending) {
      taskChangesRefreshPending = false;
      refreshTaskChanges();
    } else if (
      taskChangesRunning &&
      !document.hidden &&
      taskChangeListeners.size > 0
    ) {
      taskChangeTimer = window.setTimeout(pollTaskChanges, 4000);
    }
  }
}

export function subscribeTaskChanges(
  module: TaskChangeModule,
  onChange: () => void,
) {
  const listener = { module, onChange };
  taskChangeListeners.add(listener);
  if (taskChangeListeners.size === 1) {
    document.addEventListener('visibilitychange', refreshTaskChanges);
    window.addEventListener(panelTaskSubmitted, refreshTaskChanges);
    window.addEventListener('online', refreshTaskChanges);
    window.addEventListener(PANEL_NODE_CHANGED_EVENT, resetTaskChangesOnNode);
  }
  refreshTaskChanges();
  return () => {
    taskChangeListeners.delete(listener);
    if (taskChangeListeners.size === 0) {
      document.removeEventListener('visibilitychange', refreshTaskChanges);
      window.removeEventListener(panelTaskSubmitted, refreshTaskChanges);
      window.removeEventListener('online', refreshTaskChanges);
      window.removeEventListener(
        PANEL_NODE_CHANGED_EVENT,
        resetTaskChangesOnNode,
      );
      taskChangesRunning = false;
      refreshTaskChanges();
    }
  };
}

function resetTaskChangesOnNode() {
  for (const listener of taskChangeListeners) {
    listener.revision = undefined;
  }
  refreshTaskChanges();
}
