import { bi, t as translate } from '../../i18n';
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
} from 'react';
import {
  Alert,
  App,
  Badge,
  Breadcrumb,
  Button,
  Checkbox,
  Dropdown,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Typography,
  Progress,
  Tooltip,
  theme,
} from 'antd';
import {
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ChevronDown,
  FileText,
  Folder,
  FolderOpen,
  GitCompare,
  HardDrive,
  HelpCircle,
  History,
  ListTodo,
  ListChecks,
  MoreHorizontal,
  Pencil,
  Plus,
  RotateCw,
  Share2,
  TerminalSquare,
  Trash2,
  Upload,
} from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { removeCachedRows } from '../../utils/removeCachedRows';
import TransferConflictModal, {
  type PasteConflict,
} from './TransferConflictModal';
import {
  canPreviewFile,
  isSQLiteFile,
  files,
  fileProperties,
  fileTask,
  previewTransfer,
  resumeUploadThreshold,
  uploadInChunks,
  downloadFile as download,
  type Batch,
  type FileEntry,
  type TrashConfig,
} from '../../api/file';
import { FONT_SIZE, LAYOUT, MONO_FONT, SPACING } from '../../styles/tokens';
import TaskDrawer from '../../components/TaskDrawer';
import { NodeFileTransferModal } from '../nodes/NodeFileTransferPanel';
import { useNodeStore } from '../../stores/node';
import TrashModal from './TrashModal';
import PermissionsModal from './PermissionsModal';
import DirectoryPicker from './DirectoryPicker';
import ExtractModal from './ExtractModal';
import ImportModal from './ImportModal';
import { droppedEntries, type UploadEntry } from './uploadEntries';
import BatchPermissionsModal from './BatchPermissionsModal';
import FileTable, { isArchive, type FileAction } from './FileList';
import { useNavigate } from 'react-router-dom';
import { usePluginList } from '../../api/plugin';
import FilePreview from './FilePreview';
import SQLiteViewerModal from './SQLiteViewerModal';
import FileBatchToolbar from './FileBatchToolbar';
import DiskUsageModal from './DiskUsageModal';
import WebDAVModal from './WebDAVModal';
import FileDiffModal from './FileDiffModal';
import FileShareModal from './FileShareModal';
import FileOpLogsModal from './FileOpLogsModal';
import FavoriteDirsModal, {
  normalizeFavoritePath,
  favoriteDirLabel,
  useFavoriteDirs,
} from './FavoriteDirsModal';
import './file.css';
import { isMac, modifierKey } from '../../utils/platform';
export type Clipboard = { type: 'copy' | 'move'; paths: string[] } | null;
type Operation = 'file' | 'dir' | 'rename' | 'copy' | 'move' | 'compress';
type FileListing = {
  list: FileEntry[];
  total: number;
  truncated?: boolean;
  readOnly?: boolean;
  maintenanceUntil?: number;
};
const labels: Record<Operation, string> = {
  file: translate('ui.new_file'),
  dir: translate('ui.new_folder'),
  rename: translate('ui.rename'),
  copy: translate('ui.copy_2'),
  move: translate('ui.move'),
  compress: translate('ui.compression'),
};
export default function FileBrowser({
  initialPath,
  active,
  focusName,
  onFocused,
  blocked,
  clipboard,
  setClipboard,
  onPathChange,
  onNewTab,
  onEditFile,
  onTerminal,
}: {
  initialPath: string;
  active: boolean;
  focusName?: string;
  onFocused?: () => void;
  blocked: boolean;
  clipboard: Clipboard;
  setClipboard: (value: Clipboard) => void;
  onPathChange: (path: string) => void;
  onNewTab: (path: string) => void;
  onEditFile: (path: string, line?: number) => void;
  onTerminal?: (path: string) => void;
}) {
  const { modal, message } = App.useApp();
  const navigate = useNavigate();
  const plugins = usePluginList();
  const pluginActions = (plugins.data ?? []).flatMap((plugin) =>
    plugin.runtimeStatus === 'running' && plugin.fileAction
      ? [{ id: plugin.id, ...plugin.fileAction }]
      : [],
  );
  function openFilePlugin(id: string, rows: FileEntry[]) {
    if (rows.length)
      void navigate(`/p/${encodeURIComponent(id)}`, {
        state: { filePaths: rows.map((row) => row.path) },
      });
  }
  const { token } = theme.useToken();
  const [history, setHistory] = useState([initialPath]);
  const [cursor, setCursor] = useState(0);
  const path = history[cursor];
  const [editingPath, setEditingPath] = useState(false);
  const [pathInput, setPathInput] = useState(path);
  const pathLookup = useRef<AbortController | null>(null);
  const workspaceRef = useRef<HTMLElement | null>(null);
  const [focusPath, setFocusPath] = useState<string>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(100);
  const [sort, setSort] = useState('name');
  const [order, setOrder] = useState('asc');
  const [selection, setSelection] = useState<React.Key[]>([]);
  const [mobileSelect, setMobileSelect] = useState(false);
  const [keyword, setKeyword] = useState('');
  const [search, setSearch] = useState('');
  const [searchMode, setSearchMode] = useState<'name' | 'content' | 'global'>(
    'name',
  );
  const [trashOpen, setTrashOpen] = useState(false);
  const [task, setTask] = useState<string | null>(null);
  const [taskOpen, setTaskOpen] = useState(false);
  const [retryTask, setRetryTask] = useState<(() => void) | undefined>();
  const [operation, setOperation] = useState<{
    type: Operation;
    paths: string[];
    fromClipboard: boolean;
  } | null>(null);
  const [form] = Form.useForm<{
    value: string;
    overwrite: boolean;
    format: string;
    filename: string;
    password: string;
  }>();
  const compressFormat = Form.useWatch('format', form);
  const [working, setWorking] = useState(false);
  const [propertyTab, setPropertyTab] = useState<'general' | 'permissions'>(
    'general',
  );
  const [choosingDirectory, setChoosingDirectory] = useState(false);
  const [batchPermissions, setBatchPermissions] = useState<FileEntry[]>();
  const [extracting, setExtracting] = useState<string>();
  const [pasteConflict, setPasteConflict] = useState<PasteConflict>();
  const [permission, setPermission] = useState<FileEntry | null>(null);
  const [preview, setPreview] = useState<FileEntry>();
  const [sqliteEntry, setSqliteEntry] = useState<FileEntry>();
  const [diskUsageOpen, setDiskUsageOpen] = useState(false);
  const [diffTarget, setDiffTarget] = useState<{
    pathA?: string;
    pathB?: string;
  } | null>(null);
  const [shareModal, setShareModal] = useState<{
    open: boolean;
    mode: 'list' | 'create' | 'detail';
    path?: string;
    name?: string;
  }>({ open: false, mode: 'list' });
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  useEffect(
    () => () => pathLookup.current?.abort(),
    [active, activeNodeId, editingPath, path],
  );
  const [nodeTransferPaths, setNodeTransferPaths] = useState<string[] | null>(
    null,
  );
  const [nodeTransferTaskId, setNodeTransferTaskId] = useState<string | null>(
    null,
  );
  const [opLogsOpen, setOpLogsOpen] = useState(false);
  const [webDAVOpen, setWebDAVOpen] = useState(false);
  const [favoriteDirsOpen, setFavoriteDirsOpen] = useState(false);
  const {
    dirs: favoriteDirs,
    addDir: addFavoriteDir,
    removeDir: removeFavoriteDir,
  } = useFavoriteDirs();
  const favoritePaths = new Set(
    favoriteDirs.map((dir) => normalizeFavoritePath(dir.path)),
  );
  const [dropped, setDropped] = useState<UploadEntry[]>([]);
  const readingUpload = useRef(false);
  const [importing, setImporting] = useState<'upload' | 'download' | 'git'>();
  const [uploading, setUploading] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [uploadProgress, setUploadProgress] = useState(0);
  const [uploadTarget, setUploadTarget] = useState('');
  const searchPath = searchMode === 'global' ? '/' : path;
  const list = useQuery<FileListing>({
    enabled: active,
    queryKey: search
      ? ['files', searchPath, searchMode, 'search', search]
      : ['files', path, page, pageSize, sort, order],
    refetchInterval: ({ state }) => {
      const until = state.data?.maintenanceUntil;
      return until && !state.error
        ? Math.max(2000, until - Date.now() + 1000)
        : false;
    },
    queryFn: ({ signal }) =>
      search
        ? files<Omit<FileListing, 'total'>>(
            searchMode === 'name' ? '/search' : '/content-search',
            {
              params: {
                path: searchPath,
                keyword: search,
                include_shares: true,
              },
              signal,
            },
          ).then((r) => ({ ...r, total: r.list.length }))
        : files<FileListing>('/list', {
            params: {
              path,
              page,
              page_size: pageSize,
              sort,
              order,
              include_shares: true,
            },
            signal,
          }),
  });
  const directoryReadOnly = list.data?.readOnly === true;
  const [previousPath, setPreviousPath] = useState(initialPath);
  if (previousPath !== initialPath) {
    setPreviousPath(initialPath);
    if (initialPath !== path) {
      const visited = history.lastIndexOf(initialPath);
      if (visited >= 0) setCursor(visited);
      else {
        setHistory([...history.slice(0, cursor + 1), initialPath]);
        setCursor(cursor + 1);
      }
      setPathInput(initialPath);
      setPage(1);
      setSelection([]);
      setFocusPath(undefined);
      setMobileSelect(false);
      setSearch('');
      setKeyword('');
      setEditingPath(false);
    }
  }
  const trash = useQuery({
    enabled: active,
    queryKey: ['trash-config'],
    queryFn: () => files<TrashConfig>('/trash/config'),
  });
  const queryClient = useQueryClient();
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['trash'] });
    void list.refetch();
    void trash.refetch();
    setSelection([]);
  };
  function go(next: string, target?: { page?: number; path: string }) {
    if (next !== path) {
      setHistory([...history.slice(0, cursor + 1), next]);
      setCursor(cursor + 1);
    }
    onPathChange(next);
    setPage(target?.page ?? 1);
    setSelection([]);
    setFocusPath(target?.path);
    setMobileSelect(false);
    setSearch('');
    setKeyword('');
    setEditingPath(false);
  }
  function historyMove(index: number) {
    setCursor(index);
    onPathChange(history[index]);
    setPage(1);
    setSelection([]);
    setFocusPath(undefined);
    setMobileSelect(false);
    setSearch('');
    setKeyword('');
    setEditingPath(false);
  }
  function taskStarted(id: string, retry?: () => void) {
    setRetryTask(() => retry);
    setTask(id);
    setTaskOpen(true);
  }
  function showOperation(
    type: Operation | 'extract',
    paths = selection.map(String),
    destination = path,
    fromClipboard = false,
  ) {
    if (type === 'extract') {
      setExtracting(paths[0]);
      return;
    }
    if (type === 'compress' && paths.length > 100) {
      void message.info(
        translate('ui.a_maximum_of_100_items_operated_once_please'),
      );
      return;
    }
    let filename = '';
    if (type === 'compress') {
      const alphabet =
        '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz';
      let suffix: string;
      do {
        suffix = Array.from(
          crypto.getRandomValues(new Uint8Array(6)),
          (n) => alphabet[n % alphabet.length],
        ).join('');
      } while (
        !/[0-9]/.test(suffix) ||
        !/[A-Z]/.test(suffix) ||
        !/[a-z]/.test(suffix)
      );
      filename = `${path.split('/').filter(Boolean).pop() || 'root'}_${suffix}.tar.gz`;
    }
    form.setFieldsValue({
      value:
        type === 'rename'
          ? paths[0].split('/').pop()
          : type === 'copy' || type === 'move'
            ? destination
            : type === 'compress'
              ? path
              : '',
      overwrite: false,
      format: 'tar.gz',
      filename,
      password: '',
    });
    setOperation({ type, paths, fromClipboard });
  }
  async function perform() {
    if (!operation) return;
    const values = await form.validateFields();
    setWorking(true);
    try {
      const { type, paths } = operation;
      if (type === 'file' || type === 'dir')
        await files('/create', {
          method: 'POST',
          data: { path: `${path === '/' ? '' : path}/${values.value}`, type },
        });
      else if (type === 'rename')
        await files('/rename', {
          method: 'POST',
          data: { path: paths[0], newName: values.value },
        });
      else {
        if ((type === 'copy' || type === 'move') && operation.fromClipboard) {
          const plan = { paths, dest: values.value };
          const preview = await previewTransfer(plan);
          if (preview.conflicts.length) {
            setPasteConflict({ type, ...plan, conflicts: preview.conflicts });
            setOperation(null);
            return;
          }
        }
        const data =
          type === 'compress'
            ? {
                paths,
                dest: `${values.value.replace(/\/$/, '')}/${values.filename}`,
                format: values.format,
                password:
                  values.format === 'tar.gz' ? '' : values.password || '',
              }
            : { paths, dest: values.value, overwrite: values.overwrite };
        const r = await fileTask(`/${type}`, data);
        taskStarted(r.taskId, () => {
          showOperation(type, paths, values.value);
          form.setFieldsValue(values);
        });
        if (type === 'move' && operation.fromClipboard) setClipboard(null);
      }
      setOperation(null);
      refresh();
    } finally {
      setWorking(false);
    }
  }
  function remove(paths: string[]) {
    if (paths.length > 100) {
      void message.info(
        translate('ui.a_maximum_of_100_items_operated_once_please'),
      );
      return;
    }
    if (!trash.data) {
      void message.info(
        translate('ui.refresh_to_check_the_trash_status_before_deleting'),
      );
      return;
    }
    let permanent = !trash.data.enabled;
    modal.confirm({
      title: trash.data?.enabled
        ? translate('ui.move_the_selected_items_to_the_trash', paths.length)
        : translate('ui.delete_completely_item_unrecoverable', paths.length),
      content: trash.data?.enabled ? (
        <Checkbox
          onChange={(e) => {
            permanent = e.target.checked;
          }}
        >
          {translate('ui.delete_permanently_2')}
        </Checkbox>
      ) : (
        translate('ui.this_deletion_cannot_be_undone_2')
      ),
      okButtonProps: { danger: true },
      onOk: async () => {
        const r = await fileTask('/delete', { paths, permanent });
        taskStarted(r.taskId, () => remove(paths));
      },
    });
  }
  function open(entry: FileEntry) {
    if (entry.protected) return;
    if (entry.isDir || entry.linkIsDir) go(entry.path);
    else if (isArchive(entry)) {
      if (entry.readOnly) void download(entry.path);
      else showOperation('extract', [entry.path]);
    } else if (isSQLiteFile(entry)) setSqliteEntry(entry);
    else if (canPreviewFile(entry)) setPreview(entry);
    else onEditFile(entry.path, entry.match?.line);
  }
  async function upload(entries: UploadEntry[], overwrite: boolean) {
    const requestLimit = 2 * 1024 ** 3 - 8192;
    const groups: {
      entries: UploadEntry[];
      bytes: number;
      chunkFile?: File;
    }[] = [];
    for (const entry of entries) {
      const chunkFile =
        entry.file && entry.file.size >= resumeUploadThreshold
          ? entry.file
          : undefined;
      const bytes =
        chunkFile?.size ??
        (entry.file?.size ?? 0) + 1024 + entry.path.length * 4;
      const previous = groups.at(-1);
      if (
        chunkFile ||
        !previous ||
        previous.chunkFile ||
        previous.entries.length === 100 ||
        previous.bytes + bytes > requestLimit
      ) {
        groups.push({ entries: [entry], bytes, chunkFile });
      } else {
        previous.entries.push(entry);
        previous.bytes += bytes;
      }
    }
    setUploading(true);
    setUploadTarget(path);
    setUploadProgress(0);
    const result: Batch = { successCount: 0, failedCount: 0, results: [] };
    const total = groups.reduce((sum, group) => sum + group.bytes, 0);
    let processed = 0;
    try {
      for (const group of groups) {
        const progress = (bytes: number) =>
          setUploadProgress(
            Math.min(99, Math.floor((100 * (processed + bytes)) / total)),
          );
        try {
          if (group.chunkFile) {
            const target = group.entries[0].path;
            await uploadInChunks(
              path,
              target,
              group.chunkFile,
              overwrite,
              progress,
            );
            result.successCount++;
            result.results.push({ target, code: 0, msg: 'ok' });
            continue;
          }
          const data = new FormData();
          data.append('dir', path);
          data.append('overwrite', String(overwrite));
          for (const entry of group.entries) {
            if (entry.file) data.append('files[]', entry.file, entry.path);
            else data.append('dirs[]', entry.path);
          }
          const batch = await files<Batch>('/upload', {
            method: 'POST',
            data,
            silentError: true,
            onUploadProgress: ({ loaded, total }) => {
              if (total) progress((group.bytes * loaded) / total);
            },
          });
          result.successCount += batch.successCount;
          result.failedCount += batch.failedCount;
          result.results.push(...batch.results);
        } catch (error) {
          result.failedCount += group.entries.length;
          const msg =
            error instanceof Error
              ? error.message
              : translate('ui.upload_request_failed');
          result.results.push(
            ...group.entries.map((entry) => ({
              target: entry.path,
              code: 5000,
              msg,
            })),
          );
        } finally {
          processed += group.bytes;
        }
      }
      return result;
    } finally {
      setUploading(false);
      refresh();
    }
  }
  async function submitPath() {
    const next = pathInput.trim();
    if (!next.startsWith('/')) {
      void message.info(
        translate('ui.please_enter_an_absolute_path_starting_with'),
      );
      return;
    }
    pathLookup.current?.abort();
    const lookup = new AbortController();
    pathLookup.current = lookup;
    const { signal } = lookup;
    try {
      const { entry } = await fileProperties(next, false, signal);
      if (signal.aborted) return;
      if (entry.isDir || entry.linkIsDir) {
        go(entry.path);
        return;
      }
      const parent = entry.path.slice(0, entry.path.lastIndexOf('/')) || '/';
      const result = await files<{ page?: number }>('/list', {
        params: {
          path: parent,
          focus: entry.name,
          page_size: pageSize,
          sort,
          order,
        },
        signal,
      });
      if (!signal.aborted) go(parent, { page: result.page, path: entry.path });
    } catch {
      // 请求层负责提示错误。路径未确认前不更新当前目录和历史。
      if (!signal.aborted) setEditingPath(false);
    }
  }
  function stageClipboard(type: 'copy' | 'move', paths: string[]) {
    if (paths.length > 100) {
      void message.info(
        translate('ui.a_maximum_of_100_items_operated_once_please'),
      );
      return;
    }
    setClipboard({ type, paths });
    void message.success(
      translate(
        'ui.already_entry_paste_after_the_target_directory',
        type === 'copy' ? translate('ui.copy_2') : translate('ui.cut'),
        paths.length,
      ),
    );
  }
  function paste() {
    if (clipboard) showOperation(clipboard.type, clipboard.paths, path, true);
  }
  function handleAction(action: FileAction, rows: FileEntry[]) {
    const targets = rows.map((row) => row.path);
    const entry = rows[0];
    if (!entry) return;
    if (action === 'open') open(entry);
    else if (action === 'open-tab') onNewTab(entry.path);
    else if (action === 'download') void download(entry.path);
    else if (action === 'copy' || action === 'move')
      stageClipboard(action, targets);
    else if (action === 'permissions' && rows.length > 1)
      setBatchPermissions(rows);
    else if (action === 'permissions' || action === 'properties') {
      setPropertyTab(action === 'permissions' ? 'permissions' : 'general');
      setPermission(entry);
    } else if (action === 'delete') remove(targets);
    else if (action === 'share' || action === 'manage-share')
      setShareModal({
        open: true,
        mode: action === 'share' ? 'create' : 'detail',
        path: entry.path,
        name: entry.name,
      });
    else if (action === 'sendToNode') setNodeTransferPaths(targets);
    else if (action === 'diff')
      setDiffTarget({ pathA: rows[0]?.path, pathB: rows[1]?.path });
    else if (action === 'favorite') {
      if (favoritePaths.has(normalizeFavoritePath(entry.path))) {
        removeFavoriteDir(entry.path);
        void message.success(
          translate('ui.canceled_collection_directory', entry.name),
        );
      } else {
        addFavoriteDir(entry.name, entry.path);
        void message.success(translate('ui.collection_directory', entry.name));
      }
    } else if (action === 'locate')
      go(entry.path.slice(0, entry.path.lastIndexOf('/')) || '/');
    else showOperation(action, targets);
  }
  // 搜索接口返回完整的限额结果，搜索排序仅处理这份结果，不把单页当完整目录。
  const entries = useMemo(
    () =>
      search
        ? [...(list.data?.list ?? [])].sort((a, b) => {
            if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
            const difference =
              sort === 'size'
                ? (a.size ?? 0) - (b.size ?? 0)
                : sort === 'mtime'
                  ? Date.parse(a.modTime) - Date.parse(b.modTime)
                  : 0;
            const value = difference || a.name.localeCompare(b.name);
            return order === 'desc' ? -value : value;
          })
        : (list.data?.list ?? []),
    [list.data?.list, order, search, sort],
  );
  const segments = path.split('/').filter(Boolean);
  const selectable = entries.filter(
    (entry) => !entry.protected && !entry.readOnly,
  );
  useEffect(() => {
    if (!active || (!focusPath && !focusName)) return;
    const target = entries.find((entry) =>
      focusPath ? entry.path === focusPath : entry.name === focusName,
    );
    if (!target) return;
    const frame = window.requestAnimationFrame(() => {
      setSelection([target.path]);
      if (focusPath) setFocusPath(undefined);
      else onFocused?.();
      Array.from(
        workspaceRef.current?.querySelectorAll('tr[data-row-key]') ?? [],
      )
        .find((row) => row.getAttribute('data-row-key') === target.path)
        ?.scrollIntoView({ block: 'center', behavior: 'smooth' });
    });
    return () => window.cancelAnimationFrame(frame);
  }, [active, entries, focusName, focusPath, onFocused]);
  const selectedEntries = selectable.filter((entry) =>
    selection.includes(entry.path),
  );
  const allSelected =
    selectable.length > 0 && selectedEntries.length === selectable.length;
  function clearSelection() {
    setSelection([]);
    setMobileSelect(false);
  }
  const workspaceStyle = {
    '--file-table-height': LAYOUT.fileTableHeight,
    '--file-bg': token.colorBgContainer,
    '--file-raised': token.colorFillAlter,
    '--file-border': token.colorBorderSecondary,
    '--file-muted': token.colorTextSecondary,
    '--file-ink': token.colorText,
    '--file-accent': token.colorPrimary,
    '--file-selected': token.colorPrimaryBg,
    '--file-folder': token.colorPrimary,
    '--file-radius': `${token.borderRadiusLG}px`,
    '--file-radius-sm': `${token.borderRadius}px`,
    '--file-space-xs': `${SPACING.xs}px`,
    '--file-space-sm': `${SPACING.sm}px`,
    '--file-space-md': `${SPACING.md}px`,
    '--file-space-lg': `${SPACING.lg}px`,
    '--file-space-xl': `${SPACING.xl}px`,
    '--file-search-width': `${LAYOUT.fileSearchWidth}px`,
    '--file-path-min': `${LAYOUT.filePathMinWidth}px`,
    '--file-small-font': `${FONT_SIZE.auxiliary}px`,
    '--file-icon-size': `${FONT_SIZE.title}px`,
    '--file-mono': MONO_FONT,
    '--file-control-height': `${token.controlHeight}px`,
    '--file-toolbar-primary-width': `${LAYOUT.fileToolbarPrimaryWidth}px`,
  } as CSSProperties;
  return (
    <>
      <section
        ref={workspaceRef}
        className="file-workspace"
        aria-label={translate('ui.file_manager')}
        tabIndex={0}
        style={workspaceStyle}
        onMouseDown={(event) => {
          if (
            !(event.target as HTMLElement).closest(
              'button,a,input,label,[role="menu"],[role="dialog"]',
            )
          )
            event.currentTarget.focus({ preventScroll: true });
        }}
        onKeyDown={(event) => {
          if (
            operation ||
            blocked ||
            permission ||
            batchPermissions ||
            extracting ||
            pasteConflict ||
            importing ||
            preview ||
            sqliteEntry ||
            diskUsageOpen ||
            diffTarget ||
            shareModal.open ||
            webDAVOpen ||
            trashOpen ||
            taskOpen ||
            opLogsOpen ||
            favoriteDirsOpen ||
            (event.target as HTMLElement).closest(
              'input,textarea,select,[contenteditable="true"],[role="menu"],[role="dialog"]',
            )
          )
            return;
          const modifier = event.ctrlKey || event.metaKey;
          const key = event.key.toLowerCase();
          if (modifier && key === 'a') {
            event.preventDefault();
            setSelection(selectable.map((row) => row.path));
          } else if (
            modifier &&
            (key === 'c' || key === 'x') &&
            selection.length
          ) {
            if (key === 'c' && window.getSelection()?.toString()) return;
            event.preventDefault();
            stageClipboard(
              key === 'c' ? 'copy' : 'move',
              selection.map(String),
            );
          } else if (
            modifier &&
            key === 'v' &&
            clipboard &&
            !directoryReadOnly
          ) {
            event.preventDefault();
            paste();
          } else if (event.key === 'Delete' && selection.length) {
            event.preventDefault();
            remove(selection.map(String));
          } else if (event.key === 'F2' && selection.length === 1) {
            event.preventDefault();
            showOperation('rename');
          } else if (event.key === 'Escape') {
            clearSelection();
            setClipboard(null);
          }
        }}
        onDragOver={(event) => {
          if (directoryReadOnly || !event.dataTransfer.types.includes('Files'))
            return;
          event.preventDefault();
          event.dataTransfer.dropEffect = uploading ? 'none' : 'copy';
          setDragging(!uploading);
        }}
        onDragLeave={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node | null))
            setDragging(false);
        }}
        onDrop={(event) => {
          event.preventDefault();
          setDragging(false);
          if (
            directoryReadOnly ||
            uploading ||
            importing ||
            readingUpload.current
          )
            return;
          readingUpload.current = true;
          void droppedEntries(event.dataTransfer)
            .then(
              (entries) => {
                if (entries.length) {
                  setDropped(entries);
                  setImporting('upload');
                }
              },
              () =>
                void message.error(
                  translate('ui.if_there_are_items_that_cannot_be_read'),
                ),
            )
            .finally(() => {
              readingUpload.current = false;
            });
        }}
      >
        <div className="file-location-bar">
          <Space.Compact>
            <Tooltip title={translate('ui.back')}>
              <Button
                aria-label={translate('ui.back')}
                icon={<ArrowLeft size={16} strokeWidth={1.9} />}
                disabled={cursor === 0}
                onClick={() => historyMove(cursor - 1)}
              />
            </Tooltip>
            <Tooltip title={translate('ui.forward')}>
              <Button
                aria-label={translate('ui.forward')}
                icon={<ArrowRight size={16} strokeWidth={1.9} />}
                disabled={cursor === history.length - 1}
                onClick={() => historyMove(cursor + 1)}
              />
            </Tooltip>
            <Tooltip title={translate('ui.return_to_parent_directory')}>
              <Button
                aria-label={translate('ui.alternative_directory')}
                icon={<ArrowUp size={16} strokeWidth={1.9} />}
                disabled={path === '/'}
                onClick={() => go(path.slice(0, path.lastIndexOf('/')) || '/')}
              />
            </Tooltip>
          </Space.Compact>
          <div className="file-address">
            {editingPath ? (
              <Input
                autoFocus
                aria-label={translate('ui.absolute_directory_path')}
                value={pathInput}
                onChange={(event) => {
                  pathLookup.current?.abort();
                  setPathInput(event.target.value);
                }}
                onFocus={(event) => event.target.select()}
                onPressEnter={() => void submitPath()}
                onKeyDown={(event) => {
                  if (event.key === 'Escape') setEditingPath(false);
                }}
                onBlur={() => setEditingPath(false)}
                suffix={
                  <Typography.Text type="secondary">
                    {translate('ui.enter_jump')}
                  </Typography.Text>
                }
              />
            ) : (
              <div
                className="file-breadcrumb"
                onClick={() => {
                  setPathInput(path);
                  setEditingPath(true);
                }}
                title={translate('ui.enter_a_path_by_clicking_on_a_space')}
              >
                <Breadcrumb
                  items={[
                    {
                      title: (
                        <button
                          type="button"
                          onClick={(event) => {
                            event.stopPropagation();
                            go('/');
                          }}
                        >
                          {translate('ui.root_directory')}
                        </button>
                      ),
                    },
                    ...segments.map((name, index) => ({
                      title: (
                        <button
                          type="button"
                          onClick={(event) => {
                            event.stopPropagation();
                            go('/' + segments.slice(0, index + 1).join('/'));
                          }}
                        >
                          {name}
                        </button>
                      ),
                    })),
                  ]}
                />
                <Button
                  type="text"
                  size="small"
                  aria-label={translate('ui.enter_directory_path')}
                  icon={<Pencil size={14} strokeWidth={1.9} />}
                  onClick={(event) => {
                    event.stopPropagation();
                    setPathInput(path);
                    setEditingPath(true);
                  }}
                />
              </div>
            )}
          </div>
          <Tooltip title={translate('ui.refresh_directory')}>
            <Button
              aria-label={translate('ui.refresh_directory')}
              icon={<RotateCw size={16} strokeWidth={1.9} />}
              loading={list.isFetching}
              onClick={refresh}
            />
          </Tooltip>
          <Space.Compact className="file-search">
            <Select
              aria-label={translate('ui.search_range')}
              value={searchMode}
              options={[
                { value: 'name', label: translate('ui.file_name') },
                { value: 'content', label: translate('ui.contents_3') },
                { value: 'global', label: translate('ui.global_content') },
              ]}
              onChange={(value) => {
                setSearchMode(value);
                if (search) setSearch(keyword.trim());
                setPage(1);
                setSelection([]);
              }}
            />
            <Input.Search
              aria-label={
                searchMode === 'name'
                  ? translate('ui.recursive_search_filenames')
                  : translate('ui.search_for_file_contents')
              }
              placeholder={
                searchMode === 'name'
                  ? translate('ui.search_file_directory')
                  : translate('ui.search_for_content_case_sensitive')
              }
              value={keyword}
              onChange={(event) => {
                setKeyword(event.target.value);
                if (!event.target.value) {
                  setSearch('');
                  setSelection([]);
                }
              }}
              onSearch={(value) => {
                setSearch(value.trim());
                setPage(1);
                setSelection([]);
              }}
              allowClear
            />
          </Space.Compact>
        </div>
        <div className="file-toolbar">
          <Space className="file-toolbar-main" size="small">
            <Dropdown
              trigger={['click']}
              disabled={uploading || directoryReadOnly}
              menu={{
                items: [
                  {
                    key: 'upload',
                    label: translate('ui.uploading_files_folders'),
                  },
                  { type: 'divider' },
                  { key: 'download', label: translate('ui.url_link_download') },
                  { key: 'git', label: translate('ui.gent_repository_clones') },
                ],
                onClick: ({ key }) =>
                  setImporting(key as 'upload' | 'download' | 'git'),
              }}
            >
              <Button
                type="primary"
                icon={<Upload size={15} strokeWidth={2} />}
                loading={uploading}
                disabled={directoryReadOnly}
              >
                {translate('ui.upload_download_2')}
                <ChevronDown size={14} strokeWidth={2} />
              </Button>
            </Dropdown>
            <Dropdown
              trigger={['click']}
              menu={{
                items: [
                  {
                    key: 'file',
                    icon: <FileText size={15} strokeWidth={1.85} />,
                    label: translate('ui.new_file'),
                  },
                  {
                    key: 'dir',
                    icon: <Folder size={15} strokeWidth={1.85} />,
                    label: translate('ui.new_folder'),
                  },
                ],
                onClick: ({ key }) => showOperation(key as Operation, []),
              }}
              disabled={directoryReadOnly}
            >
              <Button
                disabled={directoryReadOnly}
                icon={<Plus size={15} strokeWidth={2} />}
              >
                {translate('ui.new')}
                <ChevronDown size={14} strokeWidth={2} />
              </Button>
            </Dropdown>
            <Dropdown
              trigger={['hover']}
              menu={{
                items: favoriteDirs.length
                  ? favoriteDirs.map((dir) => ({
                      key: dir.path,
                      label: (
                        <Space size="small">
                          <span>{favoriteDirLabel(dir)}</span>
                          <Typography.Text type="secondary">
                            {dir.path}
                          </Typography.Text>
                        </Space>
                      ),
                    }))
                  : [
                      {
                        key: '__empty__',
                        label: translate(
                          'ui.there_is_no_common_directory_click_on_button',
                        ),
                        disabled: true,
                      },
                    ],
                onClick: ({ key }) => {
                  if (key !== '__empty__') go(key);
                },
              }}
            >
              <Button
                icon={<FolderOpen size={15} strokeWidth={1.9} />}
                onClick={() => setFavoriteDirsOpen(true)}
              >
                {translate('ui.common_directory')}
                <ChevronDown size={14} strokeWidth={2} />
              </Button>
            </Dropdown>
            {onTerminal && (
              <Button
                icon={<TerminalSquare size={15} strokeWidth={1.9} />}
                onClick={() => onTerminal(path)}
              >
                {translate('ui.terminal')}
              </Button>
            )}
            <Dropdown
              trigger={['click']}
              menu={{
                items: [
                  {
                    key: 'shares',
                    icon: <Share2 size={15} strokeWidth={1.85} />,
                    label: translate('ui.share_list'),
                  },
                  {
                    key: 'webdav',
                    icon: <FolderOpen size={15} strokeWidth={1.85} />,
                    label: 'WebDAV',
                  },
                  {
                    key: 'diff',
                    icon: <GitCompare size={15} strokeWidth={1.85} />,
                    label: translate('ui.file_comparison'),
                  },
                  {
                    key: 'disk-usage',
                    icon: <HardDrive size={15} strokeWidth={1.85} />,
                    label: translate('ui.space_analysis'),
                  },
                  {
                    key: 'oplogs',
                    icon: <History size={15} strokeWidth={1.85} />,
                    label: translate('ui.file_operations_records'),
                  },
                ],
                onClick: ({ key }) => {
                  if (key === 'shares') {
                    setShareModal({ open: true, mode: 'list' });
                  } else if (key === 'webdav') {
                    setWebDAVOpen(true);
                  } else if (key === 'diff') {
                    const textFiles = selectedEntries.filter(
                      (entry) => !entry.isDir && !entry.linkIsDir,
                    );
                    setDiffTarget({
                      pathA: textFiles[0]?.path,
                      pathB: textFiles[1]?.path,
                    });
                  } else if (key === 'disk-usage') {
                    setDiskUsageOpen(true);
                  } else if (key === 'oplogs') {
                    setOpLogsOpen(true);
                  }
                },
              }}
            >
              <Button
                aria-label={translate('ui.more')}
                title={translate('ui.more')}
                icon={<MoreHorizontal size={15} strokeWidth={1.9} />}
              />
            </Dropdown>
          </Space>
          <div className="file-toolbar-right">
            <Button
              className="file-select-toggle"
              icon={<ListChecks size={16} />}
              aria-pressed={mobileSelect}
              disabled={!selectable.length && !mobileSelect}
              onClick={() =>
                mobileSelect ? clearSelection() : setMobileSelect(true)
              }
            >
              {mobileSelect
                ? translate('ui.quit_multiple_selection')
                : translate('ui.multiple_selections')}
            </Button>
            <div className="file-toolbar-context">
              <Space size="small">
                <Tooltip
                  title={translate(
                    'ui.use_after_selected_file_c_copy_x_cut',
                    modifierKey,
                    isMac ? 'Fn + Delete' : translate('ui.delete_2'),
                  )}
                >
                  <Button
                    type="text"
                    aria-label={translate('ui.file_shortcut_description')}
                    icon={<HelpCircle size={16} strokeWidth={1.85} />}
                  />
                </Tooltip>
                {task && (
                  <Button
                    type="text"
                    icon={<ListTodo size={15} strokeWidth={1.9} />}
                    onClick={() => setTaskOpen(true)}
                  >
                    {translate('ui.operating_tasks')}
                  </Button>
                )}
              </Space>
              {(selection.length > 0 || mobileSelect || clipboard) && (
                <FileBatchToolbar
                  count={selectedEntries.length}
                  canDiff={
                    selectedEntries.length === 2 &&
                    selectedEntries.every(
                      (entry) => !entry.isDir && !entry.linkIsDir,
                    )
                  }
                  archiveAction={
                    selectedEntries.length === 1 &&
                    isArchive(selectedEntries[0])
                      ? 'extract'
                      : 'compress'
                  }
                  mobileSelect={mobileSelect}
                  allSelected={allSelected}
                  canSelect={selectable.length > 0}
                  clipboard={clipboard}
                  onSelectAll={() => {
                    setMobileSelect(true);
                    setSelection(
                      allSelected ? [] : selectable.map((entry) => entry.path),
                    );
                  }}
                  onClear={clearSelection}
                  onAction={(action) => handleAction(action, selectedEntries)}
                  pluginActions={pluginActions.filter(
                    (action) => selectedEntries.length === 1 || action.multiple,
                  )}
                  onPlugin={(id) => openFilePlugin(id, selectedEntries)}
                  onPaste={paste}
                  onClearClipboard={() => setClipboard(null)}
                />
              )}
            </div>
            <Badge
              count={trash.data?.count ?? 0}
              size="small"
              overflowCount={999}
            >
              <Button
                icon={<Trash2 size={15} strokeWidth={1.9} />}
                onClick={() => setTrashOpen(true)}
              >
                {translate('ui.trash')}
              </Button>
            </Badge>
          </div>
        </div>
        {uploading && (
          <div className="file-upload-progress">
            <Typography.Text>
              {translate('ui.uploading_to')}
              {uploadTarget}
            </Typography.Text>
            <Progress percent={uploadProgress} size="small" />
          </div>
        )}
        {list.error && (
          <Alert
            type="error"
            showIcon
            message={list.error.message}
            action={
              <Button onClick={() => void list.refetch()}>
                {translate('ui.retry')}
              </Button>
            }
          />
        )}
        {list.data?.truncated && (
          <Alert
            type="warning"
            message={
              searchMode === 'name'
                ? translate('ui.the_search_reached_500_or_10_seconds_and')
                : translate('ui.the_search_has_a_scanning_range_500_results')
            }
            showIcon
          />
        )}
        {search && (
          <div className="file-search-summary">
            <Space wrap>
              <Typography.Text>
                “{search}
                {translate('ui.the_result_of_the_search')}
                {list.data?.total ?? 0}
                {translate('ui.item')}
              </Typography.Text>
              <Typography.Text type="secondary">
                {searchMode === 'name'
                  ? translate('ui.include_subdirectories_2')
                  : translate(
                      'ui.utf_8_text_not_exceeding_2_mib',
                      searchMode === 'global'
                        ? translate('ui.search_from_root_directory')
                        : translate('ui.include_subdirectories_2'),
                    )}
              </Typography.Text>
              <Button
                type="link"
                size="small"
                onClick={() => {
                  setSearch('');
                  setKeyword('');
                  setSelection([]);
                }}
              >
                {translate('ui.returns_the_current_directory')}
              </Button>
            </Space>
          </div>
        )}
        <FileTable
          entries={entries}
          loading={list.isLoading}
          search={Boolean(search)}
          directoryReadOnly={directoryReadOnly}
          total={list.data?.total ?? 0}
          page={page}
          pageSize={pageSize}
          sort={sort}
          order={order}
          selection={selection}
          mobileSelect={mobileSelect}
          cutPaths={clipboard?.type === 'move' ? clipboard.paths : []}
          favoritePaths={favoritePaths}
          onSelect={setSelection}
          onPage={(next, size) => {
            setPage(next);
            setPageSize(size);
            setSelection([]);
          }}
          onSort={(field, nextOrder) => {
            setSort(field);
            setOrder(nextOrder);
            setPage(1);
            setSelection([]);
          }}
          onAction={handleAction}
          pluginActions={pluginActions}
          onPlugin={openFilePlugin}
          onUpload={() => setImporting('upload')}
          onTerminal={onTerminal && (() => onTerminal(path))}
          onPaste={paste}
          canPaste={Boolean(clipboard) && !directoryReadOnly}
          onCreate={(type) => showOperation(type, [])}
          onRefresh={refresh}
          onRemarkSaved={() => void list.refetch()}
        />
        <div className="file-status-bar">
          <Typography.Text type="secondary">
            <span className="file-path-label">
              {search
                ? translate('ui.search_results')
                : translate('ui.current_directory')}
            </span>
            ：{entries.filter((entry) => entry.isDir).length}
            {translate('ui.a_directory')}
            {entries.filter((entry) => !entry.isDir).length}
            {translate('ui.file')}
          </Typography.Text>
          <Typography.Text type="secondary">
            {translate('ui.support_drag_and_drag_upload_right_click_to')}
          </Typography.Text>
        </div>
        {dragging && (
          <div className="file-drop-overlay">
            <Upload size={28} strokeWidth={1.85} />
            <Typography.Text>
              {translate(
                'ui.release_files_and_upload_to_the_current_directory',
              )}
            </Typography.Text>
            <Typography.Text type="secondary">{path}</Typography.Text>
          </div>
        )}
      </section>
      {preview && (
        <FilePreview
          key={preview.path}
          entry={preview}
          onClose={() => setPreview(undefined)}
          onEdit={(targetPath) => onEditFile(targetPath)}
        />
      )}
      {sqliteEntry && (
        <SQLiteViewerModal
          key={sqliteEntry.path}
          entry={sqliteEntry}
          onClose={() => setSqliteEntry(undefined)}
        />
      )}
      {diskUsageOpen && (
        <DiskUsageModal
          open
          initialPath={path}
          onClose={() => setDiskUsageOpen(false)}
          onNavigate={(nextPath) => go(nextPath)}
        />
      )}
      <FileDiffModal
        open={Boolean(diffTarget)}
        currentDir={path}
        initialPathA={diffTarget?.pathA}
        initialPathB={diffTarget?.pathB}
        onClose={() => setDiffTarget(null)}
      />
      <FileShareModal
        key={JSON.stringify([shareModal.mode, shareModal.path])}
        open={shareModal.open}
        mode={shareModal.mode}
        targetPath={shareModal.path}
        targetName={shareModal.name}
        onClose={() => setShareModal((prev) => ({ ...prev, open: false }))}
      />
      {webDAVOpen && (
        <WebDAVModal directory={path} onClose={() => setWebDAVOpen(false)} />
      )}
      <FileOpLogsModal open={opLogsOpen} onClose={() => setOpLogsOpen(false)} />
      <FavoriteDirsModal
        open={favoriteDirsOpen}
        currentPath={path}
        onClose={() => setFavoriteDirsOpen(false)}
        onNavigate={(nextPath) => {
          go(nextPath);
          setFavoriteDirsOpen(false);
        }}
      />
      <Modal
        title={
          operation
            ? operation.fromClipboard
              ? translate(
                  'ui.paste_item',
                  operation.type === 'copy'
                    ? translate('ui.copy_2')
                    : translate('ui.move'),
                  operation.paths.length,
                )
              : labels[operation.type]
            : ''
        }
        open={Boolean(operation)}
        onCancel={() => setOperation(null)}
        onOk={perform}
        confirmLoading={working}
        destroyOnClose
      >
        {operation &&
          operation.type !== 'compress' &&
          operation.paths.length > 0 && (
            <Typography.Paragraph type="secondary">
              {operation.paths.length === 1
                ? operation.paths[0]
                : translate('ui.selected_item', operation.paths.length)}
            </Typography.Paragraph>
          )}
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          colon={false}
        >
          {operation?.type === 'compress' && (
            <Form.Item name="format" label={translate('ui.compression_type')}>
              <Select
                onChange={(format: string) => {
                  const filename = form.getFieldValue('filename');
                  if (filename)
                    form.setFieldValue(
                      'filename',
                      filename.replace(/\.(tar\.gz|zip|7z)$/i, '') +
                        '.' +
                        format,
                    );
                  if (format === 'tar.gz') form.setFieldValue('password', '');
                }}
                options={[
                  { label: 'tar.gz', value: 'tar.gz' },
                  { label: 'zip', value: 'zip' },
                  { label: '7z', value: '7z' },
                ]}
              />
            </Form.Item>
          )}
          <Form.Item
            name="value"
            label={
              operation && ['file', 'dir', 'rename'].includes(operation.type)
                ? translate('ui.name')
                : translate('ui.target_absolute_path')
            }
            rules={[
              {
                required: true,
                message: translate('ui.please_fill_in_this_box'),
              },
              {
                validator: (_, value: string) =>
                  operation &&
                  ['file', 'dir', 'rename'].includes(operation.type) &&
                  (!value ||
                    ['.', '..'].includes(value) ||
                    value.includes('/') ||
                    value.includes('\\') ||
                    value.includes(String.fromCharCode(0)))
                    ? Promise.reject(new Error(translate('ui.enter_one_name')))
                    : value &&
                        operation &&
                        !['file', 'dir', 'rename'].includes(operation.type) &&
                        !value.startsWith('/')
                      ? Promise.reject(
                          new Error(translate('ui.enter_an_absolute_path')),
                        )
                      : Promise.resolve(),
              },
            ]}
          >
            <Input
              autoFocus
              addonAfter={
                operation?.type === 'compress' ? (
                  <Button
                    type="text"
                    size="small"
                    icon={<FolderOpen size={15} strokeWidth={1.85} />}
                    aria-label={translate(
                      'ui.select_compressed_save_directory',
                    )}
                    onClick={() => setChoosingDirectory(true)}
                  />
                ) : undefined
              }
            />
          </Form.Item>
          {operation?.type === 'compress' && (
            <>
              <Form.Item
                name="filename"
                label={translate('ui.save_file_name')}
                rules={[
                  {
                    required: true,
                    message: translate('ui.please_enter_the_saving_file_name'),
                  },
                  {
                    validator: (_, value: string) =>
                      value &&
                      !['.', '..'].includes(value) &&
                      !value.includes('/') &&
                      !value.includes('\\') &&
                      !value.includes(String.fromCharCode(0)) &&
                      value
                        .toLowerCase()
                        .endsWith('.' + form.getFieldValue('format'))
                        ? Promise.resolve()
                        : Promise.reject(
                            new Error(
                              translate(
                                'ui.enter_one_filename_with_an_extension_matching_the',
                              ),
                            ),
                          ),
                  },
                ]}
              >
                <Input />
              </Form.Item>
              <Form.Item
                name="password"
                label={translate('ui.compress_password')}
                extra={
                  compressFormat === 'tar.gz'
                    ? translate(
                        'ui.tar_gz_does_not_support_compressed_password_choose',
                      )
                    : translate('ui.optional_leave_empty_and_not_encrypt')
                }
              >
                <Input.Password
                  autoComplete="new-password"
                  disabled={compressFormat === 'tar.gz'}
                  placeholder={
                    compressFormat === 'tar.gz'
                      ? translate(
                          'ui.tar_gz_does_not_support_compression_password',
                        )
                      : translate('ui.leave_empty_without_password')
                  }
                />
              </Form.Item>
            </>
          )}
          {operation &&
            !operation.fromClipboard &&
            ['copy', 'move'].includes(operation.type) && (
              <Form.Item name="overwrite" valuePropName="checked">
                <Checkbox>
                  {translate(
                    'ui.overwrite_normal_files_with_the_same_name_dirs',
                  )}
                </Checkbox>
              </Form.Item>
            )}
        </Form>
      </Modal>
      {pasteConflict && (
        <TransferConflictModal
          plan={pasteConflict}
          onClose={() => setPasteConflict(undefined)}
          onStarted={(id) => {
            taskStarted(id, () =>
              showOperation(
                pasteConflict.type,
                pasteConflict.paths,
                pasteConflict.dest,
                true,
              ),
            );
            if (pasteConflict.type === 'move') setClipboard(null);
            refresh();
          }}
        />
      )}
      {choosingDirectory && (
        <DirectoryPicker
          initialPath={String(form.getFieldValue('value') || path)}
          onClose={() => setChoosingDirectory(false)}
          onSelect={(directory) => {
            form.setFieldValue('value', directory);
            setChoosingDirectory(false);
          }}
        />
      )}
      {extracting && (
        <ExtractModal
          path={extracting}
          destination={path}
          onClose={() => setExtracting(undefined)}
          onStarted={(id) => taskStarted(id)}
        />
      )}
      {batchPermissions && (
        <BatchPermissionsModal
          entries={batchPermissions}
          onClose={() => setBatchPermissions(undefined)}
          refresh={refresh}
        />
      )}
      {permission && (
        <PermissionsModal
          entry={permission}
          initialTab={propertyTab}
          onClose={() => setPermission(null)}
          refresh={refresh}
        />
      )}
      {importing && (
        <ImportModal
          type={importing}
          path={path}
          onClose={() => {
            setImporting(undefined);
            setDropped([]);
          }}
          initialEntries={dropped}
          onUpload={upload}
          uploadProgress={uploadProgress}
          onStarted={taskStarted}
        />
      )}
      <TrashModal
        open={trashOpen}
        onClose={() => setTrashOpen(false)}
        config={trash.data}
        refresh={refresh}
        onTask={taskStarted}
      />
      <NodeFileTransferModal
        open={Boolean(nodeTransferPaths)}
        sourceNodeId={activeNodeId}
        sourcePaths={nodeTransferPaths ?? []}
        onClose={() => setNodeTransferPaths(null)}
        onSubmitted={(id) => setNodeTransferTaskId(id)}
      />
      <TaskDrawer
        taskId={nodeTransferTaskId}
        title={bi('跨节点文件互传', 'Cross-Node File Transfer')}
        open={Boolean(nodeTransferTaskId)}
        forceLocal
        onClose={() => setNodeTransferTaskId(null)}
      />
      <TaskDrawer
        taskId={task}
        title={translate('ui.file_operations')}
        open={taskOpen}
        watchWhenClosed
        onClose={() => setTaskOpen(false)}
        onSettled={(finished) => {
          if (
            finished.action !== 'delete' &&
            finished.action !== 'trash-delete'
          ) {
            refresh();
            return;
          }
          const removed = new Set(
            finished.batch?.results
              .filter((row) => row.code === 0)
              .map((row) => row.target),
          );
          if (finished.action === 'trash-delete') {
            void removeCachedRows(queryClient, ['trash'], (row) =>
              removed.has(String(row.id)),
            );
            void queryClient.invalidateQueries({
              queryKey: ['trash-config'],
              refetchType: 'none',
            });
            return;
          }
          void removeCachedRows<FileEntry>(queryClient, ['files'], (row) =>
            removed.has(row.path),
          );
          setSelection((keys) =>
            keys.filter((key) => !removed.has(String(key))),
          );
        }}
        onRetry={retryTask}
      />
    </>
  );
}
