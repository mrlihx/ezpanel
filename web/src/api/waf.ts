import { request } from './client';

export type WAFEngineStatus = {
  openRestyInstalled: boolean;
  openRestyRunning: boolean;
  engineMounted: boolean;
  configVersion: string;
  logPath: string;
};

export type WAFRealIPConfig = {
  enabled: boolean;
  headers: string[];
  trustedProxies: string[];
  trustAllProxies: boolean;
};

export type WAFAttackAlertConfig = {
  enabled: boolean;
  windowSeconds: number;
  threshold: number;
  cooldownSeconds: number;
  channelIds: string[];
  digestEnabled?: boolean;
  digestFrequency?: 'daily' | 'weekly';
  digestChannelIds?: string[];
};

export type WAFStaticProtectConfig = {
  enabled: boolean;
  extensions: string[];
  hotlinkEnabled: boolean;
  allowEmptyReferer: boolean;
  allowedReferers: string[];
  ccWindowSeconds: number;
  ccMaxRequests: number;
};

export type WAFSingleURLCCRule = {
  path: string;
  windowSeconds: number;
  maxRequests: number;
  action: 'block' | 'observe' | 'challenge';
};

export type WAFSingleURLCCConfig = {
  enabled: boolean;
  rules: WAFSingleURLCCRule[];
};

export type WAFURLEnhancedRule = {
  matchType: 'url' | 'regex';
  url: string;
  params: string[];
  verifyMode: 'js' | 'browser' | 'human';
};

export type WAFURLEnhancedConfig = {
  enabled: boolean;
  rules: WAFURLEnhancedRule[];
  paths: string[];
  action: 'challenge' | 'block';
  windowSeconds: number;
  maxRequests: number;
};

export type WAFChallengeWhitelistConfig = {
  enabled: boolean;
  ttlSeconds: number;
  ips: string[];
  paths: string[];
  allowSearchBots: boolean;
};

export type WAFNonBrowserConfig = {
  enabled: boolean;
  action: 'block' | 'challenge' | 'observe';
  blockEmptyUA: boolean;
  blockScriptUA: boolean;
  requireAccept: boolean;
  excludePaths: string[];
};

export type WAFHeaderLimitRule = {
  name: string;
  maxLength: number;
};

export type WAFHTTPFilterConfig = {
  enabled: boolean;
  action: 'block' | 'observe';
  responseStatus: number;
  allowedMethods: string[];
  headerLimits: WAFHeaderLimitRule[];
  decodeBase64: boolean;
  maxContentLength: number;
  maxPostParams: number;
  maxGetParams: number;
  maxURILength: number;
  maxHeaders: number;
  blockEmptyHost: boolean;
  blockIPHost: boolean;
};

export type WAFGeoBlockConfig = {
  enabled: boolean;
  action: 'block' | 'observe';
  excludePaths: string[];
};

export type WAFURLMethodRule = {
  url: string;
  mode: 'block' | 'allow_only';
  methods: string[];
};

export type WAFURLTypeBlockConfig = {
  enabled: boolean;
  action: 'block' | 'observe';
  responseStatus: number;
  rules: WAFURLMethodRule[];
  extensions: string[];
  blockedContentTypes: string[];
};

export type WAFAPIProtectConfig = {
  enabled: boolean;
  paths: string[];
  windowSeconds: number;
  maxRequests: number;
  requireJSON: boolean;
  maxBodyKB: number;
  requiredHeader: string;
  responseStatus: number;
  action: 'block' | 'observe';
};

export type WAFSpiderPoolConfig = {
  enabled: boolean;
  allowSearchBots: boolean;
  blockFakeBots: boolean;
  allowedBots: string[];
  blockedBots: string[];
  responseStatus: number;
  action: 'block' | 'observe';
};

export type WAFVulnDefenseConfig = {
  sqliEnabled: boolean;
  sqliAction: 'block' | 'observe';
  sqliStatus: number;
  sqliHtml: string;
  xssEnabled: boolean;
  xssAction: 'block' | 'observe';
  xssStatus: number;
  xssHtml: string;
  rceEnabled: boolean;
  rceAction: 'block' | 'observe';
  sensitiveEnabled: boolean;
  sensitiveAction: 'block' | 'observe';
  sensitiveResponseMask: boolean;
  uploadEnabled: boolean;
  uploadAction: 'block' | 'observe';
  uploadStatus: number;
  uploadHtml: string;
  uploadBlockedExts: string[];
  customRulesEnabled: boolean;
  scannerEnabled: boolean;
  scannerAction: 'block' | 'observe';
  scannerStatus: number;
  scannerHeaderRegex: string;
  scannerCookieRegex: string;
  scannerArgsRegex: string;
  scannerAutoBan: boolean;
  scannerExtraUAs: string[];
  dirScanEnabled: boolean;
  dirScanAction: 'block' | 'observe';
  dirScanStatus: number;
  dirScanWindow: number;
  dirScanThreshold: number;
  dirScanBanDuration: number;
  loggingEnabled: boolean;
  logObserved: boolean;
  logMaxMatchLen: number;
  checkBody: boolean;
  maxInspectBodyKB: number;
};

export type WAFSensitiveReplaceRule = {
  find: string;
  replace: string;
};

export type WAFSensitiveReplaceConfig = {
  enabled: boolean;
  rules: WAFSensitiveReplaceRule[];
};

export type WAFKeywordBlockConfig = {
  enabled: boolean;
  action: 'block' | 'observe';
  responseStatus: number;
  isRegex: boolean;
  keywords: string[];
  checkBody: boolean;
};

export type WAFGlobalConfig = {
  enabled: boolean;
  mode: 'block' | 'observe';
  ccEnabled: boolean;
  ccWindowSeconds: number;
  ccMaxRequests: number;
  ccBlockSeconds: number;
  ccURLLevel: boolean;
  ccSingleIPEnabled: boolean;
  ccDailyMaxRequests: number;
  ccDailyMaxTrafficMB: number;
  ccVerifyMode: 'off' | 'browser' | 'human' | 'js';
  ccAction: 'block' | 'observe' | 'challenge';
  autoBanEnabled: boolean;
  autoBanWindow: number;
  autoBanThreshold: number;
  autoBanDuration: number;
  syncFirewall: boolean;
  retentionDays: number;
  allowIPs: string[];
  denyIPs: string[];
  allowUAs: string[];
  denyUAs: string[];
  allowPaths: string[];
  denyPaths: string[];
  blockHtml: string;
  disabledRuleGroups: string[];
  realIP: WAFRealIPConfig;
  attackAlert: WAFAttackAlertConfig;
  staticProtect: WAFStaticProtectConfig;
  singleURLCC: WAFSingleURLCCConfig;
  urlEnhanced: WAFURLEnhancedConfig;
  challengeWhitelist: WAFChallengeWhitelistConfig;
  nonBrowser: WAFNonBrowserConfig;
  httpFilter: WAFHTTPFilterConfig;
  geoBlockForeign: WAFGeoBlockConfig;
  geoBlockDomestic: WAFGeoBlockConfig;
  urlTypeBlock: WAFURLTypeBlockConfig;
  apiProtect: WAFAPIProtectConfig;
  spiderPool: WAFSpiderPoolConfig;
  vulnDefense: WAFVulnDefenseConfig;
  sensitiveReplace: WAFSensitiveReplaceConfig;
  urlKeywords: WAFKeywordBlockConfig;
  forbiddenWords: WAFKeywordBlockConfig;
};

export type WAFOverview = {
  enabled: boolean;
  mode: 'block' | 'observe';
  engine: WAFEngineStatus;
  todayBlocked: number;
  todayObserved: number;
  todayRequests: number;
  weekBlocked: number;
  activeBans: number;
  totalSites: number;
  protectedSites: number;
  trend: { ts: number; blocked: number; observed: number }[];
  ruleGroups: { group: string; label: string; count: number }[];
  topSites: { siteId: string; name: string; count: number }[];
  topIPs: { ip: string; location: string; count: number }[];
  realtimeQPS: { ts: number; qps: number }[];
  realtimeTraffic: {
    ts: number;
    inBytesPerSec: number;
    outBytesPerSec: number;
  }[];
  statusSummary: { s2xx: number; s4xx: number; s444: number; s5xx: number };
};

export type WAFBuiltinRule = {
  id: string;
  group: string;
  groupLabel: string;
  name: string;
  description: string;
  target: string;
  pattern: string;
  enabled: boolean;
  action: 'block' | 'observe';
};

export type WAFCustomRule = {
  id: string;
  name: string;
  siteId: string;
  siteIds?: string[];
  hitCount?: number;
  enabled: boolean;
  priority: number;
  action: 'block' | 'observe' | 'allow';
  matchField:
    'uri' | 'query' | 'args' | 'user_agent' | 'method' | 'ip' | 'header';
  matchOperator: 'contains' | 'prefix' | 'exact' | 'regex';
  matchValue: string;
  headerName: string;
  remark: string;
  createdAt?: string;
  updatedAt?: string;
};

export type WAFSitePolicy = {
  siteId: string;
  inheritGlobal: boolean;
  mode: 'off' | 'observe' | 'block';
  ccEnabled: boolean;
  ccWindowSeconds: number;
  ccMaxRequests: number;
  ccAction: 'block' | 'observe' | 'challenge';
  geoBlockForeign: boolean;
  geoBlockDomestic: boolean;
  cdnEnabled: boolean;
  crawlerProtect: boolean;
  allowIPs: string[];
  denyIPs: string[];
  allowPaths: string[];
  denyPaths: string[];
  disabledGroups: string[];
};

export type WAFSiteRow = {
  siteId: string;
  name: string;
  projectType: string;
  domains: string[];
  siteEnabled: boolean;
  todayBlocked: number;
  totalBlocked: number;
  policy: WAFSitePolicy;
};

export type WAFBan = {
  id: number;
  ip: string;
  siteId: string;
  location: string;
  reason: string;
  source: 'auto' | 'cc' | 'manual';
  status?: 'active' | 'unbanned' | 'expired';
  unbannedAt?: number;
  nftSynced: boolean;
  expiresAt: number;
  createdAt: number;
  domain?: string;
  uri?: string;
  method?: string;
  userAgent?: string;
  ruleGroup?: string;
  ruleName?: string;
  matchBytes?: number;
  statusCode?: number;
  eventId?: number;
  duration?: number;
  active?: boolean;
};

export type WAFEvent = {
  id: number;
  occurredAt: number;
  siteId: string;
  domain: string;
  clientIP: string;
  reportedIP?: string;
  unverifiedIP?: boolean;
  location: string;
  method: string;
  uri: string;
  userAgent: string;
  ruleGroup: string;
  ruleId: string;
  ruleName: string;
  action: 'block' | 'observe' | 'challenge';
  matchBytes?: number;
  statusCode: number;
  hitCount?: number;
};

export type WAFExemption = {
  id: string;
  siteId: string;
  ruleId: string;
  uri: string;
  remark: string;
  createdAt: string;
};

export const getWAFOverview = (range: '24h' | '7d' = '24h') =>
  request<WAFOverview>('/api/waf/overview', { params: { range } });

export const getWAFConfig = () =>
  request<{ config: WAFGlobalConfig; engine: WAFEngineStatus }>(
    '/api/waf/config',
  );

export const saveWAFConfig = (data: WAFGlobalConfig) =>
  request<{ config: WAFGlobalConfig; engine: WAFEngineStatus }>(
    '/api/waf/config',
    { method: 'PUT', data },
  );

export const resetWAFConfig = () =>
  request<{ config: WAFGlobalConfig; engine: WAFEngineStatus }>(
    '/api/waf/config/reset',
    { method: 'POST' },
  );

export const exportWAFConfig = () =>
  request<WAFGlobalConfig>('/api/waf/config/export');

export const importWAFConfig = (data: WAFGlobalConfig) =>
  request<{ config: WAFGlobalConfig; engine: WAFEngineStatus }>(
    '/api/waf/config/import',
    { method: 'POST', data },
  );

export type WAFSimulateResult = {
  wafEnabled: boolean;
  mode: string;
  results: {
    name: string;
    category: string;
    payload: string;
    hit: boolean;
    action: string;
    ruleId: string;
    ruleName: string;
    effective: boolean;
  }[];
};

export const simulateWAFAttack = () =>
  request<WAFSimulateResult>('/api/waf/simulate', { method: 'POST' });

export const syncWAFGeoIP = () =>
  request<{ synced: boolean }>('/api/waf/geoip/sync', { method: 'POST' });

export type WAFAlertChannel = {
  id: string;
  name: string;
  kind: string;
  enabled: boolean;
};

export const listWAFAlertChannels = () =>
  request<{ list: WAFAlertChannel[] }>('/api/waf/alert-channels');

export type WAFListKind =
  'allow_ip' | 'deny_ip' | 'allow_ua' | 'deny_ua' | 'allow_url' | 'deny_url';

export const getWAFList = (kind: WAFListKind) =>
  request<{ list: string[]; remarks?: Record<string, string> }>(
    `/api/waf/lists/${kind}`,
  );

export const saveWAFList = (
  kind: WAFListKind,
  list: string[],
  remarks?: Record<string, string>,
) =>
  request<{ list: string[]; remarks?: Record<string, string> }>(
    `/api/waf/lists/${kind}`,
    {
      method: 'PUT',
      data: { list, ...(remarks ? { remarks } : {}) },
    },
  );

export const importWAFList = (
  kind: WAFListKind,
  list: string[],
  mode: 'append' | 'replace' = 'append',
  remarks?: Record<string, string>,
) =>
  request<{ list: string[]; remarks?: Record<string, string> }>(
    `/api/waf/lists/${kind}/import`,
    {
      method: 'POST',
      data: { list, mode, ...(remarks ? { remarks } : {}) },
    },
  );

export const clearWAFList = (kind: WAFListKind) =>
  request<{ list: string[] }>(`/api/waf/lists/${kind}`, { method: 'DELETE' });

export const syncWAFEngine = () =>
  request<WAFEngineStatus>('/api/waf/engine/sync', { method: 'POST' });

export const listWAFRules = () =>
  request<{ builtin: WAFBuiltinRule[]; custom: WAFCustomRule[] }>(
    '/api/waf/rules',
  );

export const createWAFCustomRule = (
  data: Omit<WAFCustomRule, 'id' | 'createdAt' | 'updatedAt'>,
) => request<WAFCustomRule>('/api/waf/rules/custom', { method: 'POST', data });

export const updateWAFCustomRule = (
  id: string,
  data: Omit<WAFCustomRule, 'id' | 'createdAt' | 'updatedAt'>,
) =>
  request<WAFCustomRule>(`/api/waf/rules/custom/${id}`, {
    method: 'PUT',
    data,
  });

export const deleteWAFCustomRule = (id: string) =>
  request(`/api/waf/rules/custom/${id}`, { method: 'DELETE' });

export const listWAFSites = () =>
  request<{ list: WAFSiteRow[] }>('/api/waf/sites');

type WAFTrustedProxy = { header: string; ranges: string[] };

export const getWAFTrustedProxies = () =>
  request<{
    builtins: (WAFTrustedProxy & { provider: string; expiresAt: number })[];
    custom: WAFTrustedProxy;
  }>('/api/waf/trusted-proxies');

export const saveWAFTrustedProxies = (data: WAFTrustedProxy) =>
  request('/api/waf/trusted-proxies', { method: 'PUT', data });

export const updateWAFSitePolicy = (siteId: string, data: WAFSitePolicy) =>
  request<WAFSitePolicy>(`/api/waf/sites/${siteId}`, { method: 'PUT', data });

export const saveWAFSiteCDN = (
  siteId: string,
  data: Pick<WAFRealIPConfig, 'enabled'> &
    Partial<Pick<WAFRealIPConfig, 'headers' | 'trustedProxies'>>,
) =>
  request(`/api/waf/sites/${encodeURIComponent(siteId)}/cdn`, {
    method: 'PUT',
    data,
  });

export const getWAFSiteConfig = (siteId: string) =>
  request<{
    inheritGlobal: boolean;
    config: WAFGlobalConfig;
    engine: WAFEngineStatus;
  }>(`/api/waf/sites/${siteId}/config`);

export const saveWAFSiteConfig = (
  siteId: string,
  payload: { inheritGlobal: boolean; config: WAFGlobalConfig },
) =>
  request<{
    inheritGlobal: boolean;
    config: WAFGlobalConfig;
    engine: WAFEngineStatus;
  }>(`/api/waf/sites/${siteId}/config`, { method: 'PUT', data: payload });

export const listWAFBans = (
  ipOrParams:
    string | { q?: string; ip?: string; includeExpired?: boolean } = '',
) => {
  const params =
    typeof ipOrParams === 'string'
      ? ipOrParams
        ? { q: ipOrParams }
        : undefined
      : {
          ...(ipOrParams.q ? { q: ipOrParams.q } : {}),
          ...(ipOrParams.ip ? { ip: ipOrParams.ip } : {}),
          ...(ipOrParams.includeExpired ? { includeExpired: '1' } : {}),
        };
  return request<{ list: WAFBan[] }>('/api/waf/bans', { params });
};

export const createWAFBan = (data: {
  ip: string;
  siteId?: string;
  reason?: string;
  duration: number;
  syncFirewall?: boolean;
}) => request<WAFBan>('/api/waf/bans', { method: 'POST', data });

export const deleteWAFBan = (id: number) =>
  request(`/api/waf/bans/${id}`, { method: 'DELETE' });

export const syncWAFBanFirewall = (id: number) =>
  request<WAFBan>(`/api/waf/bans/${id}/firewall`, { method: 'POST' });

export const listWAFEvents = (params: {
  page?: number;
  pageSize?: number;
  siteId?: string;
  ip?: string;
  ruleGroup?: string;
  action?: string;
  keyword?: string;
}) =>
  request<{ list: WAFEvent[]; total: number; page: number; pageSize: number }>(
    '/api/waf/events',
    { params },
  );

export const clearWAFEvents = () =>
  request('/api/waf/events', { method: 'DELETE' });

export const listWAFExemptions = () =>
  request<{ list: WAFExemption[] }>('/api/waf/exemptions');

export const deleteWAFExemption = (id: string) =>
  request(`/api/waf/exemptions/${id}`, { method: 'DELETE' });

export type WAFSimulateInput = {
  siteId?: string;
  method: string;
  uri: string;
  query?: string;
  userAgent?: string;
  ip?: string;
  body?: string;
};

export type WAFRuleSimulateResult = {
  matched: boolean;
  action: string;
  ruleGroup: string;
  ruleId: string;
  ruleName: string;
  detail: string;
};

export const simulateWAFRule = (data: WAFSimulateInput) =>
  request<WAFRuleSimulateResult>('/api/waf/simulate', {
    method: 'POST',
    data,
  });

export const testWAFDigest = () =>
  request<{ sent: boolean; title: string; summary: string }>(
    '/api/waf/digest/test',
    { method: 'POST' },
  );
