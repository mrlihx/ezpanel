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
        vars.restart ? '配置已保存并重启隧道服务' : '隧道配置已保存',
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
                    Cloudflare Tunnel 宿主机守护进程，无需公网 IP
                    即可安全穿透本机与内网服务。
                  </Typography.Text>
                  <Button
                    onClick={() => void configQuery.refetch()}
                    loading={configQuery.isFetching}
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
                      <Tag
                        color={configQuery.data?.hasToken ? 'green' : 'warning'}
                      >
                        {configQuery.data?.hasToken
                          ? '已配置 Token'
                          : '未配置 Token'}
                      </Tag>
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
                  <Descriptions.Item label="安装目录">
                    <Typography.Text code>
                      {app.installDir || '—'}
                    </Typography.Text>
                  </Descriptions.Item>
                  <Descriptions.Item label="配置文件">
                    <Typography.Text code>
                      {configQuery.data?.envPath || '—'}
                    </Typography.Text>
                  </Descriptions.Item>
                  <Descriptions.Item label="日志文件">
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
            label: '隧道配置',
            children: (
              <div className="app-settings-stack">
                <div className="app-settings-toolbar">
                  <Typography.Text type="secondary">
                    在 Cloudflare Zero Trust 控制台创建 Tunnel 后，复制 --token
                    后的密钥填入下方。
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
                      仅保存
                    </Button>
                    <Button
                      type="primary"
                      loading={saveMutation.isPending}
                      onClick={() => form.submit()}
                    >
                      保存并重启
                    </Button>
                  </Space>
                </div>

                <Alert
                  type="info"
                  showIcon
                  message="首次填写 Token 后点击「保存并重启」即可自动建立隧道连接。"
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
                        ? '已保存 Token，留空将沿用现有配置'
                        : '从 Cloudflare Zero Trust → Networks → Tunnels 获取'
                    }
                  >
                    <Input.Password
                      autoComplete="new-password"
                      disabled={clearToken}
                      placeholder={
                        configQuery.data?.hasToken
                          ? '留空沿用已有 Tunnel Token'
                          : '请输入 eyJhIjoi... 开头的 Tunnel Token'
                      }
                    />
                  </Form.Item>
                  {configQuery.data?.hasToken && (
                    <Form.Item
                      name="clearToken"
                      label="已有 Token"
                      valuePropName="checked"
                    >
                      <Checkbox
                        onChange={(e) => {
                          if (e.target.checked)
                            form.setFieldValue('token', undefined);
                        }}
                      >
                        清除已保存的 Tunnel Token
                      </Checkbox>
                    </Form.Item>
                  )}
                  <Form.Item
                    name="extraArgs"
                    label="附加参数"
                    extra="选填，例如 --protocol http2（部分网络 UDP 受限时推荐）"
                  >
                    <Input
                      autoComplete="off"
                      placeholder="例如 --protocol http2"
                    />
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
                <SoftwareLogContent url="/api/software/cloudflared/logs?source=file" />
              </Suspense>
            ),
          },
        ]}
      />
    </Modal>
  );
}
