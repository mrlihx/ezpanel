import { t as translate } from '../i18n';
import { useQuery } from '@tanstack/react-query';
import { request } from './client';
import { useNodeStore } from '../stores/node';
export type PluginEnv = {
  key: string;
  label: string;
  default: string;
  required: boolean;
  secret: boolean;
  type?:
    | 'text'
    | 'password'
    | 'number'
    | 'boolean'
    | 'select'
    | 'file'
    | 'directory';
  options?: string[];
  optionLabels?: Record<string, string>;
  help?: string;
};
export type PluginSettings = {
  type: 'modal' | 'drawer' | 'none';
  width?: number;
  height?: number;
};
export type Manifest = {
  id: string;
  name: string;
  version: string;
  description: string;
  author: string;
  homepage?: string;
  openMode?: 'embed' | 'new_tab';
  type: 'static' | 'process';
  ui: string;
  uiMode?: 'isolated' | 'legacy';
  menu?: {
    title: string;
    icon: string;
    order: number;
    children?: { title: string; path: string; icon?: string }[];
  };
  settings?: PluginSettings | null;
  permissions: string[];
  execAllow?: string[];
  fsRoots?: string[];
  env?: PluginEnv[];
  sandbox?: {
    cpuPercent: number;
    memoryMiB: number;
    maxProcesses: number;
    network: 'loopback' | 'outbound' | '';
  };
};
export type Plugin = Pick<
  Manifest,
  | 'id'
  | 'name'
  | 'version'
  | 'description'
  | 'author'
  | 'homepage'
  | 'openMode'
  | 'type'
  | 'menu'
  | 'settings'
  | 'uiMode'
> & {
  enabled: boolean;
  runtimeStatus: string;
  runtimeError?: string;
  installedAt: string;
  activeTaskId: string;
  hasCapabilities?: boolean;
  fileAction?: { title: string; multiple: boolean } | null;
  dashboard?: { title: string } | null;
  notificationProvider?: { title: string } | null;
  dnsProvider?: { title: string } | null;
  ssoProvider?: { title: string } | null;
  resourceActions?: Record<string, string> | null;
};
export type Detail = {
  manifest: Manifest;
  accessPreview: PluginAccessPreview;
  disabledPermissions?: string[];
  config: Record<string, { value?: string; isSet?: boolean }>;
  enabled: boolean;
  runtimeStatus: string;
};
export type PluginAccessItem = {
  label: string;
  scope: string;
  risk?: 'high' | 'attention';
};
export type PluginAccessPreview = {
  permissions: (PluginAccessItem & { code: string; enabled?: boolean })[];
  capabilities: { label: string; items: string[] }[];
  runtimeRisks: PluginAccessItem[];
};
export type PluginCredential = { id: string; name: string; updatedAt: string };
export const pluginCredentials = () =>
  request<PluginCredential[]>('/api/plugin-credentials');
export const savePluginCredential = (
  id: string | undefined,
  data: { name: string; value?: string },
) =>
  request<PluginCredential>(
    `/api/plugin-credentials${id ? `/${encodeURIComponent(id)}` : ''}`,
    { method: id ? 'PUT' : 'POST', data },
  );
export const deletePluginCredential = (id: string) =>
  request<null>(`/api/plugin-credentials/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
export type Inspection = {
  uploadId: string;
  expiresAt: string;
  installedVersion?: string;
  signatureVerified: boolean;
  revokedGrants?: string[];
  manifest: Manifest;
  accessPreview: PluginAccessPreview;
  permissionChanges: {
    permissions: string[];
    execAllow: string[];
    fsRoots: string[];
  };
};
export const pluginStatusLabel: Record<string, string> = {
  disabled: translate('ui.not_enabled'),
  starting: translate('ui.starting'),
  waiting: translate('ui.waiting_for_startup'),
  recovering: translate('ui.restoring'),
  blocked: translate('ui.waiting_for_dependency'),
  running: translate('ui.running_2'),
  stopping: translate('ui.stopping'),
  crashed: translate('ui.crashed'),
  failed: translate('ui.failed_to_start'),
};
export function usePluginList(poll = false, refreshOnMount = false) {
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  return useQuery({
    queryKey: ['plugins', activeNodeId],
    queryFn: ({ signal }) =>
      request<Plugin[]>('/api/plugins', { signal, silentError: true }),
    staleTime: Infinity,
    refetchOnMount: refreshOnMount ? 'always' : true,
    refetchOnWindowFocus: poll ? 'always' : false,
    refetchIntervalInBackground: false,
    refetchInterval: (query) => {
      if (!poll || query.state.error) return false;
      if (
        query.state.data?.some(
          (p) =>
            p.activeTaskId ||
            [
              'waiting',
              'recovering',
              'starting',
              'stopping',
              'crashed',
            ].includes(p.runtimeStatus),
        )
      )
        return 3000;
      return false;
    },
  });
}
export const pluginDetail = (id: string) =>
  request<Detail>(`/api/plugins/${encodeURIComponent(id)}`);
export const inspectPlugin = (file: File, signature?: File) => {
  const data = new FormData();
  data.append('file', file);
  if (signature) data.append('signature', signature);
  return request<Inspection>('/api/plugins/inspect', {
    method: 'POST',
    data,
    silentError: true,
  });
};
export const pluginAction = <T = { runtimeStatus: string }>(
  id: string,
  action: string,
  data?: unknown,
) =>
  request<T>(`/api/plugins/${encodeURIComponent(id)}/${action}`, {
    method: 'POST',
    data,
    silentError: true,
  });
export const savePluginPermissions = (
  id: string,
  disabledPermissions: string[],
) =>
  request<{ disabledPermissions: string[] }>(
    `/api/plugins/${encodeURIComponent(id)}/permissions`,
    {
      method: 'PUT',
      data: { disabledPermissions },
      silentError: true,
    },
  );
