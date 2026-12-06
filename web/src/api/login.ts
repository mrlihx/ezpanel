import { language } from '../i18n/locale';
import type { User } from './auth';

export type LoginBranding = {
  alias: string;
  ssoTitle?: string;
  totpEnabled?: boolean;
};

export class LoginRequestError extends Error {
  constructor(
    readonly status: number,
    readonly code?: number,
    message?: string,
  ) {
    super(message);
  }
}

async function request<T>(path: string, body?: object): Promise<T> {
  const response = await fetch(path, {
    method: body ? 'POST' : 'GET',
    headers: {
      'X-Panel-Request': '1',
      'Accept-Language': language,
      ...(body && { 'Content-Type': 'application/json' }),
    },
    body: body && JSON.stringify(body),
  });
  if (!response.headers.get('Content-Type')?.includes('application/json')) {
    throw new LoginRequestError(response.status);
  }
  const result: { code: number; msg: string; data: T } = await response.json();
  if (!response.ok || result.code !== 0) {
    throw new LoginRequestError(response.status, result.code, result.msg);
  }
  return result.data;
}

export const getLoginBranding = () =>
  request<LoginBranding>('/api/auth/branding');

export const submitLogin = (body: {
  username: string;
  password: string;
  totpCode?: string;
}) => request<User>('/api/auth/login', body);

export const getLoginSession = () => request<User>('/api/auth/me');
