import { request } from './client';
import { withNodeQuery } from '../utils/nodeUrl';
export type Container = {
  Id: string;
  Names: string[];
  Labels?: Record<string, string>;
  Image: string;
  ImageID: string;
  State: string;
  Status: string;
  SizeRw?: number;
  Mounts?: {
    Type: string;
    Name?: string;
    Source: string;
    Destination: string;
  }[];
  Created: number;
  Ports: {
    IP?: string;
    PrivatePort: number;
    PublicPort?: number;
    Type: string;
  }[];
  NetworkSettings: { Networks: Record<string, { IPAddress: string }> };
};
export type Image = {
  Id: string;
  RepoTags: string[] | null;
  Size: number;
  Created: number;
  Containers: number;
};
export type Network = {
  Id: string;
  Name: string;
  Driver: string;
  Scope: string;
  Created?: string;
  IPAM: { Config?: { Subnet?: string; Gateway?: string }[] | null };
  Containers?: Record<string, { Name: string; IPv4Address: string }>;
};
export type Volume = {
  Name: string;
  Driver: string;
  Mountpoint: string;
  CreatedAt?: string;
  Labels: Record<string, string> | null;
  Scope?: string;
  Options?: Record<string, string> | null;
  UsageData?: { Size: number; RefCount: number };
};
export type Registry = {
  id: string;
  name: string;
  address: string;
  username: string;
  remark: string;
  hasPassword: boolean;
  builtin: boolean;
};
export type Overview = {
  installed: boolean;
  running: boolean;
  notice?: string;
  info?: {
    Name: string;
    NCPU: number;
    MemTotal: number;
    DockerRootDir: string;
    Driver: string;
    Containers: number;
    ContainersRunning: number;
    ContainersPaused: number;
    ContainersStopped: number;
    Images: number;
    ServerVersion: string;
    OperatingSystem: string;
    Architecture: string;
  };
  version?: { Version: string; ApiVersion: string; MinAPIVersion: string };
  usage?: {
    LayersSize: number;
    Images: Image[];
    Volumes: Volume[];
    Containers: Container[];
  };
};
export const dockerOverview = () =>
  request<Overview>('/api/docker/overview', { silentError: true });
export const containers = () =>
  request<Container[]>('/api/docker/containers', { silentError: true });
export const images = () =>
  request<Image[]>('/api/docker/images', { silentError: true });
export const networks = () =>
  request<Network[]>('/api/docker/networks', { silentError: true });
export const volumes = () =>
  request<{ Volumes: Volume[] | null }>('/api/docker/volumes', {
    silentError: true,
  });
export const registries = () =>
  request<Registry[]>('/api/docker/registries', { silentError: true });

export type ComposeTemplateCategory =
  'database' | 'website' | 'ai' | 'tool' | 'custom';
export type ComposeTemplate = {
  id: string;
  name: string;
  remark: string;
  category: ComposeTemplateCategory;
  envKeys?: string[];
};
export type ComposeTemplateInput = Omit<ComposeTemplate, 'id'> & {
  yaml: string;
};
export type ComposeTemplateFormat = 'json' | 'yaml';
const composeTemplatePath = '/api/docker/compose/templates';
export const composeTemplates = () =>
  request<ComposeTemplate[]>(composeTemplatePath, { silentError: true });
export const composeTemplate = (id: string) =>
  request<ComposeTemplate & { yaml: string; variables: string[] }>(
    `${composeTemplatePath}/${id}`,
  );
export const saveComposeTemplate = (data: ComposeTemplateInput, id?: string) =>
  request<ComposeTemplate>(
    id ? `${composeTemplatePath}/${id}` : composeTemplatePath,
    {
      method: id ? 'PUT' : 'POST',
      data,
    },
  );
export const deleteComposeTemplate = (id: string) =>
  request(`${composeTemplatePath}/${id}`, { method: 'DELETE' });
export const importComposeTemplate = (data: {
  format: ComposeTemplateFormat;
  name: string;
  content: string;
}) =>
  request<ComposeTemplate>(`${composeTemplatePath}/import`, {
    method: 'POST',
    data,
  });
export const exportComposeTemplate = (
  id: string,
  format: ComposeTemplateFormat,
) =>
  request<{ filename: string; content: string }>(
    `${composeTemplatePath}/${id}/export`,
    { params: { format } },
  );
export const saveComposeProjectTemplate = (
  projectName: string,
  data: Pick<ComposeTemplate, 'name' | 'remark' | 'category'>,
) =>
  request<ComposeTemplate>(`${composeTemplatePath}/from-project`, {
    method: 'POST',
    data: { projectName, ...data },
  });

export const searchImages = (term: string) =>
  request<
    {
      name: string;
      description: string;
      star_count: number;
      is_official: boolean;
    }[]
  >('/api/docker/images/search', { params: { term }, silentError: true });
export const pullImage = (image: string, registryId?: string) =>
  request<{ taskId: string }>('/api/docker/images/pull', {
    method: 'POST',
    data: { image, registryId },
  });
export const pushImage = (image: string, registryId?: string) =>
  request<{ taskId: string }>('/api/docker/images/push', {
    method: 'POST',
    data: { image, registryId },
  });

type CPUStats = {
  cpu_usage: { total_usage: number; percpu_usage?: number[] };
  system_cpu_usage?: number;
  online_cpus?: number;
};
export type DockerStats = {
  cpu_stats: CPUStats;
  precpu_stats: CPUStats;
  memory_stats: {
    usage: number;
    limit: number;
    stats?: {
      inactive_file?: number;
      total_inactive_file?: number;
      cache?: number;
      file?: number;
    };
  };
  pids_stats?: { current?: number };
  networks?: Record<string, { rx_bytes: number; tx_bytes: number }>;
  blkio_stats?: {
    io_service_bytes_recursive?: { op: string; value: number }[] | null;
  };
};

type DockerPortBinding = { HostIp: string; HostPort: string };
export type ContainerInspection = {
  Id: string;
  Name: string;
  Image: string;
  Created: string;
  State: {
    Status: string;
    Running: boolean;
    Paused: boolean;
    StartedAt: string;
    FinishedAt: string;
    Error?: string;
  };
  Config: {
    Image: string;
    Cmd?: string[] | null;
    Entrypoint?: string[] | null;
    Env?: string[] | null;
    Labels?: Record<string, string> | null;
  };
  HostConfig: {
    NetworkMode: string;
    PortBindings?: Record<string, DockerPortBinding[] | null> | null;
    PublishAllPorts: boolean;
    RestartPolicy: { Name: string; MaximumRetryCount: number };
    Memory: number;
    NanoCpus: number;
    CpuPeriod?: number;
    CpuQuota?: number;
    VolumesFrom?: string[] | null;
    AutoRemove: boolean;
  };
  Mounts?: {
    Name?: string;
    Type: string;
    Source: string;
    Destination: string;
    RW: boolean;
  }[];
  NetworkSettings: {
    Ports?: Record<string, DockerPortBinding[] | null>;
    Networks: Record<
      string,
      {
        NetworkID: string;
        IPAddress: string;
        GlobalIPv6Address: string;
        Gateway: string;
        IPv6Gateway: string;
        MacAddress: string;
      }
    >;
  };
};

export const inspectContainer = (id: string, signal?: AbortSignal) =>
  request<ContainerInspection>(
    `/api/docker/containers/${encodeURIComponent(id)}`,
    {
      signal,
      silentError: true,
    },
  );

export type DockerAppEnvField = {
  label: string;
  key: string;
  defaultValue: string;
  secret: boolean;
  externalSecret?: boolean;
  autoGenerate?: boolean;
  secretFormat?: 'base64' | 'base64url' | 'hex32' | 'uuid';
  address?: 'public' | 'local' | 'host';
  required?: boolean;
  minLength?: number;
  maxLength?: number;
};

export type DockerAppItem = {
  id: string;
  catalogRevision?: number;
  name: string;
  category: string;
  description: string;
  image: string;
  imageRepository?: string;
  latestImage?: string;
  registryUrl: string;
  defaultPort: number;
  envFields: DockerAppEnvField[];
  databases?: DockerAppDatabase[];
  publicUrlKey?: string;
  unavailable?: string;
  requirements?: string;
  dataDir?: string;
  composeTemplate: string;
  installed: boolean;
  projectName?: string;
  status?: string;
  canRetry?: boolean;
  canConnect?: boolean;
};

export type DockerAppDatabase = 'mysql' | 'postgresql' | 'redis';

export const dockerAppStore = (signal?: AbortSignal) =>
  request<{ list: DockerAppItem[]; catalogReady?: boolean }>(
    '/api/docker/appstore',
    {
      signal,
      silentError: true,
    },
  );

export const dockerAppConfig = (id: string, revision?: number) =>
  request<
    Pick<
      DockerAppItem,
      | 'envFields'
      | 'databases'
      | 'publicUrlKey'
      | 'requirements'
      | 'imageRepository'
      | 'latestImage'
    >
  >(`/api/docker/appstore/apps/${encodeURIComponent(id)}/config`, {
    params: { revision },
  });

export const refreshDockerAppStore = () =>
  request<null>('/api/docker/appstore/refresh', { method: 'POST' });

export type DockerAppStoreSource = {
  url: string;
  publicKey: string;
  defaultUrl: string;
};

export const getDockerAppStoreSource = () =>
  request<DockerAppStoreSource>('/api/docker/appstore/source');

export const saveDockerAppStoreSource = (
  data: Pick<DockerAppStoreSource, 'url' | 'publicKey'>,
) =>
  request<DockerAppStoreSource>('/api/docker/appstore/source', {
    method: 'PUT',
    data,
  });

export const dockerAppAddresses = (appId: string, signal?: AbortSignal) =>
  request<{ addresses: Record<string, string> }>(
    '/api/docker/appstore/addresses',
    {
      params: { appId },
      signal,
      silentError: true,
    },
  );

export const dockerAppDatabaseInstances = (
  appId: string,
  signal?: AbortSignal,
) =>
  request<{
    instances: Partial<
      Record<DockerAppDatabase, { id: string; name: string; version: string }[]>
    >;
    canManageDatabase: boolean;
  }>('/api/docker/appstore/databases', {
    params: { appId },
    signal,
    silentError: true,
  });

export const deployDockerApp = (data: {
  appId: string;
  catalogRevision?: number;
  imageTag?: string;
  projectName: string;
  port: number;
  env: Record<string, string>;
  domain?: string;
  databaseInstances?: Partial<Record<DockerAppDatabase, string>>;
  createDatabase?: boolean;
}) =>
  request<{ taskId: string }>('/api/docker/appstore/deploy', {
    method: 'POST',
    data,
  });

export const retryDockerApp = (appId: string, projectName: string) =>
  request<{ taskId: string }>('/api/docker/appstore/retry', {
    method: 'POST',
    data: { appId, projectName },
  });

export type ComposeUpgradePreviewRow = {
  service: string;
  image?: string;
  current?: string[];
  target?: string;
  action:
    | 'keep'
    | 'start'
    | 'create'
    | 'recreate'
    | 'remove'
    | 'restart'
    | 'scale'
    | 'unknown';
  changes?: {
    kind: 'ports' | 'mounts' | 'replicas';
    before: string[] | null;
    after: string[] | null;
  }[];
  reasons?: ('image' | 'config')[];
};

export const composeUpgradePreview = (project: string, signal?: AbortSignal) =>
  request<{
    supported: boolean;
    list: ComposeUpgradePreviewRow[];
    adminMigration?: { app: string; revision: string };
  }>(
    `/api/docker/compose/projects/${encodeURIComponent(project)}/upgrade-preview`,
    { signal, silentError: true },
  );

export const upgradeComposeProject = (
  project: string,
  data?: { adminPassword: string; adminRevision: string },
) =>
  request<{ taskId: string }>(
    `/api/docker/compose/${encodeURIComponent(project)}/upgrade`,
    { method: 'POST', data },
  );

export type ContainerFileEntry = {
  name: string;
  path: string;
  isDir: boolean;
  isSymlink: boolean;
  linkTarget?: string;
  size: number;
  mode: string;
  permissions: string;
  owner: string;
  group: string;
  modTime: string;
};

export const containerFiles = (
  id: string,
  params: { path: string; page: number; page_size: number; keyword: string },
  signal?: AbortSignal,
) =>
  request<{ path: string; entries: ContainerFileEntry[]; total: number }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files`,
    { params, signal, silentError: true },
  );

export const containerFileContent = (
  id: string,
  path: string,
  signal?: AbortSignal,
) =>
  request<{ path: string; content: string; size: number }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files/content`,
    { params: { path }, signal },
  );

export const saveContainerFileContent = (
  id: string,
  path: string,
  content: string,
) =>
  request<{ path: string; size: number }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files/content`,
    { method: 'PUT', data: { path, content } },
  );

export const mkdirContainerPath = (id: string, path: string) =>
  request<{ path: string }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files/mkdir`,
    { method: 'POST', data: { path } },
  );

export const createContainerFile = (id: string, path: string, content = '') =>
  request<{ path: string; size: number }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files/create`,
    { method: 'POST', data: { path, content } },
  );

export const renameContainerPath = (
  id: string,
  oldPath: string,
  newPath: string,
) =>
  request<{ oldPath: string; newPath: string }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files/rename`,
    { method: 'POST', data: { oldPath, newPath } },
  );

export const deleteContainerPaths = (id: string, paths: string[]) =>
  request<{ deleted: string[] }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files/delete`,
    { method: 'POST', data: { paths } },
  );

export const chmodContainerPath = (id: string, path: string, mode: string) =>
  request<{ path: string; mode: string }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files/chmod`,
    { method: 'POST', data: { path, mode } },
  );

export const uploadContainerFile = (id: string, dir: string, file: File) => {
  const formData = new FormData();
  formData.append('dir', dir);
  formData.append('file', file);
  return request<{ path: string; name: string; size: number }>(
    `/api/docker/containers/${encodeURIComponent(id)}/files/upload`,
    { method: 'POST', data: formData },
  );
};

export const containerFileDownloadUrl = (id: string, path: string) =>
  withNodeQuery(
    `/api/docker/containers/${encodeURIComponent(id)}/files/download?path=${encodeURIComponent(path)}`,
  );
