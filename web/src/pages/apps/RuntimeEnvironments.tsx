import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Button, Modal, Space, Typography } from 'antd';
import {
  applicationVersions as fetchAppReleases,
  runtimeEnvironments,
  runtimeEnvironmentLabel,
  runtimeVersionLabel,
  type Application,
  type RuntimeEnvironment,
} from '../../api/software';
import ContentSizedTable from '../../components/ContentSizedTable';
import { LAYOUT } from '../../styles/tokens';

export default function RuntimeEnvironments({
  app,
  busy,
  onClose,
  onInstall,
  onUninstall,
}: {
  app: Application;
  busy: boolean;
  onClose: () => void;
  onInstall: () => void;
  onUninstall: (environment: RuntimeEnvironment) => void;
}) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [checkingId, setCheckingId] = useState<string | null>(null);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(10);
  const environments = useQuery({
    queryKey: ['runtime-environments', app.id, page, size],
    queryFn: ({ signal }) =>
      runtimeEnvironments(app.id, signal, { page, page_size: size }),
  });
  async function checkVersion(environmentId: string) {
    if (checkingId) return;
    setCheckingId(environmentId);
    try {
      await fetchAppReleases(app.id, true);
      await Promise.all([
        environments.refetch(),
        client.invalidateQueries({ queryKey: ['software'] }),
        client.invalidateQueries({ queryKey: ['software-catalog'] }),
      ]);
      void message.success(translate('ui.checked_available_updates', app.name));
    } catch (error) {
      void message.error(
        error instanceof Error
          ? error.message
          : translate('ui.version_directory_reading_failed'),
      );
    } finally {
      setCheckingId(null);
    }
  }
  return (
    <Modal
      open
      centered
      width={LAYOUT.databaseModalWidth}
      title={translate('ui.environmental_management', app.name)}
      footer={null}
      onCancel={onClose}
    >
      <Space direction="vertical" style={{ width: '100%' }}>
        <Button
          type="primary"
          disabled={!app.installable || busy}
          onClick={onInstall}
        >
          {translate('ui.new_environment')}
        </Button>
        {environments.error && (
          <Alert
            type="error"
            message={environments.error.message}
            action={
              <Button onClick={() => void environments.refetch()}>
                {translate('ui.retry')}
              </Button>
            }
          />
        )}
        <ContentSizedTable<RuntimeEnvironment>
          fillColumn="projects"
          rowKey="id"
          dataSource={environments.data?.list}
          loading={environments.isPending}
          locale={{ emptyText: translate('ui.no_runtimes_available') }}
          pagination={{
            current: page,
            pageSize: size,
            total: environments.data?.total,
            showSizeChanger: true,
            onChange(next, nextSize) {
              setPage(nextSize === size ? next : 1);
              setSize(nextSize);
            },
          }}
          columns={[
            {
              title: translate('ui.installed_version'),
              key: 'version',
              render: (_, row) => (
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  loading={checkingId === row.id}
                  title={translate('ui.click_to_check_for_updates')}
                  onClick={() => void checkVersion(row.id)}
                >
                  {runtimeEnvironmentLabel(row, app.id)}
                  {row.updateVersion
                    ? ` → ${runtimeVersionLabel(app.id, row.updateVersion)}`
                    : ''}
                </Button>
              ),
            },
            {
              title: translate('ui.associated_items'),
              key: 'projects',
              render: (_, row) =>
                row.projects.length ? (
                  row.projects.map((project) => (
                    <div key={project.id} style={{ overflowWrap: 'anywhere' }}>
                      {project.name}
                    </div>
                  ))
                ) : (
                  <Typography.Text type="secondary">—</Typography.Text>
                ),
            },
            {
              title: translate('ui.actions_2'),
              render: (_, row) => (
                <Button
                  type="link"
                  danger
                  disabled={busy || row.projects.length > 0}
                  onClick={() => onUninstall(row)}
                >
                  {translate('ui.uninstall')}
                </Button>
              ),
            },
          ]}
        />
      </Space>
    </Modal>
  );
}
