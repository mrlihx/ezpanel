import { t as translate } from '../../i18n';
import { useEffect, useRef, useState } from 'react';
import {
  Button,
  Empty,
  List,
  Modal,
  Segmented,
  Space,
  Tag,
  Typography,
} from 'antd';
import { Download, Pause, Play, RotateCcw, Trash2 } from 'lucide-react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { LOCAL_NODE_ID } from '../../stores/node';
import { MONO_FONT, TERMINAL_COLORS } from '../../styles/tokens';

export type TerminalRecording = {
  id: string;
  title: string;
  startedAt: number;
  duration: number;
  events: [number, 'o', string][];
};

const STORAGE_KEY = 'ezpanel.terminal.recordings.v1';

function recordingsStorageKey(nodeId?: string): string {
  const id = (nodeId ?? '').trim();
  return !id || id === LOCAL_NODE_ID ? STORAGE_KEY : `${STORAGE_KEY}:${id}`;
}

export function loadTerminalRecordings(nodeId?: string): TerminalRecording[] {
  try {
    const key = recordingsStorageKey(nodeId);
    // 清理旧版持久化在 localStorage 中的终端录屏，避免登出后残留敏感命令。
    localStorage.removeItem(key);
    const raw = sessionStorage.getItem(key);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? (parsed as TerminalRecording[]) : [];
  } catch {
    return [];
  }
}

export function saveTerminalRecordings(
  list: TerminalRecording[],
  nodeId?: string,
) {
  try {
    // Keep at most 5 recordings in sessionStorage so transcripts clear when tab closes.
    const trimmed = list.slice(0, 5);
    sessionStorage.setItem(
      recordingsStorageKey(nodeId),
      JSON.stringify(trimmed),
    );
  } catch {
    // Ignore storage quota errors cleanly.
  }
}

export function exportRecordingAsCast(rec: TerminalRecording) {
  const header = JSON.stringify({
    version: 2,
    width: 100,
    height: 30,
    timestamp: Math.floor(rec.startedAt / 1000),
    title: rec.title,
  });
  const lines = [header, ...rec.events.map((ev) => JSON.stringify(ev))].join(
    '\n',
  );
  const blob = new Blob([lines + '\n'], { type: 'application/x-asciicast' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `${rec.title.replace(/[^\w.-]+/g, '_')}-${rec.id}.cast`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

export default function TerminalReplayModal({
  open,
  recordings,
  onDelete,
  onClose,
}: {
  open: boolean;
  recordings: TerminalRecording[];
  onDelete: (id: string) => void;
  onClose: () => void;
}) {
  const [selectedId, setSelectedId] = useState<string>('');
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<1 | 2 | 4>(1);
  const [elapsed, setElapsed] = useState(0);

  const containerRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const timerRef = useRef<number | null>(null);
  const indexRef = useRef(0);
  const speedRef = useRef(speed);
  useEffect(() => {
    speedRef.current = speed;
  }, [speed]);

  const selected =
    recordings.find((r) => r.id === selectedId) ?? recordings[0] ?? null;

  const stopTimer = () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  useEffect(() => {
    if (!open || !containerRef.current) return;
    const term = new Terminal({
      fontFamily: MONO_FONT,
      fontSize: 13,
      theme: TERMINAL_COLORS,
      disableStdin: true,
      cursorBlink: false,
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(containerRef.current);
    fit.fit();
    termRef.current = term;

    return () => {
      stopTimer();
      term.dispose();
      termRef.current = null;
    };
  }, [open]);

  const resetPlayback = () => {
    stopTimer();
    setPlaying(false);
    setElapsed(0);
    indexRef.current = 0;
    termRef.current?.reset();
  };

  useEffect(() => {
    stopTimer();
    indexRef.current = 0;
    termRef.current?.reset();
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (cancelled) return;
      setPlaying(false);
      setElapsed(0);
    });
    return () => {
      cancelled = true;
    };
  }, [selected?.id]);

  const scheduleNext = (rec: TerminalRecording) => {
    const idx = indexRef.current;
    if (idx >= rec.events.length) {
      setPlaying(false);
      return;
    }
    const prevTime = idx === 0 ? 0 : rec.events[idx - 1][0];
    const currTime = rec.events[idx][0];
    const delayMs = Math.max(
      0,
      Math.min(2000, ((currTime - prevTime) * 1000) / speedRef.current),
    );
    timerRef.current = window.setTimeout(() => {
      const ev = rec.events[indexRef.current];
      if (!ev) {
        setPlaying(false);
        return;
      }
      termRef.current?.write(ev[2]);
      setElapsed(ev[0]);
      indexRef.current += 1;
      scheduleNext(rec);
    }, delayMs);
  };

  const togglePlay = () => {
    if (!selected) return;
    if (playing) {
      stopTimer();
      setPlaying(false);
    } else {
      if (indexRef.current >= selected.events.length) {
        termRef.current?.reset();
        indexRef.current = 0;
        setElapsed(0);
      }
      setPlaying(true);
      scheduleNext(selected);
    }
  };

  return (
    <Modal
      open={open}
      title={translate('ui.terminal_session_video_replay')}
      width={920}
      onCancel={() => {
        stopTimer();
        setPlaying(false);
        onClose();
      }}
      footer={[
        <Button key="close" type="primary" onClick={onClose}>
          {translate('ui.close_2')}
        </Button>,
      ]}
    >
      {recordings.length === 0 ? (
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description={translate(
            'ui.no_video_please_click_start_the_screen_on',
          )}
        />
      ) : (
        <div style={{ display: 'flex', gap: 12, minHeight: 420 }}>
          <div
            style={{
              width: 240,
              borderRight: '1px solid rgba(128,128,128,0.2)',
              paddingRight: 10,
              overflowY: 'auto',
              maxHeight: 440,
            }}
          >
            <List
              size="small"
              dataSource={recordings}
              renderItem={(rec) => {
                const isSelected = rec.id === selected?.id;
                return (
                  <List.Item
                    style={{
                      cursor: 'pointer',
                      padding: '8px 6px',
                      borderRadius: 6,
                      background: isSelected
                        ? 'rgba(22, 119, 255, 0.12)'
                        : 'transparent',
                    }}
                    onClick={() => setSelectedId(rec.id)}
                  >
                    <div style={{ width: '100%' }}>
                      <div
                        style={{
                          display: 'flex',
                          justifyContent: 'space-between',
                          alignItems: 'center',
                          gap: 4,
                        }}
                      >
                        <Typography.Text strong ellipsis>
                          {rec.title}
                        </Typography.Text>
                        <Space size={2}>
                          <Button
                            size="small"
                            type="text"
                            title={translate('ui.download_cast')}
                            icon={<Download size={13} />}
                            onClick={(e) => {
                              e.stopPropagation();
                              exportRecordingAsCast(rec);
                            }}
                          />
                          <Button
                            size="small"
                            type="text"
                            danger
                            title={translate('ui.remove_video')}
                            icon={<Trash2 size={13} />}
                            onClick={(e) => {
                              e.stopPropagation();
                              onDelete(rec.id);
                            }}
                          />
                        </Space>
                      </div>
                      <Space size={6} style={{ marginTop: 2 }}>
                        <Tag style={{ margin: 0 }}>
                          {rec.duration.toFixed(1)}s
                        </Tag>
                        <Typography.Text
                          type="secondary"
                          style={{ fontSize: 11 }}
                        >
                          {rec.events.length}
                          {translate('ui.frames')}
                        </Typography.Text>
                      </Space>
                    </div>
                  </List.Item>
                );
              }}
            />
          </div>

          <div
            style={{
              flex: 1,
              minWidth: 0,
              display: 'flex',
              flexDirection: 'column',
              gap: 10,
            }}
          >
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                flexWrap: 'wrap',
                gap: 8,
              }}
            >
              <Space>
                <Button
                  type="primary"
                  size="small"
                  icon={playing ? <Pause size={14} /> : <Play size={14} />}
                  onClick={togglePlay}
                  disabled={!selected}
                >
                  {playing ? translate('ui.pause') : translate('ui.play')}
                </Button>
                <Button
                  size="small"
                  icon={<RotateCcw size={14} />}
                  onClick={resetPlayback}
                  disabled={!selected}
                >
                  {translate('ui.replay')}
                </Button>
                <Segmented
                  size="small"
                  value={speed}
                  onChange={(v) => setSpeed(v as 1 | 2 | 4)}
                  options={[
                    { label: '1x', value: 1 },
                    { label: '2x', value: 2 },
                    { label: '4x', value: 4 },
                  ]}
                />
              </Space>
              <Space>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {elapsed.toFixed(1)}s / {(selected?.duration ?? 0).toFixed(1)}
                  s
                </Typography.Text>
                {selected && (
                  <Button
                    size="small"
                    icon={<Download size={13} />}
                    onClick={() => exportRecordingAsCast(selected)}
                  >
                    {translate('ui.download_cast')}
                  </Button>
                )}
              </Space>
            </div>
            <div
              ref={containerRef}
              style={{
                flex: 1,
                minHeight: 360,
                background: TERMINAL_COLORS.background,
                borderRadius: 10,
                padding: 10,
                overflow: 'hidden',
              }}
            />
          </div>
        </div>
      )}
    </Modal>
  );
}
