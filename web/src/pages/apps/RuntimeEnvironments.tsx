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
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const [checkingVersion, setCheckingVersion] = useState(false);
  const fixedCatalog = app.id === 'java' || app.id === 'tomcat';
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(10);
  const environments = useQuery({
    queryKey: ['runtime-environments', app.id, page, size],
    queryFn: ({ signal }) =>
      runtimeEnvironments(app.id, signal, { page, page_size: size }),
  });
  async function checkVersion(version: string) {
    if (checkingVersion) return;
    setCheckingVersion(true);
    try {
      const { list } = await fetchAppReleases(app.id, !fixedCatalog);
      if (fixedCatalog) {
        modal.info({
          title: `${app.name} 版本目录`,
          content: (
            <Space
              direction="vertical"
              style={{ maxHeight: '55vh', overflowY: 'auto' }}
            >
              <Typography.Text>
                已安装 {runtimeVersionLabel(app.id, version)}
              </Typography.Text>
              <Typography.Text type="secondary">
                可安装版本来自面板内置目录，随面板发布更新。
              </Typography.Text>
              {list.map((release) => (
                <Typography.Text key={release.version}>
                  {runtimeVersionLabel(app.id, release.version)}
                  {release.unavailableReason &&
                    ` · ${release.unavailableReason}`}
                </Typography.Text>
              ))}
            </Space>
          ),
        });
        return;
      }
      await Promise.all([
        environments.refetch(),
        client.invalidateQueries({ queryKey: ['software'] }),
      ]);
      void message.success(`已检查 ${app.name} 可用更新`);
    } catch (error) {
      void message.error(
        error instanceof Error ? error.message : '版本目录读取失败',
      );
    } finally {
      setCheckingVersion(false);
    }
  }
  return (
    <Modal
      open
      centered
      width={LAYOUT.databaseModalWidth}
      title={`${app.name} 环境管理`}
      footer={null}
      onCancel={onClose}
    >
      <Space direction="vertical" style={{ width: '100%' }}>
        <Button
          type="primary"
          disabled={!app.installable || busy}
          onClick={onInstall}
        >
          新建环境
        </Button>
        {environments.error && (
          <Alert
            type="error"
            message={environments.error.message}
            action={
              <Button onClick={() => void environments.refetch()}>重试</Button>
            }
          />
        )}
        <ContentSizedTable<RuntimeEnvironment>
          fillColumn="projects"
          rowKey="id"
          dataSource={environments.data?.list}
          loading={environments.isPending}
          locale={{ emptyText: '暂无运行环境' }}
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
              title: '已安装版本',
              key: 'version',
              render: (_, row) => (
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  loading={checkingVersion}
                  title={fixedCatalog ? '查看版本目录' : '点击检查更新'}
                  onClick={() => void checkVersion(row.version)}
                >
                  {runtimeEnvironmentLabel(row, app.id)}
                </Button>
              ),
            },
            {
              title: '关联项目',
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
              title: '操作',
              render: (_, row) => (
                <Button
                  type="link"
                  danger
                  disabled={busy || row.projects.length > 0}
                  onClick={() => onUninstall(row)}
                >
                  卸载
                </Button>
              ),
            },
          ]}
        />
      </Space>
    </Modal>
  );
}
