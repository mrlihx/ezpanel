import { t as translate } from '../i18n';
import axios, { type AxiosRequestConfig } from 'axios';
import { useAuth } from '../stores/auth';
import { language } from '../i18n';

type Options = AxiosRequestConfig & { silentError?: boolean };
type Envelope<T> = { code: number; msg: string; data: T; error?: string };
export class APIError extends Error {
  constructor(
    public code: number,
    message: string,
    public status?: number,
    public eventCode?: string,
  ) {
    super(message);
  }
}
let showError: (message: string) => void = () => {};
export function configureErrors(handler: typeof showError) {
  showError = handler;
}
const client = axios.create({
  baseURL: '/',
  headers: { 'X-Panel-Request': '1', 'Accept-Language': language },
});

let activityUntil = 0;

export function markPanelActivity() {
  activityUntil = Date.now() + 2000;
}

export const panelTaskSubmitted = 'panel-task-submitted';

client.interceptors.request.use(
  (config) => {
    if (
      Date.now() < activityUntil &&
      !document.hidden &&
      config.url?.startsWith('/api/') &&
      useAuth.getState().user
    ) {
      // 把操作标记附在已有请求上，每次操作只标记一次。
      activityUntil = 0;
      config.headers.set('X-Panel-Activity', '1');
    }
    return config;
  },
  undefined,
  { synchronous: true },
);

export async function request<T>(
  url: string,
  options: Options = {},
): Promise<T> {
  try {
    const result = await client.request<Envelope<T>>({ url, ...options });
    if (result.data.code !== 0)
      throw new APIError(
        result.data.code,
        result.data.msg,
        result.status,
        result.data.error,
      );
    const data = result.data.data;
    const method = result.config.method;
    if (
      (method === 'post' ||
        method === 'put' ||
        method === 'patch' ||
        method === 'delete') &&
      data &&
      typeof data === 'object' &&
      (('taskId' in data && typeof data.taskId === 'string' && data.taskId) ||
        ('runId' in data && typeof data.runId === 'string' && data.runId))
    ) {
      window.dispatchEvent(new Event(panelTaskSubmitted));
    }
    return data;
  } catch (error) {
    if (axios.isCancel(error)) throw error;
    const body = axios.isAxiosError<Envelope<unknown>>(error)
      ? error.response?.data
      : undefined;
    const failure =
      error instanceof APIError
        ? error
        : new APIError(
            body?.code ?? 5000,
            body?.msg ??
              translate(
                'ui.request_failed_check_your_connection_and_try_again',
              ),
            axios.isAxiosError(error) ? error.response?.status : undefined,
            body?.error,
          );
    const sessionEnded =
      failure.status === 404 &&
      url === '/api/auth/me' &&
      Boolean(useAuth.getState().user);
    if ((failure.code === 1002 && url !== '/api/auth/login') || sessionEnded) {
      useAuth.getState().setUser(null);
      if (location.pathname !== '/login')
        location.assign(
          `/login?redirect=${encodeURIComponent(location.pathname + location.search + location.hash)}`,
        );
    }
    if (!options.silentError && failure.code !== 1002)
      showError(failure.message);
    throw failure;
  }
}
