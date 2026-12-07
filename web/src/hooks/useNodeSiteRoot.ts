import { useQuery } from '@tanstack/react-query';
import { panelSettings } from '../api/settings';
import { useAuth } from '../stores/auth';
import { LOCAL_NODE_ID, useNodeStore } from '../stores/node';

export function useNodeSiteRoot(): string {
  const user = useAuth((s) => s.user);
  const localSiteRoot = user?.siteRoot || '/www/wwwroot';
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const isLocal = !activeNodeId || activeNodeId === LOCAL_NODE_ID;
  const canReadSettings =
    user?.role === 'admin' ||
    user?.permissions === '*' ||
    Boolean(user?.permissions?.split(',').includes('settings'));
  const settingsQuery = useQuery({
    queryKey: ['panel-settings', user?.id, activeNodeId],
    queryFn: panelSettings,
    enabled: !isLocal && canReadSettings,
    staleTime: 60_000,
  });
  if (isLocal) return localSiteRoot;
  return settingsQuery.data?.siteRoot || localSiteRoot;
}
