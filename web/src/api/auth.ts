import { request } from './client';
import type { Language } from '../i18n';
export type User = {
  id?: number;
  username: string;
  language: Language;
  role?: 'admin' | 'user';
  permissions?: string;
  isSystem?: boolean;
  timezone: string;
  alias: string;
  idleMinutes: number;
  siteRoot: string;
  backupRoot: string;
};
export const me = () => request<User>('/api/auth/me', { silentError: true });
export const saveLanguage = (language: Language) =>
  request<User>('/api/auth/language', { method: 'PUT', data: { language } });
export const changeOwnPassword = (data: {
  oldPassword: string;
  newPassword: string;
}) =>
  request<{ loginUrl: string }>('/api/auth/password', { method: 'POST', data });
export const logout = () =>
  request<null>('/api/auth/logout', { method: 'POST' });

export type TOTPSetup = {
  secret?: string;
  otpauthUrl?: string;
  issuer?: string;
  account?: string;
  existing?: boolean;
};
export const totpStatus = () =>
  request<{ enabled: boolean; hasSecret?: boolean }>('/api/auth/totp');
export const setupTOTP = (reset = false) =>
  request<TOTPSetup>('/api/auth/totp/setup', {
    method: 'POST',
    data: { reset },
  });
export const enableTOTP = (data: { secret: string; code: string }) =>
  request<{ enabled: boolean }>('/api/auth/totp/enable', {
    method: 'POST',
    data,
  });
export const disableTOTP = (code: string) =>
  request<{ enabled: boolean }>('/api/auth/totp/disable', {
    method: 'POST',
    data: { code },
  });

export type SSOConfig = {
  enabled: boolean;
  pluginId: string;
  issuer: string;
  clientId: string;
  subject: string;
  secretSet: boolean;
  callback: string;
};
export type SSOInput = Omit<SSOConfig, 'secretSet' | 'callback'> & {
  clientSecret?: string;
};
export const ssoConfig = () => request<SSOConfig>('/api/auth/sso/config');
export const saveSSOConfig = (data: SSOInput) =>
  request<SSOConfig>('/api/auth/sso/config', { method: 'PUT', data });

export type PanelRole = 'admin' | 'user';

export type PanelUser = {
  id: number;
  username: string;
  role: PanelRole;
  permissions: string;
  enabled: boolean;
  isSystem: boolean;
  createdAt: string;
};

export type PanelLoginAlertConfig = {
  enabled: boolean;
  channelIds: string[];
};

export const panelLoginAlertConfig = () =>
  request<PanelLoginAlertConfig>('/api/auth/login-alert');
export const savePanelLoginAlertConfig = (data: PanelLoginAlertConfig) =>
  request<PanelLoginAlertConfig>('/api/auth/login-alert', {
    method: 'PUT',
    data,
  });

export const listUsers = () => request<PanelUser[]>('/api/auth/users');
export const createUser = (data: {
  username: string;
  password: string;
  role: PanelRole;
}) => request<PanelUser>('/api/auth/users', { method: 'POST', data });
export const updateUserStatus = (id: number, enabled: boolean) =>
  request<PanelUser>(`/api/auth/users/${id}/status`, {
    method: 'PUT',
    data: { enabled },
  });
export const updateUserCredentials = (
  id: number,
  data: { username: string; password?: string },
) =>
  request<null>(`/api/auth/users/${id}/password`, {
    method: 'PUT',
    data,
  });
export const updateUserPermissions = (
  id: number,
  data: { role: PanelRole; permissions: string },
) =>
  request<PanelUser>(`/api/auth/users/${id}/permissions`, {
    method: 'PUT',
    data,
  });
export const deleteUser = (id: number) =>
  request<null>(`/api/auth/users/${id}`, { method: 'DELETE' });

export type APIToken = {
  id: string;
  name: string;
  tokenPrefix: string;
  userId: number;
  username?: string;
  scopes: string;
  expiresAt: string | null;
  lastUsedAt: string | null;
  createdAt: string;
};

export const listAPITokens = () => request<APIToken[]>('/api/auth/tokens');
export const createAPIToken = (data: {
  name: string;
  scopes?: string;
  expiresInDays?: number;
}) =>
  request<{ token: string; item: APIToken }>('/api/auth/tokens', {
    method: 'POST',
    data,
  });
export const deleteAPIToken = (id: string) =>
  request<null>(`/api/auth/tokens/${id}`, { method: 'DELETE' });
