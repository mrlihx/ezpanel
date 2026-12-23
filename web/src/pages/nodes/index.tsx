import { useCallback, useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Checkbox,
  Dropdown,
  Empty,
  Flex,
  Input,
  Progress,
  Segmented,
  Skeleton,
  Space,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import {
  Activity,
  ArrowDown,
  ArrowLeft,
  ArrowLeftRight,
  ArrowUp,
  BellRing,
  Database,
  Edit3,
  ExternalLink,
  FolderOpen,
  LayoutGrid,
  List as ListIcon,
  Moon,
  MoreHorizontal,
  Plus,
  RefreshCw,
  Search,
  Server,
  Star,
  Sun,
  Terminal,
  TerminalSquare,
  Trash2,
  UploadCloud,
  Wifi,
} from 'lucide-react';
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom';
import copy from 'copy-to-clipboard';
import { bi, t as translate } from '../../i18n';
import { request } from '../../api/client';
import {
  deleteNode,
  listNodes,
  testNodeConnection,
  updateNode,
} from '../../api/node';
import { panelStatus } from '../../api/sysinfo';
import { useAuth, useIsAdmin } from '../../stores/auth';
import {
  LOCAL_NODE_ID,
  useNodeStore,
  type ManagedNode,
  type NodeStatus,
} from '../../stores/node';
import { useTheme } from '../../stores/theme';
import { formatSize } from '../../utils/format';
import { switchNode } from '../../utils/nodeUrl';
import {
  nodeEnvLabel,
  nodeEnvTagColor,
  nodeStatusBadge,
} from '../../components/NodeQuickSwitchModal';
import NodeFormModal from './NodeFormModal';
import NodeGroupsModal from './NodeGroupsModal';
import RemoteNodeUpdateModal from './RemoteNodeUpdateModal';
import NodeAlertsModal from './NodeAlertsModal';
import BatchUpgradeModal from './BatchUpgradeModal';
import BatchExecModal from './BatchExecModal';
import NodeReplicationPanel from './NodeReplicationPanel';
import NodeFileTransferPanel from './NodeFileTransferPanel';
import PanelUpdateModal from '../../components/PanelUpdateModal';
import '../../layouts/MainLayout.css';
import './nodes.css';

function compareSemverLoose(a: string, b: string): number {
  const clean = (v: string) =>
    v
      .trim()
      .replace(/^v/, '')
      .split('-')[0]
      .split('.')
      .map((n) => Number.parseInt(n, 10) || 0);
  const pa = clean(a);
  const pb = clean(b);
  for (let i = 0; i < 3; i++) {
    const diff = (pa[i] ?? 0) - (pb[i] ?? 0);
    if (diff !== 0) return diff;
  }
  return 0;
}

function isBehindMaster(nodeVer?: string, masterVer?: string): boolean {
  if (!nodeVer || !masterVer) return false;
  if (nodeVer.includes('dev') || masterVer.includes('dev')) return false;
  return compareSemverLoose(nodeVer, masterVer) < 0;
}

function expiryMeta(expiresAt?: string | null): {
  label: string;
  color: 'error' | 'warning' | 'default';
} | null {
  if (!expiresAt) return null;
  const dateOnly = /^\d{4}-\d{2}-\d{2}/.test(expiresAt)
    ? expiresAt.slice(0, 10)
    : expiresAt;
  const parsed = dayjs(dateOnly);
  const days = parsed.startOf('day').diff(dayjs().startOf('day'), 'day');
  if (days < 0) {
    return {
      label: translate('ui.node_expired_days', Math.abs(days)),
      color: 'error',
    };
  }
  if (days === 0) {
    return { label: translate('ui.node_expires_today'), color: 'warning' };
  }
  if (days <= 30) {
    return {
      label: translate('ui.node_expires_in_days', days),
      color: 'warning',
    };
  }
  return {
    label: parsed.format('YYYY-MM-DD'),
    color: 'default',
  };
}

function statusText(status: NodeStatus): string {
  switch (status) {
    case 'online':
      return translate('ui.node_status_online');
    case 'offline':
      return translate('ui.node_status_offline');
    case 'auth_error':
      return translate('ui.node_status_auth_error');
    default:
      return translate('ui.node_status_unknown');
  }
}

function progressStroke(percent: number, fallback: string): string {
  if (percent >= 90) return '#ff4d4f';
  if (percent >= 75) return '#faad14';
  return fallback;
}

function formatSpeed(bps?: number): string {
  if (bps === undefined || bps === null || !Number.isFinite(bps)) return '--';
  return `${formatSize(Math.max(0, bps))}/s`;
}

function formatUptime(seconds?: number): string {
  if (!seconds || seconds <= 0) return '';
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const mins = Math.floor((seconds % 3600) / 60);
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${mins}m`;
  return `${Math.max(1, mins)}m`;
}

function formatShortOS(raw?: string): string {
  const s = (raw ?? '').trim();
  if (!s) return '';
  if (/^linux\//i.test(s)) {
    return `Linux ${s.slice(6)}`;
  }
  const lower = s.toLowerCase();
  const verMatch = s.match(/(\d+(?:\.\d+)?)/);
  const ver = verMatch ? verMatch[1] : '';
  if (lower.includes('debian')) {
    const major = ver ? ver.split('.')[0] : '';
    return major ? `Debian ${major}` : 'Debian';
  }
  if (lower.includes('ubuntu')) {
    return ver ? `Ubuntu ${ver}` : 'Ubuntu';
  }
  if (lower.includes('centos')) {
    const major = ver ? ver.split('.')[0] : '';
    return major ? `CentOS ${major}` : 'CentOS';
  }
  if (lower.includes('rocky')) {
    return ver ? `Rocky ${ver}` : 'Rocky';
  }
  if (lower.includes('alma')) {
    return ver ? `Alma ${ver}` : 'Alma';
  }
  if (lower.includes('alpine')) {
    return ver ? `Alpine ${ver}` : 'Alpine';
  }
  if (lower.includes('fedora')) {
    const major = ver ? ver.split('.')[0] : '';
    return major ? `Fedora ${major}` : 'Fedora';
  }
  if (lower.includes('arch')) return 'Arch';
  return s.replace(/\s*\([^)]*\)/g, '').trim();
}

const NODE_POLL_INTERVAL_MS = 10000;

export default function NodesCenterPage() {
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const isAdmin = useIsAdmin();
  const user = useAuth((s) => s.user);
  const themeState = useTheme();
  const dark =
    themeState.mode === 'dark' ||
    (themeState.mode === 'system' && themeState.systemDark);

  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const setCatalog = useNodeStore((s) => s.setCatalog);

  const viewPrefKey = ['node-center-view-mode', user?.username];
  const viewPrefQuery = useQuery({
    queryKey: viewPrefKey,
    queryFn: () =>
      request<{ nodes?: string }>('/api/settings/navigation', {
        silentError: true,
        headers: { 'X-Panel-Node': LOCAL_NODE_ID },
      }),
    enabled: Boolean(user?.username),
    staleTime: 30_000,
  });
  const saveViewMode = useMutation({
    mutationFn: (mode: 'card' | 'table') =>
      request('/api/settings/navigation', {
        method: 'PUT',
        data: { section: 'nodes', tab: mode },
        silentError: true,
        headers: { 'X-Panel-Node': LOCAL_NODE_ID },
      }),
    onMutate: (mode) => {
      queryClient.setQueryData<{ nodes?: string }>(viewPrefKey, (old) => ({
        ...old,
        nodes: mode,
      }));
    },
  });
  const viewMode: 'card' | 'table' =
    viewPrefQuery.data?.nodes === 'table' ? 'table' : 'card';

  const [groupFilter, setGroupFilter] = useState<string>('all');
  const { section: centerTab = 'nodes', engine } = useParams();
  const [statusFilter, setStatusFilter] = useState<'all' | NodeStatus>('all');
  const [keyword, setKeyword] = useState('');
  const [formOpen, setFormOpen] = useState(false);
  const [editingNode, setEditingNode] = useState<ManagedNode | null>(null);
  const [groupsOpen, setGroupsOpen] = useState(false);
  const [alertsOpen, setAlertsOpen] = useState(false);
  const [updatingNode, setUpdatingNode] = useState<ManagedNode | null>(null);
  const [selectedNodeIds, setSelectedNodeIds] = useState<string[]>([]);
  const [batchUpgradeNodes, setBatchUpgradeNodes] = useState<
    ManagedNode[] | null
  >(null);
  const [batchExecNodes, setBatchExecNodes] = useState<ManagedNode[] | null>(
    null,
  );
  const [updateModalOpen, setUpdateModalOpen] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [pageVisible, setPageVisible] = useState(() =>
    typeof document === 'undefined'
      ? true
      : document.visibilityState === 'visible',
  );

  useEffect(() => {
    document.title = `${translate('ui.multi_node_center')} · ${user?.alias || 'ezpanel'}`;
  }, [user?.alias]);

  useEffect(() => {
    const onVisibilityChange = () => {
      setPageVisible(document.visibilityState === 'visible');
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, []);

  const nodesQuery = useQuery({
    queryKey: ['panel-nodes'],
    queryFn: ({ signal }) => listNodes(signal),
    refetchInterval: pageVisible ? NODE_POLL_INTERVAL_MS : false,
  });

  useEffect(() => {
    if (nodesQuery.data) {
      setCatalog(nodesQuery.data);
    }
  }, [nodesQuery.data, setCatalog]);

  const refreshNodes = useCallback(async () => {
    setRefreshing(true);
    try {
      const fresh = await listNodes(undefined, true);
      queryClient.setQueryData(['panel-nodes'], fresh);
      setCatalog(fresh);
      window.setTimeout(() => {
        void nodesQuery.refetch();
      }, 2500);
    } catch {
      await nodesQuery.refetch();
    } finally {
      setRefreshing(false);
    }
  }, [nodesQuery, queryClient, setCatalog]);

  const pinMutation = useMutation({
    mutationFn: ({ id, pinned }: { id: string; pinned: boolean }) =>
      updateNode(id, { pinned }),
    onSuccess: () => {
      void nodesQuery.refetch();
    },
  });

  const deleteMutation = useMutation({
    mutationFn: deleteNode,
    onSuccess: (_, id) => {
      if (activeNodeId === id) {
        switchNode(LOCAL_NODE_ID, { queryClient });
      }
      void message.success(translate('ui.node_deleted'));
      void nodesQuery.refetch();
    },
  });

  const nodes = useMemo(
    () => nodesQuery.data?.nodes ?? [],
    [nodesQuery.data?.nodes],
  );

  const groups = useMemo(
    () => nodesQuery.data?.groups ?? [],
    [nodesQuery.data?.groups],
  );
  const masterVersion = nodesQuery.data?.masterVersion ?? '';
  const panelStatusQuery = useQuery({
    queryKey: ['panel-status'],
    queryFn: ({ signal }) => panelStatus(signal),
    staleTime: 60_000,
  });
  const latestTargetVersion = useMemo(() => {
    const latest = panelStatusQuery.data?.latestVersion ?? '';
    if (!latest || latest.includes('dev')) return masterVersion;
    if (!masterVersion || masterVersion.includes('dev')) return latest;
    return compareSemverLoose(latest, masterVersion) > 0
      ? latest
      : masterVersion;
  }, [masterVersion, panelStatusQuery.data?.latestVersion]);

  const stats = useMemo(() => {
    let online = 0;
    let offline = 0;
    let authError = 0;
    for (const n of nodes) {
      if (n.lastStatus === 'online') online++;
      else if (n.lastStatus === 'offline') offline++;
      else if (n.lastStatus === 'auth_error') authError++;
    }
    return { total: nodes.length, online, offline, authError };
  }, [nodes]);

  const filteredNodes = useMemo(() => {
    const kw = keyword.trim().toLowerCase();
    return nodes.filter((n) => {
      if (groupFilter !== 'all' && n.id !== LOCAL_NODE_ID) {
        if (groupFilter === 'ungrouped') {
          if (n.groupId) return false;
        } else if (n.groupId !== groupFilter) {
          return false;
        }
      }
      if (statusFilter !== 'all' && n.lastStatus !== statusFilter) {
        return false;
      }
      if (!kw) return true;
      return [n.name, n.endpoint, n.remark, n.region, n.provider, n.lastOS]
        .filter(Boolean)
        .some((v) => v!.toLowerCase().includes(kw));
    });
  }, [nodes, groupFilter, statusFilter, keyword]);

  const groupMap = useMemo(
    () => new Map(groups.map((g) => [g.id, g.name])),
    [groups],
  );

  const handleEnterNode = (nodeId: string, targetPath = '/') => {
    switchNode(nodeId, { targetPath, navigate, queryClient });
  };

  const handleOpenNewTab = (nodeId: string, path = '/') => {
    const target = `${path}?node=${encodeURIComponent(nodeId)}`;
    window.open(target, '_blank', 'noopener,noreferrer');
  };

  const handleTestSingle = async (n: ManagedNode) => {
    const hide = message.loading(
      translate('ui.node_testing_single', n.name),
      0,
    );
    try {
      const res = await testNodeConnection({ nodeId: n.id });
      hide();
      if (res.authenticated) {
        void message.success(
          `${n.name}: ${translate('ui.node_test_success')} (${res.latencyMs ?? 0} ms)`,
        );
        void nodesQuery.refetch();
      } else {
        void message.error(
          `${n.name}: ${res.error || translate('ui.node_test_failed')}`,
        );
      }
    } catch {
      hide();
    }
  };

  const confirmDelete = (n: ManagedNode) => {
    modal.confirm({
      title: translate('ui.node_delete_confirm_title', n.name),
      content: translate('ui.node_delete_confirm_desc'),
      okText: translate('ui.delete_3'),
      okButtonProps: { danger: true },
      cancelText: translate('ui.cancel_2'),
      onOk: () => deleteMutation.mutateAsync(n.id),
    });
  };

  const cardActionsMenu = (n: ManagedNode) => {
    const isLocal = n.id === LOCAL_NODE_ID;
    return {
      items: [
        ...(!isLocal && isAdmin
          ? [
              {
                key: 'upgrade',
                icon: <UploadCloud size={14} />,
                label: translate('ui.node_remote_upgrade'),
                onClick: () => setUpdatingNode(n),
              },
              { type: 'divider' as const },
              {
                key: 'delete',
                danger: true,
                icon: <Trash2 size={14} />,
                label: translate('ui.delete_3'),
                onClick: () => confirmDelete(n),
              },
            ]
          : []),
      ],
    };
  };

  const tableActionsMenu = (n: ManagedNode) => {
    const isLocal = n.id === LOCAL_NODE_ID;
    return {
      items: [
        {
          key: 'terminal',
          icon: <TerminalSquare size={14} />,
          label: translate('ui.terminal'),
          onClick: () => handleEnterNode(n.id, '/terminal'),
        },
        ...(!isLocal && isAdmin
          ? [
              { type: 'divider' as const },
              {
                key: 'pin',
                icon: <Star size={14} />,
                label: n.pinned
                  ? translate('ui.node_unpin')
                  : translate('ui.node_pin'),
                onClick: () =>
                  pinMutation.mutate({ id: n.id, pinned: !n.pinned }),
              },
              {
                key: 'test',
                icon: <Wifi size={14} />,
                label: translate('ui.node_test_connection'),
                onClick: () => void handleTestSingle(n),
              },
              {
                key: 'edit',
                icon: <Edit3 size={14} />,
                label: translate('ui.edit_2'),
                onClick: () => {
                  setEditingNode(n);
                  setFormOpen(true);
                },
              },
              {
                key: 'upgrade',
                icon: <UploadCloud size={14} />,
                label: translate('ui.node_remote_upgrade'),
                onClick: () => setUpdatingNode(n),
              },
              { type: 'divider' as const },
              {
                key: 'delete',
                danger: true,
                icon: <Trash2 size={14} />,
                label: translate('ui.delete_3'),
                onClick: () => confirmDelete(n),
              },
            ]
          : []),
      ],
    };
  };

  const renderMetricBars = (n: ManagedNode) => {
    const snap = n.lastStatus === 'online' ? n.summary : undefined;
    if (!snap) {
      return (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {n.lastError || translate('ui.node_no_live_metrics')}
        </Typography.Text>
      );
    }
    const items = [
      {
        label: 'CPU',
        percent: Math.round(snap.cpuPercent),
        color: '#0071e3',
        detail: `CPU ${snap.cpuPercent.toFixed(1)}%${snap.cpuCores ? ` (${snap.cpuCores}C)` : ''} · Load ${snap.load1.toFixed(2)}`,
      },
      {
        label: translate('ui.memory'),
        percent: Math.round(snap.memPercent),
        color: '#34c759',
        detail: `${formatSize(snap.memUsed)} / ${formatSize(snap.memTotal)}`,
      },
      {
        label: translate('ui.disk'),
        percent: Math.round(snap.diskPercent),
        color: '#af52de',
        detail: `${formatSize(snap.diskUsed)} / ${formatSize(snap.diskTotal)}`,
      },
    ];
    return (
      <div style={{ width: '100%' }}>
        <Space direction="vertical" size={4} style={{ width: '100%' }}>
          {items.map((item) => (
            <Tooltip key={item.label} title={item.detail}>
              <div className="nodes-center__metric-row">
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {item.label}
                </Typography.Text>
                <Progress
                  percent={Math.min(100, Math.max(0, item.percent))}
                  size="small"
                  showInfo={false}
                  strokeColor={progressStroke(item.percent, item.color)}
                />
                <Typography.Text
                  style={{ fontSize: 12, textAlign: 'right' }}
                  type="secondary"
                >
                  {item.percent}%
                </Typography.Text>
              </div>
            </Tooltip>
          ))}
        </Space>
        <div className="nodes-center__telemetry">
          <Tooltip
            title={`1m / 5m / 15m: ${snap.load1.toFixed(2)} / ${snap.load5.toFixed(2)} / ${snap.load15.toFixed(2)}`}
          >
            <div className="nodes-center__telemetry-item">
              <Activity
                size={12}
                style={{ color: token.colorTextTertiary, flexShrink: 0 }}
              />
              <Typography.Text
                type="secondary"
                ellipsis
                style={{ fontSize: 12 }}
              >
                {translate('ui.node_load_short')}{' '}
                <Typography.Text style={{ fontSize: 12 }}>
                  {snap.load1.toFixed(2)} / {snap.load5.toFixed(2)} /{' '}
                  {snap.load15.toFixed(2)}
                </Typography.Text>
              </Typography.Text>
            </div>
          </Tooltip>
          <Tooltip
            title={`${translate('ui.node_network_up')}: ${formatSpeed(snap.netUpBps)} · ${translate('ui.node_network_down')}: ${formatSpeed(snap.netDownBps)}`}
          >
            <div
              className="nodes-center__telemetry-item"
              style={{ justifyContent: 'flex-end' }}
            >
              <ArrowUp size={12} style={{ color: '#0071e3', flexShrink: 0 }} />
              <Typography.Text style={{ fontSize: 12 }}>
                {formatSpeed(snap.netUpBps)}
              </Typography.Text>
              <ArrowDown
                size={12}
                style={{ color: '#34c759', flexShrink: 0, marginLeft: 4 }}
              />
              <Typography.Text style={{ fontSize: 12 }}>
                {formatSpeed(snap.netDownBps)}
              </Typography.Text>
            </div>
          </Tooltip>
        </div>
      </div>
    );
  };

  if (centerTab === 'replication' && engine == null) {
    return <Navigate to="/nodes/replication/mysql" replace />;
  }
  if (
    (centerTab !== 'nodes' &&
      centerTab !== 'transfer' &&
      centerTab !== 'replication') ||
    (centerTab === 'replication'
      ? engine !== 'mysql' && engine !== 'redis'
      : engine != null)
  ) {
    return <Navigate to="/nodes" replace />;
  }
  return (
    <div
      className={`nodes-center ${dark ? 'panel-theme-dark' : 'panel-theme-light'}`}
      style={{ background: token.colorBgLayout, color: token.colorText }}
    >
      <header className="nodes-center__header">
        <div className="nodes-center__header-inner">
          <div className="nodes-center__brand">
            <img className="panel-brand-logo" src="/ezpanel-icon.png" alt="" />
            <Typography.Text strong className="nodes-center__title">
              {translate('ui.multi_node_center')}
            </Typography.Text>
            <a
              className="nodes-center__back"
              href={`/?node=${LOCAL_NODE_ID}`}
              aria-label={translate('ui.node_back_local_short')}
              onClick={(e) => {
                if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
                e.preventDefault();
                handleEnterNode(LOCAL_NODE_ID, '/');
              }}
            >
              <ArrowLeft size={13} />
              <span>{translate('ui.node_back_local_short')}</span>
            </a>
          </div>

          <nav
            className="nodes-center__top-nav"
            aria-label={translate('ui.multi_node_center')}
          >
            {(
              [
                {
                  key: 'nodes' as const,
                  path: '/nodes',
                  label: bi('节点', 'Nodes'),
                  icon: <Server size={14} />,
                },
                {
                  key: 'replication' as const,
                  path:
                    engine === 'redis'
                      ? '/nodes/replication/redis'
                      : '/nodes/replication/mysql',
                  label: bi('主从复制', 'Replication'),
                  icon: <Database size={14} />,
                },
                {
                  key: 'transfer' as const,
                  path: '/nodes/transfer',
                  label: bi('文件互传', 'File Transfer'),
                  icon: <ArrowLeftRight size={14} />,
                },
              ] as const
            ).map((item) => {
              const active = centerTab === item.key;
              return (
                <Link
                  key={item.key}
                  to={item.path}
                  className="nodes-center__top-nav-item"
                  aria-current={active ? 'page' : undefined}
                >
                  {item.icon}
                  <span>{item.label}</span>
                </Link>
              );
            })}
          </nav>

          <Button
            className="nodes-center__theme-toggle"
            type="text"
            icon={dark ? <Sun size={16} /> : <Moon size={16} />}
            aria-label={
              dark
                ? translate('ui.toggle_light_color_mode')
                : translate('ui.toggle_dark_mode')
            }
            onClick={() => themeState.setMode(dark ? 'light' : 'dark')}
          />
        </div>
      </header>

      <main className="nodes-center__body">
        {centerTab === 'replication' ? (
          <NodeReplicationPanel
            activeTab={engine === 'redis' ? 'redis' : 'mysql'}
            onTabChange={(tab) => navigate(`/nodes/replication/${tab}`)}
          />
        ) : centerTab === 'transfer' ? (
          <NodeFileTransferPanel />
        ) : (
          <>
            {nodesQuery.isLoadingError && (
              <Alert
                type="error"
                showIcon
                style={{ marginBottom: 16 }}
                message={nodesQuery.error.message}
                action={
                  <Button
                    size="small"
                    onClick={() => void nodesQuery.refetch()}
                  >
                    {translate('ui.retry')}
                  </Button>
                }
              />
            )}

            <div className="nodes-center__stats">
              {[
                {
                  key: 'all' as const,
                  label: translate('ui.node_stat_total'),
                  value: stats.total,
                  color: token.colorPrimary,
                },
                {
                  key: 'online' as const,
                  label: translate('ui.node_status_online'),
                  value: stats.online,
                  color: '#34c759',
                },
                {
                  key: 'offline' as const,
                  label: translate('ui.node_status_offline'),
                  value: stats.offline,
                  color: '#ff4d4f',
                },
                {
                  key: 'auth_error' as const,
                  label: translate('ui.node_status_auth_error'),
                  value: stats.authError,
                  color: '#faad14',
                },
              ].map((stat) => {
                const active = statusFilter === stat.key;
                return (
                  <div
                    key={stat.key}
                    className="nodes-center__stat-card"
                    onClick={() => setStatusFilter(stat.key)}
                    style={{
                      background: token.colorBgContainer,
                      border: `1px solid ${active ? stat.color : token.colorBorderSecondary}`,
                    }}
                  >
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {stat.label}
                    </Typography.Text>
                    <div
                      style={{
                        fontSize: 24,
                        fontWeight: 600,
                        color: stat.color,
                        marginTop: 4,
                      }}
                    >
                      {stat.value}
                    </div>
                  </div>
                );
              })}
            </div>

            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={12}
              style={{ marginBottom: 14 }}
            >
              <div className="nodes-center__group-bar">
                <Tabs
                  className="nodes-center__group-tabs"
                  activeKey={groupFilter}
                  onChange={setGroupFilter}
                  items={[
                    { key: 'all', label: translate('ui.all') },
                    ...groups.map((g) => ({ key: g.id, label: g.name })),
                    ...(nodes.some((n) => n.id !== LOCAL_NODE_ID && !n.groupId)
                      ? [
                          {
                            key: 'ungrouped',
                            label: translate('ui.node_ungrouped'),
                          },
                        ]
                      : []),
                  ]}
                />
                {isAdmin && (
                  <Tooltip title={translate('ui.node_manage_groups')}>
                    <Button
                      type="text"
                      className="nodes-center__group-add-btn"
                      icon={<Plus size={14} />}
                      aria-label={translate('ui.node_manage_groups')}
                      onClick={() => setGroupsOpen(true)}
                    />
                  </Tooltip>
                )}
              </div>
              <Space wrap>
                <Input
                  allowClear
                  prefix={<Search size={14} />}
                  placeholder={translate('ui.node_search_placeholder')}
                  value={keyword}
                  onChange={(e) => setKeyword(e.target.value)}
                  style={{ width: 240 }}
                />
                <Segmented
                  value={viewMode}
                  onChange={(v) => saveViewMode.mutate(v as 'card' | 'table')}
                  options={[
                    {
                      value: 'card',
                      icon: <LayoutGrid size={14} />,
                    },
                    {
                      value: 'table',
                      icon: <ListIcon size={14} />,
                    },
                  ]}
                />
                <Tooltip title={translate('ui.node_refresh_status')}>
                  <Button
                    icon={<RefreshCw size={14} />}
                    loading={refreshing || nodesQuery.isFetching}
                    aria-label={translate('ui.node_refresh_status')}
                    onClick={() => void refreshNodes()}
                  />
                </Tooltip>
              </Space>
            </Flex>

            {isAdmin && (
              <Flex
                justify="space-between"
                align="center"
                wrap="wrap"
                gap={8}
                style={{
                  marginBottom: 14,
                  padding: '8px 12px',
                  borderRadius: 10,
                  background: token.colorBgContainer,
                  border: `1px solid ${token.colorBorderSecondary}`,
                }}
              >
                <Space wrap size={8}>
                  <Checkbox
                    disabled={filteredNodes.length === 0}
                    checked={
                      filteredNodes.length > 0 &&
                      filteredNodes.every((n) => selectedNodeIds.includes(n.id))
                    }
                    indeterminate={
                      filteredNodes.some((n) =>
                        selectedNodeIds.includes(n.id),
                      ) &&
                      !filteredNodes.every((n) =>
                        selectedNodeIds.includes(n.id),
                      )
                    }
                    onChange={(e) => {
                      if (e.target.checked) {
                        setSelectedNodeIds(filteredNodes.map((n) => n.id));
                      } else {
                        setSelectedNodeIds([]);
                      }
                    }}
                  >
                    {translate('ui.select_all')}
                  </Checkbox>
                  <Button
                    size="small"
                    icon={<Terminal size={13} />}
                    disabled={selectedNodeIds.length === 0}
                    onClick={() =>
                      setBatchExecNodes(
                        nodes.filter((n) => selectedNodeIds.includes(n.id)),
                      )
                    }
                  >
                    {translate('ui.node_batch_exec_btn')}
                  </Button>
                  <Button
                    size="small"
                    icon={<UploadCloud size={13} />}
                    disabled={
                      !nodes.some(
                        (n) =>
                          selectedNodeIds.includes(n.id) &&
                          n.id !== LOCAL_NODE_ID,
                      )
                    }
                    onClick={() =>
                      setBatchUpgradeNodes(
                        nodes.filter(
                          (n) =>
                            selectedNodeIds.includes(n.id) &&
                            n.id !== LOCAL_NODE_ID,
                        ),
                      )
                    }
                  >
                    {translate('ui.node_batch_upgrade_btn')}
                  </Button>
                  {selectedNodeIds.length > 0 && (
                    <>
                      <Tag color="processing" style={{ marginInlineEnd: 0 }}>
                        {translate(
                          'ui.node_batch_selected_count',
                          selectedNodeIds.length,
                        )}
                      </Tag>
                      <Button
                        size="small"
                        type="link"
                        onClick={() => setSelectedNodeIds([])}
                      >
                        {translate('ui.node_batch_clear_selection')}
                      </Button>
                    </>
                  )}
                </Space>
                <Space wrap size={8} style={{ marginInlineStart: 'auto' }}>
                  <Button
                    size="small"
                    icon={<BellRing size={14} />}
                    onClick={() => setAlertsOpen(true)}
                  >
                    {translate('ui.node_alerts_title')}
                  </Button>
                  <Button
                    size="small"
                    type="primary"
                    icon={<Plus size={14} />}
                    onClick={() => {
                      setEditingNode(null);
                      setFormOpen(true);
                    }}
                  >
                    {translate('ui.node_add_btn')}
                  </Button>
                </Space>
              </Flex>
            )}

            {nodesQuery.isPending ? (
              <Skeleton active paragraph={{ rows: 6 }} />
            ) : filteredNodes.length === 0 ? (
              <Card>
                <Empty description={translate('ui.node_empty_list')} />
              </Card>
            ) : viewMode === 'card' ? (
              <div className="nodes-center__grid">
                {filteredNodes.map((n) => {
                  const isLocal = n.id === LOCAL_NODE_ID;
                  const exp = expiryMeta(n.expiresAt);
                  const behind = isBehindMaster(
                    n.lastVersion,
                    latestTargetVersion,
                  );
                  const moreMenu = cardActionsMenu(n);
                  return (
                    <Card
                      key={n.id}
                      size="small"
                      className="nodes-center__card"
                      style={{
                        borderColor:
                          n.id === activeNodeId
                            ? token.colorPrimary
                            : token.colorBorderSecondary,
                      }}
                    >
                      <Flex justify="space-between" align="flex-start" gap={6}>
                        <Flex
                          align="center"
                          gap={6}
                          wrap="wrap"
                          style={{ minWidth: 0, flex: 1 }}
                        >
                          {isAdmin && (
                            <Checkbox
                              checked={selectedNodeIds.includes(n.id)}
                              onChange={(e) =>
                                setSelectedNodeIds((prev) =>
                                  e.target.checked
                                    ? prev.includes(n.id)
                                      ? prev
                                      : [...prev, n.id]
                                    : prev.filter((id) => id !== n.id),
                                )
                              }
                            />
                          )}
                          <Badge status={nodeStatusBadge(n.lastStatus)} />
                          <Typography.Text
                            strong
                            ellipsis
                            style={{ fontSize: 15, maxWidth: '100%' }}
                          >
                            {n.name}
                          </Typography.Text>
                          <Tag
                            color={nodeEnvTagColor(n.envTag)}
                            style={{ marginInlineEnd: 0 }}
                          >
                            {nodeEnvLabel(n.envTag)}
                          </Tag>
                          {n.groupId && groupMap.has(n.groupId) && (
                            <Tag style={{ marginInlineEnd: 0 }}>
                              {groupMap.get(n.groupId)}
                            </Tag>
                          )}
                          {n.lastVersion && (
                            <Tooltip
                              title={
                                behind && latestTargetVersion
                                  ? translate(
                                      'ui.node_upgrade_available_tip',
                                      latestTargetVersion,
                                    )
                                  : undefined
                              }
                            >
                              <Tag
                                color={behind ? 'red' : 'default'}
                                style={{
                                  marginInlineEnd: 0,
                                  display: 'inline-flex',
                                  alignItems: 'center',
                                  gap: 3,
                                  cursor:
                                    behind && !isLocal && isAdmin
                                      ? 'pointer'
                                      : undefined,
                                }}
                                onClick={
                                  behind && !isLocal && isAdmin
                                    ? () => setUpdatingNode(n)
                                    : undefined
                                }
                              >
                                {behind && <ArrowUp size={12} />}
                                <span>v{n.lastVersion}</span>
                              </Tag>
                            </Tooltip>
                          )}
                          {!isLocal && (
                            <Tooltip
                              title={
                                isAdmin
                                  ? translate('ui.node_test_connection')
                                  : undefined
                              }
                            >
                              <Tag
                                color={
                                  n.lastStatus !== 'online'
                                    ? 'error'
                                    : (n.lastLatencyMs ?? 0) >= 200
                                      ? 'warning'
                                      : 'green'
                                }
                                style={{
                                  marginInlineEnd: 0,
                                  cursor: isAdmin ? 'pointer' : undefined,
                                }}
                                onClick={
                                  isAdmin
                                    ? () => void handleTestSingle(n)
                                    : undefined
                                }
                              >
                                {n.lastStatus === 'online'
                                  ? `${n.lastLatencyMs ?? 0} ms`
                                  : statusText(n.lastStatus)}
                              </Tag>
                            </Tooltip>
                          )}
                        </Flex>
                        <Space size={0} style={{ flexShrink: 0 }}>
                          {!isLocal && isAdmin && (
                            <>
                              <Tooltip
                                title={
                                  n.pinned
                                    ? translate('ui.node_unpin')
                                    : translate('ui.node_pin')
                                }
                              >
                                <Button
                                  type="text"
                                  size="small"
                                  aria-label={
                                    n.pinned
                                      ? translate('ui.node_unpin')
                                      : translate('ui.node_pin')
                                  }
                                  icon={
                                    <Star
                                      size={14}
                                      fill={n.pinned ? '#faad14' : 'none'}
                                      color={
                                        n.pinned
                                          ? '#faad14'
                                          : token.colorTextTertiary
                                      }
                                    />
                                  }
                                  onClick={() =>
                                    pinMutation.mutate({
                                      id: n.id,
                                      pinned: !n.pinned,
                                    })
                                  }
                                />
                              </Tooltip>
                              <Tooltip title={translate('ui.edit_2')}>
                                <Button
                                  type="text"
                                  size="small"
                                  aria-label={translate('ui.edit_2')}
                                  icon={<Edit3 size={14} />}
                                  onClick={() => {
                                    setEditingNode(n);
                                    setFormOpen(true);
                                  }}
                                />
                              </Tooltip>
                            </>
                          )}
                          {moreMenu.items.length > 0 && (
                            <Dropdown menu={moreMenu} trigger={['click']}>
                              <Button
                                type="text"
                                size="small"
                                icon={<MoreHorizontal size={15} />}
                              />
                            </Dropdown>
                          )}
                        </Space>
                      </Flex>

                      <div style={{ marginTop: 10 }}>
                        {(() => {
                          const snap =
                            n.lastStatus === 'online' ? n.summary : undefined;
                          const uptimeText = formatUptime(snap?.uptime);
                          const shortOS = formatShortOS(n.lastOS);
                          const hasPills = Boolean(
                            shortOS || snap?.cpuCores || uptimeText,
                          );
                          const urgentExp =
                            exp &&
                            (exp.color === 'error' || exp.color === 'warning')
                              ? exp
                              : null;
                          const metaParts = [
                            n.provider,
                            n.region,
                            !urgentExp && exp ? exp.label : '',
                          ].filter(Boolean);
                          const metaText = metaParts.join(' · ');
                          if (!hasPills && !metaText && !urgentExp) {
                            return null;
                          }
                          return (
                            <Flex
                              align="center"
                              gap={4}
                              wrap="nowrap"
                              style={{ overflow: 'hidden', marginBottom: 10 }}
                            >
                              {shortOS && (
                                <Tooltip title={n.lastOS}>
                                  <Tag
                                    color="geekblue"
                                    style={{
                                      marginInlineEnd: 0,
                                      flexShrink: 0,
                                    }}
                                  >
                                    {shortOS}
                                  </Tag>
                                </Tooltip>
                              )}
                              {snap?.cpuCores ? (
                                <Tag
                                  color="cyan"
                                  style={{ marginInlineEnd: 0, flexShrink: 0 }}
                                >
                                  {snap.cpuCores}C · {formatSize(snap.memTotal)}
                                </Tag>
                              ) : null}
                              {uptimeText && (
                                <Tag
                                  color="green"
                                  style={{ marginInlineEnd: 0, flexShrink: 0 }}
                                >
                                  {translate('ui.node_uptime')} {uptimeText}
                                </Tag>
                              )}
                              {metaText && (
                                <Typography.Text
                                  type="secondary"
                                  ellipsis={{ tooltip: metaText }}
                                  style={{
                                    fontSize: 12,
                                    minWidth: 0,
                                    marginLeft: hasPills ? 2 : 0,
                                  }}
                                >
                                  {metaText}
                                </Typography.Text>
                              )}
                              {urgentExp && (
                                <Tag
                                  color={urgentExp.color}
                                  style={{ marginInlineEnd: 0, flexShrink: 0 }}
                                >
                                  {urgentExp.label}
                                </Tag>
                              )}
                            </Flex>
                          );
                        })()}
                      </div>

                      <div
                        style={{
                          padding: '8px 10px',
                          borderRadius: 8,
                          background: token.colorFillAlter,
                          marginBottom: 12,
                          minHeight: 68,
                          display: 'flex',
                          alignItems: 'center',
                        }}
                      >
                        {renderMetricBars(n)}
                      </div>

                      <Flex justify="space-between" align="center" gap={8}>
                        <Space size={6}>
                          <Button
                            type="primary"
                            size="small"
                            icon={<Server size={13} />}
                            onClick={() => handleEnterNode(n.id, '/')}
                          >
                            {translate('ui.node_enter_manage')}
                          </Button>
                          <Tooltip title={translate('ui.node_open_new_tab')}>
                            <Button
                              size="small"
                              icon={<ExternalLink size={13} />}
                              onClick={() => handleOpenNewTab(n.id, '/')}
                            />
                          </Tooltip>
                        </Space>
                        <Space size={4}>
                          <Tooltip title={translate('ui.terminal')}>
                            <Button
                              size="small"
                              type="text"
                              icon={<TerminalSquare size={15} />}
                              onClick={() => handleEnterNode(n.id, '/terminal')}
                            />
                          </Tooltip>
                          <Tooltip title={translate('ui.files')}>
                            <Button
                              size="small"
                              type="text"
                              icon={<FolderOpen size={15} />}
                              onClick={() => handleEnterNode(n.id, '/files')}
                            />
                          </Tooltip>
                        </Space>
                      </Flex>
                    </Card>
                  );
                })}
              </div>
            ) : (
              <Card bodyStyle={{ padding: 0 }}>
                <Table<ManagedNode>
                  rowKey="id"
                  dataSource={filteredNodes}
                  pagination={false}
                  scroll={{ x: 1180 }}
                  rowSelection={
                    isAdmin
                      ? {
                          selectedRowKeys: selectedNodeIds,
                          onChange: (keys) =>
                            setSelectedNodeIds(keys.map(String)),
                        }
                      : undefined
                  }
                  columns={[
                    {
                      title: translate('ui.node_name'),
                      dataIndex: 'name',
                      render: (_, n) => (
                        <Space size={6}>
                          <Badge status={nodeStatusBadge(n.lastStatus)} />
                          <Typography.Text strong>{n.name}</Typography.Text>
                          {n.pinned && n.id !== LOCAL_NODE_ID && (
                            <Star size={12} fill="#faad14" color="#faad14" />
                          )}
                          <Tag color={nodeEnvTagColor(n.envTag)}>
                            {nodeEnvLabel(n.envTag)}
                          </Tag>
                        </Space>
                      ),
                    },
                    {
                      title: translate('ui.node_endpoint'),
                      dataIndex: 'endpoint',
                      render: (val: string) => (
                        <Typography.Text type="secondary">
                          {val || '—'}
                        </Typography.Text>
                      ),
                    },
                    {
                      title: translate('ui.status_3'),
                      dataIndex: 'lastStatus',
                      render: (st: NodeStatus, n) => (
                        <Space size={4}>
                          <Badge
                            status={nodeStatusBadge(st)}
                            text={statusText(st)}
                          />
                          {st === 'online' && n.id !== LOCAL_NODE_ID && (
                            <Typography.Text
                              type="secondary"
                              style={{ fontSize: 12 }}
                            >
                              ({n.lastLatencyMs ?? 0}ms)
                            </Typography.Text>
                          )}
                        </Space>
                      ),
                    },
                    {
                      title: translate('ui.node_version_col'),
                      dataIndex: 'lastVersion',
                      render: (v: string, n) => {
                        const isLocal = n.id === LOCAL_NODE_ID;
                        const behind = isBehindMaster(v, latestTargetVersion);
                        return v ? (
                          <Tooltip
                            title={
                              behind && latestTargetVersion
                                ? translate(
                                    'ui.node_upgrade_available_tip',
                                    latestTargetVersion,
                                  )
                                : undefined
                            }
                          >
                            <Tag
                              color={behind ? 'red' : 'default'}
                              style={{
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 3,
                                cursor:
                                  behind && !isLocal && isAdmin
                                    ? 'pointer'
                                    : undefined,
                              }}
                              onClick={
                                behind && !isLocal && isAdmin
                                  ? () => setUpdatingNode(n)
                                  : undefined
                              }
                            >
                              {behind && <ArrowUp size={12} />}
                              <span>v{v}</span>
                            </Tag>
                          </Tooltip>
                        ) : (
                          '—'
                        );
                      },
                    },
                    {
                      title: translate('ui.node_metrics_col'),
                      render: (_, n) => {
                        const snap =
                          n.lastStatus === 'online' ? n.summary : undefined;
                        if (!snap) return '—';
                        return (
                          <Typography.Text style={{ fontSize: 12 }}>
                            CPU {snap.cpuPercent.toFixed(0)}% ·{' '}
                            {translate('ui.memory')}{' '}
                            {snap.memPercent.toFixed(0)}% ·{' '}
                            {translate('ui.disk')} {snap.diskPercent.toFixed(0)}
                            %
                          </Typography.Text>
                        );
                      },
                    },
                    {
                      title: translate('ui.node_load_col'),
                      render: (_, n) => {
                        const snap =
                          n.lastStatus === 'online' ? n.summary : undefined;
                        if (!snap) return '—';
                        return (
                          <Typography.Text style={{ fontSize: 12 }}>
                            {snap.load1.toFixed(2)} / {snap.load5.toFixed(2)} /{' '}
                            {snap.load15.toFixed(2)}
                          </Typography.Text>
                        );
                      },
                    },
                    {
                      title: translate('ui.node_network_col'),
                      render: (_, n) => {
                        const snap =
                          n.lastStatus === 'online' ? n.summary : undefined;
                        if (!snap) return '—';
                        return (
                          <Space size={8} style={{ fontSize: 12 }}>
                            <span style={{ color: '#0071e3' }}>
                              ↑ {formatSpeed(snap.netUpBps)}
                            </span>
                            <span style={{ color: '#34c759' }}>
                              ↓ {formatSpeed(snap.netDownBps)}
                            </span>
                          </Space>
                        );
                      },
                    },
                    {
                      title: translate('ui.actions_2'),
                      fixed: 'right',
                      width: 150,
                      render: (_, n) => {
                        const moreMenu = tableActionsMenu(n);
                        return (
                          <Space size={4}>
                            <Button
                              type="link"
                              size="small"
                              onClick={() => handleEnterNode(n.id, '/')}
                            >
                              {translate('ui.node_enter_manage')}
                            </Button>
                            {moreMenu.items.length > 0 && (
                              <Dropdown menu={moreMenu} trigger={['click']}>
                                <Button
                                  type="text"
                                  size="small"
                                  icon={<MoreHorizontal size={15} />}
                                />
                              </Dropdown>
                            )}
                          </Space>
                        );
                      },
                    },
                  ]}
                />
              </Card>
            )}
          </>
        )}
      </main>

      <footer className="panel-footer">
        <div className="panel-footer__inner">
          {panelStatusQuery.data?.publicIp && (
            <Tooltip title={translate('ui.click_to_copy_extranet_ip')}>
              <button
                type="button"
                className="panel-footer__ip"
                onClick={async () => {
                  const ip = panelStatusQuery.data?.publicIp || '';
                  if (!ip) return;
                  const copied = navigator.clipboard?.writeText
                    ? await navigator.clipboard.writeText(ip).then(
                        () => true,
                        () => copy(ip),
                      )
                    : copy(ip);
                  if (copied)
                    void message.success(translate('ui.public_ip_copied', ip));
                  else void message.info(translate('ui.public_ip', ip));
                }}
              >
                <span className="panel-footer__ip-label">IP</span>
                <span className="panel-footer__ip-val">
                  {panelStatusQuery.data.publicIp}
                </span>
              </button>
            </Tooltip>
          )}
          <span className="panel-footer__brand">
            © EzPanel
            {panelStatusQuery.data?.panelVersion && (
              <span className="panel-footer__ver">
                v{panelStatusQuery.data.panelVersion}
              </span>
            )}
          </span>
          <span className="panel-footer__dot" aria-hidden="true">
            ·
          </span>
          <a
            className="panel-footer__link"
            href={
              panelStatusQuery.data?.repoUrl ||
              'https://github.com/mrlihx/ezpanel'
            }
            target="_blank"
            rel="noreferrer"
          >
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="currentColor"
              aria-hidden="true"
            >
              <path d="M12 0C5.37 0 0 5.37 0 12c0 5.31 3.435 9.795 8.205 11.385.6.105.825-.255.825-.57 0-.285-.015-1.23-.015-2.235-3.015.555-3.795-.735-4.035-1.41-.135-.345-.72-1.41-1.23-1.695-.42-.225-1.02-.78-.015-.795.945-.015 1.62.87 1.845 1.23 1.08 1.815 2.805 1.305 3.495.99.105-.78.42-1.305.765-1.605-2.67-.3-5.46-1.335-5.46-5.925 0-1.305.465-2.385 1.23-3.225-.12-.3-.54-1.53.12-3.18 0 0 1.005-.315 3.3 1.23.96-.27 1.98-.405 3-.405s2.04.135 3 .405c2.295-1.56 3.3-1.23 3.3-1.23.66 1.65.24 2.88.12 3.18.765.84 1.23 1.905 1.23 3.225 0 4.605-2.805 5.625-5.475 5.925.435.375.81 1.095.81 2.22 0 1.605-.015 2.895-.015 3.3 0 .315.225.69.825.57A12.02 12.02 0 0 0 24 12c0-6.63-5.37-12-12-12z" />
            </svg>
            <span>GitHub ↗</span>
          </a>
          {isAdmin && (
            <>
              <span className="panel-footer__dot" aria-hidden="true">
                ·
              </span>
              <Badge
                dot={Boolean(panelStatusQuery.data?.hasUpdate)}
                offset={[-2, 2]}
              >
                <button
                  type="button"
                  className="panel-footer__update"
                  onClick={() => setUpdateModalOpen(true)}
                >
                  {panelStatusQuery.data?.hasUpdate
                    ? translate(
                        'ui.new_edition_found_v',
                        panelStatusQuery.data.latestVersion,
                      )
                    : translate('ui.check_for_updates')}
                </button>
              </Badge>
            </>
          )}
        </div>
      </footer>

      <PanelUpdateModal
        open={updateModalOpen}
        onClose={() => setUpdateModalOpen(false)}
      />

      <NodeFormModal
        open={formOpen}
        node={editingNode}
        groups={groups}
        onClose={() => {
          setFormOpen(false);
          setEditingNode(null);
        }}
        onSaved={() => void nodesQuery.refetch()}
      />
      <NodeGroupsModal
        open={groupsOpen}
        groups={groups}
        onClose={() => setGroupsOpen(false)}
        onChanged={() => void nodesQuery.refetch()}
      />
      <RemoteNodeUpdateModal
        node={updatingNode}
        onClose={() => setUpdatingNode(null)}
        onUpdated={() => void refreshNodes()}
      />
      <NodeAlertsModal open={alertsOpen} onClose={() => setAlertsOpen(false)} />
      <BatchUpgradeModal
        nodes={batchUpgradeNodes ?? []}
        onClose={() => setBatchUpgradeNodes(null)}
        onCompleted={() => {
          void refreshNodes();
        }}
      />
      <BatchExecModal
        nodes={batchExecNodes ?? []}
        onClose={() => setBatchExecNodes(null)}
      />
    </div>
  );
}
