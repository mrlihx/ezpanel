import { t as translate } from '../i18n';
import { createRoot } from 'react-dom/client';
import { useMemo, Component, type ComponentType, type ReactNode } from 'react';
import { App, ConfigProvider } from 'antd';
import zhCN from 'antd/es/locale/zh_CN';
import enUS from 'antd/es/locale/en_US';
import { getTheme } from '../styles/tokens';
import { language } from '../i18n';
import type { PanelSDK } from '../../../sdk/ts/panel-sdk';
import { loadPluginShared } from './shared';
import {
  type FrameAPI,
  type FrameCall,
  type FrameContext,
  type FrameReply,
  type FrameRequest,
} from './frameProtocol';

class FrameBoundary extends Component<
  { children: ReactNode; fail: () => void },
  { failed: boolean }
> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  componentDidCatch() {
    this.props.fail();
  }
  render() {
    return this.state.failed ? null : this.props.children;
  }
}

export async function start(element: HTMLElement, port: MessagePort) {
  const send = (message: FrameRequest) => port.postMessage(message);
  const pending = new Map<
    number,
    (reply: Extract<FrameReply, { requestId: number }>) => void
  >();
  let next = 0;
  let context: FrameContext = { dark: false };
  const root = createRoot(element);
  let Plugin: ComponentType<{ sdk: PanelSDK }> | undefined;
  const id = element.dataset.plugin!;
  const call = <T,>(command: FrameCall, signal?: AbortSignal) =>
    new Promise<T>((resolve, reject) => {
      if (signal?.aborted) {
        reject(signal.reason);
        return;
      }
      const requestId = ++next;
      const cancel = () => {
        pending.delete(requestId);
        send({ op: 'cancel', requestId });
        reject(signal?.reason);
      };
      signal?.addEventListener('abort', cancel, { once: true });
      pending.set(requestId, (reply) => {
        signal?.removeEventListener('abort', cancel);
        if ('error' in reply)
          reject(Object.assign(new Error(reply.error.message), reply.error));
        else resolve(reply.value as T);
      });
      send({ ...command, requestId });
    });
  function View({
    state,
    Plugin,
  }: {
    state: FrameContext;
    Plugin: ComponentType<{ sdk: PanelSDK }>;
  }) {
    const { message, modal } = App.useApp();
    const sdk = useMemo<PanelSDK>(
      () => ({
        sdkVersion: 1,
        pluginId: id,
        ...state,
        language,
        message,
        modal,
        pickFile: (path = '/') => call({ op: 'pickFile', input: path }),
        pickDirectory: (path = '/') =>
          call({ op: 'pickDirectory', input: path }),
        pickResource: (kind) => call({ op: 'pickResource', input: kind }),
        downloadCSV: (filename, content) =>
          call({ op: 'downloadCSV', input: { filename, content } }),
        showTask: (task) => {
          void call({ op: 'task', input: task }).catch(() =>
            message.error(translate('ui.plugin_tasks_not_viewable')),
          );
        },
        navigate: (path) => {
          void call({ op: 'navigate', input: path }).catch(() =>
            message.error(translate('ui.invalid_plugin_address')),
          );
        },
        api: async <T,>(path: string, init?: RequestInit) => {
          let body: FrameAPI['body'];
          if (init?.body instanceof FormData)
            body = { form: [...init.body.entries()] };
          else if (init?.body instanceof URLSearchParams) {
            body = init.body.toString();
            const headers = new Headers(init.headers);
            if (!headers.has('Content-Type'))
              headers.set(
                'Content-Type',
                'application/x-www-form-urlencoded;charset=UTF-8',
              );
            init = { ...init, headers };
          } else if (
            typeof init?.body === 'string' ||
            init?.body instanceof Blob ||
            init?.body instanceof ArrayBuffer
          )
            body = init.body;
          else if (ArrayBuffer.isView(init?.body))
            body = new Uint8Array(
              init.body.buffer,
              init.body.byteOffset,
              init.body.byteLength,
            ).slice().buffer;
          else if (init?.body != null)
            throw new Error(
              translate(
                'ui.separate_page_does_not_support_streaming_request_body',
              ),
            );
          return call<T>(
            {
              op: 'api',
              input: {
                path,
                headers: [...new Headers(init?.headers)],
                method: init?.method,
                body,
              },
            },
            init?.signal ?? undefined,
          );
        },
      }),
      [state, message, modal],
    );
    return <Plugin sdk={sdk} />;
  }
  const render = () => {
    if (!Plugin) return;
    document.documentElement.style.colorScheme = context.dark
      ? 'dark'
      : 'light';
    root.render(
      <FrameBoundary fail={() => send({ op: 'failed' })}>
        <ConfigProvider
          locale={language === 'en' ? enUS : zhCN}
          theme={getTheme(context.dark)}
        >
          <App>
            <View state={context} Plugin={Plugin} />
          </App>
        </ConfigProvider>
      </FrameBoundary>,
    );
  };
  port.onmessage = ({ data }: MessageEvent<FrameReply>) => {
    if ('context' in data) {
      context = data.context;
      render();
      return;
    }
    pending.get(data.requestId)?.(data);
    pending.delete(data.requestId);
  };
  try {
    await loadPluginShared();
    const base = new URL('assets/', location.href);
    const nodeParam = new URL(location.href).searchParams.get('_node');
    const withFrameNode = (target: URL) => {
      if (nodeParam) target.searchParams.set('_node', nodeParam);
      return target.href;
    };
    const css = document.createElement('link');
    css.rel = 'stylesheet';
    css.crossOrigin = 'anonymous';
    css.href = withFrameNode(new URL('entry.css', base));
    document.head.append(css);
    element.dataset.panelPlugin = id;
    const module = (await import(
      /* @vite-ignore */ withFrameNode(new URL(element.dataset.entry!, base))
    )) as { default?: typeof Plugin; dispose?: () => void };
    Plugin = module.default;
    if (!Plugin) throw new Error(translate('ui.missing_frontend_for_plugin'));
    render();
    const observer = new ResizeObserver(() =>
      send({ op: 'size', height: element.offsetHeight }),
    );
    observer.observe(element);
    window.addEventListener(
      'pagehide',
      () => {
        observer.disconnect();
        module.dispose?.();
        port.close();
      },
      { once: true },
    );
    send({ op: 'loaded' });
  } catch {
    send({ op: 'failed' });
  }
}
