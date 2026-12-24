import { bi, t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Descriptions,
  Divider,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Segmented,
  Select,
  Skeleton,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
  theme,
} from 'antd';
import {
  ArrowRightLeft,
  Copy,
  KeyRound,
  Link2,
  RefreshCw,
  Server,
  ShieldAlert,
  ShieldCheck,
  Unlink,
} from 'lucide-react';
import copy from 'copy-to-clipboard';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  createRedisPairingToken,
  inspectRedisPairingToken,
  joinRedisReplica,
  redisReplicationStatus,
  revealRedisPairingToken,
  setRedisReplicaReadOnly,
  type RedisReplicaPeer,
} from '../../api/database';
import {
  getRedisReplicationPublicHost,
  migrateRedisReplicationTLS,
  REDIS_PUBLIC_TLS_CAPABILITY,
  runNodeReplicationAction,
} from '../../api/node';
import { useIsAdmin } from '../../stores/auth';
import { useNodeStore } from '../../stores/node';
import { SPACING } from '../../styles/tokens';
import TaskDrawer from '../../components/TaskDrawer';

export default function RedisReplicationPanel({
  id,
  running,
  onChanged,
}: {
  id: string;
  running: boolean;
  onChanged: () => void;
}) {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const client = useQueryClient();
  const nodeId = useNodeStore((s) => s.activeNodeId);
  const nodePublicTLS = useNodeStore((s) =>
    s.nodes
      .find((node) => node.id === nodeId)
      ?.summary?.capabilities?.includes(REDIS_PUBLIC_TLS_CAPABILITY),
  );
  const isAdmin = useIsAdmin();

  const [pairModalOpen, setPairModalOpen] = useState(false);
  const [joinModalOpen, setJoinModalOpen] = useState(false);

  const [pairPublicTLS, setPairPublicTLS] = useState(false);
  const [pairHostInput, setPairHostInput] = useState<string>();
  const [pairPort, setPairPort] = useState<number | null>(null);
  const [enableRemote, setEnableRemote] = useState(false);
  const [replicaIPs, setReplicaIPs] = useState('');
  const [pairDetailsOpen, setPairDetailsOpen] = useState(false);
  const [migrationOpen, setMigrationOpen] = useState(false);
  const [migrationHostInput, setMigrationHostInput] = useState<string>();
  const [confirmMigration, setConfirmMigration] = useState(false);
  const [migrationTask, setMigrationTask] = useState<string | null>(null);
  const [migrationTaskOpen, setMigrationTaskOpen] = useState(false);

  const [joinMode, setJoinMode] = useState<'token' | 'manual'>('token');
  const [joinToken, setJoinToken] = useState('');
  const [tokenPreview, setTokenPreview] = useState<{
    host: string;
    port: number;
    hasPassword: boolean;
  } | null>(null);
  const [manualHost, setManualHost] = useState('');
  const [manualPort, setManualPort] = useState<number>(6379);
  const [manualUser, setManualUser] = useState('');
  const [replaceData, setReplaceData] = useState(false);
  const [manualPassword, setManualPassword] = useState('');
  const [readOnly, setReadOnly] = useState(true);

  const queryKey = ['redis-replication', id, nodeId];
  const query = useQuery({
    queryKey,
    queryFn: ({ signal }) => redisReplicationStatus(id, signal),
    refetchInterval: running ? 5000 : false,
  });

  const boundTLSHost = query.data?.replicationTlsHost;
  const publicHostQuery = useQuery({
    queryKey: ['redis-replication-public-host', nodeId],
    enabled:
      isAdmin &&
      (migrationOpen || (pairModalOpen && pairPublicTLS && !boundTLSHost)),
    queryFn: ({ signal }) => getRedisReplicationPublicHost(nodeId, signal),
    staleTime: 30_000,
    retry: false,
  });
  const pairHost =
    pairHostInput ??
    (pairPublicTLS
      ? boundTLSHost || publicHostQuery.data?.host || ''
      : (!query.data?.savedPairingPublicTLS && query.data?.savedPairingHost) ||
        '');

  const revealMutation = useMutation({
    mutationFn: () => revealRedisPairingToken(id),
  });

  const openPairDetails = () => {
    setPairDetailsOpen(true);
    revealMutation.mutate();
  };

  const pairPeers = replicaIPs.split(/[\s,]+/).filter(Boolean);
  const pairMutation = useMutation({
    mutationFn: () =>
      createRedisPairingToken(id, {
        host: pairHost.trim(),
        port: pairPublicTLS ? 0 : (pairPort ?? (query.data?.port || 6379)),
        enableRemoteAccess: !pairPublicTLS && enableRemote,
        replicaIps: pairPeers,
        publicTLS: pairPublicTLS,
      }),
    onSuccess: () => {
      setPairModalOpen(false);
      openPairDetails();
      void client.invalidateQueries({ queryKey });
      onChanged();
      void message.success(
        bi('Redis 主从配对码已生成', 'Redis pairing token generated'),
      );
    },
  });

  const migrationHost = migrationHostInput ?? publicHostQuery.data?.host ?? '';
  const migrationMutation = useMutation({
    mutationFn: (host: string) =>
      migrateRedisReplicationTLS({
        nodeId,
        instance: id,
        currentHost: boundTLSHost ?? '',
        host,
        replaceData: confirmMigration,
      }),
    onSuccess: ({ taskId }, host) => {
      setMigrationHostInput(host);
      setMigrationOpen(false);
      setMigrationTask(taskId);
      setMigrationTaskOpen(true);
    },
  });

  const inspectMutation = useMutation({
    mutationFn: () => inspectRedisPairingToken(id, joinToken.trim()),
    onSuccess: (res) => setTokenPreview(res),
  });

  const joinMutation = useMutation({
    mutationFn: () =>
      joinMode === 'token'
        ? joinRedisReplica(id, {
            token: joinToken.trim(),
            readOnly,
            replaceData,
          })
        : joinRedisReplica(id, {
            host: manualHost.trim(),
            port: manualPort,
            username: manualUser.trim(),
            password: manualPassword,
            readOnly,
            replaceData,
          }),
    onSuccess: (next) => {
      client.setQueryData(queryKey, next);
      setJoinModalOpen(false);
      setJoinToken('');
      setTokenPreview(null);
      setManualPassword('');
      onChanged();
      void message.success(
        !next.running
          ? bi(
              '配置已保存，启动后开始同步',
              'Saved. Start Redis to begin synchronization.',
            )
          : next.stateKnown &&
              next.masterLinkStatus === 'up' &&
              !next.masterSyncInProgress
            ? bi('已接入 Redis 主从复制', 'Connected to Redis primary')
            : bi(
                '配置已应用，等待复制链路和初始同步',
                'Configured. Waiting for the replication link and initial sync.',
              ),
      );
    },
  });

  const promoteMutation = useMutation({
    mutationFn: () =>
      runNodeReplicationAction({
        engine: 'redis',
        nodeId,
        instance: id,
        action: 'delete',
      }),
    onSuccess: (result) => {
      void client.invalidateQueries({ queryKey });
      onChanged();
      if (result?.cleanupSkipped) {
        void message.warning(translate('ui.repl_cleanup_skipped'));
        return;
      }
      void message.success(
        running
          ? bi('已断开复制并提升为主库', 'Disconnected and promoted to primary')
          : bi(
              '升主配置已保存，启动后生效',
              'Promotion saved. It takes effect at startup.',
            ),
      );
    },
  });

  const readOnlyMutation = useMutation({
    mutationFn: (nextReadOnly: boolean) =>
      setRedisReplicaReadOnly(id, nextReadOnly),
    onSuccess: (next) => {
      client.setQueryData(queryKey, next);
      void message.success(
        !next.running
          ? bi(
              '只读配置已保存，启动后生效',
              'Read-only setting saved. It takes effect at startup.',
            )
          : next.slaveReadOnly
            ? bi('已开启从库只读模式', 'Replica read-only enabled')
            : bi('已切换为从库可写模式', 'Replica set to writable'),
      );
    },
  });

  if (query.isPending) {
    return <Skeleton active paragraph={{ rows: 6 }} />;
  }

  const status = query.data;
  if (!status) {
    return (
      <Alert
        type="error"
        showIcon
        message={bi('无法获取 Redis 复制状态', 'Failed to load Redis status')}
      />
    );
  }

  const isReplica = status.stateKnown
    ? status.role === 'slave'
    : Boolean(status.configuredReplicaHost);
  const isPrimary = !isReplica && status.connectedSlaves > 0;
  const linkUp =
    status.masterLinkStatus === 'up' && !status.masterSyncInProgress;
  const passwordReady = status.passwordConfigured;
  const hasSavedPairing = status.hasSavedPairing;
  const pairTLSAvailable = status.publicTLSSupported || nodePublicTLS;
  const requirePairPeers =
    pairPublicTLS || (enableRemote && !status.remoteAccess);

  const fillPairTransport = (publicTLS: boolean) => {
    const savedForMode =
      hasSavedPairing && Boolean(status.savedPairingPublicTLS) === publicTLS;
    const savedPort = savedForMode ? status.savedPairingPort : undefined;
    setPairPublicTLS(publicTLS);
    setPairHostInput(undefined);
    setPairPort(
      publicTLS
        ? status.replicationTlsPort || savedPort || null
        : savedPort || status.port || 6379,
    );
    setReplicaIPs('');
    setEnableRemote(false);
  };

  const openPairModal = () => {
    fillPairTransport(
      Boolean(pairTLSAvailable && status.savedPairingPublicTLS),
    );
    setPairDetailsOpen(false);
    setPairModalOpen(true);
  };

  const pairActions = (
    <Space wrap>
      <Button
        size={isPrimary ? 'small' : undefined}
        type="primary"
        icon={<KeyRound size={14} />}
        disabled={
          !isAdmin || (!hasSavedPairing && (!running || !passwordReady))
        }
        onClick={hasSavedPairing ? openPairDetails : openPairModal}
      >
        {hasSavedPairing
          ? bi('查看配对码', 'View Pairing Token')
          : bi('生成主从配对码', 'Generate Pairing Token')}
      </Button>
      {hasSavedPairing && (
        <Button
          size={isPrimary ? 'small' : undefined}
          disabled={!isAdmin || !running || !passwordReady}
          onClick={openPairModal}
        >
          {bi('重新生成', 'Regenerate')}
        </Button>
      )}
      {boundTLSHost && (
        <Button
          size={isPrimary ? 'small' : undefined}
          disabled={!isAdmin || !running}
          onClick={() => {
            setMigrationHostInput(undefined);
            setConfirmMigration(false);
            setMigrationOpen(true);
          }}
        >
          {bi('变更 TLS 主库 IP', 'Change TLS Primary IP')}
        </Button>
      )}
    </Space>
  );

  const openJoinModal = () => {
    setJoinToken('');
    setTokenPreview(null);
    setManualHost(status.configuredReplicaHost || status.masterHost || '');
    setManualPort(status.configuredReplicaPort || status.masterPort || 6379);
    setManualPassword('');
    setReadOnly(true);
    setManualUser('');
    setReplaceData(false);
    setJoinModalOpen(true);
  };

  return (
    <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
      {status.statusError && (
        <Alert type="warning" showIcon message={status.statusError} />
      )}
      {/* 顶部状态总览卡片 */}
      <Card
        size="small"
        style={{
          borderRadius: 12,
          background: token.colorFillAlter,
          borderColor: token.colorBorderSecondary,
        }}
        styles={{ body: { padding: '14px 16px' } }}
      >
        <Flex align="flex-start" justify="space-between" gap={12}>
          <Flex align="center" gap={12} style={{ minWidth: 0, flex: 1 }}>
            <div
              style={{
                width: 36,
                height: 36,
                borderRadius: 10,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                flexShrink: 0,
                background: isReplica
                  ? 'rgba(114, 46, 209, 0.12)'
                  : isPrimary
                    ? 'rgba(22, 119, 255, 0.12)'
                    : 'rgba(128, 128, 136, 0.12)',
                color: isReplica
                  ? '#722ed1'
                  : isPrimary
                    ? token.colorPrimary
                    : token.colorTextSecondary,
              }}
            >
              {isReplica ? <ArrowRightLeft size={18} /> : <Server size={18} />}
            </div>
            <div style={{ minWidth: 0 }}>
              <Flex align="center" gap={8} wrap="wrap">
                <Typography.Text strong style={{ fontSize: 15 }}>
                  {isReplica
                    ? bi('从库模式 (Replica)', 'Replica Mode')
                    : isPrimary
                      ? bi('主库模式 (Primary)', 'Primary Mode')
                      : status.stateKnown
                        ? bi('单机模式 (Standalone)', 'Standalone Mode')
                        : status.running
                          ? bi('状态未知', 'Status unknown')
                          : bi('实例已停止', 'Instance stopped')}
                </Typography.Text>
                <Tag
                  color={isReplica ? 'purple' : isPrimary ? 'blue' : 'default'}
                  style={{ margin: 0 }}
                >
                  :{status.port || 6379}
                </Tag>
                <Tag
                  color={status.remoteAccess ? 'success' : 'default'}
                  style={{ margin: 0 }}
                >
                  {status.remoteAccess
                    ? bi('远程访问已开启', 'Remote Access On')
                    : bi('仅本机访问', 'Local Only')}
                </Tag>
                <Tag
                  icon={
                    passwordReady ? (
                      <ShieldCheck
                        size={12}
                        style={{ verticalAlign: -2, marginRight: 4 }}
                      />
                    ) : (
                      <ShieldAlert
                        size={12}
                        style={{ verticalAlign: -2, marginRight: 4 }}
                      />
                    )
                  }
                  color={passwordReady ? 'success' : 'warning'}
                  style={{ margin: 0 }}
                >
                  {passwordReady
                    ? bi('密码已配置', 'Password Set')
                    : bi('无密码', 'No Password')}
                </Tag>
              </Flex>
              <Typography.Text
                type="secondary"
                style={{ fontSize: 12, display: 'block', marginTop: 2 }}
              >
                {isReplica
                  ? bi(
                      `当前同步自 ${status.masterHost || status.configuredReplicaHost}:${status.masterPort || status.configuredReplicaPort}`,
                      `Replicating from ${status.masterHost || status.configuredReplicaHost}:${status.masterPort || status.configuredReplicaPort}`,
                    )
                  : isPrimary
                    ? bi(
                        `已连接 ${status.connectedSlaves} 个从库 · 主库复制偏移 ${status.masterReplOffset}`,
                        `${status.connectedSlaves} replica(s) connected · Offset ${status.masterReplOffset}`,
                      )
                    : bi(
                        '当前未加入任何主从复制拓扑，可作为主库生成配对码，或作为从库接入其他主库。',
                        'Not part of any replication topology yet. Generate a pairing token or join an existing primary.',
                      )}
              </Typography.Text>
            </div>
          </Flex>

          <Button
            icon={<RefreshCw size={14} />}
            loading={query.isFetching}
            style={{ flexShrink: 0 }}
            onClick={() => void query.refetch()}
          >
            {translate('ui.refresh_2')}
          </Button>
        </Flex>
      </Card>

      {!running && (
        <Alert
          type="warning"
          showIcon
          message={bi(
            'Redis 实例当前未运行，请先启动服务后再配置主从复制。',
            'Redis instance is stopped. Start the service before configuring replication.',
          )}
        />
      )}

      {!passwordReady && !isReplica && (
        <Alert
          type="warning"
          showIcon
          message={bi(
            '为保障数据安全，Redis 主从复制要求主库必须先设置访问密码。请先在左侧「密码」或配置中为当前实例设置密码后再生成配对码。',
            'Redis replication requires an access password on the primary. Please configure a password for this instance first.',
          )}
        />
      )}

      {/* 角色自适应主体内容 */}
      {isReplica ? (
        <Card
          size="small"
          title={bi('主从同步状态', 'Replication Link Status')}
          extra={
            <Space size={8}>
              <Button
                size="small"
                icon={<Link2 size={13} />}
                disabled={!running}
                onClick={openJoinModal}
              >
                {bi('更换主库', 'Change Primary')}
              </Button>
              <Popconfirm
                title={bi(
                  '确认断开主从复制并提升为主库？',
                  'Disconnect replication and promote to primary?',
                )}
                description={bi(
                  '将执行 REPLICAOF NO ONE 并清理持久化配置，实例恢复可写。',
                  'Runs REPLICAOF NO ONE, removes persisted replicaof config, and restores writes.',
                )}
                okButtonProps={{ danger: true }}
                onConfirm={() => promoteMutation.mutate()}
              >
                <Button
                  size="small"
                  danger
                  icon={<Unlink size={13} />}
                  disabled={!isAdmin}
                  loading={promoteMutation.isPending}
                >
                  {bi('断开并升为主库', 'Promote to Primary')}
                </Button>
              </Popconfirm>
            </Space>
          }
          style={{ borderRadius: 12 }}
        >
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))',
              gap: 12,
            }}
          >
            <div
              style={{
                padding: '12px 14px',
                borderRadius: 10,
                background: token.colorFillAlter,
              }}
            >
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {bi('链路状态', 'Link Status')}
              </Typography.Text>
              <div style={{ marginTop: 6 }}>
                <Tag
                  color={linkUp ? 'success' : 'error'}
                  style={{ margin: 0, fontSize: 13, padding: '2px 10px' }}
                >
                  {linkUp
                    ? bi('同步正常 (up)', 'Connected (up)')
                    : status.masterSyncInProgress
                      ? bi('初始同步中', 'Initial sync')
                      : !status.running
                        ? bi('等待实例启动', 'Waiting for startup')
                        : !status.stateKnown
                          ? bi('状态未知', 'Status unknown')
                          : status.masterLinkStatus ||
                            bi('已断开', 'Disconnected')}
                </Tag>
              </div>
            </div>

            <div
              style={{
                padding: '12px 14px',
                borderRadius: 10,
                background: token.colorFillAlter,
              }}
            >
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {bi('目标主库', 'Primary Endpoint')}
              </Typography.Text>
              <div style={{ marginTop: 6 }}>
                <Typography.Text code style={{ fontSize: 13 }}>
                  {status.masterHost || status.configuredReplicaHost}:
                  {status.masterPort || status.configuredReplicaPort}
                </Typography.Text>
              </div>
            </div>

            <div
              style={{
                padding: '12px 14px',
                borderRadius: 10,
                background: token.colorFillAlter,
              }}
            >
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {bi('最近通信 / 同步中', 'Last I/O / Syncing')}
              </Typography.Text>
              <div style={{ marginTop: 6, fontSize: 14, fontWeight: 500 }}>
                {status.masterLastIOSeconds >= 0
                  ? `${status.masterLastIOSeconds}s`
                  : '—'}
                {status.masterSyncInProgress && (
                  <Tag color="processing" style={{ marginLeft: 8 }}>
                    {bi('全量同步中', 'Syncing')}
                  </Tag>
                )}
              </div>
            </div>

            <div
              style={{
                padding: '12px 14px',
                borderRadius: 10,
                background: token.colorFillAlter,
              }}
            >
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {bi('从库只读 / 复制偏移', 'Read-Only / Offset')}
              </Typography.Text>
              <Flex align="center" gap={8} style={{ marginTop: 6 }}>
                <Switch
                  size="small"
                  checked={status.slaveReadOnly}
                  loading={readOnlyMutation.isPending}
                  checkedChildren={bi('只读', 'RO')}
                  unCheckedChildren={bi('可写', 'RW')}
                  onChange={(checked) => readOnlyMutation.mutate(checked)}
                />
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {status.slaveReplOffset}
                </Typography.Text>
              </Flex>
            </div>
          </div>
        </Card>
      ) : isPrimary ? (
        <Card
          size="small"
          title={bi(
            `已连接从库 (${status.connectedSlaves})`,
            `Connected Replicas (${status.connectedSlaves})`,
          )}
          extra={pairActions}
          style={{ borderRadius: 12 }}
        >
          <Table<RedisReplicaPeer>
            size="small"
            rowKey="id"
            pagination={false}
            dataSource={status.slaves}
            columns={[
              { title: 'ID', dataIndex: 'id', width: 90 },
              {
                title: bi('从库地址', 'Replica IP'),
                dataIndex: 'ip',
                render: (v: string) => (
                  <Typography.Text code>{v}</Typography.Text>
                ),
              },
              { title: bi('端口', 'Port'), dataIndex: 'port', width: 90 },
              {
                title: bi('状态', 'State'),
                dataIndex: 'state',
                width: 110,
                render: (v: string) => (
                  <Tag color={v === 'online' ? 'success' : 'warning'}>{v}</Tag>
                ),
              },
              {
                title: bi('复制偏移', 'Offset'),
                dataIndex: 'offset',
                width: 130,
              },
              {
                title: bi('延迟', 'Lag'),
                dataIndex: 'lag',
                width: 90,
                render: (v: number) => `${v}s`,
              },
            ]}
          />
        </Card>
      ) : (
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))',
            gap: 14,
          }}
        >
          <Card
            size="small"
            style={{ borderRadius: 12 }}
            styles={{ body: { padding: 18 } }}
          >
            <Flex
              vertical
              justify="space-between"
              gap={12}
              style={{ height: '100%' }}
            >
              <div>
                <Flex align="center" gap={8} style={{ marginBottom: 6 }}>
                  <KeyRound size={16} color={token.colorPrimary} />
                  <Typography.Text strong>
                    {bi('作为主库（Primary）', 'Act as Primary')}
                  </Typography.Text>
                </Flex>
                <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                  {bi(
                    '生成加密配对码，在从库实例粘贴即可一键建立主从同步，无需手动明文传递密码。',
                    'Generate an encrypted pairing token for replicas to join with one click without exposing raw passwords.',
                  )}
                </Typography.Text>
              </div>
              <div>{pairActions}</div>
            </Flex>
          </Card>

          <Card
            size="small"
            style={{ borderRadius: 12 }}
            styles={{ body: { padding: 18 } }}
          >
            <Flex
              vertical
              justify="space-between"
              gap={12}
              style={{ height: '100%' }}
            >
              <div>
                <Flex align="center" gap={8} style={{ marginBottom: 6 }}>
                  <Link2 size={16} color="#722ed1" />
                  <Typography.Text strong>
                    {bi('作为从库（Replica）', 'Act as Replica')}
                  </Typography.Text>
                </Flex>
                <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                  {bi(
                    '粘贴主库配对码或手动输入主库地址与密码，自动测试连通性、实时生效并写入 redis.conf 持久化。',
                    'Paste a primary pairing token or enter host & password to verify, apply live, and persist to redis.conf.',
                  )}
                </Typography.Text>
              </div>
              <div>
                <Button
                  icon={<Link2 size={14} />}
                  disabled={!running}
                  onClick={openJoinModal}
                >
                  {bi('接入主库', 'Join Primary')}
                </Button>
              </div>
            </Flex>
          </Card>
        </div>
      )}

      <Modal
        open={pairModalOpen}
        centered
        title={bi('生成 Redis 主从配对码', 'Generate Redis Pairing Token')}
        width={560}
        okText={bi('生成配对码', 'Generate')}
        confirmLoading={pairMutation.isPending}
        okButtonProps={{
          disabled:
            !isAdmin ||
            !pairHost.trim() ||
            !passwordReady ||
            !status.running ||
            (pairPublicTLS &&
              (!pairTLSAvailable ||
                Boolean(boundTLSHost && boundTLSHost !== pairHost.trim()))) ||
            (requirePairPeers && pairPeers.length === 0),
        }}
        onOk={() => pairMutation.mutate()}
        onCancel={() => setPairModalOpen(false)}
        destroyOnHidden
      >
        <Form
          layout="horizontal"
          labelCol={{ flex: '120px' }}
          wrapperCol={{ flex: '1 1 0' }}
          colon={false}
          style={{ marginTop: 12 }}
        >
          <Form.Item label={bi('连接方式', 'Transport')}>
            <Select
              value={pairPublicTLS ? 'public-tls' : 'private'}
              disabled={pairMutation.isPending}
              options={[
                { value: 'private', label: bi('私网 / VPN', 'Private / VPN') },
                {
                  value: 'public-tls',
                  label: pairTLSAvailable
                    ? bi('公网 TLS', 'Public TLS')
                    : bi(
                        '公网 TLS（节点需升级）',
                        'Public TLS (node upgrade required)',
                      ),
                  disabled: !pairTLSAvailable,
                },
              ]}
              onChange={(value) => fillPairTransport(value === 'public-tls')}
            />
          </Form.Item>
          <Form.Item label={bi('主库连接地址', 'Primary Host')} required>
            <Input
              value={pairHost}
              onChange={(e) => setPairHostInput(e.target.value)}
              placeholder={
                pairPublicTLS
                  ? publicHostQuery.isFetching
                    ? bi(
                        '正在获取公网 IPv4，可手动填写',
                        'Detecting public IPv4. You can enter it manually.',
                      )
                    : bi('主库公网 IPv4', 'Primary public IPv4')
                  : bi(
                      '私网、VPN 或内网域名',
                      'Private, VPN or internal DNS address',
                    )
              }
            />
          </Form.Item>
          {pairPublicTLS ? (
            <Form.Item label={bi('TLS 端口', 'TLS Port')}>
              <Typography.Text>
                {status.replicationTlsPort ||
                  bi('自动分配', 'Assigned automatically')}
              </Typography.Text>
            </Form.Item>
          ) : (
            <>
              <Form.Item label={bi('主库端口', 'Primary Port')} required>
                <InputNumber
                  min={1}
                  max={65535}
                  style={{ width: 140 }}
                  value={pairPort ?? (status.port || 6379)}
                  onChange={setPairPort}
                />
              </Form.Item>
              <Form.Item label={bi('开启远程访问', 'Remote Access')}>
                <Switch checked={enableRemote} onChange={setEnableRemote} />
              </Form.Item>
            </>
          )}
          <Form.Item
            label={bi('从库白名单', 'Replica Allowlist')}
            required={requirePairPeers}
            extra={
              pairPublicTLS
                ? bi(
                    '填写从库公网出口 IPv4，多个地址用逗号或空格分隔。',
                    'Enter replica public egress IPv4 addresses separated by commas or spaces.',
                  )
                : bi(
                    '填写从库的私网或 VPN 出口 IP，新增远程访问时必填。已配置的来源会保留。',
                    'Enter private or VPN egress IPs. Existing allowed sources are preserved.',
                  )
            }
          >
            <Input
              value={replicaIPs}
              onChange={(e) => setReplicaIPs(e.target.value)}
            />
          </Form.Item>
          {pairPublicTLS && (
            <Typography.Text type="secondary">
              {boundTLSHost && boundTLSHost !== pairHost.trim()
                ? bi(
                    '已绑定其他公网 IP，请使用「变更 TLS 主库 IP」切换。',
                    'Use Change TLS Primary IP to switch the bound address.',
                  )
                : bi(
                    '首次启用会短暂重启主库并创建独立 TLS 端口。请在从库粘贴配对码接入。',
                    'First-time setup briefly restarts the primary to create a dedicated TLS port. Use the token to join the replica.',
                  )}
            </Typography.Text>
          )}
        </Form>
      </Modal>

      <Modal
        open={pairDetailsOpen}
        centered
        title={bi('查看 Redis 主从配对码', 'Redis Pairing Token')}
        width={560}
        onCancel={() => {
          setPairDetailsOpen(false);
          revealMutation.reset();
        }}
        footer={[
          <Button
            key="close"
            onClick={() => {
              setPairDetailsOpen(false);
              revealMutation.reset();
            }}
          >
            {bi('关闭', 'Close')}
          </Button>,
          <Button
            key="copy"
            type="primary"
            icon={<Copy size={14} />}
            disabled={!revealMutation.data}
            onClick={() => {
              if (revealMutation.data && copy(revealMutation.data.token)) {
                void message.success(
                  bi('配对码已复制', 'Pairing token copied'),
                );
              }
            }}
          >
            {bi('复制配对码', 'Copy Token')}
          </Button>,
        ]}
        destroyOnHidden
      >
        {revealMutation.isPending && (
          <Skeleton active paragraph={{ rows: 4 }} />
        )}
        {revealMutation.error && (
          <Alert type="error" showIcon message={revealMutation.error.message} />
        )}
        {revealMutation.data && (
          <Descriptions column={1} size="small">
            <Descriptions.Item label={bi('连接方式', 'Transport')}>
              {(revealMutation.data.publicTLS ?? status.savedPairingPublicTLS)
                ? bi('公网 TLS', 'Public TLS')
                : bi('私网 / VPN', 'Private / VPN')}
            </Descriptions.Item>
            <Descriptions.Item label={bi('主库地址', 'Primary Address')}>
              {revealMutation.data.host ?? status.savedPairingHost}
            </Descriptions.Item>
            <Descriptions.Item
              label={
                (revealMutation.data.publicTLS ?? status.savedPairingPublicTLS)
                  ? bi('TLS 端口', 'TLS Port')
                  : bi('主库端口', 'Primary Port')
              }
            >
              {revealMutation.data.port ?? status.savedPairingPort}
            </Descriptions.Item>
            <Descriptions.Item label={bi('从库白名单', 'Replica Allowlist')}>
              {revealMutation.data.allowlist
                ? revealMutation.data.allowlist.join(', ') ||
                  bi('未配置', 'Not configured')
                : bi(
                    '当前节点未返回白名单',
                    'Allowlist unavailable on this node',
                  )}
            </Descriptions.Item>
            <Descriptions.Item label={bi('配对码', 'Pairing Token')}>
              <Input.TextArea
                readOnly
                rows={4}
                value={revealMutation.data.token}
                style={{ fontFamily: 'monospace', fontSize: 12 }}
              />
            </Descriptions.Item>
          </Descriptions>
        )}
      </Modal>

      <Modal
        open={migrationOpen}
        centered
        title={bi('变更 Redis TLS 主库 IP', 'Change Redis TLS Primary IP')}
        width={560}
        okText={bi('提交迁移', 'Submit Migration')}
        confirmLoading={migrationMutation.isPending}
        okButtonProps={{ disabled: !confirmMigration || !migrationHost.trim() }}
        onOk={() => migrationMutation.mutate(migrationHost.trim())}
        onCancel={() => setMigrationOpen(false)}
        destroyOnHidden
      >
        <Alert
          type="warning"
          showIcon
          message={bi(
            '证书轮换会短暂中断复制。受管从库会自动迁移，手动配对的从库需使用新配对码。',
            'Certificate rotation briefly interrupts replication. Managed replicas migrate automatically. Manually paired replicas need the new token.',
          )}
        />
        <Form
          layout="horizontal"
          labelCol={{ flex: '120px' }}
          wrapperCol={{ flex: '1 1 0' }}
          colon={false}
          style={{ marginTop: 12 }}
        >
          <Form.Item label={bi('当前地址', 'Current Address')}>
            <Typography.Text code>
              {boundTLSHost}:{status.replicationTlsPort}
            </Typography.Text>
          </Form.Item>
          <Form.Item label={bi('目标公网 IPv4', 'Target Public IPv4')} required>
            <Input
              value={migrationHost}
              onChange={(event) => setMigrationHostInput(event.target.value)}
              placeholder={bi(
                '失败后可填写同一 IP 重试',
                'Enter the same IP to retry failed replicas',
              )}
            />
          </Form.Item>
          <Checkbox
            checked={confirmMigration}
            onChange={(event) => setConfirmMigration(event.target.checked)}
          >
            {bi(
              '确认全量同步可能替换从库数据',
              'I understand a full sync may replace replica data',
            )}
          </Checkbox>
        </Form>
      </Modal>
      <TaskDrawer
        title={bi('Redis TLS 地址迁移', 'Redis TLS Address Migration')}
        taskId={migrationTask}
        open={migrationTaskOpen}
        forceLocal
        onClose={() => setMigrationTaskOpen(false)}
        watchWhenClosed
        onSettled={() => {
          void client.invalidateQueries({ queryKey });
          onChanged();
        }}
        onRetry={() => {
          setMigrationTaskOpen(false);
          setConfirmMigration(false);
          void query.refetch();
          setMigrationOpen(true);
        }}
      />

      {/* 接入主库弹窗 */}
      <Modal
        open={joinModalOpen}
        centered
        title={bi('接入 Redis 主库', 'Join Redis Primary')}
        width={560}
        okText={bi('确认接入', 'Join')}
        confirmLoading={joinMutation.isPending}
        okButtonProps={{
          disabled:
            joinMode === 'token'
              ? !joinToken.trim()
              : !manualHost.trim() ||
                !manualUser.trim() ||
                !manualPassword.trim(),
        }}
        onOk={() => joinMutation.mutate()}
        onCancel={() => setJoinModalOpen(false)}
        destroyOnHidden
      >
        <Space
          direction="vertical"
          size={14}
          style={{ width: '100%', marginTop: 8 }}
        >
          <Segmented
            block
            value={joinMode}
            onChange={(v) => setJoinMode(v as 'token' | 'manual')}
            options={[
              {
                value: 'token',
                label: bi('配对码一键接入', 'Pairing Token'),
              },
              {
                value: 'manual',
                label: bi('手动填写地址与密码', 'Manual Host & Password'),
              },
            ]}
          />

          <Form
            layout="horizontal"
            labelCol={{ flex: '110px' }}
            wrapperCol={{ flex: '1 1 0' }}
            colon={false}
          >
            {joinMode === 'token' ? (
              <>
                <Form.Item label={bi('主库配对码', 'Pairing Token')} required>
                  <Input.TextArea
                    rows={3}
                    value={joinToken}
                    onChange={(e) => {
                      setJoinToken(e.target.value);
                      setTokenPreview(null);
                    }}
                    placeholder="EZREDIS1:..."
                    style={{ fontFamily: 'monospace', fontSize: 12 }}
                  />
                </Form.Item>
                <Form.Item label=" ">
                  <Space wrap>
                    <Button
                      size="small"
                      disabled={!joinToken.trim()}
                      loading={inspectMutation.isPending}
                      onClick={() => inspectMutation.mutate()}
                    >
                      {bi('解析预览', 'Inspect Token')}
                    </Button>
                    {tokenPreview && (
                      <Tag color="blue" style={{ margin: 0 }}>
                        {tokenPreview.host}:{tokenPreview.port} ·{' '}
                        {tokenPreview.hasPassword
                          ? bi('含认证密码', 'Auth included')
                          : bi('无密码（不可接入）', 'No password')}
                      </Tag>
                    )}
                  </Space>
                </Form.Item>
              </>
            ) : (
              <>
                <Form.Item label={bi('主库地址', 'Primary Host')} required>
                  <Input
                    value={manualHost}
                    onChange={(e) => setManualHost(e.target.value)}
                    placeholder={bi(
                      '主库 IP 或域名（不可填 127.0.0.1）',
                      'Primary IP or domain',
                    )}
                  />
                </Form.Item>
                <Form.Item label={bi('主库端口', 'Primary Port')} required>
                  <InputNumber
                    min={1}
                    max={65535}
                    style={{ width: 140 }}
                    value={manualPort}
                    onChange={(v) => setManualPort(v ?? 6379)}
                  />
                </Form.Item>
                <Form.Item label={bi('复制账号', 'Replication User')} required>
                  <Input
                    value={manualUser}
                    onChange={(e) => setManualUser(e.target.value)}
                  />
                </Form.Item>
                <Form.Item
                  label={bi('复制密码', 'Replication Password')}
                  required
                >
                  <Input.Password
                    value={manualPassword}
                    onChange={(e) => setManualPassword(e.target.value)}
                    placeholder={bi(
                      '请输入专用复制账号的密码',
                      'Dedicated replication user password',
                    )}
                  />
                </Form.Item>
              </>
            )}

            <Divider style={{ margin: '10px 0' }} />

            <Form.Item label={bi('数据替换', 'Data Replacement')}>
              <Checkbox
                checked={replaceData}
                onChange={(e) => setReplaceData(e.target.checked)}
              >
                {bi(
                  '确认全量同步可替换此从库已有数据',
                  'Allow full sync to replace existing data on this replica',
                )}
              </Checkbox>
            </Form.Item>
            <Form.Item
              label={bi('从库只读模式', 'Read-Only')}
              style={{ marginBottom: 0 }}
            >
              <Space>
                <Switch checked={readOnly} onChange={setReadOnly} />
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {bi(
                    '推荐开启，防止误写从库导致主从数据不一致',
                    'Recommended to prevent accidental writes on replica',
                  )}
                </Typography.Text>
              </Space>
            </Form.Item>
          </Form>
        </Space>
      </Modal>
    </Space>
  );
}
