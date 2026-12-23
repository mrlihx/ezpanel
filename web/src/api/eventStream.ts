import { t as translate } from '../i18n';
import { language } from '../i18n';
import { me } from './auth';
import { LOCAL_NODE_ID, useNodeStore } from '../stores/node';
import { isLocalOnlyAPIPath } from '../utils/nodeUrl';

export function openEventStream(
  url: string,
  listeners: Record<string, (data: unknown) => void>,
  onError: (message: string, reconnecting: boolean) => void,
  forceLocal = false,
) {
  const streamURL = new URL(url, window.location.origin);
  streamURL.searchParams.set('uiLanguage', language);
  const activeNodeId = useNodeStore.getState().activeNodeId;
  if (
    !forceLocal &&
    activeNodeId &&
    activeNodeId !== LOCAL_NODE_ID &&
    !isLocalOnlyAPIPath(streamURL.pathname)
  ) {
    streamURL.searchParams.set('_node', activeNodeId);
  }
  const source = new EventSource(streamURL);
  for (const [name, listen] of Object.entries(listeners))
    source.addEventListener(name, (event: MessageEvent<string>) => {
      try {
        listen(JSON.parse(event.data));
      } catch {
        // 忽略损坏的 SSE 数据帧。
      }
    });
  source.addEventListener('stream-error', (event: MessageEvent<string>) => {
    source.close();
    let msg =
      event.data || translate('ui.real_time_stream_connection_abnormal');
    try {
      msg = String(JSON.parse(event.data));
    } catch {
      // 纯文本错误直接展示原文。
    }
    onError(msg, false);
  });
  source.addEventListener('session-expired', () => {
    source.close();
    onError(translate('ui.session_is_invalid'), false);
    void me().catch(() => {});
  });
  source.onerror = () => {
    const reconnecting = source.readyState === EventSource.CONNECTING;
    onError(
      reconnecting
        ? translate('ui.connection_s_down_reconnecting')
        : translate('ui.real_time_connection_cannot_be_created'),
      reconnecting,
    );
    if (!reconnecting) void me().catch(() => {});
  };
  return () => source.close();
}
