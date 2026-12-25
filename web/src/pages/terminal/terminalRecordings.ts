import { LOCAL_NODE_ID } from '../../stores/node';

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
