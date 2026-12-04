import { removeCachedRows } from '../../utils/removeCachedRows';
import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import {
  Alert,
  App,
  Badge,
  Button,
  Dropdown,
  Empty,
  Flex,
  Grid,
  Input,
  Popover,
  Select,
  Space,
  Spin,
  Switch,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import {
  Circle,
  Columns2,
  FolderOpen,
  Maximize2,
  Minimize2,
  MoreHorizontal,
  PlayCircle,
  Plus,
  Search,
  Send,
  Server,
  Square,
} from 'lucide-react';
import { useLocation, useNavigate, useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { terminalSettings, saveTerminalSettings } from '../../api/settings';
import {
  deleteTerminalHost,
  saveTerminalHost,
  terminalHosts,
  type TerminalHost,
  type TerminalHostInput,
} from '../../api/terminal';
import { toolboxData } from '../../api/toolbox';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import SectionTabs from '../../components/SectionTabs';
import { SPACING } from '../../styles/tokens';
import Commands from './Commands';
import { HostForm, HostList } from './Hosts';
import SftpSidebar from './SftpSidebar';
import TerminalReplayModal, {
  loadTerminalRecordings,
  saveTerminalRecordings,
  type TerminalRecording,
} from './TerminalReplayModal';
import { useIsAdmin } from '../../stores/auth';
import './terminal.css';

const Session = lazy(() => import('./session'));
const hostKey = ['terminal', 'hosts'];
const localLabel = '本地服务器';

type TerminalTab = {
  id: string;
  name: string;
  cwd?: string;
  hostId?: string;
};

export default function TerminalPage() {
  const isAdmin = useIsAdmin();
  const screens = Grid.useBreakpoint();
  const isMobile = !screens.sm;
  const location = useLocation();
  const cwd = new URLSearchParams(location.search).get('cwd') || '/root';
  const next = useRef(1);
  const [tabs, setTabs] = useState<TerminalTab[]>(
    isAdmin ? [{ id: '1', cwd, name: localLabel }] : [],
  );
  const [active, setActive] = useState('1');
  const navigate = useNavigate();
  const { section: requested } = useParams();
  const route = useRoutedTab(
    'terminal',
    '/terminal',
    requested,
    ['sessions', 'hosts', 'commands'],
    {
      keys: [],
      tab: new URLSearchParams(location.search).has('cwd') ? 'sessions' : null,
    },
  );
  const section = route.tab;
  function setSection(next: string) {
    if (section !== next) void navigate(`/terminal/${next}${location.search}`);
  }
  const [hostSearch, setHostSearch] = useState('');
  const [launcherOpen, setLauncherOpen] = useState(false);
  const [editingHost, setEditingHost] = useState<TerminalHost | 'new'>();
  const [clearCount, setClearCount] = useState({ id: '', count: 0 });
  const [split, setSplit] = useState(false);
  const [rightPaneId, setRightPaneId] = useState('');
  const [broadcast, setBroadcast] = useState(false);
  const [broadcastCmd, setBroadcastCmd] = useState('');
  const [externalInputs, setExternalInputs] = useState<
    Record<string, { seq: number; data: string }>
  >({});
  const extSeqRef = useRef(0);
  const [sftpOpen, setSftpOpen] = useState(false);
  const [recording, setRecording] = useState(false);
  const recordingRef = useRef<{
    tabId: string;
    title: string;
    startedAt: number;
    events: [number, 'o', string][];
    totalBytes: number;
  } | null>(null);
  const [recordings, setRecordings] = useState<TerminalRecording[]>(() =>
    loadTerminalRecordings(),
  );
  const [replayOpen, setReplayOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const [full, setFull] = useState(false);
  const [pseudoFull, setPseudoFull] = useState(false);
  const isFull = full || pseudoFull;
  const getPopupContainer = isFull ? () => root.current! : undefined;

  const { message } = App.useApp();
  const client = useQueryClient();
  const hosts = useQuery({ queryKey: hostKey, queryFn: terminalHosts });
  const commands = useQuery({
    queryKey: ['toolbox', 'commands'],
    queryFn: () => toolboxData('commands'),
  });
  const hostSave = useMutation({
    mutationFn: (data: TerminalHostInput) =>
      saveTerminalHost(
        data,
        editingHost === 'new' ? undefined : editingHost?.id,
      ),
    onSuccess: async () => {
      setEditingHost(undefined);
      message.success('主机已保存');
      await client.invalidateQueries({ queryKey: hostKey });
    },
  });
  const hostDelete = useMutation({
    mutationFn: deleteTerminalHost,
    onSuccess: (_, id) =>
      removeCachedRows(client, hostKey, (row) => row.id === id),
  });
  const settings = useQuery({
    queryKey: ['terminal-settings'],
    queryFn: terminalSettings,
  });
  const fontSize = settings.data?.fontSize ?? 14;
  const fontSizeChange = useMutation({
    mutationFn: saveTerminalSettings,
    onSuccess: (data) => client.setQueryData(['terminal-settings'], data),
  });

  useEffect(() => {
    const update = () => setFull(document.fullscreenElement === root.current);
    document.addEventListener('fullscreenchange', update);
    return () => document.removeEventListener('fullscreenchange', update);
  }, []);

  const toggleFullscreen = async () => {
    if (full) {
      await document.exitFullscreen();
      return;
    }
    if (pseudoFull) {
      setPseudoFull(false);
      return;
    }
    if (root.current?.requestFullscreen) {
      try {
        await root.current.requestFullscreen();
        return;
      } catch {
        // iOS Safari 等浏览器不支持普通 div 全屏时，回退为固定视口。
      }
    }
    setPseudoFull(true);
  };

  const newSession = (host?: TerminalHost) => {
    if (!host && !isAdmin) return;
    if (tabs.length >= 5) {
      message.warning('最多同时连接 5 个终端');
      return;
    }
    const id = String(++next.current);
    setTabs((current) => [
      ...current,
      host
        ? { id, name: host.name, hostId: host.id }
        : { id, cwd, name: localLabel },
    ]);
    setActive(id);
    setSection('sessions');
    setLauncherOpen(false);
    setHostSearch('');
  };

  const toggleSplit = () => {
    if (split) {
      setSplit(false);
      setBroadcast(false);
      return;
    }
    if (tabs.length < 2) {
      if (!isAdmin) return;
      const id = String(++next.current);
      setTabs((current) => [...current, { id, cwd, name: localLabel }]);
      setRightPaneId(id);
    } else {
      const other = tabs.find((t) => t.id !== active) ?? tabs[0];
      setRightPaneId(other.id);
    }
    setSplit(true);
  };

  const pushExternalInput = (targetIds: string[], data: string) => {
    if (!data || targetIds.length === 0) return;
    const seq = ++extSeqRef.current;
    setExternalInputs((prev) => {
      const nextMap = { ...prev };
      for (const id of targetIds) {
        nextMap[id] = { seq, data };
      }
      return nextMap;
    });
  };

  const toggleRecording = () => {
    const now = new Date().getTime();
    if (!recording) {
      const activeTab = tabs.find((t) => t.id === active);
      if (!activeTab) {
        message.warning('请先打开一个终端会话');
        return;
      }
      recordingRef.current = {
        tabId: activeTab.id,
        title: activeTab.name,
        startedAt: now,
        events: [],
        totalBytes: 0,
      };
      setRecording(true);
      message.info(`开始录制终端：${activeTab.name}`);
      return;
    }
    setRecording(false);
    const rec = recordingRef.current;
    recordingRef.current = null;
    if (!rec || rec.events.length === 0) {
      message.info('录屏已停止（无输出内容）');
      return;
    }
    const duration = Math.max(0.1, (now - rec.startedAt) / 1000);
    const saved: TerminalRecording = {
      id: String(rec.startedAt),
      title: rec.title,
      startedAt: rec.startedAt,
      duration,
      events: rec.events,
    };
    const nextList = [saved, ...recordings].slice(0, 5);
    setRecordings(nextList);
    saveTerminalRecordings(nextList);
    message.success('录屏已保存，可在「回放录像」中查看或导出 .cast');
  };

  const handleRecordOutput = (tabId: string, text: string) => {
    const rec = recordingRef.current;
    if (!rec || rec.tabId !== tabId || !text) return;
    if (rec.events.length >= 2000 || rec.totalBytes >= 512 * 1024) return;
    const rel = Number(
      ((new Date().getTime() - rec.startedAt) / 1000).toFixed(3),
    );
    rec.events.push([rel, 'o', text]);
    rec.totalBytes += text.length;
  };

  const search = hostSearch.trim().toLowerCase();
  const choices = hosts.data?.filter((host) =>
    [host.name, host.address, host.username].some((value) =>
      value.toLowerCase().includes(search),
    ),
  );
  const limitReached = tabs.length >= 5;
  const launcherContent = (
    <div className="terminal-launcher-popover">
      {limitReached && (
        <Alert
          type="warning"
          showIcon
          message="已达 5 个终端上限，请先关闭部分标签页。"
        />
      )}
      <Flex gap={SPACING.xs}>
        {isAdmin && (
          <Button
            type="primary"
            size="small"
            block
            icon={<Server size={14} />}
            disabled={limitReached}
            onClick={() => newSession()}
          >
            连接本地服务器
          </Button>
        )}
        <Button
          size="small"
          icon={<Plus size={14} />}
          onClick={() => {
            setLauncherOpen(false);
            setEditingHost('new');
          }}
        >
          新建主机
        </Button>
      </Flex>
      {(hosts.data?.length ?? 0) > 0 && (
        <Input
          size="small"
          allowClear
          aria-label="搜索已保存主机"
          placeholder="搜索 SSH 主机..."
          prefix={<Search size={14} />}
          value={hostSearch}
          onChange={(event) => setHostSearch(event.target.value)}
        />
      )}
      <div className="terminal-launcher-list">
        {hosts.isPending ? (
          <Flex justify="center" align="center" style={{ padding: 20 }}>
            <Spin size="small" />
          </Flex>
        ) : hosts.isLoadingError ? (
          <Alert
            type="error"
            message="读取主机失败"
            action={
              <Button size="small" onClick={() => void hosts.refetch()}>
                重试
              </Button>
            }
          />
        ) : choices?.length ? (
          choices.map((host) => (
            <button
              key={host.id}
              type="button"
              className="terminal-launcher-item"
              disabled={limitReached}
              onClick={() => newSession(host)}
            >
              <div className="terminal-launcher-item-top">
                <span className="terminal-launcher-item-name" title={host.name}>
                  {host.name}
                </span>
                <Tag style={{ margin: 0 }}>
                  {host.authType === 'password' ? '密码' : '私钥'}
                </Tag>
              </div>
              <span
                className="terminal-launcher-item-meta"
                title={`${host.username}@${host.address}:${host.port}`}
              >
                {host.username}@
                {host.address.includes(':')
                  ? `[${host.address}]`
                  : host.address}
                :{host.port}
              </span>
            </button>
          ))
        ) : (
          <Typography.Text
            type="secondary"
            style={{ display: 'block', textAlign: 'center', padding: '12px 0' }}
          >
            {search ? '没有匹配的 SSH 主机' : '暂无已保存的 SSH 主机'}
          </Typography.Text>
        )}
      </div>
    </div>
  );

  if (route.invalid) return <RouteNotFound back="/terminal" />;
  return (
    <div
      ref={root}
      className={[
        'terminal-page',
        isFull && 'panel-terminal-fullscreen',
        pseudoFull && 'terminal-pseudo-fullscreen',
      ]
        .filter(Boolean)
        .join(' ')}
    >
      {!isFull && (
        <SectionTabs
          activeKey={section}
          onChange={setSection}
          items={[
            { key: 'sessions', label: '终端' },
            { key: 'hosts', label: '主机' },
            { key: 'commands', label: '常用命令' },
          ]}
        />
      )}
      <div className="terminal-workspace" hidden={section !== 'sessions'}>
        <Tabs
          className="terminal-session-tabs"
          type="editable-card"
          activeKey={tabs.length ? active : ''}
          onChange={setActive}
          hideAdd
          onEdit={(key, action) => {
            if (action !== 'remove') return;
            const remaining = tabs.filter((tab) => tab.id !== key);
            setTabs(remaining);
            if (key === active) setActive(remaining[0]?.id ?? '');
            if (key === rightPaneId) {
              const fallback = remaining.find((t) => t.id !== active);
              setRightPaneId(fallback?.id ?? '');
              if (!fallback) {
                setSplit(false);
                setBroadcast(false);
              }
            }
          }}
          items={tabs.map((tab) => ({ key: tab.id, label: tab.name }))}
          tabBarExtraContent={
            <Flex align="center" justify="space-between" gap={SPACING.xs}>
              <Popover
                open={launcherOpen}
                onOpenChange={(open) => {
                  setLauncherOpen(open);
                  if (!open) setHostSearch('');
                }}
                trigger="click"
                placement={isMobile ? 'bottom' : 'bottomLeft'}
                autoAdjustOverflow
                overlayClassName="terminal-launcher-overlay"
                getPopupContainer={getPopupContainer}
                content={launcherContent}
              >
                <Button
                  size="small"
                  type={launcherOpen ? 'primary' : 'default'}
                  aria-label="添加终端"
                  title="新建终端连接"
                  icon={<Plus size={15} />}
                />
              </Popover>
              <Space size={SPACING.xs}>
                {isMobile ? (
                  <Dropdown
                    trigger={['click']}
                    getPopupContainer={getPopupContainer}
                    menu={{
                      items: [
                        {
                          key: 'font-dec',
                          label: `缩小字体（当前 ${fontSize}px）`,
                          disabled:
                            !settings.data ||
                            fontSizeChange.isPending ||
                            fontSize <= 12,
                          onClick: () => fontSizeChange.mutate(fontSize - 1),
                        },
                        {
                          key: 'font-inc',
                          label: `放大字体（当前 ${fontSize}px）`,
                          disabled:
                            !settings.data ||
                            fontSizeChange.isPending ||
                            fontSize >= 20,
                          onClick: () => fontSizeChange.mutate(fontSize + 1),
                        },
                        { type: 'divider' },
                        {
                          key: 'clear',
                          label: '清屏',
                          disabled: tabs.length === 0,
                          onClick: () =>
                            setClearCount({
                              id: active,
                              count: clearCount.count + 1,
                            }),
                        },
                        {
                          key: 'split',
                          icon: <Columns2 size={14} />,
                          label: split ? '退出分屏' : '分屏',
                          disabled: tabs.length === 0,
                          onClick: toggleSplit,
                        },
                        {
                          key: 'sftp',
                          icon: <FolderOpen size={14} />,
                          disabled: !isAdmin,
                          label: sftpOpen ? '关闭 SFTP 文件' : 'SFTP 文件',
                          onClick: () => setSftpOpen((v) => !v),
                        },
                        { type: 'divider' },
                        {
                          key: 'record',
                          icon: recording ? (
                            <Square size={13} />
                          ) : (
                            <Circle size={13} />
                          ),
                          label: recording ? '停止录屏' : '开始录屏',
                          danger: recording,
                          disabled: tabs.length === 0 && !recording,
                          onClick: toggleRecording,
                        },
                        {
                          key: 'replay',
                          icon: <PlayCircle size={14} />,
                          label: '回放录像',
                          onClick: () => setReplayOpen(true),
                        },
                      ],
                    }}
                  >
                    <Button
                      size="small"
                      aria-label="更多终端操作"
                      title="更多操作"
                      icon={<MoreHorizontal size={15} />}
                    />
                  </Dropdown>
                ) : (
                  <>
                    <Button
                      size="small"
                      aria-label="缩小终端字体"
                      disabled={
                        !settings.data ||
                        fontSizeChange.isPending ||
                        fontSize <= 12
                      }
                      onClick={() => fontSizeChange.mutate(fontSize - 1)}
                    >
                      A−
                    </Button>
                    <Button
                      size="small"
                      aria-label="放大终端字体"
                      disabled={
                        !settings.data ||
                        fontSizeChange.isPending ||
                        fontSize >= 20
                      }
                      onClick={() => fontSizeChange.mutate(fontSize + 1)}
                    >
                      A＋
                    </Button>
                    <Button
                      size="small"
                      disabled={tabs.length === 0}
                      onClick={() =>
                        setClearCount({
                          id: active,
                          count: clearCount.count + 1,
                        })
                      }
                    >
                      清屏
                    </Button>
                    <Button
                      size="small"
                      type={split ? 'primary' : 'default'}
                      disabled={
                        tabs.length === 0 || (!isAdmin && tabs.length < 2)
                      }
                      icon={<Columns2 size={14} />}
                      onClick={toggleSplit}
                    >
                      分屏
                    </Button>
                    <Button
                      size="small"
                      disabled={!isAdmin}
                      type={sftpOpen ? 'primary' : 'default'}
                      icon={<FolderOpen size={14} />}
                      onClick={() => setSftpOpen((v) => !v)}
                    >
                      SFTP 文件
                    </Button>
                    <Button
                      size="small"
                      danger={recording}
                      disabled={tabs.length === 0 && !recording}
                      icon={
                        recording ? <Square size={13} /> : <Circle size={13} />
                      }
                      onClick={toggleRecording}
                    >
                      {recording ? (
                        <Space size={4}>
                          <Badge status="processing" color="red" />
                          停止录屏
                        </Space>
                      ) : (
                        '开始录屏'
                      )}
                    </Button>
                    <Button
                      size="small"
                      icon={<PlayCircle size={14} />}
                      onClick={() => setReplayOpen(true)}
                    >
                      回放录像
                    </Button>
                  </>
                )}
                <Button
                  size="small"
                  type={isFull ? 'primary' : 'default'}
                  aria-label={isFull ? '退出全屏' : '全屏'}
                  title={isFull ? '退出全屏' : '全屏'}
                  icon={
                    isFull ? <Minimize2 size={14} /> : <Maximize2 size={14} />
                  }
                  onClick={() => void toggleFullscreen()}
                />
              </Space>
            </Flex>
          }
        />
        {tabs.length === 0 && (
          <Flex
            flex={1}
            align="center"
            justify="center"
            className="terminal-empty-state"
          >
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="当前没有打开的终端会话"
            >
              <Space>
                {isAdmin && (
                  <Button
                    type="primary"
                    icon={<Server size={15} />}
                    onClick={() => newSession()}
                  >
                    连接本地服务器
                  </Button>
                )}
                <Button
                  icon={<Plus size={15} />}
                  onClick={() => setLauncherOpen(true)}
                >
                  选择 SSH 主机
                </Button>
              </Space>
            </Empty>
          </Flex>
        )}
        {split && tabs.length >= 2 && (
          <Flex
            align="center"
            justify="space-between"
            wrap="wrap"
            gap={8}
            style={{
              padding: '6px 10px',
              marginBottom: 8,
              borderRadius: 8,
              background: 'rgba(128,128,128,0.08)',
            }}
          >
            <Space size={8} wrap>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                左屏：
              </Typography.Text>
              <Select
                size="small"
                style={{ minWidth: 140 }}
                value={active}
                onChange={setActive}
                options={tabs.map((t) => ({
                  label: `${t.name} (#${t.id})`,
                  value: t.id,
                }))}
                getPopupContainer={getPopupContainer}
              />
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                右屏：
              </Typography.Text>
              <Select
                size="small"
                style={{ minWidth: 140 }}
                value={rightPaneId}
                onChange={setRightPaneId}
                options={tabs
                  .filter((t) => t.id !== active)
                  .map((t) => ({ label: `${t.name} (#${t.id})`, value: t.id }))}
                getPopupContainer={getPopupContainer}
              />
              <Space size={6}>
                <Typography.Text style={{ fontSize: 12 }}>
                  广播输入
                </Typography.Text>
                <Switch
                  size="small"
                  checked={broadcast}
                  onChange={setBroadcast}
                />
              </Space>
            </Space>
            {broadcast && (
              <Space.Compact
                size="small"
                style={{ minWidth: 260, flex: '0 1 360px' }}
              >
                <Input
                  size="small"
                  placeholder="输入广播命令并回车，同时发送到左右双屏..."
                  value={broadcastCmd}
                  onChange={(e) => setBroadcastCmd(e.target.value)}
                  onPressEnter={() => {
                    if (!broadcastCmd) return;
                    const targets = [active, rightPaneId].filter(Boolean);
                    pushExternalInput(targets, broadcastCmd + '\r');
                    setBroadcastCmd('');
                  }}
                />
                <Button
                  size="small"
                  type="primary"
                  icon={<Send size={13} />}
                  onClick={() => {
                    if (!broadcastCmd) return;
                    const targets = [active, rightPaneId].filter(Boolean);
                    pushExternalInput(targets, broadcastCmd + '\r');
                    setBroadcastCmd('');
                  }}
                >
                  广播
                </Button>
              </Space.Compact>
            )}
          </Flex>
        )}
        <div
          style={{
            display: 'flex',
            flex: 1,
            minHeight: 0,
            gap: 8,
            overflow: 'hidden',
          }}
        >
          <div
            style={{
              display: 'flex',
              flex: 1,
              minWidth: 0,
              minHeight: 0,
              gap: 8,
              overflow: 'hidden',
            }}
          >
            <Suspense fallback={<Spin />}>
              {tabs.map((tab) => {
                const isLeft = tab.id === active;
                const isRight =
                  split && tab.id === rightPaneId && tab.id !== active;
                const visible = section === 'sessions' && (isLeft || isRight);
                return (
                  <Session
                    key={tab.id}
                    cwd={tab.cwd}
                    hostId={tab.hostId}
                    active={visible}
                    fontSize={fontSize}
                    clearCount={clearCount.id === tab.id ? clearCount.count : 0}
                    commands={commands.data?.list ?? []}
                    getPopupContainer={getPopupContainer}
                    paneLabel={
                      split && (isLeft || isRight)
                        ? `${isLeft ? '左屏' : '右屏'} · ${tab.name}`
                        : undefined
                    }
                    externalInput={externalInputs[tab.id]}
                    onUserInput={(data) => {
                      if (!split || !broadcast) return;
                      if (isLeft && rightPaneId && rightPaneId !== tab.id) {
                        pushExternalInput([rightPaneId], data);
                      } else if (isRight && active && active !== tab.id) {
                        pushExternalInput([active], data);
                      }
                    }}
                    onOutput={(text) => handleRecordOutput(tab.id, text)}
                  />
                );
              })}
            </Suspense>
          </div>
          {sftpOpen && (
            <SftpSidebar initialPath={cwd} onClose={() => setSftpOpen(false)} />
          )}
        </div>
      </div>
      {section === 'hosts' &&
        (hosts.isLoadingError ? (
          <Alert
            type="error"
            message={hosts.error.message}
            action={<Button onClick={() => void hosts.refetch()}>重试</Button>}
          />
        ) : (
          <HostList
            hosts={hosts.data ?? []}
            loading={hosts.isPending}
            pending={hostDelete.isPending}
            onConnect={newSession}
            onAdd={() => setEditingHost('new')}
            onEdit={setEditingHost}
            onDelete={hostDelete.mutateAsync}
          />
        ))}
      {section === 'commands' &&
        (commands.isLoadingError ? (
          <Alert
            type="error"
            message={commands.error.message}
            action={
              <Button onClick={() => void commands.refetch()}>重试</Button>
            }
          />
        ) : (
          <Commands
            commands={commands.data?.list ?? []}
            loading={commands.isPending}
          />
        ))}
      {editingHost && (
        <HostForm
          host={editingHost === 'new' ? undefined : editingHost}
          saving={hostSave.isPending}
          onSave={hostSave.mutate}
          onClose={() => {
            if (!hostSave.isPending) setEditingHost(undefined);
          }}
          getContainer={getPopupContainer}
        />
      )}
      <TerminalReplayModal
        open={replayOpen}
        recordings={recordings}
        onDelete={(id) => {
          const nextList = recordings.filter((r) => r.id !== id);
          setRecordings(nextList);
          saveTerminalRecordings(nextList);
        }}
        onClose={() => setReplayOpen(false)}
      />
    </div>
  );
}
