import { t as translate } from '../i18n';
import { request } from './client';

export type Application = {
  installDir?: string;
  dataDir?: string;
  initialPasswordPath?: string;
  id: string;
  name: string;
  displayName?: string;
  confirmationName?: string;
  category: string;
  description: string;
  installed: boolean;
  composeMissing?: boolean;
  running: boolean | null;
  version: string | null;
  installedVersions?: string[];
  instanceCount: number;
  runningInstances?: number;
  pkgManager: string;
  pkgManagerLabel?: string;
  manageable: boolean;
  installable: boolean;
  uninstallable: boolean;
  usedBySites?: string[];
  reason: string;
  updateable?: boolean;
  updateVersion?: string;
  updateNotice?: string;
};
export type Catalog = {
  list: Application[];
  projectInstanceCounts: Record<string, number>;
  projectRunningCounts: Record<string, number>;
  activeTasks: {
    taskId: string;
    resourceId: string;
    target: string;
    action: string;
    status: string;
  }[];
  activeTask: {
    taskId: string;
    target: string;
    action: string;
    status: string;
  } | null;
};
export async function catalog(signal?: AbortSignal): Promise<Catalog> {
  const result = await request<Catalog>('/api/software/catalog', {
    signal,
    silentError: true,
  });
  return {
    ...result,
    list: result.list.map((app) =>
      app.displayName
        ? { ...app, confirmationName: app.name, name: app.displayName }
        : app,
    ),
  };
}
export const DEFAULT_GITHUB_MIRRORS = [
  'https://gh-proxy.com',
  'https://ghproxy.net',
  'https://ghfast.top',
] as const;
export const GITHUB_PROXY_PATTERN = /^https:\/\/[^\s/?#@]+(?:\/[^\s?#]*)?$/;
export type SourceSelection = {
  source: string;
  mirror?: string;
  extensionMirror?: string;
  githubProxy?: string;
};
export const applicationSources = (id: string) =>
  request<{
    list: { value: string; label: string }[];
    current: SourceSelection;
    container?: boolean;
    mirrors?: string[];
    githubProxy?: boolean;
    githubMirrors?: string[];
    extensionMirrors?: { value: string; label: string }[];
  }>(`/api/software/${id}/sources`, { silentError: true });
export const installApplication = (
  id: string,
  version?: string,
  selection?: SourceSelection,
  instance?: { newInstance: boolean; instanceName?: string },
) =>
  request<{ taskId: string }>('/api/software/install', {
    method: 'POST',
    data: { id, version, ...selection, ...instance },
  });
export const uninstallApplication = (
  id: string,
  confirmName: string,
  environmentId?: string,
) =>
  request<{ taskId: string }>('/api/software/uninstall', {
    method: 'POST',
    data: { id, confirmName, environmentId },
  });
export type RuntimeEnvironment = {
  id: string;
  version: string;
  updateVersion?: string;
  projects: { id: string; name: string }[];
};
export const runtimeEnvironments = (
  id: string,
  signal?: AbortSignal,
  params?: { page: number; page_size: number },
) =>
  request<{ list: RuntimeEnvironment[]; total: number }>(
    `/api/software/${id}/environments`,
    {
      signal,
      params,
      silentError: true,
    },
  );
export function javaMajorVersion(version: string) {
  return /^(?:1\.)?(\d+)/.exec(version)?.[1] ?? version;
}

export function runtimeVersionLabel(runtime: string, version: string) {
  if (runtime === 'tomcat') {
    const major = Number(version.split('.')[0]);
    const java = major < 9 ? 8 : major === 9 ? 17 : 21;
    return `Tomcat ${version} · Java ${java}${major < 9 ? translate('ui.maintenance_discontinued') : ''}`;
  }
  if (runtime !== 'java') return version;
  const legacy = /^([78])u(\d+)/.exec(version);
  const release = legacy
    ? `1.${legacy[1]}.0_${legacy[2]}`
    : version.split('+')[0];
  return `JDK ${javaMajorVersion(version)} · ${release}`;
}

export function runtimeEnvironmentLabel(
  environment: Pick<RuntimeEnvironment, 'id' | 'version'>,
  runtime: string,
) {
  const version = runtimeVersionLabel(runtime, environment.version);
  return environment.id === environment.version
    ? translate('ui.original_environment', version)
    : `${version} · ${environment.id.slice(0, 6)}`;
}
export type DatabaseInstance = {
  id: string;
  name: string;
  version: string;
  updateVersion?: string;
  port: number;
  pendingPort?: number;
  remoteAccess?: boolean;
  pendingRemoteAccess?: boolean;
  running: boolean;
  dataDir: string;
  errorLogPath?: string;
  configPath?: string;
  containerHost: string;
  containerPort: number;
  networkReady: boolean;
};
export const databaseInstances = (
  id: string,
  signal?: AbortSignal,
  params?: { page: number; page_size: number; focus?: string },
) =>
  request<{ list: DatabaseInstance[]; total: number }>(
    `/api/software/${id}/instances`,
    {
      signal,
      params,
      silentError: true,
    },
  );
export const databaseInstance = (
  engine: string,
  instance: string,
  signal?: AbortSignal,
) =>
  request<DatabaseInstance>(`/api/software/${engine}/instances/${instance}`, {
    signal,
    silentError: true,
  });
export const databaseInstanceAction = (
  id: string,
  instance: string,
  action: 'start' | 'stop' | 'restart' | 'remove',
) =>
  request(`/api/software/${id}/instances/${instance}/action`, {
    method: 'POST',
    data: { action },
  });

export const applicationService = (
  id: string,
  action: 'start' | 'stop' | 'restart' | 'reload',
) =>
  request<{ running: boolean }>('/api/software/service', {
    method: 'POST',
    data: { id, action },
  });

export type Release = {
  version: string;
  source: string;
  method: 'compile' | 'binary' | 'docker' | 'package';
  platform?: string;
  unavailableReason?: string;
};
export const applicationVersions = (
  id: string,
  refresh = false,
  selection?: SourceSelection,
  signal?: AbortSignal,
) =>
  request<{ list: Release[]; syncedAt: string; notice: string }>(
    `/api/software/${id}/versions`,
    {
      params: { refresh, ...selection },
      signal,
      silentError: true,
    },
  );
export type ApplicationSettings = {
  path: string;
  content: string;
  revision: string;
  missing?: boolean;
  mirrorCandidates?: string[];
};
export const databaseInstanceSettings = (
  engine: string,
  instance: string,
  signal?: AbortSignal,
) =>
  request<ApplicationSettings>(
    `/api/software/${engine}/instances/${instance}/settings`,
    { signal, silentError: true },
  );
export const saveDatabaseInstanceSettings = (
  engine: string,
  instance: string,
  content: string,
  revision: string,
) =>
  request<ApplicationSettings>(
    `/api/software/${engine}/instances/${instance}/settings`,
    { method: 'PUT', data: { content, revision } },
  );
export const applicationSettings = (id: string, kind?: string) =>
  request<ApplicationSettings>(`/api/software/${id}/settings`, {
    params: { kind },
    silentError: true,
  });
export const saveApplicationSettings = (
  id: string,
  content: string,
  revision: string,
  kind?: string,
) =>
  request(`/api/software/${id}/settings`, {
    method: 'PUT',
    params: { kind },
    data: { content, revision },
  });
export const applicationLogs = (id: string) =>
  request<{
    path: string;
    content: string;
    size: number;
    truncated: boolean;
    clearable: boolean;
  }>(`/api/software/${id}/logs`, {
    silentError: true,
  });

export const updateApplication = (
  id: string,
  version: string,
  selection?: SourceSelection,
  instanceId?: string,
) =>
  request<{ taskId: string }>('/api/software/update', {
    method: 'POST',
    data: { id, version, instanceId, ...selection },
  });
export const checkApplicationUpdates = (category?: string) =>
  request<{ list: { id: string; notice: string }[] }>(
    '/api/software/check-updates',
    { method: 'POST', params: category ? { category } : undefined },
  );

export type ApplicationGuard = {
  enabled: boolean;
  policy: string;
  restartSeconds: number;
};
export const applicationGuard = (id: string) =>
  request<ApplicationGuard>(`/api/software/${id}/guard`, { silentError: true });
export const saveApplicationGuard = (
  id: string,
  enabled: boolean,
  restartSeconds: number,
) =>
  request(`/api/software/${id}/guard`, {
    method: 'PUT',
    data: { enabled, restartSeconds },
  });

const instancePath = (engine: string, id: string) =>
  `/api/software/${engine}/instances/${id}`;

export const saveDatabaseInstancePort = (
  engine: string,
  id: string,
  port: number,
) =>
  request(instancePath(engine, id) + '/port', {
    method: 'PUT',
    data: { port },
  });

export const saveDatabaseInstanceRemoteAccess = (
  engine: string,
  id: string,
  enabled: boolean,
) =>
  request<DatabaseInstance>(instancePath(engine, id) + '/remote-access', {
    method: 'PUT',
    data: { enabled },
  });

export type DatabaseInstanceOptions = {
  revision: string;
  values: Record<string, string>;
};

export const databaseInstanceOptions = (
  engine: string,
  id: string,
  signal?: AbortSignal,
) =>
  request<DatabaseInstanceOptions>(instancePath(engine, id) + '/options', {
    signal,
    silentError: true,
  });

export const saveDatabaseInstanceOptions = (
  engine: string,
  id: string,
  revision: string,
  values: Record<string, string>,
) =>
  request<DatabaseInstanceOptions>(instancePath(engine, id) + '/options', {
    method: 'PUT',
    data: { revision, values },
  });

export const databaseInstanceLog = (
  engine: string,
  id: string,
  signal?: AbortSignal,
) =>
  request<import('./oplog').TextLog>(instancePath(engine, id) + '/log', {
    signal,
    silentError: true,
  });

export const clearMySQLInstanceErrorLog = (id: string) =>
  request(instancePath('mysql', id) + '/log', { method: 'DELETE' });

export type CloudflaredConfig = {
  hasToken: boolean;
  extraArgs: string;
  logPath: string;
  envPath: string;
};

export const getCloudflaredConfig = (signal?: AbortSignal) =>
  request<CloudflaredConfig>('/api/software/cloudflared/config', {
    signal,
    silentError: true,
  });

export const saveCloudflaredConfig = (data: {
  token?: string;
  clearToken?: boolean;
  extraArgs?: string;
  restart?: boolean;
}) =>
  request<CloudflaredConfig>('/api/software/cloudflared/config', {
    method: 'PUT',
    data,
  });

export type TailscaleNetStatus = {
  installed: boolean;
  running: boolean;
  backendState: string;
  hostName?: string;
  tailnetName?: string;
  tailscaleIps?: string[];
  authUrl?: string;
  logPath: string;
};

export const getTailscaleStatus = (signal?: AbortSignal) =>
  request<TailscaleNetStatus>('/api/software/tailscale/status', {
    signal,
    silentError: true,
  });

export const tailscaleUp = (data: {
  authKey?: string;
  loginServer?: string;
  hostname?: string;
  acceptRoutes?: boolean;
  advertiseRoutes?: string;
  advertiseExitNode?: boolean;
}) =>
  request<TailscaleNetStatus>('/api/software/tailscale/up', {
    method: 'POST',
    data,
  });

export const tailscaleDown = () =>
  request<TailscaleNetStatus>('/api/software/tailscale/down', {
    method: 'POST',
  });

export const tailscaleLogout = () =>
  request<TailscaleNetStatus>('/api/software/tailscale/logout', {
    method: 'POST',
  });
