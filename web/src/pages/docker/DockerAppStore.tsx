import { useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from 'react-router-dom';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Radio,
  Row,
  Segmented,
  Select,
  Skeleton,
  Space,
  Tag,
  Typography,
} from 'antd';
import {
  Box,
  ExternalLink,
  Rocket,
  RotateCw,
  Search,
  Settings,
} from 'lucide-react';
import {
  deployDockerApp,
  dockerAppAddresses,
  dockerAppDatabaseInstances,
  dockerAppConfig,
  dockerAppStore,
  refreshDockerAppStore,
  retryDockerApp,
  type DockerAppDatabase,
  type DockerAppEnvField,
  type DockerAppItem,
} from '../../api/docker';
import { useMessageBox } from '../../stores/messageBox';
import { LAYOUT, SPACING } from '../../styles/tokens';
import DockerAppStoreSourceModal from './DockerAppStoreSourceModal';

const BASE_CATEGORIES = [
  '全部',
  '已安装',
  'AI/大模型',
  '建站/博客',
  '网盘/文件',
  '开发/运维',
  '效率/工具',
  '中间件',
  'DevOps',
  '邮局',
  '监控/安全',
];

const CATEGORY_COLORS: Record<string, string> = {
  'AI/大模型': 'magenta',
  '建站/博客': 'blue',
  '网盘/文件': 'cyan',
  '开发/运维': 'purple',
  '效率/工具': 'green',
  中间件: 'geekblue',
  DevOps: 'purple',
  邮局: 'volcano',
  '监控/安全': 'orange',
};

type DeployFormValues = {
  imageTag?: string;
  projectName: string;
  port: number;
  domain?: string;
  databaseInstances?: Partial<Record<DockerAppDatabase, string>>;
  createDatabase?: boolean;
  env?: Record<string, string>;
};

const DATABASE_LABELS = {
  mysql: 'MySQL',
  postgresql: 'PostgreSQL',
  redis: 'Redis',
};
const DEPLOYMENT_LABELS = {
  running: { status: 'success', text: '运行中' },
  starting: { status: 'processing', text: '启动中' },
  deploying: { status: 'processing', text: '部署中' },
  partial: { status: 'warning', text: '部分运行' },
  error: { status: 'error', text: '启动失败' },
  stopped: { status: 'default', text: '已停止' },
  unknown: { status: 'default', text: '状态未知' },
} as const;

function randomPassword(format?: DockerAppEnvField['secretFormat']) {
  if (format === 'hex32') {
    return Array.from(crypto.getRandomValues(new Uint8Array(32)), (byte) =>
      byte.toString(16).padStart(2, '0'),
    ).join('');
  }
  if (format === 'base64url') {
    return btoa(
      String.fromCharCode(...crypto.getRandomValues(new Uint8Array(64))),
    )
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');
  }
  if (format === 'base64') {
    return btoa(
      String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32))),
    );
  }
  if (format === 'uuid') {
    const bytes = crypto.getRandomValues(new Uint8Array(16));
    bytes[6] = (bytes[6] & 15) | 64;
    bytes[8] = (bytes[8] & 63) | 128;
    const hex = Array.from(bytes, (byte) =>
      byte.toString(16).padStart(2, '0'),
    ).join('');
    return [
      hex.slice(0, 8),
      hex.slice(8, 12),
      hex.slice(12, 16),
      hex.slice(16, 20),
      hex.slice(20),
    ].join('-');
  }
  const chars =
    'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_';
  return (
    Array.from(
      crypto.getRandomValues(new Uint8Array(24)),
      (byte) => chars[byte & 63],
    ).join('') + 'Aa1!'
  );
}

export default function DockerAppStore() {
  const { message } = App.useApp();
  const navigate = useNavigate();
  const client = useQueryClient();
  const [category, setCategory] = useState<string>('全部');
  const [keyword, setKeyword] = useState('');
  const [sourceSettingsOpen, setSourceSettingsOpen] = useState(false);
  const [selectedApp, setSelectedApp] = useState<DockerAppItem>();
  const [submitting, setSubmitting] = useState(false);
  const [retrying, setRetrying] = useState<string>();
  const [form] = Form.useForm<DeployFormValues>();
  const databaseEngines = selectedApp?.databases ?? [];

  const query = useQuery({
    queryKey: ['docker-appstore'],
    queryFn: ({ signal }) => dockerAppStore(signal),
    refetchInterval: 10000,
  });
  const refresh = useMutation({
    mutationFn: refreshDockerAppStore,
    onSuccess: async () => {
      const result = await query.refetch();
      if (result.isSuccess) void message.success('应用列表和部署配置已更新');
    },
    onError: () => {
      void query.refetch();
    },
  });
  const instances = useQuery({
    queryKey: ['docker-appstore-databases', selectedApp?.id],
    queryFn: ({ signal }) =>
      dockerAppDatabaseInstances(selectedApp!.id, signal),
    enabled: databaseEngines.length > 0,
    staleTime: 0,
  });
  const addresses = useQuery({
    queryKey: ['docker-appstore-addresses', selectedApp?.id],
    queryFn: ({ signal }) => dockerAppAddresses(selectedApp!.id, signal),
    enabled: selectedApp?.envFields.some((field) => field.address) === true,
    staleTime: 60000,
  });
  useEffect(() => {
    for (const [key, value] of Object.entries(
      addresses.data?.addresses ?? {},
    )) {
      const path: ['env', string] = ['env', key];
      if (!form.isFieldTouched(path) && !form.getFieldValue(path))
        form.setFieldValue(path, value);
    }
  }, [form, selectedApp, addresses.data]);
  const canManageDatabase = instances.data?.canManageDatabase === true;
  const canDeploy =
    !instances.isError &&
    databaseEngines.every(
      (engine) =>
        Boolean(instances.data?.instances[engine]?.length) &&
        (engine !== 'redis' || canManageDatabase),
    );

  const categories = useMemo(() => {
    const list = [...BASE_CATEGORIES];
    for (const item of query.data?.list ?? []) {
      if (item.category && !list.includes(item.category)) {
        list.push(item.category);
      }
    }
    return list;
  }, [query.data?.list]);

  const filtered = useMemo(() => {
    const list = query.data?.list ?? [];
    const term = keyword.trim().toLowerCase();
    return list.filter((item) => {
      if (
        category === '已安装'
          ? !item.installed
          : category !== '全部' && item.category !== category
      )
        return false;
      if (!term) return true;
      return `${item.name} ${item.id} ${item.description} ${item.image} ${item.category}`
        .toLowerCase()
        .includes(term);
    });
  }, [query.data?.list, category, keyword]);

  const loadConfig = useMutation({
    mutationFn: (app: DockerAppItem) =>
      dockerAppConfig(app.id, app.catalogRevision),
    onSuccess: (details, app) => openDeploy({ ...app, ...details }),
  });

  function openDeploy(app: DockerAppItem) {
    const envDefaults: Record<string, string> = {};
    for (const field of app.envFields ?? []) {
      envDefaults[field.key] = field.autoGenerate
        ? randomPassword(field.secretFormat)
        : field.defaultValue;
    }
    if (app.id === 'open-webui') {
      const ollama = query.data?.list.find(
        (item) => item.id === 'ollama' && item.canConnect,
      );
      if (ollama?.projectName)
        envDefaults.OLLAMA_BASE_URL = `http://${ollama.projectName}-ollama:11434`;
    }
    form.resetFields();
    form.setFieldsValue({
      imageTag: app.imageRepository ? 'latest' : undefined,
      projectName: app.installed
        ? `ezapp-${app.id}-${Date.now().toString(36)}`
        : `ezapp-${app.id}`,
      port: app.defaultPort,
      domain: '',
      createDatabase: false,
      env: envDefaults,
    });
    setSelectedApp(app);
  }

  async function handleDeploy(values: DeployFormValues) {
    if (!selectedApp || !canDeploy) return;
    setSubmitting(true);
    try {
      const result = await deployDockerApp({
        appId: selectedApp.id,
        catalogRevision: selectedApp.catalogRevision,
        imageTag: values.imageTag,
        projectName: values.projectName.trim(),
        port: Number(values.port),
        domain: values.domain?.trim() || undefined,
        databaseInstances: values.databaseInstances,
        createDatabase: canManageDatabase && values.createDatabase,
        env: values.env ?? {},
      });
      useMessageBox.getState().show(result.taskId);
      message.success(`已提交 ${selectedApp.name} 一键部署任务`);
      setSelectedApp(undefined);
      void client.invalidateQueries({ queryKey: ['docker-appstore'] });
      void client.invalidateQueries({ queryKey: ['compose-projects'] });
    } catch {
      // 请求层已提示部署错误。
    } finally {
      setSubmitting(false);
    }
  }

  async function handleRetry(app: DockerAppItem) {
    if (!app.projectName) return;
    setRetrying(app.id);
    try {
      const result = await retryDockerApp(app.id, app.projectName);
      useMessageBox.getState().show(result.taskId);
      void client.invalidateQueries({ queryKey: ['docker-appstore'] });
    } catch {
      // 请求层已提示部署错误。
    } finally {
      setRetrying(undefined);
    }
  }

  return (
    <>
      <Flex
        justify="space-between"
        align="center"
        gap={SPACING.md}
        wrap
        style={{ marginBottom: SPACING.lg }}
      >
        <div style={{ maxWidth: '100%', overflowX: 'auto' }}>
          <Segmented
            value={category}
            onChange={(val) => setCategory(String(val))}
            options={categories}
          />
        </div>
        <Space wrap>
          <Input
            allowClear
            prefix={<Search size={15} strokeWidth={1.9} />}
            aria-label="搜索 Docker 应用"
            placeholder="搜索应用名称、镜像或描述"
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
          />
          <Button
            icon={<Settings size={16} strokeWidth={1.9} />}
            onClick={() => setSourceSettingsOpen(true)}
            aria-label="应用商店设置"
            title="应用商店设置"
          />
          <Button
            icon={<RotateCw size={16} strokeWidth={1.9} />}
            loading={refresh.isPending || query.isFetching}
            onClick={() => refresh.mutate()}
            aria-label="刷新 Docker 应用商店"
            title="刷新"
          />
        </Space>
      </Flex>

      {sourceSettingsOpen && (
        <DockerAppStoreSourceModal
          onClose={() => setSourceSettingsOpen(false)}
          onSaved={() => void query.refetch()}
        />
      )}

      {query.error && (
        <Alert
          type="error"
          showIcon
          style={{ marginBottom: SPACING.lg }}
          message="Docker 应用目录加载失败"
          description={query.error.message}
          action={<Button onClick={() => void query.refetch()}>重试</Button>}
        />
      )}

      {query.isPending ? (
        <Row gutter={[16, 16]}>
          {Array.from({ length: 8 }).map((_, idx) => (
            <Col xs={24} sm={12} lg={8} xl={6} key={idx}>
              <Card size="small">
                <Skeleton active paragraph={{ rows: 3 }} />
              </Card>
            </Col>
          ))}
        </Row>
      ) : filtered.length === 0 ? (
        <Empty
          description={
            query.data?.catalogReady === false
              ? '应用目录暂未同步，请刷新重试'
              : '暂无符合条件的 Docker 应用'
          }
        />
      ) : (
        <Row gutter={[16, 16]}>
          {filtered.map((app) => (
            <Col xs={24} sm={12} lg={8} xl={6} key={app.id}>
              <Card
                size="small"
                hoverable
                style={{
                  height: '100%',
                  display: 'flex',
                  flexDirection: 'column',
                }}
                styles={{
                  body: {
                    flex: 1,
                    display: 'flex',
                    flexDirection: 'column',
                    justifyContent: 'space-between',
                    gap: 12,
                  },
                }}
              >
                <div>
                  <Flex
                    justify="space-between"
                    align="flex-start"
                    gap={8}
                    style={{ marginBottom: 8 }}
                  >
                    <Space size={8} align="center">
                      <span
                        className="apple-app-icon"
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                        }}
                      >
                        <Box size={15} strokeWidth={1.9} />
                      </span>
                      <Typography.Link
                        href={app.registryUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        strong
                        style={{ fontSize: 15 }}
                      >
                        {app.name}
                      </Typography.Link>
                    </Space>
                    <Tag
                      color={CATEGORY_COLORS[app.category] ?? 'default'}
                      style={{ marginInlineEnd: 0, flexShrink: 0 }}
                    >
                      {app.category}
                    </Tag>
                  </Flex>

                  <Typography.Paragraph
                    type="secondary"
                    ellipsis={{ rows: 2 }}
                    style={{ marginBottom: 8, minHeight: 44, fontSize: 13 }}
                  >
                    {app.description}
                  </Typography.Paragraph>

                  <Flex justify="space-between" align="center" wrap gap={4}>
                    <Typography.Text
                      code
                      ellipsis
                      style={{ fontSize: 12, maxWidth: '72%' }}
                      title={app.image || undefined}
                    >
                      {app.image}
                    </Typography.Text>
                    {app.installed && (
                      <Badge
                        {...(DEPLOYMENT_LABELS[
                          app.status as keyof typeof DEPLOYMENT_LABELS
                        ] ?? DEPLOYMENT_LABELS.unknown)}
                      />
                    )}
                    {app.unavailable && <Tag color="warning">暂停新装</Tag>}
                  </Flex>
                  {app.unavailable && (
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {app.unavailable}
                    </Typography.Text>
                  )}
                  {app.dataDir && (
                    <Typography.Text
                      copyable={{ text: app.dataDir }}
                      ellipsis={{ tooltip: app.dataDir }}
                      type="secondary"
                      style={{ display: 'block', fontSize: 12 }}
                    >
                      项目目录 {app.dataDir}
                    </Typography.Text>
                  )}
                </div>

                <Flex
                  justify="space-between"
                  align="center"
                  gap={8}
                  style={{
                    paddingTop: 10,
                    borderTop:
                      '1px solid var(--ant-color-border-secondary, rgba(0,0,0,0.06))',
                  }}
                >
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {app.defaultPort > 0 && `默认端口：${app.defaultPort}`}
                  </Typography.Text>
                  <Space size={8}>
                    {app.installed && app.projectName && (
                      <Button
                        size="small"
                        icon={<ExternalLink size={13} />}
                        onClick={() =>
                          navigate(
                            `/docker/compose/projects/${encodeURIComponent(app.projectName!)}/editor`,
                          )
                        }
                      >
                        管理
                      </Button>
                    )}
                    {app.canRetry && (
                      <Button
                        size="small"
                        loading={retrying === app.id}
                        onClick={() => void handleRetry(app)}
                      >
                        重试
                      </Button>
                    )}
                    {!app.unavailable && (
                      <Button
                        type="primary"
                        size="small"
                        icon={<Rocket size={13} />}
                        loading={
                          loadConfig.isPending &&
                          loadConfig.variables?.id === app.id
                        }
                        disabled={loadConfig.isPending}
                        onClick={() => loadConfig.mutate(app)}
                      >
                        {app.installed ? '新建实例' : '一键部署'}
                      </Button>
                    )}
                  </Space>
                </Flex>
              </Card>
            </Col>
          ))}
        </Row>
      )}

      <Modal
        open={!!selectedApp}
        title={selectedApp ? `部署 ${selectedApp.name}` : '部署应用'}
        width={600}
        okText="开始部署"
        cancelText="取消"
        confirmLoading={submitting}
        okButtonProps={{ disabled: !canDeploy }}
        destroyOnHidden
        styles={{
          body: { maxHeight: '68vh', overflowY: 'auto', paddingRight: 8 },
        }}
        onCancel={() => {
          if (!submitting) setSelectedApp(undefined);
        }}
        onOk={() => form.submit()}
      >
        {selectedApp && (
          <Form<DeployFormValues>
            form={form}
            layout="horizontal"
            labelCol={{ span: 6 }}
            wrapperCol={{ span: 18 }}
            colon={false}
            labelWrap
            style={{ marginTop: 16 }}
            scrollToFirstError={{ focus: true }}
            onFinish={handleDeploy}
          >
            {selectedApp.requirements && (
              <Alert
                type="info"
                showIcon
                message={selectedApp.requirements}
                style={{ marginBottom: SPACING.md }}
              />
            )}
            <Form.Item label="镜像">
              <Typography.Text code>
                {selectedApp.imageRepository || selectedApp.image}
              </Typography.Text>
            </Form.Item>
            {selectedApp.imageRepository && (
              <Form.Item
                label="镜像版本"
                name="imageTag"
                extra={
                  selectedApp.latestImage && (
                    <>默认拉取 {selectedApp.latestImage}</>
                  )
                }
                rules={[
                  { required: true, message: '请输入镜像版本' },
                  {
                    pattern: /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/,
                    message: '请输入有效的 Docker 镜像标签',
                  },
                ]}
              >
                <Input maxLength={128} />
              </Form.Item>
            )}
            <Form.Item
              label="项目名称"
              name="projectName"
              rules={[
                { required: true, message: '请输入项目名称' },
                {
                  pattern: /^[a-z0-9][a-z0-9_-]{0,62}$/,
                  message: '须以小写字母或数字开头，可含 - 和 _',
                },
              ]}
            >
              <Input placeholder={`ezapp-${selectedApp.id}`} />
            </Form.Item>
            <Form.Item
              label="映射端口"
              name="port"
              rules={[{ required: true, message: '请输入映射端口' }]}
            >
              <InputNumber min={1} max={65535} style={{ width: '100%' }} />
            </Form.Item>
            {selectedApp.publicUrlKey && (
              <Form.Item
                label="外部访问地址"
                name="domain"
                extra="留空使用面板当前主机名与应用端口。填写 HTTPS 地址前，请配置对应的反向代理和证书。"
              >
                <Input placeholder="https://app.example.com" />
              </Form.Item>
            )}
            {instances.isError && (
              <Alert
                type="error"
                showIcon
                message={instances.error.message}
                action={
                  <Button size="small" onClick={() => void instances.refetch()}>
                    重试
                  </Button>
                }
                style={{ marginBottom: SPACING.md }}
              />
            )}
            {databaseEngines.map((engine) => {
              const label = DATABASE_LABELS[engine];
              const options = instances.data?.instances[engine] ?? [];
              return (
                <Form.Item
                  key={engine}
                  label={`${label} 实例`}
                  name={['databaseInstances', engine]}
                  rules={[{ required: true, message: `请选择 ${label} 实例` }]}
                  extra={
                    instances.isSuccess && !options.length ? (
                      <>
                        请先在<Link to="/apps/database">应用商店</Link>
                        安装或启动 {label}。
                      </>
                    ) : engine === 'redis' && instances.isSuccess ? (
                      canManageDatabase ? (
                        '复用面板保存的 Redis 密码。请为应用选择空闲逻辑库。'
                      ) : (
                        '复用面板 Redis 需要数据库管理权限。'
                      )
                    ) : undefined
                  }
                >
                  <Select
                    placeholder={`选择面板管理的 ${label} 实例`}
                    loading={instances.isFetching}
                    disabled={!options.length}
                    options={options.map(({ id, name, version }) => ({
                      value: id,
                      label: version ? `${name} (${version})` : name,
                    }))}
                  />
                </Form.Item>
              );
            })}
            {['immich', 'dify'].includes(selectedApp.id) && (
              <Alert
                type="info"
                showIcon
                style={{ marginBottom: SPACING.md }}
                message={
                  selectedApp.id === 'immich'
                    ? '可安装面板 PostgreSQL 16-pgvector 实例，在专用库启用 vector 后填写应用账号。'
                    : '可安装面板 PostgreSQL 16-pgvector 实例。准备主库和独立插件库，在主库启用 vector，并使用可访问两库的专用账号。'
                }
              />
            )}
            {databaseEngines.includes('mysql') && canManageDatabase && (
              <Form.Item
                label="数据库配置"
                name="createDatabase"
                extra="卸载应用后会保留数据库及账号。"
              >
                <Radio.Group
                  options={[
                    { label: '使用已有数据库', value: false },
                    { label: '新建数据库及账号', value: true },
                  ]}
                />
              </Form.Item>
            )}
            {selectedApp.envFields.map((field) => (
              <Form.Item
                key={field.key}
                label={field.label}
                name={['env', field.key]}
                rules={[
                  { required: field.required, message: `请输入${field.label}` },
                  {
                    type: 'string',
                    min: field.minLength,
                    max: field.maxLength,
                  },
                ]}
              >
                {field.secret ? (
                  <Input.Password
                    placeholder={`请输入${field.label}`}
                    addonAfter={
                      !field.externalSecret && (
                        <Button
                          type="text"
                          size="small"
                          aria-label={`随机生成${field.label}`}
                          onClick={() =>
                            form.setFieldValue(
                              ['env', field.key],
                              randomPassword(field.secretFormat),
                            )
                          }
                        >
                          随机
                        </Button>
                      )
                    }
                  />
                ) : (
                  <Input
                    placeholder={field.defaultValue || `请输入${field.label}`}
                  />
                )}
              </Form.Item>
            ))}
          </Form>
        )}
      </Modal>
    </>
  );
}
