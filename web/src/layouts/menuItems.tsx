import { t as translate } from '../i18n';
import { t } from '../i18n';
import type { ReactNode } from 'react';
import {
  Activity,
  Blocks,
  Clock,
  Container,
  Database,
  FileText,
  Folder,
  FolderOpen,
  Globe,
  GlobeLock,
  Layers,
  LayoutDashboard,
  LayoutGrid,
  LogOut,
  Rocket,
  ScrollText,
  Server,
  Settings,
  Shield,
  ShieldAlert,
  TerminalSquare,
  Wrench,
} from 'lucide-react';
import type { MenuGroup } from '../api/settings';

export type SidebarPageItem = {
  key: string;
  label: string;
  icon: ReactNode;
};

export const lockedMenuKeys = new Set(['/', '/apps', '/settings', 'logout']);
export const EXTENSIONS_GROUP_ID = 'extensions';
const defaultExtensionsTitle = '扩展应用';

export function menuGroupTitle(group: Pick<MenuGroup, 'id' | 'title'>): string {
  if (group.id === EXTENSIONS_GROUP_ID) {
    switch (group.title) {
      case '扩展应用':
      case 'Extension application':
      case 'Extensions':
        return t('ui.extensions_2');
    }
  }
  return group.title;
}

export const EXTENSIONS_GROUP_KEY = 'group:extensions';
export const menuGroupKey = (id: string) => `group:${id}`;

export const menuGroupIconOptions: Array<{
  value: string;
  label: string;
  icon: ReactNode;
}> = [
  {
    value: 'folder',
    label: translate('ui.folders'),
    icon: <Folder size={17} strokeWidth={1.85} />,
  },
  {
    value: 'blocks',
    label: translate('ui.extension_module'),
    icon: <Blocks size={17} strokeWidth={1.85} />,
  },
  {
    value: 'layers',
    label: translate('ui.multi_layer_group'),
    icon: <Layers size={17} strokeWidth={1.85} />,
  },
  {
    value: 'server',
    label: translate('ui.servers'),
    icon: <Server size={17} strokeWidth={1.85} />,
  },
  {
    value: 'globe',
    label: translate('ui.network_sites'),
    icon: <Globe size={17} strokeWidth={1.85} />,
  },
  {
    value: 'shield',
    label: translate('ui.safety'),
    icon: <Shield size={17} strokeWidth={1.85} />,
  },
  {
    value: 'wrench',
    label: translate('ui.portability_tool'),
    icon: <Wrench size={17} strokeWidth={1.85} />,
  },
  {
    value: 'database',
    label: translate('ui.databases_2'),
    icon: <Database size={17} strokeWidth={1.85} />,
  },
  {
    value: 'terminal',
    label: translate('ui.terminal_command'),
    icon: <TerminalSquare size={17} strokeWidth={1.85} />,
  },
  {
    value: 'settings',
    label: translate('ui.system_settings'),
    icon: <Settings size={17} strokeWidth={1.85} />,
  },
  {
    value: 'layout-grid',
    label: translate('ui.apply_a_set'),
    icon: <LayoutGrid size={17} strokeWidth={1.85} />,
  },
  {
    value: 'file-text',
    label: translate('ui.document_log'),
    icon: <FileText size={17} strokeWidth={1.85} />,
  },
];

const menuGroupIconMap = new Map(
  menuGroupIconOptions.map((opt) => [opt.value, opt.icon]),
);

export function renderMenuGroupIcon(icon?: string): ReactNode {
  return (
    menuGroupIconMap.get(icon ?? 'folder') ?? menuGroupIconMap.get('folder')
  );
}

export const pages: SidebarPageItem[] = [
  {
    key: '/',
    label: translate('ui.overview_2'),
    icon: <LayoutDashboard size={17} strokeWidth={1.85} />,
  },
  {
    key: '/websites',
    label: translate('ui.websites'),
    icon: <Globe size={17} strokeWidth={1.85} />,
  },
  {
    key: '/databases',
    label: translate('ui.databases_2'),
    icon: <Database size={17} strokeWidth={1.85} />,
  },
  {
    key: '/docker',
    label: 'Docker',
    icon: <Container size={17} strokeWidth={1.85} />,
  },
  {
    key: '/security',
    label: translate('ui.security'),
    icon: <Shield size={17} strokeWidth={1.85} />,
  },
  {
    key: '/waf',
    label: 'WAF',
    icon: <ShieldAlert size={17} strokeWidth={1.85} />,
  },
  {
    key: '/site-monitor',
    label: translate('ui.website_monitoring'),
    icon: <Activity size={17} strokeWidth={1.85} />,
  },
  {
    key: '/domains',
    label: translate('ui.menu_domain_certificates'),
    icon: <GlobeLock size={17} strokeWidth={1.85} />,
  },
  {
    key: '/files',
    label: translate('ui.files'),
    icon: <FolderOpen size={17} strokeWidth={1.85} />,
  },
  {
    key: '/crons',
    label: translate('ui.scheduled_tasks'),
    icon: <Clock size={17} strokeWidth={1.85} />,
  },
  {
    key: '/deploy',
    label: 'CI/CD',
    icon: <Rocket size={17} strokeWidth={1.85} />,
  },
  {
    key: '/terminal',
    label: translate('ui.terminal'),
    icon: <TerminalSquare size={17} strokeWidth={1.85} />,
  },
  {
    key: '/oplogs',
    label: translate('ui.audit_logs'),
    icon: <ScrollText size={17} strokeWidth={1.85} />,
  },
  {
    key: '/apps',
    label: translate('ui.app_store'),
    icon: <LayoutGrid size={17} strokeWidth={1.85} />,
  },
  {
    key: '/tools',
    label: translate('ui.tools'),
    icon: <Wrench size={17} strokeWidth={1.85} />,
  },
  {
    key: '/settings',
    label: translate('ui.settings_2'),
    icon: <Settings size={17} strokeWidth={1.85} />,
  },
];

export const logoutMenuItem: SidebarPageItem = {
  key: 'logout',
  label: translate('ui.sign_out'),
  icon: <LogOut size={17} strokeWidth={1.85} />,
};

export function sortByMenuOrder<T extends { key: string }>(
  items: T[],
  order: string[],
): T[] {
  if (!order.length) return items;
  const index = new Map(order.map((key, idx) => [key, idx]));
  return [...items].sort((a, b) => {
    const ai = index.get(a.key);
    const bi = index.get(b.key);
    if (ai !== undefined && bi !== undefined) return ai - bi;
    if (ai !== undefined) return -1;
    if (bi !== undefined) return 1;
    return 0;
  });
}

export type MenuLayoutNode<T extends { key: string }> =
  | { key: string; type: 'item'; item: T }
  | { key: string; type: 'group'; group: MenuGroup; items: T[] };

export function buildMenuLayout<T extends { key: string }>({
  builtinItems,
  pluginItems,
  menuOrder,
  menuGroups,
  hideEmptyGroups = true,
}: {
  builtinItems: T[];
  pluginItems: T[];
  menuOrder: string[];
  menuGroups: MenuGroup[];
  hideEmptyGroups?: boolean;
}): {
  nodes: MenuLayoutNode<T>[];
  groupByItemKey: Map<string, string>;
} {
  const leafMap = new Map<string, T>();
  for (const item of builtinItems) leafMap.set(item.key, item);
  for (const item of pluginItems) leafMap.set(item.key, item);

  const assignedKeys = new Set<string>();
  const normalizedGroups: MenuGroup[] = [];
  const seenGroupIds = new Set<string>();

  for (const g of menuGroups) {
    if (!g.id || seenGroupIds.has(g.id)) continue;
    seenGroupIds.add(g.id);
    const items: string[] = [];
    for (const k of g.items ?? []) {
      if (leafMap.has(k) && !assignedKeys.has(k)) {
        assignedKeys.add(k);
        items.push(k);
      }
    }
    normalizedGroups.push({
      id: g.id,
      title: g.title,
      icon: g.icon || (g.id === EXTENSIONS_GROUP_ID ? 'blocks' : 'folder'),
      items,
    });
  }

  const orderSet = new Set(menuOrder);
  const unassignedPlugins = pluginItems.filter(
    (p) => !assignedKeys.has(p.key) && !orderSet.has(p.key),
  );
  if (unassignedPlugins.length > 0) {
    const pluginKeys = unassignedPlugins.map((p) => p.key);
    for (const k of pluginKeys) assignedKeys.add(k);
    const existingExt = normalizedGroups.find(
      (g) => g.id === EXTENSIONS_GROUP_ID,
    );
    if (existingExt) {
      existingExt.items.push(...pluginKeys);
    } else {
      normalizedGroups.push({
        id: EXTENSIONS_GROUP_ID,
        title: defaultExtensionsTitle,
        icon: 'blocks',
        items: pluginKeys,
      });
    }
  }

  const visibleGroups = normalizedGroups.filter((g) => {
    if (g.id === EXTENSIONS_GROUP_ID) return g.items.length > 0;
    return hideEmptyGroups ? g.items.length > 0 : true;
  });

  const topLeafNodes: MenuLayoutNode<T>[] = [...builtinItems, ...pluginItems]
    .filter((item) => !assignedKeys.has(item.key))
    .map((item) => ({ key: item.key, type: 'item', item }));

  const groupNodes: MenuLayoutNode<T>[] = visibleGroups.map((group) => ({
    key: menuGroupKey(group.id),
    type: 'group',
    group,
    items: group.items.map((k) => leafMap.get(k)!).filter(Boolean),
  }));

  const extNode = groupNodes.find((n) => n.key === EXTENSIONS_GROUP_KEY);
  const shouldInsertExtAfterApps =
    !!extNode && !orderSet.has(EXTENSIONS_GROUP_KEY);

  const siteMonitorNode = topLeafNodes.find((n) => n.key === '/site-monitor');
  const shouldInsertSiteMonitorAfterWAF =
    !!siteMonitorNode && !orderSet.has('/site-monitor');

  const domainsNode = topLeafNodes.find((n) => n.key === '/domains');
  const shouldInsertDomainsAfterSiteMonitor =
    !!domainsNode && !orderSet.has('/domains');

  const sortableNodes = [
    ...topLeafNodes.filter(
      (n) =>
        !(shouldInsertSiteMonitorAfterWAF && n.key === '/site-monitor') &&
        !(shouldInsertDomainsAfterSiteMonitor && n.key === '/domains'),
    ),
    ...groupNodes.filter(
      (n) => !(shouldInsertExtAfterApps && n.key === EXTENSIONS_GROUP_KEY),
    ),
  ];

  const sortedNodes = sortByMenuOrder(sortableNodes, menuOrder);

  if (shouldInsertExtAfterApps && extNode) {
    const appsIndex = sortedNodes.findIndex((n) => n.key === '/apps');
    if (appsIndex >= 0) {
      sortedNodes.splice(appsIndex + 1, 0, extNode);
    } else {
      sortedNodes.push(extNode);
    }
  }

  if (shouldInsertSiteMonitorAfterWAF && siteMonitorNode) {
    const wafIndex = sortedNodes.findIndex((n) => n.key === '/waf');
    if (wafIndex >= 0) {
      sortedNodes.splice(wafIndex + 1, 0, siteMonitorNode);
    } else {
      sortedNodes.push(siteMonitorNode);
    }
  }

  if (shouldInsertDomainsAfterSiteMonitor && domainsNode) {
    const siteMonitorIndex = sortedNodes.findIndex(
      (n) => n.key === '/site-monitor',
    );
    if (siteMonitorIndex >= 0) {
      sortedNodes.splice(siteMonitorIndex + 1, 0, domainsNode);
    } else {
      sortedNodes.push(domainsNode);
    }
  }

  const groupByItemKey = new Map<string, string>();
  for (const node of sortedNodes) {
    if (node.type === 'group') {
      for (const item of node.items) {
        groupByItemKey.set(item.key, node.key);
      }
    }
  }

  return { nodes: sortedNodes, groupByItemKey };
}
