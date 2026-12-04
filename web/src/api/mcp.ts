import { request } from './client';

export type McpToolPermissions = {
  allowSystemRead: boolean;
  allowWebsiteRead: boolean;
  allowDockerRead: boolean;
  allowDockerManage: boolean;
  allowFileRead: boolean;
  fileRoots?: string[];
  allowWafRead: boolean;
  allowServiceRead: boolean;
  allowServiceManage: boolean;
  allowCronRead: boolean;
};

export type McpStatus = {
  enabled: boolean;
  port: number;
  scheme: 'http' | 'https';
  listenError?: string;
  endpoint: string;
  credentialCount: number;
  activeCredentialCount: number;
  recentCalls24h: number;
};

export type McpCredential = {
  id: string;
  name: string;
  tokenPrefix: string;
  enabled: boolean;
  permissions: McpToolPermissions;
  expiresAt?: string | null;
  expired?: boolean;
  lastUsedAt?: string | null;
  createdAt: string;
  token?: string;
};

export type McpCredentialInput = {
  name: string;
  expireDays: number;
  permissions: McpToolPermissions;
  enabled?: boolean;
  keepExpiresAt?: boolean;
};

export type McpLogItem = {
  id: number;
  credentialId: string;
  credentialName: string;
  clientIp: string;
  method: string;
  toolName: string;
  success: boolean;
  durationMs: number;
  errorMsg: string;
  createdAt: string;
};

export const getMcpStatus = () => request<McpStatus>('/api/mcp/status');

export const setMcpService = (data: { enabled?: boolean; port?: number }) =>
  request<{ enabled: boolean; port: number }>('/api/mcp/service', {
    method: 'POST',
    data,
  });

export const listMcpCredentials = () =>
  request<{ list: McpCredential[] }>('/api/mcp/credentials');

export const createMcpCredential = (data: McpCredentialInput) =>
  request<McpCredential>('/api/mcp/credentials', {
    method: 'POST',
    data,
  });

export const updateMcpCredential = (id: string, data: McpCredentialInput) =>
  request<McpCredential>(`/api/mcp/credentials/${encodeURIComponent(id)}`, {
    method: 'PUT',
    data,
  });

export const toggleMcpCredentialStatus = (id: string, enabled: boolean) =>
  request<McpCredential>(
    `/api/mcp/credentials/${encodeURIComponent(id)}/status`,
    {
      method: 'PUT',
      data: { enabled },
    },
  );

export const deleteMcpCredential = (id: string) =>
  request<null>(`/api/mcp/credentials/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });

export const getMcpCredentialSecret = (id: string, signal: AbortSignal) =>
  request<{ id: string; name: string; token: string }>(
    `/api/mcp/credentials/${encodeURIComponent(id)}/secret`,
    { signal, silentError: true },
  );

export const listMcpLogs = (
  page: number,
  size: number,
  credentialId?: string,
  signal?: AbortSignal,
) =>
  request<{ list: McpLogItem[]; total: number }>('/api/mcp/logs', {
    params: { page, page_size: size, credentialId },
    signal,
  });

export const clearMcpLogs = () =>
  request<null>('/api/mcp/logs', { method: 'DELETE' });
