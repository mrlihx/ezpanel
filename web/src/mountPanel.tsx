import { StrictMode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { User } from './api/auth';
import dayjs from 'dayjs';
import App from './App';
import { language } from './i18n';
import { useAuth } from './stores/auth';
import './styles/global.css';

document.documentElement.lang = language;

// 修复 Ant Design rc-tabs 在横向原生滚动时，Tab 按钮获取焦点（focus 先于 click 触发）时
// 浏览器 scrollIntoView(0) + rc-tabs 强制执行 navWrap.scrollLeft = 0 导致滚动栏瞬间弹回左侧、点击落空的 Bug
if (typeof window !== 'undefined' && typeof HTMLElement !== 'undefined') {
  let inTabFocusCycle = false;
  const markTabFocusCycle = () => {
    inTabFocusCycle = true;
    window.setTimeout(() => {
      inTabFocusCycle = false;
    }, 64);
  };

  document.addEventListener(
    'focusin',
    (e) => {
      if (
        e.target instanceof HTMLElement &&
        e.target.closest('.ant-tabs-nav-wrap')
      ) {
        markTabFocusCycle();
      }
    },
    { capture: true, passive: true },
  );

  const proto = HTMLElement.prototype;
  const origFocus = proto.focus;
  proto.focus = function (options?: FocusOptions) {
    if (
      this.classList?.contains('ant-tabs-tab-btn') ||
      this.closest?.('.ant-tabs-nav-wrap')
    ) {
      markTabFocusCycle();
      return origFocus.call(this, { ...options, preventScroll: true });
    }
    return origFocus.call(this, options);
  };

  const scrollLeftDesc =
    Object.getOwnPropertyDescriptor(Element.prototype, 'scrollLeft') ||
    Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'scrollLeft');
  if (scrollLeftDesc?.set && scrollLeftDesc?.get) {
    Object.defineProperty(HTMLElement.prototype, 'scrollLeft', {
      configurable: true,
      enumerable: true,
      get() {
        return scrollLeftDesc.get!.call(this);
      },
      set(val: number) {
        if (
          inTabFocusCycle &&
          val === 0 &&
          this instanceof HTMLElement &&
          this.classList.contains('ant-tabs-nav-wrap') &&
          scrollLeftDesc.get!.call(this) > 2
        ) {
          // 仅在 Tab 焦点切换周期内阻止 rc-tabs onFocus 的 tabsWrapperRef.current.scrollLeft = 0 强制弹回
          return;
        }
        scrollLeftDesc.set!.call(this, val);
      },
    });
  }

  // 在任意面板日志框（网站日志、服务日志、任务日志、系统日志等）内按 Ctrl+A / Cmd+A 时，仅全选该日志框内容而不全选整个网页。
  const findLogBox = (node: Node | null): HTMLElement | null => {
    if (!node) return null;
    const el = node instanceof HTMLElement ? node : node.parentElement;
    if (!el) return null;
    const scrollBox = el.closest<HTMLElement>('.panel-scroll-box');
    if (scrollBox) return scrollBox;
    const host = el.closest<HTMLElement>('.panel-log-box-host');
    if (host) {
      return (
        host.querySelector<HTMLElement>('.panel-scroll-box') ??
        host.querySelector<HTMLElement>('pre')
      );
    }
    return el.closest<HTMLElement>('pre');
  };

  document.addEventListener('keydown', (e) => {
    if (
      !(e.ctrlKey || e.metaKey) ||
      e.altKey ||
      e.shiftKey ||
      e.key.toLowerCase() !== 'a'
    ) {
      return;
    }
    const active = document.activeElement;
    if (
      active instanceof HTMLInputElement ||
      active instanceof HTMLTextAreaElement ||
      (active instanceof HTMLElement &&
        (active.isContentEditable ||
          Boolean(active.closest('.monaco-editor, .xterm'))))
    ) {
      return;
    }
    const sel = window.getSelection();
    const logBox =
      findLogBox(active) ??
      findLogBox(sel?.anchorNode ?? null) ??
      findLogBox(sel?.focusNode ?? null);
    if (!logBox) return;
    e.preventDefault();
    const range = document.createRange();
    range.selectNodeContents(logBox);
    sel?.removeAllRanges();
    sel?.addRange(range);
  });
}

export async function mountPanel(
  element: HTMLElement,
  root?: Root,
  user?: User,
) {
  const [antdLocale] = await Promise.all([
    language === 'en'
      ? import('antd/es/locale/en_US').then((module) => module.default)
      : import('antd/es/locale/zh_CN').then((module) => module.default),
    language === 'en' ? Promise.resolve() : import('dayjs/locale/zh-cn'),
  ]);
  dayjs.locale(language === 'en' ? 'en' : 'zh-cn');
  if (user) useAuth.getState().setUser(user);
  (root ?? createRoot(element)).render(
    <StrictMode>
      <App antdLocale={antdLocale} />
    </StrictMode>,
  );
}
