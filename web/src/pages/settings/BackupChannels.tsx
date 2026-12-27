import { bi, t as translate } from '../../i18n';
import { removeCachedRows } from '../../utils/removeCachedRows';
import { useEffect, useState } from 'react';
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
  Tag,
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
import { withNodeQuery } from '../../utils/nodeUrl';
import {
  backupChannelProviders,
  backupChannels,
  deleteBackupChannel,
  saveBackupChannel,
  startGDriveOAuth,
  testBackupChannel,
  toggleBackupChannel,
  type BackupChannel,
  type BackupChannelInput,
} from '../../api/settings';
import ContentSizedTable from '../../components/ContentSizedTable';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useAuth } from '../../stores/auth';

const showPanelMigration = true;

const protocols = {
  webdav: 'WebDAV',
  ftp: 'FTP',
  sftp: 'SFTP',
  s3: bi('S3 兼容存储', 'S3 Compatible'),
  gdrive: 'Google Drive',
};
const examples = {
  webdav: 'https://storage.example.com/backup',
  ftp: 'storage.example.com',
  sftp: 'storage.example.com',
  s3: 'https://oss-cn-hangzhou.aliyuncs.com',
  gdrive: 'https://www.googleapis.com',
};

const importCategoryLabels: [string, string][] = [
  ['settings', translate('ui.system_settings')],
  ['websites', translate('ui.website_configuration')],
  ['certificates', translate('ui.ssl_certificate')],
  ['cronJobs', translate('ui.scheduled_tasks')],
  ['backupChannels', translate('ui.backup_channels')],
  ['alertChannels', translate('ui.the_police_channel')],
  ['alertRules', translate('ui.the_rules_of_the_alarm')],
  ['wafPolicies', translate('ui.waf_policy')],
];

export default function BackupChannels() {
  const canMigratePanel = useAuth(
    (state) => showPanelMigration && state.user?.role === 'admin',
  );
  const { message, modal } = App.useApp();
  const [editing, setEditing] = useState<BackupChannel | null>();
  const [gdriveGrantId, setGdriveGrantId] = useState<string>();
  const [gdriveEmail, setGdriveEmail] = useState<string>();
  const [importOpen, setImportOpen] = useState(false);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importOverwrite, setImportOverwrite] = useState(false);
  const [importSummary, setImportSummary] =
    useState<PanelConfigImportResult | null>(null);
  const [form] = Form.useForm<BackupChannelInput>();
  const protocol = Form.useWatch('protocol', form) ?? 'webdav';
  const builtin =
    protocol === 'webdav' ||
    protocol === 'ftp' ||
    protocol === 'sftp' ||
    protocol === 's3' ||
    protocol === 'gdrive';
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

  useEffect(() => {
    if (editing === undefined) return;
    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return;
      const payload = event.data as
        | {
            type?: string;
            ok?: boolean;
            grantId?: string;
            email?: string;
            error?: string;
          }
        | undefined;
      if (!payload || payload.type !== 'ezpanel-gdrive-oauth') return;
      if (payload.ok && payload.grantId) {
        setGdriveGrantId(payload.grantId);
        setGdriveEmail(payload.email || undefined);
        form.setFieldValue('oauthGrantId', payload.grantId);
        void message.success(
          payload.email
            ? bi(
                `Google Drive 已授权：${payload.email}`,
                `Google Drive authorized: ${payload.email}`,
              )
            : bi('Google Drive 授权成功', 'Google Drive authorized'),
        );
      } else {
        void message.error(
          payload.error ||
            bi('Google Drive 授权失败', 'Google Drive authorization failed'),
        );
      }
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [editing, form, message]);

  const startGDrive = useMutation({
    mutationFn: startGDriveOAuth,
    onSuccess: ({ authUrl }) => {
      const width = 540;
      const height = 680;
      const left = Math.max(0, Math.round((window.screen.width - width) / 2));
      const top = Math.max(0, Math.round((window.screen.height - height) / 2));
      const popup = window.open(
        authUrl,
        'ezpanel-gdrive-oauth',
        `width=${width},height=${height},left=${left},top=${top},noopener=no`,
      );
      if (!popup) {
        void message.warning(
          bi(
            '浏览器拦截了授权弹窗，请允许当前站点弹窗后重试',
            'Popup was blocked by the browser. Please allow popups and try again.',
          ),
        );
      }
    },
    onError: (err: Error) => {
      if (err.message) void message.error(err.message);
    },
  });

  function openEditor(channel?: BackupChannel) {
    form.resetFields();
    setGdriveGrantId(undefined);
    setGdriveEmail(
      channel?.protocol === 'gdrive' ? channel.account : undefined,
    );
    if (channel) form.setFieldsValue(channel);
    setEditing(channel ?? null);
  }
  const save = useMutation({
    mutationFn: ({ id, data }: { id?: string; data: BackupChannelInput }) =>
      saveBackupChannel(id, data),
    onSuccess: async (_, { id }) => {
      setEditing(undefined);
      await refresh();
      void message.success(
        id
          ? translate('ui.backup_channel_modified')
          : translate('ui.backup_channel_added'),
      );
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
      void message.success(translate('ui.backup_channel_deleted'));
    },
  });
  const test = useMutation({
    mutationFn: testBackupChannel,
    onSuccess: () =>
      void message.success(
        translate('ui.connection_successfully_backup_directory_accessible'),
      ),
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
      void message.success(
        translate('ui.configure_import_complete_co_import_item', summary.total),
      );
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
      <Card
        title={translate('ui.backup_channels')}
        extra={
          <Button type="primary" onClick={() => openEditor()}>
            {translate('ui.add_backup_channel')}
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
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
            locale={{ emptyText: translate('ui.there_is_no_backup_channel') }}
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
              { title: translate('ui.channel_name'), dataIndex: 'name' },
              {
                title: translate('ui.type'),
                dataIndex: 'protocol',
                render: (value: keyof typeof protocols, row) =>
                  row.provider ?? protocols[value] ?? value,
              },
              { title: translate('ui.server_address'), dataIndex: 'endpoint' },
              {
                title: translate('ui.port'),
                dataIndex: 'port',
                render: (value: number | undefined) => value ?? '—',
              },
              {
                title: translate('ui.backup_directory'),
                dataIndex: 'directory',
                render: (value: string | undefined, row) => {
                  if (row.protocol === 's3') {
                    if (!row.bucket) return value || '—';
                    return value ? `${row.bucket}/${value}` : row.bucket;
                  }
                  if (row.protocol === 'gdrive') {
                    if (!row.folderId)
                      return value || bi('云端硬盘根目录', 'Drive Root');
                    return value ? `${row.folderId}/${value}` : row.folderId;
                  }
                  return value ?? '—';
                },
              },
              {
                title: translate('ui.account_number'),
                dataIndex: 'username',
                render: (value: string, row) =>
                  (row.protocol === 'gdrive' && row.account) || value || '—',
              },
              {
                title: translate('ui.status_3'),
                dataIndex: 'enabled',
                render: (value: boolean, row) =>
                  row.unavailable ? (
                    translate('ui.plugin_unavailable')
                  ) : (
                    <Switch
                      aria-label={translate('ui.status', row.name)}
                      checked={value}
                      checkedChildren={translate('ui.enable')}
                      unCheckedChildren={translate('ui.disable_3')}
                      loading={
                        toggle.isPending && toggle.variables?.id === row.id
                      }
                      onChange={(enabled) =>
                        toggle.mutate({ id: row.id, enabled })
                      }
                    />
                  ),
              },
              {
                title: translate('ui.actions_2'),
                key: 'actions',
                render: (_, row) => (
                  <Space size={12}>
                    <Button
                      type="link"
                      size="small"
                      disabled={row.unavailable}
                      onClick={() => openEditor(row)}
                    >
                      {translate('ui.edit_2')}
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
                      {translate('ui.test_connection')}
                    </Button>
                    <Button
                      type="link"
                      size="small"
                      danger
                      disabled={remove.isPending}
                      onClick={() =>
                        modal.confirm({
                          title: translate(
                            'ui.delete_backup_channels',
                            row.name,
                          ),
                          okText: translate('ui.delete_3'),
                          okButtonProps: { danger: true },
                          onOk: () => remove.mutateAsync(row.id),
                        })
                      }
                    >
                      {translate('ui.delete_3')}
                    </Button>
                  </Space>
                ),
              },
            ]}
          />
        </Space>
      </Card>
      {canMigratePanel && (
        <Card
          title={translate('ui.panel_configure_completer_backup_and_migration')}
        >
          <Space direction="vertical" size="small" style={{ width: '100%' }}>
            <Typography.Text type="secondary">
              {translate('ui.export_the_configuration_of_a_website_a_planned')}
            </Typography.Text>
            <Space wrap>
              <Button
                type="primary"
                href={withNodeQuery(PANEL_CONFIG_EXPORT_URL)}
              >
                {translate('ui.export_panel_profile')}
              </Button>
              <Button onClick={openImportModal}>
                {translate('ui.import_profile_restore')}
              </Button>
            </Space>
          </Space>
        </Card>
      )}
      <Modal
        width={640}
        title={
          editing
            ? translate('ui.modify_backup_channel')
            : translate('ui.add_backup_channel')
        }
        open={editing !== undefined}
        onCancel={() => setEditing(undefined)}
        onOk={() => form.submit()}
        confirmLoading={save.isPending}
        forceRender
        okText={translate('ui.save_2')}
        footer={(_, { CancelBtn, OkBtn }) => (
          <Space wrap>
            <Button
              loading={test.isPending && !!test.variables?.config}
              disabled={test.isPending || save.isPending}
              onClick={() =>
                void form
                  .validateFields()
                  .then((config) =>
                    test.mutate({
                      id: editing?.id,
                      config:
                        config.protocol === 'gdrive' && gdriveGrantId
                          ? { ...config, oauthGrantId: gdriveGrantId }
                          : config,
                    }),
                  )
                  .catch(() => {})
              }
            >
              {translate('ui.test_connection')}
            </Button>
            <CancelBtn />
            <OkBtn />
          </Space>
        )}
      >
        <ApplicationSettingsForm
          form={form}
          initialValues={{ protocol: 'webdav', enabled: true, directory: '/' }}
          onFinish={(data) =>
            save.mutate({
              id: editing?.id,
              data:
                data.protocol === 'gdrive' && gdriveGrantId
                  ? { ...data, oauthGrantId: gdriveGrantId }
                  : data,
            })
          }
        >
          <Form.Item
            name="name"
            label={translate('ui.channel_name')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input maxLength={64} />
          </Form.Item>
          <Form.Item
            name="protocol"
            label={translate('ui.type_of_channel')}
            rules={[{ required: true }]}
          >
            <Select
              onChange={(next) => {
                form.setFieldValue('fields', undefined);
                form.setFieldValue(
                  'port',
                  next === 'sftp' ? 22 : next === 'ftp' ? 21 : undefined,
                );
                if (next === 's3') {
                  form.setFieldValue('region', 'us-east-1');
                  form.setFieldValue('directory', '');
                  form.setFieldValue('pathStyle', false);
                } else if (next === 'gdrive') {
                  form.setFieldValue('endpoint', 'https://www.googleapis.com');
                  form.setFieldValue('folderId', '');
                  form.setFieldValue('directory', 'ezpanel');
                } else if (
                  (protocol === 's3' || protocol === 'gdrive') &&
                  (next === 'ftp' || next === 'sftp')
                ) {
                  form.setFieldValue('directory', '/');
                }
                if (
                  next !== 'gdrive' &&
                  (next === 'webdav' ||
                    protocol === 'webdav' ||
                    next === 's3' ||
                    protocol === 's3' ||
                    protocol === 'gdrive' ||
                    !builtin)
                )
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
                  placeholder={
                    editing
                      ? translate(
                          'ui.leave_empty_to_follow_the_saved_documents',
                        )
                      : undefined
                  }
                />
              ) : field.type === 'select' ? (
                <Select
                  options={field.options?.map((value) => ({
                    value,
                    label: field.optionLabels?.[value] ?? value,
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
          {builtin && protocol === 's3' && (
            <>
              <Form.Item
                name="endpoint"
                label={bi('Endpoint 地址', 'Endpoint URL')}
                rules={[{ required: true, whitespace: true }]}
                preserve={false}
                extra={bi(
                  '支持阿里云 OSS、腾讯云 COS、Cloudflare R2、AWS S3、华为云 OBS、MinIO、RustFS 等',
                  'Supports AWS S3, Cloudflare R2, Aliyun OSS, Tencent COS, Huawei OBS, MinIO, RustFS, etc.',
                )}
              >
                <Input placeholder={examples.s3} maxLength={4096} />
              </Form.Item>
              <Form.Item
                name="bucket"
                label={bi('存储桶 (Bucket)', 'Bucket')}
                rules={[{ required: true, whitespace: true }]}
                preserve={false}
              >
                <Input placeholder="my-backup-bucket" maxLength={63} />
              </Form.Item>
              <Form.Item
                name="region"
                label={bi('区域 (Region)', 'Region')}
                initialValue="us-east-1"
                preserve={false}
              >
                <Input
                  placeholder={bi(
                    'us-east-1（Cloudflare R2 填 auto）',
                    'us-east-1 (use "auto" for Cloudflare R2)',
                  )}
                  maxLength={64}
                />
              </Form.Item>
              <Form.Item
                name="username"
                label="Access Key ID"
                rules={[{ required: true, whitespace: true }]}
                preserve={false}
              >
                <Input autoComplete="off" maxLength={256} />
              </Form.Item>
              <Form.Item
                name="password"
                label="Secret Access Key"
                rules={[{ required: !editing || editing.protocol !== 's3' }]}
                preserve={false}
              >
                <Input.Password
                  autoComplete="new-password"
                  placeholder={
                    editing
                      ? translate(
                          'ui.leave_empty_to_use_the_password_already_available',
                        )
                      : undefined
                  }
                />
              </Form.Item>
              <Form.Item
                name="directory"
                label={bi('目录前缀', 'Path Prefix')}
                preserve={false}
                extra={bi(
                  '选填，例如 ezpanel；留空则存放在存储桶根目录',
                  'Optional, e.g. ezpanel; leave blank to store in bucket root',
                )}
              >
                <Input placeholder="ezpanel" maxLength={1024} />
              </Form.Item>
              <Form.Item
                name="pathStyle"
                label={bi('路径风格', 'Path Style')}
                valuePropName="checked"
                initialValue={false}
                preserve={false}
                extra={bi(
                  'MinIO / RustFS 等自建服务建议开启；阿里云 OSS / 腾讯云 COS 请关闭',
                  'Enable for self-hosted MinIO / RustFS; disable for Aliyun OSS / Tencent COS',
                )}
              >
                <Switch />
              </Form.Item>
            </>
          )}
          {builtin && protocol === 'gdrive' && (
            <>
              <Form.Item
                label={bi('Google 账号授权', 'Google Authorization')}
                extra={bi(
                  '点击后跳转 Google 登录，同意授权后自动返回绑定；仅申请 drive.file 最小权限（只管理面板创建的备份文件）',
                  'Redirects to Google sign-in and binds automatically on return; requests minimal drive.file scope',
                )}
              >
                <Space wrap align="center">
                  <Button
                    type={
                      gdriveGrantId || editing?.protocol === 'gdrive'
                        ? 'default'
                        : 'primary'
                    }
                    loading={startGDrive.isPending}
                    onClick={() => startGDrive.mutate()}
                  >
                    {gdriveGrantId || editing?.protocol === 'gdrive'
                      ? bi('重新授权 Google Drive', 'Re-authorize Google Drive')
                      : bi(
                          '一键登录授权 Google Drive',
                          'Sign in with Google Drive',
                        )}
                  </Button>
                  {gdriveGrantId ? (
                    <Tag color="success">
                      {gdriveEmail
                        ? bi(
                            `已授权：${gdriveEmail}`,
                            `Authorized: ${gdriveEmail}`,
                          )
                        : bi('已授权（待保存）', 'Authorized (unsaved)')}
                    </Tag>
                  ) : editing?.protocol === 'gdrive' ? (
                    <Tag color="success">
                      {gdriveEmail
                        ? bi(
                            `已授权：${gdriveEmail}`,
                            `Authorized: ${gdriveEmail}`,
                          )
                        : bi('已保存授权', 'Saved authorization')}
                    </Tag>
                  ) : null}
                </Space>
              </Form.Item>
              <Form.Item name="oauthGrantId" hidden preserve={false}>
                <Input />
              </Form.Item>
              <Form.Item
                name="folderId"
                label={bi('目标文件夹 ID', 'Target Folder ID')}
                preserve={false}
                extra={bi(
                  '选填，Google Drive 文件夹链接中 /folders/ 后面的 ID；留空则存入云端硬盘根目录',
                  'Optional folder ID from the Google Drive /folders/ URL; leave blank to use Drive root',
                )}
              >
                <Input
                  placeholder="1AbCdEfGhIjKlMnOpQrStUvWxYz"
                  maxLength={128}
                />
              </Form.Item>
              <Form.Item
                name="directory"
                label={bi('子目录前缀', 'Subfolder Prefix')}
                preserve={false}
                extra={bi(
                  '选填，例如 ezpanel；系统会自动按层级创建子目录',
                  'Optional, e.g. ezpanel; subfolders are created automatically',
                )}
              >
                <Input placeholder="ezpanel" maxLength={1024} />
              </Form.Item>
            </>
          )}
          {builtin && protocol !== 's3' && protocol !== 'gdrive' && (
            <>
              <Form.Item
                name="endpoint"
                label={
                  protocol === 'webdav'
                    ? translate('ui.server_directory_address')
                    : translate('ui.server_address')
                }
                rules={[{ required: true }]}
                preserve={false}
              >
                <Input placeholder={examples[protocol]} />
              </Form.Item>
              {protocol !== 'webdav' && (
                <Form.Item
                  name="port"
                  label={translate('ui.port')}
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
                label={translate('ui.account_number')}
                rules={[{ required: protocol !== 'webdav' }]}
                preserve={false}
              >
                <Input autoComplete="off" />
              </Form.Item>
              <Form.Item
                name="password"
                label={translate('ui.password')}
                preserve={false}
              >
                <Input.Password
                  autoComplete="new-password"
                  placeholder={
                    editing
                      ? translate(
                          'ui.leave_empty_to_use_the_password_already_available',
                        )
                      : undefined
                  }
                />
              </Form.Item>
              {protocol !== 'webdav' && (
                <Form.Item
                  name="directory"
                  label={translate('ui.backup_directory')}
                  rules={[{ required: true, whitespace: true }]}
                  preserve={false}
                  extra={translate(
                    'ui.fill_in_the_directory_on_a_remote_server',
                  )}
                >
                  <Input placeholder="/backup" maxLength={4096} />
                </Form.Item>
              )}
            </>
          )}
          <Form.Item
            name="enabled"
            label={translate('ui.enable')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>
      <Modal
        title={translate('ui.import_panel_profile_restoration')}
        open={canMigratePanel && importOpen}
        onCancel={() => setImportOpen(false)}
        okText={
          importSummary?.preview
            ? translate('ui.confirm_import')
            : importSummary
              ? translate('ui.completed')
              : translate('ui.precheck_configuration')
        }
        cancelText={
          importSummary ? translate('ui.close_2') : translate('ui.cancel_2')
        }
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
            void message.warning(
              translate('ui.select_a_json_configuration_bundle'),
            );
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
            <Form.Item label={translate('ui.package_file')} required>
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
                <Button>{translate('ui.select_json_profile')}</Button>
              </Upload>
            </Form.Item>
            <Form.Item
              label={translate('ui.overwrite_existing_configuration')}
              extra={translate('ui.updates_the_same_id_or_profile_that_is')}
            >
              <Switch
                checked={importOverwrite}
                onChange={(overwrite) => {
                  setImportOverwrite(overwrite);
                  setImportSummary(null);
                }}
                checkedChildren={translate('ui.overwrite')}
                unCheckedChildren={translate('ui.skip_2')}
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
                    ? translate(
                        'ui.pre_check_passed_expected_import_item',
                        importSummary.total,
                      )
                    : translate(
                        'ui.import_completed_with_import_item',
                        importSummary.total,
                      )
                }
                description={importSummary.warnings.map((warning) => (
                  <div key={warning}>{warning}</div>
                ))}
              />
              <Descriptions size="small" bordered column={2}>
                {importCategoryLabels.map(([key, label]) => (
                  <Descriptions.Item key={key} label={label}>
                    {translate('ui.import_3')}
                    {importSummary.imported[key] ?? 0}
                    {translate('ui.skip')} {importSummary.skipped[key] ?? 0}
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
