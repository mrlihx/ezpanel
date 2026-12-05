import { t as translate } from '../../i18n';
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
import { subscribeTaskChanges } from '../../api/task';
import { useMessageBox } from '../../stores/messageBox';
import { BASE_CATEGORIES, categoryLabel } from '../../i18n/dockerCatalog';
import { LAYOUT, SPACING } from '../../styles/tokens';
import DockerAppStoreSourceModal from './DockerAppStoreSourceModal';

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
  running: { status: 'success', text: translate('ui.running_2') },
  starting: { status: 'processing', text: translate('ui.starting') },
  deploying: { status: 'processing', text: translate('ui.deploying') },
  partial: { status: 'warning', text: translate('ui.partially_running') },
  error: { status: 'error', text: translate('ui.failed_to_start') },
  stopped: { status: 'default', text: translate('ui.stopped') },
  unknown: { status: 'default', text: translate('ui.unknown_2') },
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
    refetchInterval: ({ state }) =>
      state.data?.list.some(
        (app) => app.status === 'starting' || app.status === 'deploying',
      )
        ? 5000
        : false,
  });
  useEffect(() => {
    let connected = false;
    return subscribeTaskChanges('docker', () => {
      if (connected) {
        void client.invalidateQueries({ queryKey: ['docker-appstore'] });
      }
      connected = true;
    });
  }, [client]);
  const refresh = useMutation({
    mutationFn: refreshDockerAppStore,
    onSuccess: async () => {
      const result = await query.refetch();
      if (result.isSuccess)
        void message.success(
          translate('ui.application_list_and_deployment_configuration_updated'),
        );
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
      return `${item.name} ${item.id} ${item.description} ${item.image} ${categoryLabel(item.category)}`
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
      message.success(
        translate('ui.submitted_one_click_deployment_task', selectedApp.name),
      );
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
            options={categories.map((value) => ({
              value,
              label: categoryLabel(value),
            }))}
          />
        </div>
        <Space wrap>
          <Input
            allowClear
            prefix={<Search size={15} strokeWidth={1.9} />}
            aria-label={translate('ui.search_docker_applications')}
            placeholder={translate(
              'ui.search_for_application_name_image_or_description',
            )}
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
          />
          <Button
            icon={<Settings size={16} strokeWidth={1.9} />}
            onClick={() => setSourceSettingsOpen(true)}
            aria-label={translate('ui.application_shop_settings')}
            title={translate('ui.application_shop_settings')}
          />
          <Button
            icon={<RotateCw size={16} strokeWidth={1.9} />}
            loading={refresh.isPending || query.isFetching}
            onClick={() => refresh.mutate()}
            aria-label={translate('ui.refresh_docker_appliance_shop')}
            title={translate('ui.refresh_2')}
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
          message={translate('ui.docker_application_directory_loaded_failed')}
          description={query.error.message}
          action={
            <Button onClick={() => void query.refetch()}>
              {translate('ui.retry')}
            </Button>
          }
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
              ? translate(
                  'ui.application_directory_is_not_synchronized_please_refresh_and',
                )
              : translate(
                  'ui.docker_application_not_eligible_for_the_time_being',
                )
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
                      {categoryLabel(app.category)}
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
                    {app.unavailable && (
                      <Tag color="warning">
                        {translate('ui.pause_new_loads')}
                      </Tag>
                    )}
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
                      {translate('ui.catalogue_of_items_2')}
                      {app.dataDir}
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
                    {app.defaultPort > 0 &&
                      translate('ui.default_port', app.defaultPort)}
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
                        {translate('ui.management_2')}
                      </Button>
                    )}
                    {app.canRetry && (
                      <Button
                        size="small"
                        loading={retrying === app.id}
                        onClick={() => void handleRetry(app)}
                      >
                        {translate('ui.retry')}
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
                        {app.installed
                          ? translate('ui.new_instance')
                          : translate('ui.deploy')}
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
        title={
          selectedApp
            ? translate('ui.deployment_2', selectedApp.name)
            : translate('ui.deployment_applications')
        }
        width={600}
        okText={translate('ui.commence_deployment')}
        cancelText={translate('ui.cancel_2')}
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
            <Form.Item label={translate('ui.image')}>
              <Typography.Text code>
                {selectedApp.imageRepository || selectedApp.image}
              </Typography.Text>
            </Form.Item>
            {selectedApp.imageRepository && (
              <Form.Item
                label={translate('ui.image_version_2')}
                name="imageTag"
                extra={
                  selectedApp.latestImage && (
                    <>
                      {translate('ui.default_pull')}
                      {selectedApp.latestImage}
                    </>
                  )
                }
                rules={[
                  {
                    required: true,
                    message: translate('ui.please_enter_a_image_version'),
                  },
                  {
                    pattern: /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/,
                    message: translate(
                      'ui.please_enter_a_valid_docker_image_tab',
                    ),
                  },
                ]}
              >
                <Input maxLength={128} />
              </Form.Item>
            )}
            <Form.Item
              label={translate('ui.project_name')}
              name="projectName"
              rules={[
                {
                  required: true,
                  message: translate('ui.please_enter_the_name_of_the_item'),
                },
                {
                  pattern: /^[a-z0-9][a-z0-9_-]{0,62}$/,
                  message: translate(
                    'ui.to_start_with_lowercase_letters_or_numbers_which',
                  ),
                },
              ]}
            >
              <Input placeholder={`ezapp-${selectedApp.id}`} />
            </Form.Item>
            <Form.Item
              label={translate('ui.map_port')}
              name="port"
              rules={[
                {
                  required: true,
                  message: translate('ui.please_enter_a_map_port'),
                },
              ]}
            >
              <InputNumber min={1} max={65535} style={{ width: '100%' }} />
            </Form.Item>
            {selectedApp.publicUrlKey && (
              <Form.Item
                label={translate('ui.external_access_addresses')}
                name="domain"
                extra={translate(
                  'ui.leave_empty_the_current_hostname_and_application_port',
                )}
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
                    {translate('ui.retry')}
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
                  label={translate('ui.instance', label)}
                  name={['databaseInstances', engine]}
                  rules={[
                    {
                      required: true,
                      message: translate('ui.choose_instance', label),
                    },
                  ]}
                  extra={
                    instances.isSuccess && !options.length ? (
                      <>
                        {translate('ui.please_be_there_first')}
                        <Link to="/apps/database">
                          {translate('ui.app_store')}
                        </Link>
                        {translate('ui.install_or_start')}
                        {label}。
                      </>
                    ) : engine === 'redis' && instances.isSuccess ? (
                      canManageDatabase ? (
                        translate(
                          'ui.redis_password_saved_in_the_reuse_panel_select',
                        )
                      ) : (
                        translate(
                          'ui.redis_needs_database_administration_permissions_for_the_reuse',
                        )
                      )
                    ) : undefined
                  }
                >
                  <Select
                    placeholder={translate(
                      'ui.select_panel_management_instance',
                      label,
                    )}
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
                    ? translate(
                        'ui.an_instance_of_a_postgresql_16_pgvector_can',
                      )
                    : translate(
                        'ui.the_panel_postgresql_16_pgvector_instance_can_be',
                      )
                }
              />
            )}
            {databaseEngines.includes('mysql') && canManageDatabase && (
              <Form.Item
                label={translate('ui.database_configuration')}
                name="createDatabase"
                extra={translate(
                  'ui.the_database_and_account_number_will_be_maintained',
                )}
              >
                <Radio.Group
                  options={[
                    {
                      label: translate('ui.use_existing_database'),
                      value: false,
                    },
                    {
                      label: translate('ui.new_database_and_account'),
                      value: true,
                    },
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
                  {
                    required: field.required,
                    message: translate('ui.please_enter', field.label),
                  },
                  {
                    type: 'string',
                    min: field.minLength,
                    max: field.maxLength,
                  },
                ]}
              >
                {field.secret ? (
                  <Input.Password
                    placeholder={translate('ui.please_enter', field.label)}
                    addonAfter={
                      !field.externalSecret && (
                        <Button
                          type="text"
                          size="small"
                          aria-label={translate(
                            'ui.random_generate_2',
                            field.label,
                          )}
                          onClick={() =>
                            form.setFieldValue(
                              ['env', field.key],
                              randomPassword(field.secretFormat),
                            )
                          }
                        >
                          {translate('ui.random')}
                        </Button>
                      )
                    }
                  />
                ) : (
                  <Input
                    placeholder={
                      field.defaultValue ||
                      translate('ui.please_enter', field.label)
                    }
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
