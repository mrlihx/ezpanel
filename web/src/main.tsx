import type { Root } from 'react-dom/client';
import type { User } from './api/auth';
import { getLoginSession, LoginRequestError } from './api/login';
import { language } from './i18n/locale';

const element = document.getElementById('root')!;
const loginPath = /^\/login\/?$/i;

function redirectTarget() {
  const value = new URLSearchParams(location.search).get('redirect');
  if (
    !value?.startsWith('/') ||
    value.startsWith('//') ||
    value.includes('\\') ||
    Array.from(value).some((char) => char.charCodeAt(0) <= 32)
  ) {
    return '/';
  }
  const target = new URL(value, location.origin);
  if (target.pathname.startsWith('//') || loginPath.test(target.pathname)) {
    return '/';
  }
  return target.pathname + target.search + target.hash;
}

async function openPanel(root?: Root, user?: User) {
  // 后台部分模块在导入时读取翻译，先等当前语言的词典就绪。
  const { loadLanguage } = await import('./i18n');
  await loadLanguage();
  const { mountPanel } = await import('./mountPanel');
  await mountPanel(element, root, user);
}

async function start() {
  document.documentElement.lang = language;
  const isLogin = loginPath.test(location.pathname);
  let signedIn = element.dataset.auth === '1';
  if (element.dataset.auth === undefined) {
    // Vite 开发入口没有服务端注入的登录态。
    try {
      await getLoginSession();
      signedIn = true;
    } catch (error) {
      if (
        !(error instanceof LoginRequestError) ||
        (error.code !== 1002 && error.status !== 404)
      ) {
        throw error;
      }
    }
  }
  if (signedIn) {
    if (isLogin) history.replaceState(null, '', redirectTarget());
    await openPanel();
    return;
  }

  if (!isLogin) {
    const from = location.pathname + location.search + location.hash;
    history.replaceState(
      null,
      '',
      `/login?redirect=${encodeURIComponent(from)}`,
    );
  }
  const target = redirectTarget();
  const { mountLogin } = await import('./pages/login');
  mountLogin(element, async (root, user) => {
    if (user.language !== language) {
      location.replace(target);
      return;
    }
    history.replaceState(null, '', target);
    try {
      await openPanel(root, user);
    } catch {
      location.replace(target);
    }
  });
}

void start().catch(() => {
  const status = document.getElementById('panel-startup');
  if (!status) return;
  status.setAttribute('role', 'alert');
  status.textContent =
    language === 'en' ? 'Could not open the panel.' : '无法打开面板。';
  const retry = document.getElementById('panel-startup-retry');
  if (retry) retry.hidden = false;
});
