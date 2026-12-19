import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Alert, Button, Modal, Space, Typography } from 'antd';
import {
  ArrowUpOutlined,
  FileOutlined,
  FolderOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { request } from '../../api/client';
import { files, type FileEntry } from '../../api/file';
import type { ProjectRuntime } from '../../api/website';
import ContentSizedTable from '../../components/ContentSizedTable';

type ProjectEntry = Pick<FileEntry, 'name' | 'path' | 'isDir'> &
  Partial<Pick<FileEntry, 'isLink' | 'protected'>>;

export default function ProjectEntryPicker({
  root,
  runtime,
  siteId,
  war = false,
  onSelect,
  onClose,
}: {
  root: string;
  runtime: ProjectRuntime;
  siteId?: string;
  war?: boolean;
  onSelect: (file: string) => void;
  onClose: () => void;
}) {
  const java = runtime === 'java';
  const browseRoot = java ? '.' : root;
  const [path, setPath] = useState(browseRoot);
  const [page, setPage] = useState(1);
  const prefix = java ? '' : root === '/' ? '/' : `${root}/`;
  const javaExtension = war ? '.war' : '.jar';
  const entries = useQuery({
    queryKey: ['project-entry-files', runtime, siteId, root, war, path, page],
    queryFn: ({ signal }) =>
      java
        ? request<{ list: ProjectEntry[]; total: number }>(
            `/api/websites/${encodeURIComponent(siteId!)}/java-artifacts`,
            {
              params: {
                dir: path,
                page,
                page_size: 20,
                extension: javaExtension,
              },
              signal,
              silentError: true,
            },
          )
        : files<{ list: ProjectEntry[]; total: number }>('/list', {
            params: {
              path,
              page,
              page_size: 20,
              extension: runtime === 'python' ? '.py' : undefined,
            },
            signal,
            silentError: true,
          }),
  });
  const go = (next: string) => {
    setPath(next);
    setPage(1);
  };
  return (
    <Modal
      title={
        runtime === 'go'
          ? translate('ui.select_project_execution_document')
          : runtime === 'java'
            ? war
              ? translate('ui.select_war_file')
              : translate('ui.select_jar_file')
            : translate('ui.select_entry_file')
      }
      open
      footer={null}
      onCancel={onClose}
    >
      <Space style={{ marginBottom: 12 }}>
        <Button
          icon={<ArrowUpOutlined />}
          disabled={path === browseRoot}
          onClick={() => {
            const parent = path.lastIndexOf('/');
            go(parent > 0 ? path.slice(0, parent) : java ? '.' : '/');
          }}
        >
          {translate('ui.upper')}
        </Button>
        <Typography.Text code>
          /{path === browseRoot ? '' : path.slice(prefix.length)}
        </Typography.Text>
      </Space>
      {entries.error && <Alert type="error" message={entries.error.message} />}
      <ContentSizedTable<ProjectEntry>
        fillColumn="name"
        rowKey="path"
        size="small"
        loading={entries.isLoading}
        dataSource={entries.data?.list}
        scroll={{ y: 320 }}
        pagination={{
          current: page,
          pageSize: 20,
          total: entries.data?.total,
          showSizeChanger: false,
          onChange: setPage,
        }}
        columns={[
          {
            title: translate('ui.name'),
            dataIndex: 'name',
            render: (_, file) => {
              const relative = file.path.slice(prefix.length);
              const valid =
                java ||
                (runtime === 'python'
                  ? /^[A-Za-z_]\w*(?:\/[A-Za-z_]\w*)*$/.test(
                      file.isDir ? relative : relative.slice(0, -3),
                    )
                  : /^[a-zA-Z0-9/._-]+$/.test(relative) &&
                    (file.isDir ||
                      runtime === 'go' ||
                      (runtime === 'dotnet' && /\.dll$/i.test(relative)) ||
                      (runtime === 'bun' &&
                        /\.[cm]?[jt]sx?$/i.test(relative)) ||
                      /\.[cm]?js$/.test(relative)));
              return (
                <Button
                  type="link"
                  icon={file.isDir ? <FolderOutlined /> : <FileOutlined />}
                  disabled={
                    !valid ||
                    file.protected ||
                    file.isLink ||
                    !file.path.startsWith(prefix)
                  }
                  onClick={() =>
                    file.isDir ? go(file.path) : onSelect(relative)
                  }
                >
                  {file.name}
                </Button>
              );
            },
          },
        ]}
      />
    </Modal>
  );
}
