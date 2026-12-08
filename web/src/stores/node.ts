import { create } from 'zustand';

export const LOCAL_NODE_ID = 'local';
const ACTIVE_NODE_STORAGE_KEY = 'ezpanel:active-node';

export type NodeEnvTag = 'prod' | 'staging' | 'dev' | 'custom' | 'local';
export type NodeTLSMode = 'system' | 'pin' | 'insecure';
export type NodeStatus = 'online' | 'offline' | 'auth_error' | 'unknown';

export type NodeGroup = {
  id: string;
  name: string;
  sortOrder: number;
  createdAt?: string;
  updatedAt?: string;
};

export type NodeSummarySnapshot = {
  panelVersion: string;
  currentTag?: string;
  capabilities: string[];
  hostname: string;
  os: string;
  arch: string;
  uptime: number;
  cpuPercent: number;
  cpuCores?: number;
  memUsed: number;
  memTotal: number;
  memPercent: number;
  diskUsed: number;
  diskTotal: number;
  diskPercent: number;
  load1: number;
  load5: number;
  load15: number;
  netUpBps?: number;
  netDownBps?: number;
  netSent?: number;
  netRecv?: number;
};

export type ManagedNode = {
  id: string;
  name: string;
  groupId: string;
  envTag: NodeEnvTag;
  endpoint: string;
  tlsMode: NodeTLSMode;
  certFingerprint?: string;
  remark?: string;
  pinned?: boolean;
  provider?: string;
  region?: string;
  expiresAt?: string | null;
  sortOrder?: number;
  isLocal?: boolean;
  hasToken?: boolean;
  lastStatus: NodeStatus;
  lastVersion?: string;
  lastOS?: string;
  lastLatencyMs?: number;
  lastError?: string;
  lastSeenAt?: string | null;
  summary?: NodeSummarySnapshot;
  createdAt?: string;
  updatedAt?: string;
};

export type RemoteNodeError = {
  nodeId: string;
  code: number;
  message: string;
};

function readInitialActiveNodeId(): string {
  if (typeof window === 'undefined') return LOCAL_NODE_ID;
  try {
    const url = new URL(window.location.href);
    const paramNode = url.searchParams.get('node')?.trim();
    if (paramNode) {
      window.sessionStorage.setItem(ACTIVE_NODE_STORAGE_KEY, paramNode);
      url.searchParams.delete('node');
      const nextUrl =
        url.pathname + (url.search ? url.search : '') + (url.hash || '');
      window.history.replaceState(window.history.state, '', nextUrl);
      return paramNode;
    }
    return (
      window.sessionStorage.getItem(ACTIVE_NODE_STORAGE_KEY) || LOCAL_NODE_ID
    );
  } catch {
    return LOCAL_NODE_ID;
  }
}

function persistActiveNodeId(id: string) {
  if (typeof window === 'undefined') return;
  try {
    window.sessionStorage.setItem(ACTIVE_NODE_STORAGE_KEY, id);
  } catch {
    // Ignore sessionStorage errors in restricted contexts.
  }
}

type NodeStoreState = {
  activeNodeId: string;
  nodes: ManagedNode[];
  groups: NodeGroup[];
  masterVersion: string;
  masterTag: string;
  remoteError: RemoteNodeError | null;
  setActiveNode: (id: string) => void;
  setCatalog: (payload: {
    nodes: ManagedNode[];
    groups: NodeGroup[];
    masterVersion?: string;
    masterTag?: string;
  }) => void;
  setRemoteError: (error: RemoteNodeError | null) => void;
};

export const useNodeStore = create<NodeStoreState>((set) => ({
  activeNodeId: readInitialActiveNodeId(),
  nodes: [],
  groups: [],
  masterVersion: '',
  masterTag: '',
  remoteError: null,
  setActiveNode: (id) => {
    const nextId = id.trim() || LOCAL_NODE_ID;
    persistActiveNodeId(nextId);
    set({ activeNodeId: nextId, remoteError: null });
  },
  setCatalog: ({ nodes, groups, masterVersion, masterTag }) =>
    set((state) => ({
      nodes,
      groups,
      masterVersion: masterVersion ?? state.masterVersion,
      masterTag: masterTag ?? state.masterTag,
    })),
  setRemoteError: (remoteError) => set({ remoteError }),
}));

export function getActiveNode(): ManagedNode | undefined {
  const { activeNodeId, nodes } = useNodeStore.getState();
  return nodes.find((n) => n.id === activeNodeId);
}

export function getActiveNodeOrigin(): string {
  if (typeof window === 'undefined') return '';
  const { activeNodeId, nodes } = useNodeStore.getState();
  if (!activeNodeId || activeNodeId === LOCAL_NODE_ID) {
    return window.location.origin;
  }
  const active = nodes.find((n) => n.id === activeNodeId);
  if (active?.endpoint) {
    try {
      return new URL(active.endpoint).origin;
    } catch {
      // Fallback to current origin if malformed.
    }
  }
  return window.location.origin;
}
