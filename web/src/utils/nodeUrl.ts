import type { QueryClient } from '@tanstack/react-query';
import type { NavigateFunction } from 'react-router-dom';
import { useMessageBox } from '../stores/messageBox';
import { LOCAL_NODE_ID, useNodeStore } from '../stores/node';

export const PANEL_NODE_CHANGED_EVENT = 'panel-node-changed';

const LOCAL_ONLY_AUTH_PATHS = [
  '/api/auth/login',
  '/api/auth/logout',
  '/api/auth/branding',
  '/api/auth/me',
  '/api/auth/language',
  '/api/auth/password',
];

export function isLocalOnlyAPIPath(url?: string): boolean {
  if (!url) return false;
  let path = url;
  try {
    if (url.startsWith('http://') || url.startsWith('https://')) {
      path = new URL(url).pathname;
    } else {
      path = url.split('?')[0] ?? url;
    }
  } catch {
    path = url.split('?')[0] ?? url;
  }
  if (
    LOCAL_ONLY_AUTH_PATHS.some(
      (authPath) => path === authPath || path.startsWith(`${authPath}/`),
    )
  ) {
    return true;
  }
  return (
    path === '/api/nodes' ||
    path.startsWith('/api/nodes/') ||
    path.startsWith('/api/node-agent/') ||
    path.startsWith('/share/') ||
    path.startsWith('/plugin-webhooks/')
  );
}

export function withNodeQuery(
  url: string,
  nodeId = useNodeStore.getState().activeNodeId,
): string {
  if (!nodeId || nodeId === LOCAL_NODE_ID) return url;
  if (typeof window === 'undefined') return url;
  try {
    const isAbsolute = url.startsWith('http://') || url.startsWith('https://');
    const parsed = new URL(url, window.location.origin);
    if (!isAbsolute && parsed.origin !== window.location.origin) {
      return url;
    }
    if (isLocalOnlyAPIPath(parsed.pathname)) {
      return url;
    }
    parsed.searchParams.set('_node', nodeId);
    if (isAbsolute) return parsed.href;
    return parsed.pathname + parsed.search + parsed.hash;
  } catch {
    return url;
  }
}

export function withNodeRoute(
  path: string,
  nodeId = useNodeStore.getState().activeNodeId,
): string {
  const id = nodeId.trim() || LOCAL_NODE_ID;
  if (id === LOCAL_NODE_ID) return path;
  if (typeof window === 'undefined') return path;
  try {
    const parsed = new URL(path, window.location.origin);
    if (parsed.origin !== window.location.origin) return path;
    parsed.searchParams.set('node', id);
    return parsed.pathname + parsed.search + parsed.hash;
  } catch {
    return path;
  }
}

export function buildWebSocketURL(
  path: string,
  nodeId = useNodeStore.getState().activeNodeId,
): string {
  const protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${protocol}//${location.host}${withNodeQuery(path, nodeId)}`;
}

export function switchNode(
  nodeId: string,
  options?: {
    targetPath?: string;
    navigate?: NavigateFunction;
    queryClient?: QueryClient;
    currentPath?: string;
  },
) {
  const nextId = nodeId.trim() || LOCAL_NODE_ID;
  useNodeStore.getState().setActiveNode(nextId);
  void options?.queryClient?.cancelQueries();
  options?.queryClient?.clear();
  useMessageBox.getState().close();
  window.dispatchEvent(
    new CustomEvent(PANEL_NODE_CHANGED_EVENT, { detail: { nodeId: nextId } }),
  );
  if (options?.navigate) {
    if (options.targetPath) {
      options.navigate(options.targetPath);
    } else if (options.currentPath?.startsWith('/p/')) {
      options.navigate('/');
    }
  }
}
