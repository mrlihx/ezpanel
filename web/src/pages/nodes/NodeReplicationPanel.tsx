import { bi, t as translate } from '../../i18n';
import { useMemo, useRef, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Divider,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import { Database, Link2, Plus, RefreshCw } from 'lucide-react';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  getNodeReplicationOverview,
  recoverNodeReplication,
  REDIS_PUBLIC_TLS_CAPABILITY,
  runNodeReplicationAction,
  setupNodeReplication,
  type NodeReplicationInstance,
  type NodeReplicationLink,
} from '../../api/node';
import TaskDrawer from '../../components/TaskDrawer';
import { SPACING } from '../../styles/tokens';
import { LOCAL_NODE_ID, useNodeStore } from '../../stores/node';

function instKey(inst: NodeReplicationInstance) {
  return `${inst.nodeId}::${inst.instanceId}`;
}

export default function NodeReplicationPanel({
  activeTab,
  onTabChange,
}: {
  activeTab: 'mysql' | 'redis';
  onTabChange: (tab: 'mysql' | 'redis') => void;
}) {
  const { message } = App.useApp();
  const nodes = useNodeStore((s) => s.nodes);
  const [redisPublicTLS, setRedisPublicTLS] = useState(false);
  const redisUpgradeHint = (nodeId: string, primary: boolean) => {
    const summary = nodes.find((n) => n.id === nodeId)?.summary;
    const capability = redisPublicTLS
      ? REDIS_PUBLIC_TLS_CAPABILITY
      : primary
        ? 'node-redis-replication-v1'
        : 'node-redis-join-preflight-v2';
    return nodeId !== LOCAL_NODE_ID &&
      summary &&
      !summary.capabilities?.includes(capability)
      ? bi(' [需先升级]', ' [Upgrade required]')
      : '';
  };
  const [taskId, setTaskId] = useState<string | null>(null);

  // MySQL 添加主从弹窗状态
  const [mysqlOpen, setMysqlOpen] = useState(false);
  const [mysqlPrimaryNode, setMysqlPrimaryNode] = useState<string>();
  const [mysqlPrimaryInst, setMysqlPrimaryInst] = useState<string>();
  const [mysqlPrimaryHost, setMysqlPrimaryHost] = useState('');
  const [mysqlPrimaryPort, setMysqlPrimaryPort] = useState<number>(3306);
  const [mysqlReplicaNode, setMysqlReplicaNode] = useState<string>();
  const [mysqlReplicaInst, setMysqlReplicaInst] = useState<string>();
  const [mysqlReplicaHost, setMysqlReplicaHost] = useState('');
  const [mysqlDatabases, setMysqlDatabases] = useState<string[]>([]);
  const [mysqlSyncExisting, setMysqlSyncExisting] = useState(true);
  const [mysqlReadOnly, setMysqlReadOnly] = useState(true);
  const [mysqlEnableRemote, setMysqlEnableRemote] = useState(true);

  // Redis 新建主从复制组弹窗状态（支持单节点多实例）
  const [redisOpen, setRedisOpen] = useState(false);
  const [redisGroupName, setRedisGroupName] = useState('');
  const [redisPrimaryNode, setRedisPrimaryNode] = useState<string>();
  const [redisPrimaryInst, setRedisPrimaryInst] = useState<string>();
  const [redisPrimaryHost, setRedisPrimaryHost] = useState('');
  const [redisPrimaryPort, setRedisPrimaryPort] = useState<number>(6379);
  const [redisReplicaKeys, setRedisReplicaKeys] = useState<string[]>([]);
  const [redisReadOnly, setRedisReadOnly] = useState(true);
  const [redisEnableRemote, setRedisEnableRemote] = useState(true);
  const [redisAutoFirewall, setRedisAutoFirewall] = useState(true);
  const [redisReplaceData, setRedisReplaceData] = useState(false);
  const whitelistRedis = redisPublicTLS || redisAutoFirewall;
  const [redisReplicaHosts, setRedisReplicaHosts] = useState<
    Record<string, string>
  >({});

  const forceRefreshRef = useRef(false);
  const overview = useQuery({
    queryKey: ['node-replication-overview'],
    staleTime: 30_000,
    queryFn: ({ signal }) => {
      const force = forceRefreshRef.current;
      forceRefreshRef.current = false;
      return getNodeReplicationOverview(signal, force);
    },
  });

  const refreshOverview = () => {
    forceRefreshRef.current = true;
    void overview.refetch();
  };

  const allInstances = useMemo(
    () => overview.data?.instances ?? [],
    [overview.data?.instances],
  );
  const allLinks = useMemo(
    () => overview.data?.links ?? [],
    [overview.data?.links],
  );

  const mysqlInstances = useMemo(
    () => allInstances.filter((i) => i.engine === 'mysql'),
    [allInstances],
  );
  const redisInstances = useMemo(
    () => allInstances.filter((i) => i.engine === 'redis'),
    [allInstances],
  );
  const mysqlLinks = useMemo(
    () => allLinks.filter((l) => l.engine === 'mysql'),
    [allLinks],
  );
  const redisLinks = useMemo(
    () => allLinks.filter((l) => l.engine === 'redis'),
    [allLinks],
  );

  // MySQL 节点与实例联动
  const mysqlNodes = useMemo(() => {
    const map = new Map<string, { id: string; name: string }>();
    for (const inst of mysqlInstances) {
      if (!map.has(inst.nodeId)) {
        map.set(inst.nodeId, { id: inst.nodeId, name: inst.nodeName });
      }
    }
    return [...map.values()];
  }, [mysqlInstances]);

  const mysqlPrimaryNodeInstances = useMemo(
    () => mysqlInstances.filter((i) => i.nodeId === mysqlPrimaryNode),
    [mysqlInstances, mysqlPrimaryNode],
  );
  const mysqlReplicaNodeInstances = useMemo(
    () =>
      mysqlInstances.filter(
        (i) =>
          i.nodeId === mysqlReplicaNode &&
          !(i.nodeId === mysqlPrimaryNode && i.instanceId === mysqlPrimaryInst),
      ),
    [mysqlInstances, mysqlReplicaNode, mysqlPrimaryNode, mysqlPrimaryInst],
  );
  const selectedMysqlPrimary = useMemo(
    () =>
      mysqlInstances.find(
        (i) =>
          i.nodeId === mysqlPrimaryNode && i.instanceId === mysqlPrimaryInst,
      ),
    [mysqlInstances, mysqlPrimaryNode, mysqlPrimaryInst],
  );

  const redisNodes = useMemo(() => {
    const map = new Map<
      string,
      { id: string; name: string; host: string; count: number }
    >();
    for (const inst of redisInstances) {
      const existing = map.get(inst.nodeId);
      if (existing) {
        existing.count += 1;
      } else {
        map.set(inst.nodeId, {
          id: inst.nodeId,
          name: inst.nodeName,
          host: (redisPublicTLS ? inst.publicHost : inst.suggestedHost) || '',
          count: 1,
        });
      }
    }
    return [...map.values()];
  }, [redisInstances, redisPublicTLS]);

  const redisPrimaryNodeInstances = useMemo(
    () => redisInstances.filter((i) => i.nodeId === redisPrimaryNode),
    [redisInstances, redisPrimaryNode],
  );

  const selectedRedisPrimary = useMemo(
    () =>
      redisInstances.find(
        (i) =>
          i.nodeId === redisPrimaryNode && i.instanceId === redisPrimaryInst,
      ),
    [redisInstances, redisPrimaryNode, redisPrimaryInst],
  );

  const redisPrimaryKey = selectedRedisPrimary
    ? instKey(selectedRedisPrimary)
    : '';

  const redisReplicaGroups = useMemo(() => {
    const map = new Map<
      string,
      {
        nodeId: string;
        nodeName: string;
        host: string;
        items: NodeReplicationInstance[];
      }
    >();
    for (const inst of redisInstances) {
      if (instKey(inst) === redisPrimaryKey) continue;
      const existing = map.get(inst.nodeId);
      if (existing) {
        existing.items.push(inst);
      } else {
        map.set(inst.nodeId, {
          nodeId: inst.nodeId,
          nodeName: inst.nodeName,
          host: (redisPublicTLS ? inst.publicHost : inst.suggestedHost) || '',
          items: [inst],
        });
      }
    }
    return [...map.values()];
  }, [redisInstances, redisPrimaryKey, redisPublicTLS]);

  const setupMutation = useMutation({
    mutationFn: (payload: Parameters<typeof setupNodeReplication>[0]) =>
      setupNodeReplication(payload),
    onSuccess: (res) => {
      setMysqlOpen(false);
      setRedisOpen(false);
      setTaskId(res.taskId);
    },
  });

  const actionMutation = useMutation({
    mutationFn: (payload: Parameters<typeof runNodeReplicationAction>[0]) =>
      runNodeReplicationAction(payload),
    onSuccess: (res) => {
      if (res?.cleanupSkipped) {
        void message.warning(
          bi(
            '复制关系已删除，旧版或手动配置的主库记录和防火墙规则请在主库核对。',
            'Replication deleted. Check the primary for legacy or manually configured records and firewall rules.',
          ),
        );
      } else {
        void message.success(bi('状态已更新', 'Status updated'));
      }
    },
    onSettled: refreshOverview,
  });

  const recoveryMutation = useMutation({
    mutationFn: recoverNodeReplication,
    onSuccess: () => {
      void message.success(
        bi('历史编排已补登', 'Previous orchestration registered'),
      );
    },
    onSettled: refreshOverview,
  });

  const openMysqlModal = () => {
    const first = mysqlInstances.find((i) => i.running) ?? mysqlInstances[0];
    if (first) {
      setMysqlPrimaryNode(first.nodeId);
      setMysqlPrimaryInst(first.instanceId);
      setMysqlPrimaryHost(first.suggestedHost || '');
      setMysqlPrimaryPort(first.port || 3306);
    } else {
      setMysqlPrimaryNode(undefined);
      setMysqlPrimaryInst(undefined);
      setMysqlPrimaryHost('');
      setMysqlPrimaryPort(3306);
    }
    const second =
      mysqlInstances.find(
        (i) => i.running && (!first || instKey(i) !== instKey(first)),
      ) ?? mysqlInstances.find((i) => !first || instKey(i) !== instKey(first));
    if (second) {
      setMysqlReplicaNode(second.nodeId);
      setMysqlReplicaInst(second.instanceId);
      setMysqlReplicaHost(second.suggestedHost || '');
    } else {
      setMysqlReplicaNode(undefined);
      setMysqlReplicaInst(undefined);
      setMysqlReplicaHost('');
    }
    setMysqlDatabases([]);
    setMysqlSyncExisting(true);
    setMysqlReadOnly(true);
    setMysqlEnableRemote(true);
    setMysqlOpen(true);
  };

  const fillRedisPrimary = (
    item: NodeReplicationInstance | undefined,
    usePublicTLS: boolean,
  ) => {
    setRedisPrimaryHost(
      (usePublicTLS ? item?.publicHost : item?.suggestedHost) || '',
    );
    setRedisPrimaryPort(
      usePublicTLS ? (item?.replicationTlsPort ?? 0) : item?.port || 6379,
    );
  };

  const openRedisModal = () => {
    setRedisGroupName('');
    const first = redisInstances.find((i) => i.running) ?? redisInstances[0];
    const usePublicTLS = redisInstances.some((i) => i.publicHost);
    setRedisPublicTLS(usePublicTLS);
    fillRedisPrimary(first, usePublicTLS);
    if (first) {
      setRedisPrimaryNode(first.nodeId);
      setRedisPrimaryInst(first.instanceId);
    } else {
      setRedisPrimaryNode(undefined);
      setRedisPrimaryInst(undefined);
    }
    setRedisReplicaKeys([]);
    setRedisReadOnly(true);
    setRedisEnableRemote(true);
    setRedisAutoFirewall(true);
    setRedisReplaceData(false);
    setRedisReplicaHosts({});
    setRedisOpen(true);
  };

  const renderStatusCell = (r: NodeReplicationLink) => {
    if (r.linkStatus === 'migrating')
      return (
        <Tag color="processing">
          {bi('TLS 地址待迁移完成', 'TLS address migration pending')}
        </Tag>
      );
    if (r.linkStatus === 'unverified')
      return (
        <Tag color="warning">{bi('复制来源待核验', 'Source unverified')}</Tag>
      );
    if (r.linkStatus === 'syncing')
      return <Tag color="processing">{bi('初始同步中', 'Initial sync')}</Tag>;
    if (r.linkStatus === 'unknown')
      return <Tag color="warning">{bi('状态未知', 'Status unknown')}</Tag>;
    if (r.linkStatus === 'stopped')
      return <Tag>{bi('实例已停止', 'Instance stopped')}</Tag>;
    if (r.linkStatus === 'paused') return <Tag>{bi('已停止', 'Stopped')}</Tag>;
    return (
      <Tag color={r.healthy ? 'success' : 'error'}>
        {r.healthy ? bi('同步中', 'Syncing') : bi('复制异常', 'Link down')}
      </Tag>
    );
  };

  const commonColumns = (engine: 'mysql' | 'redis') => [
    {
      title: bi('主库节点 / 地址', 'Primary Node / Address'),
      render: (_: unknown, r: NodeReplicationLink) => (
        <Space direction="vertical" size={0}>
          <Typography.Text strong>
            {r.primaryNodeName || r.primaryHost}
          </Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {r.primaryHost}:{r.primaryPort}
            {engine === 'mysql' &&
              ` · ${r.channel || bi('默认通道', 'Default channel')}`}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: bi('从库节点 / 实例', 'Replica Node / Instance'),
      render: (_: unknown, r: NodeReplicationLink) => (
        <Space size={6}>
          <Database size={14} />
          <span>{r.replicaNodeName}</span>
          <Tag>{r.replicaInstance}</Tag>
        </Space>
      ),
    },
    {
      title: bi('状态', 'Status'),
      width: 110,
      render: (_: unknown, r: NodeReplicationLink) => renderStatusCell(r),
    },
    ...(engine === 'mysql'
      ? [
          {
            title: bi('复制线程', 'Threads'),
            width: 165,
            render: (_: unknown, r: NodeReplicationLink) => (
              <Space size={4} wrap>
                <Tag color={r.ioRunning === 'Yes' ? 'success' : 'error'}>
                  IO: {r.ioRunning || '—'}
                </Tag>
                <Tag color={r.sqlRunning === 'Yes' ? 'success' : 'error'}>
                  SQL: {r.sqlRunning || '—'}
                </Tag>
              </Space>
            ),
          },
        ]
      : []),
    {
      title:
        engine === 'redis'
          ? bi('距上次通信', 'Last I/O')
          : bi('主从延迟', 'Lag'),
      width: 90,
      render: (_: unknown, r: NodeReplicationLink) => {
        const seconds = engine === 'redis' ? r.lastIOSeconds : r.lagSeconds;
        return seconds != null ? `${seconds}s` : '—';
      },
    },
    {
      title: bi('异常信息', 'Error'),
      dataIndex: 'lastError',
      ellipsis: true,
      render: (v?: string) =>
        v ? (
          <Typography.Text type="danger" style={{ fontSize: 12 }}>
            {v}
          </Typography.Text>
        ) : (
          <Typography.Text type="secondary">—</Typography.Text>
        ),
    },
    {
      title: translate('ui.actions_2'),
      width: engine === 'mysql' ? 160 : 120,
      render: (_: unknown, r: NodeReplicationLink) => {
        const active =
          r.running ??
          (r.healthy ||
            r.ioRunning === 'Connecting' ||
            r.ioRunning === 'Yes' ||
            r.sqlRunning === 'Yes');
        const action = active ? 'stop' : 'start';
        const label = translate(active ? 'ui.stop' : 'ui.start');
        const disabled =
          actionMutation.isPending ||
          r.actionable === false ||
          ['unknown', 'unverified', 'migrating'].includes(r.linkStatus) ||
          (engine === 'mysql' && ['stopped', 'syncing'].includes(r.linkStatus));
        const target = {
          engine,
          nodeId: r.replicaNodeId,
          instance: r.replicaInstance,
          channel: r.channel,
          primaryNodeId: r.primaryNodeId,
          managed: true,
        };
        return (
          <Space size={4}>
            {engine === 'mysql' && (
              <Popconfirm
                title={
                  active
                    ? bi(
                        '确认停止该 MySQL 复制通道？',
                        'Stop this MySQL replication channel?',
                      )
                    : bi(
                        '确认启动该 MySQL 复制通道？',
                        'Start this MySQL replication channel?',
                      )
                }
                onConfirm={() =>
                  actionMutation.mutateAsync({ ...target, action })
                }
              >
                <Button type="link" size="small" disabled={disabled}>
                  {label}
                </Button>
              </Popconfirm>
            )}
            <Popconfirm
              title={
                engine === 'redis'
                  ? bi(
                      '删除复制关系并将 Redis 从库提升为主库？',
                      'Delete replication and promote the Redis replica?',
                    )
                  : bi(
                      '删除该 MySQL 复制通道？',
                      'Delete this MySQL replication channel?',
                    )
              }
              description={bi(
                '保留从库数据，并回收能确认归属的主库配对记录和防火墙放行。',
                'Keep replica data and remove the associated primary pairing and firewall permissions.',
              )}
              onConfirm={() =>
                actionMutation.mutateAsync({ ...target, action: 'delete' })
              }
            >
              <Button type="link" size="small" danger disabled={disabled}>
                {translate('ui.delete')}
              </Button>
            </Popconfirm>
          </Space>
        );
      },
    },
  ];

  const issues =
    overview.data?.issues?.filter((issue) => issue.engine === activeTab) ?? [];
  const recoveries =
    overview.data?.recoveries?.filter(
      ({ link }) => link.engine === activeTab,
    ) ?? [];

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      <Card>
        {overview.error && (
          <Alert
            type="error"
            showIcon
            message={overview.error.message}
            style={{ marginBottom: SPACING.md }}
          />
        )}
        {issues.length > 0 && (
          <Alert
            type="warning"
            showIcon
            message={bi(
              '部分复制状态不可用',
              'Some replication status is unavailable',
            )}
            description={
              <ul>
                {issues.map((issue, index) => (
                  <li key={index}>
                    {[issue.nodeName, issue.instance, issue.message]
                      .filter(Boolean)
                      .join(' · ')}
                  </li>
                ))}
              </ul>
            }
            style={{ marginBottom: SPACING.md }}
          />
        )}
        {recoveries.length > 0 && (
          <Alert
            type="warning"
            showIcon
            message={bi(
              '历史编排待核对',
              'Previous orchestration needs review',
            )}
            description={recoveries.map(({ key, taskId, link }) => (
              <Flex key={key + taskId} align="center" gap={8} wrap>
                <span>
                  {link.primaryNodeName} ({link.primaryHost}:{link.primaryPort})
                  → {link.replicaNodeName} / {link.replicaInstance}
                  {link.engine === 'mysql' &&
                    ` · ${link.channel || bi('默认通道', 'Default channel')}`}
                </span>
                <Popconfirm
                  title={bi(
                    '确认这条关系由本控制端创建？',
                    'Was this relationship created by this controller?',
                  )}
                  description={bi(
                    '确认后将登记当前关系，数据库配置不变。',
                    'This registers the current relationship and leaves database settings unchanged.',
                  )}
                  onConfirm={() =>
                    recoveryMutation.mutateAsync({ key, taskId })
                  }
                >
                  <Button
                    type="link"
                    size="small"
                    disabled={recoveryMutation.isPending}
                  >
                    {bi('确认补登', 'Confirm registration')}
                  </Button>
                </Popconfirm>
              </Flex>
            ))}
            style={{ marginBottom: SPACING.md }}
          />
        )}
        <Tabs
          activeKey={activeTab}
          onChange={(k) => onTabChange(k === 'redis' ? 'redis' : 'mysql')}
          tabBarExtraContent={
            <Space>
              <Button
                type="primary"
                icon={<Plus size={15} />}
                onClick={
                  activeTab === 'mysql' ? openMysqlModal : openRedisModal
                }
              >
                {bi('添加主从', 'Add Replication')}
              </Button>
              <Button
                icon={<RefreshCw size={15} />}
                loading={overview.isFetching}
                onClick={refreshOverview}
              >
                {translate('ui.refresh_2')}
              </Button>
            </Space>
          }
          items={[
            {
              key: 'mysql',
              label: bi(
                `MySQL 主从复制 (${mysqlLinks.length})`,
                `MySQL Replication (${mysqlLinks.length})`,
              ),
              children: (
                <Table<NodeReplicationLink>
                  rowKey="key"
                  size="middle"
                  loading={overview.isPending}
                  dataSource={mysqlLinks}
                  pagination={false}
                  locale={{
                    emptyText: (
                      <Empty
                        description={bi(
                          '暂无 MySQL 主从复制链路，点击右上角「添加主从」快速配置。',
                          'No MySQL replication links yet. Click "Add Replication" to configure.',
                        )}
                      />
                    ),
                  }}
                  columns={commonColumns('mysql')}
                />
              ),
            },
            {
              key: 'redis',
              label: bi(
                `Redis 主从复制 (${redisLinks.length})`,
                `Redis Replication (${redisLinks.length})`,
              ),
              children: (
                <Table<NodeReplicationLink>
                  rowKey="key"
                  size="middle"
                  loading={overview.isPending}
                  dataSource={redisLinks}
                  pagination={false}
                  locale={{
                    emptyText: (
                      <Empty
                        description={bi(
                          '暂无 Redis 主从复制，点击右上角「添加主从」可一次添加多个从节点。',
                          'No Redis replication yet. Click "Add Replication" to add replicas.',
                        )}
                      />
                    ),
                  }}
                  columns={commonColumns('redis')}
                />
              ),
            },
          ]}
        />
      </Card>

      {/* MySQL 添加主从弹窗 */}
      <Modal
        open={mysqlOpen}
        centered
        title={
          <Space size={8}>
            <Link2 size={17} />
            <span>{bi('添加 MySQL 主从复制', 'Add MySQL Replication')}</span>
          </Space>
        }
        width={640}
        okText={bi('开始搭建', 'Create')}
        confirmLoading={setupMutation.isPending}
        okButtonProps={{
          disabled:
            !mysqlPrimaryNode ||
            !mysqlPrimaryInst ||
            !mysqlPrimaryHost.trim() ||
            !mysqlReplicaNode ||
            !mysqlReplicaInst ||
            !mysqlInstances.some(
              (i) =>
                i.nodeId === mysqlPrimaryNode &&
                i.instanceId === mysqlPrimaryInst &&
                i.running,
            ) ||
            !mysqlInstances.some(
              (i) =>
                i.nodeId === mysqlReplicaNode &&
                i.instanceId === mysqlReplicaInst &&
                i.running,
            ) ||
            (mysqlPrimaryNode !== mysqlReplicaNode && !mysqlReplicaHost.trim()),
        }}
        onOk={() => {
          if (
            !mysqlPrimaryNode ||
            !mysqlPrimaryInst ||
            !mysqlReplicaNode ||
            !mysqlReplicaInst
          )
            return;
          setupMutation.mutate({
            engine: 'mysql',
            primaryNodeId: mysqlPrimaryNode,
            primaryInstance: mysqlPrimaryInst,
            primaryHost: mysqlPrimaryHost.trim(),
            primaryPort: mysqlPrimaryPort,
            enableRemoteAccess: mysqlEnableRemote,
            databases: mysqlDatabases,
            syncExistingData: mysqlSyncExisting,
            readOnly: mysqlReadOnly,
            replicas: [
              {
                nodeId: mysqlReplicaNode,
                instance: mysqlReplicaInst,
                host: mysqlReplicaHost.trim() || undefined,
              },
            ],
          });
        }}
        onCancel={() => setMysqlOpen(false)}
        destroyOnHidden
      >
        <Form
          layout="horizontal"
          labelCol={{ flex: '136px' }}
          wrapperCol={{ flex: '1 1 0' }}
          colon={false}
          style={{ marginTop: 12 }}
        >
          <Form.Item label={bi('选择主库节点', 'Primary Node')} required>
            <Select
              value={mysqlPrimaryNode}
              placeholder={bi('请选择主库节点', 'Select primary node')}
              onChange={(nodeId) => {
                setMysqlPrimaryNode(nodeId);
                const first =
                  mysqlInstances.find(
                    (i) => i.nodeId === nodeId && i.running,
                  ) ?? mysqlInstances.find((i) => i.nodeId === nodeId);
                setMysqlPrimaryInst(first?.instanceId);
                setMysqlPrimaryHost(first?.suggestedHost || '');
                setMysqlPrimaryPort(first?.port || 3306);
                setMysqlDatabases([]);
                if (
                  mysqlReplicaNode === nodeId &&
                  mysqlReplicaInst &&
                  mysqlReplicaInst === first?.instanceId
                ) {
                  const fallback =
                    mysqlInstances.find(
                      (i) =>
                        i.nodeId === nodeId &&
                        i.running &&
                        i.instanceId !== first?.instanceId,
                    ) ??
                    mysqlInstances.find(
                      (i) =>
                        i.nodeId === nodeId &&
                        i.instanceId !== first?.instanceId,
                    );
                  setMysqlReplicaInst(fallback?.instanceId);
                  setMysqlReplicaHost(fallback?.suggestedHost || '');
                }
              }}
              options={mysqlNodes.map((n) => ({ value: n.id, label: n.name }))}
            />
          </Form.Item>
          <Form.Item label={bi('选择主库实例', 'Primary Instance')} required>
            <Select
              value={mysqlPrimaryInst}
              placeholder={bi('请选择主库实例', 'Select primary instance')}
              onChange={(instId) => {
                setMysqlPrimaryInst(instId);
                const found = mysqlPrimaryNodeInstances.find(
                  (i) => i.instanceId === instId,
                );
                if (found) {
                  setMysqlPrimaryHost(found.suggestedHost || '');
                  setMysqlPrimaryPort(found.port || 3306);
                }
                setMysqlDatabases([]);
                if (
                  mysqlReplicaNode === mysqlPrimaryNode &&
                  mysqlReplicaInst === instId
                ) {
                  const fallback = mysqlInstances.find(
                    (i) =>
                      i.nodeId === mysqlReplicaNode && i.instanceId !== instId,
                  );
                  setMysqlReplicaInst(fallback?.instanceId);
                  setMysqlReplicaHost(fallback?.suggestedHost || '');
                }
              }}
              options={mysqlPrimaryNodeInstances.map((i) => ({
                value: i.instanceId,
                disabled: !i.running,
                label: `${i.instanceName || i.instanceId} (${i.version || 'MySQL'})${!i.running ? bi(' [已停止]', ' [Stopped]') : ''}`,
              }))}
            />
          </Form.Item>
          <Form.Item label={bi('主库 IP 与端口', 'Primary IP & Port')} required>
            <Space wrap>
              <Input
                style={{ width: 280 }}
                value={mysqlPrimaryHost}
                onChange={(e) => setMysqlPrimaryHost(e.target.value)}
                placeholder={bi(
                  '自动获取，可手动修改',
                  'Auto-detected, editable',
                )}
              />
              <InputNumber
                min={1}
                max={65535}
                style={{ width: 110 }}
                value={mysqlPrimaryPort}
                onChange={(v) => setMysqlPrimaryPort(v ?? 3306)}
              />
            </Space>
          </Form.Item>
          <Divider style={{ margin: '14px 0' }} />
          <Form.Item label={bi('选择从库节点', 'Replica Node')} required>
            <Select
              value={mysqlReplicaNode}
              placeholder={bi('请选择从库节点', 'Select replica node')}
              onChange={(nodeId) => {
                setMysqlReplicaNode(nodeId);
                const isCandidate = (i: (typeof mysqlInstances)[number]) =>
                  i.nodeId === nodeId &&
                  !(
                    i.nodeId === mysqlPrimaryNode &&
                    i.instanceId === mysqlPrimaryInst
                  );
                const first =
                  mysqlInstances.find((i) => isCandidate(i) && i.running) ??
                  mysqlInstances.find(isCandidate);
                setMysqlReplicaInst(first?.instanceId);
                setMysqlReplicaHost(first?.suggestedHost || '');
              }}
              options={mysqlNodes.map((n) => ({ value: n.id, label: n.name }))}
            />
          </Form.Item>
          <Form.Item label={bi('选择从库实例', 'Replica Instance')} required>
            <Select
              value={mysqlReplicaInst}
              placeholder={bi('请选择从库实例', 'Select replica instance')}
              onChange={(instId) => {
                setMysqlReplicaInst(instId);
                const found = mysqlReplicaNodeInstances.find(
                  (i) => i.instanceId === instId,
                );
                if (found) {
                  setMysqlReplicaHost(found.suggestedHost || '');
                }
              }}
              options={mysqlReplicaNodeInstances.map((i) => ({
                value: i.instanceId,
                disabled: !i.running,
                label: `${i.instanceName || i.instanceId} (${i.version || 'MySQL'})${!i.running ? bi(' [已停止]', ' [Stopped]') : ''}`,
              }))}
            />
          </Form.Item>
          <Form.Item
            label={bi('从库出口 IP', 'Replica IP')}
            required={mysqlPrimaryNode !== mysqlReplicaNode}
          >
            <Input
              style={{ width: 280 }}
              value={mysqlReplicaHost}
              onChange={(e) => setMysqlReplicaHost(e.target.value)}
              placeholder={bi(
                '自动填写，可改成从库实际出口 IP',
                'Auto-filled. Use the actual replica egress IP if different.',
              )}
            />
          </Form.Item>
          <Divider style={{ margin: '14px 0' }} />
          <Form.Item
            label={bi('同步数据库', 'Sync Databases')}
            extra={bi(
              '留空默认同步全部业务数据库，也可按需多选指定数据库',
              'Leave empty to sync all databases, or select specific databases',
            )}
          >
            <Select
              mode="multiple"
              allowClear
              value={mysqlDatabases}
              onChange={setMysqlDatabases}
              placeholder={bi('默认同步全部数据库', 'All databases (default)')}
              options={(selectedMysqlPrimary?.databases ?? []).map((db) => ({
                value: db,
                label: db,
              }))}
            />
          </Form.Item>
          <Form.Item label={bi('从库只读模式', 'Replica Read-Only')}>
            <Space align="center" size={20} wrap>
              <Switch checked={mysqlReadOnly} onChange={setMysqlReadOnly} />
              <Checkbox
                checked={mysqlSyncExisting}
                onChange={(e) => setMysqlSyncExisting(e.target.checked)}
              >
                {bi('同步已有数据', 'Sync existing data')}
              </Checkbox>
              <Checkbox
                checked={mysqlEnableRemote}
                onChange={(e) => setMysqlEnableRemote(e.target.checked)}
              >
                {bi(
                  '自动开启主库远程访问',
                  'Auto-enable primary remote access',
                )}
              </Checkbox>
            </Space>
          </Form.Item>
        </Form>
      </Modal>

      {/* Redis 新建主从复制组弹窗（参考图 1，支持多从节点） */}
      <Modal
        open={redisOpen}
        centered
        title={bi('添加 Redis 主从复制', 'Add Redis Replication')}
        width={640}
        okText={bi('创建', 'Create')}
        confirmLoading={setupMutation.isPending}
        okButtonProps={{
          disabled:
            !redisGroupName.trim() ||
            !selectedRedisPrimary ||
            !selectedRedisPrimary.running ||
            selectedRedisPrimary.passwordConfigured === false ||
            !redisPrimaryHost.trim() ||
            redisReplicaKeys.length === 0 ||
            (whitelistRedis &&
              redisReplicaGroups.some(
                (group) =>
                  group.items.some((item) =>
                    redisReplicaKeys.includes(instKey(item)),
                  ) && !(redisReplicaHosts[group.nodeId] ?? group.host).trim(),
              )),
        }}
        onOk={() => {
          if (!selectedRedisPrimary) return;
          const replicas = redisReplicaKeys
            .map((k) => {
              const [nodeId, instance] = k.split('::');
              const matched = redisInstances.find(
                (i) => i.nodeId === nodeId && i.instanceId === instance,
              );
              return {
                nodeId,
                instance,
                host:
                  (
                    redisReplicaHosts[nodeId] ??
                    (redisPublicTLS
                      ? matched?.publicHost
                      : matched?.suggestedHost)
                  )?.trim() || undefined,
              };
            })
            .filter((r) => r.nodeId && r.instance);
          setupMutation.mutate({
            engine: 'redis',
            name: redisGroupName.trim(),
            primaryNodeId: selectedRedisPrimary.nodeId,
            primaryInstance: selectedRedisPrimary.instanceId,
            primaryHost: redisPrimaryHost.trim(),
            primaryPort: redisPrimaryPort,
            enableRemoteAccess: redisEnableRemote && !redisPublicTLS,
            autoFirewallWhitelist: whitelistRedis,
            publicTLS: redisPublicTLS,
            replaceData: redisReplaceData,
            readOnly: redisReadOnly,
            replicas,
          });
        }}
        onCancel={() => setRedisOpen(false)}
        destroyOnHidden
      >
        <Form
          layout="horizontal"
          labelCol={{ flex: '120px' }}
          wrapperCol={{ flex: '1 1 0' }}
          colon={false}
          style={{ marginTop: 12 }}
        >
          <Form.Item label={bi('主从名称', 'Group Name')} required>
            <Input
              value={redisGroupName}
              onChange={(e) => setRedisGroupName(e.target.value)}
              placeholder={bi(
                '请输入主从复制组名称',
                'Enter replication group name',
              )}
            />
          </Form.Item>
          <Form.Item label={bi('主节点选择', 'Primary Node')} required>
            <Select
              value={redisPrimaryNode}
              placeholder={bi('请选择主节点', 'Select primary node')}
              onChange={(nodeId) => {
                setRedisPrimaryNode(nodeId);
                const candidates = redisInstances.filter(
                  (i) => i.nodeId === nodeId,
                );
                const first =
                  candidates.find((i) => i.running) ?? candidates[0];
                if (first) {
                  setRedisPrimaryInst(first.instanceId);
                  fillRedisPrimary(first, redisPublicTLS);
                  const pk = instKey(first);
                  setRedisReplicaKeys((prev) => prev.filter((k) => k !== pk));
                } else {
                  setRedisPrimaryInst(undefined);
                  fillRedisPrimary(undefined, redisPublicTLS);
                }
              }}
              options={redisNodes.map((n) => ({
                value: n.id,
                label: `${n.host ? `${n.host} - ` : ''}${n.name}${n.count > 1 ? bi(` (${n.count} 个实例)`, ` (${n.count} instances)`) : ''}${redisUpgradeHint(n.id, true)}`,
              }))}
            />
          </Form.Item>
          <Form.Item label={bi('主库实例', 'Primary Instance')} required>
            <Select
              value={redisPrimaryInst}
              disabled={!redisPrimaryNode}
              placeholder={bi(
                '请选择主库实例',
                'Select primary Redis instance',
              )}
              onChange={(instId) => {
                setRedisPrimaryInst(instId);
                const found = redisPrimaryNodeInstances.find(
                  (i) => i.instanceId === instId,
                );
                if (found) {
                  fillRedisPrimary(found, redisPublicTLS);
                  const pk = instKey(found);
                  setRedisReplicaKeys((prev) => prev.filter((k) => k !== pk));
                }
              }}
              options={redisPrimaryNodeInstances.map((i) => ({
                value: i.instanceId,
                disabled: !i.running,
                label: `${i.instanceName || i.instanceId} (:${i.port || 6379} · Redis ${i.version || ''})${!i.running ? bi(' [已停止]', ' [Stopped]') : ''}${i.passwordConfigured === false ? bi(' [无密码]', ' [No Password]') : ''}`,
              }))}
            />
          </Form.Item>
          {selectedRedisPrimary?.passwordConfigured === false && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 14 }}
              message={bi(
                '所选 Redis 主库尚未设置访问密码，主从复制要求必须先为主库配置密码。请先前往该节点的 Redis 实例设置中配置密码后再创建。',
                'Selected Redis primary has no password configured. Please set a Redis password on the primary instance first.',
              )}
            />
          )}
          <Form.Item label={bi('连接方式', 'Transport')}>
            <Select
              value={redisPublicTLS ? 'public-tls' : 'private'}
              options={[
                { value: 'public-tls', label: bi('公网 TLS', 'Public TLS') },
                { value: 'private', label: bi('私网 / VPN', 'Private / VPN') },
              ]}
              onChange={(value) => {
                const usePublicTLS = value === 'public-tls';
                setRedisPublicTLS(usePublicTLS);
                setRedisReplicaHosts({});
                fillRedisPrimary(selectedRedisPrimary, usePublicTLS);
              }}
            />
          </Form.Item>
          <Form.Item label={bi('主库地址', 'Primary Address')} required>
            <Space wrap>
              <Input
                style={{ width: 290 }}
                value={redisPrimaryHost}
                onChange={(e) => setRedisPrimaryHost(e.target.value)}
                placeholder={
                  redisPublicTLS
                    ? bi('主库公网 IPv4', 'Primary public IPv4')
                    : bi(
                        '私网、VPN 或内网域名',
                        'Private, VPN or internal DNS address',
                      )
                }
              />
              <InputNumber
                min={1}
                max={65535}
                style={{ width: 110 }}
                aria-label={
                  redisPublicTLS
                    ? bi('TLS 端口', 'TLS port')
                    : bi('端口', 'Port')
                }
                placeholder={
                  redisPublicTLS ? bi('自动分配', 'Automatic') : undefined
                }
                value={redisPrimaryPort || null}
                onChange={(v) =>
                  setRedisPrimaryPort(v ?? (redisPublicTLS ? 0 : 6379))
                }
                disabled={redisPublicTLS}
              />
            </Space>
          </Form.Item>
          <Form.Item label={bi('可用从节点', 'Available Replicas')} required>
            <div
              style={{
                border: '1px solid rgba(128,128,128,0.2)',
                borderRadius: 8,
                padding: '10px 12px',
                maxHeight: 220,
                overflowY: 'auto',
              }}
            >
              {redisReplicaGroups.length === 0 ? (
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {bi(
                    '暂无其他可用的 Redis 节点实例',
                    'No other Redis instances available',
                  )}
                </Typography.Text>
              ) : (
                <Checkbox.Group
                  style={{ width: '100%' }}
                  value={redisReplicaKeys}
                  onChange={(vals) => setRedisReplicaKeys(vals as string[])}
                >
                  <Space
                    direction="vertical"
                    style={{ width: '100%' }}
                    size={10}
                  >
                    {redisReplicaGroups.map((group) => (
                      <div key={group.nodeId} style={{ width: '100%' }}>
                        <Typography.Text
                          type="secondary"
                          style={{
                            fontSize: 12,
                            display: 'block',
                            marginBottom: 4,
                          }}
                        >
                          {group.host ? `${group.host} – ` : ''}
                          {group.nodeName}
                          {redisUpgradeHint(group.nodeId, false)}
                        </Typography.Text>
                        {whitelistRedis &&
                          group.items.some((i) =>
                            redisReplicaKeys.includes(instKey(i)),
                          ) && (
                            <Input
                              size="small"
                              aria-label={bi(
                                '从库出口 IP',
                                'Replica egress IP',
                              )}
                              placeholder={
                                redisPublicTLS
                                  ? bi(
                                      '从库公网出口 IPv4',
                                      'Replica public egress IPv4',
                                    )
                                  : bi(
                                      '私网或 VPN 出口 IP',
                                      'Private or VPN egress IP',
                                    )
                              }
                              value={
                                redisReplicaHosts[group.nodeId] ?? group.host
                              }
                              onChange={(e) =>
                                setRedisReplicaHosts((current) => ({
                                  ...current,
                                  [group.nodeId]: e.target.value,
                                }))
                              }
                            />
                          )}
                        <Space
                          direction="vertical"
                          style={{ width: '100%', paddingLeft: 4 }}
                          size={6}
                        >
                          {group.items.map((i) => (
                            <Flex
                              key={instKey(i)}
                              justify="space-between"
                              align="center"
                              style={{ width: '100%' }}
                            >
                              <Checkbox
                                value={instKey(i)}
                                disabled={!i.running}
                              >
                                <Space size={6}>
                                  <span>{i.instanceName || i.instanceId}</span>
                                  <Typography.Text
                                    type="secondary"
                                    style={{ fontSize: 12 }}
                                  >
                                    :{i.port || 6379}
                                  </Typography.Text>
                                </Space>
                              </Checkbox>
                              <Space size={4}>
                                {i.role === 'replica' && (
                                  <Tag color="orange" style={{ margin: 0 }}>
                                    {bi('已是从库', 'Replica')}
                                  </Tag>
                                )}
                                <Tag
                                  color={i.running ? 'success' : 'default'}
                                  style={{ margin: 0 }}
                                >
                                  Redis {i.version || ''}
                                  {!i.running
                                    ? bi(' · 已停止', ' · Stopped')
                                    : ''}
                                </Tag>
                              </Space>
                            </Flex>
                          ))}
                        </Space>
                      </div>
                    ))}
                  </Space>
                </Checkbox.Group>
              )}
            </div>
          </Form.Item>
          <Form.Item label={bi('从库只读模式', 'Replica Read-Only')}>
            <Space align="center" size={20} wrap>
              <Switch checked={redisReadOnly} onChange={setRedisReadOnly} />
              {!redisPublicTLS && (
                <Checkbox
                  checked={redisEnableRemote}
                  onChange={(e) => setRedisEnableRemote(e.target.checked)}
                >
                  {bi(
                    '自动开启主库远程访问',
                    'Auto-enable primary remote access',
                  )}
                </Checkbox>
              )}
              <Checkbox
                checked={whitelistRedis}
                disabled={redisPublicTLS}
                onChange={(e) => setRedisAutoFirewall(e.target.checked)}
              >
                {bi(
                  '自动放行从节点防火墙白名单',
                  'Auto-whitelist replicas in firewall',
                )}
              </Checkbox>
            </Space>
          </Form.Item>
          <Form.Item label={bi('数据替换', 'Data Replacement')}>
            <Checkbox
              checked={redisReplaceData}
              onChange={(e) => setRedisReplaceData(e.target.checked)}
            >
              {bi(
                '确认全量同步可替换所选从库已有数据',
                'Allow full sync to replace existing data on selected replicas',
              )}
            </Checkbox>
          </Form.Item>
          <Form.Item label=" " style={{ marginBottom: 0 }}>
            <Typography.Text
              type="secondary"
              style={{ fontSize: 12, lineHeight: 1.8, display: 'block' }}
            >
              •{' '}
              {redisPublicTLS
                ? bi(
                    '首次启用公网 TLS 会短暂重启主库，创建独立 TLS 端口和防火墙白名单。',
                    'First-time public TLS setup briefly restarts the primary to create a dedicated TLS port and firewall allowlist.',
                  )
                : bi(
                    '复制使用独立账号。请使用私网或加密 VPN 地址。',
                    'Replication uses a dedicated account. Use a private or encrypted VPN address.',
                  )}
              <br />•{' '}
              {redisPrimaryPort > 0
                ? bi(
                    `请确保主节点防火墙与安全组已放行 ${redisPrimaryPort} 端口，允许从节点访问`,
                    `Ensure port ${redisPrimaryPort} is open on the primary firewall/security group for replicas`,
                  )
                : bi(
                    '请确保主节点防火墙与安全组已放行自动分配的 TLS 端口，允许从节点访问',
                    'Ensure the automatically assigned TLS port is open on the primary firewall/security group for replicas',
                  )}
              <br />•{' '}
              {bi(
                '支持一次勾选多个从节点组成主从复制组',
                'Select one or more replicas to form a Redis replication group',
              )}
            </Typography.Text>
          </Form.Item>
        </Form>
      </Modal>

      <TaskDrawer
        taskId={taskId}
        title={bi('跨节点主从复制编排', 'Cross-Node Replication Setup')}
        open={Boolean(taskId)}
        forceLocal
        onClose={() => setTaskId(null)}
        onSettled={refreshOverview}
      />
    </Space>
  );
}
