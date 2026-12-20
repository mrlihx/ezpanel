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
import { bi } from '../../i18n';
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
        void message.info(
          bi(
            '请打开下方授权链接完成节点登录',
            'Open the authorization link below to complete node login',
          ),
        );
      } else {
        void message.success(bi('Tailscale 已连接', 'Tailscale connected'));
      }
      await refreshStatus();
    },
  });

  const downMutation = useMutation({
    mutationFn: tailscaleDown,
    onSuccess: async () => {
      void message.success(
        bi('Tailscale 已断开连接', 'Tailscale disconnected'),
      );
      await refreshStatus();
    },
  });

  const logoutMutation = useMutation({
    mutationFn: tailscaleLogout,
    onSuccess: async () => {
      void message.success(
        bi('已注销 Tailscale 节点登录', 'Logged out of Tailscale node'),
      );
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
      title={bi(`${app.name} 服务设置`, `${app.name} Service Settings`)}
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
            label: bi('服务管理', 'Service'),
            children: (
              <div className="app-settings-stack">
                <div className="app-settings-toolbar">
                  <Typography.Text type="secondary">
                    {bi(
                      '基于 WireGuard 的零配置内网组网守护进程，支持官方网络与自建 Headscale 控制面。',
                      'Zero-config WireGuard mesh VPN daemon supporting both official Tailscale and self-hosted Headscale control servers.',
                    )}
                  </Typography.Text>
                  <Button
                    onClick={() => void statusQuery.refetch()}
                    loading={statusQuery.isFetching}
                  >
                    {bi('刷新', 'Refresh')}
                  </Button>
                </div>

                <div className="app-settings-section">
                  <div className="app-settings-row">
                    <Space size="small" wrap>
                      <Badge
                        status={isRunning ? 'success' : 'default'}
                        text={
                          isRunning
                            ? bi('运行中', 'Running')
                            : bi('已停止', 'Stopped')
                        }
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
                            {bi('重启', 'Restart')}
                          </Button>
                          <Button
                            disabled={busy}
                            onClick={() => control('stop')}
                          >
                            {bi('停止', 'Stop')}
                          </Button>
                        </>
                      ) : (
                        <Button
                          type="primary"
                          disabled={busy}
                          onClick={() => control('start')}
                        >
                          {bi('启动', 'Start')}
                        </Button>
                      )}
                      <Button danger disabled={busy} onClick={uninstall}>
                        {bi('卸载', 'Uninstall')}
                      </Button>
                    </Space>
                  </div>
                </div>

                <Descriptions bordered size="small" column={1}>
                  <Descriptions.Item label={bi('所属网络', 'Tailnet')}>
                    {net?.tailnetName || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label={bi('节点名称', 'Node Name')}>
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
                      bi(
                        '未分配（请先在「组网配置」中登录连接）',
                        'Not assigned (log in and connect under Network first)',
                      )
                    )}
                  </Descriptions.Item>
                  <Descriptions.Item
                    label={bi('安装目录', 'Install Directory')}
                  >
                    <Typography.Text code>
                      {app.installDir || '—'}
                    </Typography.Text>
                  </Descriptions.Item>
                  <Descriptions.Item label={bi('日志文件', 'Log File')}>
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
            label: bi('组网配置', 'Network'),
            children: (
              <div className="app-settings-stack">
                <div className="app-settings-toolbar">
                  <Typography.Text type="secondary">
                    {bi(
                      '填写预授权 Auth Key 可免交互一键接入，留空点击连接将生成浏览器授权链接。',
                      'Enter a pre-authorized Auth Key for one-click non-interactive login, or leave it empty and click Connect to generate a browser login link.',
                    )}
                  </Typography.Text>
                  <Space wrap>
                    <Button
                      danger
                      loading={logoutMutation.isPending}
                      disabled={!isRunning}
                      onClick={() => logoutMutation.mutate()}
                    >
                      {bi('注销登录', 'Log Out')}
                    </Button>
                    <Button
                      loading={downMutation.isPending}
                      disabled={!isRunning}
                      onClick={() => downMutation.mutate()}
                    >
                      {bi('断开连接', 'Disconnect')}
                    </Button>
                    <Button
                      type="primary"
                      loading={upMutation.isPending}
                      disabled={!isRunning}
                      onClick={() => form.submit()}
                    >
                      {bi('连接 / 应用', 'Connect / Apply')}
                    </Button>
                  </Space>
                </div>

                {authUrl && (
                  <Alert
                    type="warning"
                    showIcon
                    message={bi(
                      '请在浏览器中打开以下链接完成节点授权登录',
                      'Open the following link in your browser to authorize this node',
                    )}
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
                    extra={bi(
                      'Tailscale / Headscale 预授权密钥（tskey-auth-...），留空则生成登录链接',
                      'Tailscale / Headscale pre-auth key (tskey-auth-...); leave empty to generate a login link',
                    )}
                  >
                    <Input.Password
                      autoComplete="new-password"
                      placeholder={bi(
                        '选填，例如 tskey-auth-xxxxxxxx',
                        'Optional, e.g. tskey-auth-xxxxxxxx',
                      )}
                    />
                  </Form.Item>
                  <Form.Item
                    name="loginServer"
                    label={bi('控制服务器', 'Control Server')}
                    extra={bi(
                      '使用官方 Tailscale 请留空；接入自建 Headscale 时填写访问地址',
                      'Leave empty for official Tailscale; enter the server URL for self-hosted Headscale',
                    )}
                  >
                    <Input
                      autoComplete="off"
                      placeholder={bi(
                        '选填，例如 https://hs.example.com',
                        'Optional, e.g. https://hs.example.com',
                      )}
                    />
                  </Form.Item>
                  <Form.Item
                    name="hostname"
                    label={bi('节点主机名', 'Node Hostname')}
                    extra={bi(
                      '选填，自定义该机器在 Tailnet 中显示的名称',
                      'Optional; customize the machine name shown in your Tailnet',
                    )}
                  >
                    <Input
                      autoComplete="off"
                      placeholder={bi(
                        '默认使用系统主机名',
                        'Defaults to system hostname',
                      )}
                    />
                  </Form.Item>
                  <Form.Item
                    name="advertiseRoutes"
                    label={bi('宣告子网路由', 'Advertise Routes')}
                    extra={bi(
                      '选填，多个网段用英文逗号分隔，例如 192.168.10.0/24',
                      'Optional; comma-separated CIDR ranges, e.g. 192.168.10.0/24',
                    )}
                  >
                    <Input
                      autoComplete="off"
                      placeholder={bi(
                        '例如 192.168.10.0/24',
                        'e.g. 192.168.10.0/24',
                      )}
                    />
                  </Form.Item>
                  <Form.Item
                    name="acceptRoutes"
                    label={bi('接受子网路由', 'Accept Routes')}
                    valuePropName="checked"
                  >
                    <Switch />
                  </Form.Item>
                  <Form.Item
                    name="advertiseExitNode"
                    label={bi('作为出口节点', 'Advertise Exit Node')}
                    valuePropName="checked"
                    extra={bi(
                      '开启后允许同网络内其他设备通过本机转发公网流量',
                      'Allow other devices on the same network to route internet traffic through this machine',
                    )}
                  >
                    <Switch />
                  </Form.Item>
                </ApplicationSettingsForm>
              </div>
            ),
          },
          {
            key: 'logs',
            label: bi('运行日志', 'Logs'),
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
