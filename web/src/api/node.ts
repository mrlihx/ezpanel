import { request } from './client';
import type {
  ManagedNode,
  NodeEnvTag,
  NodeGroup,
  NodeStatus,
  NodeSummarySnapshot,
  NodeTLSMode,
} from '../stores/node';

export const REDIS_PUBLIC_TLS_CAPABILITY = 'node-redis-replication-tls-v1';

export type NodeAgentConfig = {
  enabled: boolean;
  tokenConfigured: boolean;
  tokenPrefix: string;
  createdAt?: string | null;
  lastUsedAt?: string | null;
  allowedIPs: string;
  endpoint: string;
  certFingerprint: string;
  suggestedName: string;
  panelVersion: string;
  token?: string;
  joinString?: string;
};

export type NodeListResponse = {
  masterVersion: string;
  masterTag: string;
  nodes: ManagedNode[];
  groups: NodeGroup[];
};

export type NodeInput = {
  joinString?: string;
  name: string;
  groupId?: string;
  envTag?: NodeEnvTag;
  endpoint: string;
  token?: string;
  tlsMode?: NodeTLSMode;
  certFingerprint?: string;
  remark?: string;
  pinned?: boolean;
  provider?: string;
  region?: string;
  expiresAt?: string | null;
  sortOrder?: number;
};

export type NodeTestResult = {
  reachable: boolean;
  authenticated: boolean;
  status: NodeStatus;
  latencyMs?: number;
  certFingerprint?: string;
  tlsUntrusted?: boolean;
  version?: string;
  os?: string;
  hostname?: string;
  summary?: NodeSummarySnapshot;
  error?: string;
};

export type NodeProbeResult = {
  id: string;
  status: NodeStatus;
  latencyMs: number;
  version: string;
  os: string;
  error?: string;
  lastSeenAt?: string;
  summary?: NodeSummarySnapshot;
};

export type JoinPayload = {
  v: number;
  endpoint: string;
  token: string;
  certFingerprint?: string;
  name?: string;
};

export function parseJoinString(raw: string): JoinPayload | null {
  const trimmed = raw.trim();
  const prefix = 'ezpanel-node://';
  if (!trimmed.startsWith(prefix)) return null;
  const encoded = trimmed.slice(prefix.length).trim();
  if (!encoded) return null;
  try {
    const base64 = encoded.replace(/-/g, '+').replace(/_/g, '/');
    const pad =
      base64.length % 4 === 0 ? '' : '='.repeat(4 - (base64.length % 4));
    const bin = atob(base64 + pad);
    const bytes = Uint8Array.from(bin, (ch) => ch.charCodeAt(0));
    const json = new TextDecoder().decode(bytes);
    const parsed = JSON.parse(json) as Partial<JoinPayload>;
    if (parsed.v !== 1 || !parsed.endpoint || !parsed.token) return null;
    return {
      v: 1,
      endpoint: parsed.endpoint,
      token: parsed.token,
      certFingerprint: parsed.certFingerprint,
      name: parsed.name,
    };
  } catch {
    return null;
  }
}

export const getNodeAgentConfig = (signal?: AbortSignal) =>
  request<NodeAgentConfig>('/api/node-agent/config', { signal });

export const updateNodeAgentConfig = (data: {
  enabled?: boolean;
  allowedIPs?: string;
}) =>
  request<NodeAgentConfig>('/api/node-agent/config', {
    method: 'PUT',
    data,
  });

export const rotateNodeAgentToken = (data?: {
  endpoint?: string;
  name?: string;
  enable?: boolean;
  allowedIPs?: string;
}) =>
  request<NodeAgentConfig>('/api/node-agent/token/rotate', {
    method: 'POST',
    data: data ?? {},
  });

export const listNodes = (signal?: AbortSignal, refresh = false) =>
  request<NodeListResponse>(refresh ? '/api/nodes?refresh=1' : '/api/nodes', {
    signal,
    silentError: true,
  });

export const createNode = (data: NodeInput) =>
  request<ManagedNode>('/api/nodes', { method: 'POST', data });

export const updateNode = (id: string, data: Partial<NodeInput>) =>
  request<ManagedNode>(`/api/nodes/${encodeURIComponent(id)}`, {
    method: 'PUT',
    data,
  });

export const deleteNode = (id: string) =>
  request<null>(`/api/nodes/${encodeURIComponent(id)}`, { method: 'DELETE' });

export const testNodeConnection = (data: {
  nodeId?: string;
  joinString?: string;
  endpoint?: string;
  token?: string;
  tlsMode?: NodeTLSMode;
  certFingerprint?: string;
}) => request<NodeTestResult>('/api/nodes/test', { method: 'POST', data });

export const probeNodes = (nodeIds?: string[], signal?: AbortSignal) =>
  request<NodeProbeResult[]>('/api/nodes/probe', {
    method: 'POST',
    data: nodeIds?.length ? { nodeIds } : {},
    signal,
    silentError: true,
  });

export const createNodeGroup = (data: { name: string; sortOrder?: number }) =>
  request<NodeGroup>('/api/nodes/groups', { method: 'POST', data });

export const updateNodeGroup = (
  id: string,
  data: { name: string; sortOrder?: number },
) =>
  request<NodeGroup>(`/api/nodes/groups/${encodeURIComponent(id)}`, {
    method: 'PUT',
    data,
  });

export const deleteNodeGroup = (id: string) =>
  request<null>(`/api/nodes/groups/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });

export type UserNodeGrant = {
  userId: number;
  username: string;
  enabled: boolean;
  nodeIds: string[];
};

export const listNodeGrants = (signal?: AbortSignal) =>
  request<{ users: UserNodeGrant[] }>('/api/nodes/grants', { signal });

export const saveUserNodeGrants = (userId: number, nodeIds: string[]) =>
  request<{ userId: number; nodeIds: string[] }>(
    `/api/nodes/grants/${userId}`,
    {
      method: 'PUT',
      data: { nodeIds },
    },
  );

export type NodeAlertConfig = {
  enabled: boolean;
  intervalSeconds: number;
  nodeIds: string[];
  channelIds: string[];
  notifyOffline: boolean;
  offlineMinutes: number;
  notifyExpiry: boolean;
  expiryDays: number;
};

export const getNodeAlertConfig = (signal?: AbortSignal) =>
  request<NodeAlertConfig>('/api/nodes/alerts/config', { signal });

export const saveNodeAlertConfig = (data: NodeAlertConfig) =>
  request<NodeAlertConfig>('/api/nodes/alerts/config', {
    method: 'PUT',
    data,
  });

export const triggerNodeAlertCheck = () =>
  request<{ checked: number; alertsSent: number }>('/api/nodes/alerts/check', {
    method: 'POST',
  });

export type MasterAlertChannel = {
  id: string;
  name: string;
  kind: string;
  enabled: boolean;
};

export const listMasterAlertChannels = async (signal?: AbortSignal) => {
  const res = await request<{ list: MasterAlertChannel[] }>(
    '/api/settings/alerts/channels',
    {
      signal,
      headers: { 'X-Panel-Node': 'local' },
    },
  );
  return Array.isArray(res?.list) ? res.list : [];
};

export type BatchExecResult = {
  id: string;
  name: string;
  success: boolean;
  exitCode: number;
  stdout: string;
  stderr: string;
  durationMs: number;
  truncated?: boolean;
  timedOut?: boolean;
  error?: string;
};

export const batchExecNodes = (data: {
  nodeIds: string[];
  command: string;
  timeoutSeconds?: number;
}) =>
  request<{ results: BatchExecResult[] }>('/api/nodes/exec', {
    method: 'POST',
    data,
  });

export type NodeReplicationInstance = {
  nodeId: string;
  nodeName: string;
  engine: 'mysql' | 'redis';
  instanceId: string;
  instanceName: string;
  version: string;
  running: boolean;
  port: number;
  remoteAccess: boolean;
  suggestedHost: string;
  publicHost?: string;
  replicationTlsPort?: number;
  role: 'primary' | 'replica' | 'standalone' | 'unknown';
  databases?: string[];
  passwordConfigured?: boolean;
};

export type NodeReplicationLink = {
  key: string;
  engine: 'mysql' | 'redis';
  replicaNodeId: string;
  replicaNodeName: string;
  replicaInstance: string;
  primaryHost: string;
  primaryPort: number;
  primaryNodeId?: string;
  primaryNodeName?: string;
  channel?: string;
  healthy: boolean;
  running?: boolean;
  linkStatus: string;
  actionable?: boolean;
  ioRunning?: string;
  sqlRunning?: string;
  lagSeconds?: number | null;
  lastIOSeconds?: number;
  lastError?: string;
};

export type NodeReplicationRecovery = {
  key: string;
  taskId: string;
  link: NodeReplicationLink;
};

export const getNodeReplicationOverview = (
  signal?: AbortSignal,
  refresh = false,
) =>
  request<{
    instances: NodeReplicationInstance[];
    links: NodeReplicationLink[];
    recoveries?: NodeReplicationRecovery[];
    issues: {
      nodeName: string;
      engine: string;
      instance?: string;
      message: string;
    }[];
  }>('/api/nodes/replication/overview', {
    signal,
    params: refresh ? { refresh: '1' } : undefined,
    headers: { 'X-Panel-Node': 'local' },
  });

export const recoverNodeReplication = (
  data: Pick<NodeReplicationRecovery, 'key' | 'taskId'>,
) =>
  request<null>('/api/nodes/replication/recover', {
    method: 'POST',
    data,
    headers: { 'X-Panel-Node': 'local' },
  });

export const getRedisReplicationPublicHost = (
  nodeId: string,
  signal?: AbortSignal,
) =>
  request<{ host: string }>('/api/nodes/replication/redis/public-host', {
    signal,
    params: { nodeId },
    headers: { 'X-Panel-Node': 'local' },
    silentError: true,
  });

export const migrateRedisReplicationTLS = (data: {
  nodeId: string;
  instance: string;
  currentHost: string;
  host: string;
  replaceData: boolean;
}) =>
  request<{ taskId: string }>('/api/nodes/replication/redis/migrate-tls', {
    method: 'POST',
    data,
    headers: { 'X-Panel-Node': 'local' },
  });

export const setupNodeReplication = (data: {
  engine: 'mysql' | 'redis';
  name?: string;
  primaryNodeId: string;
  primaryInstance: string;
  primaryHost: string;
  primaryPort: number;
  enableRemoteAccess: boolean;
  autoFirewallWhitelist?: boolean;
  publicTLS?: boolean;
  replaceData?: boolean;
  databases?: string[];
  syncExistingData?: boolean;
  readOnly?: boolean;
  replicas: { nodeId: string; instance: string; host?: string }[];
}) =>
  request<{ taskId: string }>('/api/nodes/replication/setup', {
    method: 'POST',
    data,
    headers: { 'X-Panel-Node': 'local' },
  });

export const runNodeReplicationAction = (data: {
  engine: 'mysql' | 'redis';
  nodeId: string;
  instance: string;
  action: 'start' | 'stop' | 'delete';
  channel?: string;
  primaryNodeId?: string;
  managed?: boolean;
}) =>
  request<{ cleanupSkipped?: boolean } | null>(
    '/api/nodes/replication/action',
    {
      method: 'POST',
      data,
      headers: { 'X-Panel-Node': 'local' },
    },
  );

export const submitNodeFileTransfer = (data: {
  sourceNodeId: string;
  sourcePaths: string[];
  targetNodeIds: string[];
  targetDir: string;
  conflictPolicy: 'overwrite' | 'skip';
  autoExtract: boolean;
}) =>
  request<{ taskId: string }>('/api/nodes/file-transfer', {
    method: 'POST',
    data,
    headers: { 'X-Panel-Node': 'local' },
  });
