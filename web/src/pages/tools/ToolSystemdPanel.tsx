import { useMemo, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Drawer,
  Input,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  getSystemdLogs,
  runSystemdAction,
  type SystemdAction,
  type SystemdService,
} from '../../api/toolbox';
import type { ToolboxPageState } from './index';

const stateOptions = [
  { value: 'all', label: '全部状态' },
  { value: 'active', label: '运行中' },
  { value: 'inactive', label: '已停止' },
  { value: 'failed', label: '失败' },
];

const enabledOptions = [
  { value: 'all', label: '全部自启状态' },
  { value: 'enabled', label: '已启用' },
  { value: 'disabled', label: '未启用' },
];

const lineCountOptions = [
  { value: 100, label: '最近 100 行' },
  { value: 200, label: '最近 200 行' },
  { value: 500, label: '最近 500 行' },
  { value: 1000, label: '最近 1000 行' },
];

const actionLabels: Record<SystemdAction, string> = {
  start: '启动',
  stop: '停止',
  restart: '重启',
  reload: '重载',
  enable: '启用开机自启',
  disable: '禁用开机自启',
};

function renderStateTag(row: SystemdService) {
  const active = row.activeState;
  const sub = row.subState ? ` (${row.subState})` : '';
  if (active === 'active') {
    return <Tag color="success">运行中{sub}</Tag>;
  }
  if (active === 'failed') {
    return <Tag color="error">失败{sub}</Tag>;
  }
  if (active === 'activating' || active === 'reloading') {
    return <Tag color="processing">启动中{sub}</Tag>;
  }
  return <Tag color="default">已停止{sub}</Tag>;
}

export default function ToolSystemdPanel({
  systemd,
}: Pick<ToolboxPageState, 'systemd'>) {
  const { message, modal } = App.useApp();
  const [search, setSearch] = useState('');
  const [stateFilter, setStateFilter] = useState('all');
  const [enabledFilter, setEnabledFilter] = useState('all');
  const [logTarget, setLogTarget] = useState<string | null>(null);
  const [logLines, setLogLines] = useState(200);

  const actionMutation = useMutation({
    mutationFn: ({ name, action }: { name: string; action: SystemdAction }) =>
      runSystemdAction(name, action),
    onSuccess: async (_, { name, action }) => {
      void message.success(`已执行 ${actionLabels[action]}：${name}`);
      await systemd.refetch();
    },
  });

  const logsQuery = useQuery({
    queryKey: ['toolbox', 'systemd', 'logs', logTarget, logLines],
    queryFn: () => getSystemdLogs(logTarget!, logLines),
    enabled: !!logTarget,
  });

  const filteredList = useMemo(() => {
    const items = systemd.data?.list ?? [];
    const q = search.trim().toLowerCase();
    return items.filter((svc) => {
      if (q) {
        const hit =
          svc.name.toLowerCase().includes(q) ||
          svc.description.toLowerCase().includes(q);
        if (!hit) return false;
      }
      if (stateFilter === 'active' && svc.activeState !== 'active') {
        return false;
      }
      if (
        stateFilter === 'inactive' &&
        svc.activeState !== 'inactive' &&
        svc.activeState !== 'deactivating'
      ) {
        return false;
      }
      if (stateFilter === 'failed' && svc.activeState !== 'failed') {
        return false;
      }
      if (enabledFilter === 'enabled' && !svc.enabled) {
        return false;
      }
      if (enabledFilter === 'disabled' && svc.enabled) {
        return false;
      }
      return true;
    });
  }, [systemd.data?.list, search, stateFilter, enabledFilter]);

  if (systemd.data && !systemd.data.supported) {
    return (
      <Alert
        type="info"
        showIcon
        message="当前系统不支持 Systemd 服务管理"
        description="未检测到可用的 systemctl 运行环境（例如非 Linux 系统或容器环境）。"
      />
    );
  }

  function triggerAction(
    row: SystemdService,
    action: SystemdAction,
    needConfirm = false,
  ) {
    const run = () => actionMutation.mutateAsync({ name: row.name, action });
    if (!needConfirm) {
      void run();
      return;
    }
    modal.confirm({
      title: `确认${actionLabels[action]}服务「${row.name}」？`,
      okText: actionLabels[action],
      okButtonProps: action === 'stop' ? { danger: true } : undefined,
      onOk: run,
    });
  }

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Space wrap style={{ width: '100%', justifyContent: 'space-between' }}>
        <Space wrap>
          <Input
            allowClear
            placeholder="搜索服务名或描述"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            style={{ width: 260 }}
          />
          <Select
            aria-label="运行状态筛选"
            value={stateFilter}
            onChange={setStateFilter}
            options={stateOptions}
            style={{ width: 140 }}
          />
          <Select
            aria-label="开机自启筛选"
            value={enabledFilter}
            onChange={setEnabledFilter}
            options={enabledOptions}
            style={{ width: 150 }}
          />
        </Space>
        <Button
          loading={systemd.isFetching}
          onClick={() => void systemd.refetch()}
        >
          刷新
        </Button>
      </Space>

      <Table<SystemdService>
        rowKey="name"
        size="middle"
        loading={systemd.isFetching}
        dataSource={filteredList}
        locale={{ emptyText: '暂无匹配的 Systemd 服务' }}
        pagination={{
          defaultPageSize: 15,
          showSizeChanger: true,
          showTotal: (total) => `共 ${total} 个服务`,
        }}
        columns={[
          {
            title: '服务名',
            dataIndex: 'name',
            width: 260,
            render: (name: string, row) => (
              <Space size={6}>
                <Typography.Text code>{name}</Typography.Text>
                {row.protected && <Tag color="gold">核心</Tag>}
              </Space>
            ),
          },
          {
            title: '描述',
            dataIndex: 'description',
            ellipsis: true,
            render: (value: string) => value || '—',
          },
          {
            title: '运行状态',
            dataIndex: 'activeState',
            width: 170,
            render: (_, row) => renderStateTag(row),
          },
          {
            title: '开机自启',
            dataIndex: 'enabled',
            width: 110,
            render: (enabled: boolean, row) => {
              const immutable =
                row.unitFileState === 'static' ||
                row.unitFileState === 'masked' ||
                row.unitFileState === 'indirect';
              const blocked = !!row.protected && enabled;
              const disabled = immutable || blocked;
              const tip = blocked
                ? '受保护的核心服务禁止禁用开机自启'
                : immutable
                  ? `当前状态为 ${row.unitFileState}，不支持直接切换`
                  : undefined;
              const pending =
                actionMutation.isPending &&
                actionMutation.variables?.name === row.name &&
                (actionMutation.variables.action === 'enable' ||
                  actionMutation.variables.action === 'disable');
              const sw = (
                <Switch
                  aria-label={`${row.name} 开机自启`}
                  checked={enabled}
                  disabled={disabled}
                  loading={pending}
                  checkedChildren="开"
                  unCheckedChildren="关"
                  onChange={(checked) =>
                    triggerAction(row, checked ? 'enable' : 'disable')
                  }
                />
              );
              return tip ? <Tooltip title={tip}>{sw}</Tooltip> : sw;
            },
          },
          {
            title: '操作',
            key: 'actions',
            width: 220,
            render: (_, row) => {
              const rowBusy =
                actionMutation.isPending &&
                actionMutation.variables?.name === row.name;
              const isActive = row.activeState === 'active';
              return (
                <Space size={4}>
                  <Button
                    type="link"
                    size="small"
                    disabled={isActive || rowBusy}
                    onClick={() => triggerAction(row, 'start')}
                  >
                    启动
                  </Button>
                  <Tooltip
                    title={
                      row.protected ? '受保护的核心服务禁止停止' : undefined
                    }
                  >
                    <Button
                      type="link"
                      size="small"
                      danger
                      disabled={!isActive || !!row.protected || rowBusy}
                      onClick={() => triggerAction(row, 'stop', true)}
                    >
                      停止
                    </Button>
                  </Tooltip>
                  <Button
                    type="link"
                    size="small"
                    disabled={rowBusy}
                    onClick={() => triggerAction(row, 'restart', true)}
                  >
                    重启
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    onClick={() => setLogTarget(row.name)}
                  >
                    日志
                  </Button>
                </Space>
              );
            },
          },
        ]}
      />

      <Drawer
        title={logTarget ? `服务日志：${logTarget}` : '服务日志'}
        open={!!logTarget}
        onClose={() => setLogTarget(null)}
        width={780}
        extra={
          <Space>
            <Select
              size="small"
              value={logLines}
              onChange={setLogLines}
              options={lineCountOptions}
              style={{ width: 130 }}
            />
            <Button
              size="small"
              loading={logsQuery.isFetching}
              onClick={() => void logsQuery.refetch()}
            >
              刷新
            </Button>
          </Space>
        }
      >
        {logsQuery.error && (
          <Alert
            type="error"
            message={logsQuery.error.message}
            style={{ marginBottom: 12 }}
          />
        )}
        {logsQuery.data && !logsQuery.data.supported ? (
          <Alert
            type="info"
            showIcon
            message="当前系统未提供 journalctl，无法读取服务日志"
          />
        ) : (
          <pre
            style={{
              margin: 0,
              padding: 12,
              background: '#111827',
              color: '#e5e7eb',
              borderRadius: 6,
              fontSize: 12,
              lineHeight: 1.5,
              maxHeight: 'calc(100vh - 140px)',
              overflow: 'auto',
              whiteSpace: 'pre-wrap',
              wordBreak: 'break-all',
            }}
          >
            {logsQuery.isPending
              ? '正在加载日志...'
              : logsQuery.data?.content?.trim() || '暂无日志输出'}
          </pre>
        )}
      </Drawer>
    </Space>
  );
}
