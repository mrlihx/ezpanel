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
import { bi } from '../../i18n';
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
      void message.success(
        bi('已清空登录告警日志', 'Login alert logs cleared'),
      );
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
      {
        onSuccess: () =>
          void message.success(
            bi('已关闭 SSH 登录告警', 'SSH login alert disabled'),
          ),
      },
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
            pendingEnable
              ? bi('已开启 SSH 登录告警', 'SSH login alert enabled')
              : bi('告警通道已保存', 'Alert channels saved'),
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
      void message.warning(
        bi('该 IP 已在白名单中', 'This IP is already in the whitelist'),
      );
      return;
    }
    save.mutate(
      { ...cfg, whitelist: [...cfg.whitelist, value] },
      {
        onSuccess: () => {
          setNewIP('');
          void message.success(bi('已添加到白名单', 'Added to whitelist'));
        },
      },
    );
  };

  const handleRemoveWhitelist = (ip: string) => {
    if (query.isError || !query.data) return;
    save.mutate(
      { ...cfg, whitelist: cfg.whitelist.filter((item) => item !== ip) },
      {
        onSuccess: () =>
          void message.success(bi('已从白名单移除', 'Removed from whitelist')),
      },
    );
  };

  const channelOptions = (channelsQuery.data?.list ?? []).map((ch) => ({
    value: ch.id,
    label: alertChannelOptionLabel(ch),
  }));

  const configured = cfg.channelIds.length > 0;

  return (
    <>
      <Card
        size="small"
        title={bi('SSH 登录告警', 'SSH Login Alert')}
        loading={query.isLoading}
      >
        {query.isError ? (
          <Alert
            type="error"
            showIcon
            message={bi(
              '加载 SSH 登录告警配置失败',
              'Failed to load SSH login alert settings',
            )}
            action={
              <Button size="small" onClick={() => void query.refetch()}>
                {bi('重试', 'Retry')}
              </Button>
            }
          />
        ) : (
          <Flex align="center" gap={SPACING.md} wrap>
            {cfg.enabled ? (
              <Tag color="success" style={{ marginInlineEnd: 0 }}>
                {bi('已开启', 'Enabled')}
              </Tag>
            ) : (
              <Typography.Text
                type={configured ? 'secondary' : 'warning'}
                style={{ fontWeight: 500 }}
              >
                {configured
                  ? bi('未开启', 'Disabled')
                  : bi('告警通知未配置', 'Alert notifications not configured')}
              </Typography.Text>
            )}
            <Button
              type="primary"
              disabled={!query.data}
              onClick={() => setOpen(true)}
            >
              {bi('设置登录告警', 'Configure Login Alert')}
            </Button>
            <Typography.Text type="secondary">
              {bi(
                '检测到非白名单 IP 通过 SSH 登录服务器时立即发送告警通知，白名单 IP 不触发告警。',
                'Sends an immediate alert when a non-whitelisted IP logs in via SSH. Whitelisted IPs do not trigger alerts.',
              )}
            </Typography.Text>
          </Flex>
        )}
      </Card>

      <Modal
        title={bi('SSH 登录告警', 'SSH Login Alert')}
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
              label: bi('登录日志', 'Login Logs'),
              children: (
                <Flex vertical gap={SPACING.md}>
                  <Flex
                    align="center"
                    justify="space-between"
                    wrap
                    gap={SPACING.sm}
                  >
                    <Space size={SPACING.md}>
                      <span>{bi('登录告警', 'Login Alert')}</span>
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
                        {bi('告警通道设置', 'Alert Channels')}
                      </Button>
                    </Space>
                    <Space size={SPACING.sm}>
                      <Button
                        size="small"
                        onClick={() => void query.refetch()}
                        loading={query.isFetching}
                      >
                        {bi('刷新', 'Refresh')}
                      </Button>
                      <Popconfirm
                        title={bi(
                          '确认清空全部登录告警日志？',
                          'Clear all login alert logs?',
                        )}
                        onConfirm={() => clearLogs.mutate()}
                        disabled={logs.length === 0}
                      >
                        <Button
                          size="small"
                          disabled={logs.length === 0}
                          loading={clearLogs.isPending}
                        >
                          {bi('清空日志', 'Clear Logs')}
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
                      emptyText: (
                        <Empty description={bi('暂无数据', 'No data')} />
                      ),
                    }}
                    columns={[
                      {
                        title: bi('时间', 'Time'),
                        dataIndex: 'time',
                        width: 165,
                        render: (v: string) => formatTime(v),
                      },
                      {
                        title: bi('详情', 'Details'),
                        dataIndex: 'detail',
                      },
                      {
                        title: bi('状态', 'Status'),
                        width: 96,
                        render: (_, row) =>
                          row.whitelisted ? (
                            <Tag>{bi('白名单跳过', 'Whitelisted')}</Tag>
                          ) : row.notified ? (
                            <Tag color="success">
                              {bi('已通知', 'Notified')}
                            </Tag>
                          ) : (
                            <Tag color="default">
                              {bi('未通知', 'Not notified')}
                            </Tag>
                          ),
                      },
                    ]}
                  />

                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {bi(
                      '• 仅监控 SSH 登录成功记录；IP 白名单中的地址不会发送告警通知。',
                      '• Only successful SSH logins are monitored; addresses in the IP whitelist will not trigger alert notifications.',
                    )}
                  </Typography.Text>
                </Flex>
              ),
            },
            {
              key: 'whitelist',
              label: bi('IP 白名单', 'IP Whitelist'),
              children: (
                <Flex vertical gap={SPACING.md}>
                  <Space.Compact style={{ width: '100%' }}>
                    <Input
                      value={newIP}
                      onChange={(e) => setNewIP(e.target.value)}
                      onPressEnter={handleAddWhitelist}
                      placeholder={bi(
                        '输入单个 IP 或网段，例如 1.2.3.4 或 10.0.0.0/8',
                        'Enter an IP or CIDR range, e.g. 1.2.3.4 or 10.0.0.0/8',
                      )}
                    />
                    <Button
                      type="primary"
                      loading={save.isPending}
                      onClick={handleAddWhitelist}
                    >
                      {bi('添加', 'Add')}
                    </Button>
                  </Space.Compact>

                  <Table<{ ip: string }>
                    rowKey="ip"
                    size="small"
                    dataSource={cfg.whitelist.map((ip) => ({ ip }))}
                    pagination={{ pageSize: 8, hideOnSinglePage: true }}
                    locale={{
                      emptyText: (
                        <Empty
                          description={bi(
                            '暂无白名单 IP',
                            'No whitelisted IPs',
                          )}
                        />
                      ),
                    }}
                    columns={[
                      {
                        title: bi('白名单 IP / 网段', 'Whitelisted IP / CIDR'),
                        dataIndex: 'ip',
                      },
                      {
                        title: bi('操作', 'Actions'),
                        width: 90,
                        render: (_, row) => (
                          <Button
                            type="link"
                            size="small"
                            danger
                            loading={save.isPending}
                            onClick={() => handleRemoveWhitelist(row.ip)}
                          >
                            {bi('移除', 'Remove')}
                          </Button>
                        ),
                      },
                    ]}
                  />
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {bi(
                      '• 白名单中的 IP 登录 SSH 时不会触发告警通知。',
                      '• SSH logins from whitelisted IPs will not trigger alert notifications.',
                    )}
                  </Typography.Text>
                </Flex>
              ),
            },
          ]}
        />
      </Modal>

      <Modal
        title={bi('告警通道设置', 'Alert Channel Settings')}
        open={channelModalOpen}
        width={LAYOUT.modalWidth}
        confirmLoading={save.isPending}
        onCancel={() => setChannelModalOpen(false)}
        onOk={() => void handleSaveChannels()}
        okText={bi('保存', 'Save')}
      >
        <Form
          form={channelForm}
          layout="horizontal"
          labelCol={{ flex: '88px' }}
          wrapperCol={{ flex: 1 }}
        >
          <Form.Item
            name="channelIds"
            label={bi('告警渠道', 'Alert Channels')}
            rules={[
              {
                required: true,
                type: 'array',
                min: 1,
                message: bi(
                  '请至少选择一个告警渠道',
                  'Please select at least one alert channel',
                ),
              },
            ]}
            extra={bi(
              '渠道名称前已标注渠道类型（如 [邮箱]、[Webhook]），发送时将自动套用对应通知模板。',
              'Channel types are prefixed to channel names (e.g. [Email], [Webhook]); the corresponding notification template is applied automatically when sending.',
            )}
          >
            <Select
              mode="multiple"
              allowClear
              loading={channelsQuery.isFetching}
              optionFilterProp="label"
              placeholder={bi('请选择告警渠道', 'Select alert channels')}
              options={channelOptions}
            />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
