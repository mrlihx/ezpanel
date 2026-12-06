import { t as translate } from '../i18n';
import { request } from './client';

const alerts = '/api/settings/alerts';

export type AlertChannelKind = 'email' | 'webhook' | `plugin:${string}`;

export function alertChannelName(kind: AlertChannelKind) {
  if (kind === 'email') return translate('ui.email_address');
  return kind === 'webhook' ? 'Webhook' : kind.slice(7);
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
  target?: string;
};

export type AlertChannel = Omit<
  AlertChannelInput,
  'password' | 'clearPassword' | 'url' | 'params' | 'headers'
> & {
  id: string;
  hasPassword?: boolean;
  hasURL?: boolean;
  webhookAddress?: string;
  hasParams?: boolean;
  hasHeaders?: boolean;
};

export type AlertRuleKind = 'service' | 'project' | 'certificate' | 'plugin';

export type AlertRuleInput = {
  title: string;
  enabled: boolean;
  kind: AlertRuleKind;
  target: string;
  channelIds: string[];
  intervalSeconds: number;
  maxDaily: number;
  days: number;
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

export function testAlertChannel(id: string) {
  return request<{ success: boolean; error?: string }>(
    `${alerts}/channels/${id}/test`,
    { method: 'POST' },
  );
}

export function alertRules(
  params: {
    page?: number;
    page_size?: number;
    kind?: AlertRuleKind;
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
