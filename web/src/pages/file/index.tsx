import { t as translate } from '../../i18n';
import {
  lazy,
  Suspense,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
} from 'react';
import { Alert, Button, Dropdown, Skeleton, Space, Tabs, theme } from 'antd';
import { Folder, Plus } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { files } from '../../api/file';
import { useAuth, useIsAdmin } from '../../stores/auth';
import { LOCAL_NODE_ID, useNodeStore } from '../../stores/node';
import { LAYOUT, SPACING } from '../../styles/tokens';
import FileBrowser, { type Clipboard } from './FileBrowser';
import TerminalModal from './TerminalModal';
import RouteNotFound from '../../router/RouteNotFound';
import './file.css';

const FileEditor = lazy(() => import('./FileEditor'));
type DirectoryTab = { id: string; path: string };
type Workspace = { tabs: DirectoryTab[]; active: string };

const FILE_CLIPBOARD_STORAGE_KEY = 'ezpanel:file-clipboard';

function clipboardStorageKey(nodeId: string): string {
  return !nodeId || nodeId === LOCAL_NODE_ID
    ? FILE_CLIPBOARD_STORAGE_KEY
    : `${FILE_CLIPBOARD_STORAGE_KEY}:${nodeId}`;
}

function loadSavedClipboard(nodeId: string): Clipboard {
  try {
    const raw = window.localStorage.getItem(clipboardStorageKey(nodeId));
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (
      parsed &&
      typeof parsed === 'object' &&
      'type' in parsed &&
      'paths' in parsed &&
      (parsed.type === 'copy' || parsed.type === 'move') &&
      Array.isArray(parsed.paths) &&
      parsed.paths.length > 0 &&
      parsed.paths.every((p) => typeof p === 'string' && p.startsWith('/'))
    ) {
      return { type: parsed.type, paths: parsed.paths };
    }
  } catch {
    // ignore malformed clipboard cache
  }
  return null;
}

export default function FilePage() {
  const user = useAuth((state) => state.user);
  if (user?.role === 'admin') return <ServerFilePage />;
  if (user?.permissions?.split(',').includes('file')) {
    return <ServerFilePage />;
  }
  return <RouteNotFound />;
}

function ServerFilePage() {
  const username = useAuth((state) => state.user!.username);
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const query = useQuery({
    queryKey: ['file-workspace', username, activeNodeId],
    refetchOnMount: false,
    refetchOnReconnect: false,
    queryFn: ({ signal }) => files<Workspace>('/workspace', { signal }),
  });
  if (query.isPending) return <Skeleton active />;
  if (query.isLoadingError)
    return (
      <Alert
        type="error"
        message={translate('ui.could_not_read_the_saved_file_workspace')}
        description={query.error.message}
        action={
          <Button onClick={() => void query.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );
  return <FileWorkspace initial={query.data} username={username} />;
}

function FileWorkspace({
  initial,
  username,
}: {
  initial: Workspace;
  username: string;
}) {
  const { token } = theme.useToken();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const isAdmin = useIsAdmin();
  const queryClient = useQueryClient();
  const [params, setParams] = useSearchParams();
  const requested = params.get('path');
  const requestedFocus = params.get('focus') ?? '';
  const directory = requested?.startsWith('/') ? requested : undefined;
  const [appliedDirectory, setAppliedDirectory] = useState(directory);
  const [focusFile, setFocusFile] = useState(requestedFocus);
  if (requestedFocus && requestedFocus !== focusFile) {
    setFocusFile(requestedFocus);
  }
  const [workspace, setWorkspace] = useState<Workspace>(() => {
    const sourceTabs = initial.tabs.length
      ? initial.tabs
      : [{ id: '1', path: '/' }];
    const activeIndex = Math.max(
      0,
      sourceTabs.findIndex((tab) => tab.id === initial.active),
    );
    const saved = {
      tabs: sourceTabs.map((tab, index) => ({
        id: String(index + 1),
        path: tab.path,
      })),
      active: String(activeIndex + 1),
    };
    if (directory) {
      const existing = saved.tabs.find((tab) => tab.path === directory);
      if (existing) saved.active = existing.id;
      else {
        const id = String(saved.tabs.length + 1);
        saved.tabs.push({ id, path: directory });
        saved.active = id;
      }
    }
    return saved;
  });
  const [saveError, setSaveError] = useState('');
  const saved = useRef(JSON.stringify(initial));
  const next = useRef(workspace.tabs.length + 1);
  const [clipboard, setClipboard] = useState<Clipboard>(() =>
    loadSavedClipboard(activeNodeId),
  );
  useEffect(() => {
    const storageKey = clipboardStorageKey(activeNodeId);
    try {
      if (clipboard && clipboard.paths.length > 0) {
        window.localStorage.setItem(storageKey, JSON.stringify(clipboard));
      } else {
        window.localStorage.removeItem(storageKey);
      }
    } catch {
      // ignore storage write errors
    }
  }, [activeNodeId, clipboard]);
  const [editorRequest, setEditorRequest] = useState<{
    path: string;
    line?: number;
  } | null>(null);
  const [terminalPath, setTerminalPath] = useState<string | null>(null);
  const [editorMinimized, setEditorMinimized] = useState(false);
  const saveSeq = useRef(0);
  useEffect(() => {
    const serialized = JSON.stringify(workspace);
    if (saved.current === serialized) return;
    const seq = ++saveSeq.current;
    const timer = setTimeout(() => {
      saved.current = serialized;
      // keepalive 允许刷新页面时，已经发出的目录记忆请求继续完成。
      void files('/workspace', {
        method: 'PUT',
        data: workspace,
        silentError: true,
        adapter: 'fetch',
        fetchOptions: { keepalive: true },
      })
        .then(() => {
          if (saveSeq.current === seq) {
            queryClient.setQueryData(['file-workspace', username], workspace);
            setSaveError('');
          }
        })
        .catch(() => {
          if (saveSeq.current === seq)
            setSaveError(
              translate('ui.directory_memory_has_not_been_saved_to_the'),
            );
        });
    }, 250);
    return () => clearTimeout(timer);
  }, [queryClient, username, workspace]);
  const activePath =
    workspace.tabs.find((tab) => tab.id === workspace.active)?.path ?? '/';
  if (appliedDirectory !== directory) {
    setAppliedDirectory(directory);
    if (directory && directory !== activePath) {
      const existing = workspace.tabs.find((tab) => tab.path === directory);
      setWorkspace(
        existing
          ? { ...workspace, active: existing.id }
          : {
              ...workspace,
              tabs: workspace.tabs.map((tab) =>
                tab.id === workspace.active ? { ...tab, path: directory } : tab,
              ),
            },
      );
    }
  }
  useEffect(() => {
    if (!directory && !requestedFocus) return;
    setParams(
      (previous) => {
        const nextParams = new URLSearchParams(previous);
        nextParams.delete('path');
        nextParams.delete('focus');
        return nextParams;
      },
      { replace: true },
    );
  }, [directory, requestedFocus, setParams]);

  function update(next: Workspace) {
    setWorkspace(next);
  }
  function addTab(path: string) {
    const id = String(next.current++);
    update({ tabs: [...workspace.tabs, { id, path }], active: id });
  }
  function closeTabs(ids: string[]) {
    const tabs = workspace.tabs.filter((tab) => !ids.includes(tab.id));
    if (!tabs.length) return;
    const index = workspace.tabs.findIndex(
      (tab) => tab.id === workspace.active,
    );
    update({
      tabs,
      active: tabs.some((tab) => tab.id === workspace.active)
        ? workspace.active
        : tabs[Math.min(index, tabs.length - 1)].id,
    });
  }
  return (
    <>
      {saveError && (
        <Alert
          type="warning"
          message={saveError}
          action={
            <Button
              size="small"
              onClick={() => {
                saved.current = '';
                setWorkspace({ ...workspace });
              }}
            >
              {translate('ui.retry_save')}
            </Button>
          }
        />
      )}
      <div
        className="file-directory-tabs"
        style={
          {
            '--file-tab-width': `${LAYOUT.fileTabWidth}px`,
            '--file-folder': token.colorPrimary,
          } as CSSProperties
        }
      >
        <Tabs
          type="editable-card"
          activeKey={workspace.active}
          onChange={(active) => update({ ...workspace, active })}
          onEdit={(key, action) => {
            if (action === 'add') addTab(activePath);
            else closeTabs([String(key)]);
          }}
          addIcon={<Plus size={15} strokeWidth={2} />}
          renderTabBar={(props, DefaultTabBar) => (
            <DefaultTabBar {...props}>
              {(node) => {
                const index = workspace.tabs.findIndex(
                  (item) => item.id === node.key,
                );
                const tab = workspace.tabs[index];
                return (
                  <Dropdown
                    trigger={['contextMenu']}
                    menu={{
                      items: [
                        {
                          key: 'close',
                          label: translate('ui.close_current'),
                          disabled: workspace.tabs.length === 1,
                        },
                        {
                          key: 'others',
                          label: translate('ui.close_other'),
                          disabled: workspace.tabs.length === 1,
                        },
                        {
                          key: 'right',
                          label: translate('ui.close_right'),
                          disabled: index === workspace.tabs.length - 1,
                        },
                        { type: 'divider' },
                        { key: 'duplicate', label: translate('ui.copy_tab') },
                      ],
                      onClick: ({ key }) => {
                        if (key === 'duplicate') addTab(tab.path);
                        else if (key === 'close') closeTabs([tab.id]);
                        else if (key === 'others')
                          closeTabs(
                            workspace.tabs
                              .filter((item) => item.id !== tab.id)
                              .map((item) => item.id),
                          );
                        else
                          closeTabs(
                            workspace.tabs
                              .slice(index + 1)
                              .map((item) => item.id),
                          );
                      },
                    }}
                    key={tab.id}
                  >
                    {node}
                  </Dropdown>
                );
              }}
            </DefaultTabBar>
          )}
          items={workspace.tabs.map((tab) => ({
            key: tab.id,
            closable: workspace.tabs.length > 1,
            label: (
              <span title={tab.path}>
                <Space size={SPACING.sm}>
                  <Folder
                    size={16}
                    strokeWidth={1.6}
                    fill="currentColor"
                    className="file-folder-icon"
                  />
                  <span className="file-directory-tab-name">
                    {tab.path.split('/').filter(Boolean).pop() ||
                      translate('ui.root_directory')}
                  </span>
                </Space>
              </span>
            ),
          }))}
        />
      </div>
      {workspace.tabs.map((tab) => (
        <div key={tab.id} hidden={workspace.active !== tab.id}>
          <FileBrowser
            initialPath={tab.path}
            active={workspace.active === tab.id}
            focusName={workspace.active === tab.id ? focusFile : undefined}
            onFocused={() => setFocusFile('')}
            blocked={Boolean(
              (editorRequest && !editorMinimized) || terminalPath,
            )}
            clipboard={clipboard}
            setClipboard={setClipboard}
            onPathChange={(path) =>
              update({
                ...workspace,
                tabs: workspace.tabs.map((item) =>
                  item.id === tab.id ? { ...item, path } : item,
                ),
              })
            }
            onNewTab={addTab}
            onEditFile={(path, line) => {
              setEditorRequest({ path, line });
              setEditorMinimized(false);
            }}
            onTerminal={isAdmin ? setTerminalPath : undefined}
          />
        </div>
      ))}
      {editorRequest && (
        <Suspense fallback={null}>
          <FileEditor
            request={editorRequest}
            minimized={editorMinimized}
            onMinimizedChange={setEditorMinimized}
            onClose={() => setEditorRequest(null)}
            onSaved={() => {
              void queryClient.invalidateQueries({ queryKey: ['files'] });
            }}
          />
        </Suspense>
      )}
      {terminalPath !== null && (
        <TerminalModal
          cwd={terminalPath}
          onClose={() => setTerminalPath(null)}
        />
      )}
    </>
  );
}
