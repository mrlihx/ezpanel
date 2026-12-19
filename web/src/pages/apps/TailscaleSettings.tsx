import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Descriptions,
  Form,
  Grid,
  Input,
  Modal,
  Skeleton,
  Space,
  Switch,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  getTailscaleStatus,
  tailscaleDown,
  tailscaleLogout,
  tailscaleUp,
} from '../../api/software';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import {
  appSettingsModalStyles,
  type ApplicationSettingsProps,
} from './ApplicationSettings';

const SoftwareLogContent = lazy(() => import('./SoftwareLogContent'));

export default function TailscaleSettings({
  app,
  busy,
  control,
  uninstall,
  onClose,
}: ApplicationSettingsProps) {
  const { message } = App.useApp();
  const { md } = Grid.useBreakpoint();
  const queryClient = useQueryClient();
  const [tab, setTab] = useState('service');
  const [form] = Form.useForm<{
    authKey?: string;
    loginServer?: string;
    hostname?: string;
    acceptRoutes?: boolean;
    advertiseRoutes?: string;
    advertiseExitNode?: boolean;
  }>();

  const statusQuery = useQuery({
    queryKey: ['software-tailscale-status'],
    queryFn: ({ signal }) => getTailscaleStatus(signal),
  });

  const refreshStatus = () =>
    Promise.all([
      queryClient.invalidateQueries({
        queryKey: ['software-tailscale-status'],
      }),
      queryClient.invalidateQueries({ queryKey: ['software-catalog'] }),
    ]);

  const upMutation = useMutation({
    mutationFn: tailscaleUp,
    onSuccess: async (res) => {
      if (res.authUrl) {
        void message.info('请打开下方授权链接完成节点登录');
      } else {
        void message.success('Tailscale 已连接');
      }
      await refreshStatus();
    },
  });

  const downMutation = useMutation({
    mutationFn: tailscaleDown,
    onSuccess: async () => {
      void message.success('Tailscale 已断开连接');
      await refreshStatus();
    },
  });

  const logoutMutation = useMutation({
    mutationFn: tailscaleLogout,
    onSuccess: async () => {
      void message.success('已注销 Tailscale 节点登录');
      await refreshStatus();
    },
  });

  const isRunning = Boolean(app.running);
  const net = statusQuery.data;
  const authUrl = upMutation.data?.authUrl || net?.authUrl;

  return (
    <Modal
      open
      centered
      title={`${app.name} 服务设置`}
      width={1040}
      styles={appSettingsModalStyles}
      footer={null}
      maskClosable={false}
      onCancel={onClose}
      destroyOnHidden
    >
      <Tabs
        className="app-settings-tabs"
        tabPosition={md ? 'left' : 'top'}
        activeKey={tab}
        onChange={setTab}
        destroyOnHidden
        items={[
          {
            key: 'service',
            label: '服务管理',
            children: (
              <div className="app-settings-stack">
                <div className="app-settings-toolbar">
                  <Typography.Text type="secondary">
                    基于 WireGuard 的零配置内网组网守护进程，支持官方网络与自建
                    Headscale 控制面。
                  </Typography.Text>
                  <Button
                    onClick={() => void statusQuery.refetch()}
                    loading={statusQuery.isFetching}
                  >
                    刷新
                  </Button>
                </div>

                <div className="app-settings-section">
                  <div className="app-settings-row">
                    <Space size="small" wrap>
                      <Badge
                        status={isRunning ? 'success' : 'default'}
                        text={isRunning ? '运行中' : '已停止'}
                      />
                      {app.version && (
                        <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                          v{app.version}
                        </Tag>
                      )}
                      {net?.backendState && (
                        <Tag
                          color={
                            net.backendState === 'Running'
                              ? 'success'
                              : 'warning'
                          }
                        >
                          {net.backendState}
                        </Tag>
                      )}
                    </Space>
                    <Space wrap>
                      {isRunning ? (
                        <>
                          <Button
                            disabled={busy}
                            onClick={() => control('restart')}
                          >
                            重启
                          </Button>
                          <Button
                            disabled={busy}
                            onClick={() => control('stop')}
                          >
                            停止
                          </Button>
                        </>
                      ) : (
                        <Button
                          type="primary"
                          disabled={busy}
                          onClick={() => control('start')}
                        >
                          启动
                        </Button>
                      )}
                      <Button danger disabled={busy} onClick={uninstall}>
                        卸载
                      </Button>
                    </Space>
                  </div>
                </div>

                <Descriptions bordered size="small" column={1}>
                  <Descriptions.Item label="所属网络">
                    {net?.tailnetName || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label="节点名称">
                    {net?.hostName || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label="Tailscale IP">
                    {net?.tailscaleIps?.length ? (
                      <Space wrap>
                        {net.tailscaleIps.map((ip) => (
                          <Typography.Text key={ip} code copyable>
                            {ip}
                          </Typography.Text>
                        ))}
                      </Space>
                    ) : (
                      '未分配（请先在「组网配置」中登录连接）'
                    )}
                  </Descriptions.Item>
                  <Descriptions.Item label="安装目录">
                    <Typography.Text code>
                      {app.installDir || '—'}
                    </Typography.Text>
                  </Descriptions.Item>
                  <Descriptions.Item label="日志文件">
                    <Typography.Text code>
                      {net?.logPath || '—'}
                    </Typography.Text>
                  </Descriptions.Item>
                </Descriptions>
              </div>
            ),
          },
          {
            key: 'network',
            label: '组网配置',
            children: (
              <div className="app-settings-stack">
                <div className="app-settings-toolbar">
                  <Typography.Text type="secondary">
                    填写预授权 Auth Key
                    可免交互一键接入，留空点击连接将生成浏览器授权链接。
                  </Typography.Text>
                  <Space wrap>
                    <Button
                      danger
                      loading={logoutMutation.isPending}
                      disabled={!isRunning}
                      onClick={() => logoutMutation.mutate()}
                    >
                      注销登录
                    </Button>
                    <Button
                      loading={downMutation.isPending}
                      disabled={!isRunning}
                      onClick={() => downMutation.mutate()}
                    >
                      断开连接
                    </Button>
                    <Button
                      type="primary"
                      loading={upMutation.isPending}
                      disabled={!isRunning}
                      onClick={() => form.submit()}
                    >
                      连接 / 应用
                    </Button>
                  </Space>
                </div>

                {authUrl && (
                  <Alert
                    type="warning"
                    showIcon
                    message="请在浏览器中打开以下链接完成节点授权登录"
                    description={
                      <Typography.Link
                        href={authUrl}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {authUrl}
                      </Typography.Link>
                    }
                  />
                )}

                <ApplicationSettingsForm
                  form={form}
                  initialValues={{
                    acceptRoutes: false,
                    advertiseExitNode: false,
                  }}
                  onFinish={(values) => upMutation.mutate(values)}
                >
                  <Form.Item
                    name="authKey"
                    label="Auth Key"
                    extra="Tailscale / Headscale 预授权密钥（tskey-auth-...），留空则生成登录链接"
                  >
                    <Input.Password
                      autoComplete="new-password"
                      placeholder="选填，例如 tskey-auth-xxxxxxxx"
                    />
                  </Form.Item>
                  <Form.Item
                    name="loginServer"
                    label="控制服务器"
                    extra="使用官方 Tailscale 请留空；接入自建 Headscale 时填写访问地址"
                  >
                    <Input
                      autoComplete="off"
                      placeholder="选填，例如 https://hs.example.com"
                    />
                  </Form.Item>
                  <Form.Item
                    name="hostname"
                    label="节点主机名"
                    extra="选填，自定义该机器在 Tailnet 中显示的名称"
                  >
                    <Input
                      autoComplete="off"
                      placeholder="默认使用系统主机名"
                    />
                  </Form.Item>
                  <Form.Item
                    name="advertiseRoutes"
                    label="宣告子网路由"
                    extra="选填，多个网段用英文逗号分隔，例如 192.168.10.0/24"
                  >
                    <Input
                      autoComplete="off"
                      placeholder="例如 192.168.10.0/24"
                    />
                  </Form.Item>
                  <Form.Item
                    name="acceptRoutes"
                    label="接受子网路由"
                    valuePropName="checked"
                  >
                    <Switch />
                  </Form.Item>
                  <Form.Item
                    name="advertiseExitNode"
                    label="作为出口节点"
                    valuePropName="checked"
                    extra="开启后允许同网络内其他设备通过本机转发公网流量"
                  >
                    <Switch />
                  </Form.Item>
                </ApplicationSettingsForm>
              </div>
            ),
          },
          {
            key: 'logs',
            label: '运行日志',
            children: (
              <Suspense fallback={<Skeleton active />}>
                <SoftwareLogContent url="/api/software/tailscale/logs?source=file" />
              </Suspense>
            ),
          },
        ]}
      />
    </Modal>
  );
}
