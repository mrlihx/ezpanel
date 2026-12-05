import { loadLanguage } from '../i18n';
import { frameReady } from './frameProtocol';

const element = document.getElementById('root');
if (element?.dataset.entry && parent !== window) {
  const init = (event: MessageEvent) => {
    if (
      event.source !== parent ||
      event.origin !== location.origin ||
      event.data !== frameReady ||
      !event.ports[0]
    )
      return;
    window.removeEventListener('message', init);
    const port = event.ports[0];
    void loadLanguage()
      .then(() => import('./frameApp'))
      .then(({ start }) => start(element, port))
      .catch(() => port.postMessage({ op: 'failed' }));
  };
  window.addEventListener('message', init);
  parent.postMessage(frameReady, location.origin);
}
