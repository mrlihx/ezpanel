import {
  Alert,
  Button,
  Input,
  Modal,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  composeUpgradePreview,
  upgradeComposeProject,
  type ComposeUpgradePreviewRow,
} from '../../../api/docker';
import { useState } from 'react';
import { bi, t } from '../../../i18n';

const actions = {
  keep: { label: t('ui.compose_preview_keep'), color: 'default' },
  recreate: { label: t('ui.compose_preview_recreate'), color: 'warning' },
  create: { label: t('ui.compose_preview_create'), color: 'success' },
  remove: { label: t('ui.compose_preview_remove'), color: 'error' },
  restart: { label: t('ui.compose_preview_restart'), color: 'warning' },
  start: { label: t('ui.compose_preview_start'), color: 'processing' },
  scale: { label: t('ui.compose_preview_scale'), color: 'processing' },
  unknown: { label: t('ui.compose_preview_unknown'), color: 'default' },
};
const reasons = {
  image: t('ui.compose_preview_changed_image'),
  config: t('ui.compose_preview_changed_config'),
};

const changes = {
  ports: t('ui.compose_preview_ports'),
  mounts: t('ui.compose_preview_mounts'),
  replicas: t('ui.compose_preview_replicas'),
};

function imageId(id: string) {
  return (
    <Typography.Text code title={id}>
      {id.replace(/^sha256:/, '').slice(0, 12)}
    </Typography.Text>
  );
}

export default function ComposeUpgradePreview({
  project,
  onClose,
  onSubmitted,
}: {
  project: string;
  onClose: () => void;
  onSubmitted: (taskId: string) => void;
}) {
  const preview = useQuery({
    queryKey: ['compose-upgrade-preview', project],
    queryFn: ({ signal }) => composeUpgradePreview(project, signal),
    retry: false,
    staleTime: 0,
  });
  const [password, setPassword] = useState('');
  const migration = preview.data?.adminMigration;
  const upgrade = useMutation({
    mutationFn: () =>
      upgradeComposeProject(
        project,
        migration
          ? { adminPassword: password, adminRevision: migration.revision }
          : undefined,
      ),
    onSuccess: ({ taskId }) => onSubmitted(taskId),
  });

  return (
    <Modal
      open
      width={840}
      title={t('ui.compose_upgrade_preview', project)}
      okText={t('ui.compose_upgrade_confirm')}
      okButtonProps={{
        disabled: preview.isFetching || (!!migration && !password.trim()),
      }}
      confirmLoading={upgrade.isPending}
      cancelButtonProps={{ disabled: upgrade.isPending }}
      onCancel={upgrade.isPending ? undefined : onClose}
      onOk={() => upgrade.mutate()}
    >
      <Space direction="vertical" size={12} style={{ width: '100%' }}>
        <Alert
          showIcon
          type={
            preview.isError || preview.data?.supported === false
              ? 'warning'
              : 'info'
          }
          message={t(
            preview.isError || preview.data?.supported === false
              ? 'ui.compose_upgrade_preview_unavailable'
              : 'ui.compose_upgrade_preview_note',
          )}
          description={preview.error?.message}
          action={
            preview.isError ? (
              <Button
                size="small"
                loading={preview.isFetching}
                onClick={() => void preview.refetch()}
              >
                {t('ui.retry')}
              </Button>
            ) : undefined
          }
        />
        {migration && (
          <Alert
            showIcon
            type="warning"
            message={bi(
              '管理入口将改为仅监听本机并要求登录',
              'The admin endpoint will bind to localhost and require sign-in',
            )}
            description={
              <Input.Password
                autoComplete="new-password"
                aria-label={bi('管理员密码', 'Admin password')}
                placeholder={bi(
                  '设置 admin 登录密码',
                  'Set the admin password',
                )}
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
            }
          />
        )}
        {(preview.isFetching || preview.data?.supported) && (
          <Table<ComposeUpgradePreviewRow>
            rowKey="service"
            size="small"
            loading={preview.isFetching}
            pagination={false}
            expandable={{
              rowExpandable: (row) => !!row.changes?.length,
              expandedRowRender: (row) => (
                <Space direction="vertical" size={4}>
                  {row.changes?.map((change) => (
                    <Typography.Text key={change.kind}>
                      {changes[change.kind]} ·{' '}
                      {change.before?.join(', ') || '—'} ⇢{' '}
                      {change.after?.join(', ') || '—'}
                    </Typography.Text>
                  ))}
                </Space>
              ),
            }}
            scroll={{ x: 650 }}
            dataSource={preview.data?.list ?? []}
            columns={[
              { title: t('ui.compose_preview_service'), dataIndex: 'service' },
              {
                title: t('ui.compose_preview_image'),
                dataIndex: 'image',
                render: (image?: string) => image || '—',
              },
              {
                title: t('ui.compose_preview_current'),
                dataIndex: 'current',
                render: (ids?: string[]) =>
                  ids?.length ? (
                    <Space wrap>
                      {ids.map((id) => (
                        <span key={id}>{imageId(id)}</span>
                      ))}
                    </Space>
                  ) : (
                    '—'
                  ),
              },
              {
                title: t('ui.compose_preview_target'),
                dataIndex: 'target',
                render: (id: string | undefined, row) =>
                  id ? (
                    imageId(id)
                  ) : row.image ? (
                    <Typography.Text
                      type="secondary"
                      title={t('ui.compose_preview_target_unknown')}
                    >
                      {t('ui.compose_preview_unknown')}
                    </Typography.Text>
                  ) : (
                    '—'
                  ),
              },
              {
                title: t('ui.compose_preview_impact'),
                dataIndex: 'action',
                render: (action: ComposeUpgradePreviewRow['action'], row) => {
                  const actionMeta = actions[action] ?? actions.unknown;
                  return (
                    <Space direction="vertical" size={2}>
                      <Tag color={actionMeta.color}>{actionMeta.label}</Tag>
                      {row.reasons?.length ? (
                        <Typography.Text type="secondary">
                          {row.reasons
                            .map((reason) => reasons[reason])
                            .join(' / ')}
                        </Typography.Text>
                      ) : null}
                    </Space>
                  );
                },
              },
            ]}
          />
        )}
      </Space>
    </Modal>
  );
}
