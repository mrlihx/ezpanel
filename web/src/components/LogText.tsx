import { t as translate } from '../i18n';
import {
  useEffect,
  useState,
  type ComponentPropsWithoutRef,
  type CSSProperties,
} from 'react';
import { createPortal } from 'react-dom';
import { Popconfirm, Tooltip } from 'antd';
import {
  ArrowDownToLine,
  Check,
  Copy,
  Download,
  Maximize2,
  Minimize2,
  WrapText,
} from 'lucide-react';
import { downloadFile } from '../api/file';
import { useLogScroll } from '../hooks/useLogScroll';
import { LOCAL_NODE_ID, useNodeStore } from '../stores/node';
import { MONO_FONT, TERMINAL_COLORS } from '../styles/tokens';
import { formatSize } from '../utils/format';
import { withNodeQuery } from '../utils/nodeUrl';

const LOG_WRAP_STORAGE_KEY = 'ezpanel:log-wrap';
const LOG_WRAP_EVENT = 'ezpanel-log-wrap-change';

function readWrapPreference(): boolean {
  if (typeof window === 'undefined') return true;
  try {
    return window.localStorage.getItem(LOG_WRAP_STORAGE_KEY) !== '0';
  } catch {
    return true;
  }
}

function writeWrapPreference(next: boolean) {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(LOG_WRAP_STORAGE_KEY, next ? '1' : '0');
  } catch {
    // Ignore storage errors in restricted contexts.
  }
  window.dispatchEvent(new CustomEvent(LOG_WRAP_EVENT, { detail: next }));
}

function copyTextFallback(text: string): boolean {
  const area = document.createElement('textarea');
  area.value = text;
  area.setAttribute('readonly', '');
  area.style.position = 'fixed';
  area.style.left = '-9999px';
  area.style.top = '0';
  document.body.appendChild(area);
  area.select();
  let ok = false;
  try {
    ok = document.execCommand('copy');
  } catch {
    ok = false;
  }
  document.body.removeChild(area);
  return ok;
}

async function probeFileSize(target: string): Promise<number | null> {
  try {
    const url = withNodeQuery(
      `/api/files/download?path=${encodeURIComponent(target)}`,
    );
    const activeNodeId = useNodeStore.getState().activeNodeId;
    const headers: Record<string, string> = {};
    if (activeNodeId && activeNodeId !== LOCAL_NODE_ID) {
      headers['X-Panel-Node'] = activeNodeId;
    }
    const res = await fetch(url, {
      method: 'HEAD',
      credentials: 'same-origin',
      headers,
    });
    if (!res.ok) return null;
    const len = res.headers.get('content-length');
    if (!len) return null;
    const parsed = Number(len);
    return Number.isFinite(parsed) && parsed >= 0 ? parsed : null;
  } catch {
    return null;
  }
}

export default function LogText({
  children,
  follow = true,
  lockTouch = true,
  hostClassName,
  hostStyle,
  downloadPath,
  downloadSize,
  className,
  style,
  ...props
}: ComponentPropsWithoutRef<'pre'> & {
  follow?: boolean;
  lockTouch?: boolean;
  hostClassName?: string;
  hostStyle?: CSSProperties;
  downloadPath?: string;
  downloadSize?: number;
}) {
  const { ref, onScroll } = useLogScroll<HTMLPreElement>(
    children,
    follow,
    lockTouch,
  );
  const [fullscreen, setFullscreen] = useState(false);
  const [wrap, setWrap] = useState<boolean>(readWrapPreference);
  const [copied, setCopied] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [sizeLoading, setSizeLoading] = useState(false);
  const [resolvedSize, setResolvedSize] = useState<number | null>(null);

  useEffect(() => {
    const onWrapChange = (event: Event) => {
      const next = (event as CustomEvent<boolean>).detail;
      if (typeof next === 'boolean') setWrap(next);
    };
    const onStorage = (event: StorageEvent) => {
      if (event.key === LOG_WRAP_STORAGE_KEY) {
        setWrap(event.newValue !== '0');
      }
    };
    window.addEventListener(LOG_WRAP_EVENT, onWrapChange);
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener(LOG_WRAP_EVENT, onWrapChange);
      window.removeEventListener('storage', onStorage);
    };
  }, []);

  useEffect(() => {
    if (!fullscreen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setFullscreen(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [fullscreen]);

  const markCopied = () => {
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1500);
  };

  const handleCopy = () => {
    const text = ref.current?.textContent ?? '';
    if (!text) return;
    if (navigator.clipboard?.writeText) {
      navigator.clipboard
        .writeText(text)
        .then(markCopied)
        .catch(() => {
          if (copyTextFallback(text)) markCopied();
        });
      return;
    }
    if (copyTextFallback(text)) markCopied();
  };

  const handleToggleWrap = () => {
    const next = !wrap;
    setWrap(next);
    writeWrapPreference(next);
  };

  const handleConfirmOpenChange = (open: boolean) => {
    setConfirmOpen(open);
    if (!open) return;
    if (downloadPath) {
      if (typeof downloadSize === 'number' && Number.isFinite(downloadSize)) {
        setResolvedSize(downloadSize);
        setSizeLoading(false);
        return;
      }
      setResolvedSize(null);
      setSizeLoading(true);
      void probeFileSize(downloadPath).then((size) => {
        setResolvedSize(size);
        setSizeLoading(false);
      });
      return;
    }
    const text = ref.current?.textContent ?? '';
    setResolvedSize(new Blob([text]).size);
    setSizeLoading(false);
  };

  const handleDownloadConfirm = async () => {
    if (downloadPath) {
      try {
        await downloadFile(downloadPath);
      } catch {
        // Error notification is handled by downloadFile / API client.
      }
      return;
    }
    const text = ref.current?.textContent ?? '';
    if (!text) return;
    const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `ezpanel-log-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-')}.log`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  const handleScrollBottom = () => {
    const el = ref.current;
    if (!el) return;
    el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
  };

  const downloadDescription = sizeLoading
    ? translate('ui.download_log_size_loading')
    : resolvedSize !== null
      ? translate('ui.download_log_file_size', formatSize(resolvedSize))
      : translate('ui.download_log_size_unknown');

  const node = (
    <div
      className={[
        'panel-log-box-host',
        !fullscreen && hostClassName,
        fullscreen && 'panel-log-box-host--fullscreen',
      ]
        .filter(Boolean)
        .join(' ')}
      style={!fullscreen ? hostStyle : undefined}
    >
      <div className="panel-log-toolbar">
        <Tooltip
          title={copied ? translate('ui.copied') : translate('ui.copy_logs')}
          zIndex={2300}
        >
          <button
            type="button"
            className="panel-log-tool-btn"
            aria-label={translate('ui.copy_logs')}
            onClick={handleCopy}
          >
            {copied ? (
              <Check size={13} strokeWidth={2.2} />
            ) : (
              <Copy size={13} strokeWidth={2} />
            )}
          </button>
        </Tooltip>
        <Popconfirm
          open={confirmOpen}
          onOpenChange={handleConfirmOpenChange}
          placement="bottomRight"
          zIndex={2300}
          title={
            downloadPath
              ? translate('ui.download_full_log_title')
              : translate('ui.download_current_log_title')
          }
          description={downloadDescription}
          okText={translate('ui.download_logs')}
          cancelText={translate('ui.cancel_2')}
          onConfirm={() => void handleDownloadConfirm()}
        >
          <Tooltip
            title={translate('ui.download_logs')}
            open={confirmOpen ? false : undefined}
            zIndex={2300}
          >
            <button
              type="button"
              className="panel-log-tool-btn"
              aria-label={translate('ui.download_logs')}
            >
              <Download size={13} strokeWidth={2} />
            </button>
          </Tooltip>
        </Popconfirm>
        <Tooltip
          title={
            wrap
              ? translate('ui.word_wrap_enabled')
              : translate('ui.word_wrap_disabled')
          }
          zIndex={2300}
        >
          <button
            type="button"
            className={[
              'panel-log-tool-btn',
              wrap && 'panel-log-tool-btn--active',
            ]
              .filter(Boolean)
              .join(' ')}
            aria-label={translate('ui.toggle_line_wrap')}
            aria-pressed={wrap}
            onClick={handleToggleWrap}
          >
            <WrapText size={13} strokeWidth={2} />
          </button>
        </Tooltip>
        <Tooltip title={translate('ui.scroll_to_bottom')} zIndex={2300}>
          <button
            type="button"
            className="panel-log-tool-btn"
            aria-label={translate('ui.scroll_to_bottom')}
            onClick={handleScrollBottom}
          >
            <ArrowDownToLine size={13} strokeWidth={2} />
          </button>
        </Tooltip>
        <Tooltip
          title={
            fullscreen
              ? translate('ui.exit_full_screen_of_the_log')
              : translate('ui.full_screen_view_log')
          }
          zIndex={2300}
        >
          <button
            type="button"
            className={[
              'panel-log-tool-btn',
              fullscreen && 'panel-log-tool-btn--primary',
            ]
              .filter(Boolean)
              .join(' ')}
            aria-label={
              fullscreen
                ? translate('ui.exit_full_screen_of_the_log')
                : translate('ui.full_screen_view_log')
            }
            onClick={() => setFullscreen((v) => !v)}
          >
            {fullscreen ? (
              <Minimize2 size={13} strokeWidth={2} />
            ) : (
              <Maximize2 size={13} strokeWidth={2} />
            )}
            {fullscreen && <span>{translate('ui.exit_full_screen')}</span>}
          </button>
        </Tooltip>
      </div>
      <pre
        aria-label={translate('ui.log_contents')}
        tabIndex={0}
        className={['panel-scroll-box', className].filter(Boolean).join(' ')}
        style={{
          fontFamily: MONO_FONT,
          background: TERMINAL_COLORS.background,
          color: TERMINAL_COLORS.foreground,
          padding: 16,
          paddingTop: 42,
          borderRadius: 14,
          margin: 0,
          overflow: 'auto',
          overscrollBehavior: 'contain',
          WebkitOverflowScrolling: 'touch',
          touchAction: 'pan-y',
          ...style,
          whiteSpace: wrap ? 'pre-wrap' : 'pre',
          overflowWrap: wrap ? 'anywhere' : 'normal',
          ...(fullscreen
            ? {
                height: '100%',
                maxHeight: 'none',
                minHeight: 0,
                flex: 1,
                borderRadius: 0,
                margin: 0,
                padding: 16,
                paddingTop: 52,
                fontFamily: MONO_FONT,
                background: TERMINAL_COLORS.background,
                color: TERMINAL_COLORS.foreground,
              }
            : null),
        }}
        {...props}
        ref={ref}
        onScroll={onScroll}
      >
        {children}
      </pre>
    </div>
  );

  return fullscreen && typeof document !== 'undefined'
    ? createPortal(node, document.body)
    : node;
}
