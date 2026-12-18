import { t as translate } from '../i18n';
import { request } from './client';
import { websites, type Website } from './website';
import type { Task } from './task';
export type CronType =
  | 'shell'
  | 'backup_site'
  | 'backup_db'
  | 'backup_directory'
  | 'url'
  | 'free_memory'
  | 'restart_project'
  | 'renew_certificate';
export type URLSettings = {
  url?: string;
  urlMethod?: 'GET' | 'POST';
  userAgent?: string;
  urlParams?: { name: string; value: string }[];
};
export type CronInput = URLSettings & {
  name: string;
  type: CronType;
  schedule: string;
  script?: string;
  targetId?: string;
  targetName?: string;
  allSites?: boolean;
  skipDisabledSite?: boolean;
  allDatabases?: boolean;
  keepCount?: number;
  timeoutSec?: number;
  renewBeforeDays?: number;
  directoryPath?: string;
  backupStorageId?: string;
  backupDirectory?: string;
  keepLocal?: boolean;
  excludeRules?: string;
  retryCount?: number;
  alertOnFailure?: boolean;
  alertChannelIds?: string[];
  retentionMode?: 'count' | 'gfs';
  keepDaily?: number;
  keepWeekly?: number;
  keepMonthly?: number;
};
export type Cron = CronInput & {
  id: string;
  scheduleDesc: string;
  timezone: string;
  target: string;
  backupPath: string;
  backupTarget: string;
  enabled: boolean;
  scheduleInvalid?: boolean;
  disabledReason: string;
  lastRunAt: string | null;
  lastStatus: string | null;
  createdAt: string;
};
export type Run = Task & { runId: string };
export const cronTypes = [
  { value: 'shell', label: translate('ui.shell_script') },
  { value: 'backup_site', label: translate('ui.backup_website') },
  { value: 'backup_db', label: translate('ui.backup_database') },
  { value: 'backup_directory', label: translate('ui.backup_directory') },
  { value: 'url', label: translate('ui.access_url') },
  { value: 'free_memory', label: translate('ui.release_memory') },
  { value: 'renew_certificate', label: translate('ui.autorenewal') },
  { value: 'restart_project', label: translate('ui.restart_item') },
];
export const listCrons = (
  page: number,
  size: number,
  keyword: string,
  type?: string,
  status?: string,
) =>
  request<{ list: Cron[]; total: number }>('/api/crons', {
    params: { page, page_size: size, keyword, type, status },
  });
export const getCron = (id: string) => request<Cron>(`/api/crons/${id}`);
export const backupStorages = () =>
  request<{ id: string; name: string }[]>('/api/backups/storages');
export const saveCron = (id: string | undefined, data: CronInput) =>
  request<{ id: string }>(`/api/crons${id ? `/${id}` : ''}`, {
    method: id ? 'PUT' : 'POST',
    data,
  });
export async function cronSites(projects: boolean) {
  const out: Website[] = [];
  let page = 1;
  for (;;) {
    const result = await websites(page++, 100, '');
    out.push(
      ...result.list.filter((site) =>
        projects
          ? site.runtimeConfigured && !!site.runtimeEnvironment
          : site.type === 'static',
      ),
    );
    if ((page - 1) * 100 >= result.total) break;
  }
  return out;
}

export const testCronURL = (data: URLSettings) =>
  request<{
    statusCode: number;
    durationMs: number;
    body?: string;
    truncated?: boolean;
    error?: string;
  }>('/api/crons/test-url', { method: 'POST', data, timeout: 35000 });
