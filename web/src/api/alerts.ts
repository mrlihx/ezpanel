import { bi, t as translate } from '../i18n';
import { request } from './client';

const alerts = '/api/settings/alerts';

export type AlertChannelKind =
  | 'email'
  | 'webhook'
  | 'telegram'
  | 'wecom'
  | 'dingtalk'
  | 'feishu'
  | 'weixin_clawbot'
  | `plugin:${string}`;

export function alertChannelName(kind: AlertChannelKind) {
  switch (kind) {
    case 'email':
      return translate('ui.email_address');
    case 'webhook':
      return 'Webhook';
    case 'telegram':
      return 'Telegram';
    case 'wecom':
      return bi('企业微信', 'WeCom');
    case 'dingtalk':
      return bi('钉钉', 'DingTalk');
    case 'feishu':
      return bi('飞书', 'Feishu / Lark');
    case 'weixin_clawbot':
      return bi('微信 ClawBot', 'WeChat ClawBot');
    default:
      return kind.startsWith('plugin:') ? kind.slice(7) : kind;
  }
}

export function alertChannelOptionLabel(channel: {
  kind: AlertChannelKind | string;
  name: string;
  enabled?: boolean;
}) {
  const typeLabel = alertChannelName(channel.kind as AlertChannelKind);
  const full = `[${typeLabel}] ${channel.name}`;
  return channel.enabled === false ? translate('ui.disable', full) : full;
}

export type AlertChannelInput = {
  kind: AlertChannelKind;
  name: string;
  enabled: boolean;
  isDefault: boolean;
  smtpHost?: string;
  smtpPort?: number;
  smtpMode?: 'tls' | 'starttls' | 'plain';
  from?: string;
  username?: string;
  recipients?: string[];
  password?: string;
  clearPassword?: boolean;
  url?: string;
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH';
  format?: 'json' | 'form';
  verifyTLS?: boolean;
  params?: string;
  headers?: string;
  botToken?: string;
  chatId?: string;
  apiBase?: string;
  signSecret?: string;
  clearSignSecret?: boolean;
  mentionAll?: boolean;
  mentionMode?: 'none' | 'all' | 'users';
  mentionTargets?: string[];
  msgType?: 'markdown' | 'text';
  contextToken?: string;
  target?: string;
};

export type AlertChannel = Omit<
  AlertChannelInput,
  'password' | 'clearPassword' | 'clearSignSecret' | 'url'
> & {
  id: string;
  hasPassword?: boolean;
  hasURL?: boolean;
  webhookAddress?: string;
  hasParams?: boolean;
  hasHeaders?: boolean;
  hasBotToken?: boolean;
  hasSignSecret?: boolean;
  hasContextToken?: boolean;
};

export type AlertRuleKind =
  | 'service'
  | 'project'
  | 'certificate'
  | 'plugin'
  | 'resource'
  | 'docker'
  | 'port'
  | 'bandwidth'
  | 'ssh_bruteforce';

export type AlertRuleInput = {
  title: string;
  enabled: boolean;
  kind: AlertRuleKind;
  target: string;
  channelIds: string[];
  intervalSeconds: number;
  maxDaily: number;
  days: number;
  threshold?: number;
};

export type AlertRule = AlertRuleInput & {
  id: string;
  targetName: string;
  state: 'pending' | 'normal' | 'triggered' | 'error';
  lastCheckedAt?: string;
};

export type AlertLog = {
  id: string;
  ruleId: string;
  title: string;
  channelName: string;
  kind: AlertChannelKind;
  success: boolean;
  error?: string;
  createdAt: string;
};

export type AlertLogStatus = 'success' | 'failed';

export function alertChannels() {
  return request<{ list: AlertChannel[] }>(`${alerts}/channels`, {
    silentError: true,
  });
}

export function saveAlertChannel(
  id: string | undefined,
  data: AlertChannelInput,
) {
  return request<AlertChannel>(`${alerts}/channels${id ? `/${id}` : ''}`, {
    method: id ? 'PUT' : 'POST',
    data,
  });
}

export function deleteAlertChannel(id: string) {
  return request(`${alerts}/channels/${id}`, { method: 'DELETE' });
}

export function setAlertChannelEnabled(id: string, enabled: boolean) {
  return request<{ id: string; enabled: boolean }>(`${alerts}/channels/${id}`, {
    method: 'PATCH',
    data: { enabled },
  });
}

export function testAlertChannel(id: string) {
  return request<{ success: boolean; error?: string }>(
    `${alerts}/channels/${id}/test`,
    { method: 'POST' },
  );
}

export function fetchClawbotQRCode(data?: {
  apiBase?: string;
  verifyTLS?: boolean;
}) {
  return request<{ qrcode: string; qrcodeImgContent: string }>(
    `${alerts}/clawbot/qrcode`,
    { method: 'POST', data: data ?? {} },
  );
}

export function pollClawbotQRCodeStatus(params: {
  qrcode: string;
  apiBase?: string;
  verifyTLS?: boolean;
}) {
  return request<{
    status: string;
    botToken?: string;
    ilinkBotId?: string;
    ilinkUserId?: string;
    baseUrl?: string;
  }>(`${alerts}/clawbot/qrcode/status`, {
    params: {
      qrcode: params.qrcode,
      apiBase: params.apiBase || '',
      verifyTLS: params.verifyTLS === false ? 'false' : 'true',
    },
    silentError: true,
  });
}

export function syncClawbotSession(data: {
  channelId?: string;
  botToken?: string;
  chatId?: string;
  apiBase?: string;
  verifyTLS?: boolean;
}) {
  return request<{
    userId?: string;
    contextToken?: string;
    syncCursor?: string;
  }>(`${alerts}/clawbot/sync-session`, { method: 'POST', data });
}

export type AlertTemplateKind =
  | 'email'
  | 'webhook'
  | 'telegram'
  | 'wecom'
  | 'dingtalk'
  | 'feishu'
  | 'weixin_clawbot';

export type AlertTemplate = {
  kind: AlertTemplateKind;
  title: string;
  body: string;
  updatedAt?: string;
};

export type AlertTemplatesResponse = Record<
  AlertTemplateKind,
  AlertTemplate
> & {
  defaults: Record<AlertTemplateKind, AlertTemplate>;
};

export function alertTemplates() {
  return request<AlertTemplatesResponse>(`${alerts}/templates`, {
    silentError: true,
  });
}

export function saveAlertTemplate(
  kind: AlertTemplateKind,
  data: { title: string; body: string },
) {
  return request<AlertTemplate>(`${alerts}/templates/${kind}`, {
    method: 'PUT',
    data,
  });
}

export function resetAlertTemplate(kind: AlertTemplateKind) {
  return request<AlertTemplate>(`${alerts}/templates/${kind}/reset`, {
    method: 'POST',
  });
}

export function alertRules(
  params: {
    page?: number;
    page_size?: number;
    kind?: AlertRuleKind;
    excludeKind?: AlertRuleKind;
    state?: string;
    keyword?: string;
    id?: string;
    target?: string;
  },
  signal?: AbortSignal,
) {
  return request<{ list: AlertRule[]; total: number }>(`${alerts}/rules`, {
    params,
    signal,
    silentError: true,
  });
}

export function saveAlertRule(id: string | undefined, data: AlertRuleInput) {
  return request<AlertRule>(`${alerts}/rules${id ? `/${id}` : ''}`, {
    method: id ? 'PUT' : 'POST',
    data,
  });
}

export function setAlertRuleEnabled(id: string, enabled: boolean) {
  return request(`${alerts}/rules/${id}`, {
    method: 'PATCH',
    data: { enabled },
  });
}

export function deleteAlertRule(id: string) {
  return request(`${alerts}/rules/${id}`, { method: 'DELETE' });
}

export function alertTargets(kind: AlertRuleKind) {
  return request<{ list: { id: string; name: string }[] }>(
    `${alerts}/targets`,
    {
      params: { kind },
      silentError: true,
    },
  );
}

export function alertLogs(params: {
  status?: AlertLogStatus;
  keyword?: string;
  ruleId?: string;
  page: number;
  page_size: number;
}) {
  return request<{ list: AlertLog[]; total: number }>(`${alerts}/logs`, {
    params,
    silentError: true,
  });
}

export type UptimeTargetType = 'http' | 'tcp' | 'ping';

export type UptimeTargetInput = {
  name: string;
  type: UptimeTargetType;
  target: string;
  intervalSeconds: number;
  timeoutSeconds: number;
  expectedStatus: number;
  certWarnDays: number;
  enabled: boolean;
  channelIds: string[];
};

export type UptimeTarget = UptimeTargetInput & {
  id: string;
  lastStatus: 'up' | 'down' | 'unknown';
  lastLatencyMs: number;
  lastCertDays: number | null;
  lastError: string;
  lastCheckedAt: string | null;
  createdAt: string;
};

export type UptimeCheck = {
  id: string;
  targetId: string;
  status: 'up' | 'down';
  statusCode: number;
  latencyMs: number;
  certDays: number | null;
  error?: string;
  checkedAt: string;
};

export function uptimeTargets(
  page: number,
  size: number,
  signal?: AbortSignal,
) {
  return request<{ list: UptimeTarget[]; total: number }>(
    '/api/alerts/uptime',
    {
      params: { page, page_size: size },
      signal,
      silentError: true,
    },
  );
}

export function saveUptimeTarget(
  id: string | undefined,
  data: UptimeTargetInput,
) {
  return request<UptimeTarget>(`/api/alerts/uptime${id ? `/${id}` : ''}`, {
    method: id ? 'PUT' : 'POST',
    data,
  });
}

export function deleteUptimeTarget(id: string) {
  return request(`/api/alerts/uptime/${id}`, { method: 'DELETE' });
}

export function checkUptimeTarget(id: string) {
  return request<UptimeCheck>(`/api/alerts/uptime/${id}/check`, {
    method: 'POST',
  });
}

export function uptimeTargetHistory(
  id: string,
  page: number,
  signal?: AbortSignal,
) {
  return request<{ list: UptimeCheck[]; total: number }>(
    `/api/alerts/uptime/${id}/history`,
    {
      params: { page, page_size: 20 },
      signal,
      silentError: true,
    },
  );
}
