import { request } from './client';

export type SyncthingOptions = {
  deviceName: string;
  listenAddresses: string[];
  maxSendKbps: number;
  maxRecvKbps: number;
  globalAnnounceEnabled: boolean;
  localAnnounceEnabled: boolean;
  relaysEnabled: boolean;
  natEnabled: boolean;
};

export type SyncthingOverview = {
  installed: boolean;
  running: boolean;
  version: string;
  deviceId: string;
  deviceName: string;
  homeDir: string;
  configPath: string;
  logPath: string;
  guiAddress: string;
  activeConnections: number;
  totalConnections: number;
  pendingDevices: number;
  pendingFolders: number;
  totalConflicts: number;
  restartRequired: boolean;
  listenAddresses?: string[];
  options?: SyncthingOptions;
  discoveryEnabled: boolean;
  localDiscoveryReady: boolean;
};

export type SyncthingDevice = {
  deviceId: string;
  name: string;
  addresses: string[];
  compression: 'metadata' | 'always' | 'never';
  introducer: boolean;
  autoAcceptFolders: boolean;
  paused: boolean;
  connected?: boolean;
  remoteAddress?: string;
  clientVersion?: string;
  completion?: number;
  inBytesTotal?: number;
  outBytesTotal?: number;
};

export type SyncthingFolderVersioning = {
  type: '' | 'none' | 'trashcan' | 'simple' | 'staggered';
  params?: Record<string, string>;
};

export type SyncthingFolder = {
  id: string;
  label: string;
  path: string;
  type: 'sendreceive' | 'sendonly' | 'receiveonly';
  paused: boolean;
  rescanIntervalS: number;
  fsWatcherEnabled: boolean;
  fsWatcherDelayS: number;
  ignorePerms: boolean;
  maxConflicts: number;
  devices: { deviceId: string }[];
  versioning: SyncthingFolderVersioning;
  state?: string;
  stateChanged?: string;
  error?: string;
  globalFiles?: number;
  globalBytes?: number;
  localFiles?: number;
  localBytes?: number;
  needFiles?: number;
  needBytes?: number;
  completion?: number;
  conflictCount?: number;
  writePreset?: boolean;
};

export type SyncthingPendingDevice = {
  deviceId: string;
  name: string;
  address: string;
  time: string;
};

export type SyncthingPendingFolder = {
  folderId: string;
  label: string;
  path?: string;
  deviceId: string;
  receiveAt: string;
};

export type SyncthingPending = {
  devices: SyncthingPendingDevice[];
  folders: SyncthingPendingFolder[];
};

export type SyncthingConflict = {
  relativePath: string;
  originalPath: string;
  size: number;
  modTime: string;
};

export type SyncthingIgnores = {
  ignore: string[];
  expanded?: string[];
};

export const SYNCTHING_LOG_URL = '/api/software/syncthing/log?source=file';

export const syncthingOverview = (signal?: AbortSignal) =>
  request<SyncthingOverview>('/api/software/syncthing/overview', { signal });

export const saveSyncthingOptions = (data: SyncthingOptions) =>
  request<{ restarted: boolean }>('/api/software/syncthing/options', {
    method: 'PUT',
    data,
  });

export const syncthingPending = (signal?: AbortSignal) =>
  request<SyncthingPending>('/api/software/syncthing/pending', { signal });

export const dismissSyncthingPendingDevice = (deviceId: string) =>
  request<null>(
    `/api/software/syncthing/pending/devices/${encodeURIComponent(deviceId)}`,
    { method: 'DELETE' },
  );

export const dismissSyncthingPendingFolder = (
  folderId: string,
  deviceId?: string,
) =>
  request<null>(
    `/api/software/syncthing/pending/folders/${encodeURIComponent(folderId)}`,
    {
      method: 'DELETE',
      params: deviceId ? { deviceId } : undefined,
    },
  );

export const syncthingDevices = (signal?: AbortSignal) =>
  request<{ list: SyncthingDevice[] }>('/api/software/syncthing/devices', {
    signal,
  });

export const createSyncthingDevice = (data: SyncthingDevice) =>
  request<null>('/api/software/syncthing/devices', {
    method: 'POST',
    data,
  });

export const updateSyncthingDevice = (
  deviceId: string,
  data: SyncthingDevice,
) =>
  request<null>(
    `/api/software/syncthing/devices/${encodeURIComponent(deviceId)}`,
    {
      method: 'PUT',
      data,
    },
  );

export const deleteSyncthingDevice = (deviceId: string) =>
  request<null>(
    `/api/software/syncthing/devices/${encodeURIComponent(deviceId)}`,
    { method: 'DELETE' },
  );

export const toggleSyncthingDevice = (deviceId: string, paused: boolean) =>
  request<null>(
    `/api/software/syncthing/devices/${encodeURIComponent(deviceId)}/${paused ? 'pause' : 'resume'}`,
    { method: 'POST' },
  );

export const syncthingFolders = (signal?: AbortSignal) =>
  request<{ list: SyncthingFolder[] }>('/api/software/syncthing/folders', {
    signal,
  });

export const createSyncthingFolder = (data: SyncthingFolder) =>
  request<null>('/api/software/syncthing/folders', {
    method: 'POST',
    data,
  });

export const updateSyncthingFolder = (
  folderId: string,
  data: SyncthingFolder,
) =>
  request<null>(
    `/api/software/syncthing/folders/${encodeURIComponent(folderId)}`,
    {
      method: 'PUT',
      data,
    },
  );

export const deleteSyncthingFolder = (folderId: string) =>
  request<null>(
    `/api/software/syncthing/folders/${encodeURIComponent(folderId)}`,
    { method: 'DELETE' },
  );

export const syncthingFolderAction = (
  folderId: string,
  action: 'scan' | 'override' | 'revert' | 'pause' | 'resume',
) =>
  request<null>(
    `/api/software/syncthing/folders/${encodeURIComponent(folderId)}/action`,
    {
      method: 'POST',
      data: { action },
    },
  );

export const syncthingFolderIgnores = (
  folderId: string,
  signal?: AbortSignal,
) =>
  request<SyncthingIgnores>(
    `/api/software/syncthing/folders/${encodeURIComponent(folderId)}/ignores`,
    { signal },
  );

export const saveSyncthingFolderIgnores = (
  folderId: string,
  ignore: string[],
) =>
  request<SyncthingIgnores>(
    `/api/software/syncthing/folders/${encodeURIComponent(folderId)}/ignores`,
    {
      method: 'PUT',
      data: { ignore },
    },
  );

export const syncthingFolderConflicts = (
  folderId: string,
  signal?: AbortSignal,
) =>
  request<{ list: SyncthingConflict[] }>(
    `/api/software/syncthing/folders/${encodeURIComponent(folderId)}/conflicts`,
    { signal },
  );

export const resolveSyncthingConflict = (
  folderId: string,
  relativePath: string,
  action: 'apply' | 'delete',
) =>
  request<null>(
    `/api/software/syncthing/folders/${encodeURIComponent(folderId)}/conflicts/resolve`,
    {
      method: 'POST',
      data: { relativePath, action },
    },
  );
