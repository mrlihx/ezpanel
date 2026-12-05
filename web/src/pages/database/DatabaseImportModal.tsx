import { t as translate } from '../../i18n';
import { useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  Modal,
  Space,
  Tag,
  Typography,
} from 'antd';
import {
  FileTextOutlined,
  FolderOpenOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { request } from '../../api/client';
import { databaseImportPath, type ImportFile } from '../../api/database';
import type { TaskSummary } from '../../api/task';
import ContentSizedTable from '../../components/ContentSizedTable';
import { LAYOUT, SPACING } from '../../styles/tokens';
import { formatSize, formatTime } from '../../utils/format';

const pageSize = 10;
const taskStatus = {
  running: { color: 'processing', label: translate('ui.in_progress') },
  success: { color: 'success', label: translate('ui.success') },
  failed: { color: 'error', label: translate('ui.failed') },
  interrupted: { color: 'warning', label: translate('ui.interrupted') },
};

export default function DatabaseImportModal({
  serverId,
  serverName,
  database,
  onClose,
  onTask,
}: {
  serverId: string;
  serverName: string;
  database: string;
  onClose: () => void;
  onTask: (id: string) => void;
}) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const fileInput = useRef<HTMLInputElement>(null);
  const [localPath, setLocalPath] = useState<string>();
  const [fileToRun, setFileToRun] = useState<ImportFile>();
  const [confirmation, setConfirmation] = useState('');
  const [search, setSearch] = useState('');
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const [logPage, setLogPage] = useState(1);
  const [showLogs, setShowLogs] = useState(false);
  const path = databaseImportPath(serverId, database);
  const files = useQuery({
    queryKey: ['database-import-files', path, page, keyword],
    queryFn: ({ signal }) =>
      request<{ directory: string; list: ImportFile[]; total: number }>(path, {
        params: { page, page_size: pageSize, keyword },
        signal,
        silentError: true,
      }),
  });
  const logs = useQuery({
    queryKey: ['database-import-logs', path, logPage],
    queryFn: ({ signal }) =>
      request<{ list: TaskSummary[]; total: number }>(`${path}/logs`, {
        params: { page: logPage, page_size: pageSize },
        signal,
        silentError: true,
      }),
    enabled: showLogs,
    refetchInterval: (query) =>
      query.state.data?.list.some((task) => task.status === 'running')
        ? 2000
        : false,
  });
  const stage = useMutation({
    mutationFn: (source: File | string) => {
      if (typeof source === 'string') {
        return request(`${path}/local`, {
          method: 'POST',
          data: { path: source },
        });
      }
      const data = new FormData();
      data.append('file', source);
      return request(`${path}/upload`, { method: 'POST', data });
    },
    onSuccess: () => {
      setLocalPath(undefined);
      setShowLogs(false);
      setPage(1);
      setSearch('');
      setKeyword('');
      void message.success(translate('ui.backup_file_added'));
      return client.invalidateQueries({
        queryKey: ['database-import-files', path],
      });
    },
  });
  const start = useMutation({
    mutationFn: (file: ImportFile) =>
      request<{ taskId: string }>(`${path}/run`, {
        method: 'POST',
        data: {
          ...(file.backupId
            ? { backupId: file.backupId }
            : { name: file.name }),
          confirmDatabase: confirmation,
        },
      }),
    onSuccess: ({ taskId }) => {
      setFileToRun(undefined);
      setLogPage(1);
      onTask(taskId);
      return client.invalidateQueries({
        queryKey: ['database-import-logs', path],
      });
    },
  });
  const grid = showLogs ? logs : files;

  return (
    <>
      <Modal
        open
        title={translate('ui.import_local_backup')}
        width={LAYOUT.trashModalWidth}
        footer={null}
        maskClosable={false}
        closable={!stage.isPending && !start.isPending}
        keyboard={!stage.isPending && !start.isPending}
        onCancel={onClose}
      >
        <Flex vertical gap={SPACING.lg}>
          <Typography.Text type="secondary">
            {translate('ui.target_database_2')}
            {serverName} / {database}
          </Typography.Text>
          <Flex align="center" justify="space-between" gap={SPACING.sm} wrap>
            <Space wrap>
              <input
                type="file"
                ref={fileInput}
                accept=".sql,.zip,.sql.gz,.tar.gz,.gz,.tgz"
                hidden
                onChange={(event) => {
                  const file = event.currentTarget.files?.[0];
                  event.currentTarget.value = '';
                  if (file) stage.mutate(file);
                }}
              />
              <Button
                type="primary"
                icon={<UploadOutlined />}
                loading={stage.isPending && localPath === undefined}
                disabled={stage.isPending}
                onClick={() => fileInput.current?.click()}
              >
                {translate('ui.upload_from_local')}
              </Button>
              <Button
                icon={<FolderOpenOutlined />}
                disabled={stage.isPending}
                onClick={() => setLocalPath('')}
              >
                {translate('ui.import_from_home')}
              </Button>
              <Button
                icon={<FileTextOutlined />}
                onClick={() => setShowLogs(!showLogs)}
              >
                {showLogs
                  ? translate('ui.return_backup_file')
                  : translate('ui.show_log')}
              </Button>
            </Space>
            {!showLogs && (
              <Input.Search
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder={translate('ui.search_filename')}
                aria-label={translate('ui.search_filename')}
                allowClear
                style={{ width: LAYOUT.appSearchWidth, maxWidth: '100%' }}
                onSearch={(value) => {
                  setKeyword(value.trim());
                  setPage(1);
                }}
              />
            )}
          </Flex>
          {grid.error && <Alert type="error" message={grid.error.message} />}
          {showLogs ? (
            <ContentSizedTable<TaskSummary>
              rowKey="taskId"
              fillColumn="startedAt"
              size="small"
              loading={logs.isLoading}
              dataSource={logs.data?.list}
              locale={{
                emptyText: translate('ui.import_record_not_available'),
              }}
              pagination={{
                current: logPage,
                pageSize,
                total: logs.data?.total,
                showSizeChanger: false,
                onChange: setLogPage,
              }}
              columns={[
                {
                  title: translate('ui.start_time_2'),
                  dataIndex: 'startedAt',
                  render: formatTime,
                },
                {
                  title: translate('ui.status_3'),
                  render: (_, task) => (
                    <Tag color={taskStatus[task.status].color}>
                      {taskStatus[task.status].label}
                    </Tag>
                  ),
                },
                {
                  title: translate('ui.actions_2'),
                  align: 'right',
                  render: (_, task) => (
                    <Button
                      type="link"
                      size="small"
                      onClick={() => onTask(task.taskId)}
                    >
                      {translate('ui.view_log')}
                    </Button>
                  ),
                },
              ]}
            />
          ) : (
            <ContentSizedTable<ImportFile>
              rowKey={(file) =>
                file.backupId
                  ? `backup:${file.backupId}`
                  : `staged:${file.name}`
              }
              fillColumn="name"
              size="small"
              loading={files.isLoading}
              dataSource={files.data?.list}
              locale={{
                emptyText: keyword
                  ? translate('ui.no_matching_file')
                  : translate('ui.no_backup_file_available'),
              }}
              pagination={{
                current: page,
                pageSize,
                total: files.data?.total,
                showSizeChanger: false,
                onChange: setPage,
              }}
              columns={[
                {
                  title: translate('ui.file_name'),
                  dataIndex: 'name',
                  ellipsis: true,
                },
                {
                  title: translate('ui.source'),
                  render: (_, file) =>
                    file.backupId
                      ? translate('ui.local_backup_2')
                      : translate('ui.staged_file'),
                },
                {
                  title: translate('ui.modified'),
                  dataIndex: 'modTime',
                  width: 185,
                  render: formatTime,
                },
                {
                  title: translate('ui.size'),
                  dataIndex: 'size',
                  align: 'right',
                  render: formatSize,
                },
                {
                  title: translate('ui.actions_2'),
                  align: 'right',
                  render: (_, file) => (
                    <Space size={SPACING.xs}>
                      <Button
                        type="link"
                        size="small"
                        onClick={() => {
                          setConfirmation('');
                          setFileToRun(file);
                        }}
                      >
                        {translate('ui.import_2')}
                      </Button>
                      {!file.backupId && (
                        <Button
                          type="link"
                          size="small"
                          danger
                          onClick={() =>
                            modal.confirm({
                              title: translate('ui.remove_suspense_backup'),
                              content: file.name,
                              okButtonProps: { danger: true },
                              onOk: async () => {
                                await request(path, {
                                  method: 'DELETE',
                                  data: { name: file.name },
                                });
                                if (page > 1 && files.data?.list.length === 1)
                                  setPage(page - 1);
                                await client.invalidateQueries({
                                  queryKey: ['database-import-files', path],
                                });
                              },
                            })
                          }
                        >
                          {translate('ui.delete_3')}
                        </Button>
                      )}
                    </Space>
                  ),
                },
              ]}
            />
          )}
          <Flex vertical gap={SPACING.xs}>
            <Typography.Text type="secondary">
              {translate('ui.supports_sql_zip_sql_gz_tar_gz_gz')}
            </Typography.Text>
            {files.data?.directory && (
              <Typography.Text
                type="secondary"
                style={{ overflowWrap: 'anywhere' }}
              >
                {translate('ui.staging_directory')}
                {files.data.directory}
              </Typography.Text>
            )}
          </Flex>
        </Flex>
      </Modal>
      <Modal
        open={localPath !== undefined}
        title={translate('ui.import_from_home')}
        onCancel={() => setLocalPath(undefined)}
        confirmLoading={stage.isPending}
        closable={!stage.isPending}
        keyboard={!stage.isPending}
        maskClosable={false}
        okText={translate('ui.add_file')}
        cancelButtonProps={{ disabled: stage.isPending }}
        okButtonProps={{ disabled: !localPath?.trim() }}
        onOk={() => stage.mutate(localPath!.trim())}
      >
        <Form layout="horizontal" colon={false}>
          <Form.Item
            label={translate('ui.server_file_path')}
            htmlFor="database-import-local-path"
          >
            <Input
              id="database-import-local-path"
              value={localPath ?? ''}
              disabled={stage.isPending}
              placeholder="/www/backup/example.sql.gz"
              onChange={(event) => setLocalPath(event.target.value)}
            />
          </Form.Item>
        </Form>
        <Typography.Text type="secondary">
          {translate('ui.enter_the_absolute_path_of_the_file_on')}
        </Typography.Text>
      </Modal>
      <Modal
        open={fileToRun !== undefined}
        title={translate('ui.confirm_import_backup')}
        onCancel={() => setFileToRun(undefined)}
        confirmLoading={start.isPending}
        closable={!start.isPending}
        keyboard={!start.isPending}
        maskClosable={false}
        okText={translate('ui.start_import')}
        cancelButtonProps={{ disabled: start.isPending }}
        okButtonProps={{ danger: true, disabled: confirmation !== database }}
        onOk={() => start.mutate(fileToRun!)}
      >
        <Flex vertical gap={SPACING.md}>
          <Typography.Text style={{ overflowWrap: 'anywhere' }}>
            {translate('ui.will')}
            {fileToRun?.name}
            {translate('ui.import')}
            {serverName} / {database}
          </Typography.Text>
          <Alert
            type="warning"
            showIcon
            message={translate('ui.use_a_trusted_backup_for_a_single_database')}
          />
          <Form layout="horizontal" colon={false}>
            <Form.Item
              label={translate('ui.confirm_database_name')}
              htmlFor="database-import-confirmation"
              style={{ marginBottom: 0 }}
            >
              <Input
                id="database-import-confirmation"
                placeholder={database}
                value={confirmation}
                disabled={start.isPending}
                onChange={(event) => setConfirmation(event.target.value)}
              />
            </Form.Item>
          </Form>
        </Flex>
      </Modal>
    </>
  );
}
