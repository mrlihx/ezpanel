import { request } from './client';

export type DNSProviderType =
  | 'cloudflare'
  | 'aliyun'
  | 'dnspod'
  | 'tencentcloud'
  | 'huaweicloud'
  | 'volcengine'
  | 'baiduyun'
  | `plugin:${string}`;

export type PluginProviderField = {
  key: string;
  label: string;
  type: 'text' | 'password' | string;
  required: boolean;
  hint?: string;
};

export type DNSProviderTypeSpec = {
  type: DNSProviderType;
  pluginId?: string;
  name: string;
  description?: string;
  fields: PluginProviderField[];
  capabilities: string[];
};

export type ProviderCredentials = {
  authMode?: 'api_key' | 'token' | string;
  apiToken?: string;
  accessKeyId?: string;
  accessKeySecret?: string;
  tokenId?: string;
  token?: string;
  secretId?: string;
  secretKey?: string;
  pluginFields?: Record<string, string>;
};

export type DNSProvider = {
  id: string;
  name: string;
  provider: DNSProviderType;
  credentialHint: string;
  remark: string;
  domainCount: number;
  isPlugin?: boolean;
  capabilities?: string[];
  createdAt: string;
  updatedAt: string;
};

export type DNSProviderDetail = DNSProvider & {
  credentials: ProviderCredentials;
};

export type RemoteDomainItem = {
  remoteId: string;
  domain: string;
  status: string;
  recordCount: number;
  imported: boolean;
};

export type HostedDomain = {
  id: string;
  providerId: string;
  providerName: string;
  providerType: DNSProviderType;
  domain: string;
  remoteId: string;
  status: string;
  recordCount: number;
  remark: string;
  expiresAt?: string | null;
  expiresAuto?: boolean;
  capabilities?: string[];
  createdAt: string;
  updatedAt: string;
};

export type DNSRecord = {
  id: string;
  host: string;
  type: string;
  line?: string;
  proxied: boolean;
  value: string;
  values?: string[];
  mx: number;
  ttl: number;
  remark: string;
  status: 'enabled' | 'disabled' | string;
  updatedAt: string;
};

export type DNSRecordInput = {
  host: string;
  type: string;
  line?: string;
  proxied?: boolean;
  value: string;
  values?: string[];
  previousValues?: string[];
  mx?: number;
  ttl?: number;
  remark?: string;
  status?: string;
};

export const listDNSProviderTypes = (signal?: AbortSignal) =>
  request<DNSProviderTypeSpec[]>('/api/domains/provider-types', { signal });

export const listDNSProviders = (signal?: AbortSignal) =>
  request<DNSProvider[]>('/api/domains/providers', { signal });

export const getDNSProvider = (id: string, signal?: AbortSignal) =>
  request<DNSProviderDetail>(`/api/domains/providers/${id}`, { signal });

export const listRemoteDomains = (providerId: string, signal?: AbortSignal) =>
  request<RemoteDomainItem[]>(
    `/api/domains/providers/${providerId}/remote-domains`,
    { signal },
  );

export const batchCreateHostedDomains = (data: {
  providerId: string;
  domains: Array<{
    domain: string;
    remoteId?: string;
    status?: string;
    recordCount?: number;
  }>;
}) =>
  request<{ added: number; skipped: number; list: HostedDomain[] }>(
    '/api/domains/batch',
    { method: 'POST', data },
  );

export const syncDomainWhois = (id: string) =>
  request<HostedDomain>(`/api/domains/${id}/whois`, { method: 'POST' });

export const createDNSProvider = (data: {
  name: string;
  provider: DNSProviderType;
  credentials: ProviderCredentials;
  remark?: string;
}) =>
  request<DNSProvider>('/api/domains/providers', {
    method: 'POST',
    data,
  });

export const updateDNSProvider = (
  id: string,
  data: {
    name: string;
    credentials?: ProviderCredentials;
    remark?: string;
  },
) =>
  request<DNSProvider>(`/api/domains/providers/${id}`, {
    method: 'PUT',
    data,
  });

export const deleteDNSProvider = (id: string) =>
  request<void>(`/api/domains/providers/${id}`, {
    method: 'DELETE',
  });

export const testDNSProvider = (id: string) =>
  request<{ ok: boolean }>(`/api/domains/providers/${id}/test`, {
    method: 'POST',
  });

export const testDNSProviderDraft = (data: {
  provider: DNSProviderType;
  credentials: ProviderCredentials;
}) =>
  request<{ ok: boolean }>('/api/domains/providers/test', {
    method: 'POST',
    data,
  });

export const listHostedDomains = (
  params?: { providerId?: string },
  signal?: AbortSignal,
) =>
  request<HostedDomain[]>('/api/domains', {
    params,
    signal,
  });

export const createHostedDomain = (data: {
  providerId: string;
  domain: string;
  remark?: string;
  expiresAt?: string | null;
}) =>
  request<HostedDomain>('/api/domains', {
    method: 'POST',
    data,
  });

export const updateHostedDomain = (
  id: string,
  data: {
    remark?: string;
    expiresAt?: string | null;
  },
) =>
  request<HostedDomain>(`/api/domains/${id}`, {
    method: 'PUT',
    data,
  });

export const deleteHostedDomain = (id: string) =>
  request<void>(`/api/domains/${id}`, {
    method: 'DELETE',
  });

export const listDNSRecords = (domainId: string, signal?: AbortSignal) =>
  request<{
    domain: string;
    providerType: DNSProviderType;
    providerName: string;
    capabilities?: string[];
    records: DNSRecord[];
  }>(`/api/domains/${domainId}/records`, { signal });

export const syncDNSRecords = (domainId: string) =>
  request<{
    domain: string;
    providerType: DNSProviderType;
    providerName: string;
    capabilities?: string[];
    records: DNSRecord[];
  }>(`/api/domains/${domainId}/records/sync`, {
    method: 'POST',
  });

export const createDNSRecord = (domainId: string, data: DNSRecordInput) =>
  request<DNSRecord>(`/api/domains/${domainId}/records`, {
    method: 'POST',
    data,
  });

export const updateDNSRecord = (
  domainId: string,
  recordId: string,
  data: DNSRecordInput,
) =>
  request<DNSRecord>(`/api/domains/${domainId}/records/${recordId}`, {
    method: 'PUT',
    data,
  });

export const deleteDNSRecord = (domainId: string, recordId: string) =>
  request<void>(`/api/domains/${domainId}/records/${recordId}`, {
    method: 'DELETE',
  });

export type DomainExpiryAlertConfig = {
  enabled: boolean;
  days: number;
  channelIds: string[];
};

export const getDomainExpiryAlert = (signal?: AbortSignal) =>
  request<DomainExpiryAlertConfig>('/api/domains/expiry-alert', { signal });

export const saveDomainExpiryAlert = (data: DomainExpiryAlertConfig) =>
  request<DomainExpiryAlertConfig>('/api/domains/expiry-alert', {
    method: 'PUT',
    data,
  });

export const setDNSRecordStatus = (
  domainId: string,
  recordId: string,
  enabled: boolean,
) =>
  request<{ enabled: boolean }>(
    `/api/domains/${domainId}/records/${recordId}/status`,
    {
      method: 'PATCH',
      data: { enabled },
    },
  );
