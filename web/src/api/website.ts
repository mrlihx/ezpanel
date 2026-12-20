import { request } from './client';
import type { Application, RuntimeEnvironment } from './software';
import { waitForTask } from './task';
import { useMessageBox } from '../stores/messageBox';
export type ProxyRoute = {
  name: string;
  path: string;
  target: string;
  host: string;
  enabled: boolean;
  tlsVerify?: boolean;
  tlsCaPem?: string;
  webSocket?: boolean;
  cacheTTL?: number;
  headers?: {
    direction: 'request' | 'response';
    name: string;
    value: string;
  }[];
  rateLimit?: { requestsPerSecond: number; burst: number };
};
export type ProjectRuntime =
  'nodejs' | 'python' | 'go' | 'java' | 'dotnet' | 'bun';
export type RuntimeLaunch =
  'command' | 'uwsgi' | 'gunicorn' | 'script' | 'file' | 'tomcat';
type TomcatRuntime = Pick<RuntimeEnvironment, 'id' | 'version'>;
export const tomcatRuntimes = (signal?: AbortSignal) =>
  request<{ installed: TomcatRuntime[]; presets: TomcatRuntime[] }>(
    '/api/websites/tomcat-runtimes',
    { signal, silentError: true },
  );
export type SSLBinding = {
  id: string;
  certificateId: string;
  domains: string[];
  coveredDomains: string[];
  sans: string[];
  forceHttps: boolean;
  allowMismatch: boolean;
  expireAt: string;
};
export type Website = {
  backupCount: number;
  dailyTraffic: number | null;
  trafficNotice: string;
  logDirectory?: string;
  id: string;
  name: string;
  domains: string[];
  type: 'static' | 'proxy';
  projectType: 'php' | 'proxy' | ProjectRuntime;
  runtimeVersion?: string;
  runtimeEnvironment?: string;
  runtimeLaunch?: RuntimeLaunch | '';
  runtimeEntry?: string;
  runtimeCommand?: string;
  runtimePort?: number;
  runtimeHostPort?: number;
  runtimeMappedHostPort?: number;
  runtimeExposePort?: boolean;
  runtimeWorkers?: number;
  runtimeThreads?: number;
  runtimeTimeout?: number;
  runtimeConfig?: { path: string; content: string };
  runtimeFile?: string;
  runtimeAutoStart?: boolean;
  runtimePackageManager?: string;
  runtimeScript?: string;
  runtimeEnv?: string;
  runtimeConfigured: boolean;
  runtimeAccessPath?: string;
  runtimeRunning?: boolean;
  root: string;
  proxyRoutes: ProxyRoute[];
  firewallPorts?: number[];
  phpVersion: string;
  remark: string;
  enabled: boolean;
  effectiveRunning: boolean;
  maintenanceEnabled?: boolean;
  sslEnabled: boolean;
  forceHttps: boolean;
  rewriteRule: string;
  legacyPhpFallback?: boolean;
  redirectEnabled: boolean;
  redirectTarget: string;
  redirectCode: number;
  redirectKeepUri: boolean;
  sslExpireAt: string | null;
  sslBindings?: SSLBinding[];
  uncoveredDomains?: string[];
  canDeleteFiles: boolean;
  deleteFilesDisabledReason: string;
  createdAt: string;
  updatedAt: string;
};
export type SiteInput = Pick<
  Website,
  | 'name'
  | 'domains'
  | 'type'
  | 'projectType'
  | 'root'
  | 'proxyRoutes'
  | 'phpVersion'
  | 'remark'
  | 'runtimeVersion'
  | 'runtimeEnvironment'
  | 'runtimeLaunch'
  | 'runtimeEntry'
  | 'runtimeCommand'
  | 'runtimePort'
  | 'runtimeHostPort'
  | 'runtimeExposePort'
  | 'runtimeWorkers'
  | 'runtimeThreads'
  | 'runtimeTimeout'
  | 'runtimeFile'
  | 'runtimeAutoStart'
  | 'runtimePackageManager'
  | 'runtimeScript'
  | 'runtimeEnv'
> & { applyRuntimePort?: boolean };
export const restartRuntime = (id: string) =>
  request<{ taskId: string } | null>(
    `/api/websites/${encodeURIComponent(id)}/runtime-restart`,
    { method: 'POST', silentError: true },
  );
export const projectService = (id: string, signal?: AbortSignal) =>
  request<{
    configuredPort: number;
    target: string;
    pending: boolean;
    container: {
      id: string;
      name: string;
      image: string;
      status: string;
      running: boolean;
      pid: number;
      startedAt: string;
      ports: Record<string, string> | null;
    };
  }>(`/api/websites/${id}/runtime-service`, { signal, silentError: true });
export const runtimeLogs = (id: string) =>
  request<{ content: string; running: boolean; failedAttempt: boolean }>(
    `/api/websites/${id}/runtime-logs`,
    { silentError: true },
  );
export const phpVersions = () =>
  request<{
    list: { version: string; installed: boolean; running: boolean }[];
  }>('/api/websites/php-versions', { silentError: true });
export type Environment = {
  application: Application;
  installed: boolean;
  version: string | null;
  running: boolean | null;
  manageable: boolean;
  activeTaskId: string | null;
};
export const environment = () =>
  request<Environment>('/api/websites/env', { silentError: true });
export const websites = (
  page: number,
  size: number,
  keyword: string,
  signal?: AbortSignal,
  projectType?: Website['projectType'],
) =>
  request<{ list: Website[]; total: number }>('/api/websites', {
    params: { page, page_size: size, keyword, projectType },
    signal,
    silentError: true,
  });
export const website = (id: string) =>
  request<Website>(`/api/websites/${encodeURIComponent(id)}`, {
    silentError: true,
  });
export const saveWebsite = (id: string | undefined, data: SiteInput) =>
  request<Website>(
    id ? `/api/websites/${encodeURIComponent(id)}` : '/api/websites',
    { method: id ? 'PUT' : 'POST', data, silentError: true },
  );
export const toggleWebsite = (id: string, enabled: boolean) =>
  request<Website | { taskId: string }>(
    `/api/websites/${encodeURIComponent(id)}/${enabled ? 'enable' : 'disable'}`,
    { method: 'POST', silentError: true },
  );
export async function changeWebsiteService(
  site: Pick<Website, 'id' | 'enabled' | 'runtimeVersion'>,
  action: 'start' | 'stop' | 'restart',
) {
  const result =
    action === 'restart' ||
    (action === 'start' && site.enabled && site.runtimeVersion)
      ? await restartRuntime(site.id)
      : await toggleWebsite(site.id, action === 'start');
  if (result && 'taskId' in result) {
    useMessageBox.getState().show(result.taskId);
    const task = await waitForTask(result.taskId);
    if (task.status !== 'success') throw new Error(task.errorMsg);
  }
}
export const deleteWebsite = (
  id: string,
  deleteFiles: boolean,
  confirmName: string,
) =>
  request<{ taskId?: string }>(`/api/websites/${encodeURIComponent(id)}`, {
    method: 'DELETE',
    params: { deleteFiles, confirmName },
    silentError: true,
  });
export type CertificateDeployment = {
  siteId: string;
  siteName: string;
  bindingId: string;
  domains: string[];
  issuer: string;
  expireAt?: string;
};
export const certificateDeployments = (
  certificateId: string,
  keyword: string,
  signal?: AbortSignal,
) =>
  request<{ list: CertificateDeployment[] }>(
    '/api/websites/certificate-deployments',
    {
      params: { certificateId, keyword },
      signal,
      silentError: true,
    },
  );

export const saveSSLBinding = (
  id: string,
  data: {
    bindingId?: string;
    certificateId?: string;
    cert?: string;
    key?: string;
    domains?: string[];
    forceHttps?: boolean;
    preserveForceHttps?: boolean;
    allowDomainMismatch?: boolean;
  },
) =>
  request<Website>(`/api/websites/${encodeURIComponent(id)}/ssl/bindings`, {
    method: 'POST',
    data,
    silentError: true,
  });
export const deleteSSLBinding = (id: string, bindingId: string) =>
  request<Website>(
    `/api/websites/${encodeURIComponent(id)}/ssl/bindings/${encodeURIComponent(bindingId)}`,
    { method: 'DELETE', silentError: true },
  );
export type SiteConfiguration = {
  content: string;
  revision: string;
  manual: boolean;
  editable: boolean;
};
export type SiteConfigChange = { revision: string } & (
  { content: string } | { reset: true }
);
export const siteConfig = (id: string, signal?: AbortSignal) =>
  request<SiteConfiguration>(`/api/websites/${encodeURIComponent(id)}/config`, {
    signal,
    silentError: true,
  });
export const saveSiteConfig = (id: string, data: SiteConfigChange) =>
  request<SiteConfiguration>(`/api/websites/${encodeURIComponent(id)}/config`, {
    data,
    method: 'PUT',
    silentError: true,
  });
export const sslBindingCertificate = (
  id: string,
  bindingId: string,
  signal?: AbortSignal,
) =>
  request<{
    certificate: string;
    privateKey: string;
    issuer: string;
    domains: string[];
    expireAt: string;
  }>(
    `/api/websites/${encodeURIComponent(id)}/ssl/bindings/${encodeURIComponent(bindingId)}`,
    { signal, silentError: true },
  );
export const fixWebsitePermissions = (id: string) =>
  request<{ owner: string; mode: string }>(
    `/api/websites/${encodeURIComponent(id)}/fix-permissions`,
    { method: 'POST' },
  );
export const saveRewrite = (id: string, rule: string) =>
  request<Website>(`/api/websites/${encodeURIComponent(id)}/rewrite`, {
    method: 'PUT',
    data: { rule },
    silentError: true,
  });
export const saveRedirect = (
  id: string,
  data: { enabled: boolean; target: string; code: number; keepUri: boolean },
) =>
  request<Website>(`/api/websites/${encodeURIComponent(id)}/redirect`, {
    method: 'PUT',
    data,
    silentError: true,
  });
export const siteLogs = (
  id: string,
  type: 'access' | 'error',
  lines: number,
  keyword?: string,
) =>
  request<{
    path: string;
    content: string;
    truncated: boolean;
  }>(`/api/websites/${encodeURIComponent(id)}/logs`, {
    params: { type, lines, keyword },
    silentError: true,
  });
export const clearSiteLog = (id: string, type: 'access' | 'error') =>
  request(`/api/websites/${encodeURIComponent(id)}/logs`, {
    method: 'DELETE',
    params: { type },
    silentError: true,
  });

export type SiteCDNConfig = {
  enabled: boolean;
  header: string;
};
const siteCDNPath = (id: string) =>
  `/api/websites/${encodeURIComponent(id)}/logs/cdn`;
export const siteCDNConfig = (id: string) =>
  request<{ config: SiteCDNConfig; inherited: boolean }>(siteCDNPath(id), {
    silentError: true,
  });
export const saveSiteCDN = (
  id: string,
  data: Pick<SiteCDNConfig, 'enabled'> & Partial<Pick<SiteCDNConfig, 'header'>>,
) => request(siteCDNPath(id), { method: 'PUT', data, silentError: true });
export const resetSiteCDN = (id: string) =>
  request(siteCDNPath(id), { method: 'DELETE', silentError: true });

export const websiteColumns = () =>
  request<{ columns: string[] }>('/api/websites/columns', {
    silentError: true,
  });
export const saveWebsiteColumns = (columns: string[]) =>
  request<{ columns: string[] }>('/api/websites/columns', {
    method: 'PUT',
    data: { columns },
    silentError: true,
  });

export const projectRegistry = (id: string, signal?: AbortSignal) =>
  request<{ url: string }>(`/api/websites/${id}/runtime-registry`, {
    signal,
    silentError: true,
  });
export const saveProjectRegistry = (id: string, url: string) =>
  request<{ url: string }>(`/api/websites/${id}/runtime-registry`, {
    method: 'PUT',
    data: { url },
  });

export type PythonPackage = {
  name: string;
  version: string;
  requirement?: string;
};
export const pythonPackages = (id: string, signal?: AbortSignal) =>
  request<{ file: string; fileExists: boolean; list: PythonPackage[] }>(
    `/api/websites/${id}/python-packages`,
    { signal, silentError: true },
  );
export const savePythonRequirements = (id: string, file: string) =>
  request<{ file: string }>(`/api/websites/${id}/python-packages`, {
    method: 'PUT',
    data: { file },
  });
export const changePythonPackage = (
  id: string,
  data: { action: 'install' | 'uninstall'; name: string; version?: string },
) =>
  request<{ taskId: string }>(`/api/websites/${id}/python-packages`, {
    method: 'POST',
    data,
  });

export type NodeManifest = {
  exists: boolean;
  packageManager: string;
  scripts: string[];
  dependencies: Record<string, string> | null;
  devDependencies: Record<string, string> | null;
};
export const nodePackages = (id: string, signal?: AbortSignal) =>
  request<NodeManifest>(`/api/websites/${id}/node-packages`, {
    signal,
    silentError: true,
  });
export const changeNodePackage = (
  id: string,
  data: {
    action: 'install' | 'update' | 'uninstall' | 'sync';
    name: string;
    version?: string;
  },
) =>
  request<{ taskId: string }>(`/api/websites/${id}/node-packages`, {
    method: 'POST',
    data,
  });

export type RuntimeProcess = { pid: number; name: string };
export type RuntimeConnection = {
  fd: number;
  family: number;
  type: number;
  localaddr: { ip: string; port: number };
  remoteaddr: { ip: string; port: number };
  status: string;
};
export type RuntimeOpenFile = {
  path: string;
  fd: number;
  position: string;
  flags: string;
  mode: string;
};
export const runtimeLoad = (id: string, pid?: number, signal?: AbortSignal) =>
  request<{
    processes: RuntimeProcess[] | null;
    process:
      | (RuntimeProcess & {
          parent: number;
          user: string;
          status: string[] | null;
          started: number;
          threads: number;
          sockets: number;
          cpu: number;
          rss: number;
          read: number;
          write: number;
          command: string;
        })
      | null;
    connections: RuntimeConnection[] | null;
    connectionError?: string;
    openFiles: RuntimeOpenFile[] | null;
  }>(`/api/websites/${id}/runtime-load`, {
    params: { pid },
    signal,
    silentError: true,
  });

export type DefaultPageKind =
  'index' | '404' | 'not_found' | 'stopped' | 'maintenance';
export type WebsiteAdvancedSettings = {
  pages: Record<DefaultPageKind, string>;
  defaultSiteId: string;
  tlsProtocols: string[];
  sites: {
    id: string;
    name: string;
    enabled: boolean;
    sslEnabled: boolean;
  }[];
};
export const websiteAdvanced = () =>
  request<WebsiteAdvancedSettings>('/api/websites/advanced', {
    silentError: true,
  });
export const saveWebsiteDefaultPage = (
  kind: DefaultPageKind,
  content: string,
  reset = false,
) =>
  request<{ kind: DefaultPageKind; content: string }>(
    `/api/websites/advanced/pages/${kind}`,
    {
      method: 'PUT',
      data: { content, reset },
    },
  );
export const saveWebsiteDefaultSite = (siteId: string) =>
  request<{ defaultSiteId: string }>('/api/websites/advanced/default-site', {
    method: 'PUT',
    data: { siteId },
  });
export const saveWebsiteTLSProtocols = (protocols: string[]) =>
  request<{ tlsProtocols: string[] }>('/api/websites/advanced/tls', {
    method: 'PUT',
    data: { protocols },
  });

export const cloneWebsite = (
  id: string,
  data: { name: string; domains: string[]; root: string },
) =>
  request<Website>(`/api/websites/${encodeURIComponent(id)}/clone`, {
    method: 'POST',
    data,
    silentError: true,
  });

export type SiteSnapshot = {
  id: string;
  createdAt: string;
  size: number;
  note: string;
};

export const siteSnapshots = (id: string, page: number, signal?: AbortSignal) =>
  request<{ list: SiteSnapshot[]; total: number }>(
    `/api/websites/${encodeURIComponent(id)}/snapshots`,
    { params: { page, page_size: 8 }, signal, silentError: true },
  );

export const createSiteSnapshot = (id: string, note: string) =>
  request<SiteSnapshot>(`/api/websites/${encodeURIComponent(id)}/snapshots`, {
    method: 'POST',
    data: { note },
  });

export const restoreSiteSnapshot = (id: string, snapId: string) =>
  request<{ restored: string }>(
    `/api/websites/${encodeURIComponent(id)}/snapshots/${encodeURIComponent(snapId)}/restore`,
    { method: 'POST' },
  );

export type DiagnoseItem = {
  name: string;
  status: 'ok' | 'warn' | 'error';
  detail: string;
};

export type SiteDiagnoseResult = {
  siteId: string;
  siteName: string;
  domain: string;
  checkedAt: string;
  checks: DiagnoseItem[];
};

export const diagnoseWebsite = (id: string) =>
  request<SiteDiagnoseResult>(
    `/api/websites/${encodeURIComponent(id)}/diagnose`,
    { silentError: true },
  );

export type WebsiteExtras = {
  maintenanceEnabled: boolean;
  maintenanceHtml: string;
  maintenanceAllowIPs: string[];
  basicAuthEnabled: boolean;
  basicAuthUser: string;
  hasBasicAuthPassword: boolean;
  gzipEnabled: boolean;
  staticCacheDays: number;
  trafficLimitEnabled: boolean;
  trafficPerServer: number;
  trafficPerIP: number;
  trafficRateKB: number;
  hotlinkEnabled: boolean;
  hotlinkSuffixes: string;
  hotlinkDomains: string[];
  hotlinkReturn: string;
  hotlinkAllowEmpty: boolean;
  runDirectory: string;
  openBasedirEnabled: boolean;
};

export const siteExtras = (id: string) =>
  request<WebsiteExtras>(`/api/websites/${encodeURIComponent(id)}/extras`, {
    silentError: true,
  });

export const saveSiteExtras = (
  id: string,
  data: Pick<
    WebsiteExtras,
    | 'maintenanceEnabled'
    | 'maintenanceHtml'
    | 'maintenanceAllowIPs'
    | 'basicAuthEnabled'
    | 'basicAuthUser'
    | 'gzipEnabled'
    | 'staticCacheDays'
  > & {
    basicAuthPassword?: string;
  },
) =>
  request<WebsiteExtras>(`/api/websites/${encodeURIComponent(id)}/extras`, {
    method: 'PUT',
    data,
    silentError: true,
  });

export const saveSiteTrafficLimit = (
  id: string,
  data: {
    enabled: boolean;
    perServer: number;
    perIP: number;
    rateKB: number;
  },
) =>
  request<WebsiteExtras>(
    `/api/websites/${encodeURIComponent(id)}/traffic-limit`,
    {
      method: 'PUT',
      data,
      silentError: true,
    },
  );

export const saveSiteHotlink = (
  id: string,
  data: {
    enabled: boolean;
    suffixes: string;
    domains: string[];
    return: string;
    allowEmpty: boolean;
  },
) =>
  request<WebsiteExtras>(`/api/websites/${encodeURIComponent(id)}/hotlink`, {
    method: 'PUT',
    data,
    silentError: true,
  });

export const siteSubdirs = (id: string) =>
  request<string[]>(`/api/websites/${encodeURIComponent(id)}/subdirs`, {
    silentError: true,
  });

export const saveSiteRunDirectory = (
  id: string,
  runDirectory: string,
  openBasedirEnabled?: boolean,
) =>
  request<WebsiteExtras>(
    `/api/websites/${encodeURIComponent(id)}/run-directory`,
    {
      method: 'PUT',
      data: { runDirectory, openBasedirEnabled },
      silentError: true,
    },
  );

export const setSiteMaintenance = (id: string, enabled: boolean) =>
  request<WebsiteExtras>(
    `/api/websites/${encodeURIComponent(id)}/maintenance`,
    {
      method: 'PUT',
      data: { enabled },
      silentError: true,
    },
  );
