import { t as translate } from '../../i18n';
import { useDebouncedValue } from '../../hooks/useDebouncedValue';
import { useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { removeCachedRows } from '../../utils/removeCachedRows';
import {
  Alert,
  App,
  Breadcrumb,
  Button,
  Empty,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Space,
  Spin,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import {
  ArrowUp,
  Download,
  File,
  FilePenLine,
  FilePlus,
  Folder,
  FolderPlus,
  KeyRound,
  Link2,
  Pencil,
  RotateCw,
  Search,
  Trash2,
  Upload,
} from 'lucide-react';
import {
  chmodContainerPath,
  containerFileContent,
  containerFileDownloadUrl,
  containerFiles,
  createContainerFile,
  deleteContainerPaths,
  mkdirContainerPath,
  renameContainerPath,
  saveContainerFileContent,
  uploadContainerFile,
  type ContainerFileEntry,
} from '../../api/docker';
import { formatSize } from '../../utils/format';

function joinContainerPath(dir: string, name: string): string {
  const trimmed = name.trim();
  if (trimmed.startsWith('/')) return trimmed;
  if (dir === '/' || !dir) return `/${trimmed}`;
  return `${dir.replace(/\/+$/, '')}/${trimmed}`;
}

export default function ContainerFilesModal({
  containerId,
  containerName,
  onClose,
}: {
  containerId: string;
  containerName: string;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const [currentPath, setCurrentPath] = useState('/');
  const [pathInput, setPathInput] = useState('/');
  const [editingPath, setEditingPath] = useState(false);
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const search = useDebouncedValue(keyword);
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [uploading, setUploading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const uploadInputRef = useRef<HTMLInputElement>(null);

  // Sub-modal states
  const [mkdirOpen, setMkdirOpen] = useState(false);
  const [createFileOpen, setCreateFileOpen] = useState(false);
  const [renameTarget, setRenameTarget] = useState<ContainerFileEntry | null>(
    null,
  );
  const [chmodTarget, setChmodTarget] = useState<ContainerFileEntry | null>(
    null,
  );
  const [editorState, setEditorState] = useState<{
    open: boolean;
    loading: boolean;
    saving: boolean;
    path: string;
    content: string;
    error?: string;
  }>({
    open: false,
    loading: false,
    saving: false,
    path: '',
    content: '',
  });

  const [mkdirForm] = Form.useForm<{ name: string }>();
  const [createFileForm] = Form.useForm<{ name: string; content: string }>();
  const [renameForm] = Form.useForm<{ newName: string }>();
  const [chmodForm] = Form.useForm<{ mode: string }>();

  const client = useQueryClient();
  const query = useQuery({
    queryKey: [
      'docker-container-files',
      containerId,
      currentPath,
      page,
      search,
    ],
    queryFn: ({ signal }) =>
      containerFiles(
        containerId,
        { path: currentPath, page, page_size: 50, keyword: search },
        signal,
      ),
    retry: false,
  });

  function navigateTo(next: string) {
    const cleaned = next.trim() || '/';
    const normalized = cleaned.startsWith('/') ? cleaned : `/${cleaned}`;
    setCurrentPath(normalized);
    setPage(1);
    setPathInput(normalized);
    setEditingPath(false);
    setSelectedPaths([]);
  }

  function goParent() {
    if (currentPath === '/') return;
    const parts = currentPath.split('/').filter(Boolean);
    parts.pop();
    navigateTo(parts.length ? `/${parts.join('/')}` : '/');
  }

  async function openEditor(entry: ContainerFileEntry) {
    setEditorState({
      open: true,
      loading: true,
      saving: false,
      path: entry.path,
      content: '',
      error: undefined,
    });
    try {
      const data = await containerFileContent(containerId, entry.path);
      setEditorState((prev) => ({
        ...prev,
        loading: false,
        content: data.content,
      }));
    } catch (err) {
      setEditorState((prev) => ({
        ...prev,
        loading: false,
        error:
          err instanceof Error
            ? err.message
            : translate('ui.failed_to_read_file_contents'),
      }));
    }
  }

  async function handleSaveEditor() {
    setEditorState((prev) => ({ ...prev, saving: true }));
    try {
      await saveContainerFileContent(
        containerId,
        editorState.path,
        editorState.content,
      );
      message.success(translate('ui.file_saved'));
      setEditorState({
        open: false,
        loading: false,
        saving: false,
        path: '',
        content: '',
      });
      void query.refetch();
    } finally {
      setEditorState((prev) => ({ ...prev, saving: false }));
    }
  }

  async function handleMkdir() {
    const values = await mkdirForm.validateFields();
    setSubmitting(true);
    try {
      const target = joinContainerPath(currentPath, values.name);
      await mkdirContainerPath(containerId, target);
      message.success(translate('ui.synchronising_folder_4'));
      setMkdirOpen(false);
      mkdirForm.resetFields();
      void query.refetch();
    } finally {
      setSubmitting(false);
    }
  }

  async function handleCreateFile() {
    const values = await createFileForm.validateFields();
    setSubmitting(true);
    try {
      const target = joinContainerPath(currentPath, values.name);
      await createContainerFile(containerId, target, values.content ?? '');
      message.success(translate('ui.file_created'));
      setCreateFileOpen(false);
      createFileForm.resetFields();
      void query.refetch();
    } finally {
      setSubmitting(false);
    }
  }

  async function handleRename() {
    if (!renameTarget) return;
    const values = await renameForm.validateFields();
    setSubmitting(true);
    try {
      const target = joinContainerPath(currentPath, values.newName);
      await renameContainerPath(containerId, renameTarget.path, target);
      message.success(translate('ui.rename_succeeded'));
      setRenameTarget(null);
      renameForm.resetFields();
      setSelectedPaths((prev) => prev.filter((p) => p !== renameTarget.path));
      void query.refetch();
    } finally {
      setSubmitting(false);
    }
  }

  async function handleChmod() {
    if (!chmodTarget) return;
    const values = await chmodForm.validateFields();
    setSubmitting(true);
    try {
      await chmodContainerPath(
        containerId,
        chmodTarget.path,
        values.mode.trim(),
      );
      message.success(translate('ui.permissions_updated'));
      setChmodTarget(null);
      chmodForm.resetFields();
      void query.refetch();
    } finally {
      setSubmitting(false);
    }
  }

  async function handleDelete(paths: string[]) {
    if (!paths.length) return;
    setSubmitting(true);
    try {
      await deleteContainerPaths(containerId, paths);
      await removeCachedRows<ContainerFileEntry>(
        client,
        ['docker-container-files', containerId],
        (row) => paths.includes(row.path),
        'entries',
      );
      message.success(
        paths.length > 1
          ? translate('ui.deleted_item', paths.length)
          : translate('ui.deleted_successfully'),
      );
      setSelectedPaths((prev) => prev.filter((p) => !paths.includes(p)));
    } finally {
      setSubmitting(false);
    }
  }

  async function handleUploadChange(files: FileList | null) {
    if (!files || !files.length) return;
    setUploading(true);
    try {
      for (const file of Array.from(files)) {
        await uploadContainerFile(containerId, currentPath, file);
      }
      message.success(
        files.length > 1
          ? translate('ui.uploaded_file', files.length)
          : translate('ui.uploaded', files[0].name),
      );
      void query.refetch();
    } finally {
      setUploading(false);
      if (uploadInputRef.current) {
        uploadInputRef.current.value = '';
      }
    }
  }

  const segments = currentPath.split('/').filter(Boolean);
  const breadcrumbItems = [
    {
      title: (
        <Button
          type="link"
          size="small"
          style={{ padding: 0 }}
          onClick={() => navigateTo('/')}
        >
          /
        </Button>
      ),
    },
    ...segments.map((seg, idx) => {
      const target = `/${segments.slice(0, idx + 1).join('/')}`;
      return {
        title: (
          <Button
            type="link"
            size="small"
            style={{ padding: 0 }}
            onClick={() => navigateTo(target)}
          >
            {seg}
          </Button>
        ),
      };
    }),
  ];

  return (
    <Modal
      open
      title={translate('ui.container_file_management', containerName)}
      width={1040}
      footer={null}
      onCancel={onClose}
      destroyOnHidden
    >
      <Space direction="vertical" size={12} style={{ width: '100%' }}>
        {/* 路径导航栏 */}
        <Flex gap={8} align="center" wrap>
          <Tooltip title={translate('ui.back_to_your_superiors')}>
            <Button
              icon={<ArrowUp size={15} />}
              disabled={currentPath === '/'}
              onClick={goParent}
            />
          </Tooltip>
          <Tooltip title={translate('ui.refresh_2')}>
            <Button
              icon={<RotateCw size={15} />}
              loading={query.isFetching}
              onClick={() => void query.refetch()}
            />
          </Tooltip>
          {editingPath ? (
            <Space.Compact style={{ flex: 1, minWidth: 220 }}>
              <Input
                autoFocus
                value={pathInput}
                onChange={(e) => setPathInput(e.target.value)}
                onPressEnter={() => navigateTo(pathInput)}
                onBlur={() => setEditingPath(false)}
                placeholder={translate(
                  'ui.enter_the_path_inside_the_container_e_g',
                )}
              />
              <Button
                type="primary"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => navigateTo(pathInput)}
              >
                {translate('ui.go')}
              </Button>
            </Space.Compact>
          ) : (
            <Flex
              align="center"
              justify="space-between"
              style={{
                flex: 1,
                minWidth: 220,
                minHeight: 32,
                padding: '2px 10px',
                border: '1px solid var(--ant-color-border, #d9d9d9)',
                borderRadius: 6,
                cursor: 'text',
              }}
              onClick={(e) => {
                if ((e.target as HTMLElement).closest('button')) return;
                setPathInput(currentPath);
                setEditingPath(true);
              }}
            >
              <Breadcrumb items={breadcrumbItems} />
              <Tooltip title={translate('ui.edit_path')}>
                <Button
                  type="text"
                  size="small"
                  icon={<Pencil size={13} />}
                  onClick={() => {
                    setPathInput(currentPath);
                    setEditingPath(true);
                  }}
                />
              </Tooltip>
            </Flex>
          )}
          <Input
            allowClear
            prefix={<Search size={14} />}
            value={keyword}
            onChange={(e) => {
              setKeyword(e.target.value);
              setPage(1);
            }}
            placeholder={translate('ui.search_current_directory')}
            style={{ width: 200 }}
          />
        </Flex>

        {/* 操作工具栏 */}
        <Flex justify="space-between" align="center" wrap gap={8}>
          <Space wrap size={8}>
            <Button
              icon={<FolderPlus size={15} />}
              onClick={() => {
                mkdirForm.resetFields();
                setMkdirOpen(true);
              }}
            >
              {translate('ui.new_folder')}
            </Button>
            <Button
              icon={<FilePlus size={15} />}
              onClick={() => {
                createFileForm.resetFields();
                setCreateFileOpen(true);
              }}
            >
              {translate('ui.new_file')}
            </Button>
            <Button
              icon={<Upload size={15} />}
              loading={uploading}
              onClick={() => uploadInputRef.current?.click()}
            >
              {translate('ui.upload_file')}
            </Button>
            <input
              ref={uploadInputRef}
              type="file"
              multiple
              style={{ display: 'none' }}
              onChange={(e) => void handleUploadChange(e.target.files)}
            />
            {selectedPaths.length > 0 && (
              <Popconfirm
                title={translate(
                  'ui.confirm_to_delete_the_selected_what',
                  selectedPaths.length,
                )}
                description={translate(
                  'ui.this_is_not_recoverable_after_deletion_please_proceed',
                )}
                okText={translate('ui.confirm_delete')}
                cancelText={translate('ui.cancel_2')}
                okButtonProps={{ danger: true, loading: submitting }}
                onConfirm={() => void handleDelete(selectedPaths)}
              >
                <Button danger icon={<Trash2 size={15} />}>
                  {translate('ui.batch_delete_2')}
                  {selectedPaths.length})
                </Button>
              </Popconfirm>
            )}
          </Space>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {translate('ui.total')}
            {query.data?.total ?? 0}
            {translate('ui.item')}
          </Typography.Text>
        </Flex>

        {query.error && (
          <Alert type="error" showIcon message={query.error.message} />
        )}

        <Table<ContainerFileEntry>
          size="small"
          rowKey="path"
          loading={query.isLoading}
          dataSource={query.data?.entries}
          rowSelection={{
            selectedRowKeys: selectedPaths,
            preserveSelectedRowKeys: true,
            onChange: (keys) => setSelectedPaths(keys.map(String)),
          }}
          pagination={{
            current: page,
            pageSize: 50,
            total: query.data?.total,
            hideOnSinglePage: true,
            onChange: setPage,
          }}
          scroll={{ y: 440, x: 760 }}
          locale={{
            emptyText: (
              <Empty
                description={
                  keyword
                    ? translate('ui.no_matching_files_or_directories_found')
                    : translate('ui.current_directory_is_empty')
                }
              />
            ),
          }}
          columns={[
            {
              title: translate('ui.name'),
              dataIndex: 'name',
              ellipsis: true,
              render: (_, entry) => (
                <Space size={6}>
                  {entry.isDir ? (
                    <Folder size={15} />
                  ) : entry.isSymlink ? (
                    <Link2 size={15} />
                  ) : (
                    <File size={15} />
                  )}
                  {entry.isDir ? (
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0 }}
                      onClick={() => navigateTo(entry.path)}
                    >
                      {entry.name}
                    </Button>
                  ) : (
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0, color: 'inherit' }}
                      onClick={() => void openEditor(entry)}
                    >
                      {entry.name}
                    </Button>
                  )}
                  {entry.isSymlink && entry.linkTarget && (
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      → {entry.linkTarget}
                    </Typography.Text>
                  )}
                </Space>
              ),
            },
            {
              title: translate('ui.permissions_2'),
              dataIndex: 'mode',
              width: 130,
              render: (_, entry) => (
                <Tooltip
                  title={translate(
                    'ui.click_to_change_permissions',
                    entry.permissions,
                    entry.owner,
                    entry.group,
                  )}
                >
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={() => {
                      setChmodTarget(entry);
                      chmodForm.setFieldsValue({
                        mode: entry.mode || '0644',
                      });
                    }}
                  >
                    <Typography.Text code style={{ fontSize: 12 }}>
                      {entry.mode || entry.permissions}
                    </Typography.Text>
                  </Button>
                </Tooltip>
              ),
            },
            {
              title: translate('ui.size'),
              dataIndex: 'size',
              width: 96,
              render: (size: number, entry) =>
                entry.isDir ? (
                  <Tag>{translate('ui.contents_2')}</Tag>
                ) : (
                  formatSize(size)
                ),
            },
            {
              title: translate('ui.modified'),
              dataIndex: 'modTime',
              width: 160,
              ellipsis: true,
            },
            {
              title: translate('ui.actions_2'),
              key: 'action',
              width: 240,
              render: (_, entry) => (
                <Space size={8} wrap={false}>
                  {!entry.isDir && (
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0 }}
                      icon={<FilePenLine size={13} />}
                      onClick={() => void openEditor(entry)}
                    >
                      {translate('ui.edit_3')}
                    </Button>
                  )}
                  {!entry.isDir && (
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0 }}
                      icon={<Download size={13} />}
                      href={containerFileDownloadUrl(containerId, entry.path)}
                      target="_blank"
                      rel="noreferrer"
                    >
                      {translate('ui.download_3')}
                    </Button>
                  )}
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    icon={<Pencil size={13} />}
                    onClick={() => {
                      setRenameTarget(entry);
                      renameForm.setFieldsValue({ newName: entry.name });
                    }}
                  >
                    {translate('ui.rename')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    icon={<KeyRound size={13} />}
                    onClick={() => {
                      setChmodTarget(entry);
                      chmodForm.setFieldsValue({
                        mode: entry.mode || '0644',
                      });
                    }}
                  >
                    {translate('ui.permissions_2')}
                  </Button>
                  <Popconfirm
                    title={translate(
                      'ui.confirm_delete_is_that_it',
                      entry.name,
                    )}
                    okText={translate('ui.delete_3')}
                    cancelText={translate('ui.cancel_2')}
                    okButtonProps={{ danger: true }}
                    onConfirm={() => void handleDelete([entry.path])}
                  >
                    <Button
                      type="link"
                      size="small"
                      danger
                      style={{ padding: 0 }}
                    >
                      {translate('ui.delete_3')}
                    </Button>
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Space>

      {/* 新建文件夹 */}
      <Modal
        open={mkdirOpen}
        title={translate('ui.new_folder')}
        okText={translate('ui.create')}
        cancelText={translate('ui.cancel_2')}
        confirmLoading={submitting}
        destroyOnHidden
        onCancel={() => setMkdirOpen(false)}
        onOk={() => void handleMkdir()}
      >
        <Form
          form={mkdirForm}
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
          style={{ marginTop: 16 }}
        >
          <Form.Item label={translate('ui.current_directory')}>
            <Typography.Text code>{currentPath}</Typography.Text>
          </Form.Item>
          <Form.Item
            label={translate('ui.folder_name')}
            name="name"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_a_folder_name'),
              },
              {
                validator: (_, val: string) =>
                  val && val.includes('..')
                    ? Promise.reject(
                        new Error(translate('ui.the_name_cannot_contain')),
                      )
                    : Promise.resolve(),
              },
            ]}
          >
            <Input
              autoFocus
              placeholder={translate('ui.e_g_configs_or_sub_dir')}
              onPressEnter={() => void handleMkdir()}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 新建文件 */}
      <Modal
        open={createFileOpen}
        title={translate('ui.new_file')}
        okText={translate('ui.create')}
        cancelText={translate('ui.cancel_2')}
        width={600}
        confirmLoading={submitting}
        destroyOnHidden
        onCancel={() => setCreateFileOpen(false)}
        onOk={() => void handleCreateFile()}
      >
        <Form
          form={createFileForm}
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
          style={{ marginTop: 16 }}
        >
          <Form.Item label={translate('ui.current_directory')}>
            <Typography.Text code>{currentPath}</Typography.Text>
          </Form.Item>
          <Form.Item
            label={translate('ui.file_name_2')}
            name="name"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_the_file_name'),
              },
            ]}
          >
            <Input
              autoFocus
              placeholder={translate('ui.for_example_app_conf')}
            />
          </Form.Item>
          <Form.Item label={translate('ui.initial_content')} name="content">
            <Input.TextArea
              rows={8}
              placeholder={translate(
                'ui.optional_leave_empty_create_empty_files',
              )}
              style={{ fontFamily: 'monospace' }}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 重命名 */}
      <Modal
        open={Boolean(renameTarget)}
        title={translate('ui.rename_move')}
        okText={translate('ui.ok_2')}
        cancelText={translate('ui.cancel_2')}
        confirmLoading={submitting}
        destroyOnHidden
        onCancel={() => setRenameTarget(null)}
        onOk={() => void handleRename()}
      >
        <Form
          form={renameForm}
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
          style={{ marginTop: 16 }}
        >
          <Form.Item label={translate('ui.original_path')}>
            <Typography.Text code>{renameTarget?.path}</Typography.Text>
          </Form.Item>
          <Form.Item
            label={translate('ui.new_name')}
            name="newName"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_a_new_name_or_full_target'),
              },
            ]}
          >
            <Input
              autoFocus
              placeholder={translate('ui.enter_a_new_name_or_a_full_path')}
              onPressEnter={() => void handleRename()}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 修改权限 */}
      <Modal
        open={Boolean(chmodTarget)}
        title={translate('ui.modify_permissions_chmod')}
        okText={translate('ui.save_2')}
        cancelText={translate('ui.cancel_2')}
        confirmLoading={submitting}
        destroyOnHidden
        onCancel={() => setChmodTarget(null)}
        onOk={() => void handleChmod()}
      >
        <Form
          form={chmodForm}
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
          style={{ marginTop: 16 }}
        >
          <Form.Item label={translate('ui.destination_path')}>
            <Typography.Text code>{chmodTarget?.path}</Typography.Text>
          </Form.Item>
          <Form.Item
            label={translate('ui.permission_mode')}
            name="mode"
            rules={[
              {
                required: true,
                message: translate('ui.please_enter_octal_permissions'),
              },
              {
                pattern: /^[0-7]{3,4}$/,
                message: translate('ui.please_enter_3_4_bit_octal_numbers_e'),
              },
            ]}
            extra={translate(
              'ui.common_0644_general_documents_0755_catalogue_enabled_0600',
            )}
          >
            <Input
              autoFocus
              placeholder={translate('ui.for_example_0644_or_0755')}
              onPressEnter={() => void handleChmod()}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 在线代码/文本编辑器 */}
      <Modal
        open={editorState.open}
        title={translate('ui.online_editor', editorState.path)}
        width={820}
        okText={translate('ui.save_2')}
        cancelText={translate('ui.close_2')}
        okButtonProps={{
          disabled: editorState.loading || Boolean(editorState.error),
        }}
        confirmLoading={editorState.saving}
        destroyOnHidden
        onCancel={() => {
          if (!editorState.saving) {
            setEditorState({
              open: false,
              loading: false,
              saving: false,
              path: '',
              content: '',
            });
          }
        }}
        onOk={() => void handleSaveEditor()}
      >
        {editorState.loading ? (
          <Flex justify="center" style={{ padding: 48 }}>
            <Spin tip={translate('ui.reading_file')} />
          </Flex>
        ) : editorState.error ? (
          <Alert
            type="error"
            showIcon
            message={editorState.error}
            style={{ marginTop: 12 }}
          />
        ) : (
          <Form
            layout="horizontal"
            labelCol={{ span: 4 }}
            wrapperCol={{ span: 20 }}
            colon={false}
            style={{ marginTop: 16 }}
          >
            <Form.Item label={translate('ui.file_path')}>
              <Typography.Text code>{editorState.path}</Typography.Text>
            </Form.Item>
            <Form.Item
              label={translate('ui.document_contents')}
              style={{ marginBottom: 0 }}
            >
              <Input.TextArea
                rows={18}
                value={editorState.content}
                onChange={(e) =>
                  setEditorState((prev) => ({
                    ...prev,
                    content: e.target.value,
                  }))
                }
                spellCheck={false}
                style={{ fontFamily: 'monospace', fontSize: 13 }}
              />
            </Form.Item>
          </Form>
        )}
      </Modal>
    </Modal>
  );
}
