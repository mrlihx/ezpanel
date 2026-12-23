import { bi } from '../../i18n';
import { useCallback, useMemo, useRef, useState } from 'react';
import {
  Alert,
  App as AntdApp,
  Button,
  Card,
  Dropdown,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Radio,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import {
  ArrowLeft,
  Bookmark,
  ChevronRight,
  File as FileIcon,
  Folder,
  FolderPlus,
  RefreshCw,
  Search,
  Send,
  Upload,
} from 'lucide-react';
import {
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query';
import { request } from '../../api/client';
import type { Batch, FileEntry } from '../../api/file';
import type { Task } from '../../api/task';
import { submitNodeFileTransfer } from '../../api/node';
import {
  LOCAL_NODE_ID,
  useNodeStore,
  type ManagedNode,
} from '../../stores/node';
import TaskDrawer from '../../components/TaskDrawer';
import { SPACING } from '../../styles/tokens';
import DirectoryPicker from '../file/DirectoryPicker';
import FilePicker from '../file/FilePicker';

const STORAGE_KEY = 'ezpanel.nodeTransfer.panes.v1';
const DEFAULT_PANE_PATH = '/www';

const QUICK_DIRS = [
  { label: '/ (根目录)', path: '/' },
  { label: '/www/wwwroot', path: '/www/wwwroot' },
  { label: '/opt/ezpanel', path: '/opt/ezpanel' },
  { label: '/root', path: '/root' },
  { label: '/tmp', path: '/tmp' },
];

type PersistedPaneState = {
  leftNodeId?: string;
  leftPath?: string;
  rightNodeId?: string;
  rightPath?: string;
};

function readPersistedState(): PersistedPaneState {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as PersistedPaneState;
    return parsed && typeof parsed === 'object' ? parsed : {};
  } catch {
    return {};
  }
}

function writePersistedState(next: PersistedPaneState) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  } catch {
    // ignore storage quota / privacy mode errors
  }
}

function transferUpgradeHint(node: ManagedNode) {
  return !node.isLocal &&
    node.id !== LOCAL_NODE_ID &&
    node.summary &&
    !node.summary.capabilities?.includes('node-file-transfer-v2')
    ? bi(
        ' [接收或发送目录前需升级]',
        ' [Upgrade to receive files or send folders]',
      )
    : '';
}

function nodeDisplayLabel(node: ManagedNode) {
  return node.isLocal || node.id === LOCAL_NODE_ID
    ? bi('本机节点', 'Local Node')
    : node.name;
}

function formatBytes(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined || Number.isNaN(bytes)) return '-';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let v = bytes / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(v >= 100 ? 0 : v >= 10 ? 1 : 2)} ${units[i]}`;
}

function parentPath(p: string): string {
  const clean = p.replace(/\/+$/, '');
  if (!clean || clean === '/') return '/';
  const idx = clean.lastIndexOf('/');
  return idx <= 0 ? '/' : clean.slice(0, idx);
}

function splitBreadcrumb(p: string): { name: string; path: string }[] {
  const clean = p.replace(/\/+$/, '');
  if (!clean || clean === '/') return [];
  const parts = clean.split('/').filter(Boolean);
  const res: { name: string; path: string }[] = [];
  let acc = '';
  for (const part of parts) {
    acc += `/${part}`;
    res.push({ name: part, path: acc });
  }
  return res;
}

async function waitNodeTask(nodeId: string, taskId: string): Promise<Task> {
  for (let i = 0; i < 600; i++) {
    const task = await request<Task>(
      `/api/tasks/${encodeURIComponent(taskId)}`,
      {
        headers: { 'X-Panel-Node': nodeId },
        silentError: true,
      },
    );
    if (task.status !== 'running') return task;
    await new Promise((r) => setTimeout(r, 400));
  }
  throw new Error(bi('任务等待超时', 'Task timed out'));
}

interface TransferPaneProps {
  side: 'left' | 'right';
  nodeId: string;
  onNodeChange: (nextId: string) => void;
  path: string;
  onPathChange: (nextPath: string) => void;
  otherNodeId: string;
  otherPath: string;
  selectableNodes: ManagedNode[];
  refreshToken: number;
  onRequestSend: (paths: string[], onSubmitted?: () => void) => void;
  sending: boolean;
}

function TransferPane({
  side,
  nodeId,
  onNodeChange,
  path,
  onPathChange,
  otherNodeId,
  otherPath,
  selectableNodes,
  refreshToken,
  onRequestSend,
  sending,
}: TransferPaneProps) {
  const { token } = theme.useToken();
  const { message } = AntdApp.useApp();
  const queryClient = useQueryClient();
  const uploadInputRef = useRef<HTMLInputElement | null>(null);
  const scrollWrapRef = useRef<HTMLDivElement | null>(null);

  const [searchInput, setSearchInput] = useState('');
  const [activeSearch, setActiveSearch] = useState('');
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [dirSizes, setDirSizes] = useState<Record<string, number>>({});
  const [calcLoading, setCalcLoading] = useState<Record<string, boolean>>({});
  const [editingPath, setEditingPath] = useState(false);
  const [pathDraft, setPathDraft] = useState(path);
  const [mkdirOpen, setMkdirOpen] = useState(false);
  const [mkdirName, setMkdirName] = useState('');
  const [mkdirSubmitting, setMkdirSubmitting] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [deletingPath, setDeletingPath] = useState<string | null>(null);

  const pageSize = 50;
  const sendLabel =
    side === 'left'
      ? bi('发送到右侧', 'Send to Right')
      : bi('发送到左侧', 'Send to Left');

  const queryKey = useMemo(
    () => [
      'node-transfer-pane',
      side,
      nodeId,
      path,
      activeSearch,
      refreshToken,
    ],
    [side, nodeId, path, activeSearch, refreshToken],
  );

  const listQuery = useInfiniteQuery({
    queryKey,
    enabled: Boolean(nodeId),
    initialPageParam: 1,
    queryFn: async ({ pageParam, signal }) => {
      const headers = { 'X-Panel-Node': nodeId };
      if (activeSearch) {
        const res = await request<{ list: FileEntry[]; truncated?: boolean }>(
          '/api/files/search',
          {
            params: { path, keyword: activeSearch },
            headers,
            signal,
            silentError: true,
          },
        );
        const list = res.list ?? [];
        return { list, total: list.length, page: 1, isSearch: true };
      }
      const res = await request<{ list: FileEntry[]; total: number }>(
        '/api/files/list',
        {
          params: {
            path,
            page: pageParam,
            page_size: pageSize,
            sort: 'name',
            order: 'asc',
          },
          headers,
          signal,
          silentError: true,
        },
      );
      return {
        list: res.list ?? [],
        total: res.total ?? 0,
        page: pageParam,
        isSearch: false,
      };
    },
    getNextPageParam: (lastPage, allPages) => {
      if (lastPage.isSearch) return undefined;
      const loaded = allPages.reduce((sum, p) => sum + p.list.length, 0);
      if (loaded < lastPage.total && lastPage.list.length > 0) {
        return lastPage.page + 1;
      }
      return undefined;
    },
  });

  const entries = useMemo(() => {
    const pages = listQuery.data?.pages ?? [];
    const seen = new Set<string>();
    const out: FileEntry[] = [];
    for (const p of pages) {
      for (const item of p.list) {
        if (!seen.has(item.path)) {
          seen.add(item.path);
          out.push(item);
        }
      }
    }
    return out;
  }, [listQuery.data?.pages]);

  const total = listQuery.data?.pages?.[0]?.total ?? 0;

  const navigateTo = useCallback(
    (next: string) => {
      const normalized = next.trim() || '/';
      onPathChange(normalized.startsWith('/') ? normalized : `/${normalized}`);
      setActiveSearch('');
      setSearchInput('');
      setSelectedPaths([]);
      setEditingPath(false);
      if (scrollWrapRef.current) scrollWrapRef.current.scrollTop = 0;
    },
    [onPathChange],
  );

  const handleRefresh = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey });
  }, [queryClient, queryKey]);

  const handleTableScroll = (e: React.UIEvent<HTMLDivElement>) => {
    const el = e.currentTarget;
    if (
      el.scrollHeight - el.scrollTop - el.clientHeight < 120 &&
      listQuery.hasNextPage &&
      !listQuery.isFetchingNextPage
    ) {
      void listQuery.fetchNextPage();
    }
  };

  const handleCalcSize = async (targetPath: string) => {
    if (!nodeId) return;
    setCalcLoading((prev) => ({ ...prev, [targetPath]: true }));
    try {
      const { taskId } = await request<{ taskId: string }>('/api/files/size', {
        method: 'POST',
        params: { path: targetPath },
        headers: { 'X-Panel-Node': nodeId },
        silentError: true,
      });
      const task = await waitNodeTask(nodeId, taskId);
      if (
        task.status === 'success' &&
        task.result &&
        typeof task.result === 'object' &&
        'size' in task.result &&
        typeof (task.result as { size: unknown }).size === 'number'
      ) {
        setDirSizes((prev) => ({
          ...prev,
          [targetPath]: (task.result as { size: number }).size,
        }));
      } else {
        message.error(task.errorMsg || bi('计算失败', 'Calculation failed'));
      }
    } catch (e) {
      message.error(
        e instanceof Error ? e.message : bi('计算失败', 'Calculation failed'),
      );
    } finally {
      setCalcLoading((prev) => ({ ...prev, [targetPath]: false }));
    }
  };

  const handleDelete = async (targetPath: string) => {
    if (!nodeId) return;
    setDeletingPath(targetPath);
    try {
      const { taskId } = await request<{ taskId: string }>(
        '/api/files/delete',
        {
          method: 'POST',
          data: { paths: [targetPath], permanent: false },
          headers: { 'X-Panel-Node': nodeId },
        },
      );
      const task = await waitNodeTask(nodeId, taskId);
      if (task.status === 'success') {
        message.success(bi('已删除', 'Deleted'));
        setSelectedPaths((prev) => prev.filter((p) => p !== targetPath));
        handleRefresh();
      } else {
        message.error(task.errorMsg || bi('删除失败', 'Delete failed'));
      }
    } catch (e) {
      message.error(
        e instanceof Error ? e.message : bi('删除失败', 'Delete failed'),
      );
    } finally {
      setDeletingPath(null);
    }
  };

  const handleMkdir = async () => {
    const name = mkdirName.trim();
    if (!name || !nodeId) return;
    setMkdirSubmitting(true);
    try {
      const fullPath = `${path === '/' ? '' : path}/${name}`;
      await request('/api/files/create', {
        method: 'POST',
        data: { path: fullPath, type: 'dir' },
        headers: { 'X-Panel-Node': nodeId },
      });
      message.success(bi('文件夹已创建', 'Folder created'));
      setMkdirOpen(false);
      setMkdirName('');
      handleRefresh();
    } catch {
      // 错误提示由请求层统一处理
    } finally {
      setMkdirSubmitting(false);
    }
  };

  const handleUploadFiles = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0 || !nodeId) return;
    setUploading(true);
    try {
      const data = new FormData();
      data.append('dir', path);
      data.append('overwrite', 'true');
      for (const file of Array.from(fileList)) {
        data.append('files[]', file, file.name);
      }
      const batch = await request<Batch>('/api/files/upload', {
        method: 'POST',
        data,
        headers: { 'X-Panel-Node': nodeId },
      });
      if (batch.failedCount > 0) {
        message.warning(
          bi(
            `上传完成：成功 ${batch.successCount}，失败 ${batch.failedCount}`,
            `Uploaded: ${batch.successCount} succeeded, ${batch.failedCount} failed`,
          ),
        );
      } else {
        message.success(
          bi(
            `已上传 ${batch.successCount} 个文件`,
            `Uploaded ${batch.successCount} file(s)`,
          ),
        );
      }
      handleRefresh();
    } catch {
      // 错误提示由请求层统一处理
    } finally {
      setUploading(false);
      if (uploadInputRef.current) uploadInputRef.current.value = '';
    }
  };

  const canSend =
    Boolean(nodeId) &&
    Boolean(otherNodeId) &&
    !(nodeId === otherNodeId && path === otherPath);

  const sendDisabledTip = !otherNodeId
    ? bi('请先在另一侧选择目标节点', 'Select a target node on the other side')
    : nodeId === otherNodeId && path === otherPath
      ? bi('两侧节点与目录相同', 'Both sides point to the same node and path')
      : '';

  const nodeOptions = useMemo(
    () =>
      selectableNodes.map((n) => {
        const offline =
          !n.isLocal && n.id !== LOCAL_NODE_ID && n.lastStatus !== 'online';
        return {
          value: n.id,
          disabled: offline,
          label: `${nodeDisplayLabel(n)}${transferUpgradeHint(n)}${offline ? bi(' [离线]', ' [Offline]') : ''}`,
        };
      }),
    [selectableNodes],
  );

  const breadcrumbs = useMemo(() => splitBreadcrumb(path), [path]);

  const columns: ColumnsType<FileEntry> = [
    {
      title: bi('文件名称', 'Name'),
      dataIndex: 'name',
      key: 'name',
      ellipsis: true,
      render: (_: string, row: FileEntry) => {
        const isDirectory = row.isDir || Boolean(row.linkIsDir);
        const displayName =
          row.isLink && row.linkTarget
            ? `${row.name} -> ${row.linkTarget}`
            : row.name;
        return (
          <Flex
            align="center"
            gap={8}
            style={{
              cursor: isDirectory ? 'pointer' : 'default',
              minWidth: 0,
            }}
            onClick={() => {
              if (isDirectory) navigateTo(row.path);
            }}
          >
            {isDirectory ? (
              <Folder
                size={16}
                style={{
                  color: '#f5b82e',
                  fill: '#f5b82e',
                  flexShrink: 0,
                }}
              />
            ) : (
              <FileIcon
                size={15}
                style={{
                  color: token.colorTextSecondary,
                  flexShrink: 0,
                }}
              />
            )}
            <Typography.Text
              ellipsis={{ tooltip: displayName }}
              style={{
                color: isDirectory ? token.colorText : token.colorTextSecondary,
              }}
            >
              {displayName}
            </Typography.Text>
          </Flex>
        );
      },
    },
    {
      title: bi('文件大小', 'Size'),
      dataIndex: 'size',
      key: 'size',
      width: 96,
      render: (size: number | null, row: FileEntry) => {
        if (row.isDir || row.linkIsDir) {
          if (dirSizes[row.path] !== undefined) {
            return (
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {formatBytes(dirSizes[row.path])}
              </Typography.Text>
            );
          }
          return (
            <Button
              type="link"
              size="small"
              loading={Boolean(calcLoading[row.path])}
              style={{ padding: 0, height: 'auto', fontSize: 12 }}
              onClick={(e) => {
                e.stopPropagation();
                void handleCalcSize(row.path);
              }}
            >
              {bi('计算', 'Calc')}
            </Button>
          );
        }
        return (
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {formatBytes(size)}
          </Typography.Text>
        );
      },
    },
    {
      title: bi('操作', 'Actions'),
      key: 'actions',
      width: 148,
      align: 'right',
      render: (_: unknown, row: FileEntry) => (
        <Space size={4} split={<span style={{ opacity: 0.3 }}>|</span>}>
          <Tooltip title={sendDisabledTip}>
            <Button
              type="link"
              size="small"
              disabled={!canSend || sending}
              style={{ padding: 0, height: 'auto', fontSize: 12 }}
              onClick={() => onRequestSend([row.path])}
            >
              {sendLabel}
            </Button>
          </Tooltip>
          <Popconfirm
            title={bi(`确认删除 ${row.name}？`, `Delete ${row.name}?`)}
            okButtonProps={{ danger: true }}
            onConfirm={() => void handleDelete(row.path)}
          >
            <Button
              type="link"
              danger
              size="small"
              loading={deletingPath === row.path}
              style={{ padding: 0, height: 'auto', fontSize: 12 }}
            >
              {bi('删除', 'Delete')}
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  return (
    <Card
      size="small"
      className="nodes-transfer__pane"
      styles={{
        body: {
          padding: 14,
          display: 'flex',
          flexDirection: 'column',
          gap: 10,
          height: '100%',
          minHeight: 0,
        },
      }}
    >
      {/* Row 1: Node selector + Path breadcrumb + Quick dir jump + Refresh */}
      <Flex align="center" gap={8} style={{ flexShrink: 0 }}>
        <Select
          value={nodeId || undefined}
          placeholder={bi('请选择节点', 'Select node')}
          options={nodeOptions}
          onChange={(val) => {
            onNodeChange(val);
            setActiveSearch('');
            setSearchInput('');
            setSelectedPaths([]);
            setDirSizes({});
            if (scrollWrapRef.current) scrollWrapRef.current.scrollTop = 0;
          }}
          style={{ width: 160, flexShrink: 0 }}
        />

        <div
          style={{
            flex: 1,
            minWidth: 0,
            display: 'flex',
            alignItems: 'center',
            gap: 2,
            height: 32,
            padding: '0 6px',
            borderRadius: 6,
            border: `1px solid ${token.colorBorder}`,
            background: token.colorBgContainer,
          }}
        >
          <Tooltip title={bi('返回上级目录', 'Parent directory')}>
            <Button
              type="text"
              size="small"
              icon={<ArrowLeft size={14} />}
              disabled={!nodeId || path === '/'}
              onClick={() => navigateTo(parentPath(path))}
              style={{ width: 24, height: 24, padding: 0, flexShrink: 0 }}
            />
          </Tooltip>

          {editingPath ? (
            <Input
              size="small"
              variant="borderless"
              autoFocus
              value={pathDraft}
              onChange={(e) => setPathDraft(e.target.value)}
              onPressEnter={() => navigateTo(pathDraft)}
              onBlur={() => setEditingPath(false)}
              style={{ flex: 1, minWidth: 0, padding: '0 4px' }}
            />
          ) : (
            <div
              style={{
                flex: 1,
                minWidth: 0,
                display: 'flex',
                alignItems: 'center',
                gap: 2,
                overflowX: 'auto',
                whiteSpace: 'nowrap',
                cursor: nodeId ? 'text' : 'default',
                fontSize: 13,
              }}
              onClick={(e) => {
                if (e.target === e.currentTarget && nodeId) {
                  setPathDraft(path);
                  setEditingPath(true);
                }
              }}
            >
              <Button
                type="text"
                size="small"
                disabled={!nodeId}
                onClick={() => navigateTo('/')}
                style={{ padding: '0 4px', height: 22, fontSize: 12 }}
              >
                {bi('根目录', 'Root')}
              </Button>
              {breadcrumbs.map((seg) => (
                <Flex key={seg.path} align="center" gap={2}>
                  <ChevronRight
                    size={12}
                    style={{ color: token.colorTextQuaternary, flexShrink: 0 }}
                  />
                  <Button
                    type="text"
                    size="small"
                    disabled={!nodeId}
                    onClick={() => navigateTo(seg.path)}
                    style={{ padding: '0 4px', height: 22, fontSize: 12 }}
                  >
                    {seg.name}
                  </Button>
                </Flex>
              ))}
            </div>
          )}

          <Dropdown
            disabled={!nodeId}
            trigger={['click']}
            menu={{
              items: QUICK_DIRS.map((d) => ({
                key: d.path,
                label: d.label,
                onClick: () => navigateTo(d.path),
              })),
            }}
          >
            <Tooltip title={bi('常用目录快捷跳转', 'Quick jump')}>
              <Button
                type="text"
                size="small"
                icon={<Bookmark size={13} />}
                disabled={!nodeId}
                style={{ width: 24, height: 24, padding: 0, flexShrink: 0 }}
              />
            </Tooltip>
          </Dropdown>

          <Tooltip title={bi('刷新', 'Refresh')}>
            <Button
              type="text"
              size="small"
              icon={<RefreshCw size={13} />}
              disabled={!nodeId}
              loading={listQuery.isFetching && !listQuery.isFetchingNextPage}
              onClick={handleRefresh}
              style={{ width: 24, height: 24, padding: 0, flexShrink: 0 }}
            />
          </Tooltip>
        </div>
      </Flex>

      {/* Row 2: Upload + New Folder + Search */}
      <Flex
        align="center"
        justify="space-between"
        gap={8}
        wrap="wrap"
        style={{ flexShrink: 0 }}
      >
        <Space size={8}>
          <input
            ref={uploadInputRef}
            type="file"
            multiple
            style={{ display: 'none' }}
            onChange={(e) => void handleUploadFiles(e.target.files)}
          />
          <Button
            type="primary"
            icon={<Upload size={14} />}
            disabled={!nodeId}
            loading={uploading}
            onClick={() => uploadInputRef.current?.click()}
          >
            {bi('上传文件', 'Upload')}
          </Button>
          <Button
            icon={<FolderPlus size={14} />}
            disabled={!nodeId}
            onClick={() => {
              setMkdirName('');
              setMkdirOpen(true);
            }}
          >
            {bi('新建文件夹', 'New Folder')}
          </Button>
        </Space>

        <Input
          allowClear
          disabled={!nodeId}
          placeholder={bi('请输入文件名称', 'Search file name')}
          value={searchInput}
          onChange={(e) => {
            const val = e.target.value;
            setSearchInput(val);
            if (!val) {
              setActiveSearch('');
            }
          }}
          onPressEnter={() => {
            setActiveSearch(searchInput.trim());
          }}
          suffix={
            <Search
              size={14}
              style={{
                cursor: nodeId ? 'pointer' : 'not-allowed',
                color: token.colorTextTertiary,
              }}
              onClick={() => {
                if (!nodeId) return;
                setActiveSearch(searchInput.trim());
              }}
            />
          }
          style={{ width: 200 }}
        />
      </Flex>

      {/* Error banner if remote node query failed */}
      {listQuery.isError && (
        <Alert
          type="error"
          showIcon
          style={{ flexShrink: 0 }}
          message={
            listQuery.error instanceof Error
              ? listQuery.error.message
              : bi('加载目录失败', 'Failed to load directory')
          }
        />
      )}

      {/* Row 3: Dynamic viewport-height scrollable File Table with infinite scroll */}
      <div
        ref={scrollWrapRef}
        className="nodes-transfer__table-wrap"
        onScroll={handleTableScroll}
      >
        <Table<FileEntry>
          size="small"
          rowKey="path"
          sticky
          loading={listQuery.isLoading}
          dataSource={nodeId ? entries : []}
          columns={columns}
          pagination={false}
          locale={{
            emptyText: !nodeId
              ? bi('请先选择节点', 'Select a node first')
              : bi('暂无数据', 'No data'),
          }}
          rowSelection={
            nodeId
              ? {
                  selectedRowKeys: selectedPaths,
                  onChange: (keys) => setSelectedPaths(keys.map(String)),
                }
              : undefined
          }
        />
        {nodeId && listQuery.isFetchingNextPage && (
          <Flex justify="center" align="center" gap={8} style={{ padding: 10 }}>
            <Spin size="small" />
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {bi('正在加载更多...', 'Loading more...')}
            </Typography.Text>
          </Flex>
        )}
      </div>

      {/* Row 4: Batch send + Selection count + Loaded summary */}
      <Flex
        align="center"
        justify="space-between"
        gap={8}
        wrap="wrap"
        style={{
          flexShrink: 0,
          paddingTop: 8,
          borderTop: `1px solid ${token.colorBorderSecondary}`,
        }}
      >
        <Space size={10}>
          <Tooltip title={sendDisabledTip}>
            <Button
              type="primary"
              disabled={!canSend || selectedPaths.length === 0 || sending}
              onClick={() => {
                onRequestSend(selectedPaths, () => setSelectedPaths([]));
              }}
            >
              {sendLabel}
            </Button>
          </Tooltip>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {bi(
              `当前选中 ${selectedPaths.length} 个文件`,
              `${selectedPaths.length} selected`,
            )}
          </Typography.Text>
        </Space>

        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {nodeId
            ? listQuery.hasNextPage
              ? bi(
                  `已加载 ${entries.length} / ${total} 项 · 向下滚动自动加载`,
                  `Loaded ${entries.length} / ${total} · Scroll for more`,
                )
              : bi(`共 ${total} 项`, `${total} item(s)`)
            : ''}
        </Typography.Text>
      </Flex>

      <Modal
        open={mkdirOpen}
        title={bi('新建文件夹', 'New Folder')}
        onCancel={() => setMkdirOpen(false)}
        onOk={() => void handleMkdir()}
        confirmLoading={mkdirSubmitting}
        okButtonProps={{ disabled: !mkdirName.trim() }}
        width={420}
        destroyOnHidden
      >
        <Form
          layout="horizontal"
          labelCol={{ span: 6 }}
          wrapperCol={{ span: 18 }}
        >
          <Form.Item
            label={bi('文件夹名称', 'Folder Name')}
            style={{ marginBottom: 0, marginTop: 12 }}
            required
          >
            <Input
              autoFocus
              value={mkdirName}
              onChange={(e) => setMkdirName(e.target.value)}
              onPressEnter={() => void handleMkdir()}
              placeholder={bi('请输入文件夹名称', 'Enter folder name')}
            />
          </Form.Item>
        </Form>
      </Modal>
    </Card>
  );
}

type PendingTransferConfirm = {
  sourceNodeId: string;
  sourceNodeLabel: string;
  sourcePaths: string[];
  targetNodeId: string;
  targetNodeLabel: string;
  targetDir: string;
  destSide: 'left' | 'right';
  onSubmitted?: () => void;
};

export default function NodeFileTransferPanel() {
  const nodes = useNodeStore((s) => s.nodes);

  const selectableNodes = useMemo(() => {
    const hasLocal = nodes.some((n) => n.isLocal || n.id === LOCAL_NODE_ID);
    return hasLocal
      ? nodes
      : [
          {
            id: LOCAL_NODE_ID,
            name: bi('本机节点', 'Local Node'),
            isLocal: true,
            lastStatus: 'online' as const,
            groupId: '',
            envTag: 'local' as const,
            endpoint: '',
            tlsMode: 'system' as const,
            sortOrder: -1,
          },
          ...nodes,
        ];
  }, [nodes]);

  const firstRemoteId = useMemo(
    () =>
      selectableNodes.find(
        (n) =>
          !n.isLocal && n.id !== LOCAL_NODE_ID && n.lastStatus === 'online',
      )?.id ?? '',
    [selectableNodes],
  );

  const initialPersisted = useMemo(() => readPersistedState(), []);
  const validNodeOrFallback = (saved: string | undefined, fallback: string) => {
    if (!saved) return fallback;
    const found = selectableNodes.find((n) => n.id === saved);
    if (!found) return fallback;
    if (
      !found.isLocal &&
      found.id !== LOCAL_NODE_ID &&
      found.lastStatus !== 'online'
    ) {
      return fallback;
    }
    return saved;
  };

  const [leftNodeId, setLeftNodeId] = useState<string>(() =>
    validNodeOrFallback(initialPersisted.leftNodeId, LOCAL_NODE_ID),
  );
  const [leftPath, setLeftPath] = useState<string>(
    () => initialPersisted.leftPath || DEFAULT_PANE_PATH,
  );
  const [rightNodeId, setRightNodeId] = useState<string>(() =>
    validNodeOrFallback(initialPersisted.rightNodeId, firstRemoteId),
  );
  const [rightPath, setRightPath] = useState<string>(
    () => initialPersisted.rightPath || DEFAULT_PANE_PATH,
  );

  const [leftRefresh, setLeftRefresh] = useState(0);
  const [rightRefresh, setRightRefresh] = useState(0);
  const [taskId, setTaskId] = useState<string | null>(null);
  const [targetSide, setTargetSide] = useState<'left' | 'right'>('right');

  // 发送前确认弹窗状态
  const [pendingConfirm, setPendingConfirm] =
    useState<PendingTransferConfirm | null>(null);
  const [confirmPolicy, setConfirmPolicy] = useState<'overwrite' | 'skip'>(
    'overwrite',
  );
  const [confirmAutoExtract, setConfirmAutoExtract] = useState(true);

  const updateLeftNode = (next: string) => {
    setLeftNodeId(next);
    setLeftPath(DEFAULT_PANE_PATH);
    writePersistedState({
      leftNodeId: next,
      leftPath: DEFAULT_PANE_PATH,
      rightNodeId,
      rightPath,
    });
  };
  const updateLeftPath = (next: string) => {
    setLeftPath(next);
    writePersistedState({
      leftNodeId,
      leftPath: next,
      rightNodeId,
      rightPath,
    });
  };
  const updateRightNode = (next: string) => {
    setRightNodeId(next);
    setRightPath(DEFAULT_PANE_PATH);
    writePersistedState({
      leftNodeId,
      leftPath,
      rightNodeId: next,
      rightPath: DEFAULT_PANE_PATH,
    });
  };
  const updateRightPath = (next: string) => {
    setRightPath(next);
    writePersistedState({
      leftNodeId,
      leftPath,
      rightNodeId,
      rightPath: next,
    });
  };

  const resolveLabel = (id: string) => {
    const found = selectableNodes.find((n) => n.id === id);
    return found ? nodeDisplayLabel(found) : id;
  };

  const transferMutation = useMutation({
    mutationFn: (vars: {
      sourceNodeId: string;
      sourcePaths: string[];
      targetNodeId: string;
      targetDir: string;
      conflictPolicy: 'overwrite' | 'skip';
      autoExtract: boolean;
      destSide: 'left' | 'right';
      onSubmitted?: () => void;
    }) =>
      submitNodeFileTransfer({
        sourceNodeId: vars.sourceNodeId,
        sourcePaths: vars.sourcePaths,
        targetNodeIds: [vars.targetNodeId],
        targetDir: vars.targetDir,
        conflictPolicy: vars.conflictPolicy,
        autoExtract: vars.autoExtract,
      }),
    onSuccess: (res, vars) => {
      vars.onSubmitted?.();
      setPendingConfirm(null);
      setTargetSide(vars.destSide);
      setTaskId(res.taskId);
    },
  });

  const handleRequestSendFromLeft = (
    paths: string[],
    onSubmitted?: () => void,
  ) => {
    if (!leftNodeId || !rightNodeId || paths.length === 0) return;
    setConfirmPolicy('overwrite');
    setConfirmAutoExtract(true);
    setPendingConfirm({
      sourceNodeId: leftNodeId,
      sourceNodeLabel: resolveLabel(leftNodeId),
      sourcePaths: paths,
      targetNodeId: rightNodeId,
      targetNodeLabel: resolveLabel(rightNodeId),
      targetDir: rightPath,
      destSide: 'right',
      onSubmitted,
    });
  };

  const handleRequestSendFromRight = (
    paths: string[],
    onSubmitted?: () => void,
  ) => {
    if (!rightNodeId || !leftNodeId || paths.length === 0) return;
    setConfirmPolicy('overwrite');
    setConfirmAutoExtract(true);
    setPendingConfirm({
      sourceNodeId: rightNodeId,
      sourceNodeLabel: resolveLabel(rightNodeId),
      sourcePaths: paths,
      targetNodeId: leftNodeId,
      targetNodeLabel: resolveLabel(leftNodeId),
      targetDir: leftPath,
      destSide: 'left',
      onSubmitted,
    });
  };

  return (
    <>
      <div className="nodes-transfer__grid">
        <TransferPane
          side="left"
          nodeId={leftNodeId}
          onNodeChange={updateLeftNode}
          path={leftPath}
          onPathChange={updateLeftPath}
          otherNodeId={rightNodeId}
          otherPath={rightPath}
          selectableNodes={selectableNodes}
          refreshToken={leftRefresh}
          onRequestSend={handleRequestSendFromLeft}
          sending={transferMutation.isPending}
        />
        <TransferPane
          side="right"
          nodeId={rightNodeId}
          onNodeChange={updateRightNode}
          path={rightPath}
          onPathChange={updateRightPath}
          otherNodeId={leftNodeId}
          otherPath={leftPath}
          selectableNodes={selectableNodes}
          refreshToken={rightRefresh}
          onRequestSend={handleRequestSendFromRight}
          sending={transferMutation.isPending}
        />
      </div>

      {/* 发送前确认弹窗 */}
      <Modal
        open={Boolean(pendingConfirm)}
        centered
        title={bi('确认发送文件', 'Confirm File Transfer')}
        okText={bi('确认发送', 'Send Now')}
        confirmLoading={transferMutation.isPending}
        onCancel={() => setPendingConfirm(null)}
        onOk={() => {
          if (!pendingConfirm) return;
          transferMutation.mutate({
            sourceNodeId: pendingConfirm.sourceNodeId,
            sourcePaths: pendingConfirm.sourcePaths,
            targetNodeId: pendingConfirm.targetNodeId,
            targetDir: pendingConfirm.targetDir,
            conflictPolicy: confirmPolicy,
            autoExtract: confirmAutoExtract,
            destSide: pendingConfirm.destSide,
            onSubmitted: pendingConfirm.onSubmitted,
          });
        }}
        width={520}
        destroyOnHidden
      >
        {pendingConfirm && (
          <Form
            layout="horizontal"
            labelCol={{ flex: '110px' }}
            wrapperCol={{ flex: '1 1 0' }}
            colon={false}
            style={{ marginTop: 12 }}
          >
            <Form.Item label={bi('源节点', 'Source')}>
              <Typography.Text strong>
                {pendingConfirm.sourceNodeLabel}
              </Typography.Text>
            </Form.Item>
            <Form.Item
              label={bi(
                `待发送 (${pendingConfirm.sourcePaths.length})`,
                `Items (${pendingConfirm.sourcePaths.length})`,
              )}
            >
              <div
                style={{
                  maxHeight: 120,
                  overflowY: 'auto',
                  padding: '6px 10px',
                  borderRadius: 6,
                  background: 'rgba(128,128,136,0.08)',
                  fontSize: 12,
                  fontFamily: 'monospace',
                }}
              >
                {pendingConfirm.sourcePaths.map((p) => (
                  <div key={p} style={{ wordBreak: 'break-all' }}>
                    {p}
                  </div>
                ))}
              </div>
            </Form.Item>
            <Form.Item label={bi('目标位置', 'Destination')}>
              <Space size={6} wrap>
                <Tag color="blue" style={{ margin: 0 }}>
                  {pendingConfirm.targetNodeLabel}
                </Tag>
                <Typography.Text code>
                  {pendingConfirm.targetDir}
                </Typography.Text>
              </Space>
            </Form.Item>
            <Form.Item label={bi('同名文件处理', 'On Conflict')} required>
              <Radio.Group
                value={confirmPolicy}
                onChange={(e) => setConfirmPolicy(e.target.value)}
                options={[
                  {
                    label: bi('覆盖已有文件', 'Overwrite existing'),
                    value: 'overwrite',
                  },
                  {
                    label: bi('跳过已有文件', 'Skip existing'),
                    value: 'skip',
                  },
                ]}
              />
            </Form.Item>
            <Form.Item
              label={bi('目录自动解压', 'Auto-extract')}
              style={{ marginBottom: 0 }}
            >
              <Space>
                <Switch
                  checked={confirmAutoExtract}
                  onChange={setConfirmAutoExtract}
                />
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {bi(
                    '发送目录时自动打包传输并在目标节点还原目录结构',
                    'Pack directories and extract automatically on target',
                  )}
                </Typography.Text>
              </Space>
            </Form.Item>
          </Form>
        )}
      </Modal>

      <TaskDrawer
        open={Boolean(taskId)}
        taskId={taskId}
        forceLocal
        title={bi('节点文件互传任务', 'Node File Transfer Task')}
        onClose={() => setTaskId(null)}
        onSettled={() => {
          if (targetSide === 'right') setRightRefresh((v) => v + 1);
          else setLeftRefresh((v) => v + 1);
        }}
      />
    </>
  );
}

/**
 * Compact modal form used by File Manager's right-click "Send to Node" shortcut.
 */
function NodeFileTransferModalForm({
  initialSourceNodeId,
  initialSourcePaths,
  lockSource = false,
  onSubmitted,
}: {
  initialSourceNodeId?: string;
  initialSourcePaths?: string[];
  lockSource?: boolean;
  onSubmitted?: (taskId: string) => void;
}) {
  const nodes = useNodeStore((s) => s.nodes);
  const groups = useNodeStore((s) => s.groups);
  const [sourceNodeId, setSourceNodeId] = useState(
    initialSourceNodeId || LOCAL_NODE_ID,
  );
  const [sourcePaths, setSourcePaths] = useState(initialSourcePaths ?? []);
  const [pickingSources, setPickingSources] = useState(false);
  const [targetNodeIds, setTargetNodeIds] = useState<string[]>([]);
  const [targetDir, setTargetDir] = useState(DEFAULT_PANE_PATH);
  const [directoryNodeId, setDirectoryNodeId] = useState<string>();
  const [conflictPolicy, setConflictPolicy] = useState<'overwrite' | 'skip'>(
    'skip',
  );
  const [autoExtract, setAutoExtract] = useState(true);

  const selectableNodes = useMemo(() => {
    const hasLocal = nodes.some((n) => n.isLocal || n.id === LOCAL_NODE_ID);
    return hasLocal
      ? nodes
      : [
          {
            id: LOCAL_NODE_ID,
            name: bi('本机节点', 'Local Node'),
            isLocal: true,
            lastStatus: 'online' as const,
            groupId: '',
            envTag: 'local' as const,
            endpoint: '',
            tlsMode: 'system' as const,
            sortOrder: -1,
          },
          ...nodes,
        ];
  }, [nodes]);

  const targetOptions = useMemo(
    () =>
      selectableNodes
        .filter((n) => n.id !== sourceNodeId)
        .map((n) => ({
          value: n.id,
          disabled:
            !n.isLocal && n.id !== LOCAL_NODE_ID && n.lastStatus !== 'online',
          label: `${nodeDisplayLabel(n)}${transferUpgradeHint(n)}${!n.isLocal && n.id !== LOCAL_NODE_ID && n.lastStatus !== 'online' ? bi(' [离线]', ' [Offline]') : ''}`,
        })),
    [selectableNodes, sourceNodeId],
  );

  const directoryNode = selectableNodes.find((n) => n.id === directoryNodeId);

  const transferMutation = useMutation({
    mutationFn: () =>
      submitNodeFileTransfer({
        sourceNodeId,
        sourcePaths,
        targetNodeIds,
        targetDir: targetDir.trim(),
        conflictPolicy,
        autoExtract,
      }),
    onSuccess: (res) => {
      onSubmitted?.(res.taskId);
    },
  });

  const selectGroup = (groupId: string) => {
    const ids = selectableNodes
      .filter(
        (n) =>
          n.id !== sourceNodeId &&
          n.groupId === groupId &&
          (n.isLocal || n.id === LOCAL_NODE_ID || n.lastStatus === 'online'),
      )
      .map((n) => n.id);
    setTargetNodeIds((prev) => Array.from(new Set([...prev, ...ids])));
  };

  return (
    <Space direction="vertical" size={SPACING.sm} style={{ width: '100%' }}>
      <Alert
        type="info"
        showIcon
        message={bi(
          '通过主控端中转并分片上传，支持单文件与目录自动打包解压，支持批量多目标节点分发。',
          'Relayed and chunk-uploaded via the master panel; directories are packed and auto-extracted on target nodes.',
        )}
      />

      <Form
        layout="horizontal"
        labelCol={{ span: 6 }}
        wrapperCol={{ span: 18 }}
      >
        <Form.Item label={bi('源节点', 'Source Node')} required>
          <Select
            value={sourceNodeId}
            disabled={lockSource}
            onChange={(val) => {
              setSourceNodeId(val);
              setSourcePaths([]);
              setTargetNodeIds((prev) => prev.filter((id) => id !== val));
            }}
            options={selectableNodes.map((n) => ({
              value: n.id,
              disabled:
                !n.isLocal &&
                n.id !== LOCAL_NODE_ID &&
                n.lastStatus !== 'online',
              label: nodeDisplayLabel(n) + transferUpgradeHint(n),
            }))}
          />
        </Form.Item>

        <Form.Item label={bi('源路径', 'Source Paths')} required>
          <Space direction="vertical" size={6} style={{ width: '100%' }}>
            <Button
              icon={<Folder size={14} />}
              onClick={() => setPickingSources(true)}
            >
              {bi('选择文件或目录', 'Select Files or Directories')}
            </Button>
            {sourcePaths.length > 0 && (
              <Space wrap size={4}>
                {sourcePaths.map((path) => (
                  <Tag
                    key={path}
                    closable
                    onClose={() =>
                      setSourcePaths((prev) =>
                        prev.filter((value) => value !== path),
                      )
                    }
                    style={{
                      whiteSpace: 'normal',
                      overflowWrap: 'anywhere',
                      marginInlineEnd: 0,
                    }}
                  >
                    {path}
                  </Tag>
                ))}
              </Space>
            )}
          </Space>
        </Form.Item>

        <Form.Item
          label={bi('目标节点', 'Target Nodes')}
          required
          extra={
            groups.length > 0 ? (
              <Space size={4} wrap style={{ marginTop: 6 }}>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {bi('按分组快选：', 'Quick select by group:')}
                </Typography.Text>
                {groups.map((g) => (
                  <Tag
                    key={g.id}
                    style={{ cursor: 'pointer' }}
                    onClick={() => selectGroup(g.id)}
                  >
                    + {g.name}
                  </Tag>
                ))}
              </Space>
            ) : undefined
          }
        >
          <Select
            mode="multiple"
            value={targetNodeIds}
            onChange={setTargetNodeIds}
            options={targetOptions}
            placeholder={bi(
              '选择一个或多个在线目标节点',
              'Select one or more online target nodes',
            )}
          />
        </Form.Item>

        <Form.Item
          label={bi('目标目录', 'Target Directory')}
          required
          extra={
            targetNodeIds.length > 1
              ? bi(
                  '所选目录路径应用到全部目标节点。',
                  'The selected path applies to all target nodes.',
                )
              : undefined
          }
        >
          <Space.Compact block>
            <Input
              aria-label={bi('目标目录', 'Target Directory')}
              value={targetDir}
              readOnly
            />
            {targetNodeIds.length > 1 ? (
              <Dropdown
                trigger={['click']}
                menu={{
                  items: selectableNodes
                    .filter((n) => targetNodeIds.includes(n.id))
                    .map((n) => ({
                      key: n.id,
                      label: nodeDisplayLabel(n),
                    })),
                  onClick: ({ key }) => setDirectoryNodeId(key),
                }}
              >
                <Button icon={<Folder size={14} />}>
                  {bi('选择目录', 'Select Directory')}
                </Button>
              </Dropdown>
            ) : (
              <Button
                disabled={targetNodeIds.length === 0}
                icon={<Folder size={14} />}
                onClick={() => setDirectoryNodeId(targetNodeIds[0])}
              >
                {bi('选择目录', 'Select Directory')}
              </Button>
            )}
          </Space.Compact>
        </Form.Item>

        <Form.Item label={bi('同名文件处理', 'On Conflict')}>
          <Radio.Group
            value={conflictPolicy}
            onChange={(e) => setConflictPolicy(e.target.value)}
            options={[
              { label: bi('覆盖已有文件', 'Overwrite'), value: 'overwrite' },
              { label: bi('跳过已有文件', 'Skip existing'), value: 'skip' },
            ]}
          />
        </Form.Item>

        <Form.Item label={bi('目录自动解压', 'Auto-extract Dirs')}>
          <Switch checked={autoExtract} onChange={setAutoExtract} />
        </Form.Item>

        <Form.Item
          wrapperCol={{ offset: 6, span: 18 }}
          style={{ marginBottom: 0 }}
        >
          <Button
            type="primary"
            icon={<Send size={14} />}
            loading={transferMutation.isPending}
            disabled={
              sourcePaths.length === 0 ||
              targetNodeIds.length === 0 ||
              !targetDir.trim()
            }
            onClick={() => transferMutation.mutate()}
          >
            {bi('开始分发传输', 'Start Transfer')}
          </Button>
        </Form.Item>
      </Form>
      {pickingSources && (
        <FilePicker
          multiple
          allowDirectories
          title={bi('选择文件或目录', 'Select Files or Directories')}
          initialPath={
            sourcePaths[0] ? parentPath(sourcePaths[0]) : DEFAULT_PANE_PATH
          }
          nodeId={sourceNodeId}
          initialSelection={sourcePaths}
          onSelect={(paths) => {
            setSourcePaths(paths);
            setPickingSources(false);
          }}
          onClose={() => setPickingSources(false)}
        />
      )}
      {directoryNode && (
        <DirectoryPicker
          key={directoryNode.id}
          initialPath={targetDir}
          nodeId={directoryNode.id}
          showSelectedPath={false}
          title={
            bi('选择目录', 'Select Directory') +
            ` · ${nodeDisplayLabel(directoryNode)}`
          }
          onSelect={(path) => {
            setTargetDir(path);
            setDirectoryNodeId(undefined);
          }}
          onClose={() => setDirectoryNodeId(undefined)}
        />
      )}
    </Space>
  );
}

export function NodeFileTransferModal({
  open,
  sourceNodeId,
  sourcePaths,
  onClose,
  onSubmitted,
}: {
  open: boolean;
  sourceNodeId: string;
  sourcePaths: string[];
  onClose: () => void;
  onSubmitted: (taskId: string) => void;
}) {
  return (
    <Modal
      open={open}
      onCancel={onClose}
      footer={null}
      width={680}
      destroyOnHidden
      title={bi('发送到节点', 'Send to Node')}
    >
      <NodeFileTransferModalForm
        key={`${sourceNodeId}:${sourcePaths.join('|')}`}
        initialSourceNodeId={sourceNodeId}
        initialSourcePaths={sourcePaths}
        lockSource
        onSubmitted={(id) => {
          onClose();
          onSubmitted(id);
        }}
      />
    </Modal>
  );
}
