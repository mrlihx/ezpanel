import { bi } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Drawer,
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
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  History,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Webhook,
} from 'lucide-react';
import {
  deleteDeployPipeline,
  listDeployPipelines,
  listDeployReleases,
  listDeployTargets,
  rollbackDeployRelease,
  rotateDeployToken,
  saveDeployPipeline,
  triggerDeploy,
  type DeployPipeline,
  type DeployPipelineInput,
  type DeployRelease,
} from '../../api/deploy';
import { alertChannelOptionLabel, alertChannels } from '../../api/alerts';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import ContentSizedTable from '../../components/ContentSizedTable';
import TaskDrawer from '../../components/TaskDrawer';
import { useIsAdmin } from '../../stores/auth';
import { formatTime } from '../../utils/format';
import { LAYOUT, MONO_FONT, SPACING } from '../../styles/tokens';

function renderStatus(status?: string) {
  switch (status) {
    case 'success':
      return <Tag color="success">{bi('成功', 'Success')}</Tag>;
    case 'failed':
      return <Tag color="error">{bi('失败', 'Failed')}</Tag>;
    case 'running':
      return <Tag color="processing">{bi('发布中', 'Running')}</Tag>;
    default:
      return <Tag>{bi('未发布', 'Never')}</Tag>;
  }
}

function renderTrigger(trigger: DeployRelease['trigger']) {
  switch (trigger) {
    case 'webhook':
      return <Tag color="blue">Webhook</Tag>;
    case 'rollback':
      return <Tag color="orange">{bi('回滚', 'Rollback')}</Tag>;
    default:
      return <Tag>{bi('手动', 'Manual')}</Tag>;
  }
}

export default function DeployPage() {
  const isAdmin = useIsAdmin();
  const { message } = App.useApp();
  const client = useQueryClient();

  const [editing, setEditing] = useState<DeployPipeline | null>();
  const [webhookModal, setWebhookModal] = useState<DeployPipeline | null>(null);
  const [historyPipeline, setHistoryPipeline] = useState<DeployPipeline | null>(
    null,
  );
  const [activeTask, setActiveTask] = useState<{
    id: string;
    title: string;
  } | null>(null);
  const [form] = Form.useForm<DeployPipelineInput>();
  const targetType = Form.useWatch('targetType', form) ?? 'website';
  const authType = Form.useWatch('authType', form) ?? 'none';
  const alertOnFailure = Form.useWatch('alertOnFailure', form) ?? false;

  const pipelinesQuery = useQuery({
    queryKey: ['deploy-pipelines'],
    queryFn: listDeployPipelines,
    enabled: isAdmin,
  });

  const targetsQuery = useQuery({
    queryKey: ['deploy-targets'],
    queryFn: listDeployTargets,
    enabled: isAdmin && editing !== undefined,
  });

  const alertChannelsQuery = useQuery({
    queryKey: ['settings-alerts', 'channels'],
    queryFn: alertChannels,
    enabled: isAdmin && editing !== undefined,
  });

  const releasesQuery = useQuery({
    queryKey: ['deploy-releases', historyPipeline?.id],
    queryFn: () => listDeployReleases(historyPipeline!.id),
    enabled: isAdmin && !!historyPipeline,
  });

  const refreshAll = () => {
    void client.invalidateQueries({ queryKey: ['deploy-pipelines'] });
    if (historyPipeline) {
      void client.invalidateQueries({
        queryKey: ['deploy-releases', historyPipeline.id],
      });
    }
  };

  const saveMutation = useMutation({
    mutationFn: ({ id, data }: { id?: string; data: DeployPipelineInput }) =>
      saveDeployPipeline(id, data),
    onSuccess: (saved, { id }) => {
      setEditing(undefined);
      refreshAll();
      void message.success(
        id
          ? bi('发布任务已更新', 'Pipeline updated')
          : bi('发布任务已创建', 'Pipeline created'),
      );
      if (!id) setWebhookModal(saved);
    },
  });

  const deleteMutation = useMutation({
    mutationFn: deleteDeployPipeline,
    onSuccess: () => {
      refreshAll();
      void message.success(bi('发布任务已删除', 'Pipeline deleted'));
    },
  });

  const rotateMutation = useMutation({
    mutationFn: rotateDeployToken,
    onSuccess: (updated) => {
      setWebhookModal(updated);
      refreshAll();
      void message.success(bi('Webhook 密钥已重置', 'Webhook secret rotated'));
    },
  });

  const triggerMutation = useMutation({
    mutationFn: (p: DeployPipeline) => triggerDeploy(p.id),
    onSuccess: (res, p) => {
      setActiveTask({
        id: res.taskId,
        title: bi(`发布：${p.name}`, `Deploy: ${p.name}`),
      });
      refreshAll();
    },
  });

  const rollbackMutation = useMutation({
    mutationFn: ({
      pipeline,
      releaseId,
    }: {
      pipeline: DeployPipeline;
      releaseId: string;
    }) => rollbackDeployRelease(pipeline.id, releaseId),
    onSuccess: (res, { pipeline }) => {
      setActiveTask({
        id: res.taskId,
        title: bi(`回滚：${pipeline.name}`, `Rollback: ${pipeline.name}`),
      });
      refreshAll();
    },
  });

  if (!isAdmin) {
    return (
      <Alert
        type="warning"
        showIcon
        message={bi(
          '仅面板管理员可管理 CI/CD 自动发布任务',
          'Only panel administrators can manage CI/CD pipelines.',
        )}
      />
    );
  }

  function openEditor(row?: DeployPipeline) {
    form.resetFields();
    if (row) {
      form.setFieldsValue({
        name: row.name,
        targetType: row.targetType,
        targetId: row.targetId,
        repoUrl: row.repoUrl,
        branch: row.branch,
        authType: row.authType,
        outputDir: row.outputDir,
        buildCommand: row.buildCommand,
        keepReleases: row.keepReleases,
        enabled: row.enabled,
        alertOnFailure: row.alertOnFailure,
        alertChannelIds: row.alertChannelIds,
      });
    } else {
      form.setFieldsValue({
        targetType: 'website',
        branch: 'main',
        authType: 'none',
        keepReleases: 5,
        enabled: true,
        alertOnFailure: false,
      });
    }
    setEditing(row ?? null);
  }

  const filteredTargets = (targetsQuery.data?.list ?? []).filter(
    (item) => item.type === targetType,
  );

  return (
    <Space direction="vertical" size={SPACING.lg} style={{ width: '100%' }}>
      <Card
        size="small"
        title={bi('轻量 CI/CD 自动发布', 'Lightweight CI/CD Deploy')}
        extra={
          <Space>
            <Button
              icon={<RefreshCw size={14} />}
              loading={pipelinesQuery.isFetching}
              onClick={() => void pipelinesQuery.refetch()}
            >
              {bi('刷新', 'Refresh')}
            </Button>
            <Button
              type="primary"
              icon={<Plus size={14} />}
              onClick={() => openEditor()}
            >
              {bi('新建发布任务', 'New Pipeline')}
            </Button>
          </Space>
        }
      >
        <Typography.Paragraph type="secondary" style={{ marginBottom: 16 }}>
          {bi(
            '支持网站与 Docker Compose 项目通过 GitHub / Gitee / GitLab Webhook 自动拉取构建发布，每次发布自动留存快照并支持一键回滚。',
            'Automate Git deployments for websites and Docker Compose projects via signed GitHub/Gitee/GitLab webhooks with snapshot-based one-click rollback.',
          )}
        </Typography.Paragraph>
        {pipelinesQuery.error && (
          <Alert
            type="error"
            message={pipelinesQuery.error.message}
            style={{ marginBottom: 12 }}
          />
        )}
        <ContentSizedTable<DeployPipeline>
          fillColumn="repoUrl"
          rowKey="id"
          size="middle"
          loading={pipelinesQuery.isLoading}
          dataSource={pipelinesQuery.data?.list}
          locale={{
            emptyText: bi('暂无自动发布任务', 'No CI/CD pipelines yet'),
          }}
          pagination={false}
          columns={[
            {
              title: bi('任务名称', 'Name'),
              dataIndex: 'name',
              render: (name: string, row) => (
                <Space size={6}>
                  <span>{name}</span>
                  {!row.enabled && <Tag>{bi('已停用', 'Disabled')}</Tag>}
                </Space>
              ),
            },
            {
              title: bi('部署目标', 'Target'),
              render: (_, row) => (
                <Space size={6}>
                  <Tag
                    color={row.targetType === 'compose' ? 'geekblue' : 'cyan'}
                  >
                    {row.targetType === 'compose'
                      ? 'Docker Compose'
                      : bi('网站', 'Website')}
                  </Tag>
                  <span>{row.targetName}</span>
                </Space>
              ),
            },
            {
              title: bi('Git 仓库 / 分支', 'Repository / Branch'),
              dataIndex: 'repoUrl',
              render: (url: string, row) => (
                <Space direction="vertical" size={0}>
                  <Typography.Text
                    ellipsis={{ tooltip: url }}
                    style={{
                      maxWidth: 280,
                      fontFamily: MONO_FONT,
                      fontSize: 12,
                    }}
                  >
                    {url}
                  </Typography.Text>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {row.branch}
                  </Typography.Text>
                </Space>
              ),
            },
            {
              title: bi('最近发布', 'Last Deploy'),
              render: (_, row) => (
                <Space direction="vertical" size={2}>
                  {renderStatus(row.lastStatus)}
                  {row.lastDeployAt && (
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {formatTime(row.lastDeployAt)}
                    </Typography.Text>
                  )}
                </Space>
              ),
            },
            {
              title: bi('操作', 'Actions'),
              key: 'actions',
              render: (_, row) => (
                <Space size={8} wrap>
                  <Button
                    type="link"
                    size="small"
                    icon={<Play size={13} />}
                    loading={
                      triggerMutation.isPending &&
                      triggerMutation.variables?.id === row.id
                    }
                    onClick={() => triggerMutation.mutate(row)}
                  >
                    {bi('发布', 'Deploy')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    icon={<History size={13} />}
                    onClick={() => setHistoryPipeline(row)}
                  >
                    {bi('历史 / 回滚', 'History')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    icon={<Webhook size={13} />}
                    onClick={() => setWebhookModal(row)}
                  >
                    Webhook
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    onClick={() => openEditor(row)}
                  >
                    {bi('编辑', 'Edit')}
                  </Button>
                  <Popconfirm
                    title={bi(
                      `确认删除发布任务「${row.name}」及历史快照？`,
                      `Delete pipeline "${row.name}" and its snapshots?`,
                    )}
                    okButtonProps={{ danger: true }}
                    onConfirm={() => deleteMutation.mutate(row.id)}
                  >
                    <Button type="link" size="small" danger>
                      {bi('删除', 'Delete')}
                    </Button>
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Card>

      {/* 新建 / 编辑发布任务 */}
      <Modal
        width={660}
        open={editing !== undefined}
        title={
          editing
            ? bi('编辑发布任务', 'Edit Pipeline')
            : bi('新建发布任务', 'New Pipeline')
        }
        confirmLoading={saveMutation.isPending}
        onCancel={() => setEditing(undefined)}
        onOk={() => form.submit()}
        forceRender
      >
        <ApplicationSettingsForm
          form={form}
          onFinish={(data) => saveMutation.mutate({ id: editing?.id, data })}
        >
          <Form.Item
            name="name"
            label={bi('任务名称', 'Pipeline Name')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input
              maxLength={80}
              placeholder={bi('例如：官网前端自动发布', 'e.g. Docs Site CI')}
            />
          </Form.Item>
          <Form.Item
            name="targetType"
            label={bi('部署类型', 'Target Type')}
            rules={[{ required: true }]}
          >
            <Select
              onChange={() => form.setFieldValue('targetId', undefined)}
              options={[
                { value: 'website', label: bi('网站项目', 'Website') },
                { value: 'compose', label: 'Docker Compose' },
              ]}
            />
          </Form.Item>
          <Form.Item
            name="targetId"
            label={bi('部署目标', 'Target')}
            rules={[{ required: true }]}
          >
            <Select
              showSearch
              optionFilterProp="label"
              loading={targetsQuery.isFetching}
              placeholder={bi('请选择要发布的网站或编排项目', 'Select target')}
              options={filteredTargets.map((item) => ({
                value: item.id,
                label: `${item.name} (${item.path})`,
              }))}
            />
          </Form.Item>
          <Form.Item
            name="repoUrl"
            label={bi('Git 仓库地址', 'Git Repository URL')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input
              placeholder="https://github.com/org/repo.git"
              maxLength={1024}
            />
          </Form.Item>
          <Form.Item
            name="branch"
            label={bi('监听分支', 'Branch')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input placeholder="main" maxLength={128} />
          </Form.Item>
          <Form.Item
            name="authType"
            label={bi('仓库认证', 'Git Auth')}
            rules={[{ required: true }]}
          >
            <Select
              options={[
                {
                  value: 'none',
                  label: bi('公开仓库（无需认证）', 'Public (None)'),
                },
                {
                  value: 'token',
                  label: bi('访问令牌 (Personal Access Token)', 'Access Token'),
                },
                {
                  value: 'ssh_key',
                  label: bi('SSH 私钥 (Deploy Key)', 'SSH Deploy Key'),
                },
              ]}
            />
          </Form.Item>
          {authType !== 'none' && (
            <Form.Item
              name="secret"
              label={
                authType === 'ssh_key'
                  ? bi('SSH 私钥', 'SSH Private Key')
                  : bi('访问令牌', 'Access Token')
              }
              preserve={false}
            >
              {authType === 'ssh_key' ? (
                <Input.TextArea
                  rows={4}
                  placeholder={
                    editing?.hasSecret
                      ? bi(
                          '留空则保留已保存的私钥',
                          'Leave blank to keep saved key',
                        )
                      : '-----BEGIN OPENSSH PRIVATE KEY-----'
                  }
                />
              ) : (
                <Input.Password
                  autoComplete="new-password"
                  placeholder={
                    editing?.hasSecret
                      ? bi(
                          '留空则保留已保存的令牌',
                          'Leave blank to keep saved token',
                        )
                      : 'ghp_...'
                  }
                />
              )}
            </Form.Item>
          )}
          {targetType === 'website' && (
            <Form.Item
              name="outputDir"
              label={bi('产物子目录', 'Output Directory')}
              extra={bi(
                '选填，例如 dist；留空则将整个仓库同步到网站根目录',
                'Optional, e.g. dist; leave blank to sync full repository',
              )}
            >
              <Input placeholder="dist" maxLength={256} />
            </Form.Item>
          )}
          <Form.Item
            name="buildCommand"
            label={bi('构建 / 启动命令', 'Build / Deploy Command')}
            extra={
              targetType === 'compose'
                ? bi(
                    '选填，默认执行 docker compose pull && docker compose up -d --build',
                    'Optional, defaults to docker compose pull && docker compose up -d --build',
                  )
                : bi(
                    '选填，例如 npm ci && npm run build',
                    'Optional, e.g. npm ci && npm run build',
                  )
            }
          >
            <Input.TextArea
              rows={2}
              placeholder={
                targetType === 'compose'
                  ? 'docker compose pull && docker compose up -d --build'
                  : 'npm ci && npm run build'
              }
            />
          </Form.Item>
          <Form.Item
            name="keepReleases"
            label={bi('保留历史快照数', 'Keep Snapshots')}
            rules={[{ required: true, type: 'number', min: 1, max: 20 }]}
          >
            <InputNumber
              min={1}
              max={20}
              precision={0}
              style={{ width: 120 }}
            />
          </Form.Item>
          <Form.Item
            name="alertOnFailure"
            label={bi('发布失败告警', 'Alert on Failure')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          {alertOnFailure && (
            <Form.Item
              name="alertChannelIds"
              label={bi('告警通知渠道', 'Alert Channels')}
              preserve={false}
            >
              <Select
                mode="multiple"
                allowClear
                placeholder={bi(
                  '留空则发送到所有默认告警渠道',
                  'Leave blank to use default enabled channels',
                )}
                options={(alertChannelsQuery.data?.list ?? []).map((ch) => ({
                  value: ch.id,
                  label: alertChannelOptionLabel(ch),
                }))}
              />
            </Form.Item>
          )}
          <Form.Item
            name="enabled"
            label={bi('启用 Webhook 自动触发', 'Enable Webhook')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>

      {/* Webhook 配置详情弹窗 */}
      <Modal
        width={640}
        open={!!webhookModal}
        title={bi('Webhook 自动发布配置', 'Webhook Configuration')}
        onCancel={() => setWebhookModal(null)}
        footer={[
          <Popconfirm
            key="rotate"
            title={bi(
              '重置后旧密钥立即失效，确认重置？',
              'Old secret will stop working immediately. Rotate?',
            )}
            onConfirm={() =>
              webhookModal && rotateMutation.mutate(webhookModal.id)
            }
          >
            <Button loading={rotateMutation.isPending}>
              {bi('重置密钥', 'Rotate Secret')}
            </Button>
          </Popconfirm>,
          <Button
            key="close"
            type="primary"
            onClick={() => setWebhookModal(null)}
          >
            {bi('完成', 'Done')}
          </Button>,
        ]}
      >
        {webhookModal && (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Descriptions column={1} bordered size="small">
              <Descriptions.Item label="Payload URL">
                <Typography.Text copyable code>
                  {webhookModal.webhookUrl}
                </Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item label="Secret / Token">
                <Typography.Text copyable code>
                  {webhookModal.webhookToken || '—'}
                </Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item label={bi('监听分支', 'Branch')}>
                <Tag>{webhookModal.branch}</Tag>
              </Descriptions.Item>
            </Descriptions>
            <Alert
              type="info"
              showIcon
              message={bi(
                '支持 GitHub（Secret 填上方密钥，Content-Type 选 application/json）、Gitee（WebHook 密码填上方密钥）、GitLab（Secret token 填上方密钥）以及通用 Bearer Token 调用。',
                'Compatible with GitHub (X-Hub-Signature-256), Gitee (X-Gitee-Token), GitLab (X-Gitlab-Token), and Authorization: Bearer <token>.',
              )}
            />
          </Space>
        )}
      </Modal>

      {/* 发布历史与一键回滚抽屉 */}
      <Drawer
        width={LAYOUT.drawerWidth}
        open={!!historyPipeline}
        title={
          historyPipeline
            ? bi(
                `发布历史 · ${historyPipeline.name}`,
                `Release History · ${historyPipeline.name}`,
              )
            : ''
        }
        onClose={() => setHistoryPipeline(null)}
        extra={
          <Button
            icon={<RefreshCw size={14} />}
            loading={releasesQuery.isFetching}
            onClick={() => void releasesQuery.refetch()}
          >
            {bi('刷新', 'Refresh')}
          </Button>
        }
      >
        <Table<DeployRelease>
          rowKey="id"
          size="small"
          loading={releasesQuery.isLoading}
          dataSource={releasesQuery.data?.list ?? []}
          pagination={false}
          columns={[
            {
              title: bi('时间', 'Time'),
              dataIndex: 'createdAt',
              width: 155,
              render: formatTime,
            },
            {
              title: bi('触发 / 版本', 'Trigger / Commit'),
              render: (_, rel) => (
                <Space direction="vertical" size={2}>
                  <Space size={6}>
                    {renderTrigger(rel.trigger)}
                    {rel.commitSha && (
                      <Typography.Text code>{rel.commitSha}</Typography.Text>
                    )}
                    {historyPipeline?.currentReleaseId === rel.id && (
                      <Tag color="green">{bi('当前版本', 'Current')}</Tag>
                    )}
                  </Space>
                  {rel.commitMessage && (
                    <Typography.Text
                      type="secondary"
                      ellipsis={{ tooltip: rel.commitMessage }}
                      style={{ maxWidth: 260, fontSize: 12 }}
                    >
                      {rel.commitMessage}
                    </Typography.Text>
                  )}
                </Space>
              ),
            },
            {
              title: bi('状态', 'Status'),
              width: 90,
              render: (_, rel) => (
                <Space direction="vertical" size={0}>
                  {renderStatus(rel.status)}
                  {rel.durationMs > 0 && (
                    <Typography.Text type="secondary" style={{ fontSize: 11 }}>
                      {(rel.durationMs / 1000).toFixed(1)}s
                    </Typography.Text>
                  )}
                </Space>
              ),
            },
            {
              title: bi('操作', 'Actions'),
              width: 150,
              render: (_, rel) => (
                <Space size={6}>
                  {rel.taskId && (
                    <Button
                      type="link"
                      size="small"
                      onClick={() =>
                        setActiveTask({
                          id: rel.taskId,
                          title: bi(
                            `构建日志 · ${rel.commitSha || rel.id.slice(0, 8)}`,
                            `Build Log · ${rel.commitSha || rel.id.slice(0, 8)}`,
                          ),
                        })
                      }
                    >
                      {bi('日志', 'Log')}
                    </Button>
                  )}
                  {rel.status === 'success' &&
                    rel.trigger !== 'rollback' &&
                    historyPipeline &&
                    historyPipeline.currentReleaseId !== rel.id && (
                      <Popconfirm
                        title={bi(
                          `确认回滚到版本 ${rel.commitSha || rel.id.slice(0, 8)}？`,
                          `Rollback to ${rel.commitSha || rel.id.slice(0, 8)}?`,
                        )}
                        onConfirm={() =>
                          rollbackMutation.mutate({
                            pipeline: historyPipeline,
                            releaseId: rel.id,
                          })
                        }
                      >
                        <Button
                          type="link"
                          size="small"
                          icon={<RotateCcw size={13} />}
                        >
                          {bi('回滚', 'Rollback')}
                        </Button>
                      </Popconfirm>
                    )}
                </Space>
              ),
            },
          ]}
        />
      </Drawer>

      {/* 实时构建 / 回滚日志抽屉 */}
      <TaskDrawer
        open={!!activeTask}
        taskId={activeTask?.id ?? null}
        title={activeTask?.title ?? ''}
        onClose={() => setActiveTask(null)}
        onSettled={() => refreshAll()}
      />
    </Space>
  );
}
