import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Empty,
  Flex,
  Form,
  Input,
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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { alertChannelOptionLabel, alertChannels } from '../../api/alerts';
import {
  clearSSHLoginAlertLogs,
  saveSSHLoginAlert,
  sshLoginAlert,
  type SSHLoginAlertConfig,
  type SSHLoginAlertLog,
} from '../../api/security';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatTime } from '../../utils/format';

export function SSHLoginAlert() {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [open, setOpen] = useState(false);
  const [activeTab, setActiveTab] = useState<'logs' | 'whitelist'>('logs');
  const [channelModalOpen, setChannelModalOpen] = useState(false);
  const [pendingEnable, setPendingEnable] = useState(false);
  const [newIP, setNewIP] = useState('');
  const [channelForm] = Form.useForm<{ channelIds: string[] }>();

  const query = useQuery({
    queryKey: ['security-ssh-login-alert'],
    queryFn: ({ signal }) => sshLoginAlert(signal),
    refetchInterval: open ? 15_000 : false,
  });

  const channelsQuery = useQuery({
    queryKey: ['alert-channels'],
    queryFn: alertChannels,
    enabled: open || channelModalOpen,
  });

  const cfg: SSHLoginAlertConfig = query.data?.config ?? {
    enabled: false,
    channelIds: [],
    whitelist: [],
  };
  const logs: SSHLoginAlertLog[] = query.data?.logs ?? [];

  const save = useMutation({
    mutationFn: saveSSHLoginAlert,
    onSuccess: async () => {
      await client.invalidateQueries({
        queryKey: ['security-ssh-login-alert'],
      });
    },
  });

  const clearLogs = useMutation({
    mutationFn: clearSSHLoginAlertLogs,
    onSuccess: async () => {
      void message.success('已清空登录告警日志');
      await client.invalidateQueries({
        queryKey: ['security-ssh-login-alert'],
      });
    },
  });

  useEffect(() => {
    if (channelModalOpen) {
      channelForm.setFieldsValue({ channelIds: cfg.channelIds });
    }
  }, [channelModalOpen, cfg.channelIds, channelForm]);

  const openChannelModal = (enableAfterSave: boolean) => {
    if (query.isError || !query.data) return;
    setPendingEnable(enableAfterSave);
    setChannelModalOpen(true);
  };

  const handleToggle = (checked: boolean) => {
    if (query.isError || !query.data) return;
    if (checked) {
      openChannelModal(true);
      return;
    }
    save.mutate(
      { ...cfg, enabled: false },
      { onSuccess: () => void message.success('已关闭 SSH 登录告警') },
    );
  };

  const handleSaveChannels = async () => {
    if (query.isError || !query.data) return;
    let values: { channelIds?: string[] };
    try {
      values = await channelForm.validateFields();
    } catch {
      return;
    }
    save.mutate(
      {
        ...cfg,
        enabled: pendingEnable ? true : cfg.enabled,
        channelIds: values.channelIds ?? [],
      },
      {
        onSuccess: () => {
          setChannelModalOpen(false);
          void message.success(
            pendingEnable ? '已开启 SSH 登录告警' : '告警通道已保存',
          );
        },
      },
    );
  };

  const handleAddWhitelist = () => {
    if (query.isError || !query.data) return;
    const value = newIP.trim();
    if (!value) return;
    if (cfg.whitelist.includes(value)) {
      void message.warning('该 IP 已在白名单中');
      return;
    }
    save.mutate(
      { ...cfg, whitelist: [...cfg.whitelist, value] },
      {
        onSuccess: () => {
          setNewIP('');
          void message.success('已添加到白名单');
        },
      },
    );
  };

  const handleRemoveWhitelist = (ip: string) => {
    if (query.isError || !query.data) return;
    save.mutate(
      { ...cfg, whitelist: cfg.whitelist.filter((item) => item !== ip) },
      { onSuccess: () => void message.success('已从白名单移除') },
    );
  };

  const channelOptions = (channelsQuery.data?.list ?? []).map((ch) => ({
    value: ch.id,
    label: alertChannelOptionLabel(ch),
  }));

  const configured = cfg.channelIds.length > 0;

  return (
    <>
      <Card size="small" title="SSH 登录告警" loading={query.isLoading}>
        {query.isError ? (
          <Alert
            type="error"
            showIcon
            message="加载 SSH 登录告警配置失败"
            action={
              <Button size="small" onClick={() => void query.refetch()}>
                重试
              </Button>
            }
          />
        ) : (
          <Flex align="center" gap={SPACING.md} wrap>
            {cfg.enabled ? (
              <Tag color="success" style={{ marginInlineEnd: 0 }}>
                已开启
              </Tag>
            ) : (
              <Typography.Text
                type={configured ? 'secondary' : 'warning'}
                style={{ fontWeight: 500 }}
              >
                {configured ? '未开启' : '告警通知未配置'}
              </Typography.Text>
            )}
            <Button
              type="primary"
              disabled={!query.data}
              onClick={() => setOpen(true)}
            >
              设置登录告警
            </Button>
            <Typography.Text type="secondary">
              检测到非白名单 IP 通过 SSH 登录服务器时立即发送告警通知，白名单 IP
              不触发告警。
            </Typography.Text>
          </Flex>
        )}
      </Card>

      <Modal
        title="SSH 登录告警"
        open={open}
        width={820}
        footer={null}
        onCancel={() => setOpen(false)}
      >
        <Tabs
          tabPosition="left"
          activeKey={activeTab}
          onChange={(k) => setActiveTab(k as 'logs' | 'whitelist')}
          style={{ minHeight: 380 }}
          items={[
            {
              key: 'logs',
              label: '登录日志',
              children: (
                <Flex vertical gap={SPACING.md}>
                  <Flex
                    align="center"
                    justify="space-between"
                    wrap
                    gap={SPACING.sm}
                  >
                    <Space size={SPACING.md}>
                      <span>登录告警</span>
                      <Switch
                        checked={cfg.enabled}
                        loading={save.isPending}
                        onChange={handleToggle}
                      />
                      <Button
                        type="link"
                        style={{ padding: 0 }}
                        onClick={() => openChannelModal(false)}
                      >
                        告警通道设置
                      </Button>
                    </Space>
                    <Space size={SPACING.sm}>
                      <Button
                        size="small"
                        onClick={() => void query.refetch()}
                        loading={query.isFetching}
                      >
                        刷新
                      </Button>
                      <Popconfirm
                        title="确认清空全部登录告警日志？"
                        onConfirm={() => clearLogs.mutate()}
                        disabled={logs.length === 0}
                      >
                        <Button
                          size="small"
                          disabled={logs.length === 0}
                          loading={clearLogs.isPending}
                        >
                          清空日志
                        </Button>
                      </Popconfirm>
                    </Space>
                  </Flex>

                  <Table<SSHLoginAlertLog>
                    rowKey="id"
                    size="small"
                    dataSource={logs}
                    pagination={{ pageSize: 8, hideOnSinglePage: true }}
                    locale={{
                      emptyText: <Empty description="暂无数据" />,
                    }}
                    columns={[
                      {
                        title: '时间',
                        dataIndex: 'time',
                        width: 165,
                        render: (v: string) => formatTime(v),
                      },
                      {
                        title: '详情',
                        dataIndex: 'detail',
                      },
                      {
                        title: '状态',
                        width: 96,
                        render: (_, row) =>
                          row.whitelisted ? (
                            <Tag>白名单跳过</Tag>
                          ) : row.notified ? (
                            <Tag color="success">已通知</Tag>
                          ) : (
                            <Tag color="default">未通知</Tag>
                          ),
                      },
                    ]}
                  />

                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    • 仅监控 SSH 登录成功记录；IP
                    白名单中的地址不会发送告警通知。
                  </Typography.Text>
                </Flex>
              ),
            },
            {
              key: 'whitelist',
              label: 'IP 白名单',
              children: (
                <Flex vertical gap={SPACING.md}>
                  <Space.Compact style={{ width: '100%' }}>
                    <Input
                      value={newIP}
                      onChange={(e) => setNewIP(e.target.value)}
                      onPressEnter={handleAddWhitelist}
                      placeholder="输入单个 IP 或网段，例如 1.2.3.4 或 10.0.0.0/8"
                    />
                    <Button
                      type="primary"
                      loading={save.isPending}
                      onClick={handleAddWhitelist}
                    >
                      添加
                    </Button>
                  </Space.Compact>

                  <Table<{ ip: string }>
                    rowKey="ip"
                    size="small"
                    dataSource={cfg.whitelist.map((ip) => ({ ip }))}
                    pagination={{ pageSize: 8, hideOnSinglePage: true }}
                    locale={{
                      emptyText: <Empty description="暂无白名单 IP" />,
                    }}
                    columns={[
                      { title: '白名单 IP / 网段', dataIndex: 'ip' },
                      {
                        title: '操作',
                        width: 90,
                        render: (_, row) => (
                          <Button
                            type="link"
                            size="small"
                            danger
                            loading={save.isPending}
                            onClick={() => handleRemoveWhitelist(row.ip)}
                          >
                            移除
                          </Button>
                        ),
                      },
                    ]}
                  />
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    • 白名单中的 IP 登录 SSH 时不会触发告警通知。
                  </Typography.Text>
                </Flex>
              ),
            },
          ]}
        />
      </Modal>

      <Modal
        title="告警通道设置"
        open={channelModalOpen}
        width={LAYOUT.modalWidth}
        confirmLoading={save.isPending}
        onCancel={() => setChannelModalOpen(false)}
        onOk={() => void handleSaveChannels()}
        okText="保存"
      >
        <Form
          form={channelForm}
          layout="horizontal"
          labelCol={{ flex: '88px' }}
          wrapperCol={{ flex: 1 }}
        >
          <Form.Item
            name="channelIds"
            label="告警渠道"
            rules={[
              {
                required: true,
                type: 'array',
                min: 1,
                message: '请至少选择一个告警渠道',
              },
            ]}
            extra="渠道名称前已标注渠道类型（如 [邮箱]、[Webhook]），发送时将自动套用对应通知模板。"
          >
            <Select
              mode="multiple"
              allowClear
              loading={channelsQuery.isFetching}
              optionFilterProp="label"
              placeholder="请选择告警渠道"
              options={channelOptions}
            />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
