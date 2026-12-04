import { removeCachedRows } from '../../utils/removeCachedRows';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Typography,
  Upload,
} from 'antd';
import type { UploadFile } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  importPanelConfig,
  PANEL_CONFIG_EXPORT_URL,
  type PanelConfigImportResult,
} from '../../api/backup';
import {
  backupChannelProviders,
  backupChannels,
  deleteBackupChannel,
  saveBackupChannel,
  testBackupChannel,
  toggleBackupChannel,
  type BackupChannel,
  type BackupChannelInput,
} from '../../api/settings';
import ContentSizedTable from '../../components/ContentSizedTable';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useAuth } from '../../stores/auth';

const protocols = { webdav: 'WebDAV', ftp: 'FTP', sftp: 'SFTP' };
const examples = {
  webdav: 'https://storage.example.com/backup',
  ftp: 'storage.example.com',
  sftp: 'storage.example.com',
};

const importCategoryLabels: [string, string][] = [
  ['settings', '系统设置'],
  ['websites', '网站配置'],
  ['certificates', 'SSL 证书'],
  ['cronJobs', '计划任务'],
  ['backupChannels', '备份渠道'],
  ['alertChannels', '告警渠道'],
  ['alertRules', '告警规则'],
  ['wafPolicies', 'WAF 策略'],
];

export default function BackupChannels() {
  const isAdmin = useAuth((state) => state.user?.role === 'admin');
  const { message, modal } = App.useApp();
  const [editing, setEditing] = useState<BackupChannel | null>();
  const [importOpen, setImportOpen] = useState(false);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importOverwrite, setImportOverwrite] = useState(false);
  const [importSummary, setImportSummary] =
    useState<PanelConfigImportResult | null>(null);
  const [form] = Form.useForm<BackupChannelInput>();
  const protocol = Form.useWatch('protocol', form) ?? 'webdav';
  const builtin =
    protocol === 'webdav' || protocol === 'ftp' || protocol === 'sftp';
  const client = useQueryClient();
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(10);
  const list = useQuery({
    queryKey: ['backup-channels', page, size],
    queryFn: ({ signal }) => backupChannels(page, size, signal),
  });
  const providers = useQuery({
    queryKey: ['backup-channel-providers'],
    queryFn: backupChannelProviders,
  });
  const provider = providers.data?.find((item) => item.protocol === protocol);
  async function refresh() {
    await Promise.all([
      list.refetch(),
      client.invalidateQueries({ queryKey: ['backup-storages'] }),
      client.invalidateQueries({ queryKey: ['crons'] }),
    ]);
  }
  function openEditor(channel?: BackupChannel) {
    form.resetFields();
    if (channel) form.setFieldsValue(channel);
    setEditing(channel ?? null);
  }
  const save = useMutation({
    mutationFn: ({ id, data }: { id?: string; data: BackupChannelInput }) =>
      saveBackupChannel(id, data),
    onSuccess: async (_, { id }) => {
      setEditing(undefined);
      await refresh();
      void message.success(id ? '备份渠道已修改' : '备份渠道已新增');
    },
  });
  const toggle = useMutation({
    mutationFn: ({ id, enabled }: Pick<BackupChannel, 'id' | 'enabled'>) =>
      toggleBackupChannel(id, enabled),
    onSuccess: refresh,
  });
  const remove = useMutation({
    mutationFn: deleteBackupChannel,
    onSuccess: async (_, id) => {
      await removeCachedRows(
        client,
        ['backup-channels'],
        (row) => row.id === id,
      );
      void client.invalidateQueries({
        queryKey: ['backup-storages'],
        refetchType: 'none',
      });
      void message.success('备份渠道已删除');
    },
  });
  const test = useMutation({
    mutationFn: testBackupChannel,
    onSuccess: () => void message.success('连接成功，备份目录可访问'),
  });
  const importConfig = useMutation({
    mutationFn: ({
      file,
      overwrite,
      preview,
    }: {
      file: File;
      overwrite: boolean;
      preview: boolean;
    }) => importPanelConfig(file, overwrite, preview),
    onSuccess: async (summary) => {
      setImportSummary(summary);
      if (summary.preview) return;
      await refresh();
      void message.success(`配置导入完成，共导入 ${summary.total} 项`);
    },
  });
  function openImportModal() {
    setImportFile(null);
    setImportOverwrite(false);
    setImportSummary(null);
    setImportOpen(true);
  }
  const importFileList: UploadFile[] = importFile
    ? [
        {
          uid: importFile.name,
          name: importFile.name,
          size: importFile.size,
          status: 'done',
        },
      ]
    : [];
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {isAdmin && (
        <Card title="面板配置整机备份与迁移" size="small">
          <Space direction="vertical" size="small" style={{ width: '100%' }}>
            <Typography.Text type="secondary">
              导出网站、计划任务、渠道和 WAF
              策略等配置。证书私钥、令牌和渠道密码需在目标机重新配置。
            </Typography.Text>
            <Space wrap>
              <Button type="primary" href={PANEL_CONFIG_EXPORT_URL}>
                导出面板配置包
              </Button>
              <Button onClick={openImportModal}>导入配置包恢复</Button>
            </Space>
          </Space>
        </Card>
      )}
      <Button type="primary" onClick={() => openEditor()}>
        新增备份渠道
      </Button>
      {list.error && <Alert type="error" message={list.error.message} />}
      {providers.error && (
        <Alert type="error" message={providers.error.message} />
      )}
      <ContentSizedTable<BackupChannel>
        fillColumn="endpoint"
        rowKey="id"
        size="middle"
        loading={list.isLoading}
        dataSource={list.data?.list}
        locale={{ emptyText: '暂无备份渠道' }}
        pagination={{
          current: page,
          pageSize: size,
          total: list.data?.total,
          showSizeChanger: true,
          onChange(next, nextSize) {
            setPage(nextSize === size ? next : 1);
            setSize(nextSize);
          },
        }}
        columns={[
          { title: '渠道名称', dataIndex: 'name' },
          {
            title: '类型',
            dataIndex: 'protocol',
            render: (value: keyof typeof protocols, row) =>
              row.provider ?? protocols[value],
          },
          { title: '服务器地址', dataIndex: 'endpoint' },
          {
            title: '端口',
            dataIndex: 'port',
            render: (value: number | undefined) => value ?? '—',
          },
          {
            title: '备份目录',
            dataIndex: 'directory',
            render: (value: string | undefined) => value ?? '—',
          },
          {
            title: '账号',
            dataIndex: 'username',
            render: (value: string) => value || '—',
          },
          {
            title: '状态',
            dataIndex: 'enabled',
            render: (value: boolean, row) =>
              row.unavailable ? (
                '插件不可用'
              ) : (
                <Switch
                  aria-label={`${row.name} 状态`}
                  checked={value}
                  checkedChildren="启用"
                  unCheckedChildren="停用"
                  loading={toggle.isPending && toggle.variables?.id === row.id}
                  onChange={(enabled) => toggle.mutate({ id: row.id, enabled })}
                />
              ),
          },
          {
            title: '操作',
            key: 'actions',
            render: (_, row) => (
              <Space size={12}>
                <Button
                  type="link"
                  size="small"
                  disabled={row.unavailable}
                  onClick={() => openEditor(row)}
                >
                  修改
                </Button>
                <Button
                  type="link"
                  size="small"
                  loading={
                    test.isPending &&
                    test.variables?.id === row.id &&
                    !test.variables.config
                  }
                  disabled={test.isPending || row.unavailable}
                  onClick={() => test.mutate({ id: row.id })}
                >
                  测试连接
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  disabled={remove.isPending}
                  onClick={() =>
                    modal.confirm({
                      title: `删除备份渠道「${row.name}」？`,
                      okText: '删除',
                      okButtonProps: { danger: true },
                      onOk: () => remove.mutateAsync(row.id),
                    })
                  }
                >
                  删除
                </Button>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        title={editing ? '修改备份渠道' : '新增备份渠道'}
        open={editing !== undefined}
        onCancel={() => setEditing(undefined)}
        onOk={() => form.submit()}
        confirmLoading={save.isPending}
        forceRender
        okText="保存"
        footer={(_, { CancelBtn, OkBtn }) => (
          <Space wrap>
            <Button
              loading={test.isPending && !!test.variables?.config}
              disabled={test.isPending || save.isPending}
              onClick={() =>
                void form
                  .validateFields()
                  .then((config) => test.mutate({ id: editing?.id, config }))
                  .catch(() => {})
              }
            >
              测试连接
            </Button>
            <CancelBtn />
            <OkBtn />
          </Space>
        )}
      >
        <ApplicationSettingsForm
          form={form}
          initialValues={{ protocol: 'webdav', enabled: true, directory: '/' }}
          onFinish={(data) => save.mutate({ id: editing?.id, data })}
        >
          <Form.Item
            name="name"
            label="渠道名称"
            rules={[{ required: true, whitespace: true }]}
          >
            <Input maxLength={64} />
          </Form.Item>
          <Form.Item
            name="protocol"
            label="渠道类型"
            rules={[{ required: true }]}
          >
            <Select
              onChange={(next) => {
                form.setFieldValue('fields', undefined);
                form.setFieldValue(
                  'port',
                  next === 'sftp' ? 22 : next === 'ftp' ? 21 : undefined,
                );
                if (next === 'webdav' || protocol === 'webdav' || !builtin)
                  form.setFieldValue('endpoint', '');
              }}
              options={[
                ...Object.entries(protocols).map(([value, label]) => ({
                  value,
                  label,
                  disabled: !!editing?.provider,
                })),
                ...(providers.data ?? []).map((item) => ({
                  value: item.protocol,
                  label: item.name,
                  disabled: !!editing && editing.protocol !== item.protocol,
                })),
              ]}
            />
          </Form.Item>
          {provider?.fields.map((field) => (
            <Form.Item
              key={`${provider.protocol}:${field.key}`}
              name={['fields', field.key]}
              label={field.label}
              rules={[
                {
                  required:
                    field.required && !(editing && field.type === 'password'),
                },
              ]}
              preserve={false}
            >
              {field.type === 'password' ? (
                <Input.Password
                  autoComplete="new-password"
                  placeholder={editing ? '留空沿用已保存的凭据' : undefined}
                />
              ) : field.type === 'select' ? (
                <Select
                  options={field.options?.map((value) => ({
                    value,
                    label: value,
                  }))}
                  allowClear={!field.required}
                />
              ) : (
                <Input
                  type={field.type === 'number' ? 'number' : 'text'}
                  maxLength={4096}
                />
              )}
            </Form.Item>
          ))}
          {builtin && (
            <>
              <Form.Item
                name="endpoint"
                label={protocol === 'webdav' ? '服务器目录地址' : '服务器地址'}
                rules={[{ required: true }]}
                preserve={false}
              >
                <Input placeholder={examples[protocol]} />
              </Form.Item>
              {protocol !== 'webdav' && (
                <Form.Item
                  name="port"
                  label="端口"
                  rules={[{ required: true }]}
                  initialValue={protocol === 'sftp' ? 22 : 21}
                  preserve={false}
                >
                  <InputNumber
                    min={1}
                    max={65535}
                    precision={0}
                    style={{ width: '100%' }}
                  />
                </Form.Item>
              )}
              <Form.Item
                name="username"
                label="账号"
                rules={[{ required: protocol !== 'webdav' }]}
                preserve={false}
              >
                <Input autoComplete="off" />
              </Form.Item>
              <Form.Item name="password" label="密码" preserve={false}>
                <Input.Password
                  autoComplete="new-password"
                  placeholder={editing ? '留空沿用已有密码' : undefined}
                />
              </Form.Item>
              {protocol !== 'webdav' && (
                <Form.Item
                  name="directory"
                  label="备份目录"
                  rules={[{ required: true, whitespace: true }]}
                  preserve={false}
                  extra="填写远程服务器上的目录，例如 /backup。"
                >
                  <Input placeholder="/backup" maxLength={4096} />
                </Form.Item>
              )}
            </>
          )}
          <Form.Item name="enabled" label="启用" valuePropName="checked">
            <Switch />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>
      <Modal
        title="导入面板配置包恢复"
        open={importOpen}
        onCancel={() => setImportOpen(false)}
        okText={
          importSummary?.preview
            ? '确认导入'
            : importSummary
              ? '完成'
              : '预检配置'
        }
        cancelText={importSummary ? '关闭' : '取消'}
        okButtonProps={{
          disabled: !importFile || importConfig.isPending,
        }}
        confirmLoading={importConfig.isPending}
        onOk={() => {
          if (importSummary && !importSummary.preview) {
            setImportOpen(false);
            return;
          }
          if (!importFile) {
            void message.warning('请先选择 JSON 配置包文件');
            return;
          }
          importConfig.mutate({
            file: importFile,
            overwrite: importOverwrite,
            preview: !importSummary?.preview,
          });
        }}
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <ApplicationSettingsForm>
            <Form.Item label="配置包文件" required>
              <Upload
                accept=".json,application/json"
                maxCount={1}
                fileList={importFileList}
                beforeUpload={(file) => {
                  setImportFile(file);
                  setImportSummary(null);
                  return false;
                }}
                onRemove={() => {
                  setImportFile(null);
                  setImportSummary(null);
                }}
              >
                <Button>选择 JSON 配置包</Button>
              </Upload>
            </Form.Item>
            <Form.Item
              label="覆盖已有配置"
              extra="开启后更新允许覆盖的同 ID 或同名配置；运行中的网站和已启用的计划任务仍会跳过。"
            >
              <Switch
                checked={importOverwrite}
                onChange={(overwrite) => {
                  setImportOverwrite(overwrite);
                  setImportSummary(null);
                }}
                checkedChildren="覆盖"
                unCheckedChildren="跳过"
              />
            </Form.Item>
          </ApplicationSettingsForm>
          {importSummary && (
            <>
              <Alert
                type={importSummary.preview ? 'info' : 'success'}
                showIcon
                message={
                  importSummary.preview
                    ? `预检通过，预计导入 ${importSummary.total} 项`
                    : `导入完成（共导入 ${importSummary.total} 项）`
                }
                description={importSummary.warnings.map((warning) => (
                  <div key={warning}>{warning}</div>
                ))}
              />
              <Descriptions size="small" bordered column={2}>
                {importCategoryLabels.map(([key, label]) => (
                  <Descriptions.Item key={key} label={label}>
                    导入 {importSummary.imported[key] ?? 0} / 跳过{' '}
                    {importSummary.skipped[key] ?? 0}
                  </Descriptions.Item>
                ))}
              </Descriptions>
            </>
          )}
        </Space>
      </Modal>
    </Space>
  );
}
