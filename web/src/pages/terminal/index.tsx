import { t as translate } from '../../i18n';
import { t } from '../../i18n';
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
import {
  loadTerminalRecordings,
  saveTerminalRecordings,
  type TerminalRecording,
} from './terminalRecordings';
import { useIsAdmin } from '../../stores/auth';
import { useNodeStore } from '../../stores/node';
import './terminal.css';

const Session = lazy(() => import('./session'));
const TerminalReplayModal = lazy(() => import('./TerminalReplayModal'));
const hostKey = ['terminal', 'hosts'];
const localLabel = translate('ui.local_servers');

type TerminalTab = {
  id: string;
  name: string;
  cwd?: string;
  hostId?: string;
};

export default function TerminalPage() {
  const isAdmin = useIsAdmin();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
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
    loadTerminalRecordings(activeNodeId),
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
      message.success(translate('ui.host_saved'));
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
      message.warning(
        translate('ui.up_to_5_terminals_connected_simultaneously'),
      );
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
        message.warning(translate('ui.please_open_a_terminal_session_first'));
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
      message.info(translate('ui.start_recording_terminal', activeTab.name));
      return;
    }
    setRecording(false);
    const rec = recordingRef.current;
    recordingRef.current = null;
    if (!rec || rec.events.length === 0) {
      message.info(translate('ui.screen_stopped_no_output'));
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
    saveTerminalRecordings(nextList, activeNodeId);
    message.success(translate('ui.the_screen_has_been_saved_and_can_be'));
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
          message={translate(
            'ui.with_5_terminal_ceilings_please_close_some_tabs',
          )}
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
            {translate('ui.connect_local_servers')}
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
          {translate('ui.new_host')}
        </Button>
      </Flex>
      {(hosts.data?.length ?? 0) > 0 && (
        <Input
          size="small"
          allowClear
          aria-label={translate('ui.search_saved_host')}
          placeholder={translate('ui.search_for_ssh_host')}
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
            message={translate('ui.failed_to_read_host')}
            action={
              <Button size="small" onClick={() => void hosts.refetch()}>
                {translate('ui.retry')}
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
                  {host.authType === 'password'
                    ? translate('ui.password')
                    : translate('ui.private_key')}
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
            {search
              ? translate('ui.no_matching_ssh_host')
              : translate('ui.no_saved_ssh_host')}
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
            { key: 'sessions', label: translate('ui.terminal') },
            { key: 'hosts', label: translate('ui.host') },
            { key: 'commands', label: translate('ui.common_commands') },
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
                  aria-label={translate('ui.add_terminal')}
                  title={translate('ui.new_terminal_connection')}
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
                          label: translate(
                            'ui.zoom_out_fonts_current_px',
                            fontSize,
                          ),
                          disabled:
                            !settings.data ||
                            fontSizeChange.isPending ||
                            fontSize <= 12,
                          onClick: () => fontSizeChange.mutate(fontSize - 1),
                        },
                        {
                          key: 'font-inc',
                          label: translate(
                            'ui.magnify_fonts_current_px',
                            fontSize,
                          ),
                          disabled:
                            !settings.data ||
                            fontSizeChange.isPending ||
                            fontSize >= 20,
                          onClick: () => fontSizeChange.mutate(fontSize + 1),
                        },
                        { type: 'divider' },
                        {
                          key: 'clear',
                          label: translate('ui.clear_2'),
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
                          label: split
                            ? translate('ui.quit_the_partition')
                            : translate('ui.break'),
                          disabled: tabs.length === 0,
                          onClick: toggleSplit,
                        },
                        {
                          key: 'sftp',
                          icon: <FolderOpen size={14} />,
                          disabled: !isAdmin,
                          label: sftpOpen
                            ? translate('ui.close_sftp_file')
                            : translate('ui.sftp_file'),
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
                          label: recording
                            ? translate('ui.stop_video')
                            : translate('ui.start_screen'),
                          danger: recording,
                          disabled: tabs.length === 0 && !recording,
                          onClick: toggleRecording,
                        },
                        {
                          key: 'replay',
                          icon: <PlayCircle size={14} />,
                          label: translate('ui.play_back_the_video'),
                          onClick: () => setReplayOpen(true),
                        },
                      ],
                    }}
                  >
                    <Button
                      size="small"
                      aria-label={translate('ui.more_terminal_operations')}
                      title={translate('ui.more_operations')}
                      icon={<MoreHorizontal size={15} />}
                    />
                  </Dropdown>
                ) : (
                  <>
                    <Button
                      size="small"
                      aria-label={translate('ui.zoom_out_terminal_font')}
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
                      aria-label={translate('ui.magnify_terminal_fonts')}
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
                      {translate('ui.clear_2')}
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
                      {translate('ui.break')}
                    </Button>
                    <Button
                      size="small"
                      disabled={!isAdmin}
                      type={sftpOpen ? 'primary' : 'default'}
                      icon={<FolderOpen size={14} />}
                      onClick={() => setSftpOpen((v) => !v)}
                    >
                      {translate('ui.sftp_file')}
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
                          {translate('ui.stop_video')}
                        </Space>
                      ) : (
                        translate('ui.start_screen')
                      )}
                    </Button>
                    <Button
                      size="small"
                      icon={<PlayCircle size={14} />}
                      onClick={() => setReplayOpen(true)}
                    >
                      {translate('ui.play_back_the_video')}
                    </Button>
                  </>
                )}
                <Button
                  size="small"
                  type={isFull ? 'primary' : 'default'}
                  aria-label={
                    isFull
                      ? translate('ui.exit_full_screen')
                      : translate('ui.fullscreen')
                  }
                  title={
                    isFull
                      ? translate('ui.exit_full_screen')
                      : translate('ui.fullscreen')
                  }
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
              description={translate('ui.no_terminal_session_currently_open')}
            >
              <Space>
                {isAdmin && (
                  <Button
                    type="primary"
                    icon={<Server size={15} />}
                    onClick={() => newSession()}
                  >
                    {translate('ui.connect_local_servers')}
                  </Button>
                )}
                <Button
                  icon={<Plus size={15} />}
                  onClick={() => setLauncherOpen(true)}
                >
                  {translate('ui.select_ssh_host')}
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
                {translate('ui.left_screen')}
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
                {translate('ui.right_screen')}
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
                  {translate('ui.radio_inputs')}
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
                  placeholder={translate(
                    'ui.enter_the_broadcast_command_and_return_to_the',
                  )}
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
                  {translate('ui.radio')}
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
                        ? `${isLeft ? t('ui.left_pane') : t('ui.right_pane')} · ${tab.name}`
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
            action={
              <Button onClick={() => void hosts.refetch()}>
                {translate('ui.retry')}
              </Button>
            }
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
              <Button onClick={() => void commands.refetch()}>
                {translate('ui.retry')}
              </Button>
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
      {replayOpen && (
        <Suspense fallback={null}>
          <TerminalReplayModal
            open={replayOpen}
            recordings={recordings}
            onDelete={(id) => {
              const nextList = recordings.filter((r) => r.id !== id);
              setRecordings(nextList);
              saveTerminalRecordings(nextList, activeNodeId);
            }}
            onClose={() => setReplayOpen(false)}
          />
        </Suspense>
      )}
    </div>
  );
}
