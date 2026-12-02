import { request } from './client';
export type BackupScope =
  | { kind: 'site'; websiteId: string }
  | { kind: 'database'; serverId?: string; database?: string }
  | { kind: 'mongodb'; connectionId: string; database: string };
export type BackupFile = {
  id: string;
  fileName: string;
  storageType: 'local' | 'remote';
  localCopy?: boolean;
  size: number;
  createdAt: string;
  method: 'manual' | 'automatic';
};
export const listBackups = (scope: BackupScope, page: number, size: number) => {
  const { kind, ...filters } = scope;
  return request<{ list: BackupFile[]; total: number }>(
    `/api/backups/${kind}`,
    { params: { ...filters, page, page_size: size } },
  );
};
export const deleteBackupFiles = (kind: BackupScope['kind'], ids: string[]) =>
  request<{ deletedIds: string[]; failed: { id: string; message: string }[] }>(
    `/api/backups/${kind}/delete`,
    { method: 'POST', data: { ids } },
  );
export const manualBackup = (scope: BackupScope) =>
  scope.kind === 'site'
    ? request<{ taskId: string }>(
        `/api/backups/site/${scope.websiteId}/create`,
        { method: 'POST' },
      )
    : scope.kind === 'mongodb'
      ? request<{ taskId: string }>(
          `/api/db/nosql/mongodb/connections/${scope.connectionId}/batch`,
          {
            method: 'POST',
            data: { action: 'backup', databases: [scope.database] },
          },
        )
      : request<{ taskId: string }>(
          `/api/db/servers/${scope.serverId}/backups`,
          {
            method: 'POST',
            data: { database: scope.database },
          },
        );

export const PANEL_CONFIG_EXPORT_URL = '/api/backup/panel/export';

export type PanelConfigImportResult = {
  version: string;
  overwrite: boolean;
  preview: boolean;
  warnings: string[];
  imported: Record<string, number>;
  skipped: Record<string, number>;
  total: number;
};

export const importPanelConfig = (
  file: File,
  overwrite: boolean,
  preview: boolean,
) => {
  const form = new FormData();
  form.append('file', file);
  form.append('overwrite', String(overwrite));
  return request<PanelConfigImportResult>('/api/backup/panel/import', {
    method: 'POST',
    params: { preview },
    data: form,
  });
};
