import { lazy, Suspense, useEffect, useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Checkbox,
  Descriptions,
  Form,
  Grid,
  Input,
  Modal,
  Skeleton,
  Space,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  getCloudflaredConfig,
  saveCloudflaredConfig,
} from '../../api/software';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { bi } from '../../i18n';
import {
  appSettingsModalStyles,
  type ApplicationSettingsProps,
} from './ApplicationSettings';

const SoftwareLogContent = lazy(() => import('./SoftwareLogContent'));

export default function CloudflaredSettings({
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
    token?: string;
    clearToken?: boolean;
    extraArgs?: string;
  }>();
  const clearToken = Form.useWatch('clearToken', form);

  const configQuery = useQuery({
    queryKey: ['software-cloudflared-config'],
    queryFn: ({ signal }) => getCloudflaredConfig(signal),
  });

  useEffect(() => {
    if (configQuery.data) {
      form.setFieldsValue({
        extraArgs: configQuery.data.extraArgs || '',
        clearToken: false,
      });
    }
  }, [configQuery.data, form]);

  const saveMutation = useMutation({
    mutationFn: (payload: {
      token?: string;
      clearToken?: boolean;
      extraArgs?: string;
      restart?: boolean;
    }) => saveCloudflaredConfig(payload),
    onSuccess: async (_, vars) => {
      form.setFieldValue('token', undefined);
      form.setFieldValue('clearToken', false);
      void message.success(
        vars.restart
          ? bi(
              '配置已保存并重启隧道服务',
              'Configuration saved and tunnel service restarted',
            )
          : bi('隧道配置已保存', 'Tunnel configuration saved'),
      );
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: ['software-cloudflared-config'],
        }),
        queryClient.invalidateQueries({ queryKey: ['software-catalog'] }),
      ]);
    },
  });

  const isRunning = Boolean(app.running);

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
                      'Cloudflare Tunnel 宿主机守护进程，无需公网 IP 即可安全穿透本机与内网服务。',
                      'Cloudflare Tunnel host daemon for securely exposing local and private services without a public IP.',
                    )}
                  </Typography.Text>
                  <Button
                    onClick={() => void configQuery.refetch()}
                    loading={configQuery.isFetching}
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
                      <Tag
                        color={configQuery.data?.hasToken ? 'green' : 'warning'}
                      >
                        {configQuery.data?.hasToken
                          ? bi('已配置 Token', 'Token Configured')
                          : bi('未配置 Token', 'Token Not Configured')}
                      </Tag>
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
                  <Descriptions.Item
                    label={bi('安装目录', 'Install Directory')}
                  >
                    <Typography.Text code>
                      {app.installDir || '—'}
                    </Typography.Text>
                  </Descriptions.Item>
                  <Descriptions.Item label={bi('配置文件', 'Config File')}>
                    <Typography.Text code>
                      {configQuery.data?.envPath || '—'}
                    </Typography.Text>
                  </Descriptions.Item>
                  <Descriptions.Item label={bi('日志文件', 'Log File')}>
                    <Typography.Text code>
                      {configQuery.data?.logPath || '—'}
                    </Typography.Text>
                  </Descriptions.Item>
                </Descriptions>
              </div>
            ),
          },
          {
            key: 'config',
            label: bi('隧道配置', 'Tunnel Config'),
            children: (
              <div className="app-settings-stack">
                <div className="app-settings-toolbar">
                  <Typography.Text type="secondary">
                    {bi(
                      '在 Cloudflare Zero Trust 控制台创建 Tunnel 后，复制 --token 后的密钥填入下方。',
                      'After creating a Tunnel in the Cloudflare Zero Trust dashboard, copy the token after --token and paste it below.',
                    )}
                  </Typography.Text>
                  <Space>
                    <Button
                      loading={saveMutation.isPending}
                      onClick={() =>
                        saveMutation.mutate({
                          ...form.getFieldsValue(),
                          restart: false,
                        })
                      }
                    >
                      {bi('仅保存', 'Save Only')}
                    </Button>
                    <Button
                      type="primary"
                      loading={saveMutation.isPending}
                      onClick={() => form.submit()}
                    >
                      {bi('保存并重启', 'Save & Restart')}
                    </Button>
                  </Space>
                </div>

                <Alert
                  type="info"
                  showIcon
                  message={bi(
                    '首次填写 Token 后点击「保存并重启」即可自动建立隧道连接。',
                    'After entering the Token for the first time, click "Save & Restart" to establish the tunnel automatically.',
                  )}
                />

                <ApplicationSettingsForm
                  form={form}
                  onFinish={(values) =>
                    saveMutation.mutate({ ...values, restart: true })
                  }
                >
                  <Form.Item
                    name="token"
                    label="Tunnel Token"
                    extra={
                      configQuery.data?.hasToken
                        ? bi(
                            '已保存 Token，留空将沿用现有配置',
                            'Token saved; leave empty to keep the current configuration',
                          )
                        : bi(
                            '从 Cloudflare Zero Trust → Networks → Tunnels 获取',
                            'Obtained from Cloudflare Zero Trust → Networks → Tunnels',
                          )
                    }
                  >
                    <Input.Password
                      autoComplete="new-password"
                      disabled={clearToken}
                      placeholder={
                        configQuery.data?.hasToken
                          ? bi(
                              '留空沿用已有 Tunnel Token',
                              'Leave empty to keep existing Tunnel Token',
                            )
                          : bi(
                              '请输入 eyJhIjoi... 开头的 Tunnel Token',
                              'Enter the Tunnel Token starting with eyJhIjoi...',
                            )
                      }
                    />
                  </Form.Item>
                  {configQuery.data?.hasToken && (
                    <Form.Item
                      name="clearToken"
                      label={bi('已有 Token', 'Existing Token')}
                      valuePropName="checked"
                    >
                      <Checkbox
                        onChange={(e) => {
                          if (e.target.checked)
                            form.setFieldValue('token', undefined);
                        }}
                      >
                        {bi(
                          '清除已保存的 Tunnel Token',
                          'Clear saved Tunnel Token',
                        )}
                      </Checkbox>
                    </Form.Item>
                  )}
                  <Form.Item
                    name="extraArgs"
                    label={bi('附加参数', 'Extra Arguments')}
                    extra={bi(
                      '选填，例如 --protocol http2（部分网络 UDP 受限时推荐）',
                      'Optional, e.g. --protocol http2 (recommended when UDP is restricted)',
                    )}
                  >
                    <Input
                      autoComplete="off"
                      placeholder={bi(
                        '例如 --protocol http2',
                        'e.g. --protocol http2',
                      )}
                    />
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
                <SoftwareLogContent url="/api/software/cloudflared/logs?source=file" />
              </Suspense>
            ),
          },
        ]}
      />
    </Modal>
  );
}
