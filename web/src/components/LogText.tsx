import { t as translate } from '../i18n';
import { useEffect, useState, type ComponentPropsWithoutRef } from 'react';
import { createPortal } from 'react-dom';
import {
  ArrowDownToLine,
  Check,
  Copy,
  Download,
  Maximize2,
  Minimize2,
  WrapText,
} from 'lucide-react';
import { useLogScroll } from '../hooks/useLogScroll';
import { MONO_FONT, TERMINAL_COLORS } from '../styles/tokens';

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

export default function LogText({
  children,
  follow = true,
  className,
  style,
  ...props
}: ComponentPropsWithoutRef<'pre'> & {
  follow?: boolean;
}) {
  const { ref, onScroll } = useLogScroll<HTMLPreElement>(children, follow);
  const [fullscreen, setFullscreen] = useState(false);
  const [wrap, setWrap] = useState(true);
  const [copied, setCopied] = useState(false);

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

  const handleDownload = () => {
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

  const node = (
    <div
      className={[
        'panel-log-box-host',
        fullscreen && 'panel-log-box-host--fullscreen',
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <div className="panel-log-toolbar">
        <button
          type="button"
          className="panel-log-tool-btn"
          title={translate('ui.copy_logs')}
          aria-label={translate('ui.copy_logs')}
          onClick={handleCopy}
        >
          {copied ? (
            <Check size={13} strokeWidth={2.2} />
          ) : (
            <Copy size={13} strokeWidth={2} />
          )}
        </button>
        <button
          type="button"
          className={[
            'panel-log-tool-btn',
            wrap && 'panel-log-tool-btn--active',
          ]
            .filter(Boolean)
            .join(' ')}
          title={translate('ui.toggle_line_wrap')}
          aria-label={translate('ui.toggle_line_wrap')}
          aria-pressed={wrap}
          onClick={() => setWrap((v) => !v)}
        >
          <WrapText size={13} strokeWidth={2} />
        </button>
        <button
          type="button"
          className="panel-log-tool-btn"
          title="下载日志"
          aria-label="下载日志"
          onClick={handleDownload}
        >
          <Download size={13} strokeWidth={2} />
        </button>
        <button
          type="button"
          className="panel-log-tool-btn"
          title={translate('ui.scroll_to_bottom')}
          aria-label={translate('ui.scroll_to_bottom')}
          onClick={handleScrollBottom}
        >
          <ArrowDownToLine size={13} strokeWidth={2} />
        </button>
        <button
          type="button"
          className={[
            'panel-log-tool-btn',
            fullscreen && 'panel-log-tool-btn--primary',
          ]
            .filter(Boolean)
            .join(' ')}
          title={
            fullscreen
              ? translate('ui.exit_full_screen_of_the_log')
              : translate('ui.full_screen_view_log')
          }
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
