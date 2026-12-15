import { useEffect } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useAuth } from '../stores/auth';
import { useNodeStore } from '../stores/node';
import { request } from '../api/client';

export type Section =
  | 'domains'
  | 'websites'
  | 'docker'
  | 'dockerImages'
  | 'security'
  | 'securityCertificates'
  | 'waf'
  | 'site-monitor'
  | 'databases'
  | 'mysqlInstance'
  | 'postgresqlInstance'
  | 'mongodbInstance'
  | 'redisInstance'
  | 'apps'
  | 'oplogs'
  | 'oplogSite'
  | 'tools'
  | 'settings'
  | 'alerts'
  | 'ssh'
  | 'dockerSettings'
  | 'terminal'
  | 'dockerCompose'
  | 'nodes';
type Navigation = Partial<Record<Section, string>>;

export function useRememberedTab(
  section: Section,
  explicit: string | null | undefined,
  tabs: readonly string[],
  isDynamicTab?: (tab: string) => boolean,
) {
  const username = useAuth((state) => state.user?.username);
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const client = useQueryClient();
  const queryKey = ['navigation', username, activeNodeId];
  const preferences = useQuery({
    queryKey,
    queryFn: () =>
      request<Navigation>('/api/settings/navigation', { silentError: true }),
    enabled: !!username,
    staleTime: 30_000,
  });
  const saved = preferences.data?.[section];
  const { mutate } = useMutation({
    mutationFn: (tab: string) =>
      request('/api/settings/navigation', {
        method: 'PUT',
        data: { section, tab },
        silentError: true,
      }),
    scope: { id: `navigation:${username}:${section}` },
    onSuccess: (_, tab) =>
      client.setQueryData<Navigation>(queryKey, (old) => ({
        ...old,
        [section]: tab,
      })),
  });
  const includesTab = (tab: string) =>
    tabs.includes(tab) || isDynamicTab?.(tab);
  const requested = explicit && includesTab(explicit) ? explicit : undefined;
  useEffect(() => {
    if (username && requested && requested !== saved && preferences.isFetched)
      mutate(requested);
  }, [username, requested, saved, preferences.isFetched, mutate]);
  return {
    tab: requested ?? (saved && includesTab(saved) ? saved : tabs[0]),
    loading: !requested && preferences.isPending,
  };
}
