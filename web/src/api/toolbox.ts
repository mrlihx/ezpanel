import { request } from './client';
import { t } from '../i18n';
import type { OpLog } from './oplog';
export type DNSProvider = {
  id: string;
  name: string;
  primary: string;
  secondary: string;
};
export type DNSResult = DNSProvider & {
  latency: number | null;
  resolveMs: number | null;
  success: number;
  total: number;
  errors: string[];
};
export type MirrorProvider = {
  id: string;
  name: string;
  url: string;
  pip: string;
};
export type MirrorResult = {
  id: string;
  name: string;
  url: string;
  reachable: boolean;
  complete: boolean;
  latency: number | null;
  speed: number | null;
  error: string;
};
export type SavedCommand = { name: string; command: string };
export function commandDisplayName(name: string) {
  return name === '面板一键安装脚本' ? t('ui.ezpanel_installer') : name;
}

export type IPFamilySettings = {
  enabled?: boolean;
  dhcp: boolean;
  addresses: string[];
  gateway: string;
  acceptRA: boolean | null;
};
export type IPSettingsData = {
  supported: boolean;
  editable?: boolean;
  backend?:
    'netplan' | 'networkmanager' | 'systemd-networkd' | 'ifupdown' | 'readonly';
  list?: {
    id: string;
    name: string;
    current: string[];
    readOnly?: boolean;
    ipv4: IPFamilySettings;
    ipv6: IPFamilySettings;
  }[];
  trial?: { deadline: string } | null;
};
export type TimeSyncResult = {
  synchronized: boolean;
  service: string;
  message: string;
};
export type ToolboxData = {
  ip: IPSettingsData;
  disks: { list: DiskDevice[] };
  dns: { servers: string[]; content: string; providers: DNSProvider[] };
  swap: {
    total: number;
    used: number;
    free: number;
    ownMB: number;
    entries: string;
    path: string;
  };
  time: {
    now: string;
    zone: string;
    zones: string[];
    synchronized: boolean;
    service: string;
    serviceActive: boolean;
  };
  ramdisk: { path: string; mounted: boolean; sizeMB: number; memory: number };
  hosts: { content: string; revision: string; path: string };
  mirrors: {
    os: string;
    codename: string;
    supported: boolean;
    files: { path: string; content: string }[];
    pip: string;
    systemSources: string[];
    systemProvider?: string;
    pipIndex: string;
    providers: MirrorProvider[];
  };
  commands: { list: SavedCommand[] };
  audit: {
    list: OpLog[];
    total: number;
    installed: boolean;
    enabled: boolean;
    rules: string;
    content: string;
  };
};
export const toolboxData = <K extends keyof ToolboxData>(
  section: K,
  page = 1,
) =>
  request<ToolboxData[K]>(`/api/toolbox/${section}`, {
    params: { page, page_size: 20 },
    silentError: true,
  });
export const saveToolbox = (section: keyof ToolboxData, data: unknown) =>
  request(`/api/toolbox/${section}`, { method: 'PUT', data });
export const tryIPSettings = (
  data: IPFamilySettings & { interface: string; family: 4 | 6 },
) =>
  request<{ deadline: string }>('/api/toolbox/ip', {
    method: 'PUT',
    data,
  });
export const finishIPSettings = (action: 'confirm' | 'cancel') =>
  request(`/api/toolbox/ip/${action}`, { method: 'POST' });
export const testDNS = (data: { servers?: string[]; recommend?: boolean }) =>
  request<{ list: DNSResult[] }>('/api/toolbox/dns/test', {
    method: 'POST',
    data,
  });
export const testMirrors = (kind: string) =>
  request<{ list: MirrorResult[]; notice: string }>(
    '/api/toolbox/mirrors/test',
    { method: 'POST', data: { kind } },
  );

export type DiskDevice = {
  path: string;
  model: string;
  size: number;
  used?: number | null;
  type: string;
  fstype: string;
  uuid: string;
  mountpoints: string[] | null;
  system: boolean;
  mountable: boolean;
};

export type CleanupDiskInfo = {
  path: string;
  total: number;
  used: number;
  available: number;
  usedPercent: number;
};

export type CleanupItem = {
  id: string;
  group: 'safe' | 'large';
  title: string;
  description: string;
  risk: 'safe' | 'attention' | 'high';
  defaultChecked: boolean;
  sizeBytes: number;
  itemCount: number;
  paths: string[];
  available: boolean;
  warning?: string;
};

export type CleanupSchedule = {
  enabled: boolean;
  weekday: number;
  hour: number;
  minute: number;
  retentionDays: number;
  itemIds: string[];
  lastRunAt?: string;
  lastFreedBytes?: number;
};

export type CleanupScanResult = {
  disk: CleanupDiskInfo;
  totalReclaimable: number;
  safeReclaimable: number;
  items: CleanupItem[];
  schedule: CleanupSchedule;
  scannedAt: string;
};

export type LargeFileItem = {
  path: string;
  dir: string;
  name: string;
  sizeBytes: number;
  modTime: string;
};

export type LargeFilesResult = {
  list: LargeFileItem[];
  truncated: boolean;
  root: string;
  minSizeMB: number;
};

export const scanCleanup = (retentionDays = 7) =>
  request<CleanupScanResult>('/api/toolbox/cleanup/scan', {
    params: { retentionDays },
    silentError: true,
  });

export const runCleanup = (data: {
  itemIds: string[];
  retentionDays: number;
}) =>
  request<{ taskId: string }>('/api/toolbox/cleanup/run', {
    method: 'POST',
    data,
  });

export const scanLargeFiles = (data: {
  root: string;
  minSizeMB: number;
  limit?: number;
}) =>
  request<LargeFilesResult>('/api/toolbox/cleanup/large-files', {
    method: 'POST',
    data,
  });

export const saveCleanupSchedule = (data: CleanupSchedule) =>
  request<CleanupSchedule>('/api/toolbox/cleanup/schedule', {
    method: 'PUT',
    data,
  });

export type SystemdService = {
  name: string;
  description: string;
  loadState: string;
  activeState: string;
  subState: string;
  unitFileState: string;
  enabled: boolean;
  protected?: boolean;
};

export type SystemdServicesResult = {
  supported: boolean;
  list: SystemdService[];
  total?: number;
};

export type SystemdAction =
  'start' | 'stop' | 'restart' | 'reload' | 'enable' | 'disable';

export type SystemdLogsResult = {
  supported: boolean;
  name: string;
  lines: number;
  content: string;
};

export const listSystemdServices = (
  params: {
    q?: string;
    state?: string;
    enabled?: string;
    page: number;
    page_size: number;
  },
  signal?: AbortSignal,
) =>
  request<SystemdServicesResult>('/api/toolbox/systemd/services', {
    params,
    signal,
    silentError: true,
  });

export const runSystemdAction = (name: string, action: SystemdAction) =>
  request<{ name: string; action: SystemdAction; ok: boolean }>(
    `/api/toolbox/systemd/services/${encodeURIComponent(name)}/action`,
    {
      method: 'POST',
      data: { action },
    },
  );

export const getSystemdLogs = (name: string, lines = 200) =>
  request<SystemdLogsResult>(
    `/api/toolbox/systemd/services/${encodeURIComponent(name)}/logs`,
    {
      params: { lines },
    },
  );
