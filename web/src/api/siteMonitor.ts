import { request } from './client';

export interface MonitorSummaryCounts {
  pv: number;
  uv: number;
  ips: number;
  requests: number;
  traffic: number;
  spiders: number;
  slow?: number;
  errors?: number;
}

export interface MonitorTrendBucket {
  ts: number;
  label: string;
  pv: number;
  uv: number;
  ips: number;
  traffic: number;
  requests: number;
  pc: number;
  mobile: number;
  getCount: number;
  postCount: number;
  slowCount: number;
  spiderCount: number;
}

export interface MonitorRealtimePoint {
  ts: number;
  qps: number;
  avgMs: number;
  bytesPerSec: number;
  inBytesPerSec?: number;
}

export interface MonitorOverview {
  activeUsers: number;
  summary: MonitorSummaryCounts;
  prevSummary: MonitorSummaryCounts;
  trend: MonitorTrendBucket[];
  trendCompare: MonitorTrendBucket[];
  spiderChart: {
    labels: string[];
    series: Record<string, number[]>;
  };
  realtime: MonitorRealtimePoint[];
  curQPS: number;
  curAvgMs: number;
  curTraffic: number;
  topUris: { uri: string; requests: number; pv: number; uv: number }[];
  topSources: { source: string; requests: number }[];
  topIps: { source: string; requests: number }[];
}

export interface MonitorSiteItem {
  siteId: string;
  name: string;
  domains: string;
  pv: number;
  uv: number;
  ips: number;
  traffic: number;
  realtimeTraffic: number;
  qps: number;
  requests: number;
  slowRequests: number;
  errors: number;
  spiders: number;
  enabled: boolean;
  cdnEnabled: boolean;
  cdnConfigured: boolean;
  slowThresholdMs: number;
}

export interface MonitorSitesResponse {
  total: number;
  summary: MonitorSummaryCounts & { qps: number };
  list: MonitorSiteItem[];
}

export interface MonitorGeoItem {
  name: string;
  requests: number;
  ips: number;
  traffic: number;
}

export interface MonitorRegionResponse {
  provinces: MonitorGeoItem[];
  countries: MonitorGeoItem[];
  isps: MonitorGeoItem[];
  areas: MonitorGeoItem[];
  ips: {
    ip: string;
    traffic: number;
    region: string;
    requests: number;
    ua: string;
  }[];
}

export interface MonitorVisitorItem {
  id: string;
  siteId: string;
  date: string;
  ip: string;
  region: string;
  entryUrl: string;
  lastUrl: string;
  referer: string;
  status: number;
  startedAt: number;
  lastSeenAt: number;
  durationSec: number;
  pageViews: number;
}

export interface MonitorSpiderOverview {
  types: string[];
  todayTotal: number;
  prevTotal: number;
  todayCounts: Record<string, number>;
  prevCounts: Record<string, number>;
  labels: string[];
  series: Record<string, number[]>;
}

export interface MonitorAccessLogItem {
  id: number;
  occurredAt: number;
  siteId: string;
  host: string;
  scheme?: string;
  ip: string;
  peerIP?: string;
  country: string;
  province: string;
  city: string;
  isp: string;
  method: string;
  uri: string;
  status: number;
  bytesOut: number;
  bytesIn: number;
  reqMs: number;
  ua: string;
  referer: string;
  clientType: string;
  spiderType: string;
  isPv: boolean;
  isSlow: boolean;
}

export interface MonitorSpiderRule {
  id: string;
  name: string;
  pattern: string;
  enabled: boolean;
}

export interface MonitorClientsResponse {
  clientTypes: string[];
  total: number;
  totals: Record<string, number>;
  dates: string[];
  series: Record<string, number[]>;
  rows: Record<string, string | number>[];
}

export interface MonitorURISourceResponse {
  uriTotal: number;
  sourceTotal: number;
  uris: {
    uri: string;
    requests: number;
    pv: number;
    uv: number;
    traffic: number;
  }[];
  sources: { source: string; requests: number }[];
}

export interface MonitorCustomURIRule {
  id: string;
  siteId: string;
  name: string;
  uri: string;
  matchType: 'exact' | 'prefix' | 'contains';
  createdAt: number;
}

export type MonitorCustomURIInput = Pick<
  MonitorCustomURIRule,
  'siteId' | 'name' | 'uri' | 'matchType'
>;

export interface MonitorStatusCodesResponse {
  dates: string[];
  totalSeries: number[];
  errorCodes: string[];
  errorSeries: Record<string, number[]>;
  codes: number[];
  rows: Record<string, string | number>[];
}

export interface MonitorErrorLogLine {
  siteName: string;
  time: string;
  category: string;
  file: string;
  content: string;
}

export interface MonitorErrorLogsResponse {
  total: number;
  stats: {
    total: number;
    notFound: number;
    perm: number;
    proxy: number;
    php: number;
    lua: number;
    other: number;
  };
  list: MonitorErrorLogLine[];
}

export interface MonitorSummaryAll {
  today: MonitorSummaryCounts;
  yesterday: MonitorSummaryCounts;
  last7d: MonitorSummaryCounts;
  curQPS: number;
  curAvgMs: number;
  realtime: MonitorRealtimePoint[];
  siteRanks: {
    siteId: string;
    name: string;
    pv: number;
    uv: number;
    ips: number;
    requests: number;
    traffic: number;
    spiders: number;
  }[];
  provinces: { name: string; requests: number; ips: number }[];
  countries: { name: string; requests: number; ips: number }[];
  spiderCounts: Record<string, number>;
  clientCounts: Record<string, number>;
  topIps: {
    ip: string;
    region: string;
    requests: number;
    uv: number;
    traffic: number;
  }[];
  topUris: {
    uri: string;
    siteName: string;
    requests: number;
    pv: number;
    uv: number;
    traffic: number;
  }[];
  topSpiderUris: {
    spider: string;
    siteName: string;
    uri: string;
    count: number;
  }[];
  top50xSites: { siteName: string; count: number }[];
  top40xSites: { siteName: string; count: number }[];
  errorGroups: Record<
    'notFound' | 'perm' | 'proxy' | 'php' | 'lua' | 'other',
    { siteName: string; time: string; message: string }[]
  >;
  latestVisitors: MonitorVisitorItem[];
  topSlowUris: { siteName: string; uri: string; avgMs: number }[];
}

export interface MonitorGlobalSettings {
  excludeRules: {
    excludeUris: string[];
    excludeMethods: string[];
    excludeStatusCodes: number[];
    excludeExtensions: string[];
    excludeUas: string[];
    excludeHosts: string[];
    excludeIps: string[];
  };
  logSettings: {
    accessRetentionDays: number;
    accessMaxSizeGB: number;
    slowRetentionDays: number;
    slowMaxSizeMB: number;
    slowThresholdMs: number;
    sessionRetentionDays: number;
    sessionMaxSizeMB: number;
    errorRetentionDays: number;
    errorMaxSizeMB: number;
  };
}

export const getMonitorSiteOptions = () =>
  request<{ siteId: string; name: string; domains: string }[]>(
    '/api/site-monitor/site-options',
  );

export const getMonitorOverview = (params: {
  siteId?: string;
  range?: string;
  startDate?: string;
  endDate?: string;
  granularity?: 'hour' | 'minute';
  compare?: 'prev' | 'lastweek' | 'none';
}) => request<MonitorOverview>('/api/site-monitor/overview', { params });

export const getMonitorSummaryAll = () =>
  request<MonitorSummaryAll>('/api/site-monitor/summary-all');

export const getMonitorSites = (
  params: {
    range?: string;
    date?: string;
    page: number;
    page_size: number;
    pvOrder?: 'asc' | 'desc';
  },
  signal?: AbortSignal,
) =>
  request<MonitorSitesResponse>('/api/v2/site-monitor/sites', {
    params,
    signal,
  });

export const updateMonitorSite = (
  siteId: string,
  payload: { enabled?: boolean; slowThresholdMs?: number },
) =>
  request(`/api/site-monitor/sites/${siteId}`, {
    method: 'PUT',
    data: payload,
  });

export const repairMonitorCollection = () =>
  request<{ repaired: boolean }>('/api/site-monitor/repair', {
    method: 'POST',
  });

export const getMonitorRegion = (params: {
  siteId?: string;
  range?: string;
  date?: string;
}) => request<MonitorRegionResponse>('/api/site-monitor/region', { params });

export const getMonitorVisitors = (
  params: {
    siteId?: string;
    date?: string;
    entryUrl?: string;
    exitUrl?: string;
    browseUrl?: string;
    ip?: string;
    region?: string;
    referer?: string;
    minViews?: number;
    page?: number;
    page_size?: number;
  },
  signal?: AbortSignal,
) =>
  request<{ total: number; list: MonitorVisitorItem[] }>(
    '/api/v2/site-monitor/visitors',
    { params, signal, silentError: true },
  );

export const getMonitorSpiderOverview = (params: {
  siteId?: string;
  range?: string;
  date?: string;
  by?: 'hour' | 'day';
}) =>
  request<MonitorSpiderOverview>('/api/site-monitor/spiders/overview', {
    params,
  });

export const getMonitorSpiderLogs = (
  params: {
    siteId?: string;
    range?: string;
    startDate?: string;
    endDate?: string;
    spiderTypes?: string;
    keyword?: string;
    page?: number;
    page_size?: number;
  },
  signal?: AbortSignal,
) =>
  request<{ total: number; list: MonitorAccessLogItem[] }>(
    '/api/v2/site-monitor/spiders/logs',
    { params, signal, silentError: true },
  );

export const getMonitorSpiderURLs = (
  params: {
    siteId?: string;
    range?: string;
    startDate?: string;
    endDate?: string;
    spiderTypes?: string;
    page: number;
    page_size: number;
  },
  signal?: AbortSignal,
) =>
  request<{
    total: number;
    list: {
      host: string;
      uri: string;
      scheme?: string;
      spiderType: string;
      count: number;
    }[];
  }>('/api/v2/site-monitor/spiders/urls', { params, signal });

export const getMonitorSpiderConfigs = () =>
  request<MonitorSpiderRule[]>('/api/site-monitor/spiders/config');

export const createMonitorSpiderConfig = (payload: {
  name: string;
  pattern: string;
}) =>
  request<MonitorSpiderRule>('/api/site-monitor/spiders/config', {
    method: 'POST',
    data: payload,
  });

export const updateMonitorSpiderConfig = (
  id: string,
  payload: { enabled?: boolean; name?: string; pattern?: string },
) =>
  request(`/api/site-monitor/spiders/config/${id}`, {
    method: 'PUT',
    data: payload,
  });

export const deleteMonitorSpiderConfig = (id: string) =>
  request(`/api/site-monitor/spiders/config/${id}`, { method: 'DELETE' });

export const getMonitorClients = (params: { siteId?: string; days?: number }) =>
  request<MonitorClientsResponse>('/api/site-monitor/clients', { params });

export const getMonitorURISource = (
  params: {
    siteId?: string;
    range?: string;
    date?: string;
    custom?: string;
    page: number;
    page_size: number;
    section: 'uri' | 'source';
    sort?: string;
    order?: string;
  },
  signal?: AbortSignal,
) =>
  request<MonitorURISourceResponse>('/api/site-monitor/uri-source', {
    params,
    signal,
  });

export const listMonitorCustomURIs = (
  params: {
    siteId?: string;
    range?: string;
    date?: string;
    page: number;
    page_size: number;
  },
  signal?: AbortSignal,
) =>
  request<{
    total: number;
    list: (MonitorCustomURIRule & {
      stats: { requests: number; pv: number; uv: number; traffic: number };
    })[];
  }>('/api/site-monitor/uri-source/custom', { params, signal });

export const saveMonitorCustomURI = (
  id: string | undefined,
  payload: MonitorCustomURIInput,
) =>
  request<MonitorCustomURIRule>(
    id
      ? `/api/site-monitor/uri-source/custom/${encodeURIComponent(id)}`
      : '/api/site-monitor/uri-source/custom',
    {
      method: id ? 'PUT' : 'POST',
      data: payload,
    },
  );

export const deleteMonitorCustomURI = (id: string) =>
  request(`/api/site-monitor/uri-source/custom/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });

export const getMonitorStatusCodes = (params: {
  siteId?: string;
  days?: number;
}) =>
  request<MonitorStatusCodesResponse>('/api/site-monitor/status-codes', {
    params,
  });

export const getMonitorErrorLogs = (
  params: {
    siteId?: string;
    range?: string;
    startDate?: string;
    endDate?: string;
    category?: string;
    keyword?: string;
    page?: number;
    page_size?: number;
  },
  signal?: AbortSignal,
) =>
  request<MonitorErrorLogsResponse>('/api/v2/site-monitor/logs/error', {
    params,
    signal,
  });

type MonitorLogFilters = {
  siteId?: string;
  keyword?: string;
  ip?: string;
};

type MonitorLogQuery = MonitorLogFilters & {
  range?: string;
  startDate?: string;
  endDate?: string;
  page?: number;
  page_size?: number;
};

type MonitorLogBounds = { startAt: number; endAt: number };

export const getMonitorLogs = (
  kind: 'access' | 'slow',
  params: MonitorLogQuery,
  signal?: AbortSignal,
) =>
  request<MonitorLogBounds & { total: number; list: MonitorAccessLogItem[] }>(
    `/api/v2/site-monitor/logs/${kind}`,
    { params, signal },
  );

export const clearMonitorLogs = (
  kind: 'access' | 'slow',
  params: MonitorLogFilters & MonitorLogBounds,
) =>
  request<{ deleted: number }>(`/api/site-monitor/logs/${kind}`, {
    method: 'DELETE',
    params,
  });

export const getMonitorSettings = () =>
  request<MonitorGlobalSettings>('/api/site-monitor/settings');

export const saveMonitorSettings = (payload: MonitorGlobalSettings) =>
  request<MonitorGlobalSettings>('/api/site-monitor/settings', {
    method: 'PUT',
    data: payload,
  });
