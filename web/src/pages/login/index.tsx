import { useEffect, useState, type FormEvent } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { User as PanelUser } from '../../api/auth';
import {
  getLoginBranding,
  LoginRequestError,
  submitLogin,
  type LoginBranding,
} from '../../api/login';
import { language } from '../../i18n/locale';
import './login.css';

const copy = {
  'ui.connection_failed': ['Connection failed', '连接失败'],
  'ui.could_not_connect_panel': ['Could not connect panel', '无法连接面板'],
  'ui.loading_2': ['Loading…', '加载中'],
  'ui.login_panel': ['Login Panel', '登录面板'],
  'ui.login_to_manage_your_server': [
    'Login to manage your server',
    '登录以管理你的服务器',
  ],
  'ui.page_does_not_exist': ['Page does not exist', '页面不存在'],
  'ui.password': ['Password', '密码'],
  'ui.please_enter_a_6_bit_digital_authentication_code': [
    'Please enter a 6-bit digital authentication code',
    '请输入 6 位数字验证码',
  ],
  'ui.please_enter_a_username': ['Please enter a username', '请输入用户名'],
  'ui.please_enter_the_password': ['Please enter the password', '请输入密码'],
  'ui.please_fill_in_the_account_number_for_which': [
    'Please fill in the account number for which dynamic passwords have been opened',
    '已开启动态口令的账号请填写',
  ],
  'ui.retry': ['Retry', '重试'],
  'ui.sign_in': ['Sign in', '登录'],
  'ui.sign_in_failed': ['Sign-in failed', '登录失败'],
  'ui.single_sign_on_failed_check_your_identity_provider': [
    'Single sign-on failed. Check your identity provider account or sign in with your EzPanel password.',
    '单点登录失败，请核对身份账号或使用面板密码登录。',
  ],
  'ui.two_factor_code': ['Two-factor code', '动态口令验证码'],
  'ui.use': ['Use', '使用'],
  'ui.username': ['Username', '用户名'],
} as const;

const translate = (key: keyof typeof copy) =>
  copy[key][language === 'en' ? 0 : 1];

function useLoginDarkTheme() {
  const [dark, setDark] = useState(() => {
    const stored = localStorage.getItem('panel-theme');
    if (stored === 'dark') return true;
    if (stored === 'light') return false;
    return matchMedia('(prefers-color-scheme: dark)').matches;
  });

  useEffect(() => {
    const media = matchMedia('(prefers-color-scheme: dark)');
    const sync = () => {
      const stored = localStorage.getItem('panel-theme');
      setDark(stored === 'dark' || (stored !== 'light' && media.matches));
    };
    media.addEventListener('change', sync);
    window.addEventListener('storage', sync);
    return () => {
      media.removeEventListener('change', sync);
      window.removeEventListener('storage', sync);
    };
  }, []);

  useEffect(() => {
    document.body.classList.toggle('panel-theme-dark', dark);
    document.body.classList.toggle('panel-theme-light', !dark);
    document.documentElement.style.colorScheme = dark ? 'dark' : 'light';
  }, [dark]);
}

function ServerIcon() {
  return (
    <svg
      width="26"
      height="26"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <rect width="20" height="8" x="2" y="2" rx="2" ry="2" />
      <rect width="20" height="8" x="2" y="14" rx="2" ry="2" />
      <line x1="6" x2="6.01" y1="6" y2="6" />
      <line x1="6" x2="6.01" y1="18" y2="18" />
    </svg>
  );
}

function UserIcon() {
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2" />
      <circle cx="12" cy="7" r="4" />
    </svg>
  );
}

function LockIcon() {
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <rect width="18" height="11" x="3" y="11" rx="2" ry="2" />
      <path d="M7 11V7a5 5 0 0 1 10 0v4" />
    </svg>
  );
}

function KeyRoundIcon() {
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M2.586 17.414A2 2 0 0 0 2 18.828V21a1 1 0 0 0 1 1h3a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h1a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h.172a2 2 0 0 0 1.414-.586l.814-.814a6.5 6.5 0 1 0-4-4z" />
      <circle cx="16.5" cy="7.5" r=".5" fill="currentColor" />
    </svg>
  );
}

function EyeIcon({ visible }: { visible: boolean }) {
  return visible ? (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0" />
      <circle cx="12" cy="12" r="3" />
    </svg>
  ) : (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49" />
      <path d="M14.084 14.158a3 3 0 0 1-4.242-4.242" />
      <path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143" />
      <path d="m2 2 20 20" />
    </svg>
  );
}

function AlertIcon() {
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <circle cx="12" cy="12" r="10" />
      <line x1="12" x2="12" y1="8" y2="12" />
      <line x1="12" x2="12.01" y1="16" y2="16" />
    </svg>
  );
}

type FieldErrors = {
  username?: string;
  password?: string;
  totpCode?: string;
};

function LoginPage({
  onSignIn,
}: {
  onSignIn: (user: PanelUser) => Promise<void>;
}) {
  useLoginDarkTheme();
  const [branding, setBranding] = useState<LoginBranding>();
  const [unavailable, setUnavailable] = useState<'missing' | 'error'>();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [totpCode, setTotpCode] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(
    new URLSearchParams(location.search).get('sso') === 'failed'
      ? translate('ui.single_sign_on_failed_check_your_identity_provider')
      : '',
  );
  const alias = branding?.alias || 'ezpanel';

  useEffect(() => {
    void getLoginBranding()
      .then(setBranding)
      .catch((reason: unknown) =>
        setUnavailable(
          reason instanceof LoginRequestError && reason.status === 404
            ? 'missing'
            : 'error',
        ),
      );
  }, []);

  useEffect(() => {
    document.title = alias;
  }, [alias]);

  function validate(
    nextUsername = username,
    nextPassword = password,
    nextTotpCode = totpCode,
  ): FieldErrors {
    const next: FieldErrors = {};
    if (!nextUsername.trim()) {
      next.username = translate('ui.please_enter_a_username');
    }
    if (!nextPassword) {
      next.password = translate('ui.please_enter_the_password');
    }
    if (
      branding?.totpEnabled &&
      nextTotpCode &&
      !/^\d{6}$/.test(nextTotpCode)
    ) {
      next.totpCode = translate(
        'ui.please_enter_a_6_bit_digital_authentication_code',
      );
    }
    return next;
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!branding || busy) return;
    const nextErrors = validate();
    setFieldErrors(nextErrors);
    if (Object.keys(nextErrors).length > 0) return;

    setBusy(true);
    setError('');
    try {
      const payload = {
        username,
        password,
        ...(branding.totpEnabled && totpCode ? { totpCode } : {}),
      };
      await onSignIn(await submitLogin(payload));
    } catch (reason) {
      setError(
        reason instanceof LoginRequestError
          ? reason.message || translate('ui.sign_in_failed')
          : translate('ui.connection_failed'),
      );
      setBusy(false);
    }
  }

  if (unavailable) {
    return (
      <main className="ezpanel-login">
        <div className="ezpanel-login-result">
          <div className="ezpanel-login-result-code">
            {unavailable === 'missing' ? '404' : '!'}
          </div>
          <h1 className="ezpanel-login-result-title">
            {unavailable === 'missing'
              ? translate('ui.page_does_not_exist')
              : translate('ui.could_not_connect_panel')}
          </h1>
          {unavailable === 'error' && (
            <button
              type="button"
              className="ezpanel-login-btn ezpanel-login-btn-secondary"
              onClick={() => location.reload()}
            >
              {translate('ui.retry')}
            </button>
          )}
        </div>
      </main>
    );
  }

  return (
    <main className="ezpanel-login">
      <section className="ezpanel-login-card">
        <header className="ezpanel-login-header">
          <div className="ezpanel-login-logo">
            <ServerIcon />
          </div>
          <h1 className="ezpanel-login-title">{alias}</h1>
          <p className="ezpanel-login-subtitle">
            {translate('ui.login_to_manage_your_server')}
          </p>
        </header>

        {error && (
          <div className="ezpanel-login-alert" role="alert">
            <AlertIcon />
            <span>{error}</span>
          </div>
        )}

        <form className="ezpanel-login-form" onSubmit={(e) => void submit(e)}>
          <div className="ezpanel-login-field">
            <label className="ezpanel-login-label" htmlFor="login-username">
              <span className="ezpanel-login-required">*</span>
              {translate('ui.username')}
            </label>
            <div
              className={`ezpanel-login-input-wrap${fieldErrors.username ? ' is-invalid' : ''}`}
            >
              <span className="ezpanel-login-prefix">
                <UserIcon />
              </span>
              <input
                id="login-username"
                name="username"
                type="text"
                className="ezpanel-login-input"
                autoComplete="username"
                placeholder={translate('ui.please_enter_a_username')}
                value={username}
                onChange={(e) => {
                  setUsername(e.target.value);
                  if (fieldErrors.username) {
                    setFieldErrors((prev) => ({
                      ...prev,
                      username: e.target.value.trim()
                        ? undefined
                        : translate('ui.please_enter_a_username'),
                    }));
                  }
                }}
                onBlur={() =>
                  setFieldErrors((prev) => ({
                    ...prev,
                    username: username.trim()
                      ? undefined
                      : translate('ui.please_enter_a_username'),
                  }))
                }
              />
            </div>
            {fieldErrors.username && (
              <div className="ezpanel-login-field-error">
                {fieldErrors.username}
              </div>
            )}
          </div>

          <div className="ezpanel-login-field">
            <label className="ezpanel-login-label" htmlFor="login-password">
              <span className="ezpanel-login-required">*</span>
              {translate('ui.password')}
            </label>
            <div
              className={`ezpanel-login-input-wrap${fieldErrors.password ? ' is-invalid' : ''}`}
            >
              <span className="ezpanel-login-prefix">
                <LockIcon />
              </span>
              <input
                id="login-password"
                name="password"
                type={showPassword ? 'text' : 'password'}
                className="ezpanel-login-input"
                autoComplete="current-password"
                placeholder={translate('ui.please_enter_the_password')}
                value={password}
                onChange={(e) => {
                  setPassword(e.target.value);
                  if (fieldErrors.password) {
                    setFieldErrors((prev) => ({
                      ...prev,
                      password: e.target.value
                        ? undefined
                        : translate('ui.please_enter_the_password'),
                    }));
                  }
                }}
                onBlur={() =>
                  setFieldErrors((prev) => ({
                    ...prev,
                    password: password
                      ? undefined
                      : translate('ui.please_enter_the_password'),
                  }))
                }
              />
              <button
                type="button"
                className="ezpanel-login-eye"
                tabIndex={-1}
                aria-label={translate('ui.password')}
                onClick={() => setShowPassword((prev) => !prev)}
              >
                <EyeIcon visible={showPassword} />
              </button>
            </div>
            {fieldErrors.password && (
              <div className="ezpanel-login-field-error">
                {fieldErrors.password}
              </div>
            )}
          </div>

          {branding?.totpEnabled && (
            <div className="ezpanel-login-field">
              <label className="ezpanel-login-label" htmlFor="login-totp">
                {translate('ui.two_factor_code')}
              </label>
              <div
                className={`ezpanel-login-input-wrap${fieldErrors.totpCode ? ' is-invalid' : ''}`}
              >
                <span className="ezpanel-login-prefix">
                  <KeyRoundIcon />
                </span>
                <input
                  id="login-totp"
                  name="totpCode"
                  type="text"
                  maxLength={6}
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  className="ezpanel-login-input"
                  placeholder={translate(
                    'ui.please_fill_in_the_account_number_for_which',
                  )}
                  value={totpCode}
                  onChange={(e) => {
                    setTotpCode(e.target.value);
                    if (fieldErrors.totpCode) {
                      setFieldErrors((prev) => ({
                        ...prev,
                        totpCode:
                          !e.target.value || /^\d{6}$/.test(e.target.value)
                            ? undefined
                            : translate(
                                'ui.please_enter_a_6_bit_digital_authentication_code',
                              ),
                      }));
                    }
                  }}
                  onBlur={() =>
                    setFieldErrors((prev) => ({
                      ...prev,
                      totpCode:
                        !totpCode || /^\d{6}$/.test(totpCode)
                          ? undefined
                          : translate(
                              'ui.please_enter_a_6_bit_digital_authentication_code',
                            ),
                    }))
                  }
                />
              </div>
              {fieldErrors.totpCode && (
                <div className="ezpanel-login-field-error">
                  {fieldErrors.totpCode}
                </div>
              )}
            </div>
          )}

          <button
            type="submit"
            className="ezpanel-login-btn ezpanel-login-btn-primary"
            disabled={busy || !branding}
          >
            {(busy || !branding) && (
              <span className="ezpanel-login-spinner" aria-hidden="true" />
            )}
            <span>
              {branding
                ? translate('ui.login_panel')
                : translate('ui.loading_2')}
            </span>
          </button>
        </form>

        {branding?.ssoTitle && (
          <a
            className="ezpanel-login-btn ezpanel-login-btn-secondary"
            href="/auth-sso/start"
          >
            {translate('ui.use')}
            {branding.ssoTitle}
            {translate('ui.sign_in')}
          </a>
        )}
      </section>
    </main>
  );
}

export function mountLogin(
  element: HTMLElement,
  onSignIn: (root: Root, user: PanelUser) => Promise<void>,
) {
  const root = createRoot(element);
  root.render(<LoginPage onSignIn={(user) => onSignIn(root, user)} />);
}
