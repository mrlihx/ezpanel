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
        error: err instanceof Error ? err.message : '读取文件内容失败',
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
      message.success('文件已保存');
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
      message.success('文件夹已创建');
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
      message.success('文件已创建');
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
      message.success('重命名成功');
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
      message.success('权限已更新');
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
        paths.length > 1 ? `已删除 ${paths.length} 项` : '删除成功',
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
          ? `已上传 ${files.length} 个文件`
          : `已上传 ${files[0].name}`,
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
      title={`容器文件管理 · ${containerName}`}
      width={1040}
      footer={null}
      onCancel={onClose}
      destroyOnHidden
    >
      <Space direction="vertical" size={12} style={{ width: '100%' }}>
        {/* 路径导航栏 */}
        <Flex gap={8} align="center" wrap>
          <Tooltip title="返回上级">
            <Button
              icon={<ArrowUp size={15} />}
              disabled={currentPath === '/'}
              onClick={goParent}
            />
          </Tooltip>
          <Tooltip title="刷新">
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
                placeholder="输入容器内路径，例如 /etc"
              />
              <Button
                type="primary"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => navigateTo(pathInput)}
              >
                前往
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
              <Tooltip title="编辑路径">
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
            placeholder="搜索当前目录"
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
              新建文件夹
            </Button>
            <Button
              icon={<FilePlus size={15} />}
              onClick={() => {
                createFileForm.resetFields();
                setCreateFileOpen(true);
              }}
            >
              新建文件
            </Button>
            <Button
              icon={<Upload size={15} />}
              loading={uploading}
              onClick={() => uploadInputRef.current?.click()}
            >
              上传文件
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
                title={`确认删除选中的 ${selectedPaths.length} 项吗？`}
                description="删除后不可恢复，请谨慎操作。"
                okText="确认删除"
                cancelText="取消"
                okButtonProps={{ danger: true, loading: submitting }}
                onConfirm={() => void handleDelete(selectedPaths)}
              >
                <Button danger icon={<Trash2 size={15} />}>
                  批量删除 ({selectedPaths.length})
                </Button>
              </Popconfirm>
            )}
          </Space>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            共 {query.data?.total ?? 0} 项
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
                  keyword ? '未找到匹配的文件或目录' : '当前目录为空'
                }
              />
            ),
          }}
          columns={[
            {
              title: '名称',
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
              title: '权限',
              dataIndex: 'mode',
              width: 130,
              render: (_, entry) => (
                <Tooltip
                  title={`${entry.permissions} (${entry.owner}:${entry.group})，点击修改权限`}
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
              title: '大小',
              dataIndex: 'size',
              width: 96,
              render: (size: number, entry) =>
                entry.isDir ? <Tag>目录</Tag> : formatSize(size),
            },
            {
              title: '修改时间',
              dataIndex: 'modTime',
              width: 160,
              ellipsis: true,
            },
            {
              title: '操作',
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
                      编辑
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
                      下载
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
                    重命名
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
                    权限
                  </Button>
                  <Popconfirm
                    title={`确认删除「${entry.name}」吗？`}
                    okText="删除"
                    cancelText="取消"
                    okButtonProps={{ danger: true }}
                    onConfirm={() => void handleDelete([entry.path])}
                  >
                    <Button
                      type="link"
                      size="small"
                      danger
                      style={{ padding: 0 }}
                    >
                      删除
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
        title="新建文件夹"
        okText="创建"
        cancelText="取消"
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
          <Form.Item label="当前目录">
            <Typography.Text code>{currentPath}</Typography.Text>
          </Form.Item>
          <Form.Item
            label="文件夹名"
            name="name"
            rules={[
              { required: true, message: '请输入文件夹名称' },
              {
                validator: (_, val: string) =>
                  val && val.includes('..')
                    ? Promise.reject(new Error('名称不能包含 ..'))
                    : Promise.resolve(),
              },
            ]}
          >
            <Input
              autoFocus
              placeholder="例如 configs 或 sub/dir"
              onPressEnter={() => void handleMkdir()}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 新建文件 */}
      <Modal
        open={createFileOpen}
        title="新建文件"
        okText="创建"
        cancelText="取消"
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
          <Form.Item label="当前目录">
            <Typography.Text code>{currentPath}</Typography.Text>
          </Form.Item>
          <Form.Item
            label="文件名称"
            name="name"
            rules={[{ required: true, message: '请输入文件名称' }]}
          >
            <Input autoFocus placeholder="例如 app.conf" />
          </Form.Item>
          <Form.Item label="初始内容" name="content">
            <Input.TextArea
              rows={8}
              placeholder="可选，留空则创建空文件"
              style={{ fontFamily: 'monospace' }}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 重命名 */}
      <Modal
        open={Boolean(renameTarget)}
        title="重命名 / 移动"
        okText="确定"
        cancelText="取消"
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
          <Form.Item label="原路径">
            <Typography.Text code>{renameTarget?.path}</Typography.Text>
          </Form.Item>
          <Form.Item
            label="新名称"
            name="newName"
            rules={[{ required: true, message: '请输入新名称或完整目标路径' }]}
          >
            <Input
              autoFocus
              placeholder="输入新名称（或以 / 开头的完整路径）"
              onPressEnter={() => void handleRename()}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 修改权限 */}
      <Modal
        open={Boolean(chmodTarget)}
        title="修改权限 (chmod)"
        okText="保存"
        cancelText="取消"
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
          <Form.Item label="目标路径">
            <Typography.Text code>{chmodTarget?.path}</Typography.Text>
          </Form.Item>
          <Form.Item
            label="权限模式"
            name="mode"
            rules={[
              { required: true, message: '请输入八进制权限' },
              {
                pattern: /^[0-7]{3,4}$/,
                message: '请输入 3-4 位八进制数字（如 644 或 0755）',
              },
            ]}
            extra="常用：0644（普通文件）、0755（目录/可执行）、0600（仅所有者）"
          >
            <Input
              autoFocus
              placeholder="例如 0644 或 0755"
              onPressEnter={() => void handleChmod()}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* 在线代码/文本编辑器 */}
      <Modal
        open={editorState.open}
        title={`在线编辑 · ${editorState.path}`}
        width={820}
        okText="保存"
        cancelText="关闭"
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
            <Spin tip="正在读取文件内容..." />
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
            <Form.Item label="文件路径">
              <Typography.Text code>{editorState.path}</Typography.Text>
            </Form.Item>
            <Form.Item label="文件内容" style={{ marginBottom: 0 }}>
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
