import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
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
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { Activity, Plus, RotateCw } from 'lucide-react';
import {
  alertChannels,
  checkUptimeTarget,
  deleteUptimeTarget,
  saveUptimeTarget,
  uptimeTargetHistory,
  uptimeTargets,
  type UptimeCheck,
  type UptimeTarget,
  type UptimeTargetInput,
  type UptimeTargetType,
} from '../../api/alerts';
import { useIsAdmin } from '../../stores/auth';
import { formatTime } from '../../utils/format';

const TYPE_LABELS: Record<UptimeTargetType, { label: string; color: string }> =
  {
    http: { label: 'HTTP/HTTPS', color: 'blue' },
    tcp: { label: 'TCP 端口', color: 'purple' },
    ping: { label: 'ICMP Ping', color: 'cyan' },
  };

const TARGET_PLACEHOLDERS: Record<UptimeTargetType, string> = {
  http: 'https://example.com',
  tcp: '127.0.0.1:3306',
  ping: '8.8.8.8',
};

export default function AlertUptime({ active }: { active: boolean }) {
  const { message } = App.useApp();
  const isAdmin = useIsAdmin();
  const client = useQueryClient();
  const [editing, setEditing] = useState<UptimeTarget | 'new'>();
  const [saving, setSaving] = useState(false);
  const [checkingId, setCheckingId] = useState<string>();
  const [historyTarget, setHistoryTarget] = useState<UptimeTarget>();
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [historyPage, setHistoryPage] = useState(1);
  const [form] = Form.useForm<UptimeTargetInput>();
  const probeType = (Form.useWatch('type', form) ?? 'http') as UptimeTargetType;

  const listQuery = useQuery({
    queryKey: ['alert-uptime-targets', page, size],
    queryFn: ({ signal }) => uptimeTargets(page, size, signal),
    enabled: active,
    refetchInterval: active ? 15000 : false,
  });

  const channelsQuery = useQuery({
    queryKey: ['alert-channels'],
    queryFn: alertChannels,
    enabled: isAdmin && (active || !!editing),
  });

  const historyQuery = useQuery({
    queryKey: ['alert-uptime-history', historyTarget?.id, historyPage],
    queryFn: ({ signal }) =>
      uptimeTargetHistory(historyTarget!.id, historyPage, signal),
    enabled: !!historyTarget,
  });

  function openCreate() {
    form.resetFields();
    form.setFieldsValue({
      name: '',
      type: 'http',
      target: '',
      intervalSeconds: 60,
      timeoutSeconds: 10,
      expectedStatus: 200,
      certWarnDays: 14,
      enabled: true,
      channelIds: [],
    });
    setEditing('new');
  }

  function openEdit(row: UptimeTarget) {
    form.resetFields();
    form.setFieldsValue({
      name: row.name,
      type: row.type,
      target: row.target,
      intervalSeconds: row.intervalSeconds,
      timeoutSeconds: row.timeoutSeconds,
      expectedStatus: row.expectedStatus,
      certWarnDays: row.certWarnDays,
      enabled: row.enabled,
      channelIds: row.channelIds ?? [],
    });
    setEditing(row);
  }

  async function handleSave() {
    const values = await form.validateFields();
    setSaving(true);
    try {
      const id = editing && editing !== 'new' ? editing.id : undefined;
      await saveUptimeTarget(id, {
        ...values,
        expectedStatus:
          values.type === 'http' ? (values.expectedStatus ?? 200) : 0,
        certWarnDays: values.type === 'http' ? (values.certWarnDays ?? 14) : 0,
        channelIds: values.channelIds ?? [],
      });
      message.success(id ? '拨测目标已更新' : '拨测目标已添加');
      setEditing(undefined);
      void client.invalidateQueries({ queryKey: ['alert-uptime-targets'] });
    } finally {
      setSaving(false);
    }
  }

  async function handleCheck(row: UptimeTarget) {
    setCheckingId(row.id);
    try {
      const res = await checkUptimeTarget(row.id);
      if (res.status === 'up') {
        message.success(`${row.name} 检测在线（${res.latencyMs}ms）`);
      } else {
        message.warning(`${row.name} 检测离线：${res.error || '连接失败'}`);
      }
      void client.invalidateQueries({ queryKey: ['alert-uptime-targets'] });
      if (historyTarget?.id === row.id) {
        void client.invalidateQueries({
          queryKey: ['alert-uptime-history', row.id],
        });
      }
    } finally {
      setCheckingId(undefined);
    }
  }

  async function handleDelete(id: string) {
    await deleteUptimeTarget(id);
    await removeCachedRows(
      client,
      ['alert-uptime-targets'],
      (row) => row.id === id,
    );
    message.success('拨测目标已删除');
  }

  const channelOptions = (channelsQuery.data?.list ?? []).map((ch) => ({
    value: ch.id,
    label: ch.enabled ? ch.name : `${ch.name}（已停用）`,
  }));

  return (
    <Card>
      <Flex
        justify="space-between"
        align="center"
        wrap
        gap={12}
        style={{ marginBottom: 16 }}
      >
        <Space>
          {isAdmin && (
            <Button
              type="primary"
              icon={<Plus size={15} />}
              onClick={openCreate}
            >
              新增拨测目标
            </Button>
          )}
          <Typography.Text type="secondary">
            每 15 秒自动调度到期拨测，支持状态切换告警与 TLS 证书到期提醒
          </Typography.Text>
        </Space>
        <Button
          icon={<RotateCw size={15} />}
          loading={listQuery.isFetching}
          onClick={() => void listQuery.refetch()}
          aria-label="刷新拨测列表"
        />
      </Flex>

      {listQuery.error && (
        <Alert
          type="error"
          showIcon
          style={{ marginBottom: 16 }}
          message={listQuery.error.message}
        />
      )}

      <Table<UptimeTarget>
        size="middle"
        rowKey="id"
        loading={listQuery.isPending}
        dataSource={listQuery.data?.list ?? []}
        pagination={{
          current: page,
          pageSize: size,
          total: listQuery.data?.total ?? 0,
          hideOnSinglePage: true,
          showSizeChanger: true,
          onChange(next, nextSize) {
            setPage(size === nextSize ? next : 1);
            setSize(nextSize);
          },
        }}
        locale={{ emptyText: <Empty description="暂无可用性拨测目标" /> }}
        columns={[
          {
            title: '名称',
            dataIndex: 'name',
            width: 180,
            ellipsis: true,
            render: (name: string, row) => (
              <Space size={6}>
                <Typography.Text strong>{name}</Typography.Text>
                {!row.enabled && <Tag>已暂停</Tag>}
              </Space>
            ),
          },
          {
            title: '类型',
            dataIndex: 'type',
            width: 110,
            render: (type: UptimeTargetType) => {
              const info = TYPE_LABELS[type] ?? {
                label: type,
                color: 'default',
              };
              return <Tag color={info.color}>{info.label}</Tag>;
            },
          },
          {
            title: '目标',
            dataIndex: 'target',
            ellipsis: true,
            render: (val: string) => (
              <Typography.Text code style={{ fontSize: 12 }}>
                {val}
              </Typography.Text>
            ),
          },
          {
            title: '状态',
            dataIndex: 'lastStatus',
            width: 96,
            render: (status: UptimeTarget['lastStatus'], row) => {
              const tag =
                status === 'up' ? (
                  <Tag color="success">在线</Tag>
                ) : status === 'down' ? (
                  <Tag color="error">离线</Tag>
                ) : (
                  <Tag>待检测</Tag>
                );
              return row.lastError ? (
                <Tooltip title={row.lastError}>{tag}</Tooltip>
              ) : (
                tag
              );
            },
          },
          {
            title: '延迟',
            dataIndex: 'lastLatencyMs',
            width: 92,
            render: (ms: number, row) => (row.lastCheckedAt ? `${ms} ms` : '—'),
          },
          {
            title: '证书剩余天数',
            dataIndex: 'lastCertDays',
            width: 120,
            render: (days: number | null, row) => {
              if (days === null || days === undefined) return '—';
              const color =
                days <= 0
                  ? 'error'
                  : row.certWarnDays > 0 && days <= row.certWarnDays
                    ? 'warning'
                    : 'success';
              return <Tag color={color}>{days} 天</Tag>;
            },
          },
          {
            title: '最近检测时间',
            dataIndex: 'lastCheckedAt',
            width: 170,
            render: (val: string | null) => (val ? formatTime(val) : '—'),
          },
          {
            title: '操作',
            key: 'actions',
            width: 220,
            render: (_, row) => (
              <Space size={10}>
                {isAdmin && (
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    loading={checkingId === row.id}
                    onClick={() => void handleCheck(row)}
                  >
                    立即检测
                  </Button>
                )}
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  onClick={() => {
                    setHistoryPage(1);
                    setHistoryTarget(row);
                  }}
                >
                  历史
                </Button>
                {isAdmin && (
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={() => openEdit(row)}
                  >
                    编辑
                  </Button>
                )}
                <Popconfirm
                  title={`删除拨测目标「${row.name}」？`}
                  description="同时清除该目标的历史检测记录。"
                  okText="删除"
                  okButtonProps={{ danger: true }}
                  cancelText="取消"
                  onConfirm={() => void handleDelete(row.id)}
                >
                  <Button
                    type="link"
                    size="small"
                    danger
                    style={{ padding: 0 }}
                  >
                    删除
                  </Button>
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />

      <Modal
        open={isAdmin && !!editing}
        title={editing === 'new' ? '新增拨测目标' : '编辑拨测目标'}
        width={560}
        okText="保存"
        cancelText="取消"
        confirmLoading={saving}
        destroyOnHidden
        onCancel={() => {
          if (!saving) setEditing(undefined);
        }}
        onOk={() => void handleSave()}
      >
        <Form<UptimeTargetInput>
          form={form}
          layout="horizontal"
          labelCol={{ span: 6 }}
          wrapperCol={{ span: 18 }}
          colon={false}
          style={{ marginTop: 16 }}
        >
          <Form.Item
            label="名称"
            name="name"
            rules={[{ required: true, message: '请输入拨测名称' }]}
          >
            <Input placeholder="例如：官网首页 / 数据库端口" maxLength={128} />
          </Form.Item>
          <Form.Item label="拨测类型" name="type" rules={[{ required: true }]}>
            <Select
              options={[
                { value: 'http', label: 'HTTP / HTTPS 站点' },
                { value: 'tcp', label: 'TCP 端口连通性' },
                { value: 'ping', label: 'ICMP Ping 主机' },
              ]}
            />
          </Form.Item>
          <Form.Item
            label="拨测目标"
            name="target"
            rules={[{ required: true, message: '请输入拨测目标' }]}
          >
            <Input placeholder={TARGET_PLACEHOLDERS[probeType]} />
          </Form.Item>
          <Form.Item
            label="检测间隔（秒）"
            name="intervalSeconds"
            rules={[{ required: true, message: '请输入检测间隔' }]}
          >
            <InputNumber min={15} max={86400} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item
            label="超时时间（秒）"
            name="timeoutSeconds"
            rules={[{ required: true, message: '请输入超时时间' }]}
          >
            <InputNumber min={1} max={60} style={{ width: '100%' }} />
          </Form.Item>
          {probeType === 'http' && (
            <>
              <Form.Item
                label="期望状态码"
                name="expectedStatus"
                extra="填 0 表示接受任意 2xx / 3xx 状态码"
              >
                <InputNumber min={0} max={599} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item
                label="证书预警天数"
                name="certWarnDays"
                extra="HTTPS 证书剩余天数低于该阈值时触发预警，填 0 关闭"
              >
                <InputNumber min={0} max={365} style={{ width: '100%' }} />
              </Form.Item>
            </>
          )}
          <Form.Item
            label="告警通道"
            name="channelIds"
            extra="留空则通知所有已启用的告警通道"
          >
            <Select
              mode="multiple"
              allowClear
              placeholder="选择接收通知的告警通道"
              options={channelOptions}
            />
          </Form.Item>
          <Form.Item label="启用拨测" name="enabled" valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={!!historyTarget}
        title={
          <Space>
            <Activity size={16} />
            <span>拨测历史 · {historyTarget?.name}</span>
          </Space>
        }
        width={760}
        footer={null}
        onCancel={() => setHistoryTarget(undefined)}
        destroyOnHidden
      >
        <Table<UptimeCheck>
          size="small"
          rowKey="id"
          loading={historyQuery.isLoading}
          dataSource={historyQuery.data?.list ?? []}
          pagination={{
            current: historyPage,
            pageSize: 20,
            total: historyQuery.data?.total ?? 0,
            hideOnSinglePage: true,
            showSizeChanger: false,
            onChange: setHistoryPage,
          }}
          scroll={{ y: 400 }}
          locale={{ emptyText: <Empty description="暂无检测记录" /> }}
          columns={[
            {
              title: '检测时间',
              dataIndex: 'checkedAt',
              width: 170,
              render: (val: string) => formatTime(val),
            },
            {
              title: '状态',
              dataIndex: 'status',
              width: 80,
              render: (status: 'up' | 'down') =>
                status === 'up' ? (
                  <Tag color="success">在线</Tag>
                ) : (
                  <Tag color="error">离线</Tag>
                ),
            },
            {
              title: '状态码',
              dataIndex: 'statusCode',
              width: 80,
              render: (code: number) => (code > 0 ? code : '—'),
            },
            {
              title: '延迟',
              dataIndex: 'latencyMs',
              width: 90,
              render: (ms: number) => `${ms} ms`,
            },
            {
              title: '证书剩余',
              dataIndex: 'certDays',
              width: 96,
              render: (days: number | null) =>
                days === null || days === undefined ? '—' : `${days} 天`,
            },
            {
              title: '错误信息',
              dataIndex: 'error',
              ellipsis: true,
              render: (err?: string) => err || '—',
            },
          ]}
        />
      </Modal>
    </Card>
  );
}
